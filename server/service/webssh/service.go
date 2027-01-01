// Package webssh 提供 WebSSH 主机管理和 SSH 终端会话业务服务
package webssh

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/websocket"
	"github.com/rehiy/libgo/webssh"

	"isrvd/pkgs/helper"
	"isrvd/server/config"
	"isrvd/server/service/shell"
)

// logger 为 webssh 包创建带名称的 logger
var logger = logman.Named("webssh")

// ErrCredentialInUse 表示仍有主机绑定该凭据。
var ErrCredentialInUse = errors.New("SSH 凭据仍被主机引用")

// Service WebSSH 业务服务。
type Service struct {
	hostBindingsMu  sync.Mutex
	hostStore       *hostStore       // 主机配置存储
	credentialStore *credentialStore // 凭据存储
}

// NewService 创建 WebSSH 业务服务
func NewService() (*Service, error) {
	aead, err := helper.NewSecretAEAD("isrvd-webssh", config.Current().Server.DataSecret)
	if err != nil {
		return nil, fmt.Errorf("初始化 WebSSH 加密失败: %w", err)
	}
	// 启动加载没有请求上下文，仅在此生命周期根使用 Background。
	hs, err := newItemStore(context.Background(), "webssh-host.yml", "主机", aead, hostPrepare)
	if err != nil {
		return nil, fmt.Errorf("初始化 WebSSH 存储失败: %w", err)
	}
	cs, err := newItemStore(context.Background(), "webssh-cred.yml", "凭据", aead, credentialPrepare)
	if err != nil {
		return nil, fmt.Errorf("初始化凭据存储失败: %w", err)
	}
	return &Service{hostStore: hs, credentialStore: cs}, nil
}

// ─── Credential 凭据管理 ───

// CredentialList 列出所有凭据（密码/私钥不回显）
func (s *Service) CredentialList() []*Credential {
	return s.credentialStore.list()
}

// CredentialInspect 查看指定凭据详情（含敏感信息，用于连接）
func (s *Service) CredentialInspect(id string) *Credential {
	return s.credentialStore.get(id)
}

// CredentialUpsertRequest 凭据新建/更新请求
type CredentialUpsertRequest struct {
	Protocol    string `json:"protocol" binding:"omitempty,oneof=ssh rdp"`
	Domain      string `json:"domain"`
	Name        string `json:"name" binding:"required"` // 凭据名称
	Description string `json:"description"`             // 凭据描述
	User        string `json:"user" binding:"required"` // 用户名
	Password    string `json:"password"`                // 密码（与 privateKey 二选一）
	PrivateKey  string `json:"privateKey"`              // 私钥（与 password 二选一）
}

// CredentialCreate 新建凭据
func (s *Service) CredentialCreate(ctx context.Context, req *CredentialUpsertRequest) (*Credential, error) {
	c, err := credentialFromRequest(req)
	if err != nil {
		return nil, err
	}
	if c.Protocol == "rdp" && c.Password == "" {
		return nil, errDesktop
	}
	if err := s.credentialStore.create(ctx, c); err != nil {
		return nil, fmt.Errorf("创建凭据失败: %w", err)
	}
	logger.Info("远程凭据已创建", "id", c.ID, "name", c.Name, "user", c.User)
	return c, nil
}

// CredentialUpdate 更新凭据
func (s *Service) CredentialUpdate(ctx context.Context, id string, req *CredentialUpsertRequest) (*Credential, error) {
	c, err := credentialFromRequest(req)
	if err != nil {
		return nil, err
	}
	if old := s.credentialStore.get(id); old != nil && old.Protocol != c.Protocol {
		return nil, errDesktop
	}
	if err := s.credentialStore.update(ctx, id, c); err != nil {
		return nil, fmt.Errorf("更新凭据失败: %w", err)
	}
	logger.Info("远程凭据已更新", "id", id, "name", req.Name)
	return s.credentialStore.get(id), nil
}

// CredentialDelete 删除凭据
func (s *Service) CredentialDelete(ctx context.Context, id string) error {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	for _, host := range s.hostStore.list() {
		if host.CredentialID == id {
			return fmt.Errorf("%w: %s", ErrCredentialInUse, host.Name)
		}
	}
	if err := s.credentialStore.delete(ctx, id); err != nil {
		return fmt.Errorf("删除凭据失败: %w", err)
	}
	logger.Info("远程凭据已删除", "id", id)
	return nil
}

// ─── Host 主机管理 ───

// HostList 列出所有主机（密码不回显，附凭据名称）
func (s *Service) HostList() []*Host {
	hosts := s.hostStore.list()
	credMap := make(map[string]string)
	for _, c := range s.credentialStore.list() {
		credMap[c.ID] = c.Name
	}
	for _, h := range hosts {
		h.CredentialName = credMap[h.CredentialID]
	}
	return hosts
}

// HostInspect 查看指定主机详情（密码不回显）
func (s *Service) HostInspect(id string) *Host {
	h := s.hostStore.get(id)
	if h == nil {
		return nil
	}
	if h.CredentialID != "" {
		if c := s.credentialStore.get(h.CredentialID); c != nil {
			h.CredentialName = c.Name
		}
	}
	return h
}

