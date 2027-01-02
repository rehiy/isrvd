package remote

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func TestVNCSavedCredentials(t *testing.T) {
	s := &Service{
		hostStore:       newTestStore(t, "hosts.yml", "material", hostPrepare),
		credentialStore: newTestStore(t, "creds.yml", "material", credentialPrepare),
	}
	req := &HostUpsertRequest{Name: "Desktop", Protocol: "vnc", Addr: "::1"}
	if _, err := s.HostCreate(t.Context(), req); err == nil {
		t.Fatal("accepted VNC host without credentials")
	}
	req.Password = "testvnc"
	host, err := s.HostCreate(t.Context(), req)
	if err != nil || host.Addr != "[::1]:5900" {
		t.Fatalf("VNC host creation: %v", err)
	}
	if data, err := json.Marshal(host); err != nil || bytes.Contains(data, []byte(req.Password)) {
		t.Fatal("VNC host exposed its password")
	}
	if _, err := s.hostOption(host.ID); err == nil {
		t.Fatal("SSH accepted a VNC host")
	}
	req.Password = ""
	if h, err := s.HostUpdate(t.Context(), host.ID, req); err != nil || h.Password != "testvnc" {
		t.Fatalf("VNC password was not retained: %v", err)
	}
	credential, err := s.CredentialCreate(t.Context(), &CredentialUpsertRequest{Name: "Shared", Protocol: "vnc", Password: "another"})
	if err != nil {
		t.Fatal(err)
	}
	req.CredentialID = credential.ID
	if h, err := s.HostUpdate(t.Context(), host.ID, req); err != nil || h.Password != "" {
		t.Fatalf("binding VNC credentials failed: %v", err)
	}
}

func TestVNCServerHandshake(t *testing.T) {
	for _, mode := range []struct {
		name       string
		version    string
		offer, ack []byte
	}{
		{"RFB 3.8", vncVersion, []byte{2, 1, 2}, []byte{2}},
		{"RFB 3.7", "RFB 003.007\n", []byte{1, 2}, []byte{2}},
		{"RFB 3.3", "RFB 003.003\n", []byte{0, 0, 0, 2}, nil},
		{"no password authentication", vncVersion, []byte{1, 1}, nil},
	} {
		t.Run(mode.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			_ = client.SetDeadline(time.Now().Add(3 * time.Second))
			_ = server.SetDeadline(time.Now().Add(3 * time.Second))
			result := make(chan error, 1)
			go func() {
				init, err := vncServerHandshake(client, "testvnc")
				if err == nil && (len(init) != 28 || string(init[24:]) != "test") {
					err = io.ErrUnexpectedEOF
				}
				result <- err
			}()
			send := func(data []byte) {
				t.Helper()
				if _, err := server.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			expect := func(want []byte) {
				t.Helper()
				got := make([]byte, len(want))
				if _, err := io.ReadFull(server, got); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("received %x, want %x: %v", got, want, err)
				}
			}
			send([]byte(mode.version))
			expect([]byte(mode.version))
			send(mode.offer)
			if mode.name == "no password authentication" {
				if err := <-result; err != errVNC {
					t.Fatalf("unexpected handshake result: %v", err)
				}
				return
			}
			if len(mode.ack) != 0 {
				expect(mode.ack)
			}
			send(make([]byte, 16))
			if _, err := io.CopyN(io.Discard, server, 16); err != nil {
				t.Fatal(err)
			}
			send([]byte{0, 0, 0, 0})
			expect([]byte{1})
			init := make([]byte, 28)
			binary.BigEndian.PutUint16(init[:], 1024)
			binary.BigEndian.PutUint16(init[2:], 768)
			binary.BigEndian.PutUint32(init[20:], 4)
			copy(init[24:], "test")
			send(init)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		})
	}
}
