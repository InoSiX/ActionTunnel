package main

// ---------- USB over IP (Tools › USB over IP, after 1.0.2) ----------
//
// A USB device plugged into one Cluster Node is used by another as if it were plugged in there:
// the standard USB/IP protocol (usbip_proto.go) between the operating systems' own USB/IP
// drivers, carried inside the cluster's encrypted node-to-node connection (TLS, the same one
// Files and Remote Desktop use). Nothing is opened on the router and no USB/IP port is exposed.
//
//   device's node: usbExportLocal   (Linux usbip-host via sysfs, Windows usbipd-win)
//        │  at-tunnel over the peer HTTPS connection, GET /api/usb/import (user assertion)
//   using node:    usbAttachLocal   (Linux vhci-hcd via sysfs, Windows usbip-win2)
//
// Two ways to carry it, chosen per device (the device's kind picks the default):
//
//   Lossless  every byte arrives, in order, whatever the network does: large buffers, a patient
//             connection (15 s keep-alive), any path including the Cluster Master's relay.
//             For drives, security keys, smart cards, serial adapters and programmers,
//             printers and scanners, licence dongles, network and Bluetooth adapters.
//   Low Lag   the smallest delay: small buffers (no queue builds up behind a slow link), the
//             packets marked for expedited forwarding (DSCP EF), a dead link noticed in about
//             3 s instead of hanging, and for controllers held in a browser, state messages
//             over an unordered WebRTC channel where the newest state wins (usbip_vpad.go),
//             the same way Play Together carries them.
//             For game controllers, keyboards and mice, audio and MIDI, webcams and the rest.
//
// USB/IP itself cannot drop a packet (each request waits for its answer), so between two nodes
// both modes deliver everything; Low Lag trades buffering and patience for delay. Only the
// browser controller path (Play Together) really skips stale input.
//
// Encryption stays on in both modes: TestUsbEncryptionLatency measures it at about one
// microsecond per round trip of a controller message (AES-GCM, TLS 1.3), against milliseconds of
// network delay, so an unencrypted option would buy nothing that could be felt.
//
// Guests (no Action Tunnel, no account) share from a web browser through a link: usbip_guest.go.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	usbModeLossless = "lossless"
	usbModeLowLag   = "lowlag"
	usbSettle       = 3 * time.Second
)

type usbModeSpec struct {
	ID, Name, Short, Long string
	Buf                   int
	KeepAlive             time.Duration
	KeepCount             int
	TOS                   int
}

var usbModes = []usbModeSpec{
	{ID: usbModeLossless, Name: "Lossless", Short: "Every byte, in order",
		Long: "Nothing is ever dropped or reordered and a slow network only slows it down. For drives, security keys, smart cards, serial adapters, printers and anything that must not lose data.",
		Buf:  4 << 20, KeepAlive: 15 * time.Second, KeepCount: 4},
	{ID: usbModeLowLag, Name: "Low Lag", Short: "Newest input first",
		Long: "The shortest delay: no queue builds up, packets are marked urgent, and a lost link is noticed in seconds. Controllers from a browser skip stale input. For game controllers, keyboards, mice, audio and webcams.",
		Buf:  64 << 10, KeepAlive: time.Second, KeepCount: 3, TOS: 0xB8},
}

func usbMode(id string) usbModeSpec {
	for _, m := range usbModes {
		if m.ID == id {
			return m
		}
	}
	return usbModes[1]
}

func usbModeOK(id string) bool { return id == usbModeLossless || id == usbModeLowLag }

// usbTune sets a connection's socket for a mode (a no-op for anything but TCP underneath).
func usbTune(c net.Conn, mode string) {
	for {
		switch x := c.(type) {
		case *tls.Conn:
			c = x.NetConn()
			continue
		case *trackedConn:
			c = x.Conn
			continue
		}
		break
	}
	t, ok := c.(*net.TCPConn)
	if !ok {
		return
	}
	m := usbMode(mode)
	t.SetNoDelay(true)
	t.SetReadBuffer(m.Buf)
	t.SetWriteBuffer(m.Buf)
	t.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: m.KeepAlive, Interval: m.KeepAlive, Count: m.KeepCount})
	if m.TOS != 0 {
		setTOS(t, m.TOS)
	}
}

// ---------- what kind of device it is ----------

type usbCat struct {
	ID, Name, Mode string
	Rank           int
}

// Ranked: the likely ones first (security keys, controllers, drives), then the rest.
var usbCats = []usbCat{
	{"securitykey", "Security key", usbModeLossless, 1},
	{"gamepad", "Game controller", usbModeLowLag, 2},
	{"storage", "Drive", usbModeLossless, 3},
	{"smartcard", "Smart card reader", usbModeLossless, 4},
	{"serial", "Serial adapter or programmer", usbModeLossless, 5},
	{"dongle", "Licence dongle", usbModeLossless, 6},
	{"printer", "Printer or scanner", usbModeLossless, 7},
	{"keyboard", "Keyboard or mouse", usbModeLowLag, 8},
	{"audio", "Audio or MIDI", usbModeLowLag, 9},
	{"camera", "Webcam or video", usbModeLowLag, 10},
	{"input", "Other input device", usbModeLowLag, 11},
	{"network", "Network or Bluetooth adapter", usbModeLossless, 12},
	{"phone", "Phone or tablet", usbModeLossless, 13},
	{"other", "Other", usbModeLowLag, 20},
}

