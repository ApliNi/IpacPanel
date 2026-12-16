package metrics

import (
	"IpacPanel/controller/src/metrics/sysnet"
	"IpacPanel/controller/src/msg"
	"database/sql"
	"log"
	"maps"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
)

const (
	sampleInterval           = time.Second
	dashboardMemoryRetention = 30 * time.Second
	sqliteFlushInterval      = 30 * time.Second
	sqliteCleanupInterval    = time.Hour
	defaultMemoryMaxMin      = 30
	storageModeMemory        = "memory"
	storageModeSQLite        = "sqlite"
	dashboardDeviceNIC       = "nic"
	dashboardDeviceDisk      = "disk"
)

type Config struct {
	Enabled               bool
	StorageMode           string
	MemoryMaxMin          int
	SQLiteMaxDay          int
	SQLiteCompactAfterDay int
	SQLitePath            string
	DiskDeviceFilter      []string
	NetworkDeviceFilter   []string
}

type deviceRate struct {
	name  string
	read  uint64
	write uint64
}

type Sample struct {
	Seq                int64     `json:"seq"`
	Time               time.Time `json:"time"`
	CPUPercent         float64   `json:"cpu_percent"`
	MemoryUsedBytes    uint64    `json:"memory_used_bytes"`
	MemoryTotalBytes   uint64    `json:"memory_total_bytes"`
	SwapUsedBytes      uint64    `json:"swap_used_bytes"`
	SwapTotalBytes     uint64    `json:"swap_total_bytes"`
	NetworkRxBPS       uint64    `json:"network_rx_bps"`
	NetworkTxBPS       uint64    `json:"network_tx_bps"`
	TCPConnectionCount uint64    `json:"tcp_connection_count"`
	UDPConnectionCount uint64    `json:"udp_connection_count"`
	DiskReadBPS        uint64    `json:"disk_read_bps"`
	DiskWriteBPS       uint64    `json:"disk_write_bps"`
	interfaces         []deviceRate
	disks              []deviceRate
}

type PublicSample struct {
	Time               time.Time
	CPUPercent         float64
	MemoryUsedBytes    uint64
	MemoryTotalBytes   uint64
	SwapUsedBytes      uint64
	SwapTotalBytes     uint64
	NetworkRxBPS       uint64
	NetworkTxBPS       uint64
	TCPConnectionCount uint64
	UDPConnectionCount uint64
	DiskReadBPS        uint64
	DiskWriteBPS       uint64
}

type Snapshot struct {
	Enabled      bool
	MemoryMaxMin int
	Interfaces   []string
	Disks        []string
	Samples      []PublicSample
	Latest       *PublicSample
}

type Metadata struct {
	Enabled      bool
	MemoryMaxMin int
	Interfaces   []string
	Disks        []string
}

type deviceCounter struct {
	rx uint64
	tx uint64
}

type deviceChannel struct {
	filter   deviceFilter
	read     func(map[string]deviceCounter)
	raw      map[string]deviceCounter
	filtered map[string]deviceCounter
	last     map[string]deviceCounter
	lastTime time.Time
}

type deviceFilter struct {
	includes map[string]struct{}
	excludes map[string]struct{}
}

func compileDeviceFilter(rules []string) deviceFilter {
	filter := deviceFilter{
		includes: make(map[string]struct{}),
		excludes: make(map[string]struct{}),
	}
	for _, rule := range rules {
		name := strings.TrimSpace(rule)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "!") {
			excluded := strings.TrimSpace(strings.TrimPrefix(name, "!"))
			if excluded != "" {
				filter.excludes[strings.ToLower(excluded)] = struct{}{}
			}
			continue
		}
		filter.includes[strings.ToLower(name)] = struct{}{}
	}
	return filter
}

func (f deviceFilter) allows(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if len(f.includes) > 0 {
		if _, ok := f.includes[normalized]; !ok {
			return false
		}
	}
	if _, ok := f.excludes[normalized]; ok {
		return false
	}
	return true
}

