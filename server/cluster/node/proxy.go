package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"

	"isrvd/pkgs/helper"
	"isrvd/server/cluster/tunnel"
	"isrvd/server/i18n"
)

// errOffline 表示目标节点当前没有连接。
var errOffline = errors.New("节点离线")

// ProxyServe 把请求原样转发到指定节点（含流式响应与 WebSocket 升级）。
// 调用方须已完成认证、权限与审计，并剥离不应下发给节点的用户凭据。
// 失败时直接写出统一格式的 JSON 错误。返回值表示代理是否成功写出 WebSocket 握手。
func (s *Service) ProxyServe(w http.ResponseWriter, r *http.Request, id string) bool {
	c, err := s.connFor(id)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			writeError(w, r, http.StatusNotFound, "节点不存在")
		case errors.Is(err, errOffline):
			writeError(w, r, http.StatusServiceUnavailable, "节点离线")
		default:
			writeError(w, r, http.StatusBadGateway, err.Error())
		}
		return false
	}
	conn, slot := &c.channelConn, &c.control
	if tunnel.HTTPChannel(r) == tunnel.Interactive {
		slot = &c.interactive
		if c.generation == "" {
			writeError(w, r, http.StatusServiceUnavailable, "节点不支持独立通道，请升级节点")
			return false
		}
		conn = slot.current.Load()
		if conn == nil {
			writeError(w, r, http.StatusServiceUnavailable, "交互文件通道不可用")
			return false
		}
	}
	if !slot.acquire() {
		writeError(w, r, http.StatusTooManyRequests, "通道并发已达上限")
		return false
	}
	defer slot.active.Add(-1)
	if helper.IsWebSocket(r) {
		return proxyUpgrade(conn.proxy, w, r)
	}
	conn.proxy.ServeHTTP(w, r)
	return false
}

// Fetch 经控制连接读取管理信息（最多 1 MiB），与其他管理请求共用并发预算。
func (s *Service) Fetch(ctx context.Context, id, path string) ([]byte, error) {
	c, err := s.connFor(id)
	if err != nil {
		return nil, err
	}
	if !c.control.acquire() {
		return nil, errors.New("通道并发已达上限")
	}
	defer c.control.active.Add(-1)
	resp, err := c.get(ctx, path, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("节点返回 HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// ─── 辅助函数 ───

// proxyUpgrade 代理升级请求，返回是否完成 101 握手。
func proxyUpgrade(proxy *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) bool {
	upgraded := false
	requestProxy := *proxy
	requestProxy.ModifyResponse = func(resp *http.Response) error {
		upgraded = resp.StatusCode == http.StatusSwitchingProtocols
		return proxy.ModifyResponse(resp)
	}
	// ReverseProxy 把劫持、握手写入和刷新失败交给 ErrorHandler；握手后的断流不走这里。
	requestProxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		upgraded = false
		proxy.ErrorHandler(w, r, err)
	}
	requestProxy.ServeHTTP(w, r)
	return upgraded
}

// newProxy 创建指向单个节点的反向代理；
// 用户凭据的剥离由调用方（中控网关）在转发前完成。
func (s *channelSlot) newProxy(transport *http.Transport) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "agent" // 占位，Transport 的 DialContext 会忽略地址
			pr.SetXForwarded()
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusUnauthorized {
				// 中控已经认证调用者，节点拒绝的是隧道内的本机身份。
				return errors.New("节点拒绝本机认证")
			}
			return nil
		},
		Transport:     transport,
		FlushInterval: -1, // SSE、容器日志等流式响应需要立即刷新
		ErrorHandler:  s.proxyError,
	}
}

// proxyError 将节点代理错误映射为 502 或 504，浏览器已断开时不响应。
func (s *channelSlot) proxyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return // 浏览器已断开，无需响应或记录传输异常
	}
	s.failures.Add(1)
	status, message := http.StatusBadGateway, "节点请求失败"
	if netErr, ok := errors.AsType[net.Error](err); errors.Is(err, context.DeadlineExceeded) || (ok && netErr.Timeout()) {
		status, message = http.StatusGatewayTimeout, "节点响应超时"
	}
	logger.Warn("节点代理失败", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, r, status, message)
}

// writeError 返回 JSON 错误响应。
func writeError(w http.ResponseWriter, r *http.Request, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": i18n.TR(r, message)})
}
