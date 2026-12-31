package config

import (
	"encoding/json"

	"github.com/goccy/go-yaml"
)

// MetricsConfig 只控制 Prometheus 指标出口；缺省启用，不影响其他监控或告警。
type MetricsConfig struct {
	HostEnabled       bool `yaml:"hostEnabled" json:"hostEnabled"`
	ContainersEnabled bool `yaml:"containersEnabled" json:"containersEnabled"`
}

// metricsConfigInput 用指针区分未填写与显式关闭，以便补默认值。
type metricsConfigInput struct {
	HostEnabled        *bool `yaml:"hostEnabled" json:"hostEnabled"`
	ContainersEnabled  *bool `yaml:"containersEnabled" json:"containersEnabled"`
	HostDisabled       *bool `yaml:"hostDisabled" json:"hostDisabled"`
	ContainersDisabled *bool `yaml:"containersDisabled" json:"containersDisabled"`
}

// UnmarshalJSON 兼容旧 disabled 字段；新字段优先，显式 false 不使用缺省值。
func (c *MetricsConfig) UnmarshalJSON(data []byte) error {
	var input metricsConfigInput
	if err := json.Unmarshal(data, &input); err != nil {
		return err
	}
	c.applyInput(input)
	return nil
}

// UnmarshalYAML 解析指标配置，兼容旧的 *Disabled 字段。
func (c *MetricsConfig) UnmarshalYAML(data []byte) error {
	var input metricsConfigInput
	if err := yaml.Unmarshal(data, &input); err != nil {
		return err
	}
	c.applyInput(input)
	return nil
}

// applyInput 以默认值为基础应用输入，新的 *Enabled 字段优先于旧的 *Disabled。
func (c *MetricsConfig) applyInput(input metricsConfigInput) {
	*c = defaultMetricsConfig()
	if input.HostEnabled != nil {
		c.HostEnabled = *input.HostEnabled
	} else if input.HostDisabled != nil {
		c.HostEnabled = !*input.HostDisabled
	}
	if input.ContainersEnabled != nil {
		c.ContainersEnabled = *input.ContainersEnabled
	} else if input.ContainersDisabled != nil {
		c.ContainersEnabled = !*input.ContainersDisabled
	}
}

// migrateMetrics 将兼容解码后的旧指标开关以 enabled 字段重新持久化。
func migrateMetrics(conf *Config, data []byte) bool {
	var input struct {
		Metrics *metricsConfigInput `yaml:"metrics"`
	}
	if err := yaml.Unmarshal(data, &input); err != nil || input.Metrics == nil || conf.Metrics == nil {
		return false
	}
	return input.Metrics.HostDisabled != nil || input.Metrics.ContainersDisabled != nil
}

// ─── 辅助函数 ───

// defaultMetricsConfig 返回默认指标配置，主机与容器指标均启用。
func defaultMetricsConfig() MetricsConfig {
	return MetricsConfig{HostEnabled: true, ContainersEnabled: true}
}
