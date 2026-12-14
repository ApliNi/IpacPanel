package config

import (
	"fmt"
	"strings"
	"testing"

	"IpacPanel/daemon/version"

	"gopkg.in/yaml.v3"
)

func unmarshalPowConfigYAML(t *testing.T, data string) PowConfig {
	t.Helper()
	var cfg Config
	if err := yaml.Unmarshal([]byte(data), &cfg); err != nil {
		t.Fatalf("解析 YAML 失败: %v", err)
	}
	return cfg.Pow
}

func TestPowConfigDefaults(t *testing.T) {
	pow := unmarshalPowConfigYAML(t, "pow: {}\n")
	if !pow.Enabled {
		t.Fatal("默认应启用 POW")
	}
	if pow.Steps != 1250000 {
		t.Fatalf("Steps = %d, want 1250000", pow.Steps)
	}
	if pow.TimestampMaxSkew != 60 {
		t.Fatalf("TimestampMaxSkew = %d, want 60", pow.TimestampMaxSkew)
	}
}

func TestPowConfigPartial(t *testing.T) {
	pow := unmarshalPowConfigYAML(t, "pow:\n  enabled: false\n  steps: 2000000\n")
	if pow.Enabled {
		t.Fatal("enabled 应为 false")
	}
	if pow.Steps != 2000000 {
		t.Fatalf("Steps = %d, want 2000000", pow.Steps)
	}
	if pow.TimestampMaxSkew != 60 {
		t.Fatalf("TimestampMaxSkew = %d, want 60", pow.TimestampMaxSkew)
	}
}

func TestNormalizePowConfig(t *testing.T) {
	cases := []struct {
		name string
		in   PowConfig
		want PowConfig
	}{
		{
			name: "低于下限",
			in:   PowConfig{Enabled: true, Steps: 1, TimestampMaxSkew: 10},
			want: PowConfig{Enabled: true, Steps: 100000, TimestampMaxSkew: 10},
		},
		{
			name: "高于上限",
			in:   PowConfig{Enabled: true, Steps: 99999999, TimestampMaxSkew: 9999},
			want: PowConfig{Enabled: true, Steps: 5000000, TimestampMaxSkew: 300},
		},
		{
			name: "零值回落默认",
			in:   PowConfig{Enabled: true, Steps: 0, TimestampMaxSkew: 0},
			want: PowConfig{Enabled: true, Steps: 1250000, TimestampMaxSkew: 60},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizePowConfig(tc.in); got != tc.want {
				t.Fatalf("NormalizePowConfig = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestValidatePowConfig(t *testing.T) {
	valid := PowConfig{Enabled: true, Steps: 1250000, TimestampMaxSkew: 60}
	if err := ValidatePowConfig(valid); err != nil {
		t.Fatalf("合法配置校验失败: %v", err)
	}
	if err := ValidatePowConfig(PowConfig{Enabled: true, Steps: 100000, TimestampMaxSkew: 10}); err != nil {
		t.Fatalf("边界配置校验失败: %v", err)
	}
	if err := ValidatePowConfig(PowConfig{Enabled: true, Steps: 5000000, TimestampMaxSkew: 300}); err != nil {
		t.Fatalf("边界配置校验失败: %v", err)
	}

	invalid := []struct {
		name    string
		pow     PowConfig
		wantSub string
	}{
		{name: "steps 过小", pow: PowConfig{Enabled: true, Steps: 99999, TimestampMaxSkew: 60}, wantSub: "STEPS"},
		{name: "steps 过大", pow: PowConfig{Enabled: true, Steps: 5000001, TimestampMaxSkew: 60}, wantSub: "STEPS"},
		{name: "skew 过小", pow: PowConfig{Enabled: true, Steps: 1250000, TimestampMaxSkew: 9}, wantSub: "TIMESTAMP MAX SKEW"},
		{name: "skew 过大", pow: PowConfig{Enabled: true, Steps: 1250000, TimestampMaxSkew: 301}, wantSub: "TIMESTAMP MAX SKEW"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePowConfig(tc.pow)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误 = %v, 应包含 %q", err, tc.wantSub)
			}
		})
	}
}

func TestNewDefaultConfigPow(t *testing.T) {
	pow := NewDefaultConfig().Pow
	if !pow.Enabled || pow.Steps != 1250000 || pow.TimestampMaxSkew != 60 {
		t.Fatalf("默认 POW 配置错误: %+v", pow)
	}
}

func TestLegacyPowWork(t *testing.T) {
	cases := []struct {
		name       string
		taskCount  int
		difficulty int
		want       int64
	}{
		{name: "旧默认值", taskCount: 24, difficulty: 3, want: 24 * 4096},
		{name: "识别上限", taskCount: 128, difficulty: 5, want: 128 * 1048576},
		{name: "越界值夹紧", taskCount: 9999, difficulty: 99, want: 128 * 1048576},
		{name: "非正数夹紧", taskCount: 0, difficulty: 0, want: 16},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := legacyPowWork(tc.taskCount, tc.difficulty); got != tc.want {
				t.Fatalf("legacyPowWork(%d, %d) = %d, want %d", tc.taskCount, tc.difficulty, got, tc.want)
			}
		})
	}
}

