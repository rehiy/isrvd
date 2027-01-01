package shell

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gorillawebsocket "github.com/gorilla/websocket"
	"github.com/rehiy/libgo/websocket"
)

func runShellOverWebSocket(t *testing.T, shell, homeDir string) string {
	t.Helper()
	cfg := &websocket.ServerConfig{}
	router := gin.New()
	done := make(chan struct{})
	router.GET("/ws", cfg.Handler(func(conn *websocket.ServerConn) {
		defer close(done)
		NewService().RunTerminal(context.Background(), conn, shell, homeDir)
	}))
	server := httptest.NewServer(router)
	defer server.Close()
	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var output strings.Builder
	for i := 0; i < 3; i++ {
		_, message, err := ws.ReadMessage()
		if err != nil {
			break
		}
		output.Write(message)
		if strings.Contains(output.String(), "终端已连接") || strings.Contains(output.String(), "失败") {
			break
		}
	}
	_ = ws.Close()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("RunTerminal did not return")
	}
	return output.String()
}

func TestRunTerminalFallbackPipeFailure(t *testing.T) {
	// PTY and pipe both fail when the working directory does not exist.
	out := runShellOverWebSocket(t, "sh", "/nonexistent/isrvd-home")
	if !strings.Contains(out, "降级到 Pipe") || !strings.Contains(out, "失败") {
		t.Fatalf("fallback output = %q", out)
	}
}

func TestRunWithPipeStartErrors(t *testing.T) {
	conn := &websocket.ServerConn{}
	if err := runWithPipe(context.Background(), conn, &exec.Cmd{Path: "/bin/sh", Stdin: strings.NewReader("x")}); err == nil {
		t.Fatal("StdinPipe error should be returned")
	}
	if err := runWithPipe(context.Background(), conn, &exec.Cmd{Path: "/bin/sh", Stdout: &bytes.Buffer{}}); err == nil {
		t.Fatal("StdoutPipe error should be returned")
	}
	if err := runWithPipe(context.Background(), conn, exec.Command("/nonexistent/isrvd-cmd")); err == nil {
		t.Fatal("Start error should be returned")
	}
}

func TestRunWithPipeBridge(t *testing.T) {
	t.Run("output", func(t *testing.T) {
		testRunWithPipeBridge(t, "echo pipe-ok", "pipe-ok")
	})
	t.Run("idle", func(t *testing.T) {
		testRunWithPipeBridge(t, "read -r line", "终端已连接")
	})
}

func testRunWithPipeBridge(t *testing.T, script, want string) {
	t.Helper()
	cfg := &websocket.ServerConfig{}
	router := gin.New()
	result := make(chan error, 1)
	router.GET("/ws", cfg.Handler(func(conn *websocket.ServerConn) {
		result <- runWithPipe(context.Background(), conn, exec.Command("sh", "-c", script))
	}))
	server := httptest.NewServer(router)
	defer server.Close()
	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var output strings.Builder
	for i := 0; i < 3; i++ {
		_, message, err := ws.ReadMessage()
		if err != nil {
			break
		}
		output.Write(message)
		if strings.Contains(output.String(), want) {
			break
		}
	}
	_ = ws.Close()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("runWithPipe = %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("runWithPipe did not return")
	}
	if !strings.Contains(output.String(), want) {
		t.Fatalf("pipe output = %q, want %q", output.String(), want)
	}
}
