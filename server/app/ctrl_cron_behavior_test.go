package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/cron"
)

func newCronHandlerApp(t *testing.T) (*App, *cron.Service) {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	initAppConfig(t)
	svc := cron.NewService(t.Context(), config.Current(), nil, cron.NewRuntime())
	t.Cleanup(func() {
		select {
		case <-svc.Close():
		case <-time.After(5 * time.Second):
		}
	})
	return &App{serviceGeneration: &serviceGeneration{cronSvc: svc}}, svc
}

func TestCronHandlerBranches(t *testing.T) {
	app, svc := newCronHandlerApp(t)
	callBehaviorHandler(t, app.cronTypeList, http.MethodGet, "/api/cron/types", nil, nil, http.StatusOK, "获取脚本类型成功")
	callBehaviorHandler(t, app.cronJobList, http.MethodGet, "/api/cron/jobs", nil, nil, http.StatusOK, "获取任务列表成功")

	valid := `{"name":"job","schedule":"0 * * * *","type":"SHELL","content":"echo hi","enabled":true}`
	callBehaviorHandler(t, app.cronJobCreate, http.MethodPost, "/api/cron/jobs", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.cronJobCreate, http.MethodPost, "/api/cron/jobs", `{"name":"bad","schedule":"invalid","type":"SHELL","content":"echo hi"}`, nil, http.StatusBadRequest, "invalid schedule")
	callBehaviorHandler(t, app.cronJobCreate, http.MethodPost, "/api/cron/jobs", valid, nil, http.StatusOK, "任务创建成功")
	jobs := svc.JobList()
	if len(jobs) != 1 {
		t.Fatalf("jobs = %v", jobs)
	}
	id := jobs[0].ID
	params := gin.Params{{Key: "id", Value: id}}

	callBehaviorHandler(t, app.cronJobUpdate, http.MethodPut, "/api/cron/jobs/"+id, `{}`, params, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.cronJobUpdate, http.MethodPut, "/api/cron/jobs/"+id, valid, params, http.StatusOK, "任务更新成功")
	callBehaviorHandler(t, app.cronJobRun, http.MethodPost, "/api/cron/jobs/missing/run", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "")
	callBehaviorHandler(t, app.cronJobRun, http.MethodPost, "/api/cron/jobs/"+id+"/run", nil, params, http.StatusOK, "任务已触发执行")

	callBehaviorHandler(t, app.cronJobStatusPatch, http.MethodPatch, "/api/cron/jobs/"+id, `[1]`, params, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.cronJobStatusPatch, http.MethodPatch, "/api/cron/jobs/"+id, `{"enabled":false}`, params, http.StatusOK, "任务状态更新成功")
	callBehaviorHandler(t, app.cronJobStatusPatch, http.MethodPatch, "/api/cron/jobs/missing", `{"enabled":true}`, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")

	callBehaviorHandler(t, app.cronJobLogs, http.MethodGet, "/api/cron/jobs/"+id+"/logs?limit=abc", nil, params, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.cronJobLogs, http.MethodGet, "/api/cron/jobs/"+id+"/logs?limit=101", nil, params, http.StatusOK, "获取执行历史成功")

	callBehaviorHandler(t, app.cronJobDelete, http.MethodDelete, "/api/cron/jobs/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "")
	callBehaviorHandler(t, app.cronJobDelete, http.MethodDelete, "/api/cron/jobs/"+id, nil, params, http.StatusOK, "任务删除成功")
}