func usbCatByID(id string) usbCat {
	for _, c := range usbCats {
		if c.ID == id {
			return c
		}
	}
	return usbCats[len(usbCats)-1]
}

// Vendors whose devices are almost always one kind.
var usbVendorKind = map[uint16]string{
	0x1050: "securitykey", // Yubico
	0x096e: "securitykey", // Feitian
	0x20a0: "securitykey", // Nitrokey (and other open hardware)
	0x1ea8: "securitykey", // Thetis
	0x311f: "securitykey", // Token2
	0x32a3: "securitykey", // Token2
	0x054c: "gamepad",     // Sony
	0x057e: "gamepad",     // Nintendo
	0x2dc8: "gamepad",     // 8BitDo
	0x28de: "gamepad",     // Valve
	0x0e6f: "gamepad",     // PDP
	0x0f0d: "gamepad",     // Hori
	0x24c6: "gamepad",     // PowerA
	0x1532: "",            // Razer: by interface
	0x0403: "serial",      // FTDI
	0x1a86: "serial",      // WCH (CH340)
	0x10c4: "serial",      // Silicon Labs CP210x
	0x067b: "serial",      // Prolific
	0x2341: "serial",      // Arduino
	0x2e8a: "serial",      // Raspberry Pi (Pico)
	0x303a: "serial",      // Espressif
	0x064f: "dongle",      // WIBU CodeMeter
	0x0529: "dongle",      // SafeNet / Sentinel HASP
	0x04b9: "dongle",      // SafeNet
	0x0a89: "dongle",      // Guardant
	0x18d1: "phone",       // Google (Android)
	0x05ac: "phone",       // Apple
	0x04e8: "phone",       // Samsung
}

// Exact devices that a vendor rule would get wrong.
var usbProductKind = map[[2]uint16]string{
	{0x18d1, 0x5026}: "securitykey", // Google Titan
	{0x18d1, 0x9470}: "securitykey", // Google Titan v2
	{0x0483, 0xa2ca}: "securitykey", // SoloKeys
	{0x1209, 0x5070}: "securitykey", // SoloKeys v2
	{0x1d50, 0x60fc}: "securitykey", // OnlyKey
	{0x04e8, 0x6860}: "phone",
	{0x0483, 0x3748}: "serial", // ST-Link
	{0x0483, 0x374b}: "serial",
	{0x045e, 0x028e}: "gamepad", // Xbox 360
	{0x045e, 0x02ea}: "gamepad", // Xbox One
	{0x045e, 0x0b12}: "gamepad", // Xbox Series
	{0x045e, 0x0b13}: "gamepad",
	{0x046d, 0xc21d}: "gamepad", // Logitech F310
	{0x046d, 0xc21e}: "gamepad", // F510
	{0x046d, 0xc21f}: "gamepad", // F710
	{0x046d, 0xc216}: "gamepad", // Dual Action
	{0x054c, 0x0ce6}: "gamepad", // DualSense (Sony's other devices are cameras, storage…)
}

