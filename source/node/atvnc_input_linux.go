//go:build linux

package main

// Action Tunnel VNC: the viewer's keyboard and pointer, as two virtual input devices
// (uinput). The desktop (labwc, wayfire, X11) takes them like a plugged-in keyboard and an
// absolute mouse (the kind virtual machines use), so nothing in the session needs setting up
// and it works at the login screen too.
//
// Keys arrive as X keysyms and are typed on a US layout: a character that needs Shift there
// gets Shift pressed around it when the viewer did not already hold it.

import (
	"encoding/binary"
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	evSyn, evKey, evRel, evAbs = 0, 1, 2, 3
	relHWheel, relWheel        = 6, 8
	absX, absY                 = 0, 1
	btnLeft, btnRight, btnMid  = 0x110, 0x111, 0x112
	keyLeftShift               = 42
	vncAbsMax                  = 32767
)

func uiIOW(nr, size uintptr) uintptr { return 1<<30 | size<<16 | 'U'<<8 | nr }
func uiIO(nr uintptr) uintptr        { return 'U'<<8 | nr }

var (
	uiDevCreate  = uiIO(1)
	uiDevSetup   = uiIOW(3, unsafe.Sizeof(uinputSetup{}))
	uiAbsSetup   = uiIOW(4, unsafe.Sizeof(uinputAbsSetup{}))
	uiSetEvBit   = uiIOW(100, 4)
	uiSetKeyBit  = uiIOW(101, 4)
	uiSetRelBit  = uiIOW(102, 4)
	uiSetAbsBit  = uiIOW(103, 4)
	uiDevDestroy = uiIO(2)
)

type uinputSetup struct {
	bustype, vendor, product, version uint16
	name                              [80]byte
	ffMax                             uint32
}

type uinputAbsSetup struct {
	code                             uint16
	_                                uint16
	value, min, max, fuzz, flat, res int32
}

type uinputDev struct{ fd int }

func uiioctl(fd int, req uintptr, arg uintptr) error {
	_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, arg)
	if e != 0 {
		return e
	}
	return nil
}

func newUinput(name string, product uint16, setup func(fd int) error) (*uinputDev, error) {
	fd, err := unix.Open("/dev/uinput", unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := setup(fd); err != nil {
		unix.Close(fd)
		return nil, err
	}
	s := uinputSetup{bustype: 0x06 /* BUS_VIRTUAL */, vendor: 0x4154, product: product, version: 1}
	copy(s.name[:], name)
	if err := uiioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&s))); err != nil {
		unix.Close(fd)
		return nil, err
	}
	if err := uiioctl(fd, uiDevCreate, 0); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &uinputDev{fd: fd}, nil
}

// emit writes input_event structs (64-bit time: two longs, then type, code, value).
func (d *uinputDev) emit(evs ...[3]int32) {
	b := make([]byte, 0, len(evs)*24)
	for _, e := range evs {
		var ev [24]byte
		binary.LittleEndian.PutUint16(ev[16:], uint16(e[0]))
		binary.LittleEndian.PutUint16(ev[18:], uint16(e[1]))
		binary.LittleEndian.PutUint32(ev[20:], uint32(e[2]))
		b = append(b, ev[:]...)
	}
	unix.Write(d.fd, b)
}

func (d *uinputDev) close() {
	uiioctl(d.fd, uiDevDestroy, 0)
	unix.Close(d.fd)
}

// vncUinput is shared by all viewers and made at the first one.
type vncUinput struct {
	mu        sync.Mutex
	kbd, ptr  *uinputDev
	buttons   uint8
	down      map[uint32]int // keysym -> key code held
	shiftHeld bool
}

var vncInputOnce struct {
	sync.Mutex
	in  *vncUinput
	err error
}

