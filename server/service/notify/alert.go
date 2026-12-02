package notify

import (
	"fmt"
	"math"
	"sync"

	"isrvd/server/config"
)

// 支持的资源指标
const (
	MetricCPU    = "cpu"
	MetricMemory = "memory"
	MetricDisk   = "disk"
)

// ruleState 记录单条规则的连续超阈值次数与当前是否处于告警中，
// 用于抑制瞬时抖动并避免重复推送。
type ruleState struct {
	exceed int
	firing bool
}

// HostAlerts 保存当前采集代的主机规则、发送通道及运行状态。
type HostAlerts struct {
	mu       sync.Mutex
	states   map[config.AlertRule]ruleState
	rules    []config.AlertRule
	webhooks []*config.WebhookConfig
}

// NewHostAlerts 继承仍存在的完整规则状态；规则删除、改动或全部停用时丢弃对应状态。
// 仅更换发送通道（甚至暂时无通道）不会重置仍启用的规则。装配应先停止旧采集器。
func NewHostAlerts(cfg *config.NotifyConfig, previous *HostAlerts) *HostAlerts {
	a := &HostAlerts{states: make(map[config.AlertRule]ruleState), webhooks: snapshotWebhooks(cfg)}
	if cfg == nil {
		return a
	}
	if previous != nil {
		previous.mu.Lock()
		defer previous.mu.Unlock()
	}
	for _, rule := range cfg.Rules {
		if rule == nil || !(rule.Threshold > 0) || math.IsInf(rule.Threshold, 0) {
			continue
		}
		if _, exists := a.states[*rule]; exists {
			continue
		}
		a.rules = append(a.rules, *rule)
		var state ruleState
		if previous != nil {
			state = previous.states[*rule]
		}
		a.states[*rule] = state
	}
	return a
}

// HostUsage 主机资源使用率，由监控采集数据换算而来
type HostUsage struct {
	CPUPercent    float64 // CPU 使用率（%）
	MemoryPercent float64 // 内存使用率（%）
	DiskPercent   float64 // 磁盘使用率（%）
}

// Check 按构造时的规则检查主机资源使用率，触发或恢复时发送告警。
func (a *HostAlerts) Check(usage *HostUsage) {
	if usage == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, rule := range a.rules {
		value := metricValue(rule.Metric, usage)
		if value < 0 || math.IsNaN(value) {
			continue
		}
		state := a.states[rule]
		if value >= rule.Threshold {
			if state.firing {
				continue
			}
			duration := max(rule.Duration, 1)
			state.exceed = min(state.exceed+1, duration)
			if state.exceed == duration {
				state.firing = publishAlert(a.webhooks, "resource:"+alertRuleKey(&rule), buildEvent("resource.alert", &rule, value))
			}
			a.states[rule] = state
		} else if !state.firing || publishAlert(a.webhooks, "resource:"+alertRuleKey(&rule), buildEvent("resource.recover", &rule, value)) {
			a.states[rule] = ruleState{}
		}
	}
}

// buildEvent 构造告警或恢复事件
func buildEvent(event string, rule *config.AlertRule, value float64) *Event {
	label := metricLabel(rule.Metric)
	level := "warning"
	if value >= 90 {
		level = "critical"
	}

	evt := &Event{
		Event:   event,
		Level:   level,
		Title:   fmt.Sprintf("%s %.1f%%，超过阈值 %.1f%%", label, value, rule.Threshold),
		Message: fmt.Sprintf("主机%s达到 %.1f%%，告警阈值 %.1f%%", label, value, rule.Threshold),
		Data: map[string]any{
			"metric":    rule.Metric,
			"value":     value,
			"threshold": rule.Threshold,
			"unit":      "%",
		},
	}
	if event == "resource.recover" {
		evt.Level = "info"
		evt.Title = fmt.Sprintf("%s已恢复至 %.1f%%", label, value)
		evt.Message = fmt.Sprintf("主机%s回落到 %.1f%%，低于告警阈值 %.1f%%", label, value, rule.Threshold)
	}
	return evt
}

// ─── 辅助函数 ───

// alertRuleKey 为同一规则的告警和恢复生成发送队列键。
func alertRuleKey(rule *config.AlertRule) string {
	return fmt.Sprintf("%s:%g:%d", rule.Metric, rule.Threshold, rule.Duration)
}

// metricValue 取指定指标的当前值，未知指标返回 -1
func metricValue(metric string, usage *HostUsage) float64 {
	switch metric {
	case MetricCPU:
		return usage.CPUPercent
	case MetricMemory:
		return usage.MemoryPercent
	case MetricDisk:
		return usage.DiskPercent
	default:
		return -1
	}
}

// metricLabel 指标中文名
func metricLabel(metric string) string {
	switch metric {
	case MetricCPU:
		return "CPU 使用率"
	case MetricMemory:
		return "内存使用率"
	case MetricDisk:
		return "磁盘使用率"
	default:
		return metric
	}
}
