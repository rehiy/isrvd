package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"isrvd/server/service/monitor"
	"isrvd/server/service/swarm"
)

func (app *App) defineMonitorRoutes() []Route {
	return []Route{
		{Method: "GET", Path: "/monitor/host", Handler: app.monitorHostInspect, Module: "monitor", Label: "查询主机监控"},
		{Method: "GET", Path: "/monitor/container", Handler: app.monitorContainerInspect, Module: "monitor", Label: "查询容器监控"},
		{Method: "GET", Path: "/monitor/containers", Handler: app.monitorContainerSnapshotInspect, Module: "monitor", Label: "批量查询容器监控", ExtraPerm: "GET /api/docker/containers"},
		{Method: "GET", Path: "/monitor/apisix", Handler: app.monitorApisixInspect, Module: "monitor", Label: "查询 APISIX 监控"},
		{Method: "GET", Path: "/monitor/caddy", Handler: app.monitorCaddyInspect, Module: "monitor", Label: "查询 Caddy 监控"},
		{Method: "GET", Path: "/monitor/swarm", Handler: app.monitorSwarmInspect, Module: "monitor", Label: "查询 Swarm 监控", AvailabilityModule: "docker"},
	}
}

type monitorRecordResponse struct {
	Ts          int64                 `json:"ts"`
	Data        json.RawMessage       `json:"data"`
	ContainerID string                `json:"container_id,omitempty"`
	Swarm       *monitorSwarmIdentity `json:"swarm,omitempty"`
}

type monitorSwarmIdentity struct {
	ServiceID string `json:"serviceID"`
	TaskID    string `json:"taskID"`
	NodeID    string `json:"nodeID"`
}

func (app *App) monitorHostInspect(c *gin.Context) {
	if app.monitorCollector == nil {
		respondError(c, http.StatusServiceUnavailable, "监控采集器未启动")
		return
	}
	ctx := c.Request.Context()
	since := monitorHistoryWindow(c)
	if since == 0 {
		respondSuccess(c, "ok", monitorRecordPayload(app.monitorCollector.HostStatCollectNow(ctx)))
		return
	}
	records, err := app.monitorCollector.History(ctx, "", since)
	respondResult(c, monitorHistoryPayload(records), err)
}

func (app *App) monitorContainerInspect(c *gin.Context) {
	if app.monitorCollector == nil {
		respondError(c, http.StatusServiceUnavailable, "监控采集器未启动")
		return
	}
	id := c.Query("id")
	if id == "" {
		respondError(c, http.StatusBadRequest, "缺少容器 ID")
		return
	}
	ctx := c.Request.Context()
	since := monitorHistoryWindow(c)
	if since == 0 {
		respondSuccess(c, "ok", monitorRecordPayload(app.monitorCollector.ContainerStatCollectNow(ctx, id)))
		return
	}
	var records []monitor.Record
	var err error
	if name := c.Query("name"); name != "" {
		records, err = app.monitorCollector.HistoryByName(ctx, id, name, since)
	} else {
		records, err = app.monitorCollector.History(ctx, id, since)
	}
	respondResult(c, monitorHistoryPayload(records), err)
}

func (app *App) monitorContainerSnapshotInspect(c *gin.Context) {
	if app.monitorCollector == nil {
		respondError(c, http.StatusServiceUnavailable, "监控采集器未启动")
		return
	}
	snapshot, err := app.monitorCollector.ContainerSnapshot(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取监控数据失败")
		return
	}
	respondSuccess(c, "查询成功", snapshot)
}

func (app *App) monitorApisixInspect(c *gin.Context) {
	since, err := bindGatewayMonitorWindow(c)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *monitor.ApisixMonitorResult
	result, err = app.apisixMonitor.Inspect(c.Request.Context(), since)
	if monitorInspectFailed(c, err, "读取网关监控失败") {
		return
	}
	respondSuccess(c, "查询成功", result)
}

func (app *App) monitorCaddyInspect(c *gin.Context) {
	since, err := bindGatewayMonitorWindow(c)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *monitor.CaddyMonitorResult
	result, err = app.caddyMonitor.Inspect(c.Request.Context(), since)
	if monitorInspectFailed(c, err, "读取网关监控失败") {
		return
	}
	respondSuccess(c, "查询成功", result)
}

func (app *App) monitorSwarmInspect(c *gin.Context) {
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
	if monitorInspectFailed(c, err, "获取监控数据失败") {
		return
	}
	respondSuccess(c, "查询成功", result)
}

// ─── 辅助函数 ───

// monitorHistoryWindow 保留主机和容器查询的默认窗口及非法值回退规则。
func monitorHistoryWindow(c *gin.Context) int64 {
	since, err := strconv.ParseInt(c.DefaultQuery("since", "3600"), 10, 64)
	if err != nil || since < 0 {
		return 3600
	}
	return since
}

func monitorRecordPayload(record *monitor.Record) *monitorRecordResponse {
	if record == nil {
		return nil
	}
	payload := projectMonitorRecord(*record)
	return &payload
}

// projectMonitorRecord 保留原始载荷中的未知字段，但不直接发送存储记录。
func projectMonitorRecord(record monitor.Record) monitorRecordResponse {
	response := monitorRecordResponse{Ts: record.Ts, Data: record.Data, ContainerID: record.ContainerID}
	if identity := record.Swarm; identity != nil {
		response.Swarm = &monitorSwarmIdentity{
			ServiceID: identity.ServiceID, TaskID: identity.TaskID, NodeID: identity.NodeID,
		}
	}
	return response
}

func monitorHistoryPayload(records []monitor.Record) []monitorRecordResponse {
	if records == nil {
		return nil
	}
	payload := make([]monitorRecordResponse, len(records))
	for i, record := range records {
		payload[i] = projectMonitorRecord(record)
	}
	return payload
}

func bindGatewayMonitorWindow(c *gin.Context) (int64, error) {
	var query struct {
		Since int64 `form:"since" binding:"min=0"` // 时间窗口（秒），0 只读取最新缓存
	}
	err := c.ShouldBindQuery(&query)
	return query.Since, err
}

func monitorInspectFailed(c *gin.Context, err error, message string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, monitor.ErrUnavailable):
		respondError(c, http.StatusServiceUnavailable, err.Error())
	default:
		respondError(c, http.StatusInternalServerError, message)
	}
	return true
}
