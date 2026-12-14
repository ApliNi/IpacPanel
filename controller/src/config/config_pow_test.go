package config

import (
	"strings"
	"testing"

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

// TestPowConfigIgnoresLegacyKeys 校验旧版 task_count/difficulty 不再读取, 直接使用新默认步数.
func TestPowConfigIgnoresLegacyKeys(t *testing.T) {
	pow := unmarshalPowConfigYAML(t, `pow:
  enabled: false
  task_count: 8
  difficulty: 4
  timestamp_max_skew: 90
`)
	if pow.Enabled {
		t.Fatal("enabled 应保留 false")
	}
	if pow.Steps != defaultConfig.Pow.Steps {
		t.Fatalf("Steps = %d, want 默认值 %d", pow.Steps, defaultConfig.Pow.Steps)
	}
	if pow.TimestampMaxSkew != 90 {
		t.Fatalf("TimestampMaxSkew = %d, want 90", pow.TimestampMaxSkew)
	}
	if err := ValidatePowConfig(NormalizePowConfig(pow)); err != nil {
		t.Fatalf("旧版配置解码后校验失败: %v", err)
	}
}
