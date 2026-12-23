//go:build windows

package main

// Action Tunnel VNC on Windows: the screen is copied with GDI (every monitor, as one
// picture) and compared tile by tile; keys and the mouse go in with SendInput. Both follow
// the input desktop, so the sign-in screen and UAC prompts are seen and can be answered.

import (
	"context"
	"errors"
	"image"
	"io"
	"net"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var vncBuiltinOS = os.Getenv("AT_VNC_OFF") != "1"

// an installed VNC server (TightVNC ...) keeps answering until Action Tunnel's is switched on
func vncOtherServer() bool { return vncInstalled() != "" }

func vncProbeScreen() (string, error) {
	if consoleSession() < 0 {
		return "", errors.New("nobody's screen is on this PC's console")
	}
	return "Windows desktop", nil
}

func vncInSession0() bool {
	var sid uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &sid) == nil && sid == 0
}

func vncServeConn(conn net.Conn, mode, password string, trust bool, onShown func(int)) error {
	if !vncInSession0() { // run by hand on the desktop: nothing to start
		vncDPIAware()
		return vncServeInProcess(conn, mode, password, trust, onShown)
	}
	return vncViaHelper(conn, vncHelperJob{mode, password, trust}, onShown, func(arg string) (func(), error) {
		session := consoleSession()
		if session < 0 {
			return nil, errors.New("no console session")
		}
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		ensureSAS()
		h, err := startAgentInSession(exe, "-vnc-helper "+arg, uint32(session))
		if err != nil {
			return nil, err
		}
		return func() { go stopAgent(h) }, nil
	})
}

func vncRunHelper(arg string) {
	vncDPIAware()
	if err := vncHelperRun(arg, func(c net.Conn, job vncHelperJob, onShown func(int)) error {
		return vncServeInProcess(c, job.Mode, job.Password, job.Trust, onShown)
	}); err != nil && !errors.Is(err, io.EOF) {
		logf("VNC helper: %v", err)
	}
}

var (
	vncUser32 = windows.NewLazySystemDLL("user32.dll")
	vncGdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pSetDpiCtx     = vncUser32.NewProc("SetProcessDpiAwarenessContext")
	pOpenInputDesk = vncUser32.NewProc("OpenInputDesktop")
	pSetThreadDesk = vncUser32.NewProc("SetThreadDesktop")
	pCloseDesk     = vncUser32.NewProc("CloseDesktop")
	pGetMetrics    = vncUser32.NewProc("GetSystemMetrics")
	pGetDC         = vncUser32.NewProc("GetDC")
	pReleaseDC     = vncUser32.NewProc("ReleaseDC")
	pSendInput     = vncUser32.NewProc("SendInput")
	pVkKeyScan     = vncUser32.NewProc("VkKeyScanW")
	pMapVirtualKey = vncUser32.NewProc("MapVirtualKeyW")
	pCreateDC      = vncGdi32.NewProc("CreateCompatibleDC")
	pCreateDIB     = vncGdi32.NewProc("CreateDIBSection")
	pSelectObject  = vncGdi32.NewProc("SelectObject")
	pDeleteObject  = vncGdi32.NewProc("DeleteObject")
	pDeleteDC      = vncGdi32.NewProc("DeleteDC")
	pBitBlt        = vncGdi32.NewProc("BitBlt")
)

var vncDPIOnce sync.Once

// real pixels on every monitor, whatever the display scaling
func vncDPIAware() {
	vncDPIOnce.Do(func() {
		if pSetDpiCtx.Find() == nil {
			pSetDpiCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
		}
	})
}

// vncThread runs functions on one locked thread, attached to whatever desktop has the input.
type vncThread struct {
	f    chan func()
	desk uintptr
}

func newVNCThread() *vncThread {
	t := &vncThread{f: make(chan func())}
	go func() {
		runtime.LockOSThread() // never unlocked: the thread ends with the goroutine
		for f := range t.f {
			if d, _, _ := pOpenInputDesk.Call(0, 0, 0x10000000 /* GENERIC_ALL */); d != 0 {
				if ok, _, _ := pSetThreadDesk.Call(d); ok != 0 {
					if t.desk != 0 {
						pCloseDesk.Call(t.desk)
					}
					t.desk = d
				} else {
					pCloseDesk.Call(d)
				}
			}
			f()
		}
	}()
	return t
}