func (f deviceFilter) filterSortedStrings(values []string) []string {
	if len(values) == 0 || (len(f.includes) == 0 && len(f.excludes) == 0) {
		return values
	}
	result := make([]string, 0, len(values))
	for _, name := range values {
		if f.allows(name) {
			result = append(result, name)
		}
	}
	return result
}

type Collector struct {
	mu                    sync.Mutex
	sqliteMu              sync.Mutex
	tcpCount              atomic.Uint64
	udpCount              atomic.Uint64
	sqliteCleaning        atomic.Bool
	enabled               bool
	retentionMinutes      int
	storageMode           string
	sqliteMaxDay          int
	sqliteCompactAfterDay int
	sqlitePath            string
	sqliteGeneration      uint64
	networkChannel        deviceChannel
	diskChannel           deviceChannel
	nextSeq               int64
	samples               []Sample
	sqlitePending         []Sample
	stopCh                chan struct{}
	doneCh                chan struct{}
	db                    *sql.DB
	dbPath                string
	hwCacheMu             sync.Mutex
	hwCachedInterfaces    []string
	hwCachedDisks         []string
	hwCachedTime          time.Time
	hwCachedPath          string
	hwCachedGeneration    uint64
}

func NewCollector(config Config) *Collector {
	c := &Collector{
		retentionMinutes:      normalizeRetentionMinutes(config.MemoryMaxMin),
		storageMode:           normalizeStorageMode(config.StorageMode),
		sqliteMaxDay:          normalizeSQLiteDay(config.SQLiteMaxDay, defaultSQLiteMaxDay),
		sqliteCompactAfterDay: normalizeSQLiteDay(config.SQLiteCompactAfterDay, defaultSQLiteCompactAfterDay),
		sqlitePath:            normalizeSQLitePath(config.SQLitePath),
		networkChannel:        newDeviceChannel(config.NetworkDeviceFilter, readNetworkCountersInto),
		diskChannel:           newDeviceChannel(config.DiskDeviceFilter, readDiskCountersInto),
	}
	c.ApplyConfig(config)
	return c
}

