// Package apisix 提供 Apisix 业务服务层
package apisix

import (
	"context"
	"fmt"
	"sync"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

// Service Apisix 业务服务
type Service struct {
	client        *apisix.Client
	consumerLocks [64]sync.RWMutex
}

// NewService 创建 Apisix 业务服务
func NewService(ctx context.Context) (*Service, error) {
	return NewServiceWithConfig(ctx, config.Current().Apisix)
}

// NewServiceWithConfig 使用装配方选定的配置创建并探测客户端。
func NewServiceWithConfig(ctx context.Context, cfg *config.ApisixConfig) (*Service, error) {
	if cfg.AdminURL == "" {
		return nil, fmt.Errorf("Apisix 未配置")
	}
	client := apisix.NewClient(cfg.AdminURL, cfg.AdminKey)
	// 验证连通性，服务不可达时拒绝初始化
	if _, err := client.RouteList(ctx); err != nil {
		return nil, fmt.Errorf("Apisix 不可达: %w", err)
	}
	return &Service{client: client}, nil
}

// CheckAvailability 检测 Apisix 可用性
func (s *Service) CheckAvailability(ctx context.Context) bool {
	if s.client == nil {
		return false
	}
	_, err := s.client.RouteList(ctx)
	return err == nil
}
