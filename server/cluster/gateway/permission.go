package gateway

import "net/http"

// PermissionRoute 描述节点管理路由及其可分配权限。
type PermissionRoute struct {
	Method string
	Path   string
	Label  string
	handle func(*gateway, http.ResponseWriter, *http.Request)
}

// PermissionRoutes 返回节点管理路由，路径使用与账户权限一致的 :param 格式。
// 受管机隧道入口使用节点令牌认证，不参与成员权限分配。
func PermissionRoutes() []PermissionRoute {
	return []PermissionRoute{
		{http.MethodGet, "/api/node/nodes", "查询节点列表", (*gateway).nodeList},
		{http.MethodPost, "/api/node", "创建节点", (*gateway).nodeCreate},
		{http.MethodPut, "/api/node/:id", "更新节点", (*gateway).nodeUpdate},
		{http.MethodPost, "/api/node/:id/revoke", "吊销节点", (*gateway).nodeRevoke},
		{http.MethodDelete, "/api/node/:id", "删除节点", (*gateway).nodeDelete},
		{http.MethodPut, "/api/node/:id/portmap", "配置节点端口转发", (*gateway).nodePortMapUpdate},
	}
}