// HostUpsertRequest 主机新建/更新请求
type HostUpsertRequest struct {
	Protocol     string `json:"protocol" binding:"omitempty,oneof=ssh rdp"`
	Name         string `json:"name" binding:"required"` // 主机名称
	Addr         string `json:"addr" binding:"required"` // 主机地址（host 或 host:port，端口缺省 22）
	CredentialID string `json:"credentialId"`            // 引用的凭据 ID（优先于下方认证字段）
	User         string `json:"user"`                    // 用户名（credentialId 为空时使用）
	Password     string `json:"password"`                // 密码（credentialId 为空时使用）
	PrivateKey   string `json:"privateKey"`              // 私钥（credentialId 为空时使用）
	Description  string `json:"description"`             // 主机描述
}

// HostCreate 新建主机配置
func (s *Service) HostCreate(ctx context.Context, req *HostUpsertRequest) (*Host, error) {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	h, err := s.hostFromRequest(req)
	if err != nil {
		return nil, err
	}
	if err := s.hostStore.create(ctx, h); err != nil {
		return nil, fmt.Errorf("创建主机失败: %w", err)
	}
	logger.Info("WebSSH 主机已创建", "id", h.ID, "name", h.Name, "addr", h.Addr)
	return s.HostInspect(h.ID), nil
}

// HostUpdate 更新主机配置
func (s *Service) HostUpdate(ctx context.Context, id string, req *HostUpsertRequest) (*Host, error) {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	h, err := s.hostFromRequest(req)
	if err != nil {
		return nil, err
	}

	if old := s.hostStore.get(id); old != nil && old.Protocol != h.Protocol {
		return nil, errDesktop
	}
	if err := s.hostStore.update(ctx, id, h); err != nil {
		return nil, fmt.Errorf("更新主机失败: %w", err)
	}
	logger.Info("WebSSH 主机已更新", "id", id, "name", req.Name)
	return s.HostInspect(id), nil
}

// hostFromRequest 将请求转换为主机；引用凭据时使用凭据的用户名，并清空主机自身的密码与私钥。
func (s *Service) hostFromRequest(req *HostUpsertRequest) (*Host, error) {
	var credential *Credential
	if req.CredentialID != "" {
		credential = s.credentialStore.get(req.CredentialID)
		if credential == nil || (credential.Protocol == "rdp") != (req.Protocol == "rdp") {
			return nil, fmt.Errorf("凭据 %s 不存在", req.CredentialID)
		}
	}
	if req.Protocol == "rdp" {
		if req.User != "" || req.Password != "" || req.PrivateKey != "" {
			return nil, errDesktop
		}
		addr, err := desktopAddress(req.Addr)
		if err != nil {
			return nil, err
		}
		return &Host{Name: req.Name, Addr: addr, CredentialID: req.CredentialID, Description: req.Description, Protocol: "rdp"}, nil
	}
	h := &Host{
		Name:         req.Name,
		Addr:         req.Addr,
		CredentialID: req.CredentialID,
		User:         req.User,
		Password:     req.Password,
		PrivateKey:   req.PrivateKey,
		Description:  req.Description,
	}
	if credential != nil {
		h.User = credential.User
		h.Password = ""
		h.PrivateKey = ""
	}
	return h, nil
}

// HostDelete 删除主机配置
func (s *Service) HostDelete(ctx context.Context, id string) error {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	if err := s.hostStore.delete(ctx, id); err != nil {
		return fmt.Errorf("删除主机失败: %w", err)
	}
	logger.Info("WebSSH 主机已删除", "id", id)
	return nil
}

// RunTerminal 建立到指定主机的 SSH 终端会话并与 WebSocket 连接桥接
func (s *Service) RunTerminal(conn *websocket.ServerConn, hostID string) {
	opt, err := s.hostOption(hostID)
	if err != nil {
		conn.Die("[错误: " + err.Error() + "]\r\n")
		return
	}

	logger.Info("WebSSH 会话开始", "hostID", hostID, "addr", opt.Addr, "user", opt.User)

	// 终端 WSS 保活心跳，避免空闲被中间层断开
	stop := websocket.KeepAlive(conn, 25*time.Second)
	defer stop()

	if err := webssh.ConnectWithOptions(conn.Conn, opt, webssh.ConnectOptions{
		ResizeControlPrefix: shell.ResizeControlPrefix,
	}); err != nil {
		logger.Error("WebSSH 会话结束", "hostID", hostID, "error", err)
	} else {
		logger.Info("WebSSH 会话正常结束", "hostID", hostID)
	}
}

// ─── 辅助函数 ───

// credentialFromRequest 将请求转换为凭据。
func credentialFromRequest(req *CredentialUpsertRequest) (*Credential, error) {
	protocol := req.Protocol
	if protocol == "ssh" {
		protocol = ""
	}
	if protocol == "rdp" {
		if req.PrivateKey != "" {
			return nil, errDesktop
		}
	} else if protocol != "" || req.Domain != "" {
		return nil, errDesktop
	}
	return &Credential{
		Protocol:    protocol,
		Domain:      req.Domain,
		Name:        req.Name,
		Description: req.Description,
		User:        req.User,
		Password:    req.Password,
		PrivateKey:  req.PrivateKey,
	}, nil
}
