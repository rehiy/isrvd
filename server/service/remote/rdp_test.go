package remote

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestDesktopHost(t *testing.T) {
	s := &Service{credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare)}
	for addr, want := range map[string]string{"host": "host:3389", "host:3390": "host:3390", "::1": "[::1]:3389", "[::1]:3390": "[::1]:3390"} {
		h, err := s.hostFromRequest(&HostUpsertRequest{Protocol: "rdp", Addr: addr})
		if err != nil || h.Addr != want || h.Protocol != "rdp" {
			t.Fatalf("%s: %+v %v", addr, h, err)
		}
		hostPrepare(h, &Host{Password: "old", PrivateKey: "old"})
		if h.Password != "" || h.PrivateKey != "" {
			t.Fatal("inherited SSH credentials")
		}
	}
	for _, req := range []HostUpsertRequest{{Addr: "host:0"}, {Addr: "host:65536"}, {Addr: "host:abc"}, {Addr: ""}, {Addr: "host", CredentialID: "id"}, {Addr: "host", User: "demo"}, {Addr: "host", Password: "secret"}, {Addr: "host", PrivateKey: "key"}} {
		req.Protocol = "rdp"
		if _, err := s.hostFromRequest(&req); err == nil {
			t.Fatal("invalid RDP host accepted")
		}
	}
}

func TestDesktopStorage(t *testing.T) {
	s := &Service{hostStore: newTestStore(t, "hosts.yml", "material", hostPrepare)}
	req := &HostUpsertRequest{Name: "Desktop", Addr: "desktop.example", Protocol: "rdp"}
	h, err := s.HostCreate(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if h.Protocol != "rdp" || h.Addr != "desktop.example:3389" {
		t.Fatalf("unexpected host: %+v", h)
	}
	if _, err := s.hostOption(h.ID); err == nil {
		t.Fatal("desktop accepted by SSH")
	}
	req.Protocol = ""
	if _, err := s.HostUpdate(t.Context(), h.ID, req); err == nil {
		t.Fatal("implicit protocol switch")
	}
	req.Protocol = "rdp"
	req.Name = "Office"
	if _, err := s.HostUpdate(t.Context(), h.ID, req); err != nil {
		t.Fatal(err)
	}
	if err := s.HostDelete(t.Context(), h.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopCredentials(t *testing.T) {
	s := &Service{credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare)}
	req := &CredentialUpsertRequest{Name: "Windows", Protocol: "rdp", User: "demo", Domain: "office", Password: "secret"}
	c, err := s.CredentialCreate(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(c)
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatal("password exposed")
	}
	h := &HostUpsertRequest{Addr: "desktop", CredentialID: c.ID}
	if _, err := s.hostFromRequest(h); err == nil {
		t.Fatal("Windows credential accepted by SSH")
	}
	h.Protocol = "rdp"
	if _, err := s.hostFromRequest(h); err != nil {
		t.Fatal(err)
	}
	ssh, err := s.CredentialCreate(t.Context(), &CredentialUpsertRequest{Name: "Linux", Protocol: "ssh", User: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	h.CredentialID = ssh.ID
	if _, err := s.hostFromRequest(h); err == nil {
		t.Fatal("SSH credential accepted by Windows")
	}
	h.Protocol = "ssh"
	if host, err := s.hostFromRequest(h); err != nil || host.Protocol != "" || host.User != ssh.User {
		t.Fatal("explicit SSH protocol did not preserve legacy configuration")
	}
	req.Password = ""
	if _, err := s.CredentialUpdate(t.Context(), c.ID, req); err != nil || s.CredentialInspect(c.ID).Password != "secret" {
		t.Fatal("lost password")
	}
	req.Protocol = "ssh"
	req.Domain = ""
	if _, err := s.CredentialUpdate(t.Context(), c.ID, req); err == nil {
		t.Fatal("protocol changed")
	}
	if verifyDesktop("desktop", nil) == nil {
		t.Fatal("missing certificate")
	}
}

// TestDesktopRequiresNLA 通过真实 TCP 协商确认只提供 TLS 的目标会被拒绝。
func TestDesktopRequiresNLA(t *testing.T) {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	deadline := time.Now().Add(5 * time.Second)
	if err := listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	client, err := newDesktopClient("127.0.0.1", listener.Addr().(*net.TCPAddr).Port, "demo", "fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result := make(chan error, 1)
	go func() { result <- client.Connect() }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		t.Fatal(err)
	}
	size := int(binary.BigEndian.Uint16(header[2:]))
	if size < 19 {
		t.Fatalf("short negotiation: %d", size)
	}
	if _, err := io.CopyN(io.Discard, conn, int64(size-4)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 1, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "server did not select NLA") {
			t.Fatalf("unexpected negotiation result: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("negotiation did not terminate")
	}
}

func TestDesktopRejectsUntrustedCertificate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"desktop.example.invalid"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyDesktop("desktop.example.invalid", [][]byte{der}); err == nil {
		t.Fatal("untrusted self-signed certificate was accepted")
	}
	if err := verifyDesktop("desktop.example.invalid", [][]byte{[]byte("malformed")}); err == nil {
		t.Fatal("malformed certificate was accepted")
	}
}
