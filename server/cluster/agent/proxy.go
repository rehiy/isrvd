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
	type tokenKey struct{}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(a.opt.Upstream)
			h := pr.Out.Header
			h.Set("Authorization", "Bearer "+pr.In.Context().Value(tokenKey{}).(string))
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
			respondProxyUnavailable(w, r)
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc(http.MethodGet+" "+tunnel.AgentInfoPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(tunnel.AgentInfoResponse{Success: true, Payload: localAgentInfo(a.opt.Version)})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if a.opt.Token == nil {
			respondProxyUnavailable(w, r)
			return
		}
		token, err := a.opt.Token()
		if err != nil || token == "" {
			logger.Warn("签发本机访问令牌失败", "error", err)
			respondProxyUnavailable(w, r)
			return
		}
		proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, token)))
	})
	return mux
}

// ─── 辅助函数 ───

// respondProxyUnavailable 返回本机服务不可用的 502 响应。
func respondProxyUnavailable(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": i18n.TR(r, "本机 isrvd 不可用")})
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
		Features: []string{tunnel.FeaturePortMap, tunnel.FeatureChannels},
	}
}
