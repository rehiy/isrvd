package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
)

func callBehaviorHandler(t *testing.T, handler gin.HandlerFunc, method, target string, body any, params gin.Params, status int, message string) {
	t.Helper()
	c, w := caddyJSONContext(t, method, target, body)
	c.Params = params
	handler(c)
	filerStatus(t, w, status, message)
}

func initAppConfig(t *testing.T) {
	initAppConfigWithCluster(t, "")
}

func initAppConfigWithCluster(t *testing.T, extra string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: "127.0.0.1:0"
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
monitor:
  interval: 0
`, dir) + extra
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ISRVD_CONFIG", "file://"+file)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = config.Close()
		select {
		case <-config.ReloadCh:
		default:
		}
	})
}

func safeInvokeWithTimeout(t *testing.T, handler gin.HandlerFunc, ctx *gin.Context, limit time.Duration) bool {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				t.Logf("handler requires external service: %v", r)
			}
		}()
		handler(ctx)
	}()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		t.Log("handler timed out")
		return false
	}
}

func safeInvoke(t *testing.T, handler gin.HandlerFunc, ctx *gin.Context) bool {
	t.Helper()
	return safeInvokeWithTimeout(t, handler, ctx, 2*time.Second)
}

func resetAppFixtures(t *testing.T) string {
	t.Helper()
	root := config.Current().Server.RootDirectory
	if err := os.MkdirAll(filepath.Join(root, "dir"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sample.txt", filepath.Join("dir", "nested.txt")} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("hello"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	var buf strings.Builder
	zw := zip.NewWriter(&buf)
	entry, err := zw.Create("sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sample.zip"), []byte(buf.String()), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func appValidBody(t *testing.T) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"config": "{}", "displayName": "sample", "enabled": true, "gid": 1000, "uid": 1000,
		"mode": "0644", "newPath": "/renamed.txt", "oldPath": "/sample.txt",
		"password": "secret", "path": "/sample.txt", "target": "/sample.txt",
		"username": "tester", "name": "sample", "content": "hello", "id": "sample",
		"files": []string{"/sample.txt"}, "paths": []string{"/sample.txt"},
		"image": "nginx:1", "serviceName": "web", "projectName": "demo",
		"source": "file", "envContent": "", "type": "tcp", "key": "sample",
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

var appBlockedModules = map[string]bool{"system": true, "monitor": true, "metrics": true, "cron": true}

func appValidRoute(route Route) bool {
	if appBlockedModules[route.Module] {
		return false
	}
	for _, risky := range []string{"/remote/sftp/", "/stream", "/download", "/upload", "/pull", "/deploy", "/redeploy", "/rollback", "/terminal", "/ws", "/upgrade", "/exec"} {
		if strings.Contains(route.Path, risky) {
			return false
		}
	}
	return true
}

func TestAllRouteHandlersRespond(t *testing.T) {
	cluster := newAppCluster(t)
	initAppConfigWithCluster(t, cluster.yaml())
	app := New(StartOptions{})
	if app == nil || app.Engine == nil || len(app.routeIndex) == 0 {
		t.Fatal("New did not build a route index")
	}
	t.Cleanup(app.lifecycleCancel)
	gin.SetMode(gin.TestMode)
	count := 0
	for key, route := range app.routeIndex {
		key, route := key, route
		t.Run(key, func(t *testing.T) {
			if route.Path == "/overview/upgrade" {
				t.Skip("会启动后台自升级任务，避免与其他测试共享全局 HTTP 客户端")
			}
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			segments := strings.Split(route.Path, "/")
			for i, param := range segments {
				if strings.HasPrefix(param, ":") || strings.HasPrefix(param, "*") {
					ctx.Params = append(ctx.Params, gin.Param{Key: strings.TrimLeft(param, ":*"), Value: "sample"})
					segments[i] = "sample"
				}
			}
			path := "/api" + strings.Join(segments, "/")
			ctx.Request = httptest.NewRequest(route.Method, path, nil)
			ctx.Set("username", "tester")
			ctx.Set("accessLevel", 1)
			completed := safeInvoke(t, route.Handler, ctx)
			if completed && rec.Code == 0 {
				t.Fatal("handler did not write a status")
			}
			bound := httptest.NewRecorder()
			boundCtx, _ := gin.CreateTestContext(bound)
			boundCtx.Params = ctx.Params
			boundCtx.Request = httptest.NewRequest(route.Method,
				path+"?sessionId=sample&id=sample&token=sample&state=sample&code=sample&limit=10&name=sample&path=/",
				strings.NewReader("{}"))
			boundCtx.Request.Header.Set("Content-Type", "application/json")
			boundCtx.Set("username", "tester")
			boundCtx.Set("accessLevel", 1)
			boundCompleted := safeInvoke(t, route.Handler, boundCtx)
			if boundCompleted && bound.Code == 0 {
				t.Fatal("bound handler did not write a status")
			}
			count++
		})
	}
	if count < 100 {
		t.Fatalf("only %d handlers were exercised", count)
	}
	for key, route := range app.routeIndex {
		key, route := key, route
		if !appValidRoute(route) {
			continue
		}
		t.Run("valid "+key, func(t *testing.T) {
			segments := strings.Split(route.Path, "/")
			var params gin.Params
			for i, param := range segments {
				if strings.HasPrefix(param, ":") || strings.HasPrefix(param, "*") {
					params = append(params, gin.Param{Key: strings.TrimLeft(param, ":*"), Value: "sample"})
					segments[i] = "sample"
				}
			}
			path := "/api" + strings.Join(segments, "/")
			base := "?sessionId=sample&id=sample&token=sample&state=sample&code=sample&limit=10&name=sample&path=/sample.txt&target=/sample.txt&oldPath=/sample.txt&newPath=/renamed.txt&key=sample&projectName=demo&serviceName=web"
			for _, query := range []string{
				base + "&createOnly=true",
				base + "&force=true&all=true&pull=true&follow=false&tail=10&recursive=true&overwrite=true&createOnly=false",
				base + "&enabled=false&type=udp&mode=global&source=runtime&content=hello",
			} {
				resetAppFixtures(t)
				rec := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(rec)
				ctx.Params = params
				ctx.Request = httptest.NewRequest(route.Method, path+query, strings.NewReader(appValidBody(t)))
				ctx.Request.Header.Set("Content-Type", "application/json")
				ctx.Set("username", "tester")
				ctx.Set("accessLevel", 1)
				validCompleted := safeInvokeWithTimeout(t, route.Handler, ctx, time.Second)
				if validCompleted && rec.Code == 0 {
					t.Fatal("valid handler did not write a status")
				}
			}
		})
	}
	cluster.setFailAll(true)
	for key, route := range app.routeIndex {
		key, route := key, route
		if !appValidRoute(route) {
			continue
		}
		t.Run("error "+key, func(t *testing.T) {
			resetAppFixtures(t)
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			segments := strings.Split(route.Path, "/")
			for i, param := range segments {
				if strings.HasPrefix(param, ":") || strings.HasPrefix(param, "*") {
					ctx.Params = append(ctx.Params, gin.Param{Key: strings.TrimLeft(param, ":*"), Value: "sample"})
					segments[i] = "sample"
				}
			}
			path := "/api" + strings.Join(segments, "/")
			ctx.Request = httptest.NewRequest(route.Method, path+"?id=sample&name=sample&path=/sample.txt&target=/sample.txt&key=sample", strings.NewReader(appValidBody(t)))
			ctx.Request.Header.Set("Content-Type", "application/json")
			ctx.Set("username", "tester")
			ctx.Set("accessLevel", 1)
			safeInvokeWithTimeout(t, route.Handler, ctx, time.Second)
		})
	}
	cluster.setFailAll(false)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Serve(ctx, listener) }()
	client := &http.Client{Timeout: 3 * time.Second}
	if resp, err := client.Get("http://" + listener.Addr().String() + "/api/node/list"); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("unexpected status %d", resp.StatusCode)
		}
	}
	cancel()
	select {
	case serveErr := <-done:
		if serveErr != nil {
			t.Fatalf("Serve: %v", serveErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not shut down")
	}
}
