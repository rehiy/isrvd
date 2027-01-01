package app

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/websocket"
)

// defineShellRoutes 定义 Shell 模块路由（Web 终端）
func (app *App) defineShellRoutes() []Route {
	return []Route{
		{Method: "GET", Path: "/shell", Handler: app.shellWebSocket, Module: "shell", Label: "打开 Shell 终端"},
	}
}

// shellWebSocket 打开 Shell 终端
func (app *App) shellWebSocket(c *gin.Context) {
	username := c.GetString("username")
	member := app.accountSvc.MemberInspect(username)
	if member == nil {
		logman.Error("用户不存在", "username", username)
		c.AbortWithStatus(http.StatusForbidden)
		return
	}

	shell := c.DefaultQuery("shell", "")

	app.serveWebSocket(c, 0, func(conn *websocket.ServerConn) {
		app.shellSvc.RunTerminal(c.Request.Context(), conn, shell, member.HomeDirectory)
	})
}
