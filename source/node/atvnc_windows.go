//go:build windows

package main

// Action Tunnel VNC on Windows: the screen is taken with Desktop Duplication
// (atvnc_dxgi_windows.go), or copied with GDI where that can't be used (every monitor, as one
// picture either way), and compared tile by tile; keys and the mouse go in with SendInput. Both follow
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

const vncPickScreens = true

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
	pDeskInfo      = vncUser32.NewProc("GetUserObjectInformationW")
	pEnumMonitors  = vncUser32.NewProc("EnumDisplayMonitors")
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
	name string // the desktop the thread is on
	// onSwitch releases what belongs to the desktop being left
	onSwitch func()
}

func newVNCThread() *vncThread {
	t := &vncThread{f: make(chan func())}
	go t.run(nil)
	return t
}

func (t *vncThread) run(first func()) {
	runtime.LockOSThread() // never unlocked: the thread ends with the goroutine
	var desk uintptr
	defer func() {
		if desk != 0 {
			pCloseDesk.Call(desk)
		}
	}()
	one := func(f func()) (stay bool) {
		d, _, _ := pOpenInputDesk.Call(0, 0, 0x10000000 /* GENERIC_ALL */)
		if d == 0 {
			f()
			return true
		}
		var buf [64]uint16
		var n uint32
		pDeskInfo.Call(d, 2 /* UOI_NAME */, uintptr(unsafe.Pointer(&buf)), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n)))
		name := windows.UTF16ToString(buf[:])
		if name == t.name && desk != 0 {
			pCloseDesk.Call(d)
			f()
			return true
		}
		if t.onSwitch != nil {
			t.onSwitch()
		}
		if ok, _, _ := pSetThreadDesk.Call(d); ok == 0 {
			pCloseDesk.Call(d)
			// a thread that has made windows (Direct3D can) stays where it is: take a new one
			if desk != 0 {
				go t.run(f)
				return false
			}
		} else {
			if desk != 0 {
				pCloseDesk.Call(desk)
			}
			desk, t.name = d, name
		}
		f()
		return true
	}
	if first != nil && !one(first) {
		return
	}
	for f := range t.f {
		if !one(f) {
			return
		}
	}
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

	dx      *vncDXGI  // Desktop Duplication, while it works
	pic     []byte    // the picture it keeps up to date
	dxRetry time.Time // when to try it again
	using   string

	mu    sync.Mutex // guards what follows: viewers ask from other goroutines
	want  int        // the monitor to show, -1 all
	count int
	view  image.Rectangle // the picture within the desktop
	all   image.Rectangle
	shown int
}

func vncOpenCapture() (vncCapturer, error) {
	vncDPIAware()
	g := &vncGDI{t: newVNCThread(), want: -1, shown: -1}
	g.t.onSwitch = g.dropDXGI
	var err error
	g.t.do(func() { err = g.grab() })
	if err != nil {
		g.Close()
		return nil, err
	}
	return g, nil
}

func (g *vncGDI) dropDXGI() {
	g.dx.close()
	g.dx = nil
}

func (g *vncGDI) free() {
	g.dropDXGI()
	if g.mem != 0 {
		pDeleteDC.Call(g.mem)
	}
	if g.bmp != 0 {
		pDeleteObject.Call(g.bmp)
	}
	g.mem, g.bmp, g.bits = 0, 0, nil
}

