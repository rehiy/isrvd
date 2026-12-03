package node

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"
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

func closePortFlows(conns map[net.Conn]struct{}, sessions map[string]*udpSession) {
	for c := range conns {
		_ = c.Close()
	}
	for _, u := range sessions {
		u.close()
	}
}

// NodePortMapUpdate 整体替换节点的端口转发规则。先绑定端口，保存成功后开始转发。
// 修改到重叠地址时先释放旧监听，失败时尝试恢复。
func (s *Service) NodePortMapUpdate(id string, req *PortMapRequest) (*NodeInfo, error) {
	rules, err := normalizePortMaps(req.PortMaps)
	if err != nil {
		return nil, err
	}

	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.closed {
		return nil, net.ErrClosed
	}

	n := s.nodes.byID(id)
	if n == nil {
		return nil, ErrNotFound
	}
	if n.Status == StatusRevoked {
		return nil, errors.New("已吊销的节点不能配置端口转发")
	}
	if len(rules) > 0 && !s.agentSupportsPortMap(id) {
		return nil, errors.New("该节点程序不支持端口转发，请先升级节点")
	}
	for _, other := range s.nodes.list() {
		if other.ID == id {
			continue
		}
		for _, f := range other.PortMaps {
			if !f.hasStoredBind() {
				continue
			}
			key := f.key()
			if slices.ContainsFunc(rules, func(r PortMap) bool { return key.overlaps(r.key()) }) {
				return nil, fmt.Errorf("监听地址 %s/%s 已被节点 %s 使用", key.address(), key.proto, other.Name)
			}
		}
	}

	var pending []*portListener
	var released []PortMap
	committed := false
	defer func() {
		if committed {
			return
		}
		for _, listener := range pending {
			listener.close()
		}
		for _, old := range released {
			if err := s.portmapStart(id, old); err != nil {
				logger.Warn("恢复端口转发失败", "node", id, "listen", old.key().address(), "proto", old.Proto, "error", err)
			}
		}
	}()
	keep := make(map[portKey]bool, len(rules))
	for _, rule := range rules {
		keep[rule.key()] = true
	}
	for _, r := range rules {
		key := r.key()
		if l := s.listeners[key]; l != nil {
			if l.nodeID != id {
				return nil, fmt.Errorf("监听地址 %s/%s 已被占用", key.address(), key.proto)
			}
			continue
		}
		for _, old := range n.PortMaps {
			if !old.hasStoredBind() {
				continue
			}
			oldKey := old.key()
			if l := s.listeners[oldKey]; l != nil && l.nodeID == id && !keep[oldKey] && key.overlaps(oldKey) {
				s.portmapStop(oldKey)
				released = append(released, old)
			}
		}
		listener, err := bindPortMap(id, r)
		if err != nil {
			return nil, err
		}
		pending = append(pending, listener)
	}

	updated, err := s.nodes.update(id, func(m *Node) error {
		if m.Status == StatusRevoked { // 与 NodeRevoke 并发时以吊销为准，避免写回规则
			return errors.New("已吊销的节点不能配置端口转发")
		}
		m.PortMaps = rules
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("保存端口转发失败: %w", err)
	}
	committed = true

	for key, l := range s.listeners {
		if l.nodeID == id && !keep[key] {
			s.portmapStop(key)
		}
	}
	for _, listener := range pending {
		s.activatePortMap(listener)
	}
	for _, r := range rules {
		s.listeners[r.key()].replaceTarget(r.Target)
	}
	logger.Info("端口转发已更新", "id", id, "count", len(rules))
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nodeInfo(updated), nil
}

// agentSupportsPortMap 判断节点是否明确不支持端口转发：离线或未能协商出能力清单时无法判断，放行；
// 协商成功但清单里没有该能力，才视为不支持。
func (s *Service) agentSupportsPortMap(id string) bool {
	s.mu.RLock()
	c := s.conns[id]
	s.mu.RUnlock()
	return c == nil || c.info == nil || slices.Contains(c.info.Features, FeaturePortMap)
}

// portmapRestore 启动时按持久化的规则恢复监听；单条失败只告警，不影响其他规则。
func (s *Service) portmapRestore() {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	s.restorePortMaps(s.nodes.list())
}

func (s *Service) restorePortMaps(nodes []*Node) {
	for _, n := range nodes {
		if n.Status == StatusRevoked {
			continue
		}
		for _, f := range n.PortMaps {
			if !f.hasStoredBind() {
				logger.Warn("已跳过缺少监听地址的端口转发，请重新配置", "node", n.ID, "port", f.Listen, "proto", f.Proto)
				continue
			}
			if s.listeners[f.key()] != nil {
				continue
			}
			if err := s.portmapStart(n.ID, f); err != nil {
				logger.Warn("恢复端口转发失败", "node", n.ID, "listen", f.key().address(), "proto", f.Proto, "error", err)
			}
		}
	}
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
	case ProtoTCP:
		ln, err := net.Listen(ProtoTCP+family, addr)
		if err != nil {
			return nil, fmt.Errorf("监听 %s/tcp 失败: %w", addr, err)
		}
		l.closer = ln
	case ProtoUDP:
		pc, err := net.ListenPacket(ProtoUDP+family, addr)
		if err != nil {
			return nil, fmt.Errorf("监听 %s/udp 失败: %w", addr, err)
		}
		l.closer = pc
	default:
		return nil, errors.New("转发协议只能是 tcp 或 udp")
	}
	return l, nil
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
	stream, err := c.sess.Open()
	if err != nil {
		return nil, err
	}
	if err := writePortMapHeader(stream, l.key.proto, *target); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

// ─── TCP ───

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
			pipe(c, stream)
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

func (u *udpSession) close() {
	u.once.Do(func() {
		close(u.done)
		_ = u.stream.Close()
	})
}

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

// udpPump 为一个来源地址搬运数据：out 队列 → 隧道流，隧道流 → 回写给来源；任一方向结束即回收会话。
func udpPump(pc net.PacketConn, addr net.Addr, u *udpSession, release func()) {
	defer release()
	defer u.close()

	go func() {
		defer u.close()
		for {
			select {
			case p := <-u.out:
				if writeFrame(u.stream, p) != nil {
					return
				}
			case <-u.done:
				return
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, err := readFrame(u.stream, buf)
		if err != nil {
			return
		}
		u.last.Store(time.Now().UnixNano())
		if _, err := pc.WriteTo(buf[:n], addr); err != nil && errors.Is(err, net.ErrClosed) {
			return
		}
	}
}
