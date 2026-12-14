package config

import (
	"fmt"
	"strings"
	"testing"

	"IpacPanel/daemon/version"
)

// TestMetricsDeviceFilterUpgradeFromLegacy 模拟从共用 device_filter 的旧版配置升级,
// 迁移后旧列表必须同时进入磁盘与网络两个过滤器.
func TestMetricsDeviceFilterUpgradeFromLegacy(t *testing.T) {
	data := []byte(`data_version: 3
metrics:
  enabled: true
  storage_mode: memory
  device_filter:
    - sda
    - "!eth0"
`)
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析旧版配置失败: %v", err)
	}
	if legacy == nil || legacy.DeviceFilter == nil {
		t.Fatalf("未读取到旧版 metrics.device_filter: %+v", legacy)
	}
	if len(cfg.Metrics.DiskDeviceFilter) != 0 || len(cfg.Metrics.NetworkDeviceFilter) != 0 {
		t.Fatalf("解析阶段不应填充新字段: %+v", cfg.Metrics)
	}

	migrated := migrateConfig(cfg, legacy)
	if migrated.DataVersion != version.ControllerDataVersion {
		t.Fatalf("DataVersion = %d, want %d", migrated.DataVersion, version.ControllerDataVersion)
	}
	want := []string{"sda", "!eth0"}
	for name, got := range map[string][]string{
		"DiskDeviceFilter":    migrated.Metrics.DiskDeviceFilter,
		"NetworkDeviceFilter": migrated.Metrics.NetworkDeviceFilter,
	} {
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s[%d] = %q, want %q", name, i, got[i], want[i])
			}
		}
	}

	written, err := marshalPersistedConfig(migrated)
	if err != nil {
		t.Fatalf("序列化配置失败: %v", err)
	}
	text := string(written)
	if strings.Contains(text, " device_filter:") {
		t.Fatalf("写回配置仍使用旧版字段:\n%s", text)
	}
	if !strings.Contains(text, "disk_device_filter:") || !strings.Contains(text, "network_device_filter:") {
		t.Fatalf("写回配置缺少新的过滤字段:\n%s", text)
	}
	if !strings.Contains(text, fmt.Sprintf("data_version: %d", version.ControllerDataVersion)) {
		t.Fatalf("写回配置未更新 data_version:\n%s", text)
	}
}

// TestMetricsDeviceFilterMigrationKeepsExplicitNewFields 校验新字段已显式配置时不被旧字段覆盖.
func TestMetricsDeviceFilterMigrationKeepsExplicitNewFields(t *testing.T) {
	data := []byte(`data_version: 3
metrics:
  device_filter:
    - legacy
  disk_device_filter:
    - custom-disk
  network_device_filter: []
`)
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	migrated := migrateConfig(cfg, legacy)
	if len(migrated.Metrics.DiskDeviceFilter) != 1 || migrated.Metrics.DiskDeviceFilter[0] != "custom-disk" {
		t.Fatalf("DiskDeviceFilter = %v, want [custom-disk]", migrated.Metrics.DiskDeviceFilter)
	}
	if migrated.Metrics.NetworkDeviceFilter == nil || len(migrated.Metrics.NetworkDeviceFilter) != 0 {
		t.Fatalf("NetworkDeviceFilter = %v, 显式空列表应保留", migrated.Metrics.NetworkDeviceFilter)
	}
}

// TestMetricsDeviceFilterMigrationVersionGate 校验版本号已是最新时不再迁移旧字段.
func TestMetricsDeviceFilterMigrationVersionGate(t *testing.T) {
	data := []byte(fmt.Sprintf(`data_version: %d
metrics:
  device_filter:
    - legacy
`, version.ControllerDataVersion))
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	migrated := migrateConfig(cfg, legacy)
	if len(migrated.Metrics.DiskDeviceFilter) != 0 || len(migrated.Metrics.NetworkDeviceFilter) != 0 {
		t.Fatalf("最新版本配置不应触发迁移: %+v", migrated.Metrics)
	}
}

// TestMigrateLegacyMetricsFromVersionTwo 校验低版本配置只迁移硬件过滤, 旧版 POW 字段直接忽略.
func TestMigrateLegacyMetricsFromVersionTwo(t *testing.T) {
	data := []byte(`data_version: 2
pow:
  enabled: true
  task_count: 8
  difficulty: 3
metrics:
  device_filter: []
`)
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析旧版配置失败: %v", err)
	}
	migrated := migrateConfig(cfg, legacy)
	if migrated.DataVersion != version.ControllerDataVersion {
		t.Fatalf("DataVersion = %d, want %d", migrated.DataVersion, version.ControllerDataVersion)
	}
	if migrated.Pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("Pow.Steps = %d, 旧版 task_count/difficulty 不应被换算", migrated.Pow.Steps)
	}
	if migrated.Metrics.DiskDeviceFilter == nil || len(migrated.Metrics.DiskDeviceFilter) != 0 {
		t.Fatalf("DiskDeviceFilter = %v, 显式空列表迁移后应保留为空切片", migrated.Metrics.DiskDeviceFilter)
	}
	if migrated.Metrics.NetworkDeviceFilter == nil || len(migrated.Metrics.NetworkDeviceFilter) != 0 {
		t.Fatalf("NetworkDeviceFilter = %v, 显式空列表迁移后应保留为空切片", migrated.Metrics.NetworkDeviceFilter)
	}
	written, err := marshalPersistedConfig(migrated)
	if err != nil {
		t.Fatalf("序列化配置失败: %v", err)
	}
	text := string(written)
	for _, legacyKey := range []string{"task_count", "difficulty"} {
		if strings.Contains(text, legacyKey) {
			t.Fatalf("写回配置仍包含旧版 POW 字段 %q:\n%s", legacyKey, text)
		}
	}
}

// TestValidateMetricsDeviceFilter 校验两个列表分别约束, 错误信息带有对应标签.
func TestValidateMetricsDeviceFilter(t *testing.T) {
	base := MetricsConfig{
		StorageMode:  "memory",
		MemoryMaxMin: 30,
		SQLiteMaxDay: 7,
	}
	valid := base
	valid.DiskDeviceFilter = []string{"sda", "!sdb"}
	valid.NetworkDeviceFilter = []string{"eth0"}
	if err := ValidateMetricsConfig(valid); err != nil {
		t.Fatalf("合法配置校验失败: %v", err)
	}

	tooMany := base
	tooMany.DiskDeviceFilter = make([]string, maxDeviceFilterItems+1)
	for i := range tooMany.DiskDeviceFilter {
		tooMany.DiskDeviceFilter[i] = fmt.Sprintf("disk%d", i)
	}
	err := ValidateMetricsConfig(tooMany)
	if err == nil || !strings.Contains(err.Error(), "DISK DEVICE FILTER") {
		t.Fatalf("期望 DISK DEVICE FILTER 错误, got %v", err)
	}

	emptyRule := base
	emptyRule.NetworkDeviceFilter = []string{"!"}
	err = ValidateMetricsConfig(emptyRule)
	if err == nil || !strings.Contains(err.Error(), "NETWORK DEVICE FILTER") {
		t.Fatalf("期望 NETWORK DEVICE FILTER 错误, got %v", err)
	}
}