func TestMigrateLegacyPowConfig(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	cases := []struct {
		name   string
		legacy *legacyPowConfig
		want   int
	}{
		{
			name:   "旧默认值对应默认步数",
			legacy: &legacyPowConfig{TaskCount: intPtr(24), Difficulty: intPtr(3)},
			want:   defaultConfig.Pow.Steps,
		},
		{
			name:   "计算量降低时等比缩小",
			legacy: &legacyPowConfig{TaskCount: intPtr(8), Difficulty: intPtr(3)},
			want:   416666,
		},
		{
			name:   "计算量上限夹紧到最大步数",
			legacy: &legacyPowConfig{TaskCount: intPtr(128), Difficulty: intPtr(5)},
			want:   maxPowSteps,
		},
		{
			name:   "计算量下限夹紧到最小步数",
			legacy: &legacyPowConfig{TaskCount: intPtr(1), Difficulty: intPtr(1)},
			want:   minPowSteps,
		},
		{
			name:   "缺少 difficulty 按旧默认值补足",
			legacy: &legacyPowConfig{TaskCount: intPtr(24)},
			want:   defaultConfig.Pow.Steps,
		},
		{
			name:   "已存在 steps 时不再换算",
			legacy: &legacyPowConfig{TaskCount: intPtr(1), Difficulty: intPtr(1), Steps: intPtr(2000000)},
			want:   defaultConfig.Pow.Steps,
		},
		{
			name:   "无旧版字段时保持默认值",
			legacy: &legacyPowConfig{},
			want:   defaultConfig.Pow.Steps,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pow := PowConfig{Enabled: true, Steps: defaultConfig.Pow.Steps, TimestampMaxSkew: defaultConfig.Pow.TimestampMaxSkew}
			migrateLegacyPowConfig(&pow, tc.legacy)
			if pow.Steps != tc.want {
				t.Fatalf("Steps = %d, want %d", pow.Steps, tc.want)
			}
			if pow.TimestampMaxSkew != defaultConfig.Pow.TimestampMaxSkew {
				t.Fatalf("TimestampMaxSkew = %d, 迁移不应改动时间窗口", pow.TimestampMaxSkew)
			}
		})
	}
}

func TestMigrateLegacyPowConfigNilInputs(t *testing.T) {
	pow := PowConfig{Enabled: true, Steps: defaultConfig.Pow.Steps, TimestampMaxSkew: defaultConfig.Pow.TimestampMaxSkew}
	migrateLegacyPowConfig(&pow, nil)
	migrateLegacyPowConfig(nil, &legacyPowConfig{TaskCount: new(int)})
	if pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("Steps = %d, nil 输入不应改动配置", pow.Steps)
	}
}

// TestPowConfigUpgradeFromLegacy 模拟从旧版配置升级, 迁移后必须能通过校验并保持 POW 可用.
func TestPowConfigUpgradeFromLegacy(t *testing.T) {
	data := []byte(`data_version: 2
web_title: IpacPanel
pow:
  enabled: true
  task_count: 8
  difficulty: 4
  timestamp_max_skew: 3600
`)
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析旧版配置失败: %v", err)
	}
	if legacy == nil || legacy.TaskCount == nil || *legacy.TaskCount != 8 {
		t.Fatalf("未读取到旧版 POW 字段: %+v", legacy)
	}
	if cfg.Pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("解析阶段 Steps = %d, 应为默认值 %d", cfg.Pow.Steps, defaultConfig.Pow.Steps)
	}

	migrated := migrateConfig(cfg, legacy)
	if migrated.DataVersion != version.ControllerDataVersion {
		t.Fatalf("DataVersion = %d, want %d", migrated.DataVersion, version.ControllerDataVersion)
	}
	if !migrated.Pow.Enabled {
		t.Fatal("迁移不应关闭 POW")
	}
	pow := NormalizePowConfig(migrated.Pow)
	if pow.Steps == defaultConfig.Pow.Steps {
		t.Fatalf("Steps = %d, 应从 task_count/difficulty 换算", pow.Steps)
	}
	if err := ValidatePowConfig(pow); err != nil {
		t.Fatalf("迁移后配置校验失败: %v", err)
	}

	written, err := marshalPersistedConfig(migrated)
	if err != nil {
		t.Fatalf("序列化配置失败: %v", err)
	}
	text := string(written)
	for _, legacyKey := range []string{"task_count", "difficulty"} {
		if strings.Contains(text, legacyKey) {
			t.Fatalf("写回配置仍包含旧版字段 %q:\n%s", legacyKey, text)
		}
	}
	if !strings.Contains(text, fmt.Sprintf("steps: %d", pow.Steps)) {
		t.Fatalf("写回配置缺少 steps: %d:\n%s", pow.Steps, text)
	}
	if !strings.Contains(text, fmt.Sprintf("data_version: %d", version.ControllerDataVersion)) {
		t.Fatalf("写回配置未更新 data_version:\n%s", text)
	}
}

// TestPowConfigMigrationVersionGate 校验版本号已是最新时不再按旧版字段换算.
func TestPowConfigMigrationVersionGate(t *testing.T) {
	data := []byte(fmt.Sprintf(`data_version: %d
pow:
  enabled: true
  task_count: 8
  difficulty: 4
`, version.ControllerDataVersion))
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	migrated := migrateConfig(cfg, legacy)
	if migrated.Pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("Steps = %d, 最新版本配置不应触发迁移", migrated.Pow.Steps)
	}
}

// TestPowConfigUpgradeKeepsDisabled 校验旧版关闭 POW 的配置在迁移后仍然关闭.
func TestPowConfigUpgradeKeepsDisabled(t *testing.T) {
	data := []byte(`data_version: 2
pow:
  enabled: false
  task_count: 24
  difficulty: 3
  timestamp_max_skew: 90
`)
	cfg, legacy, err := unmarshalPersistedConfig(data)
	if err != nil {
		t.Fatalf("解析旧版配置失败: %v", err)
	}
	migrated := migrateConfig(cfg, legacy)
	if migrated.Pow.Enabled {
		t.Fatal("迁移不应重新启用 POW")
	}
	if migrated.Pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("Steps = %d, want %d", migrated.Pow.Steps, defaultConfig.Pow.Steps)
	}
}
