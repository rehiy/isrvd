package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/websocket"

	"isrvd/server/service/webssh"
)

func newWebsshHandlerApp(t *testing.T) *App {
	t.Helper()
	initAppConfig(t)
	svc, err := webssh.NewService()
	if err != nil {
		t.Fatal(err)
	}
	return &App{serviceGeneration: &serviceGeneration{websshSvc: svc}, wsConfig: &websocket.ServerConfig{}}
}

func callWebssh(t *testing.T, app *App, handler gin.HandlerFunc, method, target string, body any, params gin.Params, status int, message string) {
	t.Helper()
	c, w := caddyJSONContext(t, method, target, body)
	c.Params = params
	handler(c)
	filerStatus(t, w, status, message)
}

func TestWebSSHCredentialHandlers(t *testing.T) {
	app := newWebsshHandlerApp(t)
	svc := app.websshSvc
	h := func(a *App) gin.HandlerFunc { return a.websshCredentialList }
	callWebssh(t, app, h(app), http.MethodGet, "/api/ssh/credentials", nil, nil, http.StatusOK, "")

	inspect := func(a *App) gin.HandlerFunc { return a.websshCredentialInspect }
	callWebssh(t, app, inspect(app), http.MethodGet, "/api/ssh/credential/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "凭据不存在")

	create := func(a *App) gin.HandlerFunc { return a.websshCredentialCreate }
	callWebssh(t, app, create(app), http.MethodPost, "/api/ssh/credential", `{}`, nil, http.StatusBadRequest, "")
	callWebssh(t, app, create(app), http.MethodPost, "/api/ssh/credential", map[string]string{"name": "cred", "user": "tester", "password": "secret"}, nil, http.StatusOK, "SSH 凭据添加成功")
	credID := svc.CredentialList()[0].ID
	callWebssh(t, app, inspect(app), http.MethodGet, "/api/ssh/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "cred")

	update := func(a *App) gin.HandlerFunc { return a.websshCredentialUpdate }
	callWebssh(t, app, update(app), http.MethodPut, "/api/ssh/credential/"+credID, `{}`, gin.Params{{Key: "id", Value: credID}}, http.StatusBadRequest, "")
	callWebssh(t, app, update(app), http.MethodPut, "/api/ssh/credential/"+credID, map[string]string{"name": "cred2", "user": "tester", "password": "secret"}, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "SSH 凭据更新成功")
	callWebssh(t, app, update(app), http.MethodPut, "/api/ssh/credential/missing", map[string]string{"name": "cred2", "user": "tester"}, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")

	hostCreate := func(a *App) gin.HandlerFunc { return a.websshHostCreate }
	callWebssh(t, app, hostCreate(app), http.MethodPost, "/api/ssh/host", map[string]string{"name": "host", "addr": "127.0.0.1:1", "credentialId": credID}, nil, http.StatusOK, "SSH 主机添加成功")

	deleteCred := func(a *App) gin.HandlerFunc { return a.websshCredentialDelete }
	callWebssh(t, app, deleteCred(app), http.MethodDelete, "/api/ssh/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusConflict, "")
	hostID := svc.HostList()[0].ID
	hostDelete := func(a *App) gin.HandlerFunc { return a.websshHostDelete }
	callWebssh(t, app, hostDelete(app), http.MethodDelete, "/api/ssh/host/"+hostID, nil, gin.Params{{Key: "id", Value: hostID}}, http.StatusOK, "SSH 主机删除成功")
	callWebssh(t, app, deleteCred(app), http.MethodDelete, "/api/ssh/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "SSH 凭据删除成功")
	callWebssh(t, app, deleteCred(app), http.MethodDelete, "/api/ssh/credential/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}

func TestWebSSHHostHandlers(t *testing.T) {
	app := newWebsshHandlerApp(t)
	svc := app.websshSvc
	callWebssh(t, app, app.websshHostList, http.MethodGet, "/api/ssh/hosts", nil, nil, http.StatusOK, "")
	callWebssh(t, app, app.websshHostInspect, http.MethodGet, "/api/ssh/host/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "主机不存在")
	callWebssh(t, app, app.websshHostCreate, http.MethodPost, "/api/ssh/host", `{}`, nil, http.StatusBadRequest, "")
	callWebssh(t, app, app.websshHostCreate, http.MethodPost, "/api/ssh/host", map[string]string{"name": "host", "addr": "127.0.0.1:1", "user": "tester", "password": "secret"}, nil, http.StatusOK, "SSH 主机添加成功")
	callWebssh(t, app, app.websshHostCreate, http.MethodPost, "/api/ssh/host", map[string]string{"name": "bad", "addr": "127.0.0.1:1", "credentialId": "missing"}, nil, http.StatusBadRequest, "")
	id := svc.HostList()[0].ID
	params := gin.Params{{Key: "id", Value: id}}
	callWebssh(t, app, app.websshHostInspect, http.MethodGet, "/api/ssh/host/"+id, nil, params, http.StatusOK, "host")
	callWebssh(t, app, app.websshHostUpdate, http.MethodPut, "/api/ssh/host/"+id, `{}`, params, http.StatusBadRequest, "")
	callWebssh(t, app, app.websshHostUpdate, http.MethodPut, "/api/ssh/host/"+id, map[string]string{"name": "host2", "addr": "127.0.0.1:2", "user": "tester", "password": "secret"}, params, http.StatusOK, "SSH 主机更新成功")
	callWebssh(t, app, app.websshHostUpdate, http.MethodPut, "/api/ssh/host/missing", map[string]string{"name": "host2", "addr": "127.0.0.1:2"}, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
	callWebssh(t, app, app.websshHostDelete, http.MethodDelete, "/api/ssh/host/"+id, nil, params, http.StatusOK, "SSH 主机删除成功")
	callWebssh(t, app, app.websshHostDelete, http.MethodDelete, "/api/ssh/host/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}

func TestWebSSHSFTPHandlerErrorPaths(t *testing.T) {
	app := newWebsshHandlerApp(t)
	params := gin.Params{{Key: "id", Value: "missing"}}
	base := "/api/sftp/missing"

	for _, tt := range []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    any
		status  int
		message string
	}{
		{name: "list", handler: app.websshSFTPList, method: http.MethodGet, target: base + "/ls", status: http.StatusBadRequest},
		{name: "download empty path", handler: app.websshSFTPDownload, method: http.MethodGet, target: base + "/download", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "download", handler: app.websshSFTPDownload, method: http.MethodGet, target: base + "/download?path=/tmp/a", status: http.StatusBadRequest},
		{name: "delete empty path", handler: app.websshSFTPDelete, method: http.MethodDelete, target: base + "/rm", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "delete recursive", handler: app.websshSFTPDelete, method: http.MethodDelete, target: base + "/rm?path=/tmp/a&recursive=true", status: http.StatusBadRequest},
		{name: "mkdir bind", handler: app.websshSFTPMkdir, method: http.MethodPost, target: base + "/mkdir", body: `{}`, status: http.StatusBadRequest},
		{name: "mkdir", handler: app.websshSFTPMkdir, method: http.MethodPost, target: base + "/mkdir", body: `{"path":"/tmp/a"}`, status: http.StatusBadRequest},
		{name: "rename bind", handler: app.websshSFTPRename, method: http.MethodPost, target: base + "/rename", body: `{}`, status: http.StatusBadRequest},
		{name: "rename", handler: app.websshSFTPRename, method: http.MethodPost, target: base + "/rename", body: `{"oldPath":"/a","newPath":"/b"}`, status: http.StatusBadRequest},
		{name: "chmod bind", handler: app.websshSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{}`, status: http.StatusBadRequest},
		{name: "chmod invalid mode", handler: app.websshSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{"path":"/a","mode":"nope"}`, status: http.StatusBadRequest, message: "无效的权限格式"},
		{name: "chmod", handler: app.websshSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{"path":"/a","mode":"0755"}`, status: http.StatusBadRequest},
		{name: "chown bind", handler: app.websshSFTPChown, method: http.MethodPost, target: base + "/chown", body: `{}`, status: http.StatusBadRequest},
		{name: "chown", handler: app.websshSFTPChown, method: http.MethodPost, target: base + "/chown", body: `{"path":"/a","uid":1,"gid":1}`, status: http.StatusBadRequest},
		{name: "read empty path", handler: app.websshSFTPRead, method: http.MethodGet, target: base + "/read", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "read", handler: app.websshSFTPRead, method: http.MethodGet, target: base + "/read?path=/a", status: http.StatusBadRequest},
		{name: "write bind", handler: app.websshSFTPWrite, method: http.MethodPost, target: base + "/write", body: `[1]`, status: http.StatusBadRequest},
		{name: "write", handler: app.websshSFTPWrite, method: http.MethodPost, target: base + "/write", body: `{"path":"/a","content":"x"}`, status: http.StatusBadRequest},
		{name: "write create only", handler: app.websshSFTPWrite, method: http.MethodPost, target: base + "/write?createOnly=true", body: `{"path":"/a","content":"x"}`, status: http.StatusBadRequest},
		{name: "dir size empty path", handler: app.websshSFTPDirSize, method: http.MethodGet, target: base + "/dir-size", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "dir size", handler: app.websshSFTPDirSize, method: http.MethodGet, target: base + "/dir-size?path=/a", status: http.StatusInternalServerError, message: "无法计算目录大小"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			callWebssh(t, app, tt.handler, tt.method, tt.target, tt.body, params, tt.status, tt.message)
		})
	}

	callWebssh(t, app, app.websshSFTPWrite, http.MethodPost, base+"/write",
		map[string]string{"path": "/a", "content": strings.Repeat("x", 8<<20+1)}, params,
		http.StatusRequestEntityTooLarge, "在线编辑上限")
	callWebssh(t, app, app.websshTerminal, http.MethodGet, "/api/ssh/to/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}
