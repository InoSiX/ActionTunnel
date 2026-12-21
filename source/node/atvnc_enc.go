package main

// Action Tunnel VNC: turning changed areas of the screen into RFB rectangles.
//
// Tight first (what TigerVNC, AVNC, Remmina and noVNC ask for): an area of one colour is
// sent as that colour alone, an area of few colours (windows, text, menus) as a palette
// and indexes, losslessly; only areas of many colours (photos, video) become JPEG, and
// only when the viewer asked for JPEG. ZRLE and Raw for the rest.

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
)

type vncPixFmt struct {
	bpp, depth       uint8
	big, tc          bool
	rmax, gmax, bmax uint16
	rs, gs, bs       uint8
}

// vncNativePF is how the screen is kept: 32 bits, little-endian, X R G B.
var vncNativePF = vncPixFmt{bpp: 32, depth: 24, tc: true, rmax: 255, gmax: 255, bmax: 255, rs: 16, gs: 8, bs: 0}

func parseVNCPixFmt(b []byte) (vncPixFmt, error) {
	pf := vncPixFmt{bpp: b[0], depth: b[1], big: b[2] != 0, tc: b[3] != 0,
		rmax: binary.BigEndian.Uint16(b[4:]), gmax: binary.BigEndian.Uint16(b[6:]), bmax: binary.BigEndian.Uint16(b[8:]),
		rs: b[10], gs: b[11], bs: b[12]}
	if !pf.tc {
		return pf, errors.New("this viewer asked for a colour map; set it to full colour")
	}
	if pf.bpp != 8 && pf.bpp != 16 && pf.bpp != 32 {
		return pf, errors.New("unsupported pixel size")
	}
	return pf, nil
}

func (pf vncPixFmt) bytes() []byte {
	b := make([]byte, 16)
	b[0], b[1] = pf.bpp, pf.depth
	if pf.big {
		b[2] = 1
	}
	if pf.tc {
		b[3] = 1
	}
	binary.BigEndian.PutUint16(b[4:], pf.rmax)
	binary.BigEndian.PutUint16(b[6:], pf.gmax)
	binary.BigEndian.PutUint16(b[8:], pf.bmax)
	b[10], b[11], b[12] = pf.rs, pf.gs, pf.bs
	return b
}

func (pf vncPixFmt) native() bool { return pf == vncNativePF }

// tpixel: Tight sends 3-byte R, G, B pixels for 32-bit full colour.
func (pf vncPixFmt) tpixel() bool {
	return pf.bpp == 32 && pf.depth == 24 && pf.tc && pf.rmax == 255 && pf.gmax == 255 && pf.bmax == 255
}

func (pf vncPixFmt) value(r, g, b byte) uint32 {
	return (uint32(r)*uint32(pf.rmax)+127)/255<<pf.rs | (uint32(g)*uint32(pf.gmax)+127)/255<<pf.gs | (uint32(b)*uint32(pf.bmax)+127)/255<<pf.bs
}

func (pf vncPixFmt) put(w *bytes.Buffer, r, g, b byte) {
	v := pf.value(r, g, b)
	switch pf.bpp {
	case 8:
		w.WriteByte(byte(v))
	case 16:
		if pf.big {
			w.Write([]byte{byte(v >> 8), byte(v)})
		} else {
			w.Write([]byte{byte(v), byte(v >> 8)})
		}
	default:
		if pf.big {
			w.Write([]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
		} else {
			w.Write([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)})
		}
	}
}

// cpixel: ZRLE's 3-byte pixel when 32-bit colour fits in three of the bytes.
func (pf vncPixFmt) cpixel() (n int, low bool) {
	if pf.bpp != 32 || !pf.tc || pf.depth > 24 {
		return int(pf.bpp / 8), false
	}
	fits := func(max uint16, sh uint8) bool { return uint32(max)<<sh < 1<<24 }
	if fits(pf.rmax, pf.rs) && fits(pf.gmax, pf.gs) && fits(pf.bmax, pf.bs) {
		return 3, true
	}
	if pf.rs >= 8 && pf.gs >= 8 && pf.bs >= 8 {
		return 3, false
	}
	return 4, false
}

func (pf vncPixFmt) putC(w *bytes.Buffer, r, g, b byte) {
	n, low := pf.cpixel()
	if n != 3 {
		pf.put(w, r, g, b)
		return
	}
	v := pf.value(r, g, b)
	switch {
	case low && !pf.big:
		w.Write([]byte{byte(v), byte(v >> 8), byte(v >> 16)})
	case low:
		w.Write([]byte{byte(v >> 16), byte(v >> 8), byte(v)})
	case !pf.big:
		w.Write([]byte{byte(v >> 8), byte(v >> 16), byte(v >> 24)})
	default:
		w.Write([]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8)})
	}
}

type vncSrc struct {
	pix    []byte
	stride int
}

