package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"isrvd/pkgs/helper"
	"isrvd/server/i18n"
)

// 对外认证接口返回给下级应用的错误。
var (
	errNotLoggedIn         = errors.New("未登录或登录已过期")
	errForbiddenPath       = errors.New("未授权的访问路径")
	errExternalUnavailable = errors.New("中控 isrvd 不可用")
)

// RouteKeys 返回本机路由和外部权限条目的规范键，不暴露业务处理函数。
func (app *App) RouteKeys() []string {
	keys := make([]string, 0, len(app.routeIndex)+len(app.options.PermissionRoutes))
	for key := range app.routeIndex {
		keys = append(keys, key)
	}
	for _, route := range app.options.PermissionRoutes {
		keys = append(keys, route.Key)
	}
	slices.Sort(keys)
	return keys
}

// ExternalAuthorize 使用当前账户服务校验外部入口已匹配的路由。入口须先校验身份来源。
func (app *App) ExternalAuthorize(r *http.Request, key string) (string, bool, int, error) {
	if app.tryLockRequestServices() == nil {
		return "", false, http.StatusBadGateway, errExternalUnavailable
	}
	defer app.servicesMu.RUnlock()
	if app.accountSvc == nil {
		return "", false, http.StatusBadGateway, errExternalUnavailable
	}

	route, matched := app.externalRoute(key)
	matched = matched && (route.Method == "ANY" || route.Method == r.Method)
	username := app.accountSvc.GatewayUser(r, matched && route.Method == http.MethodGet && route.QueryToken)
	if username == "" {
		return "", false, http.StatusUnauthorized, errNotLoggedIn
	}
	if !matched {
		return "", false, http.StatusForbidden, errForbiddenPath
	}
	if err := app.checkRoutePerm(username, r.Method, route, app.routeIndex); err != nil {
		return "", false, http.StatusForbidden, err
	}
	return username, route.Audit.allows(r, helper.IsWebSocket(r)), http.StatusOK, nil
}

// ExternalBootstrap 返回当前账户和界面配置，不探活本机业务服务。入口须先校验身份来源。
func (app *App) ExternalBootstrap(r *http.Request) (int, []byte, error) {
	if app.tryLockRequestServices() == nil {
		return http.StatusServiceUnavailable, nil, errors.New("服务正在重载")
	}
	defer app.servicesMu.RUnlock()
	if app.accountSvc == nil {
		return http.StatusBadGateway, nil, errExternalUnavailable
	}

	username := app.accountSvc.GatewayUser(r, false)
	resp := &BootstrapResponse{}
	app.fillBootstrap(r.Context(), username, false, resp)
	body, err := json.Marshal(APIResponse{Success: true, Message: i18n.TR(r, "ok"), Payload: resp})
	if err != nil {
		return http.StatusBadGateway, nil, errExternalUnavailable
	}
	return http.StatusOK, body, nil
}

// externalRoute 按路由键查找本机路由或中控附加的权限路由。
func (app *App) externalRoute(key string) (Route, bool) {
	if key != "" {
		if route, ok := app.routeIndex[key]; ok {
			return route, true
		}
		for _, route := range app.options.PermissionRoutes {
			if route.Key == key {
				return route, true
			}
		}
	}
	return Route{}, false
}
