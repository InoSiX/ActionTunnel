package main

// ---------- USB over IP: what a browser may plug in (after 1.0.2) ----------
//
// A device shared from a web page (WebUSB) is described by the page itself, so a page could
// pretend to be any USB device: a keyboard that types commands, a network adapter that takes
// the PC's traffic, a drive. Links let other USB devices in only when their maker allowed it,
// and usbGuard watches every such connection: the device's configuration descriptors (as the PC
// reads them) may hold none of the kinds a browser can never share anyway, because browsers
// keep them from web pages (HID, mass storage, wireless controllers, CDC networking, audio and
// video, smart cards). Anything else ends the connection before a driver sees it.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
)

// usbGuestClassBanned: interface classes a browser page may not present.
func usbGuestClassBanned(cls, sub, proto uint8) string {
	switch cls {
	case 0x01:
		return "audio"
	case 0x03:
		return "keyboard, mouse or other HID"
	case 0x08:
		return "drive"
	case 0x0B:
		return "smart card"
	case 0x0E:
		return "video"
	case 0xE0:
		return "wireless (Bluetooth or network)"
	case 0x02:
		if sub == 0x06 || sub == 0x07 || sub == 0x0A || sub == 0x0D || sub == 0x0E || sub == 0x0F {
			return "network"
		}
	case 0xEF:
		if sub == 0x04 { // RNDIS
			return "network"
		}
	}
	return ""
}

// usbConfigBanned checks a configuration descriptor (whole or partial).
func usbConfigBanned(b []byte) string {
	for i := 0; i+2 <= len(b); {
		l := int(b[i])
		if l < 2 {
			break
		}
		if b[i+1] == 4 && i+8 <= len(b) {
			if why := usbGuestClassBanned(b[i+5], b[i+6], b[i+7]); why != "" {
				return why
			}
		}
		i += l
	}
	return ""
}

var errUsbGuard = errors.New("refused")

// usbGuard sits between the PC's USB/IP client (it writes requests, reads answers) and a page.
type usbGuard struct {
	io.ReadWriteCloser
	mu       sync.Mutex
	why      string
	wbuf     []byte // requests not parsed yet
	rbuf     []byte // answers not parsed yet
	wPhase   int    // 0: import request, 1: URBs
	rPhase   int    // 0: import answer, 1: URBs
	rSkip    int    // answer payload bytes still to pass
	dirIn    map[uint32]bool
	cfgReq   map[uint32]bool
	pending  []byte // answer bytes held until checked
	onRefuse func(string)
}

func newUsbGuard(rw io.ReadWriteCloser, onRefuse func(string)) *usbGuard {
	return &usbGuard{ReadWriteCloser: rw, dirIn: map[uint32]bool{}, cfgReq: map[uint32]bool{}, onRefuse: onRefuse}
}

func (g *usbGuard) refuse(why string) {
	g.why = why
	if g.onRefuse != nil {
		g.onRefuse(why) // tells the page, before the connection closes
	}
	g.ReadWriteCloser.Close()
}

// Write: the PC's requests; note which are IN and which ask for a configuration descriptor.
func (g *usbGuard) Write(b []byte) (int, error) {
	g.mu.Lock()
	g.wbuf = append(g.wbuf, b...)
	for {
		if g.wPhase == 0 {
			if len(g.wbuf) < 40 {
				break
			}
			g.wbuf, g.wPhase = g.wbuf[40:], 1
			continue
		}
		if len(g.wbuf) < 48 {
			break
		}
		be := binary.BigEndian
		cmd, seq, dir, ep := be.Uint32(g.wbuf[0:]), be.Uint32(g.wbuf[4:]), be.Uint32(g.wbuf[12:]), be.Uint32(g.wbuf[16:])
		n := 48
		if cmd == usbipCmdSubmit {
			l, np := int(int32(be.Uint32(g.wbuf[24:]))), int(int32(be.Uint32(g.wbuf[32:])))
			if dir == usbipDirOut && l > 0 {
				n += l
			}
			if np > 0 && np < 4096 {
				n += 16 * np
			}
			if len(g.wbuf) < n {
				break
			}
			g.dirIn[seq] = dir == usbipDirIn
			if ep == 0 && dir == usbipDirIn && g.wbuf[41] == 0x06 && g.wbuf[43] == 0x02 { // GET_DESCRIPTOR(configuration)
				g.cfgReq[seq] = true
			}
		}
		g.wbuf = g.wbuf[n:]
	}
	g.mu.Unlock()
	return g.ReadWriteCloser.Write(b)
}

// Read: the page's answers, passed on only once checked.
func (g *usbGuard) Read(b []byte) (int, error) {
	for {
		g.mu.Lock()
		if len(g.pending) > 0 {
			n := copy(b, g.pending)
			g.pending = g.pending[n:]
			g.mu.Unlock()
			return n, nil
		}
		if g.why != "" {
			g.mu.Unlock()
			return 0, fmt.Errorf("%w: a browser may not plug in a %s", errUsbGuard, g.why)
		}
		g.mu.Unlock()
		tmp := make([]byte, 32<<10)
		n, err := g.ReadWriteCloser.Read(tmp)
		if n > 0 {
			g.mu.Lock()
			g.feed(tmp[:n])
			g.mu.Unlock()
		}
		if err != nil {
			g.mu.Lock()
			left := len(g.pending)
			g.mu.Unlock()
			if left == 0 {
				return 0, err
			}
		}
	}
}

// feed parses answers; whole messages move to pending (mu held).
func (g *usbGuard) feed(b []byte) {
	g.rbuf = append(g.rbuf, b...)
	for g.why == "" {
		if g.rPhase == 0 {
			if len(g.rbuf) < 8+usbDevInfoLen {
				return
			}
			d := parseUsbDevInfo(g.rbuf[8:])
			if why := usbGuestClassBanned(d.Class, d.SubClass, d.Protocol); why != "" {
				g.refuse(why)
				return
			}
			g.pending = append(g.pending, g.rbuf[:8+usbDevInfoLen]...)
			g.rbuf, g.rPhase = g.rbuf[8+usbDevInfoLen:], 1
			continue
		}
		if len(g.rbuf) < 48 {
			return
		}
		be := binary.BigEndian
		cmd, seq := be.Uint32(g.rbuf[0:]), be.Uint32(g.rbuf[4:])
		n := 48
		if cmd == usbipRetSubmit {
			act, np := int(int32(be.Uint32(g.rbuf[24:]))), int(int32(be.Uint32(g.rbuf[32:])))
			if g.dirIn[seq] && act > 0 {
				n += act
			}
			if np > 0 && np < 4096 {
				n += 16 * np
			}
			if len(g.rbuf) < n {
				return
			}
			if g.cfgReq[seq] {
				if why := usbConfigBanned(g.rbuf[48:n]); why != "" {
					g.refuse(why)
					return
				}
			}
			delete(g.dirIn, seq)
			delete(g.cfgReq, seq)
		} else if cmd != usbipRetUnlink {
			g.refuse("device that does not speak USB/IP")
			return
		}
		g.pending = append(g.pending, g.rbuf[:n]...)
		g.rbuf = g.rbuf[n:]
	}
}
