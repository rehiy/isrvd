package tunnel

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

type plainConn struct{ net.Conn }

type failingConn struct {
	net.Conn
	closed bool
}

func (c *failingConn) Read([]byte) (int, error)    { return 0, errors.New("read failed") }
func (c *failingConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *failingConn) Close() error {
	c.closed = true
	return nil
}

func TestRelayTCPHalfClosesBothDirections(t *testing.T) {
	a, b := net.Pipe()
	c, d := net.Pipe()
	done := make(chan struct{})
	go func() {
		RelayTCP(a, c)
		close(done)
	}()
	if _, err := b.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write([]byte("pong")); err != nil {
		t.Fatal(err)
	}
	outC := make([]byte, 4)
	if _, err := io.ReadFull(d, outC); err != nil || string(outC) != "ping" {
		t.Fatalf("a->c = %q, %v", outC, err)
	}
	outB := make([]byte, 4)
	if _, err := io.ReadFull(b, outB); err != nil || string(outB) != "pong" {
		t.Fatalf("c->a = %q, %v", outB, err)
	}
	closeWrite(b)
	closeWrite(d)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RelayTCP did not terminate after both directions were half closed")
	}
}

func TestRelayTCPClosesBothSidesOnError(t *testing.T) {
	_, other := net.Pipe()
	defer other.Close()
	bad := &failingConn{}
	done := make(chan struct{})
	go func() {
		RelayTCP(bad, other)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RelayTCP hung after a copy error")
	}
	if !bad.closed {
		t.Fatal("failing side was not closed")
	}
}

func TestCloseWriteFallsBackToClose(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	plain := plainConn{a}
	closeWrite(plain)
	if _, err := b.Write([]byte("x")); err == nil {
		t.Fatal("conn without CloseWrite was not fully closed")
	}
}
