// Package metrics 是指标统一读出口：本机与容器出口开关、网关指标透传与状态汇总。
package metrics

import (
	"context"
	"errors"
	"sync"
	"time"

	"isrvd/server/config"
	"isrvd/server/i18n"
	"isrvd/server/monitoring"
)

// 指标来源标识
const (
	SourceHost       = "host"
	SourceContainers = "containers"
	GatewayCaddy     = "caddy"
	GatewayApisix    = "apisix"
)

// ErrGatewayUnknown 表示请求的网关未配置。
var ErrGatewayUnknown = errors.New("未知的网关")

// source 一个可被抓取的网关指标来源，由网关所在模块登记；本包不感知具体网关。
type source struct {
	name    string
	url     string
	enabled func(ctx context.Context) (bool, error) // 查询网关指标是否已开启；网关管理服务不可用时为 nil
}

// Service 指标统一读出口：本机与容器出口开关、网关指标透传与状态汇总。
// 网关指标的开关由各网关模块自行修改，本服务不写入。
type Service struct {
	sources             []source
	containersAvailable bool
	localCollection     func() (CollectionStatus, CollectionStatus)
}

const statusTimeout = 5 * time.Second

// NewService 创建指标服务；网关通过 AddGateway 登记。
func NewService(containersAvailable bool, localCollection func() (CollectionStatus, CollectionStatus)) *Service {
	return &Service{
		containersAvailable: containersAvailable,
		localCollection:     localCollection,
	}
}

// AddGateway 登记一个已配置抓取地址的网关。enabled 必须响应 context 取消，为 nil 时仅报告抓取结果。
func (s *Service) AddGateway(name, url string, enabled func(ctx context.Context) (bool, error)) {
	s.sources = append(s.sources, source{name: name, url: url, enabled: enabled})
}

// Scrape 抓取指定网关的指标原文，原样返回。
func (s *Service) Scrape(ctx context.Context, gateway string) ([]byte, error) {
	src := s.find(gateway)
	if src == nil {
		return nil, ErrGatewayUnknown
	}
	return monitoring.FetchPrometheus(ctx, src.url)
}

// CollectionStatus 表示指标 API 中本机与容器的采集健康状态。
type CollectionStatus struct {
	State         string `json:"state"`         // disabled / unavailable / waiting / ready / partial / no_data / failed
	StorageState  string `json:"storageState"`  // waiting / ready / failed
	LastAttemptAt int64  `json:"lastAttemptAt"` // 最近一轮采样完成时间（Unix 秒），未完成为 0
	LastSuccessAt int64  `json:"lastSuccessAt"` // 最近取到的样本时间（Unix 秒），未成功为 0
	LastSavedAt   int64  `json:"lastSavedAt"`   // 本次采集器最近写入的样本时间（Unix 秒），未写入为 0
	Stale         bool   `json:"stale"`         // 本轮运行期间最后一次保存的样本已过期
}

// SourceStatus 单个来源的指标状态
type SourceStatus struct {
	Name           string            `json:"name"`                     // host / containers / caddy / apisix
	Configured     bool              `json:"configured"`               // 是否已配置抓取地址；本机与容器始终为 true
	Available      bool              `json:"available"`                // 本机采集能力或网关管理服务是否可用
	Enabled        bool              `json:"enabled"`                  // 是否已开启指标
	EnabledUnknown bool              `json:"enabledUnknown,omitempty"` // 网关开关查询失败，enabled 不代表关闭
	Scrapable      bool              `json:"scrapable"`                // 本机出口就绪状态或网关抓取检查结果
	URL            string            `json:"url"`                      // 抓取地址
	Error          string            `json:"error,omitempty"`          // 最近一次检查失败的原因
	Collection     *CollectionStatus `json:"collection,omitempty"`     // 本机或容器的后台采样和存储状态
}

// Status 固定按 host、containers、caddy、apisix 返回四类来源的指标状态；未配置的网关 Configured 为 false。
func (s *Service) Status(ctx context.Context) []SourceStatus {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	var apisixStatus SourceStatus
	var wg sync.WaitGroup
	wg.Go(func() { apisixStatus = s.gatewayStatus(ctx, GatewayApisix) })
	caddyStatus := s.gatewayStatus(ctx, GatewayCaddy)
	wg.Wait()
	host, containers := s.localStatus(SourceHost, true), s.localStatus(SourceContainers, s.containersAvailable)
	if s.localCollection != nil {
		hostCollection, containerCollection := s.localCollection()
		host.Collection, containers.Collection = &hostCollection, &containerCollection
	}
	return []SourceStatus{host, containers, caddyStatus, apisixStatus}
}

func (s *Service) localStatus(name string, available bool) SourceStatus {
	enabled := LocalEnabled(name)
	return SourceStatus{
		Name: name, Configured: true, Available: available, Enabled: enabled,
		Scrapable: available && enabled, URL: "/api/metrics/" + name,
	}
}

func (s *Service) gatewayStatus(ctx context.Context, name string) SourceStatus {
	st := SourceStatus{Name: name, URL: "/api/metrics/" + name}
	src := s.find(name)
	if src == nil {
		return st
	}
	st.Configured = true
	st.Available = src.enabled != nil
	var wg sync.WaitGroup
	var scrapeErr error
	wg.Go(func() { _, scrapeErr = monitoring.FetchPrometheus(ctx, src.url) })
	if src.enabled != nil {
		enabled, err := src.enabled(ctx)
		st.Enabled = enabled
		if err != nil {
			st.EnabledUnknown = true
			st.Error = i18n.TC(ctx, "查询网关指标开关失败")
		}
	}
	wg.Wait()
	st.Scrapable = scrapeErr == nil
	if scrapeErr != nil && st.Error == "" {
		st.Error = i18n.TC(ctx, scrapeErr.Error())
	}
	return st
}

// LocalEnabled 返回本机或容器指标出口开关（系统配置 metrics 分区），未知来源不放行。
func LocalEnabled(name string) bool {
	cfg := config.Current().Metrics
	switch name {
	case SourceHost:
		return cfg.HostEnabled
	case SourceContainers:
		return cfg.ContainersEnabled
	default:
		return false
	}
}

// ─── 内部方法 ───

func (s *Service) find(name string) *source {
	for i := range s.sources {
		if s.sources[i].name == name {
			return &s.sources[i]
		}
	}
	return nil
}
