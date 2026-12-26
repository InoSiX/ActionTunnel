package main

// Action Tunnel VNC: one viewer's RFB session (RFC 6143), versions 3.3, 3.7 and 3.8.
// Encodings: Tight (solid fill, palette, JPEG, zlib), ZRLE, Raw; pseudo-encodings
// DesktopSize (the Pi's screen changed size), Cursor (the viewer draws the pointer itself,
// so moving it costs the Pi nothing) and the Tight JPEG quality / compression levels.

import (
	"bufio"
	"bytes"
	"crypto/des"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// vncInput is where the viewer's keys and pointer go (atvnc_input_linux.go: uinput).
type vncInput interface {
	Key(keysym uint32, down bool)
	Pointer(x, y int, buttons uint8, w, h int)
}

type vncClient struct {
	conn  net.Conn
	r     *bufio.Reader
	fb    *vncFB
	in    vncInput
	mode  string // "smooth" or "eco"
	name  string
	trust bool              // came through Action Tunnel's tunnel: no password asked
	clip  func(string) bool // puts the viewer's clipboard text on this desktop's
	// watch calls got with each new text copied on this desktop, until stop is closed
	watch   func(stop <-chan struct{}, got func(string))
	cut     *string // copied here, waiting to go to the viewer (mu)
	cutSame string  // what both ends already have, so it is not sent back (mu)

	mu       sync.Mutex
	pf       vncPixFmt
	encs     []int32
	qual     int // Tight JPEG quality 0-9, -1 = lossless only
	zlevel   int
	req      bool // the viewer asked for an update
	full     bool // ... for all of it
	dirty    vncDirty
	sizeSent [2]int
	resized  bool
	wake     chan struct{}
	cursorOK bool
	sentCur  bool
	tellScrn bool        // the viewer picked a monitor: say which there are
	enc      *vncEncoder // the writer's own
	lastSend time.Time
	bytesOut int64
	onShown  func(minor int) // the first picture went out (atvnc.go records it)
}

func newVNCClient(conn net.Conn, fb *vncFB, in vncInput, mode, name string, trust bool) *vncClient {
	if mode != "eco" {
		mode = "smooth"
	}
	return &vncClient{conn: conn, r: bufio.NewReaderSize(conn, 8192), fb: fb, in: in, mode: mode, name: name, trust: trust,
		pf: vncNativePF, qual: -1, zlevel: 6, wake: make(chan struct{}, 1)}
}

func (c *vncClient) wantsFrame() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.req
}

func (c *vncClient) damage(rs []image.Rectangle, resized bool) {
	c.mu.Lock()
	if resized {
		c.resized = true
	}
	for _, r := range rs {
		c.dirty.mark(r)
	}
	c.mu.Unlock()
	c.poke()
}

func (c *vncClient) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// copied queues text copied on this desktop for the viewer (the writer sends it).
func (c *vncClient) copied(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	c.mu.Lock()
	if text == "" || len(text) > vncClipMax || text == c.cutSame {
		c.mu.Unlock()
		return
	}
	c.cut, c.cutSame = &text, text
	c.mu.Unlock()
	c.poke()
}

// vncCutText is a ServerCutText message. The protocol says Latin-1; text that does not fit goes
// as UTF-8, which the page's viewer tells apart (views-vnc.js).
func vncCutText(text string) []byte {
	b := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xff {
			b = []byte(text)
			break
		}
		b = append(b, byte(r))
	}
	return append(binary.BigEndian.AppendUint32([]byte{3, 0, 0, 0}, uint32(len(b))), b...)
}

// serve runs the session until the viewer leaves; password is asked only when !trust.
func (c *vncClient) serve(password string) error {
	defer c.conn.Close()
	c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	minor, err := c.handshake(password)
	if err != nil {
		return err
	}
	// ClientInit: the shared flag (every Action Tunnel viewer shares the screen)
	if _, err := c.r.ReadByte(); err != nil {
		return err
	}
	if err := c.fb.attach(c); err != nil {
		return err
	}
	defer c.fb.detach(c)
	c.fb.mu.RLock()
	w, h := c.fb.w, c.fb.h
	c.fb.mu.RUnlock()
	c.mu.Lock()
	c.dirty.reset(w, h)
	c.sizeSent = [2]int{w, h}
	c.mu.Unlock()
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint16(w))
	binary.Write(&b, binary.BigEndian, uint16(h))
	b.Write(vncNativePF.bytes())
	binary.Write(&b, binary.BigEndian, uint32(len(c.name)))
	b.WriteString(c.name)
	if _, err := c.conn.Write(b.Bytes()); err != nil {
		return err
	}
	c.conn.SetDeadline(time.Time{})
	if c.onShown != nil {
		c.onShown(minor)
	}
	done := make(chan struct{})
	go c.writer(done)
	if c.watch != nil {
		go c.watch(done, c.copied)
	}
	err = c.reader()
	close(done)
	return err
}

