package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestUsbDevInfoRoundTrip(t *testing.T) {
	d := usbDevInfo{Path: "/sys/devices/pci0000:00/usb1/1-2", BusID: "1-2", BusNum: 1, DevNum: 7, Speed: usbSpeedHigh,
		Vendor: 0x1050, Product: 0x0407, BcdDevice: 0x0512, Class: 0, SubClass: 0, Protocol: 0, ConfigValue: 1, NumConfigs: 1, NumIfaces: 3}
	b := d.marshal()
	if len(b) != usbDevInfoLen {
		t.Fatalf("marshal length %d", len(b))
	}
	g := parseUsbDevInfo(b)
	g.Ifaces = nil
	if !reflect.DeepEqual(g, usbDevInfo{Path: d.Path, BusID: d.BusID, BusNum: 1, DevNum: 7, Speed: usbSpeedHigh, Vendor: 0x1050, Product: 0x0407, BcdDevice: 0x0512, ConfigValue: 1, NumConfigs: 1, NumIfaces: 3}) {
		t.Fatalf("round trip: %+v", g)
	}
	if d.devID() != 1<<16|7 {
		t.Fatal("devid")
	}
}

// usbClient is the importing side of a USB/IP connection, for driving a served device.
type usbClient struct {
	t    *testing.T
	c    net.Conn
	seq  uint32
	in   map[uint32]bool
	mu   sync.Mutex
	rets chan usbRet
}

type usbRet struct {
	cmd, seq uint32
	status   int32
	data     []byte
}

func newUsbClient(t *testing.T, c net.Conn, busid string) (*usbClient, usbDevInfo) {
	inf, err := usbipImport(c, busid)
	if err != nil {
		t.Fatal(err)
	}
	u := &usbClient{t: t, c: c, in: map[uint32]bool{}, rets: make(chan usbRet, 16)}
	go func() {
		for {
			cmd, seq, st, data, err := usbipReadRet(c, func(s uint32) bool { u.mu.Lock(); defer u.mu.Unlock(); return u.in[s] })
			if err != nil {
				close(u.rets)
				return
			}
			u.rets <- usbRet{cmd, seq, st, data}
		}
	}()
	return u, inf
}

func (u *usbClient) submit(dir, ep uint32, length int, setup, out []byte) uint32 {
	u.mu.Lock()
	u.seq++
	s := u.seq
	u.in[s] = dir == usbipDirIn
	u.mu.Unlock()
	if _, err := u.c.Write(usbipSubmitBytes(s, 0, dir, ep, length, setup, out)); err != nil {
		u.t.Fatal(err)
	}
	return s
}

func (u *usbClient) next() usbRet {
	select {
	case r, ok := <-u.rets:
		if !ok {
			u.t.Fatal("connection closed")
		}
		return r
	case <-time.After(3 * time.Second):
		u.t.Fatal("no answer")
	}
	return usbRet{}
}

