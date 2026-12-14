package config

import (
	"IpacPanel/controller/src/msg"
	"errors"

	"gopkg.in/yaml.v3"
)

const (
	NoTerminal  = 1
	Terminal    = 2
	PTYTerminal = 3
)

func NormalizeTerminalMode(mode int) int {
	switch mode {
	case NoTerminal, Terminal, PTYTerminal:
		return mode
	default:
		return Terminal
	}
}

func ValidateTerminalMode(mode int) error {
	switch mode {
	case NoTerminal, Terminal, PTYTerminal:
		return nil
	default:
		return errors.New(msg.InvalidTerminalMode)
	}
}

func IsNoTerminal(mode int) bool {
	return NormalizeTerminalMode(mode) == NoTerminal
}

func IsTerminal(mode int) bool {
	return NormalizeTerminalMode(mode) == Terminal
}

func IsPTYTerminal(mode int) bool {
	return NormalizeTerminalMode(mode) == PTYTerminal
}

type Instance struct {
	Name            string `yaml:"name" json:"name"`
	Group           string `yaml:"group,omitempty" json:"group,omitempty"`
	Path            string `yaml:"path" json:"path"`
	Command         string `yaml:"command" json:"command"`
	AccessLinks     string `yaml:"access_links,omitempty" json:"access_links,omitempty"`
	Notes           string `yaml:"notes,omitempty" json:"notes,omitempty"`
	Terminal        int    `yaml:"terminal,omitempty" json:"terminal,omitempty"`
	InputEncoding   string `yaml:"input_encoding,omitempty" json:"input_encoding,omitempty"`
	OutputEncoding  string `yaml:"output_encoding,omitempty" json:"output_encoding,omitempty"`
	StopCommand     string `yaml:"stop_command,omitempty" json:"stop_command,omitempty"`
	CleanupCommand  string `yaml:"cleanup_command,omitempty" json:"cleanup_command,omitempty"`
	AutoStart       bool   `yaml:"auto_start" json:"auto_start"`
	StartPriority   *int   `yaml:"start_priority,omitempty" json:"start_priority,omitempty"`
	AutoRestart     bool   `yaml:"auto_restart" json:"auto_restart"`
	RestartInterval *int   `yaml:"restart_interval,omitempty" json:"restart_interval,omitempty"`
	Tasks           []Task `yaml:"tasks,omitempty" json:"tasks,omitempty"`
}

type Task struct {
	Name          string `yaml:"name" json:"name"`
	Enabled       bool   `yaml:"enabled" json:"enabled"`
	Expr          string `yaml:"expr" json:"expr"`
	Action        string `yaml:"action" json:"action"`
	Command       string `yaml:"command,omitempty" json:"command,omitempty"`
	UseKillStop   bool   `yaml:"use_kill_stop,omitempty" json:"use_kill_stop,omitempty"`
	StrictRestart bool   `yaml:"strict_restart,omitempty" json:"strict_restart,omitempty"`
}

type Config struct {
	DataVersion              int    `yaml:"data_version" json:"data_version"`
	WebTitle                 string `yaml:"web_title" json:"web_title"`
	Listen                   string `yaml:"listen" json:"listen"`
	HistorySize              int    `yaml:"history_size"`
	AutoStartInterval        int    `yaml:"auto_start_interval"`
	AutoRestartInterval      int    `yaml:"auto_restart_interval"`
	TaskTimezone             string `yaml:"task_timezone" json:"task_timezone"`
	InstanceUpdateStagingDir string `yaml:"instance_update_staging_dir"`
	InstanceUpdateAutoCreate bool   `yaml:"instance_update_auto_create" json:"instance_update_auto_create"`
	// TrustedProxyIPs must contain the direct proxy IPs that overwrite Forwarded/X-Forwarded-* headers.
	// Keep this empty unless the reverse proxy is under your control and rewrites those headers.
	TrustedProxyIPs []string      `yaml:"trusted_proxy_ips"`
	Metrics         MetricsConfig `yaml:"metrics" json:"metrics"`
	Web             WebConfig     `yaml:"web" json:"web"`
	Pow             PowConfig     `yaml:"pow"`
	Debug           bool          `yaml:"debug" json:"debug"`
	Auth            []AuthUser    `yaml:"-"`
	Instances       []Instance    `yaml:"-"`
}

