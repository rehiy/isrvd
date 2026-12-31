package gateway

import (
	"bufio"
	"net"
	"net/http"
	"time"

	"isrvd/pkgs/helper"
)

// Auditor 把网关处理的操作记入本机应用当前的审计日志。
type Auditor interface {
	BodyRead(r *http.Request) string
	AuditRecord(r *http.Request, username, ip string, statusCode int, startTime time.Time, body string)
}

// authorized 统一执行节点管理与业务转发的认证、路由权限校验和审计。
func (g *gateway) authorized(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, audit, status, err := g.Authorize(r, g.routeKey(r))
		if err != nil {
			fail(w, r, status, err.Error())
			return
		}
		if !audit || g.Audit == nil {
			h(w, r)
			return
		}
		g.audited(w, r, user, h)
	}
}

// audited 执行 h，并按 isrvd 的审计基线（非 GET 与全部 WebSocket）把操作记入审计日志。
// 与 app 的审计中间件一致：认证失败的请求不记录，WebSocket 在会话结束时记录。
func (g *gateway) audited(w http.ResponseWriter, r *http.Request, user string, h http.HandlerFunc) {
	ws := helper.IsWebSocket(r)
	start := time.Now()
	body := ""
	if !ws {
		body = g.Audit.BodyRead(r)
	}
	rec := &statusRecorder{ResponseWriter: w}
	h(rec, r)
	status := rec.status
	if status == 0 && !rec.hijacked {
		status = http.StatusOK
	}
	g.Audit.AuditRecord(r, user, helper.RemoteHost(r), status, start, body)
}

// statusRecorder 记录响应状态码；其余能力经 Unwrap 交给 http.ResponseController 透传。
type statusRecorder struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

// WriteHeader 记录最终状态码，重复写入或连接已接管时忽略。
func (s *statusRecorder) WriteHeader(code int) {
	if s.status != 0 || s.hijacked {
		return
	}
	// 1xx 临时响应不会决定最终状态，101 则是 WebSocket 升级的最终响应。
	if code < http.StatusContinue || code >= http.StatusOK || code == http.StatusSwitchingProtocols {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

// Write 未显式设置状态码时按 200 记录。
func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.WriteHeader(http.StatusOK)
	}
	return s.ResponseWriter.Write(b)
}

// Hijack 接管底层连接，成功后不再记录状态码。
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(s.ResponseWriter).Hijack()
	if err != nil {
		return conn, rw, err
	}
	s.hijacked = true
	return conn, rw, nil
}

// MarkUpgrade 补记一次成功的 WebSocket 升级：101 由劫持的连接直接写出，不经过 WriteHeader，
// 因此只有转发方确认上游握手成功后，才把未定状态补成 101。
func (s *statusRecorder) MarkUpgrade() {
	if s.status == 0 {
		s.status = http.StatusSwitchingProtocols
	}
}

// Unwrap 供 http.ResponseController 取得底层写入器。
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
