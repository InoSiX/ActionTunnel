package main

// ---------- USB over IP: the USB/IP wire protocol (after 1.0.2) ----------
//
// Action Tunnel carries the standard USB/IP protocol (the one Linux's usbip-host / vhci-hcd,
// usbipd-win and usbip-win2 speak) between the device a USB device is plugged into (the
// "server", or exporter) and the device that uses it (the "client", or importer). Every field
// is big-endian. The two phases on one stream:
//
//   1. handshake: OP_REQ_IMPORT {busid} -> OP_REP_IMPORT {status, device info}
//   2. URBs:      CMD_SUBMIT / CMD_UNLINK -> RET_SUBMIT / RET_UNLINK, matched by seqnum
//
// This file also serves a virtual (software) USB device over that protocol (usbVirtDev), which
// is how a controller held in a web browser becomes a real controller on a PC (usbip_vpad.go).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

const (
	usbipVersion = 0x0111

	usbipOpReqDevlist = 0x8005
	usbipOpRepDevlist = 0x0005
	usbipOpReqImport  = 0x8003
	usbipOpRepImport  = 0x0003

	usbipCmdSubmit = 1
	usbipCmdUnlink = 2
	usbipRetSubmit = 3
	usbipRetUnlink = 4

	usbipDirOut = 0
	usbipDirIn  = 1

	usbDevInfoLen = 312

	// Linux errno values, as USB/IP carries them in a URB's status
	usbErrNoEnt    = -2
	usbErrPipe     = -32 // a stall
	usbErrConnRst  = -104
	usbErrShutdown = -108
)

// Linux enum usb_device_speed, as USB/IP carries it.
const (
	usbSpeedLow   = 1
	usbSpeedFull  = 2
	usbSpeedHigh  = 3
	usbSpeedSuper = 5
	usbSpeedSPlus = 6
)

// usbDevInfo is struct usbip_usb_device (312 bytes) plus the interface triples a device list sends.
type usbDevInfo struct {
	Path, BusID                                                   string
	BusNum, DevNum, Speed                                         uint32
	Vendor, Product, BcdDevice                                    uint16
	Class, SubClass, Protocol, ConfigValue, NumConfigs, NumIfaces uint8
	Ifaces                                                        [][3]uint8
}

func (d *usbDevInfo) devID() uint32 { return d.BusNum<<16 | d.DevNum }

func (d *usbDevInfo) marshal() []byte {
	b := make([]byte, usbDevInfoLen)
	copy(b[0:255], d.Path)
	copy(b[256:287], d.BusID)
	be := binary.BigEndian
	be.PutUint32(b[288:], d.BusNum)
	be.PutUint32(b[292:], d.DevNum)
	be.PutUint32(b[296:], d.Speed)
	be.PutUint16(b[300:], d.Vendor)
	be.PutUint16(b[302:], d.Product)
	be.PutUint16(b[304:], d.BcdDevice)
	b[306], b[307], b[308] = d.Class, d.SubClass, d.Protocol
	b[309], b[310], b[311] = d.ConfigValue, d.NumConfigs, d.NumIfaces
	return b
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func parseUsbDevInfo(b []byte) usbDevInfo {
	be := binary.BigEndian
	return usbDevInfo{Path: cstr(b[0:256]), BusID: cstr(b[256:288]),
		BusNum: be.Uint32(b[288:]), DevNum: be.Uint32(b[292:]), Speed: be.Uint32(b[296:]),
		Vendor: be.Uint16(b[300:]), Product: be.Uint16(b[302:]), BcdDevice: be.Uint16(b[304:]),
		Class: b[306], SubClass: b[307], Protocol: b[308], ConfigValue: b[309], NumConfigs: b[310], NumIfaces: b[311]}
}

func usbipOpHeader(code uint16, status uint32) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint16(b[0:], usbipVersion)
	binary.BigEndian.PutUint16(b[2:], code)
	binary.BigEndian.PutUint32(b[4:], status)
	return b
}

func usbipBusID(s string) []byte {
	b := make([]byte, 32)
	copy(b[:31], s)
	return b
}

// usbipImport is the client half of the handshake: asks for busid, returns the device's info.
func usbipImport(rw io.ReadWriter, busid string) (usbDevInfo, error) {
	if _, err := rw.Write(append(usbipOpHeader(usbipOpReqImport, 0), usbipBusID(busid)...)); err != nil {
		return usbDevInfo{}, err
	}
	h := make([]byte, 8)
	if _, err := io.ReadFull(rw, h); err != nil {
		return usbDevInfo{}, fmt.Errorf("the device's side closed during the handshake: %w", err)
	}
	if binary.BigEndian.Uint16(h[2:]) != usbipOpRepImport {
		return usbDevInfo{}, fmt.Errorf("unexpected USB/IP answer %#04x", binary.BigEndian.Uint16(h[2:]))
	}
	if st := binary.BigEndian.Uint32(h[4:]); st != 0 {
		return usbDevInfo{}, fmt.Errorf("the device's side refused the import (status %d: in use, or no longer shared)", st)
	}
	b := make([]byte, usbDevInfoLen)
	if _, err := io.ReadFull(rw, b); err != nil {
		return usbDevInfo{}, err
	}
	return parseUsbDevInfo(b), nil
}

