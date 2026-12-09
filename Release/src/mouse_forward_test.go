package main

import (
	"io"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func newMouseTestWindow(t *testing.T) *shellWindow {
	t.Helper()
	sw := &shellWindow{
		Box: tview.NewBox(),
		emu: vt.NewSafeEmulator(20, 8),
	}
	sw.SetRect(0, 0, 20, 8)
	sw.installMouseCallbacks()
	return sw
}

func startMouseRead(sw *shellWindow, size int) <-chan string {
	ch := make(chan string, 1)
	go func() {
		buf := make([]byte, size)
		n, err := io.ReadFull(sw.emu, buf)
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		ch <- string(buf[:n])
	}()
	return ch
}

func waitMouse(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for forwarded mouse bytes")
		return ""
	}
}

func TestMouseTrackingCallbacks(t *testing.T) {
	sw := newMouseTestWindow(t)
	if sw.hasMouseTracking() {
		t.Fatal("tracking must be off initially")
	}
	if _, err := sw.emu.Write([]byte("\x1b[?1002h\x1b[?1006h")); err != nil {
		t.Fatal(err)
	}
	if !sw.hasMouseTracking() {
		t.Fatal("1002 + 1006 must enable tracking")
	}
	if button, any := sw.mouseMotionModes(); !button || any {
		t.Fatalf("motion modes = button:%v any:%v", button, any)
	}
	if _, err := sw.emu.Write([]byte("\x1b[?1003h")); err != nil {
		t.Fatal(err)
	}
	if button, any := sw.mouseMotionModes(); !button || !any {
		t.Fatalf("motion modes after 1003 = button:%v any:%v", button, any)
	}
	if _, err := sw.emu.Write([]byte("\x1b[?1002l\x1b[?1003l")); err != nil {
		t.Fatal(err)
	}
	if sw.hasMouseTracking() {
		t.Fatal("tracking must turn off when tracking modes are reset")
	}
	// 1006 alone is only the encoding, not tracking.
	if _, err := sw.emu.Write([]byte("\x1b[?1006h")); err != nil {
		t.Fatal(err)
	}
	if sw.hasMouseTracking() {
		t.Fatal("1006 alone must not enable tracking")
	}
}

func TestForwardMouseToPTY(t *testing.T) {
	sw := newMouseTestWindow(t)
	if _, err := sw.emu.Write([]byte("\x1b[?1002h\x1b[?1006h")); err != nil {
		t.Fatal(err)
	}
	h := sw.MouseHandler()
	if h == nil {
		t.Fatal("MouseHandler is nil")
	}
	focused := false
	setFocus := func(p tview.Primitive) { focused = p == sw }

	wantPress := "\x1b[<0;6;5M"
	gotPress := startMouseRead(sw, len(wantPress))
	consumed, capture := h(tview.MouseLeftDown,
		tcell.NewEventMouse(5, 4, tcell.ButtonPrimary, tcell.ModNone), setFocus)
	if !consumed || capture != sw {
		t.Fatalf("left down: consumed=%v capture=%v", consumed, capture)
	}
	if !focused {
		t.Fatal("left down must focus the shell window")
	}
	if got := waitMouse(t, gotPress); got != wantPress {
		t.Fatalf("press bytes = %q, want %q", got, wantPress)
	}

	wantRelease := "\x1b[<0;6;5m"
	gotRelease := startMouseRead(sw, len(wantRelease))
	consumed, _ = h(tview.MouseLeftUp,
		tcell.NewEventMouse(5, 4, tcell.ButtonNone, tcell.ModNone), setFocus)
	if !consumed {
		t.Fatal("left up must be consumed")
	}
	if got := waitMouse(t, gotRelease); got != wantRelease {
		t.Fatalf("release bytes = %q, want %q", got, wantRelease)
	}

	wantWheel := "\x1b[<64;6;5M"
	gotWheel := startMouseRead(sw, len(wantWheel))
	consumed, _ = h(tview.MouseScrollUp,
		tcell.NewEventMouse(5, 4, tcell.WheelUp, tcell.ModNone), setFocus)
	if !consumed {
		t.Fatal("wheel up must be consumed")
	}
	if got := waitMouse(t, gotWheel); got != wantWheel {
		t.Fatalf("wheel bytes = %q, want %q", got, wantWheel)
	}

	// Shift+click is the tess selection escape hatch and must not forward.
	if consumed, _ := sw.forwardMouse(tview.MouseLeftDown,
		tcell.NewEventMouse(5, 4, tcell.ButtonPrimary, tcell.ModShift), nil); consumed {
		t.Fatal("Shift+left must not be forwarded")
	}

	// After the program disables tracking, forwarding is off.
	if _, err := sw.emu.Write([]byte("\x1b[?1002l\x1b[?1006l")); err != nil {
		t.Fatal(err)
	}
	if consumed, _ := sw.forwardMouse(tview.MouseLeftDown,
		tcell.NewEventMouse(5, 4, tcell.ButtonPrimary, tcell.ModNone), nil); consumed {
		t.Fatal("forwarding must stop after tracking is disabled")
	}
}

func TestForwardMouseDoubleClick(t *testing.T) {
	sw := newMouseTestWindow(t)
	if _, err := sw.emu.Write([]byte("\x1b[?1000h\x1b[?1006h")); err != nil {
		t.Fatal(err)
	}
	h := sw.MouseHandler()
	want := "\x1b[<0;6;5M\x1b[<0;6;5m"
	got := startMouseRead(sw, len(want))
	consumed, _ := h(tview.MouseLeftDoubleClick,
		tcell.NewEventMouse(5, 4, tcell.ButtonNone, tcell.ModNone), nil)
	if !consumed {
		t.Fatal("double click must be consumed")
	}
	if bytes := waitMouse(t, got); bytes != want {
		t.Fatalf("double click bytes = %q, want %q", bytes, want)
	}
}

func TestShiftDragStillSelectsWithTracking(t *testing.T) {
	sw := newMouseTestWindow(t)
	if _, err := sw.emu.Write([]byte("hello world\r\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := sw.emu.Write([]byte("\x1b[?1000h")); err != nil {
		t.Fatal(err)
	}
	h := sw.MouseHandler()
	consumed, capture := h(tview.MouseLeftDown,
		tcell.NewEventMouse(1, 0, tcell.ButtonPrimary, tcell.ModShift), func(tview.Primitive) {})
	if !consumed || capture != sw {
		t.Fatalf("Shift+left down: consumed=%v capture=%v", consumed, capture)
	}
	sw.mu.Lock()
	active := sw.mouseSelActive
	// Do not commit/copy; just stop the drag for test isolation.
	sw.mouseSelActive = false
	sw.mouseSelVisible = false
	sw.selStart = uv.Position{X: -1, Y: -1}
	sw.selEnd = uv.Position{X: -1, Y: -1}
	sw.mu.Unlock()
	if !active {
		t.Fatal("Shift+left down must start tess text selection")
	}
}
