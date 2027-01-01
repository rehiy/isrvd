package shell

import (
	"strings"
	"testing"
)

func TestRunTerminalPTYMode(t *testing.T) {
	if got := runShellOverWebSocket(t, "sh", t.TempDir()); !strings.Contains(got, "终端已连接") {
		t.Fatalf("PTY welcome = %q", got)
	}
}

func TestRunTerminalFallbackToPipe(t *testing.T) {
	if got := runShellOverWebSocket(t, "/nonexistent/isrvd-shell", t.TempDir()); got == "" {
		t.Fatal("fallback mode produced no message")
	}
}
