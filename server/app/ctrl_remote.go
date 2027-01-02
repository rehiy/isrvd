package app

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/websocket"

	"isrvd/server/service/remote"
)

// defineRemoteRoutes 定义远程管理模块路由
func (app *App) defineRemoteRoutes() []Route {
	return []Route{
		// 认证凭据管理
		{Method: "GET", Path: "/remote/credentials", Handler: app.remoteCredentialList, Module: "remote", Label: "查询远程凭据列表"},
		{Method: "GET", Path: "/remote/credential/:id", Handler: app.remoteCredentialInspect, Module: "remote", Label: "获取远程凭据详情"},
		{Method: "POST", Path: "/remote/credential", Handler: app.remoteCredentialCreate, Module: "remote", Label: "添加远程凭据"},
		{Method: "PUT", Path: "/remote/credential/:id", Handler: app.remoteCredentialUpdate, Module: "remote", Label: "更新远程凭据"},
		{Method: "DELETE", Path: "/remote/credential/:id", Handler: app.remoteCredentialDelete, Module: "remote", Label: "删除远程凭据"},
		// 主机管理
		{Method: "GET", Path: "/remote/hosts", Handler: app.remoteHostList, Module: "remote", Label: "查询远程主机列表"},
		{Method: "GET", Path: "/remote/host/:id", Handler: app.remoteHostInspect, Module: "remote", Label: "获取远程主机详情"},
		{Method: "POST", Path: "/remote/host", Handler: app.remoteHostCreate, Module: "remote", Label: "添加远程主机"},
		{Method: "PUT", Path: "/remote/host/:id", Handler: app.remoteHostUpdate, Module: "remote", Label: "更新远程主机"},
		{Method: "DELETE", Path: "/remote/host/:id", Handler: app.remoteHostDelete, Module: "remote", Label: "删除远程主机"},
		{Method: "GET", Path: "/remote/rdp/:id", Handler: app.remoteDesktop, Module: "remote", Label: "打开 RDP 桌面", QueryToken: true},
		{Method: "GET", Path: "/remote/vnc/:id", Handler: app.remoteVNCDesktop, Module: "remote", Label: "打开 VNC 桌面", QueryToken: true},
		// SSH 终端
		{Method: "GET", Path: "/remote/ssh/:id", Handler: app.remoteTerminal, Module: "remote", Label: "打开 SSH 终端", QueryToken: true},
		// SFTP 文件管理
		{Method: "GET", Path: "/remote/sftp/:id/ls", Handler: app.remoteSFTPList, Module: "remote", Label: "SFTP 列出目录"},
		{Method: "GET", Path: "/remote/sftp/:id/download", Handler: app.remoteSFTPDownload, Module: "remote", Label: "SFTP 下载文件", QueryToken: true},
		{Method: "POST", Path: "/remote/sftp/:id/upload", Handler: app.remoteSFTPUpload, Module: "remote", Label: "SFTP 上传文件"},
		{Method: "DELETE", Path: "/remote/sftp/:id/rm", Handler: app.remoteSFTPDelete, Module: "remote", Label: "SFTP 删除文件"},
		{Method: "POST", Path: "/remote/sftp/:id/mkdir", Handler: app.remoteSFTPMkdir, Module: "remote", Label: "SFTP 创建目录"},
		{Method: "POST", Path: "/remote/sftp/:id/rename", Handler: app.remoteSFTPRename, Module: "remote", Label: "SFTP 重命名"},
		{Method: "POST", Path: "/remote/sftp/:id/chmod", Handler: app.remoteSFTPChmod, Module: "remote", Label: "SFTP 修改权限"},
		{Method: "POST", Path: "/remote/sftp/:id/chown", Handler: app.remoteSFTPChown, Module: "remote", Label: "SFTP 修改所有者"},
		{Method: "GET", Path: "/remote/sftp/:id/read", Handler: app.remoteSFTPRead, Module: "remote", Label: "SFTP 读取文件"},
		{Method: "POST", Path: "/remote/sftp/:id/write", Handler: app.remoteSFTPWrite, Module: "remote", Label: "SFTP 写入文件"},
		{Method: "GET", Path: "/remote/sftp/:id/dir-size", Handler: app.remoteSFTPDirSize, Module: "remote", Label: "SFTP 计算目录大小"},
	}
}

// ─── Credential 凭据管理 ───

// remoteCredentialList 查询远程凭据列表
func (app *App) remoteCredentialList(c *gin.Context) {
	respondSuccess(c, "", app.remoteSvc.CredentialList())
}

