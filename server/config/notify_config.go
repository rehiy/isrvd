package config

import (
	"errors"
	"fmt"
)

// ErrInvalidNotifyConfig 表示提交的应用故障告警阈值无效。
var ErrInvalidNotifyConfig = errors.New("故障告警配置无效")

// 故障告警参数的取值范围与默认值；时间窗口单位为秒，证书到期提醒单位为天。
const (
	restartThresholdMin     = 1
	restartThresholdMax     = 10000
	restartThresholdDefault = 3
	restartWindowMin        = 30
	restartWindowMax        = 86400
	restartWindowDefault    = 300
	certificateDaysMin      = 1
	certificateDaysMax      = 3650
	certificateDaysDefault  = 14
)

// 告警通知配置
type NotifyConfig struct {
	Webhooks []*WebhookConfig  `yaml:"webhooks" json:"webhooks"`       // Webhook 通道列表
	Rules    []*AlertRule      `yaml:"rules" json:"rules"`             // 资源告警规则
	Events   *FaultAlertConfig `yaml:"events,omitempty" json:"events"` // 应用故障告警配置
}

// FaultAlertConfig 应用故障告警，默认关闭；检测独立于监控日志采集。
type FaultAlertConfig struct {
	ContainerEnabled   bool `yaml:"containerEnabled" json:"containerEnabled"`     // 容器异常、健康检查失败和频繁重启
	CronEnabled        bool `yaml:"cronEnabled" json:"cronEnabled"`               // 计划任务执行失败
	CertificateEnabled bool `yaml:"certificateEnabled" json:"certificateEnabled"` // 网关证书到期
	NodeEnabled        bool `yaml:"nodeEnabled" json:"nodeEnabled"`               // 中控受管节点离线与恢复
	RestartThreshold   int  `yaml:"restartThreshold" json:"restartThreshold"`     // 窗口内重启次数，默认 3
	RestartWindow      int  `yaml:"restartWindow" json:"restartWindow"`           // 重启统计窗口（秒），默认 300
	CertificateDays    int  `yaml:"certificateDays" json:"certificateDays"`       // 证书提前告警天数，默认 14
}

// WebhookConfig 单个 Webhook 通道。
// 后端统一发送通用 JSON；Template 非空时按其渲染后再发送，
// 用于适配钉钉、飞书、企业微信等各自的消息格式，模板由前端预置填充。
type WebhookConfig struct {
	Name     string `yaml:"name" json:"name"`         // 通道名称
	URL      string `yaml:"url" json:"url"`           // 接收地址
	Template string `yaml:"template" json:"template"` // 请求体模板，留空则发送通用 JSON
}

// AlertRule 资源告警规则。
// Metric 取值：cpu / memory / disk；Threshold 为百分比阈值；
// Duration 表示连续超阈值的采集次数，达到后才触发，用于抑制瞬时抖动。
// 触发时会推送到全部已配置通道。
type AlertRule struct {
	Metric    string  `yaml:"metric" json:"metric"`       // 监控指标
	Threshold float64 `yaml:"threshold" json:"threshold"` // 阈值（%）
	Duration  int     `yaml:"duration" json:"duration"`   // 连续超阈值次数
}

// ValidateNotifyUpdate 校验显式提交的应用故障告警；0 或缺省表示使用默认值。
func ValidateNotifyUpdate(value *NotifyConfig) error {
	if value == nil || value.Events == nil {
		return nil
	}
	events := value.Events
	if !validFaultAlertInput(events.RestartThreshold, restartThresholdMin, restartThresholdMax) ||
		!validFaultAlertInput(events.RestartWindow, restartWindowMin, restartWindowMax) ||
		!validFaultAlertInput(events.CertificateDays, certificateDaysMin, certificateDaysMax) {
		return fmt.Errorf("%w：重启次数为 %d–%d，窗口为 %d–%d 秒，证书提前天数为 %d–%d；0 使用默认值",
			ErrInvalidNotifyConfig, restartThresholdMin, restartThresholdMax, restartWindowMin, restartWindowMax, certificateDaysMin, certificateDaysMax)
	}
	return nil
}

// FaultAlertNormalize 兼容旧配置中的缺省或越界阈值；不自动开启告警。
func FaultAlertNormalize(events *FaultAlertConfig) FaultAlertConfig {
	var result FaultAlertConfig
	if events != nil {
		result = *events
	}
	result.RestartThreshold = normalizeFaultAlertValue(result.RestartThreshold, restartThresholdMin, restartThresholdMax, restartThresholdDefault)
	result.RestartWindow = normalizeFaultAlertValue(result.RestartWindow, restartWindowMin, restartWindowMax, restartWindowDefault)
	result.CertificateDays = normalizeFaultAlertValue(result.CertificateDays, certificateDaysMin, certificateDaysMax, certificateDaysDefault)
	return result
}

// normalizeNotify 保证应用故障配置完整，并保留旧配置的关闭状态。
func normalizeNotify(value *NotifyConfig) *NotifyConfig {
	result := &NotifyConfig{}
	if value != nil {
		*result = *value
	}
	events := FaultAlertNormalize(result.Events)
	result.Events = &events
	return result
}

// ─── 辅助函数 ───

// validFaultAlertInput 校验告警阈值，0 表示使用默认值。
func validFaultAlertInput(value, minValue, maxValue int) bool {
	return value == 0 || value >= minValue && value <= maxValue
}

// normalizeFaultAlertValue 将未填写或越界的告警阈值替换为默认值。
func normalizeFaultAlertValue(value, minValue, maxValue, defaultValue int) int {
	if value == 0 || !validFaultAlertInput(value, minValue, maxValue) {
		return defaultValue
	}
	return value
}
