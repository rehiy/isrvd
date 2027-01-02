// Package remote 提供远程主机、凭据和协议会话管理
package remote

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/helper"
	"isrvd/server/config"
)

// logger 为 remote 包创建带名称的 logger
var logger = logman.Named("remote")

// ErrCredentialInUse 表示仍有主机绑定该凭据。
var ErrCredentialInUse = errors.New("远程凭据仍被主机引用")

// Service 远程管理业务服务。
type Service struct {
	hostBindingsMu  sync.Mutex
	hostStore       *hostStore       // 主机配置存储
	credentialStore *credentialStore // 凭据存储
}

// NewService 创建远程管理业务服务
func NewService() (*Service, error) {
	// 保留原密钥派生标识，兼容已有加密凭据。
	aead, err := helper.NewSecretAEAD("isrvd-webssh", config.Current().Server.DataSecret)
	if err != nil {
		return nil, fmt.Errorf("初始化远程管理加密失败: %w", err)
	}
	// 启动加载没有请求上下文，仅在此生命周期根使用 Background。
	hs, err := newItemStore(context.Background(), "remote-host.yml", "主机", aead, hostPrepare)
	if err != nil {
		return nil, fmt.Errorf("初始化远程管理存储失败: %w", err)
	}
	cs, err := newItemStore(context.Background(), "remote-cred.yml", "凭据", aead, credentialPrepare)
	if err != nil {
		return nil, fmt.Errorf("初始化凭据存储失败: %w", err)
	}
	return &Service{hostStore: hs, credentialStore: cs}, nil
}

// ─── 辅助函数 ───

// canonicalProtocol 将省略协议的 SSH 主机归一化为空值。
func canonicalProtocol(protocol string) string {
	if protocol == "ssh" {
		return ""
	}
	return protocol
}
