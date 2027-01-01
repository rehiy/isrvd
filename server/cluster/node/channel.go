package node

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rehiy/libgo/wstunnel"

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
	current                    atomic.Pointer[nodeConn]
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

func (s *channelSlot) status(c *nodeConn) ChannelStatus {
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

func (c *nodeConn) slot(kind string) *channelSlot {
	switch kind {
	case tunnel.Interactive:
		return &c.interactive
	case tunnel.Business:
		return &c.business
	}
	return nil
}

// enableChannels 只通过已认证的控制连接下发本次会话标识。
func (c *nodeConn) enableChannels(ctx context.Context) {
	client := &http.Client{Transport: c.transport, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent"+tunnel.EnablePath, nil)
		req.Header.Set(tunnel.GenerationHeader, c.generation)
		resp, err := client.Do(req)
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

// ServeData 升级后再次核对控制会话，阻止旧握手附着到新会话。
func (s *Service) ServeData(ctx context.Context, ws io.ReadWriteCloser, n *Node, kind, generation string) {
	wire := &channelWire{ReadWriteCloser: ws}
	sess, err := wstunnel.Attach(wire)
	if err != nil {
		return
	}
	c := newNodeConn(n.ID, sess)
	c.wire = wire
	defer c.close()
	s.mu.Lock()
	parent := s.conns[n.ID]
	key := n.ID + "/" + kind
	if s.closed || parent == nil || generation == "" || parent.generation != generation || parent.slot(kind) == nil || s.connecting[key] != n {
		s.mu.Unlock()
		return
	}
	slot := parent.slot(kind)
	c.trackErrors(slot)
	if !slot.current.CompareAndSwap(nil, c) {
		s.mu.Unlock()
		return
	}
	delete(s.connecting, key)
	if since := slot.down.Swap(0); since > 0 {
		slot.recovery.Store(time.Now().UnixMilli() - since)
	}
	s.mu.Unlock()
	logger.Info("节点数据通道已连接", "id", n.ID, "channel", kind)
	go c.pingLoop()
	select {
	case <-sess.Done():
	case <-ctx.Done():
	case <-parent.sess.Done():
	}
	s.mu.Lock()
	if slot.current.CompareAndSwap(c, nil) {
		slot.down.Store(time.Now().UnixMilli())
		slot.failures.Add(1)
	}
	s.mu.Unlock()
	logger.Info("节点数据通道已断开", "id", n.ID, "channel", kind)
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

func (c *nodeConn) trackErrors(slot *channelSlot) {
	c.proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		slot.failures.Add(1)
		proxyError(w, r, err)
	}
}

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