// remoteCredentialInspect 获取远程凭据详情
func (app *App) remoteCredentialInspect(c *gin.Context) {
	id := c.Param("id")
	cred := app.remoteSvc.CredentialInspect(id)
	if cred == nil {
		respondError(c, http.StatusNotFound, "凭据不存在")
		return
	}
	respondSuccess(c, "", cred)
}

// remoteCredentialCreate 添加远程凭据
func (app *App) remoteCredentialCreate(c *gin.Context) {
	var req remote.CredentialUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	cred, err := app.remoteSvc.CredentialCreate(c.Request.Context(), &req)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程凭据添加成功", cred)
}

// remoteCredentialUpdate 更新远程凭据
func (app *App) remoteCredentialUpdate(c *gin.Context) {
	id := c.Param("id")
	var req remote.CredentialUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	cred, err := app.remoteSvc.CredentialUpdate(c.Request.Context(), id, &req)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程凭据更新成功", cred)
}

// remoteCredentialDelete 删除远程凭据
func (app *App) remoteCredentialDelete(c *gin.Context) {
	id := c.Param("id")
	if err := app.remoteSvc.CredentialDelete(c.Request.Context(), id); err != nil {
		if errors.Is(err, remote.ErrCredentialInUse) {
			respondError(c, http.StatusConflict, err.Error())
			return
		}
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程凭据删除成功", nil)
}

// ─── Host 主机管理 ───

// svcRemoteHostUpsertRequest 是 service/remote 中 HostUpsertRequest 的本地别名
type svcRemoteHostUpsertRequest = remote.HostUpsertRequest

// remoteHostList 查询远程主机列表
func (app *App) remoteHostList(c *gin.Context) {
	respondSuccess(c, "", app.remoteSvc.HostList())
}

// remoteHostInspect 获取远程主机详情
func (app *App) remoteHostInspect(c *gin.Context) {
	id := c.Param("id")
	host := app.remoteSvc.HostInspect(id)
	if host == nil {
		respondError(c, http.StatusNotFound, "主机不存在")
		return
	}
	respondSuccess(c, "", host)
}

// remoteHostCreate 添加远程主机
func (app *App) remoteHostCreate(c *gin.Context) {
	var req svcRemoteHostUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	host, err := app.remoteSvc.HostCreate(c.Request.Context(), &req)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程主机添加成功", host)
}

// remoteHostUpdate 更新远程主机
func (app *App) remoteHostUpdate(c *gin.Context) {
	id := c.Param("id")
	var req svcRemoteHostUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	host, err := app.remoteSvc.HostUpdate(c.Request.Context(), id, &req)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程主机更新成功", host)
}

// remoteHostDelete 删除远程主机
func (app *App) remoteHostDelete(c *gin.Context) {
	id := c.Param("id")
	if err := app.remoteSvc.HostDelete(c.Request.Context(), id); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "远程主机删除成功", nil)
}

// remoteTerminal 打开 SSH 终端
func (app *App) remoteTerminal(c *gin.Context) {
	id := c.Param("id")
	app.serveWebSocket(c, 0, func(conn *websocket.ServerConn) {
		app.remoteSvc.RunTerminal(conn, id)
	})
}

// remoteDesktop 打开已配置的远程桌面。
func (app *App) remoteDesktop(c *gin.Context) {
	id := c.Param("id")
	app.serveWebSocket(c, 64<<10, func(conn *websocket.ServerConn) {
		if err := app.remoteSvc.DesktopConnect(c.Request.Context(), conn, id, c.GetString("username")); err != nil {
			_ = conn.Close()
		}
	})
}

// remoteVNCDesktop 打开已配置的 VNC 桌面。
func (app *App) remoteVNCDesktop(c *gin.Context) {
	id := c.Param("id")
	app.serveWebSocket(c, 64<<10, func(conn *websocket.ServerConn) {
		if err := app.remoteSvc.VNCConnect(c.Request.Context(), conn, id); err != nil {
			_ = conn.Close()
		}
	})
}

// remoteSFTPList SFTP 列出目录
func (app *App) remoteSFTPList(c *gin.Context) {
	id := c.Param("id")
	dirPath := c.Query("path")
	result, err := app.remoteSvc.SFTPList(c.Request.Context(), id, dirPath)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "", result)
}