// usbClassify: the device's kind from what is known of it (interfaces, HID usages, the
// Windows device classes, names).
func usbClassify(d *usbLocalDev) usbCat {
	has := func(cls uint8) bool {
		if d.Class == cls {
			return true
		}
		for _, f := range d.Ifaces {
			if f[0] == cls {
				return true
			}
		}
		return false
	}
	hid := func(k string) bool {
		for _, h := range d.HID {
			if h == k {
				return true
			}
		}
		return false
	}
	win := func(k string) bool {
		for _, w := range d.WinClass {
			if strings.EqualFold(w, k) {
				return true
			}
		}
		return false
	}
	name := strings.ToLower(d.Name + " " + d.Maker)
	word := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(name, w) {
				return true
			}
		}
		return false
	}
	if k := usbProductKind[[2]uint16{d.VID, d.PID}]; k != "" {
		return usbCatByID(k)
	}
	switch {
	case hid("fido") || word("security key", "fido", "yubikey", "u2f", "passkey"):
		return usbCatByID("securitykey")
	// "controller" alone also names RGB/LED, fan, hub and host controllers (ASUS "AURA LED
	// Controller" on a motherboard): those are not game controllers
	case hid("gamepad") || win("XnaComposite") || win("XboxComposite") || word("gamepad", "joystick", "xbox", "dualshock", "dualsense", "joy-con") ||
		word("controller") && !word("led", "rgb", "aura", "light", "fan", "pump", "cooler", "commander", "hub", "host", "usb controller", "bluetooth", "raid", "sata", "nvme", "storage", "power", "ups", "system controller", "consumer control", "vendor") ||
		(has(0xFF) && len(d.Ifaces) > 0 && d.Ifaces[0][1] == 0x5D) || (has(0x58) && d.VID == 0x045e):
		return usbCatByID("gamepad")
	case has(0x0B) || win("SmartCardReader"):
		if usbVendorKind[d.VID] == "securitykey" {
			return usbCatByID("securitykey")
		}
		return usbCatByID("smartcard")
	}
	if k := usbVendorKind[d.VID]; k != "" {
		if k != "phone" || has(0x06) || has(0xFF) || win("WPD") {
			return usbCatByID(k)
		}
	}
	switch {
	case has(0x08) || win("DiskDrive") || word("mass storage", "flash drive", "card reader", "ssd", "hard drive"):
		return usbCatByID("storage")
	case has(0x07) || has(0x06) && !has(0xFF) || win("Printer") || win("Image") && !word("camera", "webcam") || word("printer", "scanner"):
		return usbCatByID("printer")
	case has(0x0E) || win("Camera") || word("webcam", "camera"):
		return usbCatByID("camera")
	case has(0x01) || win("MEDIA") || win("AudioEndpoint") || word("audio", "headset", "microphone", "midi", "speaker", "dac"):
		return usbCatByID("audio")
	case hid("keyboard") || hid("mouse") || win("Keyboard") || win("Mouse") || word("keyboard", "mouse", "receiver"):
		return usbCatByID("keyboard")
	case has(0x02) || has(0x0A) || win("Ports") || word("serial", "uart", "com port", "programmer", "debugger"):
		return usbCatByID("serial")
	case has(0xE0) || win("Bluetooth") || win("Net") || word("bluetooth", "ethernet", "wireless", "wi-fi", "wlan", "lan adapter"):
		return usbCatByID("network")
	case has(0x03) || win("HIDClass"):
		return usbCatByID("input")
	}
	return usbCatByID("other")
}

// usbLocalDev is one USB device plugged into this node.
type usbLocalDev struct {
	BusID    string     `json:"busid"`
	Name     string     `json:"name"`
	Maker    string     `json:"maker,omitempty"`
	VID      uint16     `json:"vid"`
	PID      uint16     `json:"pid"`
	Speed    uint32     `json:"speed"`
	Driver   string     `json:"driver,omitempty"`
	Shared   bool       `json:"shared,omitempty"`  // already bound for USB/IP (usbip-host / usbipd)
	InUse    string     `json:"inUse,omitempty"`   // the session using it now
	NoBusID  bool       `json:"noBusId,omitempty"` // Windows without usbipd-win: listed, not sharable
	Category string     `json:"category"`
	CatName  string     `json:"catName"`
	Mode     string     `json:"mode"`
	Rank     int        `json:"rank"`
	Likely   bool       `json:"likely,omitempty"`
	Ifaces   [][3]uint8 `json:"-"`
	HID      []string   `json:"-"`
	WinClass []string   `json:"-"`
	Class    uint8      `json:"class"`
	info     usbDevInfo
}

func usbFinish(l []usbLocalDev) []usbLocalDev {
	for i := range l {
		c := usbClassify(&l[i])
		l[i].Category, l[i].CatName, l[i].Mode, l[i].Rank = c.ID, c.Name, c.Mode, c.Rank
		l[i].Likely = c.Rank <= 3
		if l[i].Name == "" {
			l[i].Name = fmt.Sprintf("USB device %04x:%04x", l[i].VID, l[i].PID)
		}
	}
	sort.SliceStable(l, func(i, j int) bool {
		if l[i].Rank != l[j].Rank {
			return l[i].Rank < l[j].Rank
		}
		return l[i].Name < l[j].Name
	})
	return l
}

// ---------- Linux sysfs (also read by the tests from a made-up tree) ----------

var usbBusIDRe = regexp.MustCompile(`^\d+-\d+(\.\d+)*$`)

