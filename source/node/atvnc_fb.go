package main

// Action Tunnel VNC (after 1.0.3): the device's own VNC server, built into the service, so a
// Raspberry Pi or Linux PC needs nothing installed or set up before its screen can be seen.
//
//   capturer (atvnc_wl_linux.go: Wayland screencopy, atvnc_kms_linux.go: KMS scanout)
//        │ only the parts that changed
//        ▼
//   vncFB: one copy of the screen, shared by every viewer
//        │ each viewer marks the changed 64-pixel tiles it has not been sent yet
//        ▼
//   vncClient (atvnc_rfb.go): RFB 3.3-3.8, Tight / ZRLE / Raw, at Smooth (30) or Eco (10) fps
//
// The CPU cost follows what changes on the screen, not the screen size: the compositor says
// which areas changed (Wayland), or the scanout buffer is read in place (KMS, a zero-copy
// mapping) and compared tile by tile; nothing runs at all while nobody is watching. Viewers
// reach it through Action Tunnel's tunnel (tunnel.go), already signed in, so the server
// itself asks for no password there.

import (
	"context"
	"errors"
	"image"
	"sync"
	"time"
)

const vncTile = 64

// vncFPS: the two capture rates. Smooth for working on the device, Eco to keep it cool.
func vncFPS(mode string) int {
	if mode == "eco" {
		return 10
	}
	return 30
}

// vncCapturer is one way of seeing the screen.
type vncCapturer interface {
	Name() string     // shown to the viewer ("Wayland screencopy", "KMS zero-copy")
	Size() (w, h int) // the picture's size now
	// Wait blocks until the screen has (probably) changed since the last Copy.
	Wait(ctx context.Context) error
	// Copy writes what changed into dst (XRGB8888, stride w*4, at Size()) and says where.
	Copy(dst []byte) []image.Rectangle
	Close()
}

// vncFB is the screen as the viewers were last sent it, plus who is watching.
type vncFB struct {
	mu      sync.RWMutex
	w, h    int
	pix     []byte // XRGB8888 little-endian: B, G, R, X
	capName string

	cmu     sync.Mutex
	clients map[*vncClient]struct{}
	wake    chan struct{}
	running bool
	open    func() (vncCapturer, error)
	cp      vncCapturer // the running capture
	err     error       // why the last capture stopped (shown to the next viewer)
}

func newVNCFB(open func() (vncCapturer, error)) *vncFB {
	return &vncFB{clients: map[*vncClient]struct{}{}, wake: make(chan struct{}, 1), open: open}
}

// attach starts the capture with the first viewer and returns the screen's size.
func (f *vncFB) attach(c *vncClient) error {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	if !f.running {
		cp, err := f.open()
		if err != nil {
			return err
		}
		w, h := cp.Size()
		if w <= 0 || h <= 0 {
			cp.Close()
			return errors.New("the screen has no size yet")
		}
		f.mu.Lock()
		f.resizeLocked(w, h)
		f.capName = cp.Name()
		f.mu.Unlock()
		// the first picture is taken now, so the viewer starts with the real screen
		f.mu.Lock()
		cp.Copy(f.pix)
		f.mu.Unlock()
		f.running, f.cp = true, cp
		go f.loop(cp)
	}
	f.clients[c] = struct{}{}
	return nil
}

func (f *vncFB) detach(c *vncClient) {
	f.cmu.Lock()
	delete(f.clients, c)
	f.cmu.Unlock()
	f.kick()
}

func (f *vncFB) kick() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *vncFB) resizeLocked(w, h int) {
	if w == f.w && h == f.h && f.pix != nil {
		return
	}
	f.w, f.h = w, h
	f.pix = make([]byte, w*h*4)
}

// interval: the fastest rate any viewer asked for; 0 = nobody is waiting for a picture.
func (f *vncFB) interval() (time.Duration, int) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	fps, n := 0, len(f.clients)
	for c := range f.clients {
		if c.wantsFrame() {
			fps = max(fps, vncFPS(c.mode))
		}
	}
	if fps == 0 {
		return 0, n
	}
	return time.Second / time.Duration(fps), n
}

