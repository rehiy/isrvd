package app

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	pkgCompose "isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/compose"
)

func newComposeHandlerApp(t *testing.T) (*App, string) {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	initAppConfig(t)
	root := config.Current().Server.RootDirectory
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/_ping") {
			w.Header().Set("API-Version", "1.51")
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"No such container"}`)
	}))
	t.Cleanup(engine.Close)
	client, err := docker.NewDockerService(&docker.DockerConfig{
		Host: strings.Replace(engine.URL, "http://", "tcp://", 1), ContainerRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	svc, err := compose.NewService(client, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	cfg := *previous
	cfg.Members = map[string]*config.MemberConfig{"member": {Username: "member", Founder: true}}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	return &App{serviceGeneration: &serviceGeneration{composeSvc: svc, accountSvc: &account.Service{}}}, root
}

func composeHandlerContext(t *testing.T, method, target string, body any, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	c, w := caddyJSONContext(t, method, target, body)
	c.Params = params
	return c, w
}

func composeMultipartContext(t *testing.T, content string, fileSize int) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	if content != "" {
		if err := form.WriteField("content", content); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.WriteField("envContent", "A=B"); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("initURL", "https://example.invalid/init.zip"); err != nil {
		t.Fatal(err)
	}
	if fileSize > 0 {
		part, err := form.CreateFormFile("initFile", "init.zip")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(bytes.Repeat([]byte("x"), fileSize)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	c, w := filerContext(http.MethodPost, "/api/compose/docker", &buf)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	return c, w
}

func TestComposeNameParamAndBindRequest(t *testing.T) {
	_, _ = newComposeHandlerApp(t)
	c, w := composeHandlerContext(t, http.MethodGet, "/api/compose/docker/demo", nil, gin.Params{{Key: "name", Value: "demo"}})
	if name, ok := composeNameParam(c); !ok || name != "demo" {
		t.Fatalf("valid name = %q (%v)", name, ok)
	}
	c, w = composeHandlerContext(t, http.MethodGet, "/api/compose/docker/Bad%20Name", nil, gin.Params{{Key: "name", Value: "Bad%20Name"}})
	if _, ok := composeNameParam(c); ok {
		t.Fatal("invalid name accepted")
	}
	filerStatus(t, w, http.StatusBadRequest, "")

	// JSON branch: valid, invalid JSON, missing content.
	c, _ = composeHandlerContext(t, http.MethodPost, "/api/compose/docker", `{"content":"name: demo"}`, nil)
	if req, ok := bindComposeDeployRequest(c); !ok || req.Content != "name: demo" {
		t.Fatalf("json request = %+v (%v)", req, ok)
	}
	c, w = composeHandlerContext(t, http.MethodPost, "/api/compose/docker", `[1]`, nil)
	if _, ok := bindComposeDeployRequest(c); ok {
		t.Fatal("invalid JSON accepted")
	}
	filerStatus(t, w, http.StatusBadRequest, "")
	c, w = composeHandlerContext(t, http.MethodPost, "/api/compose/docker", `{}`, nil)
	if _, ok := bindComposeDeployRequest(c); ok {
		t.Fatal("empty content accepted")
	}
	filerStatus(t, w, http.StatusBadRequest, "required")

	// Multipart branch with all optional fields.
	c, _ = composeMultipartContext(t, "name: demo", 32)
	if req, ok := bindComposeDeployRequest(c); !ok || req.Content != "name: demo" || req.EnvContent == nil || req.InitURL == "" || req.InitFile == nil {
		t.Fatalf("multipart request = %+v (%v)", req, ok)
	}
	c, w = composeMultipartContext(t, "", 0)
	if _, ok := bindComposeDeployRequest(c); ok {
		t.Fatal("multipart without content accepted")
	}
	filerStatus(t, w, http.StatusBadRequest, "content 不能为空")

	// Size limits guard both the request body and the uploaded attachment.
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.MaxUploadSize = 64
	cfg.Server = &server
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	for _, sizeKnown := range []bool{true, false} {
		c, w = composeHandlerContext(t, http.MethodPost, "/api/compose/docker", `{"content":"`+strings.Repeat("x", 100)+`"}`, nil)
		if !sizeKnown {
			c.Request.ContentLength = -1
		}
		if _, ok := bindComposeDeployRequest(c); ok {
			t.Fatalf("oversized JSON accepted (known length: %t)", sizeKnown)
		}
		filerStatus(t, w, http.StatusRequestEntityTooLarge, "请求体过大")
	}
	c, w = composeMultipartContext(t, "name: demo", 128)
	if _, ok := bindComposeDeployRequest(c); ok {
		t.Fatal("oversized attachment accepted")
	}
	filerStatus(t, w, http.StatusBadRequest, "文件大小超过限制")
}

func TestComposeHandlerBranches(t *testing.T) {
	app, root := newComposeHandlerApp(t)
	valid := gin.Params{{Key: "name", Value: "demo"}}
	invalid := gin.Params{{Key: "name", Value: "Bad%20Name"}}

	for _, tt := range []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    any
		params  gin.Params
		status  int
		message string
	}{
		{name: "docker inspect invalid name", handler: app.composeDockerInspect, method: http.MethodGet, target: "/api/compose/docker/Bad%20Name", params: invalid, status: http.StatusBadRequest},
		{name: "docker inspect revision", handler: app.composeDockerInspect, method: http.MethodGet, target: "/api/compose/docker/demo?revision=missing", params: valid, status: http.StatusInternalServerError, message: "历史配置不存在"},
		{name: "docker inspect runtime", handler: app.composeDockerInspect, method: http.MethodGet, target: "/api/compose/docker/demo?force=true", params: valid, status: http.StatusInternalServerError},
		{name: "swarm inspect invalid name", handler: app.composeSwarmInspect, method: http.MethodGet, target: "/api/compose/swarm/Bad%20Name", params: invalid, status: http.StatusBadRequest},
		{name: "swarm inspect revision", handler: app.composeSwarmInspect, method: http.MethodGet, target: "/api/compose/swarm/demo?revision=missing", params: valid, status: http.StatusInternalServerError, message: "Swarm 不可用"},
		{name: "swarm inspect unavailable", handler: app.composeSwarmInspect, method: http.MethodGet, target: "/api/compose/swarm/demo", params: valid, status: http.StatusInternalServerError, message: "Swarm 不可用"},
		{name: "docker history invalid name", handler: app.composeDockerHistoryList, method: http.MethodGet, target: "/api/compose/docker/Bad%20Name/history", params: invalid, status: http.StatusBadRequest},
		{name: "docker history", handler: app.composeDockerHistoryList, method: http.MethodGet, target: "/api/compose/docker/demo/history", params: valid, status: http.StatusOK},
		{name: "swarm history invalid name", handler: app.composeSwarmHistoryList, method: http.MethodGet, target: "/api/compose/swarm/Bad%20Name/history", params: invalid, status: http.StatusBadRequest},
		{name: "swarm history", handler: app.composeSwarmHistoryList, method: http.MethodGet, target: "/api/compose/swarm/demo/history", params: valid, status: http.StatusInternalServerError, message: "Swarm 不可用"},
		{name: "docker deploy bind", handler: app.composeDockerDeploy, method: http.MethodPost, target: "/api/compose/docker", body: `{}`, status: http.StatusBadRequest},
		{name: "swarm deploy bind", handler: app.composeSwarmDeploy, method: http.MethodPost, target: "/api/compose/swarm", body: `{}`, status: http.StatusBadRequest},
		{name: "swarm deploy unavailable", handler: app.composeSwarmDeploy, method: http.MethodPost, target: "/api/compose/swarm", body: `{"content":"name: demo"}`, status: http.StatusInternalServerError, message: "Swarm 不可用"},
		{name: "docker redeploy bind", handler: app.composeDockerRedeploy, method: http.MethodPut, target: "/api/compose/docker/demo", body: `[1]`, params: valid, status: http.StatusBadRequest},
		{name: "docker redeploy invalid name", handler: app.composeDockerRedeploy, method: http.MethodPut, target: "/api/compose/docker/Bad%20Name", body: `{}`, params: invalid, status: http.StatusBadRequest},
		{name: "docker redeploy", handler: app.composeDockerRedeploy, method: http.MethodPut, target: "/api/compose/docker/demo", body: `{"envContent":"A=B"}`, params: valid, status: http.StatusInternalServerError},
		{name: "swarm redeploy bind", handler: app.composeSwarmRedeploy, method: http.MethodPut, target: "/api/compose/swarm/demo", body: `[1]`, params: valid, status: http.StatusBadRequest},
		{name: "swarm redeploy invalid name", handler: app.composeSwarmRedeploy, method: http.MethodPut, target: "/api/compose/swarm/Bad%20Name", body: `{}`, params: invalid, status: http.StatusBadRequest},
		{name: "swarm redeploy unavailable", handler: app.composeSwarmRedeploy, method: http.MethodPut, target: "/api/compose/swarm/demo", body: `{"envContent":"A=B"}`, params: valid, status: http.StatusInternalServerError, message: "Swarm 不可用"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			callBehaviorHandler(t, tt.handler, tt.method, tt.target, tt.body, tt.params, tt.status, tt.message)
		})
	}

	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "name: demo\nservices:\n  web:\n    image: nginx:1\n"
	if err := os.WriteFile(filepath.Join(dir, pkgCompose.ComposeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	callBehaviorHandler(t, app.composeDockerInspect, http.MethodGet, "/api/compose/docker/demo", nil, valid, http.StatusOK, "获取 compose 文件成功")
}
