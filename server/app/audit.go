package app

import (
	"net/http"
	"time"
)

// BodyRead 读取有限长度的请求体用于审计，并保证后续处理仍可读取完整内容。
func (app *App) BodyRead(r *http.Request) string {
	app.servicesMu.RLock()
	audit := app.auditSvc
	app.servicesMu.RUnlock()
	if audit == nil {
		return ""
	}
	// 读取请求体不访问审计存储，也不阻塞配置重载。
	return audit.BodyRead(r)
}

// AuditRecord 记录一次操作；请求处理完成后调用。
func (app *App) AuditRecord(r *http.Request, username, ip string, statusCode int, startTime time.Time, body string) {
	// 持读锁完成写入，避免重载在此期间关闭审计服务
	app.servicesMu.RLock()
	defer app.servicesMu.RUnlock()
	if app.auditSvc != nil {
		app.auditSvc.AuditRecord(r, username, ip, statusCode, startTime, body)
	}
}
