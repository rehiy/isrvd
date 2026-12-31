package notify

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/rehiy/libgo/certify"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

const (
	// faultPollInterval 是容器与服务故障的检查间隔。
	faultPollInterval = 30 * time.Second
	// faultProbeTimeout 是每类故障单轮检查的总超时。
	faultProbeTimeout = 20 * time.Second
	// containerInspectTimeout 是查询单个容器的超时。
	containerInspectTimeout = 5 * time.Second
	// certPollInterval 是证书到期的检查间隔。
	certPollInterval = time.Hour
	// certReminderInterval 是同一证书重复提醒的间隔。
	certReminderInterval = 24 * time.Hour
)

// CaddyCert 是从 Caddy 获取的已解析证书状态。无法计算身份的 PEM 使用空 AlertKey。
type CaddyCert struct {
	Key      string
	AlertKey string
	Subject  string
	NotAfter *time.Time
}

// FaultSources 由服务生命周期注入已初始化的客户端，不在告警层创建连接。
type FaultSources struct {
	DockerKey string `json:"-"` // 数据源地址，重载切换后不复用旧来源的去重状态
	CaddyKey  string `json:"-"`
	ApisixKey string `json:"-"`
	Docker    interface {
		ContainerList(context.Context, bool, ...string) ([]container.Summary, error)
		ContainerInspect(context.Context, string) (container.InspectResponse, error)
	} `json:"-"`
	Caddy  CaddyFaultSource  `json:"-"`
	Apisix ApisixFaultSource `json:"-"`
	// Gateways 读取当前代际的可用客户端；网关恢复不需要重启检测器。
	Gateways func() (CaddyFaultSource, ApisixFaultSource) `json:"-"`
}

// CaddyFaultSource 提供 Caddy 证书信息。
type CaddyFaultSource interface {
	CertList(context.Context) ([]CaddyCert, bool, error)
}

// ApisixFaultSource 提供 APISIX 证书信息。
type ApisixFaultSource interface {
	SSLList(context.Context) ([]apisix.SSL, error)
}

// FaultWatcher 独立于监控日志的应用故障检测器。
// 去重状态仅由当前检测协程访问，重载时由新实例继承。
type FaultWatcher struct {
	options      config.FaultAlertConfig
	sources      FaultSources
	containers   map[string]*containerFaultState
	certificates map[string]*certificateFaultState
	webhooks     []*config.WebhookConfig
	cancel       context.CancelFunc
	done         chan struct{}
	wake         chan struct{}
}

// NewFaultWatcher 在前一实例已停止后继承其去重状态。
func NewFaultWatcher(cfg *config.NotifyConfig, sources FaultSources, previous *FaultWatcher) *FaultWatcher {
	var events *config.FaultAlertConfig
	if cfg != nil {
		events = cfg.Events
	}
	w := &FaultWatcher{
		options:  config.FaultAlertNormalize(events),
		sources:  sources,
		webhooks: snapshotWebhooks(cfg),
	}
	if previous == nil {
		w.containers = make(map[string]*containerFaultState)
		w.certificates = make(map[string]*certificateFaultState)
		return w
	}
	w.containers, w.certificates = previous.containers, previous.certificates
	if !w.options.ContainerEnabled || len(w.webhooks) == 0 || previous.sources.DockerKey != sources.DockerKey {
		clear(w.containers)
	}
	for key := range w.certificates {
		if !w.options.CertificateEnabled || len(w.webhooks) == 0 ||
			(strings.HasPrefix(key, "caddy:") && previous.sources.CaddyKey != sources.CaddyKey) ||
			(strings.HasPrefix(key, "apisix:") && previous.sources.ApisixKey != sources.ApisixKey) {
			delete(w.certificates, key)
		}
	}
	return w
}

