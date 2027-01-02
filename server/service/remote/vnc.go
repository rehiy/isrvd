package remote

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"time"

	"github.com/mitchellh/go-vnc"
	"github.com/rehiy/libgo/websocket"
)

const vncVersion = "RFB 003.008\n"

var errVNC = errors.New("VNC 连接参数无效")

// VNCConnect connects to a registered VNC server with its saved password.
func (s *Service) VNCConnect(ctx context.Context, ws *websocket.ServerConn, id string) error {
	host, err := s.desktopHost(id, "vnc", errVNC)
	if err != nil {
		return err
	}
	if !validVNCPassword(host.Password) {
		return errVNC
	}
	addr, err := remoteDesktopAddress(host.Addr, "5900", errVNC)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(desktopTimeout)
	setup, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	stopSetup := context.AfterFunc(setup, func() { _ = ws.Close() })
	defer stopSetup()
	ws.SetMessageType(websocket.BinaryMessage)
	ws.SetReadBinaryOnly(true)
	if err := vncBrowserHandshake(ws); err != nil {
		return err
	}

	dialer := net.Dialer{}
	conn, err := dialer.DialContext(setup, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
		_ = ws.Close()
	})
	defer stop()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	init, err := vncServerHandshake(conn, host.Password)
	if err != nil {
		return err
	}
	if _, err := ws.Write(init); err != nil {
		return err
	}
	if !stopSetup() {
		return setup.Err()
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return err
	}

	stopPing := websocket.KeepAlive(ws, 25*time.Second)
	defer stopPing()
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(conn, ws)
		_ = conn.Close()
		done <- err
	}()
	_, err = io.Copy(ws, conn)
	_ = conn.Close()
	_ = ws.Close()
	return errors.Join(err, <-done)
}

// The browser already authenticated to iSrvd. Only the upstream RFB session uses the saved password.
func vncBrowserHandshake(ws io.ReadWriter) error {
	if _, err := io.WriteString(ws, vncVersion); err != nil {
		return err
	}
	var version [12]byte
	if _, err := io.ReadFull(ws, version[:]); err != nil {
		return err
	}
	if string(version[:]) != vncVersion {
		return errVNC
	}
	if err := vncBrowserReply(ws, []byte{1, 1}); err != nil {
		return err
	}
	return vncBrowserReply(ws, []byte{0, 0, 0, 0})
}

func vncBrowserReply(conn io.ReadWriter, send []byte) error {
	if _, err := conn.Write(send); err != nil {
		return err
	}
	var reply [1]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return err
	}
	if reply[0] != 1 {
		return errVNC
	}
	return nil
}

func vncServerHandshake(conn net.Conn, password string) ([]byte, error) {
	var version [12]byte
	if _, err := io.ReadFull(conn, version[:]); err != nil {
		return nil, err
	}
	protocol := string(version[:])
	switch protocol {
	case "RFB 003.003\n", "RFB 003.007\n", vncVersion:
	default:
		return nil, errVNC
	}
	if _, err := conn.Write(version[:]); err != nil {
		return nil, err
	}
	auth := &vnc.PasswordAuth{Password: password}
	if protocol == "RFB 003.003\n" {
		var security uint32
		if err := binary.Read(conn, binary.BigEndian, &security); err != nil {
			return nil, err
		}
		if security != uint32(auth.SecurityType()) {
			return nil, errVNC
		}
	} else {
		var count [1]byte
		if _, err := io.ReadFull(conn, count[:]); err != nil {
			return nil, err
		}
		types := make([]byte, int(count[0]))
		if _, err := io.ReadFull(conn, types); err != nil {
			return nil, err
		}
		if !slices.Contains(types, auth.SecurityType()) {
			return nil, errVNC
		}
		if _, err := conn.Write([]byte{auth.SecurityType()}); err != nil {
			return nil, err
		}
	}
	if err := auth.Handshake(conn); err != nil {
		return nil, err
	}
	var result uint32
	if err := binary.Read(conn, binary.BigEndian, &result); err != nil {
		return nil, err
	}
	if result != 0 {
		return nil, errVNC
	}
	if _, err := conn.Write([]byte{1}); err != nil {
		return nil, err
	}
	var header [24]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, err
	}
	width, height := binary.BigEndian.Uint16(header[:]), binary.BigEndian.Uint16(header[2:])
	nameLen := binary.BigEndian.Uint32(header[20:])
	if width == 0 || width > 8192 || height == 0 || height > 8192 || nameLen > 4096 {
		return nil, errVNC
	}
	init := make([]byte, len(header)+int(nameLen))
	copy(init, header[:])
	_, err := io.ReadFull(conn, init[len(header):])
	return init, err
}

// VNC authentication uses up to eight password bytes.
func validVNCPassword(password string) bool {
	return len(password) > 0 && len(password) <= 8
}
