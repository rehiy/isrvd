package validation

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/casvisor/gordp"
	"github.com/casvisor/gordp/bitmap"
)

func TestExperimentOptions(t *testing.T) {
	dial := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected dial")
		return nil, nil
	}
	pin := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		w, h int
		pin  string
	}{
		{1280, 720, ""},
		{1280, 720, "not-a-pin"},
		{1281, 720, pin},
		{3840, 2160, pin},
		{1280, 200, pin},
	} {
		if _, err := experimentOptions(t.Context(), tc.w, tc.h, tc.pin, dial); err == nil {
			t.Fatalf("accepted invalid desktop configuration: %dx%d", tc.w, tc.h)
		}
	}
	opts, err := experimentOptions(t.Context(), 1920, 1080, pin, dial)
	if err != nil {
		t.Fatal(err)
	}
	c := gordp.NewClient("unused.invalid:3389", "", "fixture", "fixture", opts...)
	defer c.Close()
	if w, h := c.DesktopSize(); w != 1920 || h != 1080 {
		t.Fatalf("dimensions %dx%d", w, h)
	}
	if _, err := pumpDesktopFrame(c, time.Millisecond); err == nil {
		t.Fatal("inactive client accepted")
	}
}

func TestExperimentCancelsStalledSetup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	raw, server := net.Pipe()
	defer raw.Close()
	defer server.Close()
	if err := server.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	opts, err := experimentOptions(ctx, 1280, 720, strings.Repeat("ab", 32),
		func(context.Context, string, string) (net.Conn, error) { return raw, nil })
	if err != nil {
		t.Fatal(err)
	}
	c := gordp.NewClient("unused.invalid:3389", "", "fixture", "fixture", opts...)
	result := make(chan error, 1)
	go func() {
		defer close(result)
		result <- c.Connect()
	}()
	defer func() {
		_ = raw.Close()
		_ = server.Close()
		<-result
		_ = c.Close()
	}()
	receiveNegotiation(t, server)
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("stalled setup unexpectedly succeeded")
		}
	case <-time.After(time.Second):
		_ = server.Close()
		<-result
		t.Fatal("context cancellation did not release transport")
	}
}

func TestDesktopFrame(t *testing.T) {
	fb := image.NewRGBA(image.Rect(0, 0, 640, 480))
	fb.SetRGBA(2, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	fb.SetRGBA(3, 4, color.RGBA{R: 50, G: 60, B: 70, A: 255})
	dirty := dirtyBounds(fb.Bounds(), []bitmap.Rect{
		{DestLeft: 2, DestTop: 3, Width: 1, Height: 1},
		{DestLeft: 3, DestTop: 4, Width: 1, Height: 1},
		{DestLeft: 640, DestTop: 480, Width: 10, Height: 10},
	})
	data := packDesktopFrame(fb, dirty)
	if len(data) != 24 {
		t.Fatalf("frame length %d", len(data))
	}
	for i, expected := range []uint16{2, 3, 2, 2} {
		if got := binary.LittleEndian.Uint16(data[i*2:]); got != expected {
			t.Fatalf("frame header %d: got %d, want %d", i, got, expected)
		}
	}
	if data[8] != 10 || data[9] != 20 || data[10] != 30 || data[20] != 50 || data[21] != 60 || data[22] != 70 {
		t.Fatalf("invalid pixel data: %v", data[8:])
	}
	fb.SetRGBA(2, 3, color.RGBA{})
	if data[8] != 10 {
		t.Fatal("frame aliases mutable framebuffer")
	}
	if got := packDesktopFrame(fb, image.Rect(640, 480, 650, 490)); got != nil {
		t.Fatal("out-of-bounds update produced a frame")
	}
	if got := packDesktopFrame(nil, dirty); got != nil {
		t.Fatal("nil framebuffer produced a frame")
	}
	if got := dirtyBounds(fb.Bounds(), []bitmap.Rect{{DestLeft: 639, DestTop: 479, Width: 10, Height: 10}}); got != image.Rect(639, 479, 640, 480) {
		t.Fatalf("clipped bounds: %v", got)
	}
}

type inputFixture struct {
	active   bool
	calls    int
	last     string
	code     byte
	down     bool
	extended bool
	x, y     uint16
	button   gordp.MouseButton
	delta    int16
	err      error
}

func (f *inputFixture) Active() bool { return f.active }

func (f *inputFixture) KeyScancode(code byte, down, extended bool) error {
	f.calls++
	f.last, f.code, f.down, f.extended = "key", code, down, extended
	return f.err
}
func (f *inputFixture) MouseMove(x, y uint16) error {
	f.calls++
	f.last, f.x, f.y = "move", x, y
	return f.err
}
func (f *inputFixture) MouseButton(button gordp.MouseButton, down bool, x, y uint16) error {
	f.calls++
	f.last, f.button, f.down, f.x, f.y = "button", button, down, x, y
	return f.err
}
func (f *inputFixture) MouseWheel(x, y uint16, delta int16) error {
	f.calls++
	f.last, f.x, f.y, f.delta = "wheel", x, y, delta
	return f.err
}

func TestDesktopInput(t *testing.T) {
	f := &inputFixture{active: true}
	for _, e := range []desktopEvent{
		{Type: "key", Code: 30, Down: true, Extended: true},
		{Type: "move", X: 100, Y: 200},
		{Type: "button", Button: "right", X: 30, Y: 40, Down: false},
		{Type: "wheel", X: 10, Y: 20, Delta: -120},
	} {
		if err := sendDesktopInput(f, 1280, 720, e); err != nil || f.last != e.Type {
			t.Fatalf("event %s: %v", e.Type, err)
		}
		switch e.Type {
		case "key":
			if f.code != 30 || !f.down || !f.extended {
				t.Fatal("incorrect key mapping")
			}
		case "move":
			if f.x != 100 || f.y != 200 {
				t.Fatal("incorrect pointer mapping")
			}
		case "button":
			if f.button != gordp.ButtonRight || f.down || f.x != 30 || f.y != 40 {
				t.Fatal("incorrect button mapping")
			}
		case "wheel":
			if f.delta != -120 || f.x != 10 || f.y != 20 {
				t.Fatal("incorrect wheel mapping")
			}
		}
	}
	for _, e := range []desktopEvent{
		{Type: "clipboard"},
		{Type: "key", Code: 256},
		{Type: "button", Button: "other"},
		{Type: "move", X: -1},
		{Type: "move", X: 1280},
		{Type: "wheel", Delta: 1},
	} {
		if err := sendDesktopInput(f, 1280, 720, e); err == nil {
			t.Fatalf("accepted invalid event: %+v", e)
		}
	}
	if f.calls != 4 {
		t.Fatalf("invalid events reached native input: %d calls", f.calls)
	}
	f.err = errors.New("write failed")
	if err := sendDesktopInput(f, 1280, 720, desktopEvent{Type: "move"}); !errors.Is(err, f.err) {
		t.Fatalf("write error lost: %v", err)
	}
	f.active = false
	if err := sendDesktopInput(f, 1280, 720, desktopEvent{Type: "move"}); err == nil {
		t.Fatal("inactive input accepted")
	}
}
