package node

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"isrvd/server/cluster/tunnel"
)

const (
	portmapMaxConns = 512              // 每条 TCP 规则的并发连接上限
	udpMaxSessions  = 256              // 每条 UDP 规则的并发来源上限
	udpIdleTimeout  = 60 * time.Second // UDP 来源空闲回收时间
)

// portListener 中控上一条正在监听的转发规则。目标可在规则更新时原地替换，监听不中断。
type portListener struct {
	nodeID string
	key    portKey
	target atomic.Pointer[string]
	closer interface{ Close() error }

	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	sessions map[string]*udpSession
	closed   bool
}

// targetAddr 返回当前转发目标。
func (l *portListener) targetAddr() string {
	return *l.target.Load()
}

// track 登记一条客户端连接；监听已关闭或并发达到上限时拒绝。
func (l *portListener) track(c net.Conn) (*string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || len(l.conns) >= portmapMaxConns {
		return nil, false
	}
	l.conns[c] = struct{}{}
	return l.target.Load(), true
}

// untrack 移除已结束的客户端连接。
func (l *portListener) untrack(c net.Conn) {
	l.mu.Lock()
	delete(l.conns, c)
	l.mu.Unlock()
}

// replaceTarget 保留监听端口，并关闭旧目标的 TCP 连接与 UDP 会话。
func (l *portListener) replaceTarget(target string) {
	l.mu.Lock()
	if l.targetAddr() == target {
		l.mu.Unlock()
		return
	}
	l.target.Store(new(target))
	conns, sessions := l.conns, l.sessions
	l.conns, l.sessions = map[net.Conn]struct{}{}, map[string]*udpSession{}
	l.mu.Unlock()
	closePortFlows(conns, sessions)
}

// close 停止监听并断开已建立的连接。
func (l *portListener) close() {
	l.mu.Lock()
	l.closed = true
	conns, sessions := l.conns, l.sessions
	l.conns, l.sessions = nil, nil
	l.mu.Unlock()
	_ = l.closer.Close()
	closePortFlows(conns, sessions)
}

// portmapStart 开始监听一条规则，调用方须持有 listenMu。
func (s *Service) portmapStart(nodeID string, f PortMap) error {
	listener, err := bindPortMap(nodeID, f)
	if err != nil {
		return err
	}
	s.activatePortMap(listener)
	return nil
}

// activatePortMap 安装已保存的规则并开始转发，调用方须持有 listenMu。
func (s *Service) activatePortMap(l *portListener) {
	s.listeners[l.key] = l
	switch socket := l.closer.(type) {
	case net.Listener:
		go s.acceptTCP(socket, l)
	case net.PacketConn:
		go s.serveUDP(socket, l)
	}
	logger.Info("端口转发已监听", "node", l.nodeID, "listen", l.key.address(), "proto", l.key.proto, "target", l.targetAddr())
}

// portmapStop 停止监听并断开其连接，调用方须持有 listenMu。
func (s *Service) portmapStop(key portKey) {
	if l := s.listeners[key]; l != nil {
		delete(s.listeners, key)
		l.close()
		logger.Info("端口转发已停止", "node", l.nodeID, "listen", key.address(), "proto", key.proto)
	}
}

// portmapOpen 在节点的隧道上开一条转发流并发送头部；节点离线或隧道不可用时返回错误。
func (s *Service) portmapOpen(l *portListener, target *string) (net.Conn, error) {
	s.mu.RLock()
	l.mu.Lock()
	valid := !l.closed && l.target.Load() == target
	l.mu.Unlock()
	c := s.conns[l.nodeID]
	s.mu.RUnlock()
	if !valid || c == nil {
		return nil, errOffline
	}
	slot := &c.business
	data := slot.current.Load()
	if data == nil {
		return nil, net.ErrClosed
	}
	if !slot.acquire() {
		return nil, errors.New("业务转发通道并发已达上限")
	}
	raw, err := data.sess.Open()
	if err != nil {
		slot.active.Add(-1)
		slot.failures.Add(1)
		return nil, err
	}
	stream := &countedStream{Conn: raw, slot: slot}
	if err := tunnel.WritePortMapHeader(stream, l.key.proto, *target); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

// ─── TCP ───

// acceptTCP 接受 TCP 连接，并逐条经隧道中继到节点。
func (s *Service) acceptTCP(ln net.Listener, l *portListener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond) // 句柄耗尽等临时错误
			continue
		}
		target, tracked := l.track(c)
		if !tracked {
			_ = c.Close()
			continue
		}
		go func() {
			defer l.untrack(c)
			defer c.Close()
			stream, err := s.portmapOpen(l, target)
			if err != nil {
				return
			}
			if target != l.target.Load() {
				_ = stream.Close()
				return
			}
			tunnel.RelayTCP(c, stream)
		}()
	}
}

