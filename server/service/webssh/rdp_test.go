package webssh

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestDesktopHost(t *testing.T) {
	s := &Service{}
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

func TestDesktopHandshake(t *testing.T) {
	// 官方 WASM 生成的 RDCleanPath 首包，包含 X.224 Cookie。
	addr := "desktop.example:3389"
	data, err := hex.DecodeString("3054a00402020d3ea2160c146465736b746f702e6578616d706c653a33333839a3060c0474657374a62c042a0300002a25e00000000000436f6f6b69653a206d737473686173683d64656d6f0d0a010008000b000000")
	if err != nil {
		t.Fatal(err)
	}
	x := data[44:]
	r := bytes.NewReader(append(data, 1))
	got, err := readDesktopRequest(r, addr)
	if err != nil || !bytes.Equal(got, x) || r.Len() != 1 {
		t.Fatalf("handshake: %x %v", got, err)
	}
	if _, err := readDesktopRequest(bytes.NewReader(data), "other:3389"); err == nil {
		t.Fatal("wrong destination")
	}
	for i := range data {
		if _, err := readDesktopRequest(bytes.NewReader(data[:i]), addr); err == nil {
			t.Fatalf("truncated at %d", i)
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