func (c *Collector) ApplyConfig(config Config) {
	retentionMinutes := normalizeRetentionMinutes(config.MemoryMaxMin)
	storageMode := normalizeStorageMode(config.StorageMode)
	sqliteMaxDay := normalizeSQLiteDay(config.SQLiteMaxDay, defaultSQLiteMaxDay)
	sqliteCompactAfterDay := normalizeSQLiteDay(config.SQLiteCompactAfterDay, defaultSQLiteCompactAfterDay)
	sqlitePath := normalizeSQLitePath(config.SQLitePath)

	c.mu.Lock()
	previousStorageMode := c.storageMode
	previousSQLitePath := c.sqlitePath
	c.retentionMinutes = retentionMinutes
	c.storageMode = storageMode
	c.sqliteMaxDay = sqliteMaxDay
	c.sqliteCompactAfterDay = sqliteCompactAfterDay
	c.sqlitePath = sqlitePath
	c.diskChannel.filter = compileDeviceFilter(config.DiskDeviceFilter)
	c.networkChannel.filter = compileDeviceFilter(config.NetworkDeviceFilter)
	pathChanged := previousSQLitePath != sqlitePath || previousStorageMode != storageMode
	c.sqliteGeneration++
	sqliteGeneration := c.sqliteGeneration
	if !config.Enabled || retentionMinutes <= 0 {
		c.enabled = false
		c.samples = nil
		pending := c.takeSQLitePendingLocked()
		stopCh := c.stopCh
		doneCh := c.doneCh
		c.stopCh = nil
		c.doneCh = nil
		c.resetBandwidthStateLocked()
		c.mu.Unlock()
		c.stopRunLoop(stopCh, doneCh)
		if previousStorageMode == storageModeSQLite {
			c.writeSQLiteSamplesToStandalonePath(previousSQLitePath, pending)
		}
		c.closeSQLite()
		return
	}
	if c.enabled {
		var previousPending []Sample
		if previousStorageMode == storageModeSQLite && pathChanged {
			previousPending = c.takeSQLitePendingLocked()
		}
		c.trimLocked(time.Now())
		c.mu.Unlock()
		if previousStorageMode == storageModeSQLite && pathChanged {
			c.writeSQLiteSamplesToStandalonePath(previousSQLitePath, previousPending)
		}
		if storageMode == storageModeSQLite {
			c.startSQLiteMaintenance(sqlitePath, sqliteMaxDay, sqliteCompactAfterDay, sqliteGeneration)
		} else {
			c.closeSQLite()
		}
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	c.enabled = true
	c.stopCh = stopCh
	c.doneCh = doneCh
	c.resetBandwidthStateLocked()
	c.mu.Unlock()
	if storageMode == storageModeSQLite {
		c.startSQLiteMaintenance(sqlitePath, sqliteMaxDay, sqliteCompactAfterDay, sqliteGeneration)
	}
	go c.run(stopCh, doneCh)
}

func (c *Collector) Stop() {
	c.mu.Lock()
	stopCh := c.stopCh
	doneCh := c.doneCh
	storageMode := c.storageMode
	sqlitePath := c.sqlitePath
	pending := c.takeSQLitePendingLocked()
	c.sqliteGeneration++
	c.enabled = false
	c.stopCh = nil
	c.doneCh = nil
	c.samples = nil
	c.resetBandwidthStateLocked()
	c.mu.Unlock()
	c.stopRunLoop(stopCh, doneCh)
	if storageMode == storageModeSQLite {
		c.writeSQLiteSamplesToStandalonePath(sqlitePath, pending)
	}
	c.closeSQLite()
}

func (c *Collector) Snapshot(minutes int, nic string, disk string, maxPoints int) Snapshot {
	selectedMinutes := normalizeSelectedMinutes(minutes)
	now := time.Now()
	cutoff := now.Add(-time.Duration(selectedMinutes) * time.Minute)
	nic = strings.TrimSpace(nic)
	disk = strings.TrimSpace(disk)

	c.mu.Lock()
	enabled := c.enabled
	retentionMinutes := c.retentionMinutes
	storageMode := c.storageMode
	sqlitePath := c.sqlitePath
	sqliteGeneration := c.sqliteGeneration
	memory := make([]Sample, 0, len(c.samples))
	for i := range c.samples {
		if c.samples[i].Time.Before(cutoff) {
			continue
		}
		memory = append(memory, c.samples[i])
	}
	c.mu.Unlock()
	interfaces, disks := c.currentDeviceLists()

	var samples []Sample
	if enabled && storageMode == storageModeSQLite {
		queryTo := now
		if len(memory) > 0 {
			queryTo = memory[0].Time.Add(-time.Second)
		}
		samples = c.querySQLiteSamples(sqlitePath, sqliteGeneration, cutoff, queryTo, maxPoints, nic, disk)
		samples = mergeHistorySamples(samples, memory)
		samples = downsampleSamples(samples, maxPoints)
	} else {
		samples = downsampleSamples(memory, maxPoints)
	}

	publicSamples := make([]PublicSample, 0, len(samples))
	for i := range samples {
		publicSamples = append(publicSamples, samples[i].public(nic, disk))
	}
	var latest *PublicSample
	if len(publicSamples) > 0 {
		latestValue := publicSamples[len(publicSamples)-1]
		latest = &latestValue
	}
	return Snapshot{Enabled: enabled, MemoryMaxMin: retentionMinutes, Interfaces: interfaces, Disks: disks, Samples: publicSamples, Latest: latest}
}

func (c *Collector) Latest(nic string, disk string) (PublicSample, bool) {
	nic = strings.TrimSpace(nic)
	disk = strings.TrimSpace(disk)
	c.mu.Lock()
	if !c.enabled || len(c.samples) == 0 {
		c.mu.Unlock()
		return PublicSample{}, false
	}
	latest := c.samples[len(c.samples)-1]
	c.mu.Unlock()
	return latest.public(nic, disk), true
}

func (c *Collector) Metadata() Metadata {
	c.mu.Lock()
	enabled := c.enabled
	retentionMinutes := c.retentionMinutes
	c.mu.Unlock()
	interfaces, disks := c.currentDeviceLists()
	return Metadata{Enabled: enabled, MemoryMaxMin: retentionMinutes, Interfaces: interfaces, Disks: disks}
}

func (c *Collector) currentDeviceLists() ([]string, []string) {
	c.mu.Lock()
	enabled := c.enabled
	storageMode := c.storageMode
	sqlitePath := c.sqlitePath
	sqliteGeneration := c.sqliteGeneration
	interfaces, disks := c.deviceListsLocked()
	c.mu.Unlock()
	if enabled && storageMode == storageModeSQLite {
		storedInterfaces, storedDisks := c.querySQLiteHardware(sqlitePath, sqliteGeneration)
		interfaces = mergeSortedStrings(interfaces, storedInterfaces)
		disks = mergeSortedStrings(disks, storedDisks)
	}
	c.mu.Lock()
	networkFilter := c.networkChannel.filter
	diskFilter := c.diskChannel.filter
	c.mu.Unlock()
	return networkFilter.filterSortedStrings(interfaces), diskFilter.filterSortedStrings(disks)
}

func (c *Collector) run(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	flushTicker := time.NewTicker(sqliteFlushInterval)
	defer flushTicker.Stop()
	cleanupTicker := time.NewTicker(sqliteCleanupInterval)
	defer cleanupTicker.Stop()
	defer c.flushSQLitePending()
	c.updateSocketCounts()
	go c.runSocketWorker(stopCh)
	c.collect()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			c.collect()
		case <-flushTicker.C:
			c.flushSQLitePending()
		case <-cleanupTicker.C:
			c.flushSQLitePending()
			go c.cleanupCurrentSQLite()
		}
	}
}

