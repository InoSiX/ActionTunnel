package main

// ---------- USB over IP: a controller plugged into a Linux node, sent as a virtual one ----------
//
// In Low Lag it is not passed raw: its input events become the same whole-state messages a
// browser sends (usbip_vpad.go), so the node using it sees an Xbox 360 controller.

import (
	"encoding/binary"
	"io"
	"time"
)

type evPad struct {
	xbox     bool // xpad names X and Y the other way round from the rest
	rightOnZ bool // no RX/RY axes: the right stick is on Z/RZ, the triggers are buttons
	seq      uint16
	btn      uint32
	lt, rt   byte
	axis     [4]int16
	rng      map[uint16][2]int32
}

// Gamepad API standard button numbers by evdev code.
var evButtons = map[uint16]int{0x130: 0, 0x131: 1, 0x136: 4, 0x137: 5, 0x138: 6, 0x139: 7, 0x13a: 8, 0x13b: 9,
	0x13d: 10, 0x13e: 11, 0x220: 12, 0x221: 13, 0x222: 14, 0x223: 15, 0x13c: 16}

const (
	padEvKey = 1
	padEvAbs = 3
)

func (p *evPad) set(i int, down bool) {
	if down {
		p.btn |= 1 << i
	} else {
		p.btn &^= 1 << i
	}
}

// scale puts an axis value into 0..1 of the range the device reports.
func (p *evPad) scale(code uint16, v int32) float64 {
	r, ok := p.rng[code]
	if !ok || r[1] <= r[0] {
		return 0.5
	}
	return float64(min(max(v, r[0]), r[1])-r[0]) / float64(r[1]-r[0])
}

func (p *evPad) event(typ, code uint16, v int32) {
	stick := func(i int) { p.axis[i] = int16(p.scale(code, v)*65534 - 32767) }
	switch typ {
	case padEvKey:
		i, ok := evButtons[code]
		switch code {
		case 0x133:
			i, ok = 3, true
			if p.xbox {
				i = 2
			}
		case 0x134:
			i, ok = 2, true
			if p.xbox {
				i = 3
			}
		}
		if ok {
			p.set(i, v != 0)
		}
	case padEvAbs:
		switch code {
		case 0:
			stick(0)
		case 1:
			stick(1)
		case 2:
			if p.rightOnZ {
				stick(2)
			} else {
				p.lt = byte(p.scale(code, v) * 255)
			}
		case 5:
			if p.rightOnZ {
				stick(3)
			} else {
				p.rt = byte(p.scale(code, v) * 255)
			}
		case 3:
			stick(2)
		case 4:
			stick(3)
		case 16:
			p.set(14, v < 0)
			p.set(15, v > 0)
		case 17:
			p.set(12, v < 0)
			p.set(13, v > 0)
		}
	}
}

// wire is the state as the next message (padWireLen).
func (p *evPad) wire() []byte {
	p.seq++
	b := make([]byte, padWireLen)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[2:], p.seq)
	btn := p.btn
	lt, rt := p.lt, p.rt
	if btn&(1<<6) != 0 && lt == 0 {
		lt = 255
	}
	if btn&(1<<7) != 0 && rt == 0 {
		rt = 255
	}
	if lt > 127 {
		btn |= 1 << 6
	}
	if rt > 127 {
		btn |= 1 << 7
	}
	binary.LittleEndian.PutUint32(b[4:], btn)
	b[8], b[9] = lt, rt
	for i, v := range p.axis {
		binary.LittleEndian.PutUint16(b[10+2*i:], uint16(v))
	}
	return b
}

// usbSendPad sends the controller's state on every change, and every 100 ms so a lost message
// is soon replaced, until the connection or the device ends.
func usbSendPad(dev io.ReadCloser, p *evPad, out io.ReadWriteCloser) {
	defer out.Close()
	defer dev.Close()
	go func() { // the far end sends nothing: this notices when it goes
		io.Copy(io.Discard, out)
		dev.Close()
	}()
	states := make(chan []byte, 1)
	states <- p.wire()
	go func() {
		defer close(states)
		var last []byte
		for {
			typ, code, v, err := usbReadEvent(dev)
			if err != nil {
				return
			}
			if typ != 0 { // a report ends with a sync event
				p.event(typ, code, v)
				continue
			}
			last = p.wire()
			select {
			case <-states: // only the newest counts
			default:
			}
			states <- last
		}
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var last []byte
	for {
		select {
		case b, ok := <-states:
			if !ok {
				return
			}
			last = b
		case <-tick.C:
		}
		if last == nil {
			continue
		}
		if _, err := out.Write(last); err != nil {
			return
		}
	}
}
