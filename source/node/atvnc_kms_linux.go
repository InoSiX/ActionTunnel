//go:build linux

package main

// Action Tunnel VNC without Wayland (X11 desktops, the console, Pi OS Lite with a screen):
// the picture the display controller is showing, read in place. The scanout buffer of the
// active CRTC is exported as a DMA-BUF (DRM PRIME) and mapped into this process: no copy is
// made by anyone to capture it. Each round compares a quarter of the rows (a different
// quarter each time) with the last picture and copies only the 64-pixel tiles that differ,
// because reading this memory is slow on a Pi (it is not cached for the CPU).
//
// Needs root (CAP_SYS_ADMIN to get the buffer's handle), which the service has. Only linear
// buffers can be read this way; a tiled one (GPU layouts) falls back to "no capture".

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

type drmCardRes struct {
	fbPtr, crtcPtr, connPtr, encPtr uint64
	nFbs, nCrtcs, nConns, nEncs     uint32
	minW, maxW, minH, maxH          uint32
}

type drmModeInfo struct {
	clock                                     uint32
	hd, hss, hse, ht, hskew, vd, vss, vse, vt uint16
	vscan                                     uint16
	vrefresh, flags, typ                      uint32
	name                                      [32]byte
}

type drmCrtc struct {
	setConnPtr                                   uint64
	nConns, crtcID, fbID, x, y, gamma, modeValid uint32
	mode                                         drmModeInfo
}

type drmFB2 struct {
	fbID, w, h, format, flags uint32
	handles, pitches, offsets [4]uint32
	modifier                  [4]uint64
}

type drmPrime struct {
	handle, flags uint32
	fd            int32
}

type drmMapDumb struct {
	handle, pad uint32
	offset      uint64
}

func drmIOWR(nr, size uintptr) uintptr { return 3<<30 | size<<16 | 'd'<<8 | nr }
func drmIOW(nr, size uintptr) uintptr  { return 1<<30 | size<<16 | 'd'<<8 | nr }

func drmIoctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		if e == unix.EINTR || e == unix.EAGAIN {
			continue
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

var (
	drmGetResources = drmIOWR(0xA0, unsafe.Sizeof(drmCardRes{}))
	drmGetCrtc      = drmIOWR(0xA1, unsafe.Sizeof(drmCrtc{}))
	drmGetFB2       = drmIOWR(0xCE, unsafe.Sizeof(drmFB2{}))
	drmPrimeToFD    = drmIOWR(0x2D, unsafe.Sizeof(drmPrime{}))
	drmGemClose     = drmIOW(0x09, 8)
	drmMapDumbReq   = drmIOWR(0xB3, unsafe.Sizeof(drmMapDumb{}))
)

const (
	drmXR24 = 0x34325258
	drmAR24 = 0x34325241
	drmXB24 = 0x34324258
	drmAB24 = 0x34324241
	drmRG16 = 0x36314752
)

type kmsMap struct {
	fbID       uint32
	mem        []byte
	off, pitch int
	w, h       int
	format     uint32
}

type kmsCapture struct {
	fd    int
	card  string
	crtc  uint32
	cur   *kmsMap
	maps  []*kmsMap
	round int
	first bool
}

func openKMSCapture() (vncCapturer, error) {
	cards, _ := filepath.Glob("/dev/dri/card[0-9]*")
	if len(cards) == 0 {
		return nil, errors.New("no display controller (/dev/dri)")
	}
	var last error = errors.New("no screen is lit")
	for _, card := range cards {
		fd, err := unix.Open(card, unix.O_RDWR|unix.O_CLOEXEC, 0)
		if err != nil {
			last = err
			continue
		}
		crtc, err := kmsActiveCrtc(fd)
		if err != nil {
			unix.Close(fd)
			last = err
			continue
		}
		k := &kmsCapture{fd: fd, card: card, crtc: crtc.crtcID, first: true}
		if _, err := k.refresh(); err != nil {
			k.Close()
			last = fmt.Errorf("%s: %v", card, err)
			continue
		}
		return k, nil
	}
	return nil, last
}

func kmsActiveCrtc(fd int) (*drmCrtc, error) {
	var res drmCardRes
	if err := drmIoctl(fd, drmGetResources, unsafe.Pointer(&res)); err != nil {
		return nil, err
	}
	if res.nCrtcs == 0 {
		return nil, errors.New("no CRTC")
	}
	ids := make([]uint32, res.nCrtcs)
	res2 := drmCardRes{crtcPtr: uint64(uintptr(unsafe.Pointer(&ids[0]))), nCrtcs: res.nCrtcs}
	if err := drmIoctl(fd, drmGetResources, unsafe.Pointer(&res2)); err != nil {
		return nil, err
	}
	for _, id := range ids[:min(int(res2.nCrtcs), len(ids))] {
		c := &drmCrtc{crtcID: id}
		if drmIoctl(fd, drmGetCrtc, unsafe.Pointer(c)) == nil && c.modeValid != 0 && c.fbID != 0 {
			return c, nil
		}
	}
	return nil, errors.New("no screen is lit")
}

// refresh follows the CRTC to the buffer it shows now (compositors flip between 2 or 3).
func (k *kmsCapture) refresh() (bool, error) {
	c := &drmCrtc{crtcID: k.crtc}
	if err := drmIoctl(k.fd, drmGetCrtc, unsafe.Pointer(c)); err != nil {
		return false, err
	}
	if c.fbID == 0 {
		return false, errors.New("the screen went dark")
	}
	if k.cur != nil && k.cur.fbID == c.fbID {
		return false, nil
	}
	for _, m := range k.maps {
		if m.fbID == c.fbID {
			k.cur = m
			return true, nil
		}
	}
	m, err := k.mapFB(c.fbID)
	if err != nil {
		return false, err
	}
	if len(k.maps) >= 4 { // buffers of a mode set long gone
		unix.Munmap(k.maps[0].mem)
		k.maps = k.maps[1:]
	}
	k.maps = append(k.maps, m)
	k.cur = m
	return true, nil
}

func (k *kmsCapture) mapFB(id uint32) (*kmsMap, error) {
	fb := drmFB2{fbID: id}
	if err := drmIoctl(k.fd, drmGetFB2, unsafe.Pointer(&fb)); err != nil {
		return nil, fmt.Errorf("GETFB2: %v", err)
	}
	h := fb.handles[0]
	if h == 0 {
		return nil, errors.New("the screen's buffer is not readable (needs root)")
	}
	defer func() {
		ga := [2]uint32{h, 0}
		drmIoctl(k.fd, drmGemClose, unsafe.Pointer(&ga))
	}()
	if fb.flags&2 != 0 && fb.modifier[0] != 0 && fb.modifier[0] != 0x00ffffffffffffff {
		return nil, fmt.Errorf("the screen's buffer is tiled (modifier %#x), not readable directly", fb.modifier[0])
	}
	switch fb.format {
	case drmXR24, drmAR24, drmXB24, drmAB24, drmRG16:
	default:
		return nil, fmt.Errorf("screen format %#x is not supported", fb.format)
	}
	size := int(fb.offsets[0]) + int(fb.pitches[0])*int(fb.h)
	var mem []byte
	p := drmPrime{handle: h, flags: unix.O_CLOEXEC}
	if err := drmIoctl(k.fd, drmPrimeToFD, unsafe.Pointer(&p)); err == nil {
		mem, err = unix.Mmap(int(p.fd), 0, size, unix.PROT_READ, unix.MAP_SHARED)
		unix.Close(int(p.fd))
		if err != nil {
			mem = nil
		}
	}
	if mem == nil { // a dumb buffer (simple display drivers): map it through the card
		md := drmMapDumb{handle: h}
		if err := drmIoctl(k.fd, drmMapDumbReq, unsafe.Pointer(&md)); err != nil {
			return nil, fmt.Errorf("the screen's buffer can't be mapped: %v", err)
		}
		m, err := unix.Mmap(k.fd, int64(md.offset), size, unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return nil, fmt.Errorf("mmap: %v", err)
		}
		mem = m
	}
	return &kmsMap{fbID: id, mem: mem, off: int(fb.offsets[0]), pitch: int(fb.pitches[0]), w: int(fb.w), h: int(fb.h), format: fb.format}, nil
}

func (k *kmsCapture) Name() string { return "KMS zero-copy" }

func (k *kmsCapture) Size() (int, int) {
	if k.cur == nil {
		return 0, 0
	}
	return k.cur.w, k.cur.h
}

func (k *kmsCapture) Wait(ctx context.Context) error {
	flipped, err := k.refresh()
	if err != nil {
		return err
	}
	if flipped {
		k.first = true // a new buffer: compare all of it
	}
	return ctx.Err()
}

// Copy compares the mapped buffer with dst and copies the tiles that changed.
func (k *kmsCapture) Copy(dst []byte) []image.Rectangle {
	m := k.cur
	if m == nil || len(dst) < m.w*m.h*4 {
		return nil
	}
	step, phase := 4, k.round%4
	if k.first {
		step, phase = 1, 0
	}
	k.first = false
	k.round++
	tw, th := (m.w+vncTile-1)/vncTile, (m.h+vncTile-1)/vncTile
	changed := make([]bool, tw*th)
	row := make([]byte, m.w*4)
	for y := phase; y < m.h; y += step {
		src := k.rowXRGB(m, y, row)
		d := dst[y*m.w*4 : (y+1)*m.w*4]
		if bytes.Equal(src, d) {
			continue
		}
		ty := y / vncTile
		for tx := 0; tx < tw; tx++ {
			a, b := tx*vncTile*4, min((tx+1)*vncTile, m.w)*4
			if !changed[ty*tw+tx] && !bytes.Equal(src[a:b], d[a:b]) {
				changed[ty*tw+tx] = true
			}
		}
	}
	var out []image.Rectangle
	for ty := 0; ty < th; ty++ {
		y0, y1 := ty*vncTile, min((ty+1)*vncTile, m.h)
		for tx := 0; tx < tw; tx++ {
			if !changed[ty*tw+tx] {
				continue
			}
			x0, x1 := tx*vncTile, min((tx+1)*vncTile, m.w)
			for y := y0; y < y1; y++ {
				src := k.rowXRGB(m, y, row)
				copy(dst[y*m.w*4+x0*4:y*m.w*4+x1*4], src[x0*4:x1*4])
			}
			out = append(out, image.Rect(x0, y0, x1, y1))
		}
	}
	return out
}

// rowXRGB: one row of the screen as B G R X bytes (in place when it already is).
func (k *kmsCapture) rowXRGB(m *kmsMap, y int, tmp []byte) []byte {
	o := m.off + y*m.pitch
	switch m.format {
	case drmXR24, drmAR24:
		return m.mem[o : o+m.w*4]
	case drmXB24, drmAB24:
		s := m.mem[o : o+m.w*4]
		for i := 0; i < len(s); i += 4 {
			tmp[i], tmp[i+1], tmp[i+2], tmp[i+3] = s[i+2], s[i+1], s[i], 0
		}
	case drmRG16:
		s := m.mem[o : o+m.w*2]
		for x := 0; x < m.w; x++ {
			v := uint16(s[x*2]) | uint16(s[x*2+1])<<8
			r, g, b := byte(v>>11)<<3, byte(v>>5&0x3f)<<2, byte(v&0x1f)<<3
			tmp[x*4], tmp[x*4+1], tmp[x*4+2], tmp[x*4+3] = b|b>>5, g|g>>6, r|r>>5, 0
		}
	}
	return tmp[:m.w*4]
}

func (k *kmsCapture) Close() {
	for _, m := range k.maps {
		unix.Munmap(m.mem)
	}
	k.maps, k.cur = nil, nil
	unix.Close(k.fd)
}