// remoteSFTPDownload SFTP 下载文件
func (app *App) remoteSFTPDownload(c *gin.Context) {
	id := c.Param("id")
	filePath, ok := queryPath(c)
	if !ok {
		return
	}

	src, size, err := app.remoteSvc.SFTPOpen(c.Request.Context(), id, filePath)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondFileDownload(c, "", src, size, http.StatusBadRequest)
}

// remoteSFTPDelete SFTP 删除文件
func (app *App) remoteSFTPDelete(c *gin.Context) {
	id := c.Param("id")
	targetPath, ok := queryPath(c)
	if !ok {
		return
	}
	recursive := c.Query("recursive") == "true"
	if err := app.remoteSvc.SFTPDelete(c.Request.Context(), id, targetPath, recursive); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "删除成功", nil)
}

// remoteSFTPMkdir SFTP 创建目录
func (app *App) remoteSFTPMkdir(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"` // 要创建的目录路径
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.remoteSvc.SFTPMkdir(c.Request.Context(), id, req.Path); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "创建成功", nil)
}

// remoteSFTPRename SFTP 重命名
func (app *App) remoteSFTPRename(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		OldPath string `json:"oldPath" binding:"required"` // 原路径
		NewPath string `json:"newPath" binding:"required"` // 新路径
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.remoteSvc.SFTPRename(c.Request.Context(), id, req.OldPath, req.NewPath); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "重命名成功", nil)
}

// remoteSFTPChmod 修改文件或目录权限
func (app *App) remoteSFTPChmod(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"` // 目标文件/目录路径
		Mode string `json:"mode" binding:"required"` // 权限模式，如 "0755", "0644"
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}

	// 解析权限模式
	mode, err := parseFileMode(req.Mode)
	if err != nil {
		respondError(c, http.StatusBadRequest, "无效的权限格式: "+err.Error())
		return
	}

	if err := app.remoteSvc.SFTPChmod(c.Request.Context(), id, req.Path, mode); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "权限修改成功", nil)
}

// remoteSFTPChown 修改文件或目录所有者和组
func (app *App) remoteSFTPChown(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Path string `json:"path" binding:"required"` // 目标文件/目录路径
		UID  *int   `json:"uid" binding:"required"`  // 新所有者用户 ID
		GID  *int   `json:"gid" binding:"required"`  // 新所属组 ID
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := app.remoteSvc.SFTPChown(c.Request.Context(), id, req.Path, *req.UID, *req.GID); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "所有者修改成功", nil)
}

// remoteSFTPRead 读取文件内容
func (app *App) remoteSFTPRead(c *gin.Context) {
	id := c.Param("id")
	filePath, ok := queryPath(c)
	if !ok {
		return
	}

	content, err := app.remoteSvc.SFTPRead(c.Request.Context(), id, filePath)
	if respondEditableReadError(c, err) {
		return
	}
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}

	respondSuccess(c, "", gin.H{
		"content": content,
	})
}

// remoteSFTPWrite 写入文件内容
func (app *App) remoteSFTPWrite(c *gin.Context) {
	id := c.Param("id")
	req, ok := bindEditableWrite(c)
	if !ok {
		return
	}

	var err error
	if c.Query("createOnly") == "true" {
		err = app.remoteSvc.SFTPCreateOnly(c.Request.Context(), id, req.Path, req.Content)
	} else {
		err = app.remoteSvc.SFTPWrite(c.Request.Context(), id, req.Path, req.Content)
	}
	if errors.Is(err, os.ErrExist) {
		respondError(c, http.StatusConflict, "文件已存在")
		return
	}
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}

	respondSuccess(c, "文件保存成功", nil)
}

// remoteSFTPDirSize 计算远程目录大小
func (app *App) remoteSFTPDirSize(c *gin.Context) {
	id := c.Param("id")
	dirPath, ok := queryPath(c)
	if !ok {
		return
	}

	size, err := app.remoteSvc.SFTPDirSize(c.Request.Context(), id, dirPath)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "无法计算目录大小: "+err.Error())
		return
	}

	respondSuccess(c, "计算目录大小成功", gin.H{"path": dirPath, "size": size})
}

// ─── 辅助函数 ───

// parseFileMode 解析权限字符串（如 "0755", "644"）为 os.FileMode
func parseFileMode(modeStr string) (os.FileMode, error) {
	// 如果是 3-4 位的八进制数字字符串
	if len(modeStr) == 3 || len(modeStr) == 4 {
		if mode, err := strconv.ParseUint(modeStr, 8, 32); err == nil {
			return os.FileMode(mode), nil
		}
	}
	return 0, fmt.Errorf("无法解析权限字符串: %s", modeStr)
}