func (t *vncThread) do(f func()) {
	done := make(chan struct{})
	t.f <- func() { defer close(done); f() }
	<-done
}

func vncScreenRect() (x, y, w, h int) {
	m := func(i uintptr) int { v, _, _ := pGetMetrics.Call(i); return int(int32(v)) }
	return m(76), m(77), m(78), m(79) // the virtual screen: all monitors
}

type vncGDI struct {
	t            *vncThread
	mem, bmp     uintptr
	bits         []byte // the DIB's pixels: B, G, R, X, top down
	prev         []byte // the screen as last reported
	w, h         int
	pending      []image.Rectangle
	full, closed bool
}

func vncOpenCapture() (vncCapturer, error) {
	vncDPIAware()
	g := &vncGDI{t: newVNCThread()}
	var err error
	g.t.do(func() { err = g.grab() })
	if err != nil {
		g.Close()
		return nil, err
	}
	return g, nil
}

func (g *vncGDI) free() {
	if g.mem != 0 {
		pDeleteDC.Call(g.mem)
	}
	if g.bmp != 0 {
		pDeleteObject.Call(g.bmp)
	}
	g.mem, g.bmp, g.bits = 0, 0, nil
}

// grab copies the screen and adds what differs from the last copy to pending.
func (g *vncGDI) grab() error {
	x, y, w, h := vncScreenRect()
	if w <= 0 || h <= 0 {
		return errors.New("the screen has no size")
	}
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return errors.New("can't open the screen")
	}
	defer pReleaseDC.Call(0, screen)
	if w != g.w || h != g.h || g.mem == 0 {
		g.free()
		bi := struct {
			size                   uint32
			w, h                   int32
			planes, bpp            uint16
			compression, imageSize uint32
			xppm, yppm             int32
			used, important        uint32
			colors                 [1]uint32
		}{w: int32(w), h: int32(-h), planes: 1, bpp: 32}
		bi.size = 40
		var p unsafe.Pointer
		g.mem, _, _ = pCreateDC.Call(screen)
		g.bmp, _, _ = pCreateDIB.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&p)), 0, 0)
		if g.mem == 0 || g.bmp == 0 || p == nil {
			g.free()
			return errors.New("can't make a picture of the screen")
		}
		pSelectObject.Call(g.mem, g.bmp)
		g.bits = unsafe.Slice((*byte)(p), w*h*4)
		g.w, g.h, g.prev, g.full = w, h, make([]byte, w*h*4), true
	}
	if ok, _, err := pBitBlt.Call(g.mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), 0x00CC0020 /* SRCCOPY */); ok == 0 {
		return errors.New("can't copy the screen: " + err.Error())
	}
	if g.full {
		copy(g.prev, g.bits)
		g.pending, g.full = []image.Rectangle{image.Rect(0, 0, w, h)}, false
		return nil
	}
	g.pending = append(g.pending, vncDiff(g.prev, g.bits, w, h)...)
	return nil
}

func (g *vncGDI) Name() string     { return "Windows desktop" }
func (g *vncGDI) Size() (int, int) { return g.w, g.h }

func (g *vncGDI) Wait(ctx context.Context) error {
	fails := 0
	for {
		var err error
		g.t.do(func() { err = g.grab() })
		// a copy fails for a moment while Windows changes desktop (lock, UAC)
		if err != nil {
			if fails++; fails > 100 {
				return err
			}
		} else if len(g.pending) > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
}

func (g *vncGDI) Copy(dst []byte) []image.Rectangle {
	if len(dst) != len(g.prev) {
		return nil
	}
	rs := g.pending
	g.pending = nil
	for _, r := range rs {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			a, b := (y*g.w+r.Min.X)*4, (y*g.w+r.Max.X)*4
			copy(dst[a:b], g.prev[a:b])
		}
	}
	return rs
}

func (g *vncGDI) Close() {
	if g.closed {
		return
	}
	g.closed = true
	g.t.do(g.free)
	close(g.t.f)
}

