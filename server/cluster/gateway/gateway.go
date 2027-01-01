package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/websocket"

	"isrvd/pkgs/helper"
	"isrvd/server/cluster/node"
	"isrvd/server/cluster/tunnel"
)

// Options 中控网关的装配参数
type Options struct {
	Upstream       *url.URL        // 同进程 isrvd 的回环地址
	Nodes          *node.Service   // 节点服务
	AllowedOrigins func() []string // isrvd 配置的跨域白名单，用于校验转发到节点的 WebSocket；每次校验时读取，配置重载后即时生效
	RouteKeys      []string        // 应用和节点管理路由的规范权限键
	UserHeader     string          // 内部身份头名称；转发到中控自己的 isrvd 时原样带上
	Audit          Auditor         // 审计入口；节点管理与节点上的写操作、终端会话按 isrvd 的审计基线记录

	// TrustIdentity 在入口处清理并重建内部身份头：外部传入的一律丢弃；
	// 启用代理 Header 认证时由实现校验来源，把结果写入内部身份头，原始认证头不再透传。
	TrustIdentity func(r *http.Request)
	// CredentialHeaders 返回携带用户凭据、不得下发给受管机的请求头（含内部身份头）。
	CredentialHeaders func() []string

	// Authorize 复用应用当前账户服务认证调用者并校验路由权限，返回用户名和审计决策；
	// 失败时返回应写出的 HTTP 状态码及错误。
	Authorize func(r *http.Request, key string) (string, bool, int, error)
	// Bootstrap 提供节点视角需要的中控启动数据。
	Bootstrap func(r *http.Request) (int, []byte, error)
}

// gateway 持有依赖，提供节点管理与代理的处理函数。
type gateway struct {
	Options

	proxy    *httputil.ReverseProxy // 转发到中控自己的 isrvd
	mux      *http.ServeMux         // 对外路由表；节点视角下的 /api/node/* 也经它分发
	wsConfig websocket.ServerConfig

	nodeModules map[string]bool // 节点视角下转发给受管机的业务模块
	permissions *http.ServeMux
	keys        map[string]string
}

// Handler 返回中控网关：节点管理接口与 /n/<节点ID>/ 下的节点转发由它处理，
// 其余请求（含全部页面）原样转发给 upstream（同进程的 isrvd，只监听回环地址）。
// 节点切换与节点管理页面由 webview 实现，通过 isrvd 提供。
func Handler(opt Options) http.Handler {
	g := &gateway{
		Options:  opt,
		proxy:    newUpstreamProxy(opt.Upstream, opt.UserHeader),
		wsConfig: websocket.ServerConfig{WriteTimeout: 15 * time.Second},
	}
	g.initPermissions(opt.RouteKeys)
	g.mux = g.routes()
	// 入口处先清理并重建内部身份头，之后的处理只会看到网关自己写入的身份
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.TrustIdentity(r)
		g.mux.ServeHTTP(w, r)
	})
}

// routes 注册中控的节点管理、节点接入与节点代理路由。
func (g *gateway) routes() *http.ServeMux {
	mux := http.NewServeMux()
	for _, route := range PermissionRoutes() {
		mux.HandleFunc(helper.MuxPattern(route.Method, route.Path), g.authorized(func(w http.ResponseWriter, r *http.Request) {
			route.handle(g, w, r)
		}))
	}

	// 受管机接入：凭节点令牌连接，首次连接时待接入的令牌自动激活为节点
	connect := g.nodeConnect()
	mux.Handle(http.MethodGet+" "+tunnel.ConnectPath, connect)
	mux.Handle(http.MethodGet+" "+tunnel.DataPath, connect)

	// 以某个节点的视角访问：/n/<节点ID>/ 提供页面，/n/<节点ID>/api/ 转发业务接口
	mux.HandleFunc("/n/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !nodeIDPattern.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/n/"+id+"/", http.StatusFound)
	})
	mux.HandleFunc("/n/{id}/{rest...}", g.nodePath)

	mux.Handle("/", g.proxy)
	return mux
}

// initPermissions 用业务路由键构建权限匹配表，并记录可转发到节点的模块；账户、AI 助手与节点管理由中控处理。
func (g *gateway) initPermissions(keys []string) {
	g.permissions = http.NewServeMux()
	g.keys = make(map[string]string, len(keys))
	g.nodeModules = make(map[string]bool)
	for _, key := range keys {
		method, fullPath, _ := strings.Cut(key, " ")
		pattern := helper.MuxPattern(method, fullPath)
		g.permissions.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
		g.keys[pattern] = key

		module, _, _ := strings.Cut(strings.TrimPrefix(fullPath, "/api/"), "/")
		switch module {
		case "account", "copilot", "node":
			// 账户、AI 助手及节点管理始终由中控处理。
		default:
			g.nodeModules[module] = true
		}
	}
}

// routeKey 返回请求对应的业务路由键，路径不规范或方法不一致时返回空。
func (g *gateway) routeKey(r *http.Request) string {
	// 使用与本机一致的解码路径，不让 ServeMux 自动清理路径或按原始转义分段。
	if path.Clean(r.URL.Path) != r.URL.Path {
		return ""
	}
	lookup := &http.Request{Method: r.Method, Host: r.Host, URL: &url.URL{Path: r.URL.Path}}
	_, pattern := g.permissions.Handler(lookup)
	key := g.keys[pattern]
	method, _, _ := strings.Cut(key, " ")
	// ServeMux 的 GET 模式也会匹配 HEAD，业务权限仍要求方法一致。
	if method != "ANY" && method != r.Method {
		return ""
	}
	return key
}

// ─── 辅助函数 ───

// newUpstreamProxy 创建转发到中控自己 isrvd 的反向代理。
func newUpstreamProxy(upstream *url.URL, userHeader string) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(upstream)
			pr.SetXForwarded()
			if user := pr.In.Header.Get(userHeader); user != "" {
				pr.Out.Header.Set(userHeader, user)
			}
		},
		FlushInterval: -1, // SSE、日志流与 WebSocket 需要立即刷新
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			logman.Warn("转发到中控 isrvd 失败", "path", r.URL.Path, "error", err)
			fail(w, r, http.StatusBadGateway, "中控 isrvd 不可用")
		},
	}
}
