//go:build linux

package main

// Action Tunnel VNC on Wayland (Raspberry Pi OS since Bookworm: labwc, before that wayfire):
// a small Wayland client of its own, speaking wlr-screencopy (v2+), the protocol wayvnc and
// grim use. The compositor copies the screen into shared memory with its GPU and says which
// areas changed (copy_with_damage), and only waits for a change when nothing has: an idle
// desktop costs nothing, and only changed areas are touched by the CPU afterwards.
//
// The service runs as root and joins the signed-in person's session through its socket in
// /run/user/<uid>/ (the login screen's own session when nobody is signed in).

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type wlMsg struct {
	obj, op uint32
	data    []byte
}

type wlConn struct {
	c      *net.UnixConn
	nextID uint32
	mu     sync.Mutex
	buf    []byte
	// keepFDs: received descriptors wait in fds (the clipboard) instead of being closed
	keepFDs bool
	fds     []int
}

// takeFD: the oldest descriptor received, or -1.
func (w *wlConn) takeFD() int {
	if len(w.fds) == 0 {
		return -1
	}
	fd := w.fds[0]
	w.fds = w.fds[1:]
	return fd
}

func (w *wlConn) closeFDs() {
	for fd := w.takeFD(); fd >= 0; fd = w.takeFD() {
		unix.Close(fd)
	}
}

func wlDial(path string) (*wlConn, error) {
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	return &wlConn{c: c, nextID: 2}, nil
}

func (w *wlConn) newID() uint32 { id := w.nextID; w.nextID++; return id }

// wlArgs builds a request's arguments: uint32/int32 values and strings.
type wlArgs struct{ b []byte }

func (a *wlArgs) u(v uint32) *wlArgs { a.b = binary.LittleEndian.AppendUint32(a.b, v); return a }
func (a *wlArgs) i(v int32) *wlArgs  { return a.u(uint32(v)) }
func (a *wlArgs) s(v string) *wlArgs {
	a.u(uint32(len(v) + 1))
	a.b = append(a.b, v...)
	a.b = append(a.b, 0)
	for len(a.b)%4 != 0 {
		a.b = append(a.b, 0)
	}
	return a
}

