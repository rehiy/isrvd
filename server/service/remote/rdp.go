package remote

import (
	"context"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"image"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/frostedpinecone/gopher-rdp"
	"github.com/rehiy/libgo/websocket"
)

const (
	desktopWidth  = 1280
	desktopHeight = 720
)

var errDesktop = errors.New("RDP 连接参数无效")

type desktopInput struct {
	Type           string
	X, Y, Delta    int
	Code           uint16
	Down, Extended bool
}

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

func verifyDesktop(host string, chain [][]byte) error {
	if len(chain) == 0 {
		return errDesktop
	}
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil {
		return err
	}
	opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool()}
	for _, raw := range chain[1:] {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return err
		}
		opts.Intermediates.AddCert(cert)
	}
	_, err = leaf.Verify(opts)
	return err
}

// DesktopConnect 仅使用已登记的目标，绑定凭据由服务端读取。
func (s *Service) DesktopConnect(ctx context.Context, ws *websocket.ServerConn, id string) error {
	h := s.hostStore.get(id)
	if h == nil || h.Protocol != "rdp" {
		return errDesktop
	}
	host, port, err := net.SplitHostPort(h.Addr)
	if err != nil || host == "" {
		return errDesktop
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errDesktop
	}
	timer := time.AfterFunc(15*time.Second, func() { _ = ws.Close() })
	defer timer.Stop()
	var login struct{ User, Password, Domain string }
	if err := ws.ReadJSON(&login); err != nil {
		return err
	}
	if !timer.Stop() {
		return context.DeadlineExceeded
	}
	if h.CredentialID != "" {
		c := s.credentialStore.get(h.CredentialID)
		if c == nil || c.Protocol != "rdp" {
			return errDesktop
		}
		login.User, login.Password, login.Domain = c.User, c.Password, c.Domain
	}
	if login.User == "" || login.Password == "" {
		return errDesktop
	}
	client, err := newDesktopClient(host, n, login.User, login.Password, login.Domain)
	if err != nil {
		return err
	}
	defer client.Close()
	ctx, cancel := context.WithCancel(ctx)
	closeClient := func() { _ = client.Close() }
	stopClient := context.AfterFunc(ctx, closeClient)
	defer stopClient()

	// 在连接协商期间也读取 WebSocket，以便浏览器断开时立即终止 RDP。
	events := make(chan desktopInput, 16)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		for {
			var e desktopInput
			if err := ws.ReadJSON(&e); err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case events <- e:
			}
		}
	}()
	defer func() {
		cancel()
		_ = ws.Close()
		<-readerDone
	}()
	ws.SetMessageType(websocket.BinaryMessage)
	client.OnDisconnect(func(error) { _ = ws.Close() })
	client.OnBitmap(func(b *rdp.BitmapUpdate) {
		// 前八字节依次为小端 x、y、宽、高，随后是逐行 RGBA。
		r := image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height).Intersect(image.Rect(0, 0, desktopWidth, desktopHeight))
		if r.Empty() {
			return
		}
		data := make([]byte, 8+4*r.Dx()*r.Dy())
		r = client.FramebufferWriteRectTopDown(data[8:], r)
		if r.Empty() {
			return
		}
		for i, v := range []int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} {
			binary.LittleEndian.PutUint16(data[i*2:], uint16(v))
		}
		if _, err := ws.Write(data[:8+4*r.Dx()*r.Dy()]); err != nil {
			_ = ws.Close()
		}
	})
	setup := time.AfterFunc(15*time.Second, closeClient)
	err = client.Connect()
	if !setup.Stop() {
		return context.DeadlineExceeded
	}
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := websocket.KeepAlive(ws, 25*time.Second)
	defer stop()
	for {
		var e desktopInput
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e = <-events:
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.X < 0 || e.Y < 0 || e.X >= desktopWidth || e.Y >= desktopHeight {
			return errDesktop
		}
		switch e.Type {
		case "key":
			err = client.SendKeyboardExtended(e.Code, e.Down, e.Extended)
		case "mouse":
			switch e.Code {
			case 0x800, 0x1000, 0x2000, 0x4000:
			default:
				return errDesktop
			}
			if e.Down {
				e.Code |= 0x8000
			}
			err = client.SendMouse(e.X, e.Y, e.Code)
		case "wheel":
			if e.Delta != 120 && e.Delta != -120 {
				return errDesktop
			}
			err = client.SendMouseWheel(e.X, e.Y, e.Delta, false)
		default:
			return errDesktop
		}
		if err != nil {
			return err
		}
	}
}

func newDesktopClient(host string, port int, user, password, domain string) (*rdp.Client, error) {
	return rdp.NewClient(&rdp.Options{
		Host: host, Port: port,
		Username: user, Password: password, Domain: domain,
		Width: desktopWidth, Height: desktopHeight, Depth: 32,
		RequireNLA: true, SingleAuthAttempt: true,
		VerifyPeerCertificate: func(chain [][]byte) error { return verifyDesktop(host, chain) },
	})
}
