package remote

import (
	"context"
	"fmt"
)

// CredentialUpsertRequest 凭据新建/更新请求
type CredentialUpsertRequest struct {
	Protocol    string `json:"protocol" binding:"omitempty,oneof=ssh rdp vnc"`
	Name        string `json:"name" binding:"required"` // 凭据名称
	Description string `json:"description"`             // 凭据描述
	Domain      string `json:"domain"`
	User        string `json:"user" binding:"required_unless=Protocol vnc"` // 用户名（SSH、RDP 必填）
	Password    string `json:"password"`                                    // 密码（与 privateKey 二选一）
	PrivateKey  string `json:"privateKey"`                                  // 私钥（与 password 二选一）
}

// CredentialList 列出所有凭据（密码/私钥不回显）
func (s *Service) CredentialList() []*Credential {
	return s.credentialStore.list()
}

// CredentialInspect 查看指定凭据详情（含敏感信息，用于连接）
func (s *Service) CredentialInspect(id string) *Credential {
	return s.credentialStore.get(id)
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
		Name:        req.Name,
		Description: req.Description,
		Domain:      req.Domain,
		User:        req.User,
		Password:    req.Password,
		PrivateKey:  req.PrivateKey,
	}, nil
}
