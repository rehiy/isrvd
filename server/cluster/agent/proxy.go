package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"os"
	"runtime"

	"isrvd/server/cluster/tunnel"
	"isrvd/server/config"
	"isrvd/server/i18n"
)

// newHandler 只放行 /api/ 与自身信息接口；其余路径一律 404。
// 转发给本机 isrvd 的请求会换成本机签发的 API 令牌，用户凭据与来源 Origin 都不下发。
func (a *Client) newHandler() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(a.opt.Upstream)
			h := pr.Out.Header
			token, err := a.opt.Token()
			if err != nil {
				logger.Warn("签发本机访问令牌失败", "error", err)
			}
			h.Set("Authorization", "Bearer "+token)
			h.Del("Cookie")
			h.Del("Origin") // 来源已由中控确认，本机 isrvd 若配置了 Origin 白名单不应拒绝它
			q := pr.Out.URL.Query()
			q.Del("token")
			pr.Out.URL.RawQuery = q.Encode()
		},
		FlushInterval: -1, // SSE、容器日志等流式响应需要立即刷新
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			logger.Warn("转发到本机 isrvd 失败", "path", r.URL.Path, "error", err)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": i18n.TR(r, "本机 isrvd 不可用")})
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc(http.MethodGet+" "+tunnel.AgentInfoPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(tunnel.AgentInfoResponse{Success: true, Payload: localAgentInfo(a.opt.Version)})
	})
	mux.Handle("/api/", proxy)
	return mux
}

// localAgentInfo 返回本机作为受管机对外报告的信息
func localAgentInfo(version string) tunnel.AgentInfo {
	hostname, _ := os.Hostname()
	return tunnel.AgentInfo{
		Mode:     config.ModeAgent,
		Version:  version,
		Hostname: hostname,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Features: []string{tunnel.FeaturePortMap},
	}
}