func (c *vncClient) handshake(password string) (int, error) {
	if _, err := c.conn.Write([]byte("RFB 003.008\n")); err != nil {
		return 0, err
	}
	v := make([]byte, 12)
	if _, err := io.ReadFull(c.r, v); err != nil {
		return 0, err
	}
	var major, minor int
	if _, err := fmt.Sscanf(string(v), "RFB %03d.%03d\n", &major, &minor); err != nil || major != 3 {
		return 0, errors.New("not a VNC viewer")
	}
	if minor < 7 {
		minor = 3
	} else if minor > 8 {
		minor = 8
	}
	sec := byte(1) // None: the tunnel already signed the viewer in to Action Tunnel
	if !c.trust {
		sec = 2 // VNC password
	}
	if minor == 3 {
		binary.Write(c.conn, binary.BigEndian, uint32(sec))
	} else {
		c.conn.Write([]byte{1, sec})
		got, err := c.r.ReadByte()
		if err != nil {
			return 0, err
		}
		if got != sec {
			return 0, errors.New("the viewer chose a sign-in that was not offered")
		}
	}
	ok := true
	if sec == 2 {
		ch := make([]byte, 16)
		rand.Read(ch)
		c.conn.Write(ch)
		resp := make([]byte, 16)
		if _, err := io.ReadFull(c.r, resp); err != nil {
			return 0, err
		}
		ok = password != "" && bytes.Equal(resp, vncAuthResponse(password, ch))
	}
	if sec == 2 || minor == 8 {
		res := uint32(0)
		if !ok {
			res = 1
		}
		binary.Write(c.conn, binary.BigEndian, res)
		if !ok {
			if minor == 8 {
				msg := "Wrong VNC password"
				binary.Write(c.conn, binary.BigEndian, uint32(len(msg)))
				c.conn.Write([]byte(msg))
			}
			time.Sleep(time.Second) // slows down guessing
			return 0, errors.New("wrong VNC password")
		}
	}
	return minor, nil
}

// vncAuthResponse: classic VNC authentication, DES with the password's bits reversed in
// each byte (8 characters at most, padded with zeros).
func vncAuthResponse(password string, challenge []byte) []byte {
	key := make([]byte, 8)
	copy(key, password)
	for i, k := range key {
		var r byte
		for j := 0; j < 8; j++ {
			if k&(1<<j) != 0 {
				r |= 0x80 >> j
			}
		}
		key[i] = r
	}
	bl, _ := des.NewCipher(key)
	out := make([]byte, 16)
	bl.Encrypt(out[:8], challenge[:8])
	bl.Encrypt(out[8:], challenge[8:16])
	return out
}

func (c *vncClient) reader() error {
	buf := make([]byte, 64)
	for {
		t, err := c.r.ReadByte()
		if err != nil {
			return err
		}
		switch t {
		case 0: // SetPixelFormat
			if _, err := io.ReadFull(c.r, buf[:19]); err != nil {
				return err
			}
			pf, err := parseVNCPixFmt(buf[3:19])
			if err != nil {
				return err
			}
			c.mu.Lock()
			c.pf = pf
			c.full = true
			c.dirty.all()
			c.mu.Unlock()
		case 2: // SetEncodings
			if _, err := io.ReadFull(c.r, buf[:3]); err != nil {
				return err
			}
			n := int(binary.BigEndian.Uint16(buf[1:3]))
			encs := make([]int32, n)
			if err := binary.Read(c.r, binary.BigEndian, encs); err != nil {
				return err
			}
			c.mu.Lock()
			c.encs, c.qual, c.zlevel, c.cursorOK = encs, -1, 6, false
			for _, e := range encs {
				switch {
				case e >= -32 && e <= -23:
					c.qual = int(e + 32)
				case e >= -256 && e <= -247:
					c.zlevel = int(e + 256)
				case e == -239:
					c.cursorOK = true
				}
			}
			c.mu.Unlock()
		case 3: // FramebufferUpdateRequest
			if _, err := io.ReadFull(c.r, buf[:9]); err != nil {
				return err
			}
			c.mu.Lock()
			c.req = true
			if buf[0] == 0 {
				c.full = true
				x, y := int(binary.BigEndian.Uint16(buf[1:])), int(binary.BigEndian.Uint16(buf[3:]))
				w, h := int(binary.BigEndian.Uint16(buf[5:])), int(binary.BigEndian.Uint16(buf[7:]))
				c.dirty.mark(image.Rect(x, y, x+w, y+h))
			}
			c.mu.Unlock()
			c.poke()
			c.fb.kick()
		case 4: // KeyEvent
			if _, err := io.ReadFull(c.r, buf[:7]); err != nil {
				return err
			}
			if c.in != nil {
				c.in.Key(binary.BigEndian.Uint32(buf[3:7]), buf[0] != 0)
			}
		case 5: // PointerEvent
			if _, err := io.ReadFull(c.r, buf[:5]); err != nil {
				return err
			}
			if c.in != nil {
				x, y, w, h := c.fb.pointer(int(binary.BigEndian.Uint16(buf[1:])), int(binary.BigEndian.Uint16(buf[3:])))
				c.in.Pointer(x, y, buf[0], w, h)
			}
		case vncMsgScreen:
			i, err := c.r.ReadByte()
			if err != nil {
				return err
			}
			if s := c.fb.screenCapturer(); s != nil {
				s.Show(int(int8(i)))
				c.mu.Lock()
				c.tellScrn = true
				c.mu.Unlock()
				c.poke()
				c.fb.kick()
			}
		case 6: // ClientCutText: the viewer's clipboard goes on this desktop's
			if _, err := io.ReadFull(c.r, buf[:7]); err != nil {
				return err
			}
			n := int64(binary.BigEndian.Uint32(buf[3:7]) &^ 0x80000000) // extended clipboard sets the top bit
			if n > 10<<20 {
				return errors.New("clipboard text too long")
			}
			var text []byte
			if n <= vncClipMax && buf[3]&0x80 == 0 {
				text = make([]byte, n)
				if _, err := io.ReadFull(c.r, text); err != nil {
					return err
				}
			} else if _, err := io.CopyN(io.Discard, c.r, n); err != nil {
				return err
			}
			// set before the next message is read, so that a Ctrl+V sent after it finds the text
			if len(text) > 0 && c.clip != nil {
				t := vncClipText(text)
				c.mu.Lock()
				c.cutSame = strings.ReplaceAll(t, "\r\n", "\n")
				c.mu.Unlock()
				c.clip(t)
			}
		default:
			return fmt.Errorf("unknown VNC message %d", t)
		}
	}
}