// usbipServeHandshake is the server half: answers a device list or an import. lookup gives the
// device a busid names; nil refuses. It returns the device imported (nil after a device list,
// whose connection ends there, as with usbipd).
func usbipServeHandshake(rw io.ReadWriter, list []usbDevInfo) (*usbDevInfo, error) {
	h := make([]byte, 8)
	if _, err := io.ReadFull(rw, h); err != nil {
		return nil, err
	}
	switch binary.BigEndian.Uint16(h[2:]) {
	case usbipOpReqDevlist:
		var out bytes.Buffer
		out.Write(usbipOpHeader(usbipOpRepDevlist, 0))
		binary.Write(&out, binary.BigEndian, uint32(len(list)))
		for i := range list {
			d := list[i]
			d.NumIfaces = uint8(len(d.Ifaces))
			out.Write(d.marshal())
			for _, f := range d.Ifaces {
				out.Write([]byte{f[0], f[1], f[2], 0})
			}
		}
		_, err := rw.Write(out.Bytes())
		return nil, err
	case usbipOpReqImport:
		bid := make([]byte, 32)
		if _, err := io.ReadFull(rw, bid); err != nil {
			return nil, err
		}
		want := cstr(bid)
		for i := range list {
			if list[i].BusID == want {
				d := list[i]
				_, err := rw.Write(append(usbipOpHeader(usbipOpRepImport, 0), d.marshal()...))
				return &d, err
			}
		}
		rw.Write(usbipOpHeader(usbipOpRepImport, 1))
		return nil, fmt.Errorf("no shared device %q", want)
	}
	return nil, errors.New("not a USB/IP request")
}

// usbipCmd is one CMD_SUBMIT or CMD_UNLINK as read from the client.
type usbipCmd struct {
	Cmd, Seq, DevID, Dir, EP uint32
	Flags                    uint32
	Len                      int32
	StartFrame, NPackets     int32
	Interval                 int32
	Setup                    [8]byte
	Data                     []byte // OUT data
	Iso                      []byte // iso packet descriptors (16 bytes each)
	Victim                   uint32 // CMD_UNLINK: the seqnum to cancel
}

// usbipReadCmd reads one command (the server side of phase 2). maxLen bounds a transfer.
func usbipReadCmd(r io.Reader) (*usbipCmd, error) {
	h := make([]byte, 48)
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, err
	}
	be := binary.BigEndian
	c := &usbipCmd{Cmd: be.Uint32(h[0:]), Seq: be.Uint32(h[4:]), DevID: be.Uint32(h[8:]), Dir: be.Uint32(h[12:]), EP: be.Uint32(h[16:])}
	switch c.Cmd {
	case usbipCmdSubmit:
		c.Flags = be.Uint32(h[20:])
		c.Len = int32(be.Uint32(h[24:]))
		c.StartFrame = int32(be.Uint32(h[28:]))
		c.NPackets = int32(be.Uint32(h[32:]))
		c.Interval = int32(be.Uint32(h[36:]))
		copy(c.Setup[:], h[40:48])
		if c.Len < 0 || c.Len > 16<<20 {
			return nil, fmt.Errorf("transfer of %d bytes refused", c.Len)
		}
		if c.Dir == usbipDirOut && c.Len > 0 {
			c.Data = make([]byte, c.Len)
			if _, err := io.ReadFull(r, c.Data); err != nil {
				return nil, err
			}
		}
		if c.NPackets > 0 && c.NPackets < 4096 {
			c.Iso = make([]byte, 16*int(c.NPackets))
			if _, err := io.ReadFull(r, c.Iso); err != nil {
				return nil, err
			}
		}
	case usbipCmdUnlink:
		c.Victim = be.Uint32(h[20:])
	default:
		return nil, fmt.Errorf("unknown USB/IP command %d", c.Cmd)
	}
	return c, nil
}

// usbipRetSubmitBytes builds a RET_SUBMIT. data is the IN data (nil for OUT); actual is what
// the transfer moved (len(data) for IN, the OUT length for OUT).
func usbipRetSubmitBytes(seq uint32, status int32, actual int, data []byte) []byte {
	b := make([]byte, 48, 48+len(data))
	be := binary.BigEndian
	be.PutUint32(b[0:], usbipRetSubmit)
	be.PutUint32(b[4:], seq)
	be.PutUint32(b[20:], uint32(status))
	be.PutUint32(b[24:], uint32(int32(actual)))
	return append(b, data...)
}

func usbipRetUnlinkBytes(seq uint32, status int32) []byte {
	b := make([]byte, 48)
	be := binary.BigEndian
	be.PutUint32(b[0:], usbipRetUnlink)
	be.PutUint32(b[4:], seq)
	be.PutUint32(b[20:], uint32(status))
	return b
}

