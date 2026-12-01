package app

import (
	"errors"
	"net/http"

	"github.com/docker/docker/errdefs"
	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/httpd"

	"isrvd/server/internal/monitoring"
	"isrvd/server/service/swarm"
)

// defineSwarmRoutes 定义 Swarm 模块路由
func (app *App) defineSwarmRoutes() []Route {
	return []Route{
		// Swarm 信息
		{Method: "GET", Path: "/swarm/info", Handler: app.swarmInfo, Module: "swarm", Label: "获取 Swarm 集群信息"},
		{Method: "GET", Path: "/swarm/resources", Handler: app.swarmResourcesInspect, Module: "swarm", Label: "查询 Swarm 监控", AvailabilityModule: "docker"},
		// 节点管理
		{Method: "GET", Path: "/swarm/nodes", Handler: app.swarmNodeList, Module: "swarm", Label: "查询 Swarm 节点列表"},
		{Method: "GET", Path: "/swarm/node/:id", Handler: app.swarmNodeInspect, Module: "swarm", Label: "获取 Swarm 节点详情"},
		{Method: "PUT", Path: "/swarm/node/:id/labels", Handler: app.swarmNodeLabelUpdate, Module: "swarm", Label: "更新 Swarm 节点标签"},
		{Method: "GET", Path: "/swarm/node/:id/services", Handler: app.swarmNodeServiceList, Module: "swarm", Label: "查询 Swarm 节点运行服务"},
		{Method: "POST", Path: "/swarm/node/:id/action", Handler: app.swarmNodeAction, Module: "swarm", Label: "执行 Swarm 节点操作"},
		{Method: "GET", Path: "/swarm/token", Handler: app.swarmJoinToken, Module: "swarm", Label: "获取 Swarm 加入令牌"},
		// 服务管理
		{Method: "GET", Path: "/swarm/services", Handler: app.swarmServiceList, Module: "swarm", Label: "查询 Swarm 服务列表"},
		{Method: "GET", Path: "/swarm/service/:id", Handler: app.swarmServiceInspect, Module: "swarm", Label: "获取 Swarm 服务详情"},
		{Method: "POST", Path: "/swarm/service", Handler: app.swarmServiceCreate, Module: "swarm", Label: "创建 Swarm 服务"},
		{Method: "POST", Path: "/swarm/service/:id/action", Handler: app.swarmServiceAction, Module: "swarm", Label: "执行 Swarm 服务操作"},
		{Method: "GET", Path: "/swarm/service/:id/logs", Handler: app.swarmServiceLogs, Module: "swarm", Label: "获取 Swarm 服务日志"},
		{Method: "GET", Path: "/swarm/service/:id/logs/stream", Handler: app.swarmServiceLogsStream, Module: "swarm", Label: "实时查看 Swarm 服务日志", QueryToken: true},
		// 任务
		{Method: "GET", Path: "/swarm/tasks", Handler: app.swarmTaskList, Module: "swarm", Label: "查询 Swarm 任务列表"},
	}
}

func (app *App) swarmInfo(c *gin.Context) {
	result, err := app.swarmSvc.Info(c.Request.Context())
	respondResultMsg(c, "获取 Swarm 信息成功", result, err)
}