// pick: the first encoding in the viewer's list that this server has.
func (c *vncClient) pick() int32 {
	for _, e := range c.encs {
		switch e {
		case 7:
			if c.pf.tpixel() {
				return 7
			}
		case 16, 0:
			return e
		}
	}
	return 0
}

func (c *vncClient) has(enc int32) bool {
	for _, e := range c.encs {
		if e == enc {
			return true
		}
	}
	return false
}

func (c *vncClient) writer(done chan struct{}) {
	tick := time.NewTimer(time.Hour)
	defer tick.Stop()
	c.enc = newVNCEncoder(c.pf)
	for {
		select {
		case <-done:
			return
		case <-c.wake:
		case <-tick.C:
		}
		c.mu.Lock()
		cut := c.cut
		c.cut = nil
		c.mu.Unlock()
		if cut != nil {
			c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if _, err := c.conn.Write(vncCutText(*cut)); err != nil {
				c.conn.Close()
				return
			}
		}
		c.fb.mu.RLock()
		w, h := c.fb.w, c.fb.h
		c.fb.mu.RUnlock()
		c.mu.Lock()
		if !c.req || (!c.dirty.any && !c.resized && !c.tellScrn) {
			c.mu.Unlock()
			continue
		}
		iv := time.Second / time.Duration(vncFPS(c.mode))
		if d := iv - time.Since(c.lastSend); d > 0 && !c.full {
			c.mu.Unlock()
			tick.Reset(d)
			continue
		}
		sendSize := false
		if c.resized || w != c.sizeSent[0] || h != c.sizeSent[1] {
			c.resized = false
			if w != c.sizeSent[0] || h != c.sizeSent[1] {
				if !c.has(-223) {
					c.mu.Unlock()
					c.conn.Close() // this viewer can't follow a new screen size: it reconnects
					return
				}
				sendSize = true
			}
			c.sizeSent = [2]int{w, h}
			c.dirty.reset(w, h)
			c.dirty.all()
		}
		rs := c.dirty.take(w, h)
		c.req, c.full = false, false
		// the zlib streams go on across pixel format changes (RFC 6143 7.7.6)
		c.enc.pf, c.enc.qual, c.enc.zlevel = c.pf, c.qual, c.zlevel
		enc := c.pick()
		cursor := c.cursorOK && !c.sentCur
		tell := c.tellScrn && c.has(-307)
		c.tellScrn = false
		c.sentCur = c.sentCur || cursor
		c.lastSend = time.Now()
		c.mu.Unlock()

		c.fb.mu.RLock()
		if c.fb.w != w || c.fb.h != h { // resized meanwhile: the next round sends it
			c.fb.mu.RUnlock()
			c.mu.Lock()
			c.req, c.resized = true, true
			c.mu.Unlock()
			c.poke()
			continue
		}
		msg, err := c.update(rs, w, h, enc, sendSize, cursor)
		c.fb.mu.RUnlock()
		if err == nil && tell {
			if s := c.fb.screenCapturer(); s != nil {
				var b bytes.Buffer
				count, shown := s.Screens()
				vncScreenName(&b, count, shown)
				binary.BigEndian.PutUint16(msg[2:], binary.BigEndian.Uint16(msg[2:])+1)
				msg = append(msg, b.Bytes()...)
			}
		}
		if err != nil {
			logf("VNC: %v", err)
			c.conn.Close()
			return
		}
		c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := c.conn.Write(msg); err != nil {
			c.conn.Close()
			return
		}
		c.bytesOut += int64(len(msg))
	}
}