func (c *Collector) collect() {
	now := time.Now()
	cpuPercent := 0.0
	percentValues, err := cpu.Percent(0, false)
	if err == nil && len(percentValues) > 0 {
		cpuPercent = percentValues[0]
	} else if err != nil {
		log.Printf(msg.DashboardCollectCPUMetricsFailedLogFmt, err)
	}

	virtualMemory, err := mem.VirtualMemory()
	if err != nil {
		log.Printf(msg.DashboardCollectMemoryMetricsFailedLogFmt, err)
		virtualMemory = &mem.VirtualMemoryStat{}
	}
	swapMemory, err := mem.SwapMemory()
	if err != nil {
		log.Printf(msg.DashboardCollectSwapMetricsFailedLogFmt, err)
		swapMemory = &mem.SwapMemoryStat{}
	}
	c.mu.Lock()
	if !c.enabled {
		c.mu.Unlock()
		return
	}
	networkRxBPS, networkTxBPS, interfaceRates := c.networkChannel.advance(now)

	tcpConnectionCount := c.tcpCount.Load()
	udpConnectionCount := c.udpCount.Load()

	diskReadBPS, diskWriteBPS, diskRates := c.diskChannel.advance(now)
	c.nextSeq += 1
	sample := Sample{
		Seq: c.nextSeq, Time: now, CPUPercent: cpuPercent,
		MemoryUsedBytes: virtualMemory.Used, MemoryTotalBytes: virtualMemory.Total,
		SwapUsedBytes: swapMemory.Used, SwapTotalBytes: swapMemory.Total,
		NetworkRxBPS: networkRxBPS, NetworkTxBPS: networkTxBPS,
		TCPConnectionCount: tcpConnectionCount, UDPConnectionCount: udpConnectionCount,
		DiskReadBPS: diskReadBPS, DiskWriteBPS: diskWriteBPS,
		interfaces: interfaceRates, disks: diskRates,
	}
	c.samples = append(c.samples, sample)
	if c.storageMode == storageModeSQLite {
		c.sqlitePending = append(c.sqlitePending, sample)
	}
	c.trimLocked(now)
	c.mu.Unlock()
}