func (c *Config) UnmarshalYAML(value *yaml.Node) error {
	type rawConfig struct {
		DataVersion              *int           `yaml:"data_version"`
		WebTitle                 *string        `yaml:"web_title"`
		Listen                   *string        `yaml:"listen"`
		HistorySize              *int           `yaml:"history_size"`
		AutoStartInterval        *int           `yaml:"auto_start_interval"`
		AutoRestartInterval      *int           `yaml:"auto_restart_interval"`
		TaskTimezone             *string        `yaml:"task_timezone"`
		InstanceUpdateStagingDir *string        `yaml:"instance_update_staging_dir"`
		InstanceUpdateAutoCreate *bool          `yaml:"instance_update_auto_create"`
		TrustedProxyIPs          *[]string      `yaml:"trusted_proxy_ips"`
		Metrics                  *MetricsConfig `yaml:"metrics"`
		Web                      *WebConfig     `yaml:"web"`
		Pow                      *PowConfig     `yaml:"pow"`
		Debug                    *bool          `yaml:"debug"`
	}
	var decoded rawConfig
	if err := value.Decode(&decoded); err != nil {
		return err
	}

	result := NewDefaultConfig()
	if decoded.DataVersion != nil {
		result.DataVersion = *decoded.DataVersion
	}
	if decoded.WebTitle != nil {
		result.WebTitle = NormalizeWebTitle(*decoded.WebTitle)
	}
	if decoded.Listen != nil {
		result.Listen = NormalizeListenAddress(*decoded.Listen)
	}
	if decoded.HistorySize != nil {
		result.HistorySize = *decoded.HistorySize
	}
	if decoded.AutoStartInterval != nil {
		result.AutoStartInterval = *decoded.AutoStartInterval
	}
	if decoded.AutoRestartInterval != nil {
		result.AutoRestartInterval = *decoded.AutoRestartInterval
	}
	if decoded.TaskTimezone != nil {
		result.TaskTimezone = *decoded.TaskTimezone
	}
	if decoded.InstanceUpdateStagingDir != nil {
		result.InstanceUpdateStagingDir = NormalizeSettingsInstanceUpdateStagingDir(*decoded.InstanceUpdateStagingDir)
	}
	if decoded.InstanceUpdateAutoCreate != nil {
		result.InstanceUpdateAutoCreate = *decoded.InstanceUpdateAutoCreate
	}
	if decoded.TrustedProxyIPs != nil {
		result.TrustedProxyIPs = append([]string{}, (*decoded.TrustedProxyIPs)...)
	}
	if decoded.Metrics != nil {
		result.Metrics = *decoded.Metrics
	}
	if decoded.Web != nil {
		result.Web = *decoded.Web
	}
	if decoded.Pow != nil {
		result.Pow = *decoded.Pow
	}
	if decoded.Debug != nil {
		result.Debug = *decoded.Debug
	}
	*c = result
	return nil
}

type WebConfig struct {
	EnableHTTPS    bool   `yaml:"enable_https" json:"enable_https"`
	ForceHTTPS     bool   `yaml:"force_https" json:"force_https"`
	PrivateKeyPath string `yaml:"private_key_path" json:"private_key_path"`
	PublicKeyPath  string `yaml:"public_key_path" json:"public_key_path"`
}

func (c *WebConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawWebConfig struct {
		EnableHTTPS    *bool   `yaml:"enable_https"`
		ForceHTTPS     *bool   `yaml:"force_https"`
		PrivateKeyPath *string `yaml:"private_key_path"`
		PublicKeyPath  *string `yaml:"public_key_path"`
	}
	var decoded rawWebConfig
	if err := value.Decode(&decoded); err != nil {
		return err
	}

	result := defaultConfig.Web
	if decoded.EnableHTTPS != nil {
		result.EnableHTTPS = *decoded.EnableHTTPS
	}
	if decoded.ForceHTTPS != nil {
		result.ForceHTTPS = *decoded.ForceHTTPS
	}
	if decoded.PrivateKeyPath != nil {
		result.PrivateKeyPath = *decoded.PrivateKeyPath
	}
	if decoded.PublicKeyPath != nil {
		result.PublicKeyPath = *decoded.PublicKeyPath
	}
	*c = result
	return nil
}

