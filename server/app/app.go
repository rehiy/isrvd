package app

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/httpd"
	"github.com/rehiy/libgo/websocket"

	"isrvd/public"
	"isrvd/server/config"
	"isrvd/server/service/cron"
	"isrvd/server/service/overview"
)

// APINamespace 是全部接口的路径前缀。
const APINamespace = "/api"

// RouteAccess 路由访问级别
type RouteAccess int

const (
	AccessAnon RouteAccess = -1 // 匿名
	AccessPerm RouteAccess = 0  // 需要具体权限
	AccessAuth RouteAccess = 1  // 登录即可访问
)

// AuditLevel 审计级别
type AuditLevel int

const (
	AuditIgnore   AuditLevel = -1 // 忽略
	AuditByMethod AuditLevel = 0  // 按 Method 审计
	AuditAlways   AuditLevel = 1  // 强制审计
)

// App 应用实例，持有各业务服务
type App struct {
	*gin.Engine
	*serviceGeneration
	servicesMu      sync.RWMutex
	requestCtxMu    sync.RWMutex
	cleanupWG       sync.WaitGroup
	cronRuntime     *cron.Runtime
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	options         StartOptions
	requestsCtx     context.Context
	requestsCancel  context.CancelFunc
	wsConfig        *websocket.ServerConfig
	routeIndex      map[string]Route // METHOD+完整路径 → 路由索引
}

// Route 定义单个路由的完整信息（同时用于注册、权限验证和审计控制）
type Route struct {
	Key        string          `json:"key,omitempty"` // "METHOD /api/path"
	Method     string          `json:"-"`             // HTTP 方法：GET/POST/PUT/PATCH/DELETE/ANY
	Path       string          `json:"-"`             // 路由路径（Gin 格式，支持 :param 和 *）
	Handler    gin.HandlerFunc `json:"-"`             // 处理函数
	Module     string          `json:"module"`        // 模块名，空字符串表示无需模块权限
	Label      string          `json:"label"`         // 模块显示名，用于错误提示
	Access     RouteAccess     `json:"access"`        // 访问级别，0：需要具体权限，-1：匿名，1：登录即可访问
	ExtraPerm  string          `json:"-"`             // 额外要求的权限键（"METHOD /api/path"），单机与中控网关统一校验
	Audit      AuditLevel      `json:"-"`             // 审计级别，0：按 Method 审计，-1：忽略，1：强制审计
	QueryToken bool            `json:"-"`             // 允许从 query ?token= 提取 JWT（用于 SSE/文件下载等无法携带 Header 的场景）

	AvailabilityModule string `json:"-"`                       // 可用性依赖的模块，默认使用 Module
	ExplicitGrant      bool   `json:"explicitGrant,omitempty"` // 成员编辑时须单独勾选
}

// StartOptions 由启动入口提供各部署形态额外需要的能力；零值用于单机。
type StartOptions struct {
	PermissionRoutes []Route // 外部入口的权限元数据，不注册到本机 HTTP 路由
	NodeManagement   bool    // 启动数据中的节点管理能力
	AllowEmptyOrigin bool    // 受管机接收经中控校验并移除 Origin 的请求
}

// New 初始化本机应用与服务。
func New(options StartOptions) *App {
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	cfg := config.Current()
	app := &App{
		Engine:          httpd.Engine(cfg.Server.Debug),
		lifecycleCtx:    lifecycleCtx,
		lifecycleCancel: lifecycleCancel,
		cronRuntime:     cron.NewRuntime(),
		options:         options,
		wsConfig: &websocket.ServerConfig{
			AllowedOrigins:   cfg.Server.AllowedOrigins,
			AllowEmptyOrigin: options.AllowEmptyOrigin,
		},
		routeIndex: make(map[string]Route),
	}
	app.resetRequestContext()

	// 审计 IP 一律取连接对端，不采信任何代理转发头（X-Forwarded-For / X-Real-IP 可被伪造）。
	// 部署在反向代理后时记录代理 IP；中控模式下上游与受管机的审计只见到回环/隧道来源，
	// 操作的真实客户端 IP 以中控网关的审计记录为准。
	_ = app.SetTrustedProxies(nil)

	app.serviceGeneration = prepareServices(lifecycleCtx, cfg)
	app.startServices(nil)
	app.initRoutes()

	return app
}

