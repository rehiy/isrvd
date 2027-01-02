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
}

// UnmarshalJSON 解析当前指标配置，显式 false 不使用缺省值。
func (c *MetricsConfig) UnmarshalJSON(data []byte) error {
	var input metricsConfigInput
	if err := json.Unmarshal(data, &input); err != nil {
		return err
	}
	c.applyInput(input)
	return nil
}

// UnmarshalYAML 解析当前指标配置。
func (c *MetricsConfig) UnmarshalYAML(data []byte) error {
	var input metricsConfigInput
	if err := yaml.Unmarshal(data, &input); err != nil {
		return err
	}
	c.applyInput(input)
	return nil
}

// applyInput 以默认值为基础应用输入。
func (c *MetricsConfig) applyInput(input metricsConfigInput) {
	*c = defaultMetricsConfig()
	if input.HostEnabled != nil {
		c.HostEnabled = *input.HostEnabled
	}
	if input.ContainersEnabled != nil {
		c.ContainersEnabled = *input.ContainersEnabled
	}
}

// ─── 辅助函数 ───

// defaultMetricsConfig 返回默认指标配置，主机与容器指标均启用。
func defaultMetricsConfig() MetricsConfig {
	return MetricsConfig{HostEnabled: true, ContainersEnabled: true}
}
