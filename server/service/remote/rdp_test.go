package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/casvisor/gordp"
	"github.com/casvisor/gordp/bitmap"

	"isrvd/pkgs/cstore"
)

const testDesktopPin = "abababababababababababababababababababababababababababababababab"

func TestDesktopHost(t *testing.T) {
	s := &Service{credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare)}
	for addr, want := range map[string]string{"host": "host:3389", "host:3390": "host:3390", "::1": "[::1]:3389", "[::1]:3390": "[::1]:3390"} {
		h, err := s.hostFromRequest(&HostUpsertRequest{Protocol: "rdp", Addr: addr})
		if err != nil || h.Addr != want || h.Protocol != "rdp" {
			t.Fatalf("%s: %+v %v", addr, h, err)
		}
	}
	for _, req := range []HostUpsertRequest{{Addr: "host:0"}, {Addr: "host:65536"}, {Addr: "host:abc"}, {Addr: ""}, {Addr: "host", CredentialID: "id"}, {Addr: "host", PrivateKey: "key"}} {
		req.Protocol = "rdp"
		if _, err := s.hostFromRequest(&req); err == nil {
			t.Fatal("invalid RDP host accepted")
		}
	}
}

func TestDesktopStorage(t *testing.T) {
	s := &Service{hostStore: newTestStore(t, "hosts.yml", "material", hostPrepare)}
	req := &HostUpsertRequest{Name: "Desktop", Addr: "desktop.example", Protocol: "rdp", User: "demo", Password: "secret"}
	missing := *req
	missing.Password = ""
	if _, err := s.HostCreate(t.Context(), &missing); err == nil {
		t.Fatal("RDP host without password accepted")
	}
	h, err := s.HostCreate(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if h.Protocol != "rdp" || h.Addr != "desktop.example:3389" {
		t.Fatalf("unexpected host: %+v", h)
	}
	if data, err := json.Marshal(h); err != nil || strings.Contains(string(data), "secret") {
		t.Fatal("host password exposed")
	}
	stored, err := s.hostStore.ts.Get(t.Context())
	if err != nil || len(stored) != 1 || stored[0].Password == "" || strings.Contains(stored[0].Password, "secret") {
		t.Fatal("host password was not encrypted")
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
	req.Password = ""
	if _, err := s.HostUpdate(t.Context(), h.ID, req); err != nil {
		t.Fatal(err)
	}
	if got := s.hostStore.get(h.ID); got.Password != "secret" {
		t.Fatal("RDP password not retained")
	}
	if err := s.HostDelete(t.Context(), h.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopCredentials(t *testing.T) {
	s := &Service{
		credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare),
		hostStore:       newTestStore(t, "hosts.yml", "material", hostPrepare),
	}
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
	bound, err := s.HostCreate(t.Context(), &HostUpsertRequest{Name: "bound", Addr: "desktop", Protocol: "rdp", CredentialID: c.ID, User: "ignored", Password: "ignored", Domain: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if bound.User != "" || bound.Password != "" || bound.Domain != "" {
		t.Fatal("bound host retained independent credentials")
	}
	if _, err := s.HostUpdate(t.Context(), bound.ID, &HostUpsertRequest{Name: "bound", Addr: "desktop", Protocol: "rdp", User: "demo"}); err == nil {
		t.Fatal("switch to independent authentication without password accepted")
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
}

// TestDesktopConfiguration verifies connection parameters before any dialing.
func TestDesktopConfiguration(t *testing.T) {
	s := &Service{credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare)}
	h, err := s.hostFromRequest(&HostUpsertRequest{Protocol: "rdp", Addr: "host"})
	if err != nil {
		t.Fatal(err)
	}
	dial := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected network connection")
		return nil, nil
	}
	size := desktopSize{Width: 1280, Height: 720}
	h.User, h.Password = "fixture", "fixture"
	if _, err := newDesktopClient(t.Context(), h, size, "", dial); err == nil {
		t.Fatal("missing pin accepted")
	}
	size.Width = 3840
	if _, err := newDesktopClient(t.Context(), h, size, testDesktopPin, dial); err == nil {
		t.Fatal("invalid size accepted")
	}
	size.Width, size.Height = 1920, 1080
	c, err := newDesktopClient(t.Context(), h, size, testDesktopPin, dial)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if w, h := c.DesktopSize(); w != 1920 || h != 1080 {
		t.Fatalf("unexpected desktop size %dx%d", w, h)
	}
}

func desktopTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"desktop.example"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func answerDesktopNegotiation(t *testing.T, conn net.Conn) {
	t.Helper()
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		t.Fatal(err)
	}
	packetSize := int(binary.BigEndian.Uint16(header[2:]))
	if packetSize < 19 || packetSize > 4096 {
		t.Fatalf("unexpected negotiation length: %d", packetSize)
	}
	if _, err := io.CopyN(io.Discard, conn, int64(packetSize-4)); err != nil {
		t.Fatal(err)
	}
	// TLS-only fixture.
	if _, err := conn.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 1, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
}

func TestProbeDesktopCertificate(t *testing.T) {
	cert := desktopTestCertificate(t)
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	fingerprint := sha256.Sum256(leaf.Raw)
	for _, tc := range []struct {
		name, addr string
		roots      *x509.CertPool
		verified   bool
	}{
		{"trusted", "desktop.example:3389", roots, true},
		{"unknown issuer", "desktop.example:3389", x509.NewCertPool(), false},
		{"wrong hostname", "different.example:3389", roots, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, server := net.Pipe()
			defer server.Close()
			_ = server.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan error, 1)
			go func() {
				pin, verified, err := probeDesktopCertificate(t.Context(), tc.addr, tc.roots, func(context.Context, string, string) (net.Conn, error) {
					return raw, nil
				})
				if err == nil && (pin != hex.EncodeToString(fingerprint[:]) || verified != tc.verified) {
					err = fmt.Errorf("pin = %s, verified = %t", pin, verified)
				}
				done <- err
			}()
			answerDesktopNegotiation(t, server)
			tlsServer := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
			if err := tlsServer.Handshake(); (err == nil) != tc.verified {
				t.Fatalf("unexpected TLS handshake result: %v", err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDesktopTrustPreservesConcurrentChanges(t *testing.T) {
	store, err := cstore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	doc := cstore.NewTypedWith[map[string]map[string]string](store, desktopTrustFile)
	const host = "host@desktop.example:3389"
	if err := rememberDesktopCertificate(t.Context(), doc, host, "alice", "", "alice-pin"); err != nil {
		t.Fatal(err)
	}
	if err := rememberDesktopCertificate(t.Context(), doc, host, "bob", "", "bob-pin"); err != nil {
		t.Fatal(err)
	}
	if err := rememberDesktopCertificate(t.Context(), doc, host, "alice", "", "stale-pin"); !errors.Is(err, cstore.ErrConflict) {
		t.Fatalf("stale confirmation should fail, got %v", err)
	}
	trust, err := doc.Get(t.Context())
	if err != nil || trust[host]["alice"] != "alice-pin" || trust[host]["bob"] != "bob-pin" {
		t.Fatalf("unexpected persisted trust records: %v, %v", trust, err)
	}
}

func TestDesktopPinMismatch(t *testing.T) {
	cert := desktopTestCertificate(t)
	wrong := sha256.Sum256(cert.Certificate[0])
	wrong[0] ^= 1
	raw, server := net.Pipe()
	defer server.Close()
	if err := server.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	size := desktopSize{Width: 1280, Height: 720}
	c, err := newDesktopClient(t.Context(), &Host{Addr: "unused.invalid:3389", User: "fixture", Password: "fixture"}, size, hex.EncodeToString(wrong[:]),
		func(context.Context, string, string) (net.Conn, error) { return raw, nil })
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { defer close(result); result <- c.Connect() }()
	defer func() {
		_ = raw.Close()
		_ = server.Close()
		<-result
		_ = c.Close()
	}()
	answerDesktopNegotiation(t, server)
	tlsServer := tls.Server(server, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		MaxVersion:   tls.VersionTLS12,
	})
	if err := tlsServer.Handshake(); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if n, err := tlsServer.Read(b[:]); n != 0 || err == nil {
		t.Fatal("certificate rejection did not terminate transport")
	}
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "fingerprint") {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("certificate rejection did not return")
	}
}

func TestDesktopFrame(t *testing.T) {
	fb := image.NewRGBA(image.Rect(0, 0, 640, 480))
	fb.SetRGBA(2, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	fb.SetRGBA(3, 4, color.RGBA{R: 50, G: 60, B: 70, A: 255})
	dirty := dirtyBounds(fb.Bounds(), []bitmap.Rect{
		{DestLeft: 2, DestTop: 3, Width: 1, Height: 1},
		{DestLeft: 3, DestTop: 4, Width: 1, Height: 1},
		{DestLeft: 640, DestTop: 480, Width: 10, Height: 10},
	})
	data := packDesktopFrame(fb, dirty)
	if len(data) != 24 {
		t.Fatalf("frame length %d", len(data))
	}
	for i, expected := range []uint16{2, 3, 2, 2} {
		if got := binary.LittleEndian.Uint16(data[i*2:]); got != expected {
			t.Fatalf("frame header %d: got %d, want %d", i, got, expected)
		}
	}
	if data[8] != 10 || data[9] != 20 || data[10] != 30 || data[20] != 50 || data[21] != 60 || data[22] != 70 {
		t.Fatalf("invalid pixel data: %v", data[8:])
	}
	fb.SetRGBA(2, 3, color.RGBA{})
	if data[8] != 10 {
		t.Fatal("frame aliases mutable framebuffer")
	}
	if got := packDesktopFrame(fb, image.Rect(640, 480, 650, 490)); got != nil {
		t.Fatal("out-of-bounds update produced a frame")
	}
	if got := packDesktopFrame(nil, dirty); got != nil {
		t.Fatal("nil framebuffer produced a frame")
	}
	if got := dirtyBounds(fb.Bounds(), []bitmap.Rect{{DestLeft: 639, DestTop: 479, Width: 10, Height: 10}}); got != image.Rect(639, 479, 640, 480) {
		t.Fatalf("clipped bounds: %v", got)
	}
}

type inputFixture struct {
	active   bool
	calls    int
	last     string
	code     byte
	down     bool
	extended bool
	x, y     uint16
	button   gordp.MouseButton
	delta    int16
	err      error
}

func (f *inputFixture) Active() bool { return f.active }

func (f *inputFixture) KeyScancode(code byte, down, extended bool) error {
	f.calls++
	f.last, f.code, f.down, f.extended = "key", code, down, extended
	return f.err
}
func (f *inputFixture) MouseMove(x, y uint16) error {
	f.calls++
	f.last, f.x, f.y = "move", x, y
	return f.err
}
func (f *inputFixture) MouseButton(button gordp.MouseButton, down bool, x, y uint16) error {
	f.calls++
	f.last, f.button, f.down, f.x, f.y = "button", button, down, x, y
	return f.err
}
func (f *inputFixture) MouseWheel(x, y uint16, delta int16) error {
	f.calls++
	f.last, f.x, f.y, f.delta = "wheel", x, y, delta
	return f.err
}

func TestDesktopInput(t *testing.T) {
	f := &inputFixture{active: true}
	for _, e := range []desktopInput{
		{Type: "key", Code: 30, Down: true, Extended: true},
		{Type: "move", X: 100, Y: 200},
		{Type: "button", Button: "right", X: 30, Y: 40, Down: false},
		{Type: "wheel", X: 10, Y: 20, Delta: -120},
	} {
		if err := sendDesktopInput(f, 1280, 720, e); err != nil || f.last != e.Type {
			t.Fatalf("event %s: %v", e.Type, err)
		}
		switch e.Type {
		case "key":
			if f.code != 30 || !f.down || !f.extended {
				t.Fatal("incorrect key mapping")
			}
		case "move":
			if f.x != 100 || f.y != 200 {
				t.Fatal("incorrect pointer mapping")
			}
		case "button":
			if f.button != gordp.ButtonRight || f.down || f.x != 30 || f.y != 40 {
				t.Fatal("incorrect button mapping")
			}
		case "wheel":
			if f.delta != -120 || f.x != 10 || f.y != 20 {
				t.Fatal("incorrect wheel mapping")
			}
		}
	}
	for _, e := range []desktopInput{
		{Type: "clipboard"},
		{Type: "key", Code: 256},
		{Type: "button", Button: "other"},
		{Type: "move", X: -1},
		{Type: "move", X: 1280},
		{Type: "wheel", Delta: 1},
	} {
		if err := sendDesktopInput(f, 1280, 720, e); err == nil {
			t.Fatalf("accepted invalid event: %+v", e)
		}
	}
	if f.calls != 4 {
		t.Fatalf("invalid events reached native input: %d calls", f.calls)
	}
	f.err = errors.New("write failed")
	if err := sendDesktopInput(f, 1280, 720, desktopInput{Type: "move"}); !errors.Is(err, f.err) {
		t.Fatalf("write error lost: %v", err)
	}
	f.active = false
	if err := sendDesktopInput(f, 1280, 720, desktopInput{Type: "move"}); err == nil {
		t.Fatal("inactive input accepted")
	}
}
