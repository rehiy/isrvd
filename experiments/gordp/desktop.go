package validation

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"net"
	"strings"
	"time"

	"github.com/casvisor/gordp"
	"github.com/casvisor/gordp/bitmap"
)

const (
	maxDesktopWidth  = 1920
	maxDesktopHeight = 1080
)

var errDesktopInput = errors.New("invalid RDP desktop input")

func validDesktopSize(w, h int) bool {
	return w >= 640 && w <= maxDesktopWidth && w%2 == 0 && h >= 480 && h <= maxDesktopHeight
}

// experimentOptions 仅用于隔离模块。强制 NLA 门禁通过前不得接入生产连接。
func experimentOptions(ctx context.Context, width, height int, fingerprint string, dial func(context.Context, string, string) (net.Conn, error)) ([]gordp.Option, error) {
	if !validDesktopSize(width, height) {
		return nil, errors.New("unsupported desktop size")
	}
	pin := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(fingerprint), ":", ""))
	if raw, err := hex.DecodeString(pin); err != nil || len(raw) != 32 {
		return nil, errors.New("explicit SHA-256 certificate fingerprint required")
	}
	if dial == nil {
		return nil, errors.New("isolated dialer required")
	}
	return []gordp.Option{
		gordp.WithDesktopSize(uint16(width), uint16(height)),
		gordp.WithServerCertFingerprint(pin),
		gordp.WithTimeout(15 * time.Second),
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
	}, nil
}

// cancelConn 利用原生 WithDialer 管理底层连接，不解析 RDP 数据。
type cancelConn struct {
	net.Conn
	stop func() bool
}

func (c *cancelConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

type desktopEvent struct {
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

func sendDesktopInput(client desktopInputSink, width, height int, e desktopEvent) error {
	if !client.Active() || !validDesktopSize(width, height) {
		return errDesktopInput
	}
	if e.Type == "key" {
		if e.Code == 0 || e.Code > 255 {
			return errDesktopInput
		}
		return client.KeyScancode(byte(e.Code), e.Down, e.Extended)
	}
	if e.X < 0 || e.Y < 0 || e.X >= width || e.Y >= height {
		return errDesktopInput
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
			return errDesktopInput
		}
		return client.MouseButton(button, e.Down, x, y)
	case "wheel":
		if e.Delta != -120 && e.Delta != 120 {
			return errDesktopInput
		}
		return client.MouseWheel(x, y, int16(e.Delta))
	default:
		return errDesktopInput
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

// pumpDesktopFrame 只在已认证会话的单一处理协程内调用。
func pumpDesktopFrame(client *gordp.Client, wait time.Duration) ([]byte, error) {
	if !client.Active() {
		return nil, errDesktopInput
	}
	var dirty image.Rectangle
	client.OnBitmap = func(rects []bitmap.Rect) {
		if fb := client.Framebuffer(); fb != nil {
			dirty = dirty.Union(dirtyBounds(fb.Bounds(), rects))
		}
	}
	defer func() { client.OnBitmap = nil }()
	if _, err := client.PumpFrame(wait); err != nil {
		return nil, err
	}
	return packDesktopFrame(client.Framebuffer(), dirty), nil
}
