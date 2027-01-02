package remote

import (
	"fmt"
	"time"

	"github.com/rehiy/libgo/websocket"
	"github.com/rehiy/libgo/webssh"

	"isrvd/server/service/shell"
)

// hostOption 获取指定主机的 SSH 连接配置；绑定凭据时使用凭据中的认证信息
func (s *Service) hostOption(id string) (*webssh.SSHClientOption, error) {
	h := s.hostStore.get(id)
	if h == nil || h.Protocol != "" && h.Protocol != "ssh" {
		return nil, fmt.Errorf("主机 %s 不存在", id)
	}
	opt := &webssh.SSHClientOption{Addr: h.Addr, User: h.User, Password: h.Password, PrivateKey: h.PrivateKey}
	if h.CredentialID != "" {
		c := s.credentialStore.get(h.CredentialID)
		if c == nil || c.Protocol != h.Protocol {
			return nil, fmt.Errorf("主机绑定的凭据 %s 不存在", h.CredentialID)
		}
		opt.User, opt.Password, opt.PrivateKey = c.User, c.Password, c.PrivateKey
	}
	return opt, nil
}

// RunTerminal 建立到指定主机的 SSH 终端会话并与 WebSocket 连接桥接
func (s *Service) RunTerminal(conn *websocket.ServerConn, hostID string) {
	opt, err := s.hostOption(hostID)
	if err != nil {
		conn.Die("[错误: " + err.Error() + "]\r\n")
		return
	}

	logger.Info("SSH 会话开始", "hostID", hostID, "addr", opt.Addr, "user", opt.User)

	// 终端 WSS 保活心跳，避免空闲被中间层断开
	stop := websocket.KeepAlive(conn, 25*time.Second)
	defer stop()

	if err := webssh.ConnectWithOptions(conn.Conn, opt, webssh.ConnectOptions{
		ResizeControlPrefix: shell.ResizeControlPrefix,
	}); err != nil {
		logger.Error("SSH 会话结束", "hostID", hostID, "error", err)
	} else {
		logger.Info("SSH 会话正常结束", "hostID", hostID)
	}
}
