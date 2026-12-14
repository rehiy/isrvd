package shell

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gorillawebsocket "github.com/gorilla/websocket"
	"github.com/rehiy/libgo/websocket"
)

func runTerminalOverWebSocket(t *testing.T, shell string) string {
	t.Helper()
	cfg := &websocket.ServerConfig{}
	router := gin.New()
	done := make(chan struct{})
	router.GET("/ws", cfg.Handler(func(conn *websocket.ServerConn) {
		defer close(done)
		NewService().RunTerminal(context.Background(), conn, shell, t.TempDir())
	}))
	server := httptest.NewServer(router)
	defer server.Close()
	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome strings.Builder
	for i := 0; i < 3; i++ {
		_, message, err := ws.ReadMessage()
		if err != nil {
			break
		}
		welcome.Write(message)
		if strings.Contains(welcome.String(), "终端已连接") || strings.Contains(welcome.String(), "失败") {
			break
		}
	}
	_ = ws.Close()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("RunTerminal did not return")
	}
	return welcome.String()
}

func TestRunTerminalPTYMode(t *testing.T) {
	if got := runTerminalOverWebSocket(t, "sh"); !strings.Contains(got, "终端已连接") {
		t.Fatalf("PTY welcome = %q", got)
	}
}

func TestRunTerminalFallbackToPipe(t *testing.T) {
	if got := runTerminalOverWebSocket(t, "/nonexistent/isrvd-shell"); got == "" {
		t.Fatal("fallback mode produced no message")
	}
}