func (s vncSrc) rgb(x, y int) uint32 {
	o := y*s.stride + x*4
	return uint32(s.pix[o+2])<<16 | uint32(s.pix[o+1])<<8 | uint32(s.pix[o])
}

type vncEncoder struct {
	pf     vncPixFmt
	qual   int // JPEG 0-9, -1 lossless only
	zlevel int

	zrleZ   *vncZ
	tightZ  [3]*vncZ
	scratch bytes.Buffer
	idx     []byte
	pal     vncPalette
	rgba    *image.RGBA
}

func newVNCEncoder(pf vncPixFmt) *vncEncoder { return &vncEncoder{pf: pf, qual: -1, zlevel: 6} }

// vncZ is one zlib stream that lasts as long as the connection (the viewer keeps its
// inflater): each rectangle's bytes end with a sync flush.
type vncZ struct {
	out bytes.Buffer
	w   *zlib.Writer
}

func (e *vncEncoder) stream(p **vncZ) *vncZ {
	if *p == nil {
		lv := min(max(e.zlevel, 1), 6) // above 6 costs the Pi much more for little
		z := &vncZ{}
		z.w, _ = zlib.NewWriterLevel(&z.out, lv)
		*p = z
	}
	return *p
}

func (z *vncZ) pack(b []byte) ([]byte, error) {
	z.out.Reset()
	if _, err := z.w.Write(b); err != nil {
		return nil, err
	}
	if err := z.w.Flush(); err != nil {
		return nil, err
	}
	return z.out.Bytes(), nil
}

// ---------- Raw ----------

func (e *vncEncoder) raw(b *bytes.Buffer, s vncSrc, r image.Rectangle) {
	if e.pf.native() {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			o := y*s.stride + r.Min.X*4
			b.Write(s.pix[o : o+r.Dx()*4])
		}
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			o := y*s.stride + x*4
			e.pf.put(b, s.pix[o+2], s.pix[o+1], s.pix[o])
		}
	}
}

// ---------- colour counting ----------

// vncPalette counts the colours of an area, up to a limit, in a small open-addressing table.
type vncPalette struct {
	keys [1024]uint32
	vals [1024]int16
	used []int
	cols []uint32
}

func (p *vncPalette) reset() {
	for _, i := range p.used {
		p.vals[i] = 0
	}
	p.used, p.cols = p.used[:0], p.cols[:0]
}

// index returns the colour's palette index, -1 when the limit is passed.
func (p *vncPalette) index(c uint32, limit int) int {
	h := int((c * 2654435761) >> 22)
	for {
		if p.vals[h] == 0 {
			if len(p.cols) >= limit {
				return -1
			}
			p.cols = append(p.cols, c)
			p.keys[h], p.vals[h] = c, int16(len(p.cols))
			p.used = append(p.used, h)
			return len(p.cols) - 1
		}
		if p.keys[h] == c {
			return int(p.vals[h]) - 1
		}
		h = (h + 1) & 1023
	}
}

// count fills e.idx with each pixel's index; false when the area has more than limit colours.
func (e *vncEncoder) count(s vncSrc, r image.Rectangle, limit int) bool {
	e.pal.reset()
	n := r.Dx() * r.Dy()
	if cap(e.idx) < n {
		e.idx = make([]byte, n)
	}
	e.idx = e.idx[:n]
	i := 0
	last, lastI := uint32(1<<31), 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := y*s.stride + r.Min.X*4
		for x := 0; x < r.Dx(); x++ {
			c := uint32(s.pix[o+2])<<16 | uint32(s.pix[o+1])<<8 | uint32(s.pix[o])
			o += 4
			if c != last {
				lastI = e.pal.index(c, limit)
				if lastI < 0 {
					return false
				}
				last = c
			}
			e.idx[i] = byte(lastI)
			i++
		}
	}
	return true
}

// ---------- Tight ----------

var vncJPEGQ = [10]int{15, 29, 41, 52, 62, 72, 80, 86, 92, 95}

// vncCompact: Tight's 1-3 byte length (7 + 7 + 8 bits).
func vncCompact(b *bytes.Buffer, n int) {
	if n <= 0x7f {
		b.WriteByte(byte(n))
		return
	}
	b.WriteByte(byte(n&0x7f) | 0x80)
	if n <= 0x3fff {
		b.WriteByte(byte(n >> 7))
		return
	}
	b.WriteByte(byte(n>>7&0x7f) | 0x80)
	b.WriteByte(byte(n >> 14))
}