func (w *wlConn) send(obj, op uint32, a *wlArgs, fd int) error {
	var body []byte
	if a != nil {
		body = a.b
	}
	m := make([]byte, 8, 8+len(body))
	binary.LittleEndian.PutUint32(m, obj)
	binary.LittleEndian.PutUint32(m[4:], uint32(8+len(body))<<16|op)
	m = append(m, body...)
	var oob []byte
	if fd >= 0 {
		oob = unix.UnixRights(fd)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _, err := w.c.WriteMsgUnix(m, oob, nil)
	return err
}

func (w *wlConn) read(deadline time.Time) (wlMsg, error) {
	for {
		if len(w.buf) >= 8 {
			size := int(binary.LittleEndian.Uint32(w.buf[4:]) >> 16)
			if size < 8 {
				return wlMsg{}, errors.New("wayland: bad message")
			}
			if len(w.buf) >= size {
				m := wlMsg{obj: binary.LittleEndian.Uint32(w.buf), op: binary.LittleEndian.Uint32(w.buf[4:]) & 0xffff,
					data: append([]byte(nil), w.buf[8:size]...)}
				w.buf = w.buf[size:]
				return m, nil
			}
		}
		w.c.SetReadDeadline(deadline)
		b := make([]byte, 4096)
		oob := make([]byte, 256)
		n, oobn, _, _, err := w.c.ReadMsgUnix(b, oob)
		if oobn > 0 { // file descriptors this client has no use for (keymaps): close them
			if cms, e := unix.ParseSocketControlMessage(oob[:oobn]); e == nil {
				for _, cm := range cms {
					if fds, e := unix.ParseUnixRights(&cm); e == nil {
						for _, fd := range fds {
							if w.keepFDs {
								w.fds = append(w.fds, fd)
							} else {
								unix.Close(fd)
							}
						}
					}
				}
			}
		}
		if n > 0 {
			w.buf = append(w.buf, b[:n]...)
			continue
		}
		if err != nil {
			return wlMsg{}, err
		}
	}
}

func wlU(d []byte, i int) uint32 {
	if len(d) < i*4+4 {
		return 0
	}
	return binary.LittleEndian.Uint32(d[i*4:])
}

func wlStr(d []byte, off int) (string, int) {
	if len(d) < off+4 {
		return "", off
	}
	n := int(binary.LittleEndian.Uint32(d[off:]))
	end := off + 4 + n
	if end > len(d) || n == 0 {
		return "", off + 4
	}
	s := string(d[off+4 : end-1])
	return s, off + 4 + (n+3)&^3
}

// ---------- the capturer ----------

const (
	wlFmtARGB = 0
	wlFmtXRGB = 1
	wlFmtABGR = 0x34324241 // 'AB24'
	wlFmtXBGR = 0x34324258 // 'XB24'
)

type wlCapture struct {
	w        *wlConn
	sock     string
	shm      uint32
	mgr      uint32
	mgrVer   uint32
	output   uint32
	outName  string
	fw, fh   int
	stride   int
	format   uint32
	memfd    int
	mem      []byte
	pool     uint32
	buffer   uint32
	yInvert  bool
	damage   []image.Rectangle
	frame    uint32
	pending  bool // a copy is under way
	gotFrame bool
	cursor   int32 // 1: the pointer is drawn into the picture (the WebRTC screen for a phone)
}

// wlSockets: the Wayland sockets of desktop sessions, people's own (uid >= 1000) before the
// login screen's.
func wlSockets() []string {
	ms, _ := filepath.Glob("/run/user/*/wayland-[0-9]*")
	var out []string
	for _, m := range ms {
		if strings.HasSuffix(m, ".lock") {
			continue
		}
		if fi, err := os.Stat(m); err == nil && fi.Mode()&os.ModeSocket != 0 {
			out = append(out, m)
		}
	}
	uid := func(p string) int { n, _ := strconv.Atoi(filepath.Base(filepath.Dir(p))); return n }
	sort.SliceStable(out, func(i, j int) bool {
		a, b := uid(out[i]) >= 1000, uid(out[j]) >= 1000
		if a != b {
			return a
		}
		return out[i] < out[j]
	})
	return out
}

func openWaylandCapture() (vncCapturer, error) {
	socks := wlSockets()
	if len(socks) == 0 {
		return nil, errors.New("no Wayland desktop session")
	}
	var last error
	for _, s := range socks {
		c, err := wlOpen(s)
		if err == nil {
			return c, nil
		}
		last = fmt.Errorf("%s: %v", s, err)
	}
	return nil, last
}

func wlOpen(sock string) (*wlCapture, error) {
	w, err := wlDial(sock)
	if err != nil {
		return nil, err
	}
	c := &wlCapture{w: w, sock: sock, memfd: -1}
	reg := w.newID()
	w.send(1, 1, (&wlArgs{}).u(reg), -1) // wl_display.get_registry
	cb := w.newID()
	w.send(1, 0, (&wlArgs{}).u(cb), -1) // wl_display.sync: the globals arrive before its done
	type global struct {
		name, ver uint32
		iface     string
	}
	var globals []global
	dl := time.Now().Add(3 * time.Second)
	for done := false; !done; {
		m, err := w.read(dl)
		if err != nil {
			w.c.Close()
			return nil, err
		}
		switch {
		case m.obj == reg && m.op == 0:
			iface, off := wlStr(m.data, 4)
			globals = append(globals, global{name: wlU(m.data, 0), iface: iface, ver: binary.LittleEndian.Uint32(m.data[off:])})
		case m.obj == cb:
			done = true
		case m.obj == 1 && m.op == 0:
			w.c.Close()
			return nil, wlError(m)
		}
	}
	bind := func(g global, ver uint32) uint32 {
		id := w.newID()
		w.send(reg, 0, (&wlArgs{}).u(g.name).s(g.iface).u(min(g.ver, ver)).u(id), -1)
		return id
	}
	for _, g := range globals {
		switch g.iface {
		case "wl_shm":
			c.shm = bind(g, 1)
		case "zwlr_screencopy_manager_v1":
			c.mgr, c.mgrVer = bind(g, 3), min(g.ver, 3)
		case "wl_output":
			if c.output == 0 {
				c.output = bind(g, 2)
			}
		}
	}
	if c.mgr == 0 {
		w.c.Close()
		return nil, errors.New("the desktop does not offer screen capture (wlr-screencopy); Raspberry Pi OS's labwc and wayfire do")
	}
	if c.shm == 0 || c.output == 0 {
		w.c.Close()
		return nil, errors.New("the desktop has no screen yet")
	}
	// the first frame tells the size and format
	if err := c.request(); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.pump(time.Now().Add(3*time.Second), true); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func wlError(m wlMsg) error {
	msg, _ := wlStr(m.data, 8)
	return fmt.Errorf("wayland error %d: %s", wlU(m.data, 1), msg)
}

func (c *wlCapture) Name() string {
	return "Wayland screencopy"
}

func (c *wlCapture) Size() (int, int) { return c.fw, c.fh }

// request asks for the next frame; with a buffer already made, the copy waits for damage.
func (c *wlCapture) request() error {
	f := c.w.newID()
	c.frame = f
	c.pending = true
	return c.w.send(c.mgr, 0, (&wlArgs{}).u(f).i(c.cursor).u(c.output), -1) // capture_output
}

// pump reads events until the frame is ready (or, with sizeOnly, until its size is known).
func (c *wlCapture) pump(dl time.Time, sizeOnly bool) error {
	frame := c.frame
	for {
		m, err := c.w.read(dl)
		if err != nil {
			return err
		}
		if m.obj == 1 && m.op == 0 {
			return wlError(m)
		}
		if m.obj != frame {
			continue // output geometry, shm formats, delete_id ...
		}
		switch m.op {
		case 0: // buffer(format, width, height, stride)
			format, w, h, st := wlU(m.data, 0), int(wlU(m.data, 1)), int(wlU(m.data, 2)), int(wlU(m.data, 3))
			if format != wlFmtARGB && format != wlFmtXRGB && format != wlFmtABGR && format != wlFmtXBGR {
				continue // another shm format may follow
			}
			if err := c.ensureBuffer(format, w, h, st); err != nil {
				return err
			}
			if c.mgrVer < 3 {
				if sizeOnly {
					c.w.send(frame, 1, nil, -1) // destroy: the real request comes with the first Wait
					c.pending = false
					return nil
				}
				c.copy(frame)
			}
		case 6: // buffer_done (v3): all buffer types told
			if c.buffer == 0 {
				return errors.New("the desktop offers no screen format this server reads")
			}
			if sizeOnly {
				c.w.send(frame, 1, nil, -1)
				c.pending = false
				return nil
			}
			c.copy(frame)
		case 1: // flags
			c.yInvert = wlU(m.data, 0)&1 != 0
		case 4: // damage(x, y, w, h)
			x, y, w, h := int(wlU(m.data, 0)), int(wlU(m.data, 1)), int(wlU(m.data, 2)), int(wlU(m.data, 3))
			c.damage = append(c.damage, image.Rect(x, y, x+w, y+h))
		case 2: // ready
			c.w.send(frame, 1, nil, -1)
			c.pending = false
			if !c.gotFrame || c.mgrVer < 2 {
				c.damage = []image.Rectangle{image.Rect(0, 0, c.fw, c.fh)}
			}
			c.gotFrame = true
			return nil
		case 3: // failed
			c.w.send(frame, 1, nil, -1)
			c.pending = false
			return errors.New("the desktop refused to copy the screen")
		}
	}
}

func (c *wlCapture) copy(frame uint32) {
	if c.mgrVer >= 2 && c.gotFrame {
		c.w.send(frame, 2, (&wlArgs{}).u(c.buffer), -1) // copy_with_damage: waits for a change
		return
	}
	c.w.send(frame, 0, (&wlArgs{}).u(c.buffer), -1)
}

func (c *wlCapture) ensureBuffer(format uint32, w, h, stride int) error {
	if c.buffer != 0 && w == c.fw && h == c.fh && stride == c.stride && format == c.format {
		return nil
	}
	c.freeBuffer()
	size := stride * h
	fd, err := unix.MemfdCreate("actiontunnel-vnc", unix.MFD_CLOEXEC)
	if err != nil {
		return err
	}
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		unix.Close(fd)
		return err
	}
	mem, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		unix.Close(fd)
		return err
	}
	c.memfd, c.mem = fd, mem
	c.pool = c.w.newID()
	c.w.send(c.shm, 0, (&wlArgs{}).u(c.pool).i(int32(size)), fd) // create_pool(id, fd, size)
	c.buffer = c.w.newID()
	c.w.send(c.pool, 0, (&wlArgs{}).u(c.buffer).i(0).i(int32(w)).i(int32(h)).i(int32(stride)).u(format), -1)
	c.fw, c.fh, c.stride, c.format = w, h, stride, format
	c.gotFrame = false
	return nil
}

