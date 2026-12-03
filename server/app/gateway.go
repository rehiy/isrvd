package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"isrvd/pkgs/helper"
	"isrvd/server/i18n"
	"isrvd/server/service/node"
)

// 本文件是 app 面向中控网关的全部入口：网关所需的路由信息、认证与权限校验。
// 仅中控模式使用；其他模式不构建权限索引，也不会被网关调用。

var (
	errNotLoggedIn        = errors.New("未登录或登录已过期")
	errForbiddenPath      = errors.New("未授权的访问路径")
	errGatewayUnavailable = errors.New("中控 isrvd 不可用")
)

// centerModules 节点视角下仍由中控处理、不转发给受管机的模块：账号体系与 AI 助手始终作用于中控。
var centerModules = []string{"account", "copilot"}

// GatewayNodeModules 返回节点视角下转发给受管机的业务模块（/api/<模块>/ 的首段）。
func GatewayNodeModules() []string {
	var nodeModules []string
	for _, route := range (&App{}).collectRoutes() {
		_, rest, _ := strings.Cut(route.Path, "/")
		module, _, _ := strings.Cut(rest, "/")
		if !slices.Contains(centerModules, module) && !slices.Contains(nodeModules, module) {
			nodeModules = append(nodeModules, module)
		}
	}
	return nodeModules
}

// initGatewayPermissions 建立网关的权限匹配索引，不执行任何业务 handler。
// 本机业务路由取自 app，节点管理路由取自 service/node，账户权限列表共用相同元信息。
func (app *App) initGatewayPermissions() {
	app.gatewayPermissions = http.NewServeMux()
	app.gatewayRouteIndex = make(map[string]Route)
	for _, entry := range node.PermissionRoutes() {
		key := entry.Method + " " + entry.Path
		app.routeIndex[key] = Route{Key: key, Method: entry.Method, Path: strings.TrimPrefix(entry.Path, APINamespace), Module: "node", Label: entry.Label}
	}
	for _, route := range app.routeIndex {
		pattern := helper.MuxPattern(route.Method, APINamespace+route.Path)
		app.gatewayPermissions.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
		app.gatewayRouteIndex[pattern] = route
	}
}

// GatewayBootstrap 返回节点视角所需的中控启动数据，业务探活由目标节点提供。
// 同 GatewayAuthorize 一样，必须先由网关校验外部身份来源。
func GatewayBootstrap(r *http.Request) (int, []byte, error) {
	app := running.Load()
	if app == nil {
		return http.StatusBadGateway, nil, errGatewayUnavailable
	}
	if app.tryLockRequestServices() == nil {
		return http.StatusServiceUnavailable, nil, errors.New("服务正在重载")
	}
	defer app.servicesMu.RUnlock()

	username := app.accountSvc.GatewayUser(r, false)
	resp := &BootstrapResponse{}
	app.fillBootstrap(r.Context(), username, false, resp)
	body, err := json.Marshal(APIResponse{
		Success: true,
		Message: i18n.TR(r, "ok"),
		Payload: resp,
	})
	if err != nil {
		return http.StatusBadGateway, nil, errGatewayUnavailable
	}
	return http.StatusOK, body, nil
}

// GatewayAuthorize 为中控网关认证调用者并校验请求的规范路由权限，返回用户名和路由审计决策；
// 失败时同时返回应写出的 HTTP 状态码。认证与权限在同一次生命周期加锁内完成，读取当前账户服务，配置重载后自动生效。
// 网关须先通过 account.TrustGatewayIdentity 校验 THA 来源并清理外部身份头。
//
// 应用未就绪或正在重载返回 502，而不是 401：否则前端会把一次上游抖动当成登录过期而清掉登录态。
// 不根据中控本机的服务可用性阻止节点业务请求，实际服务由受管机提供。
func GatewayAuthorize(r *http.Request) (string, bool, int, error) {
	app := running.Load()
	if app.tryLockRequestServices() == nil {
		return "", false, http.StatusBadGateway, errGatewayUnavailable
	}
	defer app.servicesMu.RUnlock()
	if app.accountSvc == nil || app.gatewayPermissions == nil {
		return "", false, http.StatusBadGateway, errGatewayUnavailable
	}

	route, matched := app.matchGatewayRoute(r)
	username := app.accountSvc.GatewayUser(r, matched && route.Method == http.MethodGet && route.QueryToken)
	if username == "" {
		return "", false, http.StatusUnauthorized, errNotLoggedIn
	}
	if !matched {
		return "", false, http.StatusForbidden, errForbiddenPath
	}
	if err := app.checkRoutePerm(username, r.Method, route); err != nil {
		return "", false, http.StatusForbidden, err
	}
	return username, route.Audit.allows(r, helper.IsWebSocket(r)), http.StatusOK, nil
}

func (app *App) matchGatewayRoute(r *http.Request) (Route, bool) {
	// 使用与 Gin 一致的解码路径，避免 ServeMux 自动清理路径或匹配原始转义分段。
	if path.Clean(r.URL.Path) != r.URL.Path {
		return Route{}, false
	}
	lookup := &http.Request{Method: r.Method, Host: r.Host, URL: &url.URL{Path: r.URL.Path}}
	_, pattern := app.gatewayPermissions.Handler(lookup)
	route, ok := app.gatewayRouteIndex[pattern]
	// ServeMux 的 GET 模式也会匹配 HEAD，业务授权要求方法一致。
	return route, ok && (route.Method == "ANY" || route.Method == r.Method)
}