// update builds one FramebufferUpdate (c.fb.mu held for reading).
func (c *vncClient) update(rs []image.Rectangle, w, h int, enc int32, sendSize, cursor bool) ([]byte, error) {
	var body bytes.Buffer
	n := 0
	if sendSize {
		vncRectHead(&body, 0, 0, w, h, -223)
		n++
	}
	if cursor {
		vncCursor(&body, c.enc.pf)
		n++
	}
	src := vncSrc{pix: c.fb.pix, stride: c.fb.w * 4}
	for _, r := range rs {
		for _, p := range vncSplit(r, enc) {
			vncRectHead(&body, p.Min.X, p.Min.Y, p.Dx(), p.Dy(), enc)
			var err error
			switch enc {
			case 7:
				err = c.enc.tight(&body, src, p)
			case 16:
				err = c.enc.zrle(&body, src, p)
			default:
				c.enc.raw(&body, src, p)
			}
			if err != nil {
				return nil, err
			}
			n++
		}
	}
	if n > 65535 {
		return nil, errors.New("too many rectangles")
	}
	out := make([]byte, 4, 4+body.Len())
	binary.BigEndian.PutUint16(out[2:], uint16(n))
	return append(out, body.Bytes()...), nil
}

func vncRectHead(b *bytes.Buffer, x, y, w, h int, enc int32) {
	var hd [12]byte
	binary.BigEndian.PutUint16(hd[0:], uint16(x))
	binary.BigEndian.PutUint16(hd[2:], uint16(y))
	binary.BigEndian.PutUint16(hd[4:], uint16(w))
	binary.BigEndian.PutUint16(hd[6:], uint16(h))
	binary.BigEndian.PutUint32(hd[8:], uint32(enc))
	b.Write(hd[:])
}

// vncSplit keeps Tight rectangles within what decoders take (2048 wide, 64K pixels).
func vncSplit(r image.Rectangle, enc int32) []image.Rectangle {
	if enc != 7 || r.Dx()*r.Dy() <= 65536 && r.Dx() <= 2048 {
		return []image.Rectangle{r}
	}
	var out []image.Rectangle
	step := max(1, 65536/min(r.Dx(), 2048))
	for y := r.Min.Y; y < r.Max.Y; y += step {
		for x := r.Min.X; x < r.Max.X; x += 2048 {
			out = append(out, image.Rect(x, y, min(x+2048, r.Max.X), min(y+step, r.Max.Y)))
		}
	}
	return out
}

// vncCursor: a plain arrow the viewer draws itself (pseudo-encoding Cursor, -239).
var vncArrow = []string{
	"X...........",
	"XX..........",
	"XOX.........",
	"XOOX........",
	"XOOOX.......",
	"XOOOOX......",
	"XOOOOOX.....",
	"XOOOOOOX....",
	"XOOOOOOOX...",
	"XOOOOOOOOX..",
	"XOOOOOOOOOX.",
	"XOOOOOOXXXXX",
	"XOOOXOOX....",
	"XOOXXOOX....",
	"XOX..XOOX...",
	"XX...XOOX...",
	"X.....XOOX..",
	"......XOOX..",
	".......XX...",
}

func vncCursor(b *bytes.Buffer, pf vncPixFmt) {
	w, h := len(vncArrow[0]), len(vncArrow)
	vncRectHead(b, 0, 0, w, h, -239)
	for _, row := range vncArrow {
		for _, ch := range row {
			v := uint32(0)
			if ch == 'O' {
				v = 0xffffff
			}
			pf.put(b, byte(v>>16), byte(v>>8), byte(v))
		}
	}
	mw := (w + 7) / 8
	for _, row := range vncArrow {
		m := make([]byte, mw)
		for x, ch := range row {
			if ch != '.' {
				m[x/8] |= 0x80 >> (x % 8)
			}
		}
		b.Write(m)
	}
}

// vncClipMax: longer clipboard texts are not taken.
const vncClipMax = 1 << 20

// vncClipText: the protocol's clipboard text is Latin-1; the page's viewer sends UTF-8 to this
// server (views-vnc.js), which is told apart by being valid UTF-8.
func vncClipText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}
