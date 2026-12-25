package main

// USB over IP on Linux (Raspberry Pi, PCs, Synology): the kernel's own USB/IP drivers, driven
// through sysfs, so no usbip program is needed. Sharing a device binds it to usbip-host and hands
// the kernel one end of a loopback TCP connection; using one hands vhci-hcd the same. Action
// Tunnel carries the other end to the other node.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var usbSysRoot = "/sys"

func setTOS(t *net.TCPConn, tos int) {
	if rc, err := t.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) {
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, tos)
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_TCLASS, tos)
		})
	}
}

func usbEnumerate() ([]usbLocalDev, string) {
	if _, err := os.Stat(filepath.Join(usbSysRoot, "bus", "usb", "devices")); err != nil {
		return nil, "this device has no USB bus"
	}
	l := usbScanSysfs(usbSysRoot)
	if len(l) == 0 {
		return l, "no USB devices are plugged in"
	}
	return l, ""
}

var usbModOnce sync.Map // module -> error

func usbModprobe(mod, dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if v, ok := usbModOnce.Load(mod); ok && v != nil {
		return v.(error)
	}
	err := exec.Command("modprobe", mod).Run()
	if _, e := os.Stat(dir); e == nil {
		usbModOnce.Store(mod, nil)
		return nil
	}
	if err == nil {
		err = errors.New("not found")
	}
	err = fmt.Errorf("the kernel module %s is not available (%v)", mod, err)
	if os.Geteuid() != 0 {
		err = fmt.Errorf("the kernel module %s is not loaded, and Action Tunnel does not run as root to load it", mod)
	}
	usbModOnce.Store(mod, err)
	return err
}

func vhciDir() string { return filepath.Join(usbSysRoot, "devices", "platform", "vhci_hcd.0") }
func stubDir() string { return filepath.Join(usbSysRoot, "bus", "usb", "drivers", "usbip-host") }

func usbSupport() map[string]any {
	m := map[string]any{"os": "linux", "canShare": true, "canUse": true}
	if isDSM() {
		m["note"] = "Synology DSM kernels often leave out the USB/IP modules."
	}
	if err := usbModprobe("usbip-host", stubDir()); err != nil {
		m["canShare"], m["shareWhy"] = false, err.Error()+". On Debian or Raspberry Pi OS: sudo modprobe usbip-host (add it to /etc/modules to keep it)."
	}
	if err := usbModprobe("vhci-hcd", vhciDir()); err != nil {
		m["canUse"], m["useWhy"] = false, err.Error()+". On Debian or Raspberry Pi OS: sudo modprobe vhci-hcd (add it to /etc/modules to keep it)."
	}
	return m
}