type MetricsConfig struct {
	Enabled               bool     `yaml:"enabled" json:"enabled"`
	PublicDashboard       bool     `yaml:"public_dashboard" json:"public_dashboard"`
	StorageMode           string   `yaml:"storage_mode" json:"storage_mode"`
	MemoryMaxMin          int      `yaml:"memory_max_min" json:"memory_max_min"`
	SQLiteMaxDay          int      `yaml:"sqlite_max_day" json:"sqlite_max_day"`
	SQLiteCompactAfterDay int      `yaml:"sqlite_compact_after_day" json:"sqlite_compact_after_day"`
	DiskDeviceFilter      []string `yaml:"disk_device_filter" json:"disk_device_filter"`
	NetworkDeviceFilter   []string `yaml:"network_device_filter" json:"network_device_filter"`
}

func (c *MetricsConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawMetricsConfig struct {
		Enabled               *bool     `yaml:"enabled"`
		PublicDashboard       *bool     `yaml:"public_dashboard"`
		StorageMode           *string   `yaml:"storage_mode"`
		MemoryMaxMin          *int      `yaml:"memory_max_min"`
		SQLiteMaxDay          *int      `yaml:"sqlite_max_day"`
		SQLiteCompactAfterDay *int      `yaml:"sqlite_compact_after_day"`
		DiskDeviceFilter      *[]string `yaml:"disk_device_filter"`
		NetworkDeviceFilter   *[]string `yaml:"network_device_filter"`
	}
	var decoded rawMetricsConfig
	if err := value.Decode(&decoded); err != nil {
		return err
	}

	result := defaultConfig.Metrics
	if decoded.Enabled != nil {
		result.Enabled = *decoded.Enabled
	}
	if decoded.PublicDashboard != nil {
		result.PublicDashboard = *decoded.PublicDashboard
	}
	if decoded.StorageMode != nil {
		result.StorageMode = *decoded.StorageMode
	}
	if decoded.MemoryMaxMin != nil {
		result.MemoryMaxMin = *decoded.MemoryMaxMin
	}
	if decoded.SQLiteMaxDay != nil {
		result.SQLiteMaxDay = *decoded.SQLiteMaxDay
	}
	if decoded.SQLiteCompactAfterDay != nil {
		result.SQLiteCompactAfterDay = *decoded.SQLiteCompactAfterDay
	}
	if decoded.DiskDeviceFilter != nil {
		result.DiskDeviceFilter = append([]string{}, (*decoded.DiskDeviceFilter)...)
	}
	if decoded.NetworkDeviceFilter != nil {
		result.NetworkDeviceFilter = append([]string{}, (*decoded.NetworkDeviceFilter)...)
	}
	*c = result
	return nil
}

type PowConfig struct {
	Enabled          bool `yaml:"enabled"`
	Steps            int  `yaml:"steps"`
	TimestampMaxSkew int  `yaml:"timestamp_max_skew"`
}

func (c *PowConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawPowConfig struct {
		Enabled          *bool `yaml:"enabled"`
		Steps            *int  `yaml:"steps"`
		TimestampMaxSkew *int  `yaml:"timestamp_max_skew"`
	}
	var decoded rawPowConfig
	if err := value.Decode(&decoded); err != nil {
		return err
	}

	result := PowConfig{
		Enabled:          defaultConfig.Pow.Enabled,
		Steps:            defaultConfig.Pow.Steps,
		TimestampMaxSkew: defaultConfig.Pow.TimestampMaxSkew,
	}
	if decoded.Enabled != nil {
		result.Enabled = *decoded.Enabled
	}
	if decoded.Steps != nil {
		result.Steps = *decoded.Steps
	}
	if decoded.TimestampMaxSkew != nil {
		result.TimestampMaxSkew = *decoded.TimestampMaxSkew
	}
	*c = result
	return nil
}

type AuthUser struct {
	User           string   `yaml:"user"`
	Pass           string   `yaml:"pass"`
	Perm           int      `yaml:"perm"`
	AllowInstances []string `yaml:"allow_instances,omitempty"`
	AllowGroups    []string `yaml:"allow_groups,omitempty"`
}