func (c *Collector) resetBandwidthStateLocked() {
	c.networkChannel.reset()
	c.diskChannel.reset()
}

func newDeviceChannel(rules []string, read func(map[string]deviceCounter)) deviceChannel {
	return deviceChannel{
		filter:   compileDeviceFilter(rules),
		read:     read,
		filtered: make(map[string]deviceCounter),
	}
}

func (ch *deviceChannel) reset() {
	ch.raw = nil
	ch.filtered = make(map[string]deviceCounter)
	ch.last = nil
	ch.lastTime = time.Time{}
}

func (ch *deviceChannel) advance(now time.Time) (uint64, uint64, []deviceRate) {
	if ch.raw == nil {
		ch.raw = make(map[string]deviceCounter)
	}
	ch.read(ch.raw)
	if ch.filtered == nil {
		ch.filtered = make(map[string]deviceCounter)
	} else {
		clear(ch.filtered)
	}
	for name, counter := range ch.raw {
		if ch.filter.allows(name) {
			ch.filtered[name] = counter
		}
	}
	rates := make([]deviceRate, 0, len(ch.filtered))
	var totalRx, totalTx uint64
	seconds := now.Sub(ch.lastTime).Seconds()
	for name, counter := range ch.filtered {
		var rx, tx uint64
		previous, ok := ch.last[name]
		if ok && seconds > 0 {
			rx = bytesPerSecond(counter.rx, previous.rx, seconds)
			tx = bytesPerSecond(counter.tx, previous.tx, seconds)
		}
		rates = append(rates, deviceRate{name: name, read: rx, write: tx})
		totalRx += rx
		totalTx += tx
	}
	if ch.last == nil {
		ch.last = make(map[string]deviceCounter, len(ch.filtered))
	} else {
		clear(ch.last)
	}
	maps.Copy(ch.last, ch.filtered)
	ch.lastTime = now
	return totalRx, totalTx, rates
}

func (c *Collector) stopRunLoop(stopCh chan struct{}, doneCh chan struct{}) {
	if stopCh != nil {
		close(stopCh)
	}
	if doneCh != nil {
		<-doneCh
	}
}