func (f *vncFB) loop(cp vncCapturer) {
	defer cp.Close()
	var last time.Time
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		iv, n := f.interval()
		if n == 0 {
			f.cmu.Lock()
			if len(f.clients) == 0 { // nobody watches: stop capturing altogether
				f.running = false
				f.cmu.Unlock()
				return
			}
			f.cmu.Unlock()
			continue
		}
		if iv == 0 { // viewers connected, none waiting for a picture
			select {
			case <-f.wake:
			case <-time.After(time.Second):
			}
			continue
		}
		if d := iv - time.Since(last); d > 0 {
			time.Sleep(d)
		}
		wctx, wcancel := context.WithTimeout(ctx, 2*time.Second)
		err := cp.Wait(wctx)
		wcancel()
		if errors.Is(err, context.DeadlineExceeded) {
			continue // nothing changed for 2 s: look again who is watching
		}
		if err != nil {
			logf("VNC: capture stopped: %v", err)
			f.stop(err)
			return
		}
		last = time.Now()
		w, h := cp.Size()
		f.mu.Lock()
		resized := w != f.w || h != f.h
		if resized {
			f.resizeLocked(w, h)
		}
		rs := cp.Copy(f.pix)
		f.mu.Unlock()
		if resized {
			rs = []image.Rectangle{image.Rect(0, 0, w, h)}
		}
		if len(rs) == 0 {
			continue
		}
		f.cmu.Lock()
		for c := range f.clients {
			c.damage(rs, resized)
		}
		f.cmu.Unlock()
	}
}

// stop ends every viewer's session (the screen went away: signed out, compositor restarted).
func (f *vncFB) stop(err error) {
	f.cmu.Lock()
	f.running = false
	f.err = err
	cs := make([]*vncClient, 0, len(f.clients))
	for c := range f.clients {
		cs = append(cs, c)
	}
	f.clients = map[*vncClient]struct{}{}
	f.cmu.Unlock()
	for _, c := range cs {
		c.conn.Close()
	}
}

func (f *vncFB) viewers() int {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	return len(f.clients)
}

// ---------- changed tiles, per viewer ----------

type vncDirty struct {
	tw, th int
	t      []bool
	any    bool
}

func (d *vncDirty) reset(w, h int) {
	d.tw, d.th = (w+vncTile-1)/vncTile, (h+vncTile-1)/vncTile
	d.t = make([]bool, d.tw*d.th)
	d.any = false
}

func (d *vncDirty) mark(r image.Rectangle) {
	if r.Empty() {
		return
	}
	x0, y0 := max(r.Min.X/vncTile, 0), max(r.Min.Y/vncTile, 0)
	x1, y1 := min((r.Max.X-1)/vncTile, d.tw-1), min((r.Max.Y-1)/vncTile, d.th-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			d.t[y*d.tw+x] = true
			d.any = true
		}
	}
}

func (d *vncDirty) all() {
	for i := range d.t {
		d.t[i] = true
	}
	d.any = len(d.t) > 0
}

// take turns the marked tiles into few rectangles (runs along a row, joined downwards
// while they line up) and clears them. Rectangles stay at most 1024 pixels wide and
// 64K pixels big, which every Tight decoder takes.
func (d *vncDirty) take(w, h int) []image.Rectangle {
	if !d.any {
		return nil
	}
	type run struct{ x0, x1, y0, y1 int }
	var open, out []run
	for y := 0; y < d.th; y++ {
		var row []run
		for x := 0; x < d.tw; {
			if !d.t[y*d.tw+x] {
				x++
				continue
			}
			s := x
			for x < d.tw && d.t[y*d.tw+x] && x-s < 1024/vncTile {
				d.t[y*d.tw+x] = false
				x++
			}
			row = append(row, run{s, x, y, y + 1})
		}
		// join with a run of the row above that has the same columns
		var next []run
		for _, r := range row {
			joined := false
			for i, o := range open {
				if o.x0 == r.x0 && o.x1 == r.x1 && o.y1 == y && (o.x1-o.x0)*(o.y1-o.y0+1) <= 16 {
					open[i].y1 = y + 1
					next = append(next, open[i])
					open[i].x0 = -1
					joined = true
					break
				}
			}
			if !joined {
				next = append(next, r)
			}
		}
		for _, o := range open {
			if o.x0 >= 0 {
				out = append(out, o)
			}
		}
		open = next
	}
	out = append(out, open...)
	d.any = false
	rs := make([]image.Rectangle, 0, len(out))
	for _, r := range out {
		rs = append(rs, image.Rect(r.x0*vncTile, r.y0*vncTile, min(r.x1*vncTile, w), min(r.y1*vncTile, h)))
	}
	return rs
}