func vncSharedInput() (vncInput, error) {
	vncInputOnce.Lock()
	defer vncInputOnce.Unlock()
	if vncInputOnce.in != nil {
		return vncInputOnce.in, nil
	}
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return nil, errors.New("input needs a 64-bit system")
	}
	kbd, err := newUinput("Action Tunnel VNC keyboard", 1, func(fd int) error {
		uiioctl(fd, uiSetEvBit, evKey)
		for k := 1; k < 249; k++ {
			uiioctl(fd, uiSetKeyBit, uintptr(k))
		}
		return nil
	})
	if err != nil {
		return nil, errors.New("no virtual keyboard (/dev/uinput): " + err.Error())
	}
	ptr, err := newUinput("Action Tunnel VNC pointer", 2, func(fd int) error {
		uiioctl(fd, uiSetEvBit, evKey)
		uiioctl(fd, uiSetEvBit, evRel)
		uiioctl(fd, uiSetEvBit, evAbs)
		for _, b := range []uintptr{btnLeft, btnRight, btnMid} {
			uiioctl(fd, uiSetKeyBit, b)
		}
		uiioctl(fd, uiSetRelBit, relWheel)
		uiioctl(fd, uiSetRelBit, relHWheel)
		for _, a := range []uint16{absX, absY} {
			uiioctl(fd, uiSetAbsBit, uintptr(a))
			s := uinputAbsSetup{code: a, max: vncAbsMax}
			if err := uiioctl(fd, uiAbsSetup, uintptr(unsafe.Pointer(&s))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		kbd.close()
		return nil, errors.New("no virtual pointer (/dev/uinput): " + err.Error())
	}
	vncInputOnce.in = &vncUinput{kbd: kbd, ptr: ptr, down: map[uint32]int{}}
	return vncInputOnce.in, nil
}

func (u *vncUinput) Pointer(x, y int, buttons uint8, w, h int) {
	if w <= 1 || h <= 1 {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	evs := [][3]int32{{evAbs, absX, int32(min(max(x, 0), w-1) * vncAbsMax / (w - 1))}, {evAbs, absY, int32(min(max(y, 0), h-1) * vncAbsMax / (h - 1))}}
	for i, code := range []int32{btnLeft, btnMid, btnRight} {
		bit := uint8(1) << i
		if (buttons^u.buttons)&bit != 0 {
			v := int32(0)
			if buttons&bit != 0 {
				v = 1
			}
			evs = append(evs, [3]int32{evKey, code, v})
		}
	}
	// wheel: buttons 4/5 up/down, 6/7 left/right, one notch per press
	pressed := buttons &^ u.buttons
	if pressed&8 != 0 {
		evs = append(evs, [3]int32{evRel, relWheel, 1})
	}
	if pressed&16 != 0 {
		evs = append(evs, [3]int32{evRel, relWheel, -1})
	}
	if pressed&32 != 0 {
		evs = append(evs, [3]int32{evRel, relHWheel, -1})
	}
	if pressed&64 != 0 {
		evs = append(evs, [3]int32{evRel, relHWheel, 1})
	}
	u.buttons = buttons
	evs = append(evs, [3]int32{evSyn, 0, 0})
	u.ptr.emit(evs...)
}

func (u *vncUinput) Key(sym uint32, down bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !down {
		code, ok := u.down[sym]
		if !ok {
			code, _ = vncKeyCode(sym)
		}
		delete(u.down, sym)
		if code > 0 {
			u.kbd.emit([3]int32{evKey, int32(code), 0}, [3]int32{evSyn, 0, 0})
		}
		if sym == 0xffe1 || sym == 0xffe2 {
			u.shiftHeld = false
		}
		return
	}
	code, shift := vncKeyCode(sym)
	if code == 0 {
		return
	}
	if sym == 0xffe1 || sym == 0xffe2 {
		u.shiftHeld = true
	}
	u.down[sym] = code
	if shift && !u.shiftHeld { // e.g. "!" from a viewer that sends characters, not keys
		u.kbd.emit([3]int32{evKey, keyLeftShift, 1}, [3]int32{evKey, int32(code), 1}, [3]int32{evSyn, 0, 0},
			[3]int32{evKey, int32(code), 0}, [3]int32{evKey, keyLeftShift, 0}, [3]int32{evSyn, 0, 0})
		delete(u.down, sym)
		return
	}
	u.kbd.emit([3]int32{evKey, int32(code), 1}, [3]int32{evSyn, 0, 0})
}

// code presses or releases a key by its Linux code.
func (u *vncUinput) code(c int, down bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	v := int32(0)
	if down {
		v = 1
	}
	u.kbd.emit([3]int32{evKey, int32(c), v}, [3]int32{evSyn, 0, 0})
}

// vncKeyCode: the Linux key code for an X keysym (US layout), and whether Shift makes it.
func vncKeyCode(sym uint32) (int, bool) {
	if sym >= 'a' && sym <= 'z' {
		return vncLetters[sym-'a'], false
	}
	if sym >= 'A' && sym <= 'Z' {
		return vncLetters[sym-'A'], true
	}
	if sym >= 0xffbe && sym <= 0xffc9 { // F1-F12
		if sym <= 0xffc7 {
			return 59 + int(sym-0xffbe), false
		}
		return 87 + int(sym-0xffc8), false
	}
	if c, ok := vncKeys[sym]; ok {
		return c[0], c[1] == 1
	}
	return 0, false
}

var vncLetters = [26]int{30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45, 21, 44}

var vncKeys = map[uint32][2]int{
	'1': {2, 0}, '2': {3, 0}, '3': {4, 0}, '4': {5, 0}, '5': {6, 0}, '6': {7, 0}, '7': {8, 0}, '8': {9, 0}, '9': {10, 0}, '0': {11, 0},
	'!': {2, 1}, '@': {3, 1}, '#': {4, 1}, '$': {5, 1}, '%': {6, 1}, '^': {7, 1}, '&': {8, 1}, '*': {9, 1}, '(': {10, 1}, ')': {11, 1},
	'-': {12, 0}, '_': {12, 1}, '=': {13, 0}, '+': {13, 1}, '[': {26, 0}, '{': {26, 1}, ']': {27, 0}, '}': {27, 1},
	';': {39, 0}, ':': {39, 1}, '\'': {40, 0}, '"': {40, 1}, '`': {41, 0}, '~': {41, 1}, '\\': {43, 0}, '|': {43, 1},
	',': {51, 0}, '<': {51, 1}, '.': {52, 0}, '>': {52, 1}, '/': {53, 0}, '?': {53, 1}, ' ': {57, 0},
	0xff08: {14, 0}, 0xff09: {15, 0}, 0xfe20: {15, 0}, 0xff0d: {28, 0}, 0xff1b: {1, 0}, 0xffff: {111, 0},
	0xff50: {102, 0}, 0xff51: {105, 0}, 0xff52: {103, 0}, 0xff53: {106, 0}, 0xff54: {108, 0}, 0xff55: {104, 0},
	0xff56: {109, 0}, 0xff57: {107, 0}, 0xff63: {110, 0}, 0xff61: {99, 0}, 0xff13: {119, 0}, 0xff14: {70, 0},
	0xffe1: {42, 0}, 0xffe2: {54, 0}, 0xffe3: {29, 0}, 0xffe4: {97, 0}, 0xffe9: {56, 0}, 0xffea: {100, 0},
	0xffe7: {125, 0}, 0xffe8: {126, 0}, 0xffeb: {125, 0}, 0xffec: {126, 0}, 0xffe5: {58, 0}, 0xff7f: {69, 0},
	0xff67: {127, 0}, 0xfe03: {100, 0}, 0xff7e: {100, 0},
	// keypad
	0xffb0: {82, 0}, 0xffb1: {79, 0}, 0xffb2: {80, 0}, 0xffb3: {81, 0}, 0xffb4: {75, 0}, 0xffb5: {76, 0},
	0xffb6: {77, 0}, 0xffb7: {71, 0}, 0xffb8: {72, 0}, 0xffb9: {73, 0}, 0xffaa: {55, 0}, 0xffab: {78, 0},
	0xffad: {74, 0}, 0xffae: {83, 0}, 0xffaf: {98, 0}, 0xff8d: {96, 0},
	0xff95: {71, 0}, 0xff96: {75, 0}, 0xff97: {72, 0}, 0xff98: {77, 0}, 0xff99: {80, 0}, 0xff9a: {73, 0},
	0xff9b: {81, 0}, 0xff9c: {79, 0}, 0xff9d: {76, 0}, 0xff9e: {82, 0}, 0xff9f: {83, 0},
}
