package notify

import (
	"fmt"

	"isrvd/server/config"
)

// WebhooksAvailable 检查配置中是否存在可用的 Webhook 地址。
func WebhooksAvailable(cfg *config.NotifyConfig) bool {
	for _, hook := range snapshotWebhooks(cfg) {
		if _, err := validateWebhookURL(hook.URL); err == nil {
			return true
		}
	}
	return false
}

// EventSend 通过已有的有界 Webhook 队列发送事件。
func EventSend(cfg *config.NotifyConfig, key string, event *Event) {
	sendTo(snapshotWebhooks(cfg), key, event)
}

// JobFailureNotifier 为当前调度器捕获配置快照，每次失败执行仅发送一次通知。
// 不发送脚本正文、输出或错误详情，避免通过通知渠道泄露凭据。
func JobFailureNotifier(cfg *config.NotifyConfig) func(string, string, string, int64) {
	enabled := cfg != nil && cfg.Events != nil && cfg.Events.CronEnabled
	hooks := snapshotWebhooks(cfg)
	return func(jobID, jobName, runID string, duration int64) {
		if !enabled {
			return
		}
		sendTo(hooks, "", &Event{Event: "cron.failed", Level: "warning", Title: fmt.Sprintf("计划任务 %s执行失败", jobName),
			Message: "请在计划任务执行历史中查看失败原因", Data: map[string]any{
				"jobId": jobID, "jobName": jobName, "runId": runID, "duration": duration,
			}})
	}
}
