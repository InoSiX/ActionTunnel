package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func getTOS(fd uintptr) int {
	v, err := syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS)
	if err != nil {
		return -1
	}
	return v
}

// usbTune marks Low Lag packets for expedited forwarding and leaves Lossless ones alone.
func TestUsbTuneSetsTOS(t *testing.T) {
	a, b, err := tcpLoopPair()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	defer b.Close()
	usbTune(a, usbModeLowLag)
	usbTune(b, usbModeLossless)
	tos := func(c *net.TCPConn) int {
		v := -1
		if rc, err := c.SyscallConn(); err == nil {
			rc.Control(func(fd uintptr) { v = getTOS(fd) })
		}
		return v
	}
	if v := tos(a); v >= 0 && v != 0xB8 {
		t.Errorf("Low Lag TOS %#x", v)
	}
	if v := tos(b); v > 0 {
		t.Errorf("Lossless TOS %#x", v)
	}
}

// The sysfs steps of sharing a device (usbip-host) and using one (vhci-hcd), against a made-up
// /sys: what is written where, in the kernel's formats.
func TestUsbSysfsExportAndAttach(t *testing.T) {
	root := t.TempDir()
	old := usbSysRoot
	usbSysRoot = root
	defer func() { usbSysRoot = old }()
	w := func(p, v string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v), 0o644)
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(root, p)); return string(b) }
	// a flash drive on 1-1, its driver "usb", and the two USB/IP drivers present
	dev := filepath.Join(root, "bus", "usb", "devices", "1-1")
	for k, v := range map[string]string{"idVendor": "0781", "idProduct": "5581", "bDeviceClass": "00", "product": "Ultra", "speed": "480", "busnum": "1", "devnum": "5", "bConfigurationValue": "1", "bNumConfigurations": "1", "bNumInterfaces": " 1"} {
		w(filepath.Join(dev, k), v+"\n")
	}
	w(filepath.Join(dev, "usbip_sockfd"), "")
	usbDrv := filepath.Join(root, "bus", "usb", "drivers", "usb")
	w(filepath.Join(usbDrv, "unbind"), "")
	os.Symlink(usbDrv, filepath.Join(dev, "driver"))
	for _, f := range []string{"match_busid", "bind", "unbind"} {
		w(filepath.Join(stubDir(), f), "")
	}
	w(filepath.Join(root, "bus", "usb", "drivers_probe"), "")
	w(filepath.Join(vhciDir(), "attach"), "")
	w(filepath.Join(vhciDir(), "detach"), "")
	w(filepath.Join(vhciDir(), "status"), "hub port sta spd dev      sockfd local_busid\nhs  0000 006 003 00010002 000003 1-1\nhs  0001 004 000 00000000 000000 0-0\nss  0008 004 000 00000000 000000 0-0\n")

	// the device's side
	a, b := net.Pipe()
	type res struct {
		stop func()
		err  error
	}
	ch := make(chan res, 1)
	go func() { s, err := usbExportLocal(a, "1-1"); ch <- res{s, err} }()
	// the using side speaks first, as the kernel's client would
	inf, err := usbipImport(b, "1-1")
	if err != nil {
		t.Fatal(err)
	}
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	if inf.BusID != "1-1" || inf.Vendor != 0x0781 || inf.devID() != 1<<16|5 || inf.Speed != usbSpeedHigh {
		t.Fatalf("import answer %+v", inf)
	}
	if read("bus/usb/drivers/usb/unbind") != "1-1" || read("bus/usb/drivers/usbip-host/bind") != "1-1" || read("bus/usb/drivers/usbip-host/match_busid") != "add 1-1" {
		t.Fatalf("binding: unbind=%q bind=%q match=%q", read("bus/usb/drivers/usb/unbind"), read("bus/usb/drivers/usbip-host/bind"), read("bus/usb/drivers/usbip-host/match_busid"))
	}
	if fd := read("bus/usb/devices/1-1/usbip_sockfd"); fd == "" || fd == "-1" {
		t.Fatalf("no socket handed to the kernel: %q", fd)
	}
	r.stop()
	if read("bus/usb/devices/1-1/usbip_sockfd") != "-1" || read("bus/usb/drivers/usbip-host/unbind") != "1-1" || read("bus/usb/drivers_probe") != "1-1" {
		t.Fatal("not given back to its driver")
	}

	// the using side: a high-speed device goes to the free hs port (1), SuperSpeed to 8
	srv, cli := net.Pipe()
	go usbipServeHandshake(srv, []usbDevInfo{{BusID: "1-1", BusNum: 1, DevNum: 5, Speed: usbSpeedHigh}})
	detach, err := usbAttachLocal(cli, "1-1", usbModeLossless)
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(read("devices/platform/vhci_hcd.0/attach"))
	if len(f) != 4 || f[0] != "1" || f[2] != "65541" || f[3] != "3" {
		t.Fatalf("attach line %q", read("devices/platform/vhci_hcd.0/attach"))
	}
	detach()
	if read("devices/platform/vhci_hcd.0/detach") != "1" {
		t.Fatal("not detached")
	}
	if p, _ := vhciFreePort(usbSpeedSuper); p != 8 {
		t.Fatalf("SuperSpeed port %d", p)
	}
}

// A guest's controller stream on a device that cannot make virtual USB devices: the page is
// told why, and lag probes come back.
func TestPadSessionErrorsAndProbe(t *testing.T) {
	old := usbSysRoot
	usbSysRoot = t.TempDir()
	defer func() { usbSysRoot = old }()
	var got [][]byte
	ps := &padSession{a: &App{}, owner: "Sam (guest)", send: func(b []byte) { got = append(got, append([]byte(nil), b...)) }}
	ps.handle([]byte{3, 0, 0, 0, 1, 2, 3, 4})
	ps.handle(padWire(1, 1, 0, 0, [4]int16{}))
	if len(got) != 2 || got[0][0] != 3 || got[1][0] != '{' || !strings.Contains(string(got[1]), `"t":"error"`) {
		t.Fatalf("messages %q", got)
	}
	ps.Close()
}