// Start 启动检测；未开启的类型不调用对应外部服务。
// Start/Stop 由 App 的服务生命周期串行调用。
func (w *FaultWatcher) Start(ctx context.Context) {
	if w.cancel != nil || len(w.webhooks) == 0 || (!w.options.ContainerEnabled && !w.options.CertificateEnabled) {
		return
	}
	ctx, w.cancel = context.WithCancel(ctx)
	w.done = make(chan struct{})
	w.wake = make(chan struct{}, 1)
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(faultPollInterval)
		defer ticker.Stop()
		var nextCaddy, nextApisix time.Time
		pollDocker := true
		for ctx.Err() == nil {
			now := time.Now()
			if pollDocker && w.options.ContainerEnabled && w.sources.Docker != nil {
				w.pollContainers(ctx, now)
			}
			if w.options.CertificateEnabled && ctx.Err() == nil {
				caddy, apisix := w.sources.Caddy, w.sources.Apisix
				if w.sources.Gateways != nil {
					caddy, apisix = w.sources.Gateways()
				}
				if caddy != nil && !now.Before(nextCaddy) {
					w.pollCaddyCertificates(ctx, now, caddy)
					nextCaddy = now.Add(certPollInterval)
				}
				if apisix != nil && !now.Before(nextApisix) && ctx.Err() == nil {
					w.pollApisixCertificates(ctx, now, apisix)
					nextApisix = now.Add(certPollInterval)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pollDocker = true
			case <-w.wake:
				pollDocker = false
			}
		}
	}()
}