func sysRead(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func sysHex(p string) uint64 {
	v, _ := strconv.ParseUint(sysRead(p), 16, 32)
	return v
}

func sysDec(p string) uint64 {
	v, _ := strconv.ParseUint(sysRead(p), 10, 32)
	return v
}

// usbSpeedFromMbps: sysfs "speed" (1.5, 12, 480, 5000, 10000…) as USB/IP's speed.
func usbSpeedFromMbps(s string) uint32 {
	switch s {
	case "1.5":
		return usbSpeedLow
	case "12":
		return usbSpeedFull
	case "480":
		return usbSpeedHigh
	case "5000":
		return usbSpeedSuper
	case "":
		return usbSpeedHigh
	}
	if v, err := strconv.Atoi(s); err == nil && v > 5000 {
		return usbSpeedSPlus
	}
	return usbSpeedHigh
}

// hidUsages: what a HID report descriptor says the device is (a rough scan of its first
// usage page / usage pairs, enough to tell controllers, keys and keyboards apart).
func hidUsages(rd []byte) []string {
	var out []string
	add := func(s string) {
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	page := uint32(0)
	for i := 0; i < len(rd); {
		b := rd[i]
		if b == 0xFE { // long item
			if i+1 >= len(rd) {
				break
			}
			i += 3 + int(rd[i+1])
			continue
		}
		size := int(b & 3)
		if size == 3 {
			size = 4
		}
		if i+1+size > len(rd) {
			break
		}
		var v uint32
		for k := 0; k < size; k++ {
			v |= uint32(rd[i+1+k]) << (8 * k)
		}
		switch b & 0xFC {
		case 0x04: // usage page
			page = v
			if page == 0xF1D0 {
				add("fido")
			}
		case 0x08: // usage
			if size == 4 {
				page, v = v>>16, v&0xFFFF
			}
			if page == 0x01 {
				switch v {
				case 0x04, 0x05:
					add("gamepad")
				case 0x06:
					add("keyboard")
				case 0x02:
					add("mouse")
				}
			}
		}
		i += 1 + size
	}
	return out
}

// usbScanSysfs lists the devices under root/bus/usb/devices (root is "/sys" on a real system).
func usbScanSysfs(root string) []usbLocalDev {
	base := filepath.Join(root, "bus", "usb", "devices")
	ents, _ := os.ReadDir(base)
	var out []usbLocalDev
	for _, e := range ents {
		id := e.Name()
		if !usbBusIDRe.MatchString(id) {
			continue
		}
		p := filepath.Join(base, id)
		cls := uint8(sysHex(filepath.Join(p, "bDeviceClass")))
		if cls == 0x09 { // hubs
			continue
		}
		// a device borrowed from another node (vhci_hcd, USB over IP) is not this node's to share
		if l, err := os.Readlink(p); err == nil && strings.Contains(l, "vhci_hcd") {
			continue
		}
		// a Synology NAS's own boot flash (f400:f400 "DiskStation" / synoboot): never offered
		if v, pr := sysHex(filepath.Join(p, "idVendor")), sysHex(filepath.Join(p, "idProduct")); v == 0xf400 && pr == 0xf400 ||
			strings.EqualFold(sysRead(filepath.Join(p, "product")), "DiskStation") || strings.Contains(strings.ToLower(sysRead(filepath.Join(p, "product"))), "synoboot") {
			continue
		}
		d := usbLocalDev{BusID: id, VID: uint16(sysHex(filepath.Join(p, "idVendor"))), PID: uint16(sysHex(filepath.Join(p, "idProduct"))),
			Name: sysRead(filepath.Join(p, "product")), Maker: sysRead(filepath.Join(p, "manufacturer")), Class: cls,
			Speed: usbSpeedFromMbps(sysRead(filepath.Join(p, "speed")))}
		if l, err := os.Readlink(filepath.Join(p, "driver")); err == nil {
			d.Driver = filepath.Base(l)
		}
		d.Shared = d.Driver == "usbip-host"
		ifs, _ := filepath.Glob(filepath.Join(base, id+":*"))
		sort.Strings(ifs)
		for _, f := range ifs {
			ic := [3]uint8{uint8(sysHex(filepath.Join(f, "bInterfaceClass"))), uint8(sysHex(filepath.Join(f, "bInterfaceSubClass"))), uint8(sysHex(filepath.Join(f, "bInterfaceProtocol")))}
			d.Ifaces = append(d.Ifaces, ic)
			if ic[0] == 0x03 {
				rds, _ := filepath.Glob(filepath.Join(f, "*", "report_descriptor"))
				for _, rd := range rds {
					if b, err := os.ReadFile(rd); err == nil {
						d.HID = append(d.HID, hidUsages(b)...)
					}
				}
				if ic[1] == 1 && ic[2] == 1 {
					d.HID = append(d.HID, "keyboard")
				} else if ic[1] == 1 && ic[2] == 2 {
					d.HID = append(d.HID, "mouse")
				}
			}
		}
		d.info = usbDevInfo{Path: p, BusID: id, BusNum: uint32(sysDec(filepath.Join(p, "busnum"))), DevNum: uint32(sysDec(filepath.Join(p, "devnum"))),
			Speed: d.Speed, Vendor: d.VID, Product: d.PID, BcdDevice: uint16(sysHex(filepath.Join(p, "bcdDevice"))),
			Class: cls, SubClass: uint8(sysHex(filepath.Join(p, "bDeviceSubClass"))), Protocol: uint8(sysHex(filepath.Join(p, "bDeviceProtocol"))),
			ConfigValue: uint8(sysDec(filepath.Join(p, "bConfigurationValue"))), NumConfigs: uint8(sysDec(filepath.Join(p, "bNumConfigurations"))),
			NumIfaces: uint8(sysDec(filepath.Join(p, "bNumInterfaces"))), Ifaces: d.Ifaces}
		out = append(out, d)
	}
	return usbFinish(out)
}

// ---------- streams ----------

// usbStream counts what passes and says when it closed.
type usbStream struct {
	io.ReadWriteCloser
	r        io.Reader // a bufio.Reader that may already hold bytes
	once     sync.Once
	done     chan struct{}
	rx, tx   atomic.Int64
	lastUsed atomic.Int64
	chord    *usbChord // a shared keyboard's traffic is watched for the unplug keys
}

func newUsbStream(c io.ReadWriteCloser, r io.Reader) *usbStream {
	if r == nil {
		r = c
	}
	s := &usbStream{ReadWriteCloser: c, r: r, done: make(chan struct{})}
	s.lastUsed.Store(time.Now().Unix())
	return s
}

func (s *usbStream) Read(b []byte) (int, error) {
	n, err := s.r.Read(b)
	if n > 0 {
		s.rx.Add(int64(n))
		if s.chord != nil {
			s.chord.fromUser(b[:n])
		}
		s.lastUsed.Store(time.Now().Unix())
	}
	return n, err
}

func (s *usbStream) Write(b []byte) (int, error) {
	n, err := s.ReadWriteCloser.Write(b)
	if n > 0 {
		s.tx.Add(int64(n))
		if s.chord != nil {
			s.chord.fromDevice(b[:n])
		}
		s.lastUsed.Store(time.Now().Unix())
	}
	return n, err
}

func (s *usbStream) Close() error {
	var err error
	s.once.Do(func() {
		err = s.ReadWriteCloser.Close()
		close(s.done)
	})
	return err
}

// tcpLoopPair: two ends of a TCP connection on 127.0.0.1 (the kernel's USB/IP drivers take a
// real TCP socket).
func tcpLoopPair() (*net.TCPConn, *net.TCPConn, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer ln.Close()
	type res struct {
		c   net.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		c, err := ln.Accept()
		ch <- res{c, err}
	}()
	d, err := net.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
	if err != nil {
		return nil, nil, err
	}
	r := <-ch
	if r.err != nil {
		d.Close()
		return nil, nil, r.err
	}
	return d.(*net.TCPConn), r.c.(*net.TCPConn), nil
}

// ---------- sessions ----------

type usbSess struct {
	ID       string `json:"id"`
	Role     string `json:"role"` // export (the device is here), import (used here), guest (from a browser)
	BusID    string `json:"busid"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Mode     string `json:"mode"`
	Peer     string `json:"peer"`
	PeerName string `json:"peerName"`
	By       string `json:"by"`
	Since    int64  `json:"since"`
	Pad      bool   `json:"pad,omitempty"` // sent as a virtual controller (usbip_padfwd.go)
	st       *usbStream
	stop     func()
	seen     time.Time // Pad: when the app last said it is still sending
}

var usbSessions struct {
	sync.Mutex
	m map[string]*usbSess
}

func usbSessAdd(s *usbSess) {
	usbSessions.Lock()
	if usbSessions.m == nil {
		usbSessions.m = map[string]*usbSess{}
	}
	usbSessions.m[s.ID] = s
	usbSessions.Unlock()
	go func() {
		<-s.st.done
		usbSessEnd(s.ID)
	}()
}

func usbSessEnd(id string) bool {
	usbSessions.Lock()
	s := usbSessions.m[id]
	delete(usbSessions.m, id)
	usbSessions.Unlock()
	if s == nil {
		return false
	}
	s.st.Close()
	if s.stop != nil {
		s.stop()
	}
	logf("usb: %s %s (%s) ended", s.Role, s.Name, s.BusID)
	return true
}

func usbSessBusy(busid string) string {
	usbSessions.Lock()
	defer usbSessions.Unlock()
	for _, s := range usbSessions.m {
		if s.Role == "export" && s.BusID == busid {
			return s.PeerName
		}
	}
	return ""
}

func usbSessList() []map[string]any {
	usbSessions.Lock()
	defer usbSessions.Unlock()
	out := []map[string]any{}
	for _, s := range usbSessions.m {
		out = append(out, map[string]any{"id": s.ID, "role": s.Role, "busid": s.BusID, "name": s.Name, "category": s.Category, "mode": s.Mode,
			"peer": s.Peer, "peerName": s.PeerName, "by": s.By, "since": s.Since, "pad": s.Pad, "rx": s.st.rx.Load(), "tx": s.st.tx.Load(), "lastUsed": s.st.lastUsed.Load()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["since"].(int64) < out[j]["since"].(int64) })
	return out
}

// ---------- the API ----------

// GET /api/usb: this node's USB devices (likely ones first), what it can do, what is shared.
func (a *App) hUsb(w http.ResponseWriter, r *http.Request, c *Ctx) {
	devs, why := usbEnumerate()
	for i := range devs {
		devs[i].InUse = usbSessBusy(devs[i].BusID)
	}
	cats := []map[string]any{}
	for _, x := range usbCats {
		cats = append(cats, map[string]any{"id": x.ID, "name": x.Name, "mode": x.Mode, "rank": x.Rank})
	}
	modes := []map[string]any{}
	for _, m := range usbModes {
		modes = append(modes, map[string]any{"id": m.ID, "name": m.Name, "short": m.Short, "long": m.Long})
	}
	writeJSON(w, 200, map[string]any{"devices": devs, "why": why, "support": usbSupport(), "sessions": usbSessList(), "pads": padList(),
		"modes": modes, "categories": cats})
}

// GET /api/usb/sessions: only what is connected, for the USB dock and title bar button, which ask
// often: listing the devices (hUsb) is too slow for that.
func (a *App) hUsbSessions(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"sessions": usbSessList(), "pads": padList()})
}

// POST /api/usb/share {busid, target, mode}: the device plugged in here is used on target.
// DELETE /api/usb/share?id=: stops one (on either end).
func (a *App) hUsbShare(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if r.Method == http.MethodDelete {
		if !usbSessEnd(r.URL.Query().Get("id")) {
			fail(w, 404, "that device is no longer shared")
			return
		}
		a.auditLog(c, "usb over ip", "stopped "+r.URL.Query().Get("id"), true)
		okJSON(w)
		return
	}
	var in struct{ BusID, Target, Mode string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	self := a.node.NodeID
	ok := in.Target != "" && in.Target != self && c.U.can("remote.desktop", in.Target)
	online := a.isOnline(in.Target)
	a.mu.Unlock()
	if in.Target == self {
		fail(w, 400, "choose another device: this one already has it plugged in")
		return
	}
	if !ok {
		fail(w, 403, "your account may not control that device (remote.desktop)")
		return
	}
	if !online {
		fail(w, 409, a.nodeNameOf(in.Target)+" is asleep or offline")
		return
	}
	devs, why := usbEnumerate()
	var dev *usbLocalDev
	for i := range devs {
		if devs[i].BusID == in.BusID {
			dev = &devs[i]
		}
	}
	if dev == nil {
		if why == "" {
			why = "that device is no longer plugged in"
		}
		fail(w, 404, why)
		return
	}
	if dev.NoBusID {
		fail(w, 409, "install usbipd-win on "+a.node.Name+" to share its USB devices (Tools › USB over IP shows how)")
		return
	}
	if p := usbSessBusy(dev.BusID); p != "" {
		fail(w, 409, dev.Name+" is already in use on "+p)
		return
	}
	if !usbModeOK(in.Mode) {
		in.Mode = dev.Mode
	}
	q := url.Values{"busid": {dev.BusID}, "mode": {in.Mode}, "name": {dev.Name}, "category": {dev.Category}}
	udp := usbCarriesUDP(in.Mode, dev.Category)
	if udp {
		q.Set("udp", "1")
	}
	// a controller in Low Lag arrives as an Xbox 360 one (usbip_evpad.go)
	var events io.ReadCloser
	var pad *evPad
	if dev.Category == "gamepad" && in.Mode == usbModeLowLag {
		if f, p, e := usbOpenEvPad(dev); e == nil {
			events, pad = f, p
			q.Set("virtual", "1")
		}
	}
	up, err := a.usbOpen(c, in.Target, "/api/usb/import", q, in.Mode)
	if err != nil {
		if events != nil {
			events.Close()
		}
		fail(w, 502, err.Error())
		return
	}
	virtual := false
	if u, ok := up.(*usbUpgraded); ok {
		up, virtual = u.ReadWriteCloser, u.virtual && events != nil
		if u.udp && udp {
			s, err := usbUDPDial(iceForPion(a.rtcICE()), !virtual, up)
			if err != nil {
				up.Close()
				if events != nil {
					events.Close()
				}
				fail(w, 502, "the connection to the other device failed: "+err.Error())
				return
			}
			if s != nil {
				up = s
			}
		}
	}
	if !virtual && events != nil {
		events.Close()
	}
	st := newUsbStream(up, nil)
	id := randHex(6)
	if dev.Category == "keyboard" {
		st.chord = &usbChord{hit: func() {
			logf("usb: unplug keys pressed on %s", dev.Name)
			go usbSessEnd(id)
		}}
	}
	var stop func()
	if virtual {
		stop = func() { events.Close() }
		go usbSendPad(events, pad, st)
	} else if stop, err = usbExportLocal(st, dev.BusID); err != nil {
		st.Close()
		fail(w, 500, err.Error())
		return
	}
	s := &usbSess{ID: id, Role: "export", BusID: dev.BusID, Name: dev.Name, Category: dev.Category, Mode: in.Mode,
		Peer: in.Target, PeerName: a.nodeNameOf(in.Target), By: c.Name, Since: time.Now().Unix(), st: st, stop: stop, Pad: virtual}
	usbSessAdd(s)
	// the other device plugs it in after answering; when that fails it just hangs up, so wait a
	// moment and say so instead of reporting success
	select {
	case <-st.done:
		logf("usb: %s could not use %s", s.PeerName, dev.Name)
		fail(w, 502, fmt.Sprintf("%s could not plug in %s. A program on %s may have it open (games, Steam, a remote screen window): close it or replug the device, then try again.", s.PeerName, dev.Name, a.node.Name))
		return
	case <-time.After(usbSettle):
	}
	a.auditLog(c, "usb over ip", fmt.Sprintf("%s (%s) to %s, %s", dev.Name, dev.BusID, s.PeerName, usbMode(in.Mode).Name), true)
	logf("usb: %s shares %s (%s) with %s (%s)", c.Name, dev.Name, dev.BusID, s.PeerName, in.Mode)
	writeJSON(w, 200, map[string]any{"ok": true, "id": s.ID})
}

// GET /api/usb/import (Upgrade: at-tunnel), on the node that will use the device: the device's
// node is on the other end of this connection, serving it over USB/IP.
func (a *App) hUsbImport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "at-tunnel") {
		fail(w, 400, "a USB connection needs Upgrade: at-tunnel")
		return
	}
	q := r.URL.Query()
	if s := usbSupport(); s["canUse"] != true {
		fail(w, 409, fmt.Sprint(s["useWhy"]))
		return
	}
	mode := q.Get("mode")
	if !usbModeOK(mode) {
		mode = usbModeLowLag
	}
	udp := q.Get("udp") == "1" && usbCarriesUDP(mode, q.Get("category"))
	virtual := q.Get("virtual") == "1"
	header := ""
	if udp {
		header += usbUDPHeader + ": 1\r\n"
	}
	if virtual {
		header += usbVirtualHeader + ": 1\r\n"
	}
	conn, rw, err := hijackWith(w, header)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	usbTune(conn, mode)
	st := newUsbStream(conn, rw.Reader)
	if udp {
		s, err := usbUDPAccept(iceForPion(a.rtcICE()), rw.Reader, conn)
		if err != nil {
			conn.Close()
			return
		}
		if s != nil {
			st = newUsbStream(s, nil)
		}
	}
	var detach func()
	if virtual {
		detach, err = a.usbPadFrom(st, c.Name, q.Get("name"))
	} else {
		detach, err = usbAttachLocal(st, q.Get("busid"), mode)
	}
	if err != nil {
		logf("usb: could not use %s from %s: %v", q.Get("name"), c.Name, err)
		st.Close()
		return
	}
	from := r.Header.Get("X-AT-From")
	s := &usbSess{ID: randHex(6), Role: "import", BusID: q.Get("busid"), Name: q.Get("name"), Category: q.Get("category"), Mode: mode,
		Peer: from, PeerName: a.nodeNameOf(from), By: c.Name, Since: time.Now().Unix(), st: st, stop: detach, Pad: virtual}
	usbSessAdd(s)
	a.auditLog(c, "usb over ip", "using "+s.Name+" from "+s.PeerName, true)
}

// forwardUsbAssert: on the device that holds the session's key, while passing a POST
// /api/usb/share on to the device the USB device is plugged in to, the person's assertion for
// the one call that device then makes to the target (GET /api/usb/import), so the share works
// when the device, the target and the device signed in to are three different ones. Found on
// a real phone signed in through SiX-NAS: "this session cannot act on other Cluster Nodes".
func (a *App) forwardUsbAssert(c *Ctx, r *http.Request, req *http.Request) string {
	if c.Sess == nil || (c.Sess.Priv == nil && c.Sess.DPriv == nil) || r.ContentLength > 64<<10 {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return ""
	}
	req.Body = io.NopCloser(bytes.NewReader(b))
	req.ContentLength = int64(len(b))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
	var in struct{ Target string }
	if json.Unmarshal(b, &in) != nil || in.Target == "" {
		return ""
	}
	as, err := a.userAssert(c, in.Target, "GET", "/api/usb/import")
	if err != nil {
		return ""
	}
	return as
}

// usbForwardedAssert accepts the forwarded assertion only for this person, this target and this
// call, while it is fresh; the target checks its signature as for any other.
func usbForwardedAssert(c *Ctx, target, path string) (string, error) {
	i := strings.IndexByte(c.Grant, '.')
	if i < 0 {
		return "", errors.New("bad forwarded USB grant")
	}
	pb, err := base64.RawURLEncoding.DecodeString(c.Grant[:i])
	var as assertion
	if err != nil || json.Unmarshal(pb, &as) != nil {
		return "", errors.New("bad forwarded USB grant")
	}
	if !strings.EqualFold(as.U, c.Name) || as.N != target || as.M != "GET" || as.P != path || as.E < time.Now().Unix() {
		return "", errors.New("the forwarded USB grant is not for this device; try again")
	}
	return c.Grant, nil
}

// usbPadFrom makes a virtual controller fed by whole-state messages read from st.
func (a *App) usbPadFrom(st *usbStream, owner, label string) (func(), error) {
	p, err := a.openPad(owner, label, func(large, small uint8) {})
	if err != nil {
		return nil, err
	}
	go func() {
		defer st.Close()
		b := make([]byte, padWireLen)
		for {
			if _, err := io.ReadFull(st, b); err != nil {
				return
			}
			p.applyWire(b)
		}
	}()
	return p.close, nil
}

// usbOpen opens an at-tunnel to path on target for the signed-in user, its socket tuned for mode.
func (a *App) usbOpen(c *Ctx, target, path string, q url.Values, mode string) (io.ReadWriteCloser, error) {
	as, err := a.userAssert(c, target, "GET", path)
	if err != nil && c.Proxied && c.Grant != "" {
		// signed in through another device, which signed this for us (forwardUsbAssert)
		as, err = usbForwardedAssert(c, target, path)
	}
	if err != nil && c.Proxied && c.Grant == "" {
		// the device signed in to passed the request on without the person's assertion: it runs a
		// version from before 1.0.3 (signing in again there changes nothing)
		return nil, errors.New("the device you are signed in through needs an Action Tunnel update to plug in USB devices from another device (Settings › Updates), or sign in on " + a.node.Name)
	}
	if err != nil {
		return nil, err
	}
	return a.usbUpgrade(target, path, q, mode, as)
}

// usbUpgrade: a peer-signed at-tunnel to target (assert, when set, carries a user's authority).
func (a *App) usbUpgrade(target, path string, q url.Values, mode, assert string) (io.ReadWriteCloser, error) {
	cl, addr, err := a.peerClient(target, 0)
	if err != nil {
		return nil, err
	}
	tr, ok := cl.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("no transport to that device")
	}
	t := tr.Clone()
	t.DisableKeepAlives = true
	if dial := t.DialContext; dial != nil {
		t.DialContext = func(ctx context.Context, n, ad string) (net.Conn, error) {
			c, err := dial(ctx, n, ad)
			if err == nil {
				usbTune(c, mode)
			}
			return c, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+addr+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Upgrade", "at-tunnel")
	req.Header.Set("Connection", "Upgrade")
	a.signPeer(req)
	if assert != "" {
		req.Header.Set("X-AT-Assert", assert)
	}
	resp, err := (&http.Client{Transport: t}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s did not answer: %v", a.nodeNameOf(target), err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		resp.Body.Close()
		return nil, errors.New(a.nodeNameOf(target) + ": " + strings.TrimSpace(jsonErr(b, resp.Status)))
	}
	rwc, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		resp.Body.Close()
		return nil, errors.New("the device answered without a tunnel")
	}
	u := &usbUpgraded{rwc, resp.Header.Get(usbUDPHeader) == "1", resp.Header.Get(usbVirtualHeader) == "1"}
	if u.udp || u.virtual {
		return u, nil
	}
	return rwc, nil
}

// ---------- framed streams (a guest's WebSocket messages, carried between nodes) ----------

// frameConn carries messages over a byte stream as [u16 length][data].
type frameConn struct {
	rw  io.ReadWriteCloser
	br  *bufio.Reader
	wmu sync.Mutex
}

func newFrameConn(rw io.ReadWriteCloser, r io.Reader) *frameConn {
	if r == nil {
		r = rw
	}
	return &frameConn{rw: rw, br: bufio.NewReaderSize(r, 64<<10)}
}

func (f *frameConn) readMsg() ([]byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(f.br, h[:]); err != nil {
		return nil, err
	}
	b := make([]byte, binary.BigEndian.Uint16(h[:]))
	_, err := io.ReadFull(f.br, b)
	return b, err
}

func (f *frameConn) writeMsg(b []byte) error {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	for len(b) > 0 || b != nil {
		n := min(len(b), 65535)
		h := []byte{byte(n >> 8), byte(n)}
		if _, err := f.rw.Write(append(h, b[:n]...)); err != nil {
			return err
		}
		b = b[n:]
		if len(b) == 0 {
			break
		}
	}
	return nil
}

func (f *frameConn) Close() error { return f.rw.Close() }

// frameStream: a byte stream over a frameConn (a browser's USB/IP stream).
type frameStream struct {
	f   *frameConn
	buf []byte
}

func (s *frameStream) Read(b []byte) (int, error) {
	for len(s.buf) == 0 {
		m, err := s.f.readMsg()
		if err != nil {
			return 0, err
		}
		s.buf = m
	}
	n := copy(b, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

func (s *frameStream) Write(b []byte) (int, error) {
	if err := s.f.writeMsg(b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (s *frameStream) Close() error { return s.f.Close() }
