package webssh

import (
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/rehiy/libgo/relay"
	"github.com/rehiy/libgo/websocket"
)

// RDCleanPath v1 仅接受普通桌面协商，不接受预连接数据。
type desktopRequest struct {
	Version     int    `asn1:"explicit,tag:0"`
	Destination string `asn1:"explicit,tag:2,utf8"`
	ProxyAuth   string `asn1:"optional,explicit,tag:3,utf8"`
	X224        []byte `asn1:"explicit,tag:6"`
}

type desktopResponse struct {
	Version      int      `asn1:"explicit,tag:0"`
	X224         []byte   `asn1:"explicit,tag:6"`
	Certificates [][]byte `asn1:"explicit,tag:7"`
	Address      string   `asn1:"explicit,tag:9,utf8"`
}

var errDesktop = errors.New("RDP 连接参数无效")

func desktopAddress(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = addr, "3389"
		if strings.Contains(host, ":") && net.ParseIP(host) == nil {
			return "", errDesktop
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || host == "" || strings.ContainsAny(host, " /?#@[]") {
		return "", errDesktop
	}
	return net.JoinHostPort(host, port), nil
}

// readDesktopRequest 按 DER 长度读取首包，避免吞掉后续二进制数据。
func readDesktopRequest(r io.Reader, addr string) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:2]); err != nil || header[0] != 0x30 {
		return nil, errDesktop
	}
	size, n := int(header[1]), 2
	if size >= 128 {
		n += size - 128
		if n < 3 || n > 4 {
			return nil, errDesktop
		}
		if _, err := io.ReadFull(r, header[2:n]); err != nil {
			return nil, err
		}
		size = int(header[2])
		if n == 4 {
			size = int(binary.BigEndian.Uint16(header[2:]))
		}
	}
	data := make([]byte, n+size)
	copy(data, header[:n])
	if _, err := io.ReadFull(r, data[n:]); err != nil {
		return nil, err
	}
	var req desktopRequest
	rest, err := asn1.Unmarshal(data, &req)
	x := req.X224
	if err != nil || len(rest) != 0 || req.Version != 3390 || req.Destination != addr || len(x) < 19 || len(x) > 260 || x[0] != 3 || x[1] != 0 || int(binary.BigEndian.Uint16(x[2:])) != len(x) || int(x[4])+5 != len(x) || x[5] != 0xe0 {
		return nil, errDesktop
	}
	return x, nil
}

// DesktopConnect 只连接已登记的 RDP 主机，证书按目标主机名和系统信任根校验。
func (s *Service) DesktopConnect(ctx context.Context, ws *websocket.ServerConn, id string) error {
	h := s.hostStore.get(id)
	if h == nil || h.Protocol != "rdp" {
		return errDesktop
	}
	ws.SetMessageType(websocket.BinaryMessage)
	ws.SetReadBinaryOnly(true)
	timer := time.AfterFunc(15*time.Second, func() { _ = ws.Close() })
	defer timer.Stop()
	x, err := readDesktopRequest(ws, h.Addr)
	if err != nil {
		return err
	}
	raw, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", h.Addr)
	if err != nil {
		return err
	}
	defer raw.Close()
	if err = raw.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	if _, err = raw.Write(x); err != nil {
		return err
	}
	var reply [19]byte
	if _, err = io.ReadFull(raw, reply[:]); err != nil {
		return err
	}
	if binary.BigEndian.Uint32(reply[:]) != 0x03000013 || reply[4] != 14 || reply[5] != 0xd0 || reply[11] != 2 || binary.LittleEndian.Uint16(reply[13:]) != 8 {
		return errDesktop
	}
	protocol := binary.LittleEndian.Uint32(reply[15:])
	if protocol != 2 && protocol != 8 {
		return errDesktop
	}
	host, _, _ := net.SplitHostPort(h.Addr)
	remote := tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err = remote.HandshakeContext(ctx); err != nil {
		return err
	}
	response := desktopResponse{Version: 3390, X224: reply[:], Address: raw.RemoteAddr().(*net.TCPAddr).IP.String()}
	for _, cert := range remote.ConnectionState().PeerCertificates {
		response.Certificates = append(response.Certificates, cert.Raw)
	}
	data, err := asn1.Marshal(response)
	if err != nil {
		return err
	}
	if _, err = ws.Write(data); err != nil {
		return err
	}
	if err = raw.SetDeadline(time.Time{}); err != nil {
		return err
	}
	timer.Stop()
	stop := websocket.KeepAlive(ws, 25*time.Second)
	defer stop()
	return relay.Bridge(relay.NewEndpoint(ws, ws, ws), relay.NewEndpoint(remote, remote, raw))
}
