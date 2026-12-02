package config

import (
	"errors"
	"fmt"
	"net"
)

// ErrInvalidPortMapConfig 表示中控端口映射（端口转发）配置无效。
var ErrInvalidPortMapConfig = errors.New("端口转发配置无效")

// PortMapConfig 中控端口映射配置（把中控端口经隧道映射到节点侧地址），仅 center 模式使用，修改后需重启生效。
// 注意：与 Docker 容器的端口映射无关。
type PortMapConfig struct {
	Bind string `yaml:"bind,omitempty" json:"bind,omitempty"` // 监听地址（IP），默认 127.0.0.1；对外开放须显式设为 0.0.0.0 等地址
}

// BindAddr 返回监听地址，未配置时仅绑定回环。
func (f *PortMapConfig) BindAddr() string {
	if f == nil || f.Bind == "" {
		return "127.0.0.1"
	}
	return f.Bind
}

func validatePortMap(f *PortMapConfig) error {
	if f != nil && f.Bind != "" && net.ParseIP(f.Bind) == nil {
		return fmt.Errorf("%w：portmap.bind 必须是 IP 地址", ErrInvalidPortMapConfig)
	}
	return nil
}
