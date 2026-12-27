package main

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// usbEventNodes: the /dev/input/eventN of a USB device, found under its sysfs folder.
func usbEventNodes(busid string) []string {
	root, err := filepath.EvalSymlinks(filepath.Join(usbSysRoot, "bus", "usb", "devices", busid))
	if err != nil || !usbBusIDRe.MatchString(busid) {
		return nil
	}
	var out []string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if ok, _ := filepath.Match("event[0-9]*", d.Name()); ok {
				out = append(out, "/dev/input/"+d.Name())
			}
		}
		return nil
	})
	return out
}

func evIoctl(f *os.File, nr uintptr, size uintptr, p unsafe.Pointer) bool {
	const read = 2
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), read<<30|size<<16|'E'<<8|nr, uintptr(p))
	return e == 0
}

// usbOpenEvPad opens the device's gamepad events (the node with a south button).
func usbOpenEvPad(dev *usbLocalDev) (io.ReadCloser, *evPad, error) {
	for _, node := range usbEventNodes(dev.BusID) {
		f, err := os.Open(node)
		if err != nil {
			continue
		}
		var keys [96]byte // EVIOCGBIT(EV_KEY)
		if !evIoctl(f, 0x20+padEvKey, unsafe.Sizeof(keys), unsafe.Pointer(&keys)) || keys[0x130/8]&(1<<(0x130%8)) == 0 {
			f.Close()
			continue
		}
		p := &evPad{xbox: dev.VID == 0x045e, rng: map[uint16][2]int32{}}
		for _, code := range []uint16{0, 1, 2, 3, 4, 5} {
			var a [6]int32 // struct input_absinfo: value, min, max, fuzz, flat, resolution
			if evIoctl(f, uintptr(0x40+code), unsafe.Sizeof(a), unsafe.Pointer(&a)) && a[2] > a[1] {
				p.rng[code] = [2]int32{a[1], a[2]}
				p.event(padEvAbs, code, a[0])
			}
		}
		_, rx := p.rng[3]
		p.rightOnZ = !rx
		return f, p, nil
	}
	return nil, nil, errors.New("no gamepad events for that device")
}

// usbReadEvent reads one struct input_event (its time is 8 or 16 bytes, by the CPU).
func usbReadEvent(r io.Reader) (typ, code uint16, v int32, err error) {
	var b [24]byte
	t := int(unsafe.Sizeof(syscall.Timeval{}))
	if _, err = io.ReadFull(r, b[:t+8]); err != nil {
		return
	}
	return binary.NativeEndian.Uint16(b[t:]), binary.NativeEndian.Uint16(b[t+2:]), int32(binary.NativeEndian.Uint32(b[t+4:])), nil
}
