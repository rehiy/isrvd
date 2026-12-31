package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/pkgs/helper"
	"isrvd/server/i18n"
)

// webSocketUpgradedKey 标记请求已升级为 WebSocket，后续不能再写普通响应。
const webSocketUpgradedKey = "webSocketUpgraded"

// languageMiddleware 将协商后的语言写入普通请求 context。
func languageMiddleware(c *gin.Context) {
	setRequestLanguage(c)
	c.Next()
}

// lifecycleMiddleware 固定一次请求使用的服务代际，并在重载时取消长请求。
func (app *App) lifecycleMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestGeneration := app.tryLockRequestServices()
		if requestGeneration == nil {
			respondError(c, http.StatusServiceUnavailable, "服务正在重载")
			c.Abort()
			return
		}
		requestCtx, cancel := context.WithCancel(c.Request.Context())
		stop := context.AfterFunc(requestGeneration, cancel)
		c.Request = c.Request.WithContext(requestCtx)
		defer func() {
			stop()
			cancel()
			app.servicesMu.RUnlock()
		}()
		if c.Request.Body != nil && c.Request.Body != http.NoBody && !helper.IsWebSocket(c.Request) {
			controller := http.NewResponseController(c.Writer)
			interrupted := make(chan struct{})
			stopRead := context.AfterFunc(requestCtx, func() {
				defer close(interrupted)
				_ = controller.SetReadDeadline(time.Now())
			})
			defer func() {
				if !stopRead() {
					<-interrupted
				}
			}()
		}
		c.Next()
	}
}

// AuthMiddleware 认证中间件
// - AccessAnon 路由：可选认证，失败时放行
// - 其他路由：强制认证，失败时返回 401
func (app *App) authMiddleware(routeIndex map[string]Route) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth := app.accountSvc.Auth
		route, ok := lookupRoute(routeIndex, c)
		allowQueryToken := ok && route.QueryToken
		if ok && route.Access == AccessAnon {
			if username, _ := auth(c.Request, allowQueryToken); username != "" {
				c.Set("username", username)
			}
			c.Next()
			return
		}

		username, errMsg := auth(c.Request, allowQueryToken)
		if username == "" {
			respondError(c, http.StatusUnauthorized, errMsg)
			c.Abort()
			return
		}
		c.Set("username", username)
		c.Next()
	}
}

// PermMiddleware 权限验证中间件
// 基于 METHOD+PATH 进行集中式权限校验
func (app *App) permMiddleware(routeIndex map[string]Route) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		route, ok := lookupRoute(routeIndex, c)
		if path == "" || !ok {
			respondError(c, http.StatusForbidden, "未授权的访问路径")
			c.Abort()
			return
		}

		// 防御性校验：非匿名路由必须已认证。
		// 正常情况下 AuthMiddleware 已保证此处 username 非空（否则已返回 401），
		// 此处作为兜底断言，避免 AuthMiddleware 被误改或绕过时越权放行。
		if route.Access != AccessAnon && c.GetString("username") == "" {
			respondError(c, http.StatusForbidden, "请先登录")
			c.Abort()
			return
		}

		// 仅 AccessPerm 且声明了 Module 的路由才执行细粒度权限校验；
		// AccessAuth 路由登录即可访问，无需 PermCheck。
		if err := app.checkRoutePerm(c.GetString("username"), c.Request.Method, route, routeIndex); err != nil {
			respondError(c, http.StatusForbidden, err.Error())
			c.Abort()
			return
		}

		c.Next()
	}
}

// checkRoutePerm 校验路由所需的主权限及附加权限（单机中间件与中控网关共用）。
func (app *App) checkRoutePerm(username, method string, route Route, routeIndex map[string]Route) error {
	if route.Access != AccessPerm || route.Module == "" {
		return nil
	}
	if err := app.accountSvc.PermCheck(username, route.Label, method, APINamespace+route.Path); err != nil {
		return err
	}
	if route.ExtraPerm != "" {
		extra, ok := routeIndex[route.ExtraPerm]
		extraMethod, extraPath, valid := strings.Cut(route.ExtraPerm, " ")
		if !ok || !valid {
			return errors.New("未授权的访问路径")
		}
		if err := app.accountSvc.PermCheck(username, extra.Label, extraMethod, extraPath); err != nil {
			return err
		}
	}
	return nil
}

// AuditMiddleware 操作审计中间件
// 根据路由 Audit 策略决定是否记录：0 按 Method，<0 忽略，>0 强制记录。
func (app *App) auditMiddleware(routeIndex map[string]Route) gin.HandlerFunc {
	return func(c *gin.Context) {
		route, _ := lookupRoute(routeIndex, c)
		isWS := helper.IsWebSocket(c.Request)
		if !route.Audit.allows(c.Request, isWS) {
			c.Next()
			return
		}

		startTime := time.Now()
		var body string
		if !isWS {
			body = app.auditSvc.BodyRead(c.Request)
		}

		c.Next()
		status := c.Writer.Status()
		if c.GetBool(webSocketUpgradedKey) {
			status = http.StatusSwitchingProtocols
		}
		app.auditSvc.AuditRecord(c.Request, c.GetString("username"), c.ClientIP(), status, startTime, body)
	}
}

// allows 判断请求是否需要审计：WebSocket 与非 GET 请求默认记录。
func (a AuditLevel) allows(r *http.Request, isWS bool) bool {
	return a > AuditByMethod || a == AuditByMethod && (isWS || r.Method != http.MethodGet)
}

// securityMiddleware 安全响应头中间件
func securityMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 防止点击劫持
		c.Header("X-Frame-Options", "DENY")
		// 防止 MIME 类型嗅探
		c.Header("X-Content-Type-Options", "nosniff")
		// XSS 保护
		c.Header("X-XSS-Protection", "1; mode=block")
		// 引用策略
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		// CSP：限制资源加载和脚本执行，降低 XSS 风险
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")

		c.Next()
	}
}

// ─── 辅助函数 ───

// setRequestLanguage 协商请求语言并写入请求 context。
func setRequestLanguage(c *gin.Context) {
	c.Request = c.Request.WithContext(i18n.WithLanguage(c.Request.Context(), i18n.Negotiate(c.Request)))
	// 查询参数已经体现在 URL 中，缓存只需额外按请求头区分。
	c.Writer.Header().Add("Vary", "Accept-Language")
}

// lookupRoute 查找请求对应的路由定义，先按实际路径，再按 Gin 路由模板。
func lookupRoute(routeIndex map[string]Route, c *gin.Context) (Route, bool) {
	if route, ok := matchRoute(routeIndex, c.Request.Method, c.Request.URL.Path); ok {
		return route, true
	}
	return matchRoute(routeIndex, c.Request.Method, c.FullPath())
}

// matchRoute 按方法与路径匹配路由，未命中时回退到 ANY。
func matchRoute(routeIndex map[string]Route, method, path string) (Route, bool) {
	route, ok := routeIndex[method+" "+path]
	if !ok {
		route, ok = routeIndex["ANY "+path]
	}
	return route, ok
}