func setupPkt(reqType, req uint8, value, index, length uint16) []byte {
	b := []byte{reqType, req, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(b[2:], value)
	binary.LittleEndian.PutUint16(b[4:], index)
	binary.LittleEndian.PutUint16(b[6:], length)
	return b
}

func padWire(seq uint16, buttons uint32, lt, rt uint8, axes [4]int16) []byte {
	b := make([]byte, padWireLen)
	b[0] = 1
	binary.LittleEndian.PutUint16(b[2:], seq)
	binary.LittleEndian.PutUint32(b[4:], buttons)
	b[8], b[9] = lt, rt
	for i, a := range axes {
		binary.LittleEndian.PutUint16(b[10+2*i:], uint16(a))
	}
	return b
}

// The virtual controller answers like a wired Xbox 360 controller: descriptors, the newest state
// as soon as it changes, rumble back, and a cancelled request.
func TestVirtualPadOverUSBIP(t *testing.T) {
	var rumble [2]uint8
	rumbled := make(chan struct{}, 1)
	p := &vpad{num: 3, gone: make(chan struct{}), onRumble: func(l, s uint8) { rumble = [2]uint8{l, s}; rumbled <- struct{}{} }}
	p.report[1] = 0x14
	srv, cli := net.Pipe()
	go serveVirtUsb(srv, p)
	u, inf := newUsbClient(t, cli, "at-pad-3")
	defer cli.Close()
	if inf.Vendor != 0x045E || inf.Product != 0x028E || inf.Speed != usbSpeedFull {
		t.Fatalf("device info %+v", inf)
	}
	u.submit(usbipDirIn, 0, 18, setupPkt(0x80, 6, 0x0100, 0, 18), nil)
	if r := u.next(); r.status != 0 || !bytes.Equal(r.data, x360Device) {
		t.Fatalf("device descriptor %v %x", r.status, r.data)
	}
	u.submit(usbipDirIn, 0, 9, setupPkt(0x80, 6, 0x0200, 0, 9), nil)
	if r := u.next(); len(r.data) != 9 || r.data[2] != 49 {
		t.Fatalf("config header %x", r.data)
	}
	u.submit(usbipDirIn, 0, 255, setupPkt(0x80, 6, 0x0200, 0, 255), nil)
	if r := u.next(); len(r.data) != 49 {
		t.Fatalf("config %d bytes", len(r.data))
	}
	u.submit(usbipDirIn, 0, 255, setupPkt(0x80, 6, 0x03EE, 0, 255), nil) // MS OS string: a stall
	if r := u.next(); r.status != usbErrPipe {
		t.Fatalf("OS string should stall, got %d", r.status)
	}
	u.submit(usbipDirOut, 0, 0, setupPkt(0x00, 9, 1, 0, 0), nil) // SET_CONFIGURATION
	if r := u.next(); r.status != 0 {
		t.Fatal("set configuration")
	}
	// the first report comes at once (the driver needs a starting state)
	u.submit(usbipDirIn, 1, 32, nil, nil)
	if r := u.next(); len(r.data) != 20 || r.data[1] != 0x14 {
		t.Fatalf("first report %x", r.data)
	}
	// then the driver waits until something changes
	u.submit(usbipDirIn, 1, 32, nil, nil)
	select {
	case r := <-u.rets:
		t.Fatalf("answered with nothing changed: %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
	// A + d-pad up + guide, LT full, LX right, LY down (the page's sense)
	if !p.applyWire(padWire(10, 1<<0|1<<12|1<<16, 255, 0, [4]int16{32767, 16384, 0, -32768})) {
		t.Fatal("state refused")
	}
	r := u.next()
	if r.data[2] != 0x01 || r.data[3] != 0x10|0x04 || r.data[4] != 255 || r.data[5] != 0 {
		t.Fatalf("buttons/triggers %x", r.data)
	}
	lx, ly, ry := int16(binary.LittleEndian.Uint16(r.data[6:])), int16(binary.LittleEndian.Uint16(r.data[8:])), int16(binary.LittleEndian.Uint16(r.data[12:]))
	if lx != 32767 || ly != -16384 || ry != 32767 {
		t.Fatalf("sticks lx=%d ly=%d ry=%d", lx, ly, ry)
	}
	// an older or repeated number is ignored; a newer one is used
	if p.applyWire(padWire(9, 0, 0, 0, [4]int16{})) || p.applyWire(padWire(10, 0, 0, 0, [4]int16{})) {
		t.Fatal("an old state was used")
	}
	if !p.applyWire(padWire(11, 0, 0, 0, [4]int16{})) {
		t.Fatal("a newer state was refused")
	}
	// states that came while the driver had no request waiting: it gets the newest at once
	p.applyWire(padWire(12, 1<<1, 0, 0, [4]int16{}))
	p.applyWire(padWire(13, 1<<3, 0, 0, [4]int16{}))
	u.submit(usbipDirIn, 1, 32, nil, nil)
	if r := u.next(); r.data[3] != 0x80 {
		t.Fatalf("newest state should be Y alone, got %x", r.data)
	}
	// cancel a waiting request
	s := u.submit(usbipDirIn, 1, 32, nil, nil)
	time.Sleep(20 * time.Millisecond)
	ul := make([]byte, 48)
	binary.BigEndian.PutUint32(ul[0:], usbipCmdUnlink)
	binary.BigEndian.PutUint32(ul[4:], 999)
	binary.BigEndian.PutUint32(ul[20:], s)
	cli.Write(ul)
	if r := u.next(); r.cmd != usbipRetUnlink || r.seq != 999 || r.status != usbErrConnRst {
		t.Fatalf("unlink %+v", r)
	}
	// rumble
	u.submit(usbipDirOut, 1, 8, nil, []byte{0x00, 0x08, 0x00, 200, 40, 0, 0, 0})
	if r := u.next(); r.status != 0 {
		t.Fatal("rumble out")
	}
	select {
	case <-rumbled:
		if rumble != [2]uint8{200, 40} {
			t.Fatalf("rumble %v", rumble)
		}
	case <-time.After(time.Second):
		t.Fatal("no rumble")
	}
}

func TestHidUsages(t *testing.T) {
	gamepad := []byte{0x05, 0x01, 0x09, 0x05, 0xA1, 0x01, 0x05, 0x09, 0x19, 0x01, 0x29, 0x10, 0xC0}
	fido := []byte{0x06, 0xD0, 0xF1, 0x09, 0x01, 0xA1, 0x01, 0xC0}
	kbd := []byte{0x05, 0x01, 0x09, 0x06, 0xA1, 0x01, 0xC0, 0x05, 0x01, 0x09, 0x02}
	if got := hidUsages(gamepad); len(got) != 1 || got[0] != "gamepad" {
		t.Fatalf("gamepad: %v", got)
	}
	if got := hidUsages(fido); len(got) != 1 || got[0] != "fido" {
		t.Fatalf("fido: %v", got)
	}
	if got := hidUsages(kbd); len(got) != 2 {
		t.Fatalf("keyboard+mouse: %v", got)
	}
	hidUsages([]byte{0x06, 0xD0}) // cut short: no panic
}

// A made-up /sys with the likely kinds and a few others: the kinds, defaults and order.
func TestUsbScanSysfsClassifies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sysfs interface folders are named \"1-1:1.0\", which Windows cannot create; this reader only runs on Linux")
	}
	root := t.TempDir()
	base := filepath.Join(root, "bus", "usb", "devices")
	w := func(p, v string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v+"\n"), 0o644)
	}
	dev := func(id, vid, pid, cls, prod, speed string, ifs ...[3]string) string {
		p := filepath.Join(base, id)
		w(filepath.Join(p, "idVendor"), vid)
		w(filepath.Join(p, "idProduct"), pid)
		w(filepath.Join(p, "bDeviceClass"), cls)
		w(filepath.Join(p, "product"), prod)
		w(filepath.Join(p, "speed"), speed)
		w(filepath.Join(p, "busnum"), "1")
		w(filepath.Join(p, "devnum"), "4")
		w(filepath.Join(p, "bNumInterfaces"), " 1")
		for i, f := range ifs {
			ip := filepath.Join(base, id+":1."+string(rune('0'+i)))
			w(filepath.Join(ip, "bInterfaceClass"), f[0])
			w(filepath.Join(ip, "bInterfaceSubClass"), f[1])
			w(filepath.Join(ip, "bInterfaceProtocol"), f[2])
		}
		return p
	}
	dev("1-1", "0781", "5581", "00", "Ultra", "480", [3]string{"08", "06", "50"})
	dev("1-2", "1050", "0407", "00", "YubiKey OTP+FIDO+CCID", "12", [3]string{"03", "01", "01"}, [3]string{"03", "00", "00"}, [3]string{"0b", "00", "00"})
	dev("1-3", "045e", "028e", "ff", "Controller", "12", [3]string{"ff", "5d", "01"})
	dev("1-4", "046d", "c52b", "00", "USB Receiver", "12", [3]string{"03", "01", "01"}, [3]string{"03", "01", "02"})
	dev("1-5", "046d", "085e", "ef", "BRIO 4K Stream Edition", "5000", [3]string{"0e", "01", "00"}, [3]string{"01", "01", "00"})
	dev("1-6", "1a86", "7523", "ff", "USB Serial", "12", [3]string{"ff", "01", "02"})
	dev("2-1", "05e3", "0610", "09", "USB2.1 Hub", "480")
	dev("1-8", "0b05", "19af", "00", "AURA LED Controller", "12", [3]string{"03", "00", "00"})
	dev("1-10", "0b05", "1234", "00", "HID-compliant system controller", "12", [3]string{"03", "00", "00"})
	dev("1-9", "f400", "f400", "00", "DiskStation", "480", [3]string{"08", "06", "50"})
	hidDir := dev("1-7", "1234", "5678", "00", "Arcade Stick", "12", [3]string{"03", "00", "00"})
	w(filepath.Join(hidDir+":1.0", "0003:1234:5678.0001", "report_descriptor"), "")
	os.WriteFile(filepath.Join(hidDir+":1.0", "0003:1234:5678.0001", "report_descriptor"), []byte{0x05, 0x01, 0x09, 0x04, 0xA1, 0x01, 0xC0}, 0o644)
	os.MkdirAll(filepath.Join(base, "usb1"), 0o755) // a root hub: not a device to share
	// a device borrowed over USB over IP sits under vhci_hcd (sysfs links it from bus/usb/devices)
	vh := filepath.Join(root, "devices", "platform", "vhci_hcd.0", "usb3", "3-1")
	w(filepath.Join(vh, "idVendor"), "046d")
	w(filepath.Join(vh, "idProduct"), "0826")
	w(filepath.Join(vh, "product"), "HD Webcam C615")
	if err := os.Symlink(vh, filepath.Join(base, "3-1")); err != nil {
		t.Fatal(err)
	}
	l := usbScanSysfs(root)
	got := map[string]string{}
	order := []string{}
	for _, d := range l {
		got[d.BusID] = d.Category + "/" + d.Mode
		order = append(order, d.Category)
	}
	want := map[string]string{"1-1": "storage/lossless", "1-2": "securitykey/lossless", "1-3": "gamepad/lowlag", "1-4": "keyboard/lowlag",
		"1-5": "camera/lowlag", "1-6": "serial/lossless", "1-7": "gamepad/lowlag"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
	if got["1-10"] == "gamepad/lowlag" {
		t.Error("a HID system controller was taken for a game controller")
	}
	if got["1-8"] == "gamepad/lowlag" {
		t.Error("an RGB/LED controller was taken for a game controller")
	}
	if _, ok := got["3-1"]; ok {
		t.Error("a device borrowed over USB over IP was offered again")
	}
	if _, ok := got["1-9"]; ok {
		t.Error("the Synology boot flash was listed")
	}
	if _, ok := got["2-1"]; ok {
		t.Error("a hub was listed")
	}
	if len(order) < 4 || order[0] != "securitykey" || order[1] != "gamepad" || order[2] != "gamepad" || order[3] != "storage" {
		t.Errorf("likely ones first: %v", order)
	}
	for _, d := range l {
		if d.BusID == "1-1" && (d.Speed != usbSpeedHigh || d.info.BusNum != 1 || d.info.DevNum != 4 || len(d.info.Ifaces) != 1) {
			t.Errorf("1-1 info %+v", d.info)
		}
		if d.BusID == "1-5" && d.Speed != usbSpeedSuper {
			t.Error("BRIO should be SuperSpeed")
		}
	}
}

