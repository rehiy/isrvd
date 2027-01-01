package app

import (
	"net/http"
	"testing"

	"isrvd/server/config"
	"isrvd/server/service/docker"
)

func newRegistryHandlerApp(t *testing.T) *App {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	initAppConfig(t)
	svc, err := docker.NewService(config.Current().Docker)
	if err != nil {
		t.Fatal(err)
	}
	return &App{serviceGeneration: &serviceGeneration{dockerSvc: svc}}
}

func TestDockerRegistryHandlerBranches(t *testing.T) {
	app := newRegistryHandlerApp(t)
	callBehaviorHandler(t, app.dockerRegistryList, http.MethodGet, "/api/docker/registries", nil, nil, http.StatusOK, "获取镜像仓库列表成功")

	valid := `{"name":"hub","url":"registry.example.invalid"}`
	callBehaviorHandler(t, app.dockerRegistryCreate, http.MethodPost, "/api/docker/registry", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.dockerRegistryCreate, http.MethodPost, "/api/docker/registry", valid, nil, http.StatusOK, "镜像仓库添加成功")
	callBehaviorHandler(t, app.dockerRegistryCreate, http.MethodPost, "/api/docker/registry", valid, nil, http.StatusBadRequest, "仓库地址已存在")
	callBehaviorHandler(t, app.dockerRegistryList, http.MethodGet, "/api/docker/registries", nil, nil, http.StatusOK, "hub")

	base := "/api/docker/registry?url=registry.example.invalid"
	updated := `{"name":"hub-renamed","url":"registry.example.invalid"}`
	callBehaviorHandler(t, app.dockerRegistryUpdate, http.MethodPut, "/api/docker/registry", valid, nil, http.StatusBadRequest, "缺少 url 参数")
	callBehaviorHandler(t, app.dockerRegistryUpdate, http.MethodPut, base, `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.dockerRegistryUpdate, http.MethodPut, "/api/docker/registry?url=missing.invalid", valid, nil, http.StatusBadRequest, "仓库不存在")
	callBehaviorHandler(t, app.dockerRegistryUpdate, http.MethodPut, base, updated, nil, http.StatusOK, "镜像仓库更新成功")

	callBehaviorHandler(t, app.dockerRegistryDelete, http.MethodDelete, "/api/docker/registry", nil, nil, http.StatusBadRequest, "缺少 url 参数")
	callBehaviorHandler(t, app.dockerRegistryDelete, http.MethodDelete, "/api/docker/registry?url=missing.invalid", nil, nil, http.StatusBadRequest, "仓库不存在")
	callBehaviorHandler(t, app.dockerRegistryDelete, http.MethodDelete, base, nil, nil, http.StatusOK, "镜像仓库删除成功")
}