func (c *wlCapture) freeBuffer() {
	if c.buffer != 0 {
		c.w.send(c.buffer, 0, nil, -1)
		c.buffer = 0
	}
	if c.pool != 0 {
		c.w.send(c.pool, 1, nil, -1)
		c.pool = 0
	}
	if c.mem != nil {
		unix.Munmap(c.mem)
		c.mem = nil
	}
	if c.memfd >= 0 {
		unix.Close(c.memfd)
		c.memfd = -1
	}
}

func (c *wlCapture) Wait(ctx context.Context) error {
	if !c.pending {
		c.damage = c.damage[:0]
		if err := c.request(); err != nil {
			return err
		}
	}
	dl, ok := ctx.Deadline()
	if !ok {
		dl = time.Now().Add(time.Hour)
	}
	err := c.pump(dl, false)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return context.DeadlineExceeded // still waiting for a change: the copy stays requested
	}
	return err
}

func (c *wlCapture) Copy(dst []byte) []image.Rectangle {
	if c.mem == nil || len(dst) < c.fw*c.fh*4 {
		return nil
	}
	if !c.gotFrame && len(c.damage) == 0 { // the very first picture (attach): take one now
		if c.request() != nil || c.pump(time.Now().Add(3*time.Second), false) != nil {
			return nil
		}
	}
	bgr := c.format == wlFmtABGR || c.format == wlFmtXBGR
	var out []image.Rectangle
	full := image.Rect(0, 0, c.fw, c.fh)
	for _, r := range c.damage {
		if c.yInvert {
			r = image.Rect(r.Min.X, c.fh-r.Max.Y, r.Max.X, c.fh-r.Min.Y)
		}
		r = r.Intersect(full)
		if r.Empty() {
			continue
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			sy := y
			if c.yInvert {
				sy = c.fh - 1 - y
			}
			so, do := sy*c.stride+r.Min.X*4, y*c.fw*4+r.Min.X*4
			n := r.Dx() * 4
			if !bgr {
				copy(dst[do:do+n], c.mem[so:so+n])
				continue
			}
			for i := 0; i < n; i += 4 { // R G B X in memory: swap to B G R X
				dst[do+i], dst[do+i+1], dst[do+i+2], dst[do+i+3] = c.mem[so+i+2], c.mem[so+i+1], c.mem[so+i], 0
			}
		}
		out = append(out, r)
	}
	c.damage = c.damage[:0]
	return out
}

func (c *wlCapture) Close() {
	c.freeBuffer()
	c.w.c.Close()
}