// Serve 在指定监听器提供服务；listener 为 nil 时使用配置地址。
func (app *App) Serve(ctx context.Context, listener net.Listener) error {
	server := &http.Server{
		Addr:              config.Current().Server.ListenAddr,
		Handler:           app.Engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			overview.ConfirmSelfUpgrade()
			return context.Background()
		},
	}
	return app.watchReload(ctx, server, listener)
}

// initRoutes 注册所有路由，服务可用性由 availableMiddleware 动态检查
func (app *App) initRoutes() {
	r := app.Group(APINamespace)

	// 全局中间件。语言协商最先执行，后续中间件与 handler 的提示文案才能按语言翻译。
	r.Use(languageMiddleware)
	// 生命周期锁必须先于读取可热更新的 WebSocket/CORS 配置。
	r.Use(app.lifecycleMiddleware())
	r.Use(app.wsConfig.CorsMiddleware())
	r.Use(securityMiddleware())
	// 先认证设置 username，再检查服务可用性；权限检查只在服务可用时执行。
	r.Use(app.authMiddleware(app.routeIndex))
	r.Use(app.availableMiddleware())
	r.Use(app.permMiddleware(app.routeIndex))
	r.Use(app.auditMiddleware(app.routeIndex))

	// 注册所有声明的模块路由
	for _, route := range app.collectRoutes() {
		app.registerRoute(r, route)
	}

	app.initStaticRoutes(http.FS(public.Efs))
}

// initStaticRoutes 注册静态资源与 SPA 回退；未匹配的 /api 路径返回 JSON 404。
func (app *App) initStaticRoutes(files http.FileSystem) {
	// NoRoute: /api/* 返回 JSON 404，其他路径走静态文件 + SPA fallback
	staticHandler := httpd.StaticServe(files, "")
	app.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if path == APINamespace || strings.HasPrefix(path, APINamespace+"/") {
			setRequestLanguage(c)
			respondError(c, http.StatusNotFound, "接口不存在")
			return
		}
		// OpenAPI 文档默认关闭，未在配置中显式开启时不对外提供
		if !config.Current().Server.OpenAPI && strings.HasPrefix(path, "/openapi") {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		c.Header("X-Frame-Options", "DENY")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("Content-Security-Policy", "frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		staticHandler(c)
	})
}

// collectRoutes 收集所有模块的路由定义。
func (app *App) collectRoutes() []Route {
	var routes []Route
	routes = append(routes, app.defineOverviewRoutes()...)
	routes = append(routes, app.defineSystemRoutes()...)
	routes = append(routes, app.defineAccountRoutes()...)
	routes = append(routes, app.defineShellRoutes()...)
	routes = append(routes, app.defineLocalRoutes()...)
	routes = append(routes, app.defineRemoteRoutes()...)
	routes = append(routes, app.defineFilerRoutes()...)
	routes = append(routes, app.defineCopilotRoutes()...)
	routes = append(routes, app.defineApisixRoutes()...)
	routes = append(routes, app.defineCaddyRoutes()...)
	routes = append(routes, app.defineMetricsRoutes()...)
	routes = append(routes, app.defineMonitorRoutes()...)
	routes = append(routes, app.defineDockerRoutes()...)
	routes = append(routes, app.defineSwarmRoutes()...)
	routes = append(routes, app.defineComposeRoutes()...)
	routes = append(routes, app.defineCronRoutes()...)
	return routes
}

// registerRoute 注册单个路由并建立索引
func (app *App) registerRoute(group *gin.RouterGroup, route Route) {
	key := route.Method + " " + APINamespace + route.Path
	route.Key = key
	app.routeIndex[key] = route

	switch route.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		group.Handle(route.Method, route.Path, route.Handler)
	case "ANY":
		group.Any(route.Path, route.Handler)
	}
}

// serveWebSocket 完成 WebSocket 升级并执行会话，请求取消时主动断开连接。
func (app *App) serveWebSocket(c *gin.Context, readLimit int64, serve func(*websocket.ServerConn)) {
	ctx := c.Request.Context()
	cfg := *app.wsConfig
	if readLimit > 0 {
		cfg.ReadLimit = readLimit
	}
	cfg.Handler(func(conn *websocket.ServerConn) {
		c.Set(webSocketUpgradedKey, true)
		stop := context.AfterFunc(ctx, func() { _ = conn.Conn.Close() })
		defer stop()
		serve(conn)
	})(c)
}