// usbipSubmitBytes builds a CMD_SUBMIT (the client side; tests and the latency probe use it).
func usbipSubmitBytes(seq, devid, dir, ep uint32, length int, setup []byte, out []byte) []byte {
	b := make([]byte, 48, 48+len(out))
	be := binary.BigEndian
	be.PutUint32(b[0:], usbipCmdSubmit)
	be.PutUint32(b[4:], seq)
	be.PutUint32(b[8:], devid)
	be.PutUint32(b[12:], dir)
	be.PutUint32(b[16:], ep)
	be.PutUint32(b[24:], uint32(length))
	copy(b[40:48], setup)
	return append(b, out...)
}

// usbipReadRet reads one RET_SUBMIT / RET_UNLINK (the client side). in says whether the URB
// with that seqnum was an IN transfer (only those carry data back).
func usbipReadRet(r io.Reader, in func(seq uint32) bool) (cmd, seq uint32, status int32, data []byte, err error) {
	h := make([]byte, 48)
	if _, err = io.ReadFull(r, h); err != nil {
		return
	}
	be := binary.BigEndian
	cmd, seq, status = be.Uint32(h[0:]), be.Uint32(h[4:]), int32(be.Uint32(h[20:]))
	if cmd == usbipRetSubmit {
		n := int32(be.Uint32(h[24:]))
		if n > 0 && in(seq) {
			if n > 16<<20 {
				err = errors.New("answer too long")
				return
			}
			data = make([]byte, n)
			_, err = io.ReadFull(r, data)
		}
	}
	return
}

// ---------- a virtual USB device served over USB/IP ----------

// usbVirtDev is a USB device made in software. control answers endpoint 0 (the standard
// requests are answered for it from its descriptors first); submit takes the other endpoints'
// transfers and calls done once (now or later); cancel withdraws a pending one (true if it was
// still pending: its done must then never be called).
type usbVirtDev interface {
	info() usbDevInfo
	descriptor(typ, idx uint8) []byte
	control(setup [8]byte, out []byte) ([]byte, int32)
	submit(seq uint32, ep uint8, in bool, length int, out []byte, done func(data []byte, status int32))
	cancel(seq uint32) bool
	closed()
}

// serveVirtUsb serves dev on one USB/IP connection (handshake included) until it closes.
func serveVirtUsb(conn io.ReadWriteCloser, dev usbVirtDev) error {
	defer dev.closed()
	defer conn.Close()
	inf := dev.info()
	d, err := usbipServeHandshake(conn, []usbDevInfo{inf})
	if err != nil || d == nil {
		return err
	}
	var wmu sync.Mutex
	send := func(b []byte) {
		wmu.Lock()
		conn.Write(b)
		wmu.Unlock()
	}
	for {
		c, err := usbipReadCmd(conn)
		if err != nil {
			if errors.Is(err, io.EOF) || strings.Contains(err.Error(), "closed") {
				return nil
			}
			return err
		}
		if c.Cmd == usbipCmdUnlink {
			st := int32(0) // already done (its RET_SUBMIT went first)
			if dev.cancel(c.Victim) {
				st = usbErrConnRst
			}
			send(usbipRetUnlinkBytes(c.Seq, st))
			continue
		}
		in := c.Dir == usbipDirIn
		if c.EP == 0 {
			data, st := virtControl(dev, c.Setup, c.Data)
			if in {
				if len(data) > int(c.Len) {
					data = data[:c.Len]
				}
				send(usbipRetSubmitBytes(c.Seq, st, len(data), data))
			} else {
				send(usbipRetSubmitBytes(c.Seq, st, len(c.Data), nil))
			}
			continue
		}
		seq, outLen := c.Seq, len(c.Data)
		dev.submit(seq, uint8(c.EP), in, int(c.Len), c.Data, func(data []byte, st int32) {
			if in {
				send(usbipRetSubmitBytes(seq, st, len(data), data))
			} else {
				send(usbipRetSubmitBytes(seq, st, outLen, nil))
			}
		})
	}
}

// virtControl answers the standard requests from the device's descriptors, the rest by the device.
func virtControl(dev usbVirtDev, s [8]byte, out []byte) ([]byte, int32) {
	reqType, req := s[0], s[1]
	wValue := binary.LittleEndian.Uint16(s[2:])
	if reqType&0x60 == 0 { // standard
		switch req {
		case 0x06: // GET_DESCRIPTOR
			if b := dev.descriptor(uint8(wValue>>8), uint8(wValue)); b != nil {
				return b, 0
			}
			return nil, usbErrPipe
		case 0x00: // GET_STATUS
			return []byte{0, 0}, 0
		case 0x08: // GET_CONFIGURATION
			return []byte{1}, 0
		case 0x0A: // GET_INTERFACE
			return []byte{0}, 0
		case 0x01, 0x03, 0x05, 0x09, 0x0B: // CLEAR/SET_FEATURE, SET_ADDRESS, SET_CONFIGURATION, SET_INTERFACE
			return nil, 0
		}
	}
	return dev.control(s, out)
}

// usbStringDesc: a USB string descriptor (UTF-16LE).
func usbStringDesc(s string) []byte {
	b := []byte{0, 3}
	for _, r := range s {
		if r > 0xFFFF {
			r = '?'
		}
		b = append(b, byte(r), byte(r>>8))
	}
	b[0] = byte(len(b))
	return b
}
