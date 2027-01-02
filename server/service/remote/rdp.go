package remote

import (
	"context"
	"encoding/binary"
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
	desktopTimeout   = 15 * time.Second
)

var errDesktop = errors.New("RDP 连接参数无效")

type desktopSize struct {
	Width, Height int
}

// DesktopConnect 在发送凭据前校验已登记 RDP 主机的证书。
func (s *Service) DesktopConnect(ctx context.Context, ws *websocket.ServerConn, id, username string) error {
	h, err := s.connectionHost(id, "rdp")
	if err != nil {
		return errDesktop
	}
	addr, err := desktopAddress(h.Addr)
	if err != nil {
		return err
	}
	h.Addr = addr
	timer := time.AfterFunc(desktopTimeout, func() { _ = ws.Close() })
	var size desktopSize
	readErr := ws.ReadJSON(&size)
	if !timer.Stop() {
		return context.DeadlineExceeded
	}
	if readErr != nil {
		return readErr
	}
	if !validDesktopSize(size.Width, size.Height) || h.User == "" || h.Password == "" {
		return errDesktop
	}

	ctx, cancel := context.WithCancel(ctx)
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

	stop := websocket.KeepAlive(ws, 25*time.Second)
	defer stop()

	client, err := connectTrustedDesktop(ctx, ws, events, h, username, size)
	if err != nil {
		return err
	}
	defer client.Close()
	ws.SetMessageType(websocket.BinaryMessage)
	width, height := client.DesktopSize()
	if width != size.Width || height != size.Height {
		return errDesktop
	}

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

// ─── 辅助函数 ───

func validDesktopSize(w, h int) bool {
	return w >= 640 && w <= maxDesktopWidth && w%2 == 0 && h >= 480 && h <= maxDesktopHeight
}

func desktopAddress(addr string) (string, error) {
	return remoteDesktopAddress(addr, "3389", errDesktop)
}

func remoteDesktopAddress(addr, defaultPort string, invalid error) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = addr, defaultPort
		if strings.Contains(host, ":") && net.ParseIP(host) == nil {
			return "", invalid
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || host == "" || strings.ContainsAny(host, " /?#@[]") {
		return "", invalid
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

func dialDesktop(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: desktopTimeout}
	conn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return &cancelConn{Conn: conn, stop: stop}, nil
}

func newDesktopClient(ctx context.Context, host *Host, size desktopSize, fingerprint string, dial func(context.Context, string, string) (net.Conn, error)) (*gordp.Client, error) {
	if fingerprint == "" || !validDesktopSize(size.Width, size.Height) || host.User == "" || host.Password == "" || dial == nil {
		return nil, errDesktop
	}
	return gordp.NewClient(host.Addr, host.Domain, host.User, host.Password,
		gordp.WithDesktopSize(uint16(size.Width), uint16(size.Height)),
		gordp.WithServerCertFingerprint(fingerprint),
		gordp.WithTimeout(desktopTimeout),
		gordp.WithDialer(func(network, addr string) (net.Conn, error) {
			return dial(ctx, network, addr)
		}),
	), nil
}

type desktopInput struct {
	Type           string
	Fingerprint    string
	Trust          string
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
	// 尺寸在创建客户端时校验，并在协商后及每帧检查是否发生变化。
	if !client.Active() {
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
		dirty = dirty.Union(p)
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
