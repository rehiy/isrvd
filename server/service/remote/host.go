package remote

import (
	"context"
	"fmt"
)

// HostUpsertRequest 主机新建/更新请求
type HostUpsertRequest struct {
	Protocol     string `json:"protocol" binding:"omitempty,oneof=ssh rdp vnc"`
	Name         string `json:"name" binding:"required"` // 主机名称
	Addr         string `json:"addr" binding:"required"` // 主机地址（host 或 host:port，SSH 默认 22，RDP 默认 3389，VNC 默认 5900）
	CredentialID string `json:"credentialId"`            // 引用的凭据 ID（优先于下方认证字段）
	Domain       string `json:"domain"`                  // RDP 域（独立认证模式）
	User         string `json:"user"`                    // 用户名（credentialId 为空时使用）
	Password     string `json:"password"`                // 密码（credentialId 为空时使用）
	PrivateKey   string `json:"privateKey"`              // 私钥（credentialId 为空时使用）
	Description  string `json:"description"`             // 主机描述
}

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

// connectionHost 返回按协议解析凭据后的主机私有快照。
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
		host.Domain, host.User, host.Password, host.PrivateKey = credential.Domain, credential.User, credential.Password, credential.PrivateKey
	}
	return host, nil
}

// hostFromRequest 校验主机协议、地址及凭据绑定。
func (s *Service) hostFromRequest(req *HostUpsertRequest) (*Host, error) {
	h := &Host{
		Protocol:     canonicalProtocol(req.Protocol),
		Name:         req.Name,
		Addr:         req.Addr,
		CredentialID: req.CredentialID,
		Domain:       req.Domain,
		User:         req.User,
		Password:     req.Password,
		PrivateKey:   req.PrivateKey,
		Description:  req.Description,
	}
	switch h.Protocol {
	case "":
		if h.Domain != "" {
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
	case "vnc":
		if h.User != "" || h.Domain != "" || h.PrivateKey != "" ||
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
			h.Domain, h.User, h.Password = "", "", ""
		}
	}
	return h, nil
}

// ─── 辅助函数 ───

// validateHostAuthentication 校验独立桌面主机将要保存的密码。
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