func (e *vncEncoder) tight(b *bytes.Buffer, s vncSrc, r image.Rectangle) error {
	limit := 256
	if e.qual >= 0 {
		limit = 64 // more colours than this is a picture: JPEG is far smaller
	}
	if r.Dx()*r.Dy() < 64 {
		limit = 256
	}
	if e.count(s, r, limit) {
		cols := e.pal.cols
		if len(cols) == 1 { // one colour: just that colour
			b.WriteByte(0x80)
			b.Write([]byte{byte(cols[0] >> 16), byte(cols[0] >> 8), byte(cols[0])})
			return nil
		}
		stream := 2
		if len(cols) == 2 {
			stream = 1
		}
		b.WriteByte(byte(stream<<4) | 0x40)
		b.WriteByte(1) // palette filter
		b.WriteByte(byte(len(cols) - 1))
		for _, c := range cols {
			b.Write([]byte{byte(c >> 16), byte(c >> 8), byte(c)})
		}
		e.scratch.Reset()
		if len(cols) == 2 { // one bit a pixel, rows padded to a byte
			w := r.Dx()
			row := make([]byte, (w+7)/8)
			for y := 0; y < r.Dy(); y++ {
				clear(row)
				for x, v := range e.idx[y*w : (y+1)*w] {
					if v != 0 {
						row[x/8] |= 0x80 >> (x % 8)
					}
				}
				e.scratch.Write(row)
			}
		} else {
			e.scratch.Write(e.idx)
		}
		return e.tightData(b, stream, e.scratch.Bytes())
	}
	if e.qual >= 0 && r.Dx() >= 8 && r.Dy() >= 8 {
		return e.tightJPEG(b, s, r)
	}
	b.WriteByte(0x00) // stream 0, copy filter: R, G, B per pixel
	e.scratch.Reset()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := y*s.stride + r.Min.X*4
		for x := 0; x < r.Dx(); x++ {
			e.scratch.Write([]byte{s.pix[o+2], s.pix[o+1], s.pix[o]})
			o += 4
		}
	}
	return e.tightData(b, 0, e.scratch.Bytes())
}

func (e *vncEncoder) tightData(b *bytes.Buffer, stream int, data []byte) error {
	if len(data) < 12 {
		b.Write(data)
		return nil
	}
	z, err := e.stream(&e.tightZ[stream]).pack(data)
	if err != nil {
		return err
	}
	vncCompact(b, len(z))
	b.Write(z)
	return nil
}

func (e *vncEncoder) tightJPEG(b *bytes.Buffer, s vncSrc, r image.Rectangle) error {
	w, h := r.Dx(), r.Dy()
	if e.rgba == nil || e.rgba.Rect.Dx()*e.rgba.Rect.Dy() < w*h {
		e.rgba = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	m := &image.RGBA{Pix: e.rgba.Pix[:w*h*4], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	for y := 0; y < h; y++ {
		so := (r.Min.Y+y)*s.stride + r.Min.X*4
		do := y * m.Stride
		for x := 0; x < w; x++ {
			m.Pix[do], m.Pix[do+1], m.Pix[do+2], m.Pix[do+3] = s.pix[so+2], s.pix[so+1], s.pix[so], 255
			so += 4
			do += 4
		}
	}
	e.scratch.Reset()
	if err := jpeg.Encode(&e.scratch, m, &jpeg.Options{Quality: vncJPEGQ[min(e.qual, 9)]}); err != nil {
		return err
	}
	b.WriteByte(0x90)
	vncCompact(b, e.scratch.Len())
	b.Write(e.scratch.Bytes())
	return nil
}

// ---------- ZRLE ----------

func (e *vncEncoder) zrle(b *bytes.Buffer, s vncSrc, r image.Rectangle) error {
	var t bytes.Buffer
	for ty := r.Min.Y; ty < r.Max.Y; ty += 64 {
		for tx := r.Min.X; tx < r.Max.X; tx += 64 {
			e.zrleTile(&t, s, image.Rect(tx, ty, min(tx+64, r.Max.X), min(ty+64, r.Max.Y)))
		}
	}
	z, err := e.stream(&e.zrleZ).pack(t.Bytes())
	if err != nil {
		return err
	}
	binary.Write(b, binary.BigEndian, uint32(len(z)))
	b.Write(z)
	return nil
}

func (e *vncEncoder) zrleTile(t *bytes.Buffer, s vncSrc, r image.Rectangle) {
	put := func(c uint32) { e.pf.putC(t, byte(c>>16), byte(c>>8), byte(c)) }
	if !e.count(s, r, 16) {
		t.WriteByte(0) // raw
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				put(s.rgb(x, y))
			}
		}
		return
	}
	cols := e.pal.cols
	if len(cols) == 1 {
		t.WriteByte(1)
		put(cols[0])
		return
	}
	t.WriteByte(byte(len(cols)))
	for _, c := range cols {
		put(c)
	}
	bits := 4
	if len(cols) == 2 {
		bits = 1
	} else if len(cols) <= 4 {
		bits = 2
	}
	w := r.Dx()
	for y := 0; y < r.Dy(); y++ {
		var cur byte
		n := 0
		for _, v := range e.idx[y*w : (y+1)*w] {
			cur = cur<<bits | v
			n += bits
			if n == 8 {
				t.WriteByte(cur)
				cur, n = 0, 0
			}
		}
		if n > 0 {
			t.WriteByte(cur << (8 - n))
		}
	}
}