// Wake 让新可用的证书来源立即可见，无需重启监视器。
// 与 Start、Stop 一样，由串行的服务生命周期调用。
func (w *FaultWatcher) Wake() {
	if w == nil || w.wake == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Stop 取消检测并等待当前探测退出，重载时不留下重复检测协程。
func (w *FaultWatcher) Stop() {
	if w.cancel != nil {
		w.cancel()
		<-w.done
		w.cancel = nil
	}
}

// pollContainers 检查全部容器的故障，并清理已消失容器的状态。
func (w *FaultWatcher) pollContainers(parent context.Context, now time.Time) {
	ctx, cancel := context.WithTimeout(parent, faultProbeTimeout)
	list, err := w.sources.Docker.ContainerList(ctx, true)
	cancel()
	if err != nil {
		if parent.Err() == nil {
			logman.Warn("fault watcher: list containers failed", "error", err)
		}
		return // 查询失败不视为故障解除或容器消失
	}
	seen := make(map[string]bool, len(list))
	for _, item := range list {
		if parent.Err() != nil {
			return
		}
		if item.Labels["isrvd.notify.ignore"] == "true" {
			continue
		}
		seen[item.ID] = true // 详情查询失败仍保留旧告警状态。
		ctx, cancel := context.WithTimeout(parent, containerInspectTimeout)
		info, err := w.sources.Docker.ContainerInspect(ctx, item.ID)
		cancel()
		if err != nil || info.ContainerJSONBase == nil || info.State == nil {
			continue
		}
		if parent.Err() != nil {
			return
		}
		w.checkContainer(item.ID, strings.TrimPrefix(info.Name, "/"), info, now)
	}
	for id := range w.containers {
		if !seen[id] {
			delete(w.containers, id) // 删除/排除容器不发送恢复通知
		}
	}
}

// restartSample 是某一时刻观测到的重启次数。
type restartSample struct {
	at    time.Time
	count int
}

// containerFaultState 保存一个容器的重启计数与告警状态。
type containerFaultState struct {
	lastRestarts int
	restarts     []restartSample
	firing       bool
}

// checkContainer 依据健康状态与重启次数更新单个容器的告警。
func (w *FaultWatcher) checkContainer(id, name string, info container.InspectResponse, now time.Time) {
	previous := w.containers[id]
	if previous == nil {
		previous = &containerFaultState{lastRestarts: info.RestartCount}
		w.containers[id] = previous
	}
	if info.RestartCount < previous.lastRestarts {
		previous.restarts = nil
	} else if delta := info.RestartCount - previous.lastRestarts; delta > 0 {
		previous.restarts = append(previous.restarts, restartSample{at: now, count: delta})
	}
	previous.lastRestarts = info.RestartCount
	windowStart := now.Add(-time.Duration(w.options.RestartWindow) * time.Second)
	count := 0
	kept := previous.restarts[:0]
	for _, sample := range previous.restarts {
		if sample.at.After(windowStart) {
			kept = append(kept, sample)
			count += sample.count
		}
	}
	previous.restarts = kept
	fault := ""
	state := info.State
	switch {
	case state.Restarting || state.Status == "restarting":
		fault = "restarting"
	case state.Status == "dead":
		fault = "dead"
	case !state.Running && state.OOMKilled:
		fault = "oom"
	case state.Status == "exited" && state.ExitCode != 0 && state.ExitCode != 137 && state.ExitCode != 143:
		fault = "exit"
	case state.Running && !state.Paused && state.Health != nil && state.Health.Status == "unhealthy":
		fault = "unhealthy"
	case state.Running && !state.Paused && count >= w.options.RestartThreshold:
		fault = "restarts"
	}
	if fault == "" && (!state.Running || state.Paused || (state.Health != nil && state.Health.Status != "healthy")) {
		return
	}
	if previous.firing == (fault != "") {
		return
	}
	previous.firing = fault != ""
	evt := &Event{Data: map[string]any{"containerId": id, "containerName": name, "reason": fault,
		"exitCode": state.ExitCode, "restartCount": count, "restartWindow": w.options.RestartWindow}}
	if previous.firing {
		label := map[string]string{"restarting": "正在反复重启", "dead": "无法运行", "oom": "因内存不足退出",
			"exit": "异常退出", "unhealthy": "健康检查失败", "restarts": "频繁重启"}[fault]
		evt.Event, evt.Level = "container.alert", "warning"
		evt.Title = fmt.Sprintf("容器 %s%s", name, label)
		evt.Message = fmt.Sprintf("容器 %s%s；退出码 %d，最近 %d 秒检测到 %d 次重启", name, label, state.ExitCode, w.options.RestartWindow, count)
	} else {
		evt.Event, evt.Level = "container.recover", "info"
		evt.Title = fmt.Sprintf("容器 %s已恢复", name)
		evt.Message = "容器已恢复运行，未检测到异常或频繁重启"
	}
	sendTo(w.webhooks, "container:"+id, evt)
}

// pollCaddyCertificates 检查 Caddy 证书到期时间，查询失败时保留现有告警。
func (w *FaultWatcher) pollCaddyCertificates(parent context.Context, now time.Time, source CaddyFaultSource) {
	ctx, cancel := context.WithTimeout(parent, faultProbeTimeout)
	list, complete, err := source.CertList(ctx)
	cancel()
	if parent.Err() != nil {
		return
	}
	if err != nil {
		logman.Warn("fault watcher: list Caddy certificates failed", "error", err)
		return
	}
	certs := make([]certificateExpiry, 0, len(list))
	for _, cert := range list {
		key := cert.AlertKey
		id := cert.Key
		if id == "" {
			id = key
		}
		expiry := certificateExpiry{id: id, key: key, subject: cert.Subject}
		if cert.NotAfter != nil {
			expiry.notAfter = *cert.NotAfter
		}
		certs = append(certs, expiry)
	}
	w.checkCertificates("caddy", certs, now, complete)
}

// pollApisixCertificates 检查 APISIX 证书到期时间，查询失败时保留现有告警。
func (w *FaultWatcher) pollApisixCertificates(parent context.Context, now time.Time, source ApisixFaultSource) {
	ctx, cancel := context.WithTimeout(parent, faultProbeTimeout)
	list, err := source.SSLList(ctx)
	cancel()
	if parent.Err() != nil {
		return
	}
	if err != nil {
		logman.Warn("fault watcher: list APISIX certificates failed", "error", err)
		return
	}
	certs := make([]certificateExpiry, 0, len(list))
	for _, ssl := range list {
		if ssl.Status != nil && *ssl.Status == 0 {
			continue
		}
		if cert := certify.PEMParse([]byte(ssl.Cert)); cert != nil {
			certs = append(certs, certificateExpiry{id: ssl.ID, subject: strings.Join(ssl.Snis, ", "), notAfter: cert.NotAfter})
		} else {
			certs = append(certs, certificateExpiry{id: ssl.ID})
		}
	}
	w.checkCertificates("apisix", certs, now, true)
}

// certificateExpiry 是一张待检查证书的标识与到期时间。
type certificateExpiry struct {
	id       string
	key      string // Caddy 去重标识独立于供 API 使用的列表下标
	subject  string
	notAfter time.Time
}

// certificateFaultState 保存一张证书上次告警的级别与时间。
type certificateFaultState struct {
	notAfter time.Time
	lastSent time.Time
	level    string
}

// checkCertificates 更新证书到期告警；列表不完整时不把缺失的证书视为已移除。
func (w *FaultWatcher) checkCertificates(provider string, certs []certificateExpiry, now time.Time, complete bool) {
	// 同身份的多张证书按最早到期的一张判断，避免互相覆盖告警状态。
	seen := make(map[string]certificateExpiry, len(certs))
	unreadablePEM := false
	for _, cert := range certs {
		if provider == "caddy" && cert.key == "" && cert.notAfter.IsZero() {
			// 无法解析的 PEM 没有稳定身份，不能通过列表下标关联旧证书。
			unreadablePEM = true
			continue
		}
		identity := cert.key
		if identity == "" {
			identity = cert.id
		}
		key := provider + ":" + identity
		if previous, ok := seen[key]; !ok || (!cert.notAfter.IsZero() && (previous.notAfter.IsZero() ||
			cert.notAfter.Before(previous.notAfter) || (cert.notAfter.Equal(previous.notAfter) && cert.id < previous.id))) {
			seen[key] = cert
		}
	}
	for key, cert := range seen {
		if cert.notAfter.IsZero() {
			continue
		}
		old := w.certificates[key]
		days := int(math.Ceil(cert.notAfter.Sub(now).Hours() / 24))
		data := map[string]any{"provider": provider, "certificateId": cert.id, "subject": cert.subject,
			"notAfter": cert.notAfter.UTC().Format(time.RFC3339), "daysRemaining": days}
		if cert.notAfter.After(now.Add(time.Duration(w.options.CertificateDays) * 24 * time.Hour)) {
			// 身份不明的 PEM 可能是同身份的旧证书，暂缓恢复以免掩盖其告警。
			if old != nil && !(unreadablePEM && strings.HasPrefix(key, "caddy:pem:")) {
				delete(w.certificates, key)
				sendTo(w.webhooks, "certificate:"+key, &Event{Event: "certificate.recover", Level: "info", Title: fmt.Sprintf("%s 证书 %s有效期已恢复", provider, cert.subject),
					Message: "证书有效期已超过提前告警阈值", Data: data})
			}
			continue
		}
		level, description := "warning", fmt.Sprintf("将在 %d 天内到期", days)
		if !cert.notAfter.After(now) {
			level, description = "critical", "已过期"
		}
		if old != nil && old.notAfter.Equal(cert.notAfter) && old.level == level && now.Sub(old.lastSent) < certReminderInterval {
			continue
		}
		w.certificates[key] = &certificateFaultState{notAfter: cert.notAfter, lastSent: now, level: level}
		sendTo(w.webhooks, "certificate:"+key, &Event{Event: "certificate.alert", Level: level, Title: fmt.Sprintf("%s 证书 %s%s", provider, cert.subject, description),
			Message: fmt.Sprintf("证书%s，到期时间 %s", description, cert.notAfter.UTC().Format(time.RFC3339)), Data: data})
	}
	if !complete {
		return
	}
	for key := range w.certificates {
		if unreadablePEM && strings.HasPrefix(key, "caddy:pem:") {
			continue // 保留无法确认是否仍存在的旧 PEM 状态。
		}
		if _, ok := seen[key]; strings.HasPrefix(key, provider+":") && !ok {
			delete(w.certificates, key)
		}
	}
}