func TestFrameStream(t *testing.T) {
	a, b := net.Pipe()
	fa, fb := newFrameConn(a, nil), newFrameConn(b, nil)
	big := bytes.Repeat([]byte("x"), 70000)
	go func() {
		s := &frameStream{f: fa}
		s.Write([]byte("hello"))
		s.Write(big)
		a.Close()
	}()
	got, _ := io.ReadAll(&frameStream{f: fb})
	if len(got) != 5+len(big) || string(got[:5]) != "hello" {
		t.Fatalf("got %d bytes", len(got))
	}
}

func selfCert(t *testing.T) tls.Certificate {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

// TestUsbEncryptionLatency answers whether encryption adds lag a controller user could feel: the
// round trip of one controller-sized message (20 bytes) over loopback, plain TCP against TLS 1.3
// (AES-GCM), the median of many. Loopback has no network delay, so all of the difference is the
// encryption. Measured on the build container (2026-12): about 1 µs median added per round trip
// (two seals and two opens); a 60 fps frame is 16 700 µs and a home Wi-Fi hop 1 000 to 5 000 µs.
func TestUsbEncryptionLatency(t *testing.T) {
	const n = 3000
	measure := func(tlsOn bool) time.Duration {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		cert := selfCert(t)
		go func() {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.(*net.TCPConn).SetNoDelay(true)
			if tlsOn {
				c = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
			}
			buf := make([]byte, padWireLen)
			for {
				if _, err := io.ReadFull(c, buf); err != nil {
					return
				}
				c.Write(buf)
			}
		}()
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.(*net.TCPConn).SetNoDelay(true)
		if tlsOn {
			tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13, CipherSuites: nil})
			if err := tc.Handshake(); err != nil {
				t.Fatal(err)
			}
			c = tc
		}
		msg, buf := padWire(1, 0, 0, 0, [4]int16{}), make([]byte, padWireLen)
		d := make([]time.Duration, 0, n)
		for i := 0; i < n+200; i++ {
			s := time.Now()
			c.Write(msg)
			if _, err := io.ReadFull(c, buf); err != nil {
				t.Fatal(err)
			}
			if i >= 200 { // after warming up
				d = append(d, time.Since(s))
			}
		}
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		return d[len(d)/2]
	}
	plain, enc := measure(false), measure(true)
	t.Logf("20-byte round trip, median of %d: plain TCP %v, TLS 1.3 %v, encryption adds %v", n, plain, enc, enc-plain)
	if enc-plain > 500*time.Microsecond {
		t.Errorf("encryption added %v per round trip: worth offering an unencrypted Low Lag path", enc-plain)
	}
}

