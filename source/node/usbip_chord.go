package main

// USB over IP: a keyboard used on another device no longer types here, so the way back is
// pressed on that keyboard itself. The device's node watches the USB/IP traffic it carries for
// Ctrl+Alt+Shift+U and ends the share, which unplugs it on both ends.

import (
	"encoding/binary"
	"sync"
)

const usbKeyU = 0x18 // HID usage

// usbUnplugKeys: is this interrupt report a keyboard holding Ctrl+Alt+Shift+U? Reports are the
// boot layout or an N-key bitmap, each with or without a leading report ID.
func usbUnplugKeys(d []byte) bool {
	for off := 0; off < 2 && off+3 <= len(d); off++ {
		m := d[off]
		if m&0x11 == 0 || m&0x22 == 0 || m&0x44 == 0 {
			continue
		}
		if len(d) >= 14 { // bitmap, one bit per usage from 0
			if d[off+1+usbKeyU/8]&(1<<(usbKeyU%8)) != 0 {
				return true
			}
		}
		if d[off+1] != 0 { // boot layout: a reserved zero byte, then key codes
			continue
		}
		for _, k := range d[off+2:] {
			if k == usbKeyU {
				return true
			}
		}
	}
	return false
}

// usbChord follows one USB/IP connection: fromUser is what the using device sends (the import
// request, then transfer requests), fromDevice the answers.
type usbChord struct {
	mu       sync.Mutex
	req, rep []byte
	reqOp    bool
	repOp    bool
	in       map[uint32]uint32 // seqnum of a pending IN transfer -> endpoint
	off      bool              // lost the framing: stop watching
	hit      func()
}

func (c *usbChord) fromUser(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.off {
		return
	}
	c.req = append(c.req, b...)
	be := binary.BigEndian
	for {
		if !c.reqOp {
			if len(c.req) < 40 { // OP_REQ_IMPORT
				return
			}
			c.req, c.reqOp = c.req[40:], true
		}
		if len(c.req) < 48 {
			return
		}
		h, n := c.req, 48
		cmd, seq := be.Uint32(h), be.Uint32(h[4:])
		if cmd == usbipCmdSubmit {
			length, packets := int(int32(be.Uint32(h[24:]))), int32(be.Uint32(h[32:]))
			if length < 0 || length > 16<<20 {
				c.off = true
				return
			}
			if be.Uint32(h[12:]) == usbipDirOut {
				n += length
			}
			if packets > 0 && packets < 4096 {
				n += 16 * int(packets)
			}
		}
		if len(c.req) < n {
			return
		}
		if cmd == usbipCmdSubmit && be.Uint32(h[12:]) == usbipDirIn {
			if c.in == nil {
				c.in = map[uint32]uint32{}
			}
			c.in[seq] = be.Uint32(h[16:])
		}
		c.req = c.req[n:]
	}
}

func (c *usbChord) fromDevice(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.off {
		return
	}
	c.rep = append(c.rep, b...)
	be := binary.BigEndian
	for {
		if !c.repOp {
			if len(c.rep) < 8+usbDevInfoLen { // OP_REP_IMPORT
				return
			}
			c.rep, c.repOp = c.rep[8+usbDevInfoLen:], true
		}
		if len(c.rep) < 48 {
			return
		}
		h, n := c.rep, 48
		cmd, seq := be.Uint32(h), be.Uint32(h[4:])
		ep, in := c.in[seq]
		actual := 0
		if cmd == usbipRetSubmit && in {
			actual = int(int32(be.Uint32(h[24:])))
			packets := int32(be.Uint32(h[32:]))
			if actual < 0 || actual > 16<<20 {
				c.off = true
				return
			}
			n += actual
			if packets > 0 && packets < 4096 {
				n += 16 * int(packets)
			}
		}
		if len(c.rep) < n {
			return
		}
		if cmd == usbipRetSubmit && in {
			delete(c.in, seq)
			if ep != 0 && c.hit != nil && usbUnplugKeys(c.rep[48:48+actual]) {
				c.hit()
				c.hit = nil
			}
		}
		c.rep = c.rep[n:]
	}
}