// ---------- keys and the mouse ----------

type vncMouseInput struct {
	typ uint32
	mi  struct {
		dx, dy            int32
		data, flags, time uint32
		extra             uintptr
	}
}

type vncKeyInput struct {
	typ uint32
	ki  struct {
		vk, scan    uint16
		flags, time uint32
		extra       uintptr
		_           [8]byte // the union is as big as the mouse's
	}
}

type vncSendInput struct {
	mu        sync.Mutex
	t         *vncThread
	buttons   uint8
	down      map[uint32]vncKeyDown
	ctrl, alt int
}

var vncInputShared = sync.OnceValue(func() *vncSendInput {
	return &vncSendInput{t: newVNCThread(), down: map[uint32]vncKeyDown{}}
})

func vncSharedInput() (vncInput, error) { return vncInputShared(), nil }

func (s *vncSendInput) key(k vncKeyDown, down bool) {
	var in vncKeyInput
	in.typ = 1
	in.ki.vk, in.ki.scan, in.ki.flags = k.vk, k.scan, k.flags
	if !down {
		in.ki.flags |= 2 // KEYEVENTF_KEYUP
	}
	s.t.do(func() { pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)) })
}

func (s *vncSendInput) Key(keysym uint32, down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := 0
	if down {
		held = 1
	}
	switch keysym {
	case 0xffe3, 0xffe4:
		s.ctrl = held
	case 0xffe9, 0xffea:
		s.alt = held
	case 0xffff:
		if down && s.ctrl+s.alt == 2 { // Ctrl+Alt+Del is Windows' own: SendInput can't
			if sas := windows.NewLazySystemDLL("sas.dll").NewProc("SendSAS"); sas.Find() == nil {
				sas.Call(0)
			}
			return
		}
	}
	if !down {
		if k, ok := s.down[keysym]; ok {
			delete(s.down, keysym)
			s.key(k, false)
		}
		return
	}
	k, ok := vncVirtualKey(keysym)
	if !ok {
		r := vncKeysymRune(keysym)
		if r == 0 || r > 0xffff {
			return
		}
		// with Ctrl or Alt held a shortcut needs the key itself; typing sends the character,
		// which is right whatever keyboard layout the PC has
		if scan, _, _ := pVkKeyScan.Call(uintptr(r)); (s.ctrl != 0 || s.alt != 0) && uint16(scan) != 0xffff {
			sc, _, _ := pMapVirtualKey.Call(scan&0xff, 0)
			k = vncKeyDown{vk: uint16(scan & 0xff), scan: uint16(sc)}
		} else {
			k = vncKeyDown{scan: uint16(r), flags: 4} // KEYEVENTF_UNICODE
		}
	}
	s.down[keysym] = k
	s.key(k, true)
}

func (s *vncSendInput) mouse(x, y int32, data, flags uint32) {
	var in vncMouseInput
	in.mi.dx, in.mi.dy, in.mi.data, in.mi.flags = x, y, data, flags
	s.t.do(func() { pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)) })
}

func (s *vncSendInput) Pointer(x, y int, buttons uint8, w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w < 2 || h < 2 {
		return
	}
	// MOVE | ABSOLUTE | VIRTUALDESK
	s.mouse(int32(x*65535/(w-1)), int32(y*65535/(h-1)), 0, 0x0001|0x8000|0x4000)
	for _, b := range []struct {
		bit      uint8
		down, up uint32
	}{{1, 0x0002, 0x0004}, {2, 0x0020, 0x0040}, {4, 0x0008, 0x0010}} {
		if (buttons^s.buttons)&b.bit == 0 {
			continue
		}
		f := b.up
		if buttons&b.bit != 0 {
			f = b.down
		}
		s.mouse(0, 0, 0, f)
	}
	for _, b := range []struct {
		bit   uint8
		delta int32
		flags uint32
	}{{8, 120, 0x0800}, {16, -120, 0x0800}, {32, -120, 0x1000}, {64, 120, 0x1000}} {
		if buttons&b.bit != 0 && s.buttons&b.bit == 0 {
			s.mouse(0, 0, uint32(b.delta), b.flags)
		}
	}
	s.buttons = buttons
}
