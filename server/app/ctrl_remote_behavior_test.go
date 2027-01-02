package app

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gorillawebsocket "github.com/gorilla/websocket"
	"github.com/rehiy/libgo/websocket"

	"isrvd/server/service/remote"
)

func newRemoteHandlerApp(t *testing.T) *App {
	t.Helper()
	initAppConfig(t)
	svc, err := remote.NewService()
	if err != nil {
		t.Fatal(err)
	}
	return &App{serviceGeneration: &serviceGeneration{remoteSvc: svc}, wsConfig: &websocket.ServerConfig{}}
}

func TestRemoteCredentialHandlers(t *testing.T) {
	app := newRemoteHandlerApp(t)
	svc := app.remoteSvc
	h := func(a *App) gin.HandlerFunc { return a.remoteCredentialList }
	callBehaviorHandler(t, h(app), http.MethodGet, "/api/remote/credentials", nil, nil, http.StatusOK, "")

	inspect := func(a *App) gin.HandlerFunc { return a.remoteCredentialInspect }
	callBehaviorHandler(t, inspect(app), http.MethodGet, "/api/remote/credential/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "凭据不存在")

	create := func(a *App) gin.HandlerFunc { return a.remoteCredentialCreate }
	callBehaviorHandler(t, create(app), http.MethodPost, "/api/remote/credential", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, create(app), http.MethodPost, "/api/remote/credential", map[string]string{"name": "cred", "user": "tester", "password": "secret"}, nil, http.StatusOK, "远程凭据添加成功")
	credID := svc.CredentialList()[0].ID
	callBehaviorHandler(t, inspect(app), http.MethodGet, "/api/remote/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "cred")

	update := func(a *App) gin.HandlerFunc { return a.remoteCredentialUpdate }
	callBehaviorHandler(t, update(app), http.MethodPut, "/api/remote/credential/"+credID, `{}`, gin.Params{{Key: "id", Value: credID}}, http.StatusBadRequest, "")
	callBehaviorHandler(t, update(app), http.MethodPut, "/api/remote/credential/"+credID, map[string]string{"name": "cred2", "user": "tester", "password": "secret"}, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "远程凭据更新成功")
	callBehaviorHandler(t, update(app), http.MethodPut, "/api/remote/credential/missing", map[string]string{"name": "cred2", "user": "tester"}, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")

	hostCreate := func(a *App) gin.HandlerFunc { return a.remoteHostCreate }
	callBehaviorHandler(t, hostCreate(app), http.MethodPost, "/api/remote/host", map[string]string{"name": "host", "addr": "127.0.0.1:1", "credentialId": credID}, nil, http.StatusOK, "远程主机添加成功")

	deleteCred := func(a *App) gin.HandlerFunc { return a.remoteCredentialDelete }
	callBehaviorHandler(t, deleteCred(app), http.MethodDelete, "/api/remote/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusConflict, "")
	hostID := svc.HostList()[0].ID
	hostDelete := func(a *App) gin.HandlerFunc { return a.remoteHostDelete }
	callBehaviorHandler(t, hostDelete(app), http.MethodDelete, "/api/remote/host/"+hostID, nil, gin.Params{{Key: "id", Value: hostID}}, http.StatusOK, "远程主机删除成功")
	callBehaviorHandler(t, deleteCred(app), http.MethodDelete, "/api/remote/credential/"+credID, nil, gin.Params{{Key: "id", Value: credID}}, http.StatusOK, "远程凭据删除成功")
	callBehaviorHandler(t, deleteCred(app), http.MethodDelete, "/api/remote/credential/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}

func TestRemoteHostHandlers(t *testing.T) {
	app := newRemoteHandlerApp(t)
	svc := app.remoteSvc
	callBehaviorHandler(t, app.remoteHostList, http.MethodGet, "/api/remote/hosts", nil, nil, http.StatusOK, "")
	callBehaviorHandler(t, app.remoteHostInspect, http.MethodGet, "/api/remote/host/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "主机不存在")
	callBehaviorHandler(t, app.remoteHostCreate, http.MethodPost, "/api/remote/host", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.remoteHostCreate, http.MethodPost, "/api/remote/host", map[string]string{"name": "host", "addr": "127.0.0.1:1", "user": "tester", "password": "secret"}, nil, http.StatusOK, "远程主机添加成功")
	callBehaviorHandler(t, app.remoteHostCreate, http.MethodPost, "/api/remote/host", map[string]string{"name": "bad", "addr": "127.0.0.1:1", "credentialId": "missing"}, nil, http.StatusBadRequest, "")
	id := svc.HostList()[0].ID
	params := gin.Params{{Key: "id", Value: id}}
	callBehaviorHandler(t, app.remoteHostInspect, http.MethodGet, "/api/remote/host/"+id, nil, params, http.StatusOK, "host")
	callBehaviorHandler(t, app.remoteHostUpdate, http.MethodPut, "/api/remote/host/"+id, `{}`, params, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.remoteHostUpdate, http.MethodPut, "/api/remote/host/"+id, map[string]string{"name": "host2", "addr": "127.0.0.1:2", "user": "tester", "password": "secret"}, params, http.StatusOK, "远程主机更新成功")
	callBehaviorHandler(t, app.remoteHostUpdate, http.MethodPut, "/api/remote/host/missing", map[string]string{"name": "host2", "addr": "127.0.0.1:2"}, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.remoteHostDelete, http.MethodDelete, "/api/remote/host/"+id, nil, params, http.StatusOK, "远程主机删除成功")
	callBehaviorHandler(t, app.remoteHostDelete, http.MethodDelete, "/api/remote/host/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}

func TestRemoteSFTPHandlerErrorPaths(t *testing.T) {
	app := newRemoteHandlerApp(t)
	params := gin.Params{{Key: "id", Value: "missing"}}
	base := "/api/remote/sftp/missing"

	for _, tt := range []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    any
		status  int
		message string
	}{
		{name: "list", handler: app.remoteSFTPList, method: http.MethodGet, target: base + "/ls", status: http.StatusBadRequest},
		{name: "download empty path", handler: app.remoteSFTPDownload, method: http.MethodGet, target: base + "/download", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "download", handler: app.remoteSFTPDownload, method: http.MethodGet, target: base + "/download?path=/tmp/a", status: http.StatusBadRequest},
		{name: "delete empty path", handler: app.remoteSFTPDelete, method: http.MethodDelete, target: base + "/rm", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "delete recursive", handler: app.remoteSFTPDelete, method: http.MethodDelete, target: base + "/rm?path=/tmp/a&recursive=true", status: http.StatusBadRequest},
		{name: "mkdir bind", handler: app.remoteSFTPMkdir, method: http.MethodPost, target: base + "/mkdir", body: `{}`, status: http.StatusBadRequest},
		{name: "mkdir", handler: app.remoteSFTPMkdir, method: http.MethodPost, target: base + "/mkdir", body: `{"path":"/tmp/a"}`, status: http.StatusBadRequest},
		{name: "rename bind", handler: app.remoteSFTPRename, method: http.MethodPost, target: base + "/rename", body: `{}`, status: http.StatusBadRequest},
		{name: "rename", handler: app.remoteSFTPRename, method: http.MethodPost, target: base + "/rename", body: `{"oldPath":"/a","newPath":"/b"}`, status: http.StatusBadRequest},
		{name: "chmod bind", handler: app.remoteSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{}`, status: http.StatusBadRequest},
		{name: "chmod invalid mode", handler: app.remoteSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{"path":"/a","mode":"nope"}`, status: http.StatusBadRequest, message: "无效的权限格式"},
		{name: "chmod", handler: app.remoteSFTPChmod, method: http.MethodPost, target: base + "/chmod", body: `{"path":"/a","mode":"0755"}`, status: http.StatusBadRequest},
		{name: "chown bind", handler: app.remoteSFTPChown, method: http.MethodPost, target: base + "/chown", body: `{}`, status: http.StatusBadRequest},
		{name: "chown root reaches service", handler: app.remoteSFTPChown, method: http.MethodPost, target: base + "/chown", body: `{"path":"/a","uid":0,"gid":0}`, status: http.StatusBadRequest, message: "主机 missing 不存在"},
		{name: "read empty path", handler: app.remoteSFTPRead, method: http.MethodGet, target: base + "/read", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "read", handler: app.remoteSFTPRead, method: http.MethodGet, target: base + "/read?path=/a", status: http.StatusBadRequest},
		{name: "write bind", handler: app.remoteSFTPWrite, method: http.MethodPost, target: base + "/write", body: `[1]`, status: http.StatusBadRequest},
		{name: "write", handler: app.remoteSFTPWrite, method: http.MethodPost, target: base + "/write", body: `{"path":"/a","content":"x"}`, status: http.StatusBadRequest},
		{name: "write create only", handler: app.remoteSFTPWrite, method: http.MethodPost, target: base + "/write?createOnly=true", body: `{"path":"/a","content":"x"}`, status: http.StatusBadRequest},
		{name: "dir size empty path", handler: app.remoteSFTPDirSize, method: http.MethodGet, target: base + "/dir-size", status: http.StatusBadRequest, message: "path 参数不能为空"},
		{name: "dir size", handler: app.remoteSFTPDirSize, method: http.MethodGet, target: base + "/dir-size?path=/a", status: http.StatusInternalServerError, message: "无法计算目录大小"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			callBehaviorHandler(t, tt.handler, tt.method, tt.target, tt.body, params, tt.status, tt.message)
		})
	}

	callBehaviorHandler(t, app.remoteSFTPWrite, http.MethodPost, base+"/write",
		map[string]string{"path": "/a", "content": strings.Repeat("x", 8<<20+1)}, params,
		http.StatusRequestEntityTooLarge, "在线编辑上限")
	callBehaviorHandler(t, app.remoteTerminal, http.MethodGet, "/api/remote/ssh/missing", nil, gin.Params{{Key: "id", Value: "missing"}}, http.StatusBadRequest, "")
}

func TestRemoteDesktopLoginReadLimit(t *testing.T) {
	app := newRemoteHandlerApp(t)
	host, err := app.remoteSvc.HostCreate(t.Context(), &remote.HostUpsertRequest{
		Name: "desktop", Protocol: "rdp", User: "fixture", Password: "fixture", Addr: "127.0.0.1:1", CertFingerprint: strings.Repeat("ab", 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/api/remote/rdp/:id", app.remoteDesktop)
	server := httptest.NewServer(router)
	defer server.Close()

	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/remote/rdp/"+host.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := ws.WriteJSON(map[string]string{"user": "fixture", "password": strings.Repeat("x", 64<<10)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.ReadMessage(); !gorillawebsocket.IsCloseError(err, gorillawebsocket.CloseMessageTooBig) {
		t.Fatalf("oversized login was not rejected: %v", err)
	}
}

func TestRemoteDesktopDisconnectDuringSetup(t *testing.T) {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	app := newRemoteHandlerApp(t)
	host, err := app.remoteSvc.HostCreate(t.Context(), &remote.HostUpsertRequest{
		Name: "desktop", Protocol: "rdp", User: "fixture", Password: "fixture", Addr: listener.Addr().String(), CertFingerprint: strings.Repeat("ab", 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	router := gin.New()
	router.GET("/api/remote/rdp/:id", func(c *gin.Context) {
		defer close(done)
		app.remoteDesktop(c)
	})
	server := httptest.NewServer(router)
	defer server.Close()

	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/remote/rdp/"+host.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.WriteJSON(map[string]any{"user": "fixture", "password": "fixture", "width": 1280, "height": 720}); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// 不回复 RDP 协商，仅确认浏览器断开能够结束等待中的会话。
	if err := ws.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RDP setup did not stop after browser disconnect")
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	for {
		if _, err := conn.Read(buf); err != nil {
			if e, ok := err.(net.Error); ok && e.Timeout() {
				t.Fatal("RDP connection was not released")
			}
			break
		}
	}
}