// A browser page presenting a keyboard is cut off when the PC reads its configuration; a
// vendor-specific device passes.
func TestUsbGuardRefusesHID(t *testing.T) {
	run := func(ifClass uint8) (string, error) {
		pageSide, pcSide := net.Pipe()
		var refused string
		g := newUsbGuard(pcSide, func(w string) { refused = w })
		// the page: answers the import, then one configuration descriptor
		go func() {
			hs := make([]byte, 40)
			io.ReadFull(pageSide, hs)
			inf := usbDevInfo{BusID: "web-1", Speed: usbSpeedFull, Vendor: 0x2341, Product: 0x0043}
			pageSide.Write(append(usbipOpHeader(usbipOpRepImport, 0), inf.marshal()...))
			req := make([]byte, 48)
			io.ReadFull(pageSide, req)
			cfg := []byte{9, 2, 18, 0, 1, 1, 0, 0x80, 50, 9, 4, 0, 0, 0, ifClass, 1, 1, 0}
			pageSide.Write(usbipRetSubmitBytes(binary.BigEndian.Uint32(req[4:]), 0, len(cfg), cfg))
		}()
		if _, err := usbipImport(g, "web-1"); err != nil {
			return refused, err
		}
		g.Write(usbipSubmitBytes(1, 0, usbipDirIn, 0, 255, setupPkt(0x80, 6, 0x0200, 0, 255), nil))
		_, _, _, data, err := usbipReadRet(g, func(uint32) bool { return true })
		if err == nil && len(data) != 18 {
			t.Fatalf("descriptor %x", data)
		}
		return refused, err
	}
	if why, err := run(0x03); err == nil || why == "" {
		t.Fatalf("a HID interface got through (why=%q err=%v)", why, err)
	}
	if why, err := run(0xFF); err != nil || why != "" {
		t.Fatalf("a vendor-specific device was refused: %q %v", why, err)
	}
}

// a share asked through another device (signed in there) carries that device's assertion for
// the one call to the target; it is accepted only for that person, target and call
func TestUsbForwardedAssert(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	mk := func(u, n, m, p string, e int64) string {
		return signAssertion(priv, assertion{U: u, N: n, E: e, M: m, P: p})
	}
	soon := time.Now().Add(time.Minute).Unix()
	c := &Ctx{Name: "six", Proxied: true}
	c.Grant = mk("six", "pi", "GET", "/api/usb/import", soon)
	if g, err := usbForwardedAssert(c, "pi", "/api/usb/import"); err != nil || g != c.Grant {
		t.Fatalf("refused a good one: %v", err)
	}
	for _, g := range []string{mk("other", "pi", "GET", "/api/usb/import", soon), mk("six", "megaserver", "GET", "/api/usb/import", soon),
		mk("six", "pi", "POST", "/api/usb/import", soon), mk("six", "pi", "GET", "/api/fs/list", soon), mk("six", "pi", "GET", "/api/usb/import", time.Now().Add(-time.Minute).Unix()), "junk"} {
		c.Grant = g
		if _, err := usbForwardedAssert(c, "pi", "/api/usb/import"); err == nil {
			t.Errorf("accepted %s", g)
		}
	}
}
