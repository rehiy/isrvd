package validation

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/casvisor/gordp"
)

func TestDesktopAPI(t *testing.T) {
	c := gordp.NewClient("unused.invalid:3389", "", "fixture", "fixture",
		gordp.WithDesktopSize(1280, 720))
	defer c.Close()
	if w, h := c.DesktopSize(); w != 1280 || h != 720 {
		t.Fatalf("unexpected dimensions: %dx%d", w, h)
	}
	if err := c.Resize(1920, 1080); err == nil {
		t.Fatal("resize before session unexpectedly accepted")
	}
}

func TestDialFailure(t *testing.T) {
	failure := errors.New("fixture dial error")
	calls := 0
	c := gordp.NewClient("unused.invalid:3389", "", "fixture", "fixture",
		gordp.WithDialer(func(_, _ string) (net.Conn, error) {
			calls++
			return nil, failure
		}))
	defer c.Close()
	if err := c.Connect(); !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("unexpected dial result: %v, calls=%d", err, calls)
	}
}

// The in-memory transport is the only dialer; no real destination is contacted.
func pipeClient(t *testing.T, opts ...gordp.Option) (*gordp.Client, net.Conn, <-chan error) {
	t.Helper()
	client, server := net.Pipe()
	if err := server.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	opts = append(opts, gordp.WithTimeout(4*time.Second),
		gordp.WithDialer(func(_, _ string) (net.Conn, error) { return client, nil }))
	c := gordp.NewClient("unused.invalid:3389", "", "fixture", "fixture", opts...)
	result := make(chan error, 1)
	go func() {
		defer close(result)
		result <- c.Connect()
	}()
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
		<-result
		_ = c.Close()
	})
	return c, server, result
}

func receiveNegotiation(t *testing.T, server net.Conn) {
	t.Helper()
	var header [4]byte
	if _, err := io.ReadFull(server, header[:]); err != nil {
		t.Fatal(err)
	}
	size := int(binary.BigEndian.Uint16(header[2:]))
	if size < 19 || size > 4096 {
		t.Fatalf("unexpected negotiation length: %d", size)
	}
	if _, err := io.CopyN(io.Discard, server, int64(size-4)); err != nil {
		t.Fatal(err)
	}
}

func TestNLARequiredAcceptance(t *testing.T) {
	_, server, result := pipeClient(t, gordp.WithServerCertFingerprint(strings.Repeat("a", 64)))
	receiveNegotiation(t, server)
	// Same TLS-only negotiation fixture as the existing isrvd regression test.
	if _, err := server.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 1, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if err := server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	n, err := server.Read(b[:])
	if n != 0 {
		_ = server.Close()
		<-result
		t.Fatal("acceptance gate: TLS-only selection proceeded into TLS rather than being rejected at negotiation")
	}
	if err == nil {
		t.Fatal("expected rejection")
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("unexpected successful connection")
		}
	case <-time.After(time.Second):
		t.Fatal("negotiation did not terminate")
	}
}

func TestPinMismatch(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	wrong := sum
	wrong[0] ^= 1
	_, server, result := pipeClient(t, gordp.WithServerCertFingerprint(hex.EncodeToString(wrong[:])))
	receiveNegotiation(t, server)
	// Only a negotiation fixture, followed by Go's standard TLS server.
	if _, err := server.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 2, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	tlsServer := tls.Server(server, &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS12,
	})
	if err := tlsServer.Handshake(); err != nil {
		t.Fatal(err)
	}
	// A rejected pin must close without attempting to send application data.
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

func TestCloseDuringNegotiationAcceptance(t *testing.T) {
	c, server, result := pipeClient(t)
	receiveNegotiation(t, server)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-result:
	case <-time.After(time.Second):
		_ = server.Close()
		<-result
		t.Fatal("acceptance gate: Close did not interrupt stalled negotiation")
	}
}
