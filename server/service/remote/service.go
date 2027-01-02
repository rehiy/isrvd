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
	Protocol    string `json:"protocol" binding:"omitempty,oneof=ssh rdp vnc"`
	Domain      string `json:"domain"`
	Name        string `json:"name" binding:"required"`                     // 凭据名称
	Description string `json:"description"`                                 // 凭据描述
	User        string `json:"user" binding:"required_unless=Protocol vnc"` // 用户名（SSH、RDP 必填）
	Password    string `json:"password"`                                    // 密码（与 privateKey 二选一）
	PrivateKey  string `json:"privateKey"`                                  // 私钥（与 password 二选一）
}

// CredentialCreate 新建凭据
func (s *Service) CredentialCreate(ctx context.Context, req *CredentialUpsertRequest) (*Credential, error) {
	c, err := credentialFromRequest(req)
	if err != nil {
		return nil, err
	}
	if c.Protocol == "vnc" && !validVNCPassword(c.Password) {
		return nil, errVNC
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
	if old := s.credentialStore.get(id); old != nil && canonicalProtocol(old.Protocol) != c.Protocol {
		return nil, errDesktop
	}
	if err := s.credentialStore.update(ctx, id, c); err != nil {
		return nil, fmt.Errorf("更新凭据失败: %w", err)
	}
	logger.Info("远程凭据已更新", "id", id, "name", req.Name)
	return c, nil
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
	return s.withCredentialName(s.hostStore.get(id))
}

func (s *Service) withCredentialName(h *Host) *Host {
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
	Protocol        string `json:"protocol" binding:"omitempty,oneof=ssh rdp vnc"`
	Name            string `json:"name" binding:"required"` // 主机名称
	Addr            string `json:"addr" binding:"required"` // 主机地址（host 或 host:port，SSH 默认 22，RDP 默认 3389，VNC 默认 5900）
	CertFingerprint string `json:"certFingerprint"`         // RDP 服务端证书 SHA-256 指纹
	CredentialID    string `json:"credentialId"`            // 引用的凭据 ID（优先于下方认证字段）
	Domain          string `json:"domain"`                  // RDP 域（独立认证模式）
	User            string `json:"user"`                    // 用户名（credentialId 为空时使用）
	Password        string `json:"password"`                // 密码（credentialId 为空时使用）
	PrivateKey      string `json:"privateKey"`              // 私钥（credentialId 为空时使用）
	Description     string `json:"description"`             // 主机描述
}

// HostCreate 新建主机配置
func (s *Service) HostCreate(ctx context.Context, req *HostUpsertRequest) (*Host, error) {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	h, err := s.hostFromRequest(req)
	if err != nil {
		return nil, err
	}
	if err := validateHostAuthentication(h, nil); err != nil {
		return nil, err
	}
	if err := s.hostStore.create(ctx, h); err != nil {
		return nil, fmt.Errorf("创建主机失败: %w", err)
	}
	logger.Info("远程主机已创建", "id", h.ID, "name", h.Name, "addr", h.Addr)
	return s.withCredentialName(h), nil
}

// HostUpdate 更新主机配置
func (s *Service) HostUpdate(ctx context.Context, id string, req *HostUpsertRequest) (*Host, error) {
	s.hostBindingsMu.Lock()
	defer s.hostBindingsMu.Unlock()

	h, err := s.hostFromRequest(req)
	if err != nil {
		return nil, err
	}

	if old := s.hostStore.get(id); old != nil {
		if canonicalProtocol(old.Protocol) != h.Protocol {
			return nil, errDesktop
		}
		if err := validateHostAuthentication(h, old); err != nil {
			return nil, err
		}
	}
	if err := s.hostStore.update(ctx, id, h); err != nil {
		return nil, fmt.Errorf("更新主机失败: %w", err)
	}
	logger.Info("远程主机已更新", "id", id, "name", req.Name)
	return s.withCredentialName(h), nil
}

// validateHostAuthentication checks the password that will be stored for an independent desktop host.
func validateHostAuthentication(host, old *Host) error {
	if host.CredentialID != "" {
		return nil
	}
	password := host.Password
	if password == "" && old != nil && old.CredentialID == "" {
		password = old.Password
	}
	switch host.Protocol {
	case "rdp":
		if host.User == "" || password == "" {
			return errDesktop
		}
	case "vnc":
		if !validVNCPassword(password) {
			return errVNC
		}
	}
	return nil
}

// connectionHost returns a private host snapshot with credentials resolved for its protocol.
func (s *Service) connectionHost(id, protocol string) (*Host, error) {
	host := s.hostStore.get(id)
	if host == nil || canonicalProtocol(host.Protocol) != protocol {
		return nil, fmt.Errorf("主机 %s 不存在", id)
	}
	if host.CredentialID != "" {
		credential := s.credentialStore.get(host.CredentialID)
		if credential == nil || canonicalProtocol(credential.Protocol) != protocol {
			return nil, fmt.Errorf("主机绑定的凭据 %s 不存在", host.CredentialID)
		}
		host.User, host.Password, host.PrivateKey, host.Domain = credential.User, credential.Password, credential.PrivateKey, credential.Domain
	}
	return host, nil
}

func canonicalProtocol(protocol string) string {
	if protocol == "ssh" {
		return ""
	}
	return protocol
}

// hostFromRequest 校验主机协议、地址及凭据绑定。
func (s *Service) hostFromRequest(req *HostUpsertRequest) (*Host, error) {
	h := &Host{
		Protocol:        canonicalProtocol(req.Protocol),
		Name:            req.Name,
		Addr:            req.Addr,
		CertFingerprint: req.CertFingerprint,
		CredentialID:    req.CredentialID,
		Domain:          req.Domain,
		User:            req.User,
		Password:        req.Password,
		PrivateKey:      req.PrivateKey,
		Description:     req.Description,
	}
	switch h.Protocol {
	case "":
		if h.CertFingerprint != "" || h.Domain != "" {
			return nil, errDesktop
		}
	case "rdp":
		if h.PrivateKey != "" {
			return nil, errDesktop
		}
		addr, err := desktopAddress(h.Addr)
		if err != nil {
			return nil, err
		}
		h.Addr = addr
		h.CertFingerprint, err = desktopFingerprint(h.CertFingerprint)
		if err != nil {
			return nil, err
		}
	case "vnc":
		if h.User != "" || h.Domain != "" || h.PrivateKey != "" || h.CertFingerprint != "" ||
			(h.Password != "" && !validVNCPassword(h.Password)) {
			return nil, errVNC
		}
		addr, err := remoteDesktopAddress(h.Addr, "5900", errVNC)
		if err != nil {
			return nil, err
		}
		h.Addr = addr
	default:
		return nil, errDesktop
	}
	if h.CredentialID != "" {
		credential := s.credentialStore.get(h.CredentialID)
		if credential == nil || canonicalProtocol(credential.Protocol) != h.Protocol {
			return nil, fmt.Errorf("凭据 %s 不存在", h.CredentialID)
		}
		if h.Protocol == "" {
			h.User = credential.User
			h.Password = ""
			h.PrivateKey = ""
		} else {
			h.User, h.Password, h.Domain = "", "", ""
		}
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
	logger.Info("远程主机已删除", "id", id)
	return nil
}

// ─── 辅助函数 ───

// credentialFromRequest 将请求转换为凭据。
func credentialFromRequest(req *CredentialUpsertRequest) (*Credential, error) {
	protocol := canonicalProtocol(req.Protocol)
	if protocol == "rdp" {
		if req.PrivateKey != "" {
			return nil, errDesktop
		}
	} else if protocol == "vnc" {
		if req.User != "" || req.Domain != "" || req.PrivateKey != "" ||
			(req.Password != "" && !validVNCPassword(req.Password)) {
			return nil, errVNC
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
