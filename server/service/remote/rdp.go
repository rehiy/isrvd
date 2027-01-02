package remote

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/casvisor/gordp"
	"github.com/casvisor/gordp/bitmap"
	"github.com/rehiy/libgo/websocket"
)

const (
	maxDesktopWidth  = 1920
	maxDesktopHeight = 1080
)

var errDesktop = errors.New("RDP 连接参数无效")

type desktopLogin struct {
	User, Password, Domain string
	Width, Height          int
}

func validDesktopSize(w, h int) bool {
	return w >= 640 && w <= maxDesktopWidth && w%2 == 0 && h >= 480 && h <= maxDesktopHeight
}

func desktopFingerprint(value string) (string, error) {
	pin := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), ":", ""))
	if raw, err := hex.DecodeString(pin); err != nil || len(raw) != 32 {
		return "", errDesktop
	}
	return pin, nil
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

type cancelConn struct {
	net.Conn
	stop func() bool
}

func (c *cancelConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

func newDesktopClient(ctx context.Context, addr, fingerprint string, login desktopLogin, dial func(context.Context, string, string) (net.Conn, error)) (*gordp.Client, error) {
	pin, err := desktopFingerprint(fingerprint)
	if err != nil || !validDesktopSize(login.Width, login.Height) || login.User == "" || login.Password == "" || dial == nil {
		return nil, errDesktop
	}
	return gordp.NewClient(addr, login.Domain, login.User, login.Password,
		gordp.WithDesktopSize(uint16(login.Width), uint16(login.Height)),
		gordp.WithServerCertFingerprint(pin),
		gordp.WithTimeout(15*time.Second),
		gordp.WithDialer(func(network, addr string) (net.Conn, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			conn, err := dial(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
			return &cancelConn{Conn: conn, stop: stop}, nil
		}),
	), nil
}

// DesktopConnect 仅连接已登记并配置 SHA-256 指纹的 RDP 主机。
func (s *Service) DesktopConnect(ctx context.Context, ws *websocket.ServerConn, id string) error {
	h := s.hostStore.get(id)
	if h == nil || h.Protocol != "rdp" {
		return errDesktop
	}
	addr, err := desktopAddress(h.Addr)
	if err != nil {
		return err
	}
	if _, err := desktopFingerprint(h.CertFingerprint); err != nil {
		return err
	}
	timer := time.AfterFunc(15*time.Second, func() { _ = ws.Close() })
	defer timer.Stop()
	var login desktopLogin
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

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dialer := net.Dialer{Timeout: 15 * time.Second}
	client, err := newDesktopClient(ctx, addr, h.CertFingerprint, login, dialer.DialContext)
	if err != nil {
		return err
	}
	defer client.Close()

	// 单独读取浏览器输入，使连接协商期间的断开也能取消底层 TCP。
	events := make(chan desktopInput, 64)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		for {
			var event desktopInput
			if err := ws.ReadJSON(&event); err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case events <- event:
			default:
				return
			}
		}
	}()
	defer func() {
		cancel()
		_ = ws.Close()
		<-readerDone
	}()

	ws.SetMessageType(websocket.BinaryMessage)
	if err := client.Connect(); err != nil {
		return err
	}
	width, height := client.DesktopSize()
	if width != login.Width || height != login.Height {
		return errDesktop
	}

	stop := websocket.KeepAlive(ws, 25*time.Second)
	defer stop()
	var dirty image.Rectangle
	client.OnBitmap = func(rects []bitmap.Rect) {
		if fb := client.Framebuffer(); fb != nil {
			dirty = dirty.Union(dirtyBounds(fb.Bounds(), rects))
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 每轮处理已排队输入，随后处理画面；gordp 状态由当前协程独占。
		for range len(events) {
			if err := sendDesktopInput(client, width, height, <-events); err != nil {
				return err
			}
		}
		if _, err := client.PumpFrame(20 * time.Millisecond); err != nil {
			return err
		}
		if w, h := client.DesktopSize(); w != width || h != height {
			return errDesktop
		}
		if data := packDesktopFrame(client.Framebuffer(), dirty); len(data) != 0 {
			if _, err := ws.Write(data); err != nil {
				return err
			}
		}
		dirty = image.Rectangle{}
	}
}

type desktopInput struct {
	Type           string
	X, Y, Delta    int
	Code           uint16
	Button         string
	Down, Extended bool
}

type desktopInputSink interface {
	Active() bool
	KeyScancode(byte, bool, bool) error
	MouseMove(uint16, uint16) error
	MouseButton(gordp.MouseButton, bool, uint16, uint16) error
	MouseWheel(uint16, uint16, int16) error
}

var _ desktopInputSink = (*gordp.Client)(nil)

func sendDesktopInput(client desktopInputSink, width, height int, e desktopInput) error {
	if !client.Active() || !validDesktopSize(width, height) {
		return errDesktop
	}
	if e.Type == "key" {
		if e.Code == 0 || e.Code > 255 {
			return errDesktop
		}
		return client.KeyScancode(byte(e.Code), e.Down, e.Extended)
	}
	if e.X < 0 || e.Y < 0 || e.X >= width || e.Y >= height {
		return errDesktop
	}
	x, y := uint16(e.X), uint16(e.Y)
	switch e.Type {
	case "move":
		return client.MouseMove(x, y)
	case "button":
		var button gordp.MouseButton
		switch e.Button {
		case "left":
			button = gordp.ButtonLeft
		case "right":
			button = gordp.ButtonRight
		case "middle":
			button = gordp.ButtonMiddle
		default:
			return errDesktop
		}
		return client.MouseButton(button, e.Down, x, y)
	case "wheel":
		if e.Delta != -120 && e.Delta != 120 {
			return errDesktop
		}
		return client.MouseWheel(x, y, int16(e.Delta))
	default:
		return errDesktop
	}
}

// dirtyBounds 合并同一画面周期的更新区域。
func dirtyBounds(bounds image.Rectangle, rects []bitmap.Rect) image.Rectangle {
	var dirty image.Rectangle
	for _, r := range rects {
		if r.Width <= 0 || r.Height <= 0 {
			continue
		}
		p := image.Rect(r.DestLeft, r.DestTop, r.DestLeft+r.Width, r.DestTop+r.Height).Intersect(bounds)
		if !p.Empty() {
			dirty = dirty.Union(p)
		}
	}
	return dirty
}

// packDesktopFrame 保留简单的 RGBA 矩形帧格式，不引入图像编码器。
func packDesktopFrame(fb *image.RGBA, dirty image.Rectangle) []byte {
	if fb == nil || fb.Bounds().Min != (image.Point{}) || !validDesktopSize(fb.Bounds().Dx(), fb.Bounds().Dy()) {
		return nil
	}
	r := dirty.Intersect(fb.Bounds())
	if r.Empty() {
		return nil
	}
	rowBytes := 4 * r.Dx()
	data := make([]byte, 8+rowBytes*r.Dy())
	for i, v := range []int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(v))
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := fb.PixOffset(r.Min.X, y)
		dst := 8 + rowBytes*(y-r.Min.Y)
		copy(data[dst:dst+rowBytes], fb.Pix[src:src+rowBytes])
	}
	return data
}
