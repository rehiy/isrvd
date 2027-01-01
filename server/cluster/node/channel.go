package node

import (
	"context"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"isrvd/server/cluster/tunnel"
)

// ChannelStatus 记录本次控制会话内的通道状态与资源计数。
type ChannelStatus struct {
	Received   uint64 `json:"received"`
	Sent       uint64 `json:"sent"`
	State      string `json:"state"`
	Checked    int64  `json:"checked"`
	Active     int64  `json:"active"`
	Limit      int64  `json:"limit"`
	Attempts   int64  `json:"attempts"`
	Rejected   int64  `json:"rejected"`
	Errors     int64  `json:"errors"`
	RecoveryMS int64  `json:"recoveryMs"`
}

type channelSlot struct {
	pending                    *Handshake // 仅在 Service.mu 内访问，随控制会话回收。
	current                    atomic.Pointer[channelConn]
	active, attempts, rejected atomic.Int64
	failures, down, recovery   atomic.Int64
	limit                      int64
}

func (s *channelSlot) acquire() bool {
	s.attempts.Add(1)
	for {
		n := s.active.Load()
		if n >= s.limit {
			s.rejected.Add(1)
			return false
		}
		if s.active.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (s *channelSlot) status(c *channelConn) ChannelStatus {
	st := ChannelStatus{
		State: "connecting", Checked: s.down.Load(),
		Active: s.active.Load(), Limit: s.limit,
		Attempts: s.attempts.Load(), Rejected: s.rejected.Load(),
		Errors: s.failures.Load(), RecoveryMS: s.recovery.Load(),
	}
	if c != nil {
		if c.wire != nil {
			st.Received = c.wire.received.Load()
			st.Sent = c.wire.sent.Load()
		}
		st.Checked = c.checked.Load()
		st.State = "online"
		if st.Active >= st.Limit {
			st.State = "limited"
		}
	} else if st.Checked != 0 {
		st.State = "disconnected"
	}
	return st
}

// dataSlot 仅返回当前控制会话已协商的通道。
func (c *nodeConn) dataSlot(kind string) *channelSlot {
	if c == nil || c.generation == "" {
		return nil
	}
	switch kind {
	case tunnel.Interactive:
		return &c.interactive
	case tunnel.Business:
		if c.info != nil && slices.Contains(c.info.Features, tunnel.FeaturePortMap) {
			return &c.business
		}
	}
	return nil
}

// enableChannels 只通过已认证的控制连接下发本次会话标识。
func (c *nodeConn) enableChannels(ctx context.Context) {
	for {
		resp, err := c.get(ctx, tunnel.AgentInfoPath, c.generation)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				return
			}
		}
		logger.Warn("节点数据通道协商失败", "id", c.nodeID)
		for _, slot := range []*channelSlot{&c.interactive, &c.business} {
			if slot.current.Load() == nil {
				slot.down.CompareAndSwap(0, time.Now().UnixMilli())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-c.sess.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

// serveData 升级后核对原通道的身份，旧握手不能挂到新控制会话。
func (s *Service) serveData(ctx context.Context, h *Handshake, c *channelConn) {
	defer c.close()
	id, kind, slot := h.node.ID, h.kind, h.slot
	s.mu.Lock()
	parent := s.conns[id]
	if s.closed || parent.dataSlot(kind) != slot || slot.pending != h {
		s.mu.Unlock()
		return
	}
	if kind == tunnel.Interactive {
		c.initProxy(slot)
	}
	c.checked.Store(time.Now().UnixMilli())
	slot.pending = nil
	slot.current.Store(c)
	if since := slot.down.Swap(0); since > 0 {
		slot.recovery.Store(time.Now().UnixMilli() - since)
	}
	s.mu.Unlock()
	logger.Info("节点数据通道已连接", "id", id, "channel", kind)
	go c.pingLoop()
	select {
	case <-c.sess.Done():
	case <-ctx.Done():
	case <-parent.sess.Done():
	}
	s.mu.Lock()
	if slot.current.CompareAndSwap(c, nil) {
		slot.down.Store(time.Now().UnixMilli())
		slot.failures.Add(1)
	}
	s.mu.Unlock()
	logger.Info("节点数据通道已断开", "id", id, "channel", kind)
}

type countedStream struct {
	net.Conn
	slot *channelSlot
	once sync.Once
}

func (c *countedStream) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.slot.active.Add(-1) })
	return err
}

// CloseWrite 仅结束发送，双向中继退出后再释放配额。
func (c *countedStream) CloseWrite() error { return c.Conn.Close() }

// channelWire 在复用层下统计当前 WebSocket 传输量，包含协议开销。
type channelWire struct {
	io.ReadWriteCloser
	received, sent atomic.Uint64
}

func (w *channelWire) Read(p []byte) (int, error) {
	n, err := w.ReadWriteCloser.Read(p)
	w.received.Add(uint64(n))
	return n, err
}

func (w *channelWire) Write(p []byte) (int, error) {
	n, err := w.ReadWriteCloser.Write(p)
	w.sent.Add(uint64(n))
	return n, err
}
