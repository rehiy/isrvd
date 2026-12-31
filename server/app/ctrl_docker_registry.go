package app

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"isrvd/server/service/docker"
)

// dockerRegistryRequest 是 service/docker 中 RegistryUpsertRequest 的本地别名
type dockerRegistryRequest = docker.RegistryUpsertRequest

// dockerRegistryList 查询镜像仓库列表
func (app *App) dockerRegistryList(c *gin.Context) {
	respondSuccess(c, "获取镜像仓库列表成功", app.dockerSvc.RegistryList())
}

// dockerRegistryCreate 添加镜像仓库
func (app *App) dockerRegistryCreate(c *gin.Context) {
	var req dockerRegistryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.dockerSvc.RegistryCreate(c.Request.Context(), req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "镜像仓库添加成功", nil)
}

// dockerRegistryUpdate 更新镜像仓库
func (app *App) dockerRegistryUpdate(c *gin.Context) {
	originalURL := c.Query("url")
	if originalURL == "" {
		respondError(c, http.StatusBadRequest, "缺少 url 参数")
		return
	}
	var req dockerRegistryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.dockerSvc.RegistryUpdate(c.Request.Context(), originalURL, req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "镜像仓库更新成功", nil)
}

// dockerRegistryDelete 删除镜像仓库
func (app *App) dockerRegistryDelete(c *gin.Context) {
	url := c.Query("url")
	if url == "" {
		respondError(c, http.StatusBadRequest, "缺少 url 参数")
		return
	}
	if err := app.dockerSvc.RegistryDelete(c.Request.Context(), url); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "镜像仓库删除成功", nil)
}