// grab takes the screen and adds what differs from the last time to pending.
func (g *vncGDI) grab() error {
	x, y, w, h := vncScreenRect()
	if w <= 0 || h <= 0 {
		return errors.New("the screen has no size")
	}
	// one monitor when a viewer asked for it: the others are not copied at all
	at := image.Rect(x, y, x+w, y+h)
	mons := vncMonitors()
	g.mu.Lock()
	shown := g.want
	if shown < 0 || shown >= len(mons) {
		shown = -1
	}
	whole := at
	if shown >= 0 {
		at = mons[shown]
	}
	moved := shown != g.shown || at.Sub(whole.Min) != g.view
	g.count, g.shown, g.view, g.all = len(mons), shown, at.Sub(whole.Min), whole
	g.mu.Unlock()
	x, y, w, h = at.Min.X, at.Min.Y, at.Dx(), at.Dy()
	if w != g.w || h != g.h || moved {
		g.dropDXGI()
		g.w, g.h, g.prev, g.pic, g.full = w, h, make([]byte, w*h*4), make([]byte, w*h*4), true
		g.pending = nil
		g.free()
	}
	if g.dx != nil {
		changed, err := g.dx.update(g.pic, at)
		if err == nil {
			if changed {
				g.compare(g.pic)
			}
			return nil
		}
		logf("VNC: Desktop Duplication stopped: %v", err)
		g.dropDXGI() // a changed screen mode or desktop: made again below
	}
	// duplicate first, then take the whole screen once: nothing that changes in between is lost
	var next *vncDXGI
	if time.Now().After(g.dxRetry) {
		var err error
		only := image.Rectangle{}
		if shown >= 0 {
			only = at
		}
		if next, err = openVNCDXGI(only); err != nil {
			g.dxRetry = time.Now().Add(3 * time.Second)
			if g.using != "gdi" {
				logf("VNC: copying the screen with GDI: %v", err)
				g.using = "gdi"
			}
		}
	}
	if err := g.blit(x, y, w, h); err != nil {
		next.close()
		return err
	}
	if next != nil {
		g.dx, g.using = next, "dxgi"
		copy(g.pic, g.bits)
	}
	g.compare(g.bits)
	return nil
}

func (g *vncGDI) compare(cur []byte) {
	if g.full {
		copy(g.prev, cur)
		g.pending, g.full = []image.Rectangle{image.Rect(0, 0, g.w, g.h)}, false
		return
	}
	g.pending = append(g.pending, vncDiff(g.prev, cur, g.w, g.h)...)
}

// blit copies the whole screen into the DIB with GDI.
func (g *vncGDI) blit(x, y, w, h int) error {
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return errors.New("can't open the screen")
	}
	defer pReleaseDC.Call(0, screen)
	if g.mem == 0 {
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
	}
	if ok, _, err := pBitBlt.Call(g.mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), 0x00CC0020 /* SRCCOPY */); ok == 0 {
		return errors.New("can't copy the screen: " + err.Error())
	}
	return nil
}

func (g *vncGDI) Screens() (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.want >= 0 && g.want < g.count {
		return g.count, g.want
	}
	return g.count, -1
}

func (g *vncGDI) Show(i int) {
	g.mu.Lock()
	g.want = i
	g.mu.Unlock()
}

func (g *vncGDI) View() (int, int, int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.view.Min.X, g.view.Min.Y, g.all.Dx(), g.all.Dy()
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
		pause := 30 * time.Millisecond
		if g.dx != nil {
			pause = 5 * time.Millisecond // asking costs next to nothing
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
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

// ---------- the monitors ----------

var vncMons struct {
	sync.Mutex
	list []image.Rectangle
	cb   uintptr
}

// vncMonitors lists the monitors in the order the remote screen numbers them
// (EnumDisplayMonitors, as .NET's Screen.AllScreens).
func vncMonitors() []image.Rectangle {
	vncMons.Lock()
	defer vncMons.Unlock()
	if vncMons.cb == 0 {
		vncMons.cb = windows.NewCallback(func(_, _ uintptr, r *struct{ left, top, right, bottom int32 }, _ uintptr) uintptr {
			vncMons.list = append(vncMons.list, image.Rect(int(r.left), int(r.top), int(r.right), int(r.bottom)))
			return 1
		})
	}
	vncMons.list = nil
	pEnumMonitors.Call(0, 0, vncMons.cb, 0)
	return vncMons.list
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
