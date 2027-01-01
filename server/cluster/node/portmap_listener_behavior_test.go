package node

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/rehiy/libgo/wstunnel"

	"isrvd/server/cluster/tunnel"
)

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	if err := pc.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func activeNode(t *testing.T, s *Service, name string) *Node {
	t.Helper()
	created, err := s.NodeCreate(context.Background(), &NodeRequest{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	n := s.nodes.byID(created.Node.ID)
	if _, err := s.nodes.update(context.Background(), n.ID, func(node *Node) error { node.Status = StatusActive; return nil }); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.connecting[n.ID] = n
	s.mu.Unlock()
	return n
}

func TestPortMapUDPFlow(t *testing.T) {
	s := newNodeTestService(t)
	n := activeNode(t, s, "udp-node")
	a, b := net.Pipe()
	server, err := yamux.Server(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	sess, err := wstunnel.Attach(a)
	if err != nil {
		t.Fatal(err)
	}
	conn := &nodeConn{nodeID: n.ID}
	conn.business.limit = 128
	conn.business.current.Store(&channelConn{sess: sess})
	s.mu.Lock()
	s.conns[n.ID] = conn
	s.mu.Unlock()
	t.Cleanup(conn.close)
	port := freeUDPPort(t)
	f := PortMap{Proto: "udp", Bind: "127.0.0.1", Listen: port, Target: "127.0.0.1:9999"}
	s.portmapStart(n.ID, f)
	client, err := net.Dial("udp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	type accepted struct {
		stream net.Conn
		err    error
	}
	opened := make(chan accepted, 1)
	go func() {
		stream, err := server.Accept()
		opened <- accepted{stream, err}
	}()
	var stream net.Conn
	select {
	case got := <-opened:
		if got.err != nil {
			t.Fatal(got.err)
		}
		stream = got.stream
	case <-time.After(5 * time.Second):
		t.Fatal("port map stream was not opened")
	}
	proto, target, err := tunnel.ReadPortMapHeader(stream)
	if err != nil || proto != "udp" || target != "127.0.0.1:9999" {
		t.Fatalf("port map header = %q, %q, %v", proto, target, err)
	}
	buf := make([]byte, 65535)
	_ = stream.SetReadDeadline(time.Now().Add(5 * time.Second))
	nread, err := tunnel.ReadUDPFrame(stream, buf)
	if err != nil || string(buf[:nread]) != "ping" {
		t.Fatalf("udp frame = %q, %v", buf[:nread], err)
	}
	if err := tunnel.WriteUDPFrame(stream, []byte("pong")); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	reply := make([]byte, 64)
	got, err := client.Read(reply)
	if err != nil || string(reply[:got]) != "pong" {
		t.Fatalf("udp reply = %q, %v", reply[:got], err)
	}
	s.portmapStop(f.key())
	_ = stream.Close()
}

func TestPortMapListenerHelpers(t *testing.T) {
	s := newNodeTestService(t)
	n := activeNode(t, s, "listener-node")
	a, b := net.Pipe()
	server, err := yamux.Server(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	sess, err := wstunnel.Attach(a)
	if err != nil {
		t.Fatal(err)
	}
	conn := &nodeConn{nodeID: n.ID}
	conn.business.limit = 128
	conn.business.current.Store(&channelConn{sess: sess})
	s.mu.Lock()
	s.conns[n.ID] = conn
	s.mu.Unlock()
	t.Cleanup(conn.close)
	port := freeUDPPort(t)
	for _, tt := range []PortMap{
		{Proto: "udp", Listen: 0, Target: "127.0.0.1:9999"},
		{Proto: "sctp", Bind: "127.0.0.1", Listen: port, Target: "127.0.0.1:9999"},
	} {
		if _, err := bindPortMap(n.ID, tt); err == nil {
			t.Fatalf("bindPortMap(%+v) accepted", tt)
		}
	}
	if all, err := bindPortMap(n.ID, PortMap{Proto: "udp", Listen: freeUDPPort(t), Target: "127.0.0.1:9999"}); err == nil {
		all.close()
	}
	f := PortMap{Proto: "udp", Bind: "127.0.0.1", Listen: port, Target: "127.0.0.1:9999"}
	l, err := bindPortMap(n.ID, f)
	if err != nil {
		t.Fatal(err)
	}
	flow, other := net.Pipe()
	if target, ok := l.track(flow); !ok || *target != f.Target {
		t.Fatalf("track = %v, %v", target, ok)
	}
	l.untrack(flow)
	if l.targetAddr() != f.Target {
		t.Fatal("targetAddr mismatch")
	}
	l.replaceTarget(f.Target)
	l.replaceTarget("127.0.0.1:10000")
	if l.targetAddr() != "127.0.0.1:10000" {
		t.Fatal("target was not replaced")
	}
	target := l.target.Load()
	if _, err := s.portmapOpen(l, new("other")); err == nil {
		t.Fatal("stale target accepted")
	}
	s.mu.Lock()
	delete(s.conns, n.ID)
	s.mu.Unlock()
	if _, err := s.portmapOpen(l, target); err == nil {
		t.Fatal("offline node accepted")
	}
	s.mu.Lock()
	s.conns[n.ID] = conn
	s.mu.Unlock()
	conn.close()
	if _, err := s.portmapOpen(l, target); err == nil {
		t.Fatal("closed session accepted")
	}
	closedSession := &udpSession{stream: flow, out: make(chan []byte, 1), done: make(chan struct{})}
	go udpPump(l.closer.(net.PacketConn), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}, closedSession, func() {})
	closedSession.out <- []byte("discard")
	closedSession.close()
	l.close()
	_ = other.Close()
}

func TestServiceServeNegotiatesAndDetaches(t *testing.T) {
	s := newNodeTestService(t)
	n := activeNode(t, s, "served-node")
	a, b := net.Pipe()
	server, err := yamux.Server(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	go func() {
		for {
			stream, err := server.Accept()
			if err != nil {
				return
			}
			go func() {
				defer stream.Close()
				req, err := http.ReadRequest(bufio.NewReader(stream))
				if err != nil {
					return
				}
				if req.URL.Path != tunnel.AgentInfoPath {
					_, _ = io.WriteString(stream, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n")
					return
				}
				body, _ := json.Marshal(tunnel.AgentInfoResponse{Success: true,
					Payload: tunnel.AgentInfo{Mode: "agent", Version: "9.9.9", Hostname: "node-host", OS: "linux", Arch: "amd64", Features: []string{tunnel.FeaturePortMap}}})
				_, _ = io.WriteString(stream, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: "+
					strconv.Itoa(len(body))+"\r\nConnection: close\r\n\r\n")
				_, _ = stream.Write(body)
			}()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Serve(ctx, a, "10.0.0.9", &Handshake{node: n})
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		list := s.NodeList()
		s.mu.RLock()
		attached := s.conns[n.ID] != nil
		s.mu.RUnlock()
		if attached && len(list) == 1 && list[0].Negotiated && list[0].AgentVersion == "9.9.9" {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("Serve did not negotiate agent info")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if info := s.NodeList()[0]; !info.Negotiated || len(info.Features) != 1 || info.Hostname != "node-host" {
		t.Fatalf("negotiated node = %+v", info)
	}
	if body, err := s.Fetch(context.Background(), n.ID, tunnel.AgentInfoPath); err != nil || !strings.Contains(string(body), "9.9.9") {
		t.Fatalf("Fetch = %q, %v", body, err)
	}
	if _, err := s.Fetch(context.Background(), n.ID, "/unknown"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("Fetch unknown path = %v", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not detach")
	}
}
