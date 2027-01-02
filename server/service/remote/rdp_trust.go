package remote

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"time"

	"github.com/casvisor/gordp"
	"github.com/casvisor/gordp/tpkt"
	"github.com/casvisor/gordp/x224"
	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/websocket"

	"isrvd/pkgs/cstore"
	"isrvd/server/config"
)

const desktopTrustFile = "remote-rdp-trust.yml"

type desktopCertificateMessage struct {
	Type                string `json:"type"`
	Address             string `json:"address,omitempty"`
	Fingerprint         string `json:"fingerprint,omitempty"`
	PreviousFingerprint string `json:"previousFingerprint,omitempty"`
}

// probeDesktopCertificate checks PKI without an RDP login. On certificate
// verification failure, it reports the presented leaf for manual verification.
func probeDesktopCertificate(ctx context.Context, addr string, roots *x509.CertPool, dial func(context.Context, string, string) (net.Conn, error)) (string, bool, error) {
	hostname, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "", false, err
	}
	ctx, cancel := context.WithTimeout(ctx, desktopTimeout)
	defer cancel()
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return "", false, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return "", false, err
	}
	layer := x224.New(tpkt.New(conn))
	if err := layer.Connect(x224.ProtocolHybrid | x224.ProtocolSSL); err != nil {
		return "", false, err
	}
	switch layer.SelectedProtocol {
	case x224.ProtocolSSL, x224.ProtocolHybrid, x224.ProtocolHybridEx:
	default:
		return "", false, errDesktop
	}
	client := tls.Client(conn, &tls.Config{
		ServerName: hostname,
		RootCAs:    roots,
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS12,
	})
	err = client.HandshakeContext(ctx)
	certs := client.ConnectionState().PeerCertificates
	if err != nil {
		var verification *tls.CertificateVerificationError
		if !errors.As(err, &verification) {
			return "", false, err
		}
		certs = verification.UnverifiedCertificates
	}
	if len(certs) == 0 {
		return "", false, errDesktop
	}
	sum := sha256.Sum256(certs[0].Raw)
	return hex.EncodeToString(sum[:]), err == nil, nil
}

// connectTrustedDesktop probes without credentials and always pins the
// actual login to the certificate verified or approved for this connection.
func connectTrustedDesktop(ctx context.Context, ws *websocket.ServerConn, events <-chan desktopInput, host *Host, username string, size desktopSize) (*gordp.Client, error) {
	fingerprint, verified, err := probeDesktopCertificate(ctx, host.Addr, nil, dialDesktop)
	if err != nil {
		return nil, err
	}

	store, err := config.OpenData[map[string]map[string]string](desktopTrustFile)
	if err != nil {
		return nil, err
	}
	trust, err := store.Get(ctx)
	if err != nil {
		return nil, err
	}
	key := host.ID + "@" + host.Addr
	accountPin := trust[key][username]
	saved := accountPin
	if saved == "" {
		saved = trust[key][""] // 原先由主机管理员配置的指纹。
	}
	remember := false
	if saved != fingerprint && (saved != "" || !verified) {
		remember, err = askDesktopTrust(ctx, ws, events, desktopCertificateMessage{
			Type: "certificate", Address: host.Addr, Fingerprint: fingerprint, PreviousFingerprint: saved,
		})
		if err != nil {
			return nil, err
		}
		if remember && username == "" {
			return nil, errDesktop
		}
	}

	client, err := newDesktopClient(ctx, host, size, fingerprint, dialDesktop)
	if err != nil {
		return nil, err
	}
	if err := client.Connect(); err != nil {
		_ = client.Close()
		return nil, err
	}
	if remember {
		if err := rememberDesktopCertificate(ctx, store, key, username, accountPin, fingerprint); err != nil {
			logman.Warn("保存 RDP 证书信任失败", "id", host.ID, "error", err)
			if err := ws.WriteJSON(desktopCertificateMessage{Type: "certificate-save-failed"}); err != nil {
				_ = client.Close()
				return nil, err
			}
		}
	}
	return client, nil
}

func askDesktopTrust(ctx context.Context, ws *websocket.ServerConn, events <-chan desktopInput, request desktopCertificateMessage) (bool, error) {
	if err := ws.WriteJSON(request); err != nil {
		return false, err
	}
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-timer.C:
		return false, context.DeadlineExceeded
	case response := <-events:
		if response.Type != request.Type || response.Fingerprint != request.Fingerprint {
			return false, errDesktop
		}
		switch response.Trust {
		case "once":
			return false, nil
		case "remember":
			return true, nil
		default:
			return false, errDesktop
		}
	}
}

// Reload after confirmation and login, so other accounts' saves are kept.
func rememberDesktopCertificate(ctx context.Context, store *cstore.TypedStore[map[string]map[string]string], key, username, previous, fingerprint string) error {
	trust, err := store.Get(ctx)
	if err != nil {
		return err
	}
	current := trust[key][username]
	if current == fingerprint {
		return nil
	}
	if current != previous {
		return cstore.ErrConflict
	}
	if trust == nil {
		trust = make(map[string]map[string]string)
	}
	if trust[key] == nil {
		trust[key] = make(map[string]string)
	}
	trust[key][username] = fingerprint
	return store.Set(ctx, trust)
}
