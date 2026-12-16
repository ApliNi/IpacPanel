package config

import (
	"IpacPanel/controller/src/msg"
	"IpacPanel/daemon/ipc"
	"errors"

	"gopkg.in/yaml.v3"
)

// 终端模式是 IPC 传输字段, 取值以 daemon/ipc 为准.
const (
	NoTerminal  = ipc.NoTerminal
	Terminal    = ipc.Terminal
	PTYTerminal = ipc.PTYTerminal
)

func NormalizeTerminalMode(mode int) int {
	return ipc.NormalizeTerminalMode(mode)
}

func ValidateTerminalMode(mode int) error {
	if NormalizeTerminalMode(mode) != mode {
		return errors.New(msg.InvalidTerminalMode)
	}
	return nil
}

func IsNoTerminal(mode int) bool {
	return ipc.IsNoTerminal(mode)
}

func IsTerminal(mode int) bool {
	return NormalizeTerminalMode(mode) == Terminal
}

func IsPTYTerminal(mode int) bool {
	return ipc.IsPTYTerminal(mode)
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

type WebConfig struct {
	EnableHTTPS    bool   `yaml:"enable_https" json:"enable_https"`
	ForceHTTPS     bool   `yaml:"force_https" json:"force_https"`
	PrivateKeyPath string `yaml:"private_key_path" json:"private_key_path"`
	PublicKeyPath  string `yaml:"public_key_path" json:"public_key_path"`
}

// 未在文件里出现的键保留默认值, 出现的键覆盖.
func (c *WebConfig) UnmarshalYAML(value *yaml.Node) error {
	*c = defaultConfig.Web
	return value.Decode((*webConfigYAML)(c))
}

type webConfigYAML WebConfig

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
	*c = defaultConfig.Metrics
	return value.Decode((*metricsConfigYAML)(c))
}

type metricsConfigYAML MetricsConfig

type PowConfig struct {
	Enabled          bool `yaml:"enabled"`
	Steps            int  `yaml:"steps"`
	TimestampMaxSkew int  `yaml:"timestamp_max_skew"`
}

func (c *PowConfig) UnmarshalYAML(value *yaml.Node) error {
	*c = defaultConfig.Pow
	return value.Decode((*powConfigYAML)(c))
}

type powConfigYAML PowConfig

type AuthUser struct {
	User           string   `yaml:"user"`
	Pass           string   `yaml:"pass"`
	Perm           int      `yaml:"perm"`
	AllowInstances []string `yaml:"allow_instances,omitempty"`
	AllowGroups    []string `yaml:"allow_groups,omitempty"`
}
