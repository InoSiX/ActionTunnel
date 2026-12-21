package main

// ---------- USB over IP: virtual game controllers (after 1.0.2) ----------
//
// A controller held by someone in a web browser (the Gamepad API, every browser) becomes a real
// wired Xbox 360 controller on this device: a software USB device (045E:028E, the one Windows'
// built-in xusb22 driver and Linux's xpad driver take without any extra driver), served over
// USB/IP on a pipe inside this process and plugged into the system's virtual USB controller
// (vhci-hcd on Linux, usbip-win2 on Windows) by usbAttachLocal.
//
// Only the newest state counts: the browser sends a whole state (every button and stick) each
// time something changes, numbered; an older or repeated number is ignored, so a late packet
// never moves a stick backwards and nothing waits for a lost one. The PC's driver asks for the
// next report and is answered as soon as the state changes (no polling delay of our own).
//
// openPad gives a controller, applyWire feeds it, and the rumble the game asks for comes back
// through onRumble. Play Together (play.go) has its own path on Windows PCs (the tray helper and
// ViGEmBus, beside the screen it shares); this one needs no signed-in desktop and also works on
// Linux, so it can stand in where that one cannot.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// padWireLen: one controller state as the page sends it (little-endian):
// [0]=1 (kind) [1]=pad index [2:4]=seq [4:8]=buttons (bit i = Gamepad API standard button i)
// [8]=left trigger [9]=right trigger [10:18]=LX, LY, RX, RY (int16, Gamepad API sense: down is +)
// [18:20]=reserved
const padWireLen = 20

// padRumbleMsg: what goes back to the page: [2][pad index][large motor][small motor].
const padRumbleKind = 2

type vpadIn struct {
	seq  uint32
	done func([]byte, int32)
}

type vpad struct {
	num      int
	owner    string
	label    string
	mu       sync.Mutex
	report   [20]byte
	gen      uint64 // state changes
	sentGen  uint64 // the change last given to the driver
	first    bool   // the driver has had a report since it attached
	pending  []vpadIn
	lastSeq  uint16
	lastAt   time.Time
	onRumble func(large, small uint8)
	detach   func()
	closeOne sync.Once
	gone     chan struct{}
	inputs   atomic.Int64
	opened   time.Time
}

var vpads struct {
	sync.Mutex
	next int
	m    map[int]*vpad
}

var errNoVirtualUSB = errors.New("this device has no virtual USB controller")

// openPad makes a new virtual controller on this device. onRumble may be nil.
func (a *App) openPad(owner, label string, onRumble func(large, small uint8)) (*vpad, error) {
	vpads.Lock()
	if vpads.m == nil {
		vpads.m = map[int]*vpad{}
	}
	if len(vpads.m) >= 8 {
		vpads.Unlock()
		return nil, errors.New("eight controllers are already connected to this device")
	}
	vpads.next++
	p := &vpad{num: vpads.next, owner: owner, label: label, onRumble: onRumble, gone: make(chan struct{}), opened: time.Now()}
	p.report[1] = 0x14
	vpads.m[p.num] = p
	vpads.Unlock()
	srv, cli := net.Pipe()
	go serveVirtUsb(srv, p)
	detach, err := usbAttachLocal(cli, p.info().BusID, usbModeLowLag)
	if err != nil {
		cli.Close()
		p.close()
		return nil, err
	}
	p.mu.Lock()
	p.detach = detach
	p.mu.Unlock()
	logf("usb: virtual controller %d connected for %s", p.num, owner)
	return p, nil
}

func (p *vpad) close() {
	p.closeOne.Do(func() {
		p.mu.Lock()
		d := p.detach
		pend := p.pending
		p.pending = nil
		p.mu.Unlock()
		for _, x := range pend {
			x.done(nil, usbErrShutdown)
		}
		if d != nil {
			d()
		}
		close(p.gone)
		vpads.Lock()
		delete(vpads.m, p.num)
		vpads.Unlock()
		logf("usb: virtual controller %d disconnected", p.num)
	})
}

// applyWire takes one state from the page; false when it was older than one already used.
func (p *vpad) applyWire(b []byte) bool {
	if len(b) < 18 || b[0] != 1 {
		return false
	}
	seq := binary.LittleEndian.Uint16(b[2:])
	p.mu.Lock()
	now := time.Now()
	// a newer number wins; after a second of silence any number is taken (the page reloaded)
	if !p.lastAt.IsZero() && int16(seq-p.lastSeq) <= 0 && now.Sub(p.lastAt) < time.Second {
		p.mu.Unlock()
		return false
	}
	p.lastSeq, p.lastAt = seq, now
	r := padReport(b)
	changed := r != p.report
	p.report = r
	var give []vpadIn
	if changed {
		p.gen++
		if len(p.pending) > 0 {
			give = p.pending[:1]
			p.pending = p.pending[1:]
			p.sentGen = p.gen
		}
	}
	rep := p.report
	p.mu.Unlock()
	p.inputs.Add(1)
	for _, x := range give {
		x.done(rep[:], 0)
	}
	return true
}