func (app *App) swarmResourcesInspect(c *gin.Context) {
	var query struct {
		Since int64 `form:"since" binding:"oneof=0 300 3600 21600"` // 时间窗口（秒），0 只读最新采样
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *swarm.SwarmResourcesResult
	var err error
	result, err = app.swarmMonitor.Inspect(c.Request.Context(), query.Since)
	if errors.Is(err, monitoring.ErrUnavailable) {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取监控数据失败")
		return
	}
	respondSuccess(c, "查询成功", result)
}

func (app *App) swarmNodeList(c *gin.Context) {
	result, err := app.swarmSvc.NodeList(c.Request.Context())
	respondResultMsg(c, "获取节点列表成功", result, err)
}

func (app *App) swarmNodeInspect(c *gin.Context) {
	id := c.Param("id")
	result, err := app.swarmSvc.NodeInspect(c.Request.Context(), id)
	respondResultMsg(c, "获取节点详情成功", result, err)
}

func (app *App) swarmNodeServiceList(c *gin.Context) {
	result, err := app.swarmSvc.NodeServiceList(c.Request.Context(), c.Param("id"))
	respondResultMsg(c, "获取节点运行服务成功", result, err)
}

func (app *App) swarmNodeLabelUpdate(c *gin.Context) {
	var req swarm.NodeLabelUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.Validate(); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.swarmSvc.NodeLabelUpdate(c.Request.Context(), c.Param("id"), req)
	switch {
	case errdefs.IsConflict(err):
		respondError(c, http.StatusConflict, "节点已更新，请刷新后重试")
	case errdefs.IsNotFound(err):
		respondError(c, http.StatusNotFound, err.Error())
	case errdefs.IsInvalidParameter(err):
		respondError(c, http.StatusBadRequest, err.Error())
	default:
		respondResultMsg(c, "节点标签已更新", nil, err)
	}
}

func (app *App) swarmNodeAction(c *gin.Context) {
	var req struct {
		Action string `json:"action"` // 节点操作（如 drain/active/pause/remove）
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.swarmSvc.NodeAction(c.Request.Context(), c.Param("id"), req.Action)
	respondResultMsg(c, "节点操作成功", nil, err)
}

func (app *App) swarmServiceList(c *gin.Context) {
	result, err := app.swarmSvc.ServiceList(c.Request.Context())
	respondResultMsg(c, "获取服务列表成功", result, err)
}

func (app *App) swarmServiceInspect(c *gin.Context) {
	id := c.Param("id")
	result, err := app.swarmSvc.ServiceInspect(c.Request.Context(), id)
	respondResultMsg(c, "获取服务详情成功", result, err)
}

func (app *App) swarmServiceCreate(c *gin.Context) {
	var req swarm.ServiceSpec
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	id, err := app.swarmSvc.ServiceCreate(c.Request.Context(), req)
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	respondSuccess(c, "服务创建成功", gin.H{"id": id})
}

func (app *App) swarmServiceAction(c *gin.Context) {
	var req struct {
		Action   string  `json:"action"`             // 服务操作（如 scale/restart/remove）
		Replicas *uint64 `json:"replicas,omitempty"` // 目标副本数（action=scale 时使用）
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.swarmSvc.ServiceAction(c.Request.Context(), c.Param("id"), req.Action, req.Replicas)
	respondResultMsg(c, "服务操作成功", nil, err)
}

func (app *App) swarmServiceLogs(c *gin.Context) {
	serviceID := c.Param("id")
	tail := c.DefaultQuery("tail", "100")
	logs, err := app.swarmSvc.ServiceLogs(c.Request.Context(), serviceID, tail)
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	respondSuccess(c, "获取日志成功", gin.H{"logs": logs})
}

func (app *App) swarmServiceLogsStream(c *gin.Context) {
	serviceID := c.Param("id")
	if serviceID == "" {
		respondError(c, http.StatusBadRequest, "缺少服务 ID")
		return
	}
	tail := c.DefaultQuery("tail", "100")
	w, err := httpd.NewEventWriter(c.Writer)
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	app.swarmSvc.ServiceLogsStream(c.Request.Context(), w, serviceID, tail)
}

func (app *App) swarmTaskList(c *gin.Context) {
	serviceID := c.Query("serviceID")
	result, err := app.swarmSvc.TaskList(c.Request.Context(), serviceID)
	respondResultMsg(c, "获取任务列表成功", result, err)
}

func (app *App) swarmJoinToken(c *gin.Context) {
	result, err := app.swarmSvc.JoinToken(c.Request.Context())
	respondResultMsg(c, "获取加入令牌成功", result, err)
}