// ─── UDP ───

// udpSession 一个来源地址对应一条隧道流。
type udpSession struct {
	stream net.Conn
	out    chan []byte
	done   chan struct{}
	once   sync.Once
	last   atomic.Int64 // 最近活动时间（UnixNano）
}

// close 关闭会话及其隧道流，可重复调用。
func (u *udpSession) close() {
	u.once.Do(func() {
		close(u.done)
		_ = u.stream.Close()
	})
}

// serveUDP 按来源地址维护会话并转发数据报，定期回收空闲会话。
func (s *Service) serveUDP(pc net.PacketConn, l *portListener) {
	stop := make(chan struct{})
	defer close(stop)

	go func() {
		ticker := time.NewTicker(udpIdleTimeout / 2)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				cutoff := time.Now().Add(-udpIdleTimeout).UnixNano()
				l.mu.Lock()
				for key, u := range l.sessions {
					if u.last.Load() < cutoff {
						u.close()
						delete(l.sessions, key)
					}
				}
				l.mu.Unlock()
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		key := addr.String()
		l.mu.Lock()
		u := l.sessions[key]
		count := len(l.sessions)
		target := l.target.Load()
		l.mu.Unlock()

		if u == nil {
			if count >= udpMaxSessions {
				continue
			}
			stream, err := s.portmapOpen(l, target)
			if err != nil {
				continue
			}
			u = &udpSession{stream: stream, out: make(chan []byte, 128), done: make(chan struct{})}
			l.mu.Lock()
			if l.closed || l.target.Load() != target {
				l.mu.Unlock()
				u.close()
				continue
			}
			l.sessions[key] = u
			l.mu.Unlock()
			go udpPump(pc, addr, u, func() {
				l.mu.Lock()
				if l.sessions[key] == u {
					delete(l.sessions, key)
				}
				l.mu.Unlock()
			})
		}
		u.last.Store(time.Now().UnixNano())
		select {
		case u.out <- bytes.Clone(buf[:n]):
		default: // 发送队列已满：UDP 允许丢包，不阻塞其他来源
		}
	}
}

// ─── 辅助函数 ───

// closePortFlows 断开一组 TCP 连接与 UDP 会话。
func closePortFlows(conns map[net.Conn]struct{}, sessions map[string]*udpSession) {
	for c := range conns {
		_ = c.Close()
	}
	for _, u := range sessions {
		u.close()
	}
}

// bindPortMap 预留套接字，转发由 activatePortMap 启动。
func bindPortMap(nodeID string, f PortMap) (*portListener, error) {
	if err := validateListenPort(f.Listen); err != nil {
		return nil, err
	}
	key := f.key()
	if !key.bind.IsValid() {
		return nil, errPortMapBind
	}
	family := "6"
	if key.bind.Is4() {
		family = "4"
	}
	addr := key.address()
	l := &portListener{nodeID: nodeID, key: key, conns: map[net.Conn]struct{}{}, sessions: map[string]*udpSession{}}
	l.target.Store(new(f.Target))
	switch f.Proto {
	case tunnel.TCP:
		ln, err := net.Listen(tunnel.TCP+family, addr)
		if err != nil {
			return nil, fmt.Errorf("监听 %s/tcp 失败: %w", addr, err)
		}
		l.closer = ln
	case tunnel.UDP:
		pc, err := net.ListenPacket(tunnel.UDP+family, addr)
		if err != nil {
			return nil, fmt.Errorf("监听 %s/udp 失败: %w", addr, err)
		}
		l.closer = pc
	default:
		return nil, errors.New("转发协议只能是 tcp 或 udp")
	}
	return l, nil
}

// udpPump 为一个来源地址搬运数据：out 队列 → 隧道流，隧道流 → 回写给来源；任一方向结束即回收会话。
func udpPump(pc net.PacketConn, addr net.Addr, u *udpSession, release func()) {
	defer release()
	defer u.close()

	go func() {
		defer u.close()
		for {
			select {
			case p := <-u.out:
				if tunnel.WriteUDPFrame(u.stream, p) != nil {
					return
				}
			case <-u.done:
				return
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, err := tunnel.ReadUDPFrame(u.stream, buf)
		if err != nil {
			return
		}
		u.last.Store(time.Now().UnixNano())
		if _, err := pc.WriteTo(buf[:n], addr); err != nil && errors.Is(err, net.ErrClosed) {
			return
		}
	}
}
