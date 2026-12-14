package app

import (
	"errors"
	"net/http"
	"os"
	"path"

	"github.com/gin-gonic/gin"
)

func (app *App) dockerContainerFileList(c *gin.Context) {
	id := c.Param("id")
	dirPath := c.DefaultQuery("path", "/")
	result, err := app.dockerSvc.ContainerFileList(c.Request.Context(), id, dirPath)
	respondResult(c, result, err)
}

func (app *App) dockerContainerFileDownload(c *gin.Context) {
	id := c.Param("id")
	filePath, ok := queryPath(c)
	if !ok {
		return
	}
	src, size, err := app.dockerSvc.ContainerFileOpen(c.Request.Context(), id, filePath)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "下载失败: "+err.Error())
		return
	}
	respondFileDownload(c, path.Base(filePath), src, size, http.StatusInternalServerError)
}

func (app *App) dockerContainerFileDelete(c *gin.Context) {
	id := c.Param("id")
	targetPath, ok := queryPath(c)
	if !ok {
		return
	}
	recursive := c.Query("recursive") == "true"
	err := app.dockerSvc.ContainerFileDelete(c.Request.Context(), id, targetPath, recursive)
	respondResultMsg(c, "删除成功", nil, err)
}

func (app *App) dockerContainerFileMkdir(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"` // 要创建的目录路径
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.dockerSvc.ContainerFileMkdir(c.Request.Context(), id, req.Path)
	respondResultMsg(c, "创建成功", nil, err)
}

func (app *App) dockerContainerFileRename(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		OldPath string `json:"oldPath" binding:"required"` // 原路径
		NewPath string `json:"newPath" binding:"required"` // 新路径
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.dockerSvc.ContainerFileRename(c.Request.Context(), id, req.OldPath, req.NewPath)
	respondResultMsg(c, "重命名成功", nil, err)
}

func (app *App) dockerContainerFileRead(c *gin.Context) {
	id := c.Param("id")
	filePath, ok := queryPath(c)
	if !ok {
		return
	}
	content, err := app.dockerSvc.ContainerFileRead(c.Request.Context(), id, filePath)
	if respondEditableReadError(c, err) {
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	respondSuccess(c, "", gin.H{"content": content})
}

func (app *App) dockerContainerFileWrite(c *gin.Context) {
	id := c.Param("id")
	req, ok := bindEditableWrite(c)
	if !ok {
		return
	}
	var err error
	if c.Query("createOnly") == "true" {
		err = app.dockerSvc.ContainerFileCreateOnly(c.Request.Context(), id, req.Path, req.Content)
	} else {
		err = app.dockerSvc.ContainerFileWrite(c.Request.Context(), id, req.Path, req.Content)
	}
	if errors.Is(err, os.ErrExist) {
		respondError(c, http.StatusConflict, "文件已存在")
		return
	}
	respondResultMsg(c, "文件保存成功", nil, err)
}

func (app *App) dockerContainerFileChmod(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"` // 目标文件/目录路径
		Mode string `json:"mode" binding:"required"` // 权限模式（如 "0644"）
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	err := app.dockerSvc.ContainerFileChmod(c.Request.Context(), id, req.Path, req.Mode)
	respondResultMsg(c, "权限修改成功", nil, err)
}