func mergeSortedStrings(left []string, right []string) []string {
	if len(left) == 0 {
		return append([]string(nil), right...)
	}
	if len(right) == 0 {
		return left
	}
	seen := make(map[string]struct{}, len(left)+len(right))
	result := make([]string, 0, len(left)+len(right))
	for _, value := range left {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	for _, value := range right {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func mergeHistorySamples(history []Sample, memory []Sample) []Sample {
	if len(history) == 0 {
		return memory
	}
	if len(memory) == 0 {
		return history
	}
	result := make([]Sample, 0, len(history)+len(memory))
	result = append(result, history...)
	result = append(result, memory...)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Time.Equal(result[j].Time) {
			return result[i].Seq < result[j].Seq
		}
		return result[i].Time.Before(result[j].Time)
	})
	return result
}

func (c *Collector) trimLocked(now time.Time) {
	retention := dashboardMemoryRetention
	if c.storageMode == storageModeMemory {
		retention = time.Duration(c.retentionMinutes) * time.Minute
	}
	cutoff := now.Add(-retention)
	keepFrom := 0
	for keepFrom < len(c.samples) && c.samples[keepFrom].Time.Before(cutoff) {
		keepFrom++
	}
	if keepFrom > 0 {
		copy(c.samples, c.samples[keepFrom:])
		for i := len(c.samples) - keepFrom; i < len(c.samples); i++ {
			c.samples[i] = Sample{}
		}
		c.samples = c.samples[:len(c.samples)-keepFrom]
	}
}

func (s Sample) public(nic string, diskName string) PublicSample {
	public := PublicSample{Time: s.Time, CPUPercent: s.CPUPercent, MemoryUsedBytes: s.MemoryUsedBytes, MemoryTotalBytes: s.MemoryTotalBytes, SwapUsedBytes: s.SwapUsedBytes, SwapTotalBytes: s.SwapTotalBytes, NetworkRxBPS: s.NetworkRxBPS, NetworkTxBPS: s.NetworkTxBPS, TCPConnectionCount: s.TCPConnectionCount, UDPConnectionCount: s.UDPConnectionCount, DiskReadBPS: s.DiskReadBPS, DiskWriteBPS: s.DiskWriteBPS}
	if nic != "" {
		rx, tx, _ := deviceRateFor(s.interfaces, nic)
		public.NetworkRxBPS = rx
		public.NetworkTxBPS = tx
	}
	if diskName != "" {
		read, write, _ := deviceRateFor(s.disks, diskName)
		public.DiskReadBPS = read
		public.DiskWriteBPS = write
	}
	return public
}

func deviceRateFor(rates []deviceRate, name string) (uint64, uint64, bool) {
	for i := range rates {
		if rates[i].name == name {
			return rates[i].read, rates[i].write, true
		}
	}
	return 0, 0, false
}

func setDeviceRate(rates *[]deviceRate, name string, read uint64, write uint64) {
	for i := range *rates {
		if (*rates)[i].name == name {
			(*rates)[i].read = read
			(*rates)[i].write = write
			return
		}
	}
	*rates = append(*rates, deviceRate{name: name, read: read, write: write})
}

type sampleDeviceGroup struct {
	kind  int64
	rates []deviceRate
}

func (s *Sample) deviceGroups() [2]sampleDeviceGroup {
	return [2]sampleDeviceGroup{
		{kind: dashboardDeviceKindNIC, rates: s.interfaces},
		{kind: dashboardDeviceKindDisk, rates: s.disks},
	}
}

func readNetworkCountersInto(counters map[string]deviceCounter) {
	clear(counters)
	stats, err := net.IOCounters(true)
	if err != nil {
		log.Printf(msg.DashboardCollectNetworkMetricsFailedLogFmt, err)
		return
	}
	for i := range stats {
		name := strings.TrimSpace(stats[i].Name)
		if name == "" {
			continue
		}
		counters[name] = deviceCounter{rx: stats[i].BytesRecv, tx: stats[i].BytesSent}
	}
}

func readDiskCountersInto(counters map[string]deviceCounter) {
	clear(counters)
	stats, err := disk.IOCounters()
	if err != nil {
		log.Printf(msg.DashboardCollectDiskMetricsFailedLogFmt, err)
		return
	}
	for name, stat := range stats {
		deviceName := strings.TrimSpace(name)
		if deviceName == "" {
			deviceName = strings.TrimSpace(stat.Name)
		}
		if deviceName == "" {
			continue
		}
		counters[deviceName] = deviceCounter{rx: stat.ReadBytes, tx: stat.WriteBytes}
	}
}
func (c *Collector) updateSocketCounts() {
	counts, err := sysnet.ReadSocketCounts()
	if err != nil {
		log.Printf(msg.DashboardCollectSocketMetricsFailedLogFmt, err)
		return
	}
	c.tcpCount.Store(counts.TCP)
	c.udpCount.Store(counts.UDP)
}

func (c *Collector) runSocketWorker(stopCh <-chan struct{}) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			c.updateSocketCounts()
		}
	}
}

func (c *Collector) deviceListsLocked() ([]string, []string) {
	return sortedNames(c.networkChannel.filtered), sortedNames(c.diskChannel.filtered)
}

func sortedNames(counters map[string]deviceCounter) []string {
	result := make([]string, 0, len(counters))
	for name := range counters {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}
func normalizeRetentionMinutes(minutes int) int {
	if minutes < 1 {
		return 1
	}
	return minutes
}
func normalizeStorageMode(mode string) string {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == storageModeSQLite {
		return storageModeSQLite
	}
	return storageModeMemory
}
func normalizeSelectedMinutes(minutes int) int {
	if minutes <= 0 {
		return defaultMemoryMaxMin
	}
	return minutes
}