func sysWrite(p, v string) error {
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(v)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// kernelFD writes one end of a loopback pair's fd into a sysfs file the kernel reads it from.
func kernelFD(k *net.TCPConn, write func(fd int) error) error {
	f, err := k.File()
	if err != nil {
		return err
	}
	defer f.Close()
	defer k.Close()
	return write(int(f.Fd()))
}

// usbExportLocal serves the device at busid on stream: binds it to usbip-host, answers the
// other node's import, then gives the kernel its side.
func usbExportLocal(stream io.ReadWriteCloser, busid string) (func(), error) {
	if err := usbModprobe("usbip-host", stubDir()); err != nil {
		return nil, err
	}
	dev := filepath.Join(usbSysRoot, "bus", "usb", "devices", busid)
	if _, err := os.Stat(dev); err != nil || !usbBusIDRe.MatchString(busid) {
		return nil, errors.New("that device is no longer plugged in")
	}
	var info *usbDevInfo
	for _, d := range usbScanSysfs(usbSysRoot) {
		if d.BusID == busid {
			x := d.info
			info = &x
		}
	}
	if info == nil {
		return nil, errors.New("that device is no longer plugged in")
	}
	bound := false
	if l, _ := os.Readlink(filepath.Join(dev, "driver")); filepath.Base(l) != "usbip-host" {
		sysWrite(filepath.Join(stubDir(), "match_busid"), "add "+busid)
		if l != "" {
			if err := sysWrite(filepath.Join(dev, "driver", "unbind"), busid); err != nil {
				return nil, fmt.Errorf("could not take the device from its driver: %v", err)
			}
		}
		if err := sysWrite(filepath.Join(stubDir(), "bind"), busid); err != nil {
			sysWrite(filepath.Join(stubDir(), "match_busid"), "del "+busid)
			sysWrite(filepath.Join(usbSysRoot, "bus", "usb", "drivers_probe"), busid)
			return nil, fmt.Errorf("could not share the device (usbip-host): %v", err)
		}
		bound = true
	}
	release := func() {
		sysWrite(filepath.Join(dev, "usbip_sockfd"), "-1")
		if bound {
			sysWrite(filepath.Join(stubDir(), "unbind"), busid)
			sysWrite(filepath.Join(stubDir(), "match_busid"), "del "+busid)
			sysWrite(filepath.Join(usbSysRoot, "bus", "usb", "drivers_probe"), busid)
		}
	}
	if st, ok := stream.(interface{ SetDeadline(time.Time) error }); ok {
		st.SetDeadline(time.Now().Add(30 * time.Second))
		defer st.SetDeadline(time.Time{})
	}
	if _, err := usbipServeHandshake(stream, []usbDevInfo{*info}); err != nil {
		release()
		return nil, fmt.Errorf("the other device did not take it: %v", err)
	}
	mine, k, err := tcpLoopPair()
	if err != nil {
		release()
		return nil, err
	}
	if err := kernelFD(k, func(fd int) error { return sysWrite(filepath.Join(dev, "usbip_sockfd"), strconv.Itoa(fd)) }); err != nil {
		mine.Close()
		release()
		return nil, fmt.Errorf("the kernel did not take the connection: %v", err)
	}
	go pipe(mine, mine, stream)
	var once sync.Once
	return func() {
		once.Do(func() {
			stream.Close()
			mine.Close()
			release()
		})
	}, nil
}

// vhciFreePort: a free port of the virtual controller (a SuperSpeed one for USB 3 devices).
func vhciFreePort(speed uint32) (int, error) {
	files, _ := filepath.Glob(filepath.Join(vhciDir(), "status*"))
	want := "hs"
	if speed >= usbSpeedSuper {
		want = "ss"
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, ln := range strings.Split(string(b), "\n") {
			fs := strings.Fields(ln)
			if len(fs) < 3 || fs[0] != want {
				continue
			}
			sta, _ := strconv.Atoi(fs[2])
			if sta == 4 { // VDEV_ST_NULL
				if p, err := strconv.Atoi(fs[1]); err == nil {
					return p, nil
				}
			}
		}
	}
	return 0, errors.New("every port of the virtual USB controller is in use")
}

var vhciMu sync.Mutex

// usbAttachLocal makes this system use the device served on stream (busid on the other side).
func usbAttachLocal(stream io.ReadWriteCloser, busid, mode string) (func(), error) {
	if err := usbModprobe("vhci-hcd", vhciDir()); err != nil {
		return nil, err
	}
	info, err := usbipImport(stream, busid)
	if err != nil {
		return nil, err
	}
	mine, k, err := tcpLoopPair()
	if err != nil {
		return nil, err
	}
	usbTune(mine, mode)
	usbTune(k, mode)
	vhciMu.Lock()
	port, err := vhciFreePort(info.Speed)
	if err == nil {
		err = kernelFD(k, func(fd int) error {
			return sysWrite(filepath.Join(vhciDir(), "attach"), fmt.Sprintf("%d %d %d %d", port, fd, info.devID(), info.Speed))
		})
	}
	vhciMu.Unlock()
	if err != nil {
		mine.Close()
		return nil, fmt.Errorf("the virtual USB controller did not take the device: %v", err)
	}
	go pipe(mine, mine, stream)
	var once sync.Once
	return func() {
		once.Do(func() {
			sysWrite(filepath.Join(vhciDir(), "detach"), strconv.Itoa(port))
			stream.Close()
			mine.Close()
		})
	}, nil
}

// usbStartup: nothing to clean up here (the kernel driver is given back when a share ends).
func usbStartup(dir string) {}

func patchUsbipd() {} // usbipd-win is a Windows program