// padReport: the Xbox 360 input report for a page state.
func padReport(b []byte) [20]byte {
	var r [20]byte
	r[1] = 0x14
	btn := binary.LittleEndian.Uint32(b[4:])
	bit := func(i uint) bool { return btn&(1<<i) != 0 }
	set := func(i int, mask byte, on bool) {
		if on {
			r[i] |= mask
		}
	}
	set(2, 0x01, bit(12)) // d-pad up
	set(2, 0x02, bit(13)) // down
	set(2, 0x04, bit(14)) // left
	set(2, 0x08, bit(15)) // right
	set(2, 0x10, bit(9))  // start
	set(2, 0x20, bit(8))  // back
	set(2, 0x40, bit(10)) // left stick press
	set(2, 0x80, bit(11)) // right stick press
	set(3, 0x01, bit(4))  // LB
	set(3, 0x02, bit(5))  // RB
	set(3, 0x04, bit(16)) // guide
	set(3, 0x10, bit(0))  // A
	set(3, 0x20, bit(1))  // B
	set(3, 0x40, bit(2))  // X
	set(3, 0x80, bit(3))  // Y
	r[4], r[5] = b[8], b[9]
	ax := func(i int) int16 { return int16(binary.LittleEndian.Uint16(b[10+2*i:])) }
	neg := func(v int16) int16 { // the Gamepad API's down is +, Xbox's up is +
		if v == -32768 {
			return 32767
		}
		return -v
	}
	binary.LittleEndian.PutUint16(r[6:], uint16(ax(0)))
	binary.LittleEndian.PutUint16(r[8:], uint16(neg(ax(1))))
	binary.LittleEndian.PutUint16(r[10:], uint16(ax(2)))
	binary.LittleEndian.PutUint16(r[12:], uint16(neg(ax(3))))
	return r
}

// ---------- usbVirtDev ----------

func (p *vpad) info() usbDevInfo {
	return usbDevInfo{Path: fmt.Sprintf("/actiontunnel/pad/%d", p.num), BusID: fmt.Sprintf("at-pad-%d", p.num),
		BusNum: 200, DevNum: uint32(p.num), Speed: usbSpeedFull, Vendor: 0x045E, Product: 0x028E, BcdDevice: 0x0114,
		Class: 0xFF, SubClass: 0xFF, Protocol: 0xFF, ConfigValue: 1, NumConfigs: 1, NumIfaces: 1,
		Ifaces: [][3]uint8{{0xFF, 0x5D, 0x01}}}
}

var x360Device = []byte{0x12, 0x01, 0x00, 0x02, 0xFF, 0xFF, 0xFF, 0x08, 0x5E, 0x04, 0x8E, 0x02, 0x14, 0x01, 0x01, 0x02, 0x03, 0x01}

// x360Config: one configuration, the controller interface (FF/5D/01) with its class descriptor,
// interrupt IN 0x81 polled every 1 ms and interrupt OUT 0x01 (rumble, lights).
var x360Config = []byte{
	0x09, 0x02, 49, 0x00, 0x01, 0x01, 0x00, 0xA0, 0xFA,
	0x09, 0x04, 0x00, 0x00, 0x02, 0xFF, 0x5D, 0x01, 0x00,
	0x11, 0x21, 0x00, 0x01, 0x01, 0x25, 0x81, 0x14, 0x00, 0x00, 0x00, 0x00, 0x13, 0x01, 0x08, 0x00, 0x00,
	0x07, 0x05, 0x81, 0x03, 0x20, 0x00, 0x01,
	0x07, 0x05, 0x01, 0x03, 0x20, 0x00, 0x08,
}

func (p *vpad) descriptor(typ, idx uint8) []byte {
	switch typ {
	case 1:
		return x360Device
	case 2:
		return x360Config
	case 3:
		switch idx {
		case 0:
			return []byte{4, 3, 0x09, 0x04}
		case 1:
			return usbStringDesc("Action Tunnel")
		case 2:
			return usbStringDesc("Controller (Action Tunnel)")
		case 3:
			return usbStringDesc(fmt.Sprintf("AT%06d", p.num))
		}
	}
	return nil
}

// control: Windows' driver asks a few vendor questions; zeros of the length asked satisfy it.
func (p *vpad) control(s [8]byte, out []byte) ([]byte, int32) {
	if s[0]&0x80 != 0 {
		n := int(binary.LittleEndian.Uint16(s[6:]))
		if n > 64 {
			n = 64
		}
		return make([]byte, n), 0
	}
	return nil, 0
}

func (p *vpad) submit(seq uint32, ep uint8, in bool, length int, out []byte, done func([]byte, int32)) {
	ep &= 0x0F
	if ep != 1 {
		done(nil, usbErrPipe)
		return
	}
	if !in { // rumble [00 08 00 large small ...] or lights [01 03 pattern]
		if len(out) >= 5 && out[0] == 0x00 && p.onRumble != nil {
			go p.onRumble(out[3], out[4])
		}
		done(nil, 0)
		return
	}
	p.mu.Lock()
	select {
	case <-p.gone:
		p.mu.Unlock()
		done(nil, usbErrShutdown)
		return
	default:
	}
	if !p.first || p.gen != p.sentGen {
		p.first, p.sentGen = true, p.gen
		rep := p.report
		p.mu.Unlock()
		done(rep[:], 0)
		return
	}
	p.pending = append(p.pending, vpadIn{seq: seq, done: done})
	p.mu.Unlock()
}

func (p *vpad) cancel(seq uint32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, x := range p.pending {
		if x.seq == seq {
			p.pending = append(p.pending[:i], p.pending[i+1:]...)
			return true
		}
	}
	return false
}

func (p *vpad) closed() { go p.close() }

// padList: the virtual controllers on this device, for Tools › USB over IP.
func padList() []map[string]any {
	vpads.Lock()
	defer vpads.Unlock()
	out := []map[string]any{}
	for _, p := range vpads.m {
		out = append(out, map[string]any{"num": p.num, "owner": p.owner, "label": p.label, "since": p.opened.Unix(), "inputs": p.inputs.Load()})
	}
	return out
}
