package main

// USB over IP on Windows: usbipd-win shares this PC's devices (it listens on 127.0.0.1:3240,
// Action Tunnel connects there and carries the connection to the other node), and usbip-win2
// (its signed virtual USB controller) uses devices from other nodes (its usbip.exe is pointed
// at a one-connection listener on 127.0.0.1 that Action Tunnel joins to the other node).
// Both are free programs, installed from Settings › Deployment › Other programs or from the
// device's Programs list.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

func setTOS(t *net.TCPConn, tos int) {} // Windows ignores IP_TOS without a QoS policy

func usbipdPath() string {
	if p := programFilesPath(`usbipd-win\usbipd.exe`); p != "" {
		return p
	}
	if p, err := exec.LookPath("usbipd"); err == nil {
		return p
	}
	return ""
}

func usbipWin2Path() string {
	if p := programFilesPath(`USBip\usbip.exe`, `usbip-win2\usbip.exe`); p != "" {
		return p
	}
	return ""
}

func usbSupport() map[string]any {
	m := map[string]any{"os": "windows", "canShare": true, "canUse": true}
	if usbipdPath() == "" {
		m["canShare"], m["shareWhy"], m["shareDep"] = false, "Sharing this PC's USB devices needs usbipd-win.", "usbipd"
	}
	if usbipWin2Path() == "" {
		m["canUse"], m["useWhy"], m["useDep"] = false, "Using USB devices from other devices (and controllers from a browser) needs usbip-win2.", "usbipwin2"
	}
	return m
}

var winVidPid = regexp.MustCompile(`(?i)VID_([0-9A-F]{4})&PID_([0-9A-F]{4})`)

func usbEnumerate() ([]usbLocalDev, string) {
	// every USB device and its children (interfaces), with Windows' device class of each
	var pnp []struct{ Name, PNPClass, PNPDeviceID, Manufacturer string }
	psJSON(`@(Get-CimInstance Win32_PnPEntity -Filter "PNPDeviceID LIKE 'USB%' OR PNPDeviceID LIKE 'HID%'" | Select-Object Name,PNPClass,PNPDeviceID,Manufacturer) | ConvertTo-Json -Compress`, 20*time.Second, &pnp)
	type agg struct {
		name, maker string
		classes     []string
	}
	byID := map[string]*agg{}
	for _, p := range pnp {
		m := winVidPid.FindStringSubmatch(p.PNPDeviceID)
		if m == nil {
			continue
		}
		k := strings.ToUpper(m[1] + ":" + m[2])
		g := byID[k]
		if g == nil {
			g = &agg{}
			byID[k] = g
		}
		if p.PNPClass != "" {
			g.classes = append(g.classes, p.PNPClass)
		}
		if strings.HasPrefix(strings.ToUpper(p.PNPDeviceID), "USB\\") && !strings.Contains(strings.ToUpper(p.PNPDeviceID), "&MI_") {
			if g.name == "" || strings.HasPrefix(g.name, "USB ") {
				g.name, g.maker = p.Name, p.Manufacturer
			}
		} else if g.name == "" || strings.HasPrefix(g.name, "USB ") || strings.HasPrefix(g.name, "HID") {
			g.name = p.Name
		}
	}
	var out []usbLocalDev
	add := func(busid, k, desc string, shared bool) {
		var v, pid uint64
		if parts := strings.Split(k, ":"); len(parts) == 2 {
			v, _ = strconv.ParseUint(parts[0], 16, 16)
			pid, _ = strconv.ParseUint(parts[1], 16, 16)
		}
		d := usbLocalDev{BusID: busid, VID: uint16(v), PID: uint16(pid), Name: desc, Shared: shared, Speed: usbSpeedHigh}
		if g := byID[k]; g != nil {
			d.WinClass = g.classes
			if d.Name == "" || strings.HasPrefix(d.Name, "USB ") {
				d.Name = g.name
			}
			d.Maker = g.maker
			delete(byID, k)
		}
		if d.Maker == "(Standard USB Host Controller)" || strings.HasPrefix(d.Maker, "(Standard") {
			d.Maker = ""
		}
		out = append(out, d)
	}
	if p := usbipdPath(); p != "" {
		var st struct {
			Devices []struct {
				BusId, Description, InstanceId string
				PersistedGuid                  *string
				ClientIPAddress                *string
			}
		}
		c := exec.Command(p, "state")
		hideWindow(c)
		if b, err := c.Output(); err == nil && json.Unmarshal(b, &st) == nil {
			for _, d := range st.Devices {
				if d.BusId == "" {
					continue
				}
				k := ""
				if m := winVidPid.FindStringSubmatch(d.InstanceId); m != nil {
					k = strings.ToUpper(m[1] + ":" + m[2])
				}
				add(d.BusId, k, d.Description, d.PersistedGuid != nil)
			}
			return usbFinish(out), ""
		}
	}
	// no usbipd-win: listed (to choose what to share once it is installed), not sharable
	for k, g := range byID {
		if len(g.classes) > 0 && allClasses(g.classes, "USB") && strings.Contains(strings.ToLower(g.name), "hub") {
			continue
		}
		add("", k, g.name, false)
	}
	for i := range out {
		out[i].NoBusID = true
		out[i].BusID = fmt.Sprintf("win-%04x-%04x", out[i].VID, out[i].PID)
	}
	return usbFinish(out), "Install usbipd-win to share these devices."
}

func allClasses(l []string, c string) bool {
	for _, x := range l {
		if !strings.EqualFold(x, c) {
			return false
		}
	}
	return true
}

// usbipd-win answers on every network the PC is on (0.0.0.0:3240), so a device left bound after
// its share ends could be taken by anything on the LAN. Found on SiX-PC: "unbind" run the moment
// the connection closed failed (usbipd still saw the client attached) and the webcam stayed
// shared. So unbind is retried for about half a minute, every failure is logged, and the devices
// this node bound are written down (usb-bound.json) so a crash or restart cleans them up too.
var usbBound = struct {
	sync.Mutex
	file string
}{}

func usbBoundNote(busid string, on bool) {
	usbBound.Lock()
	defer usbBound.Unlock()
	if usbBound.file == "" {
		return
	}
	m := map[string]bool{}
	if b, err := os.ReadFile(usbBound.file); err == nil {
		json.Unmarshal(b, &m)
	}
	if on {
		m[busid] = true
	} else {
		delete(m, busid)
	}
	if len(m) == 0 {
		os.Remove(usbBound.file)
		return
	}
	b, _ := json.Marshal(m)
	os.WriteFile(usbBound.file, b, 0o600)
}

func usbipdUnbind(p, busid string) bool {
	wait := 300 * time.Millisecond
	for i := 0; i < 8; i++ {
		time.Sleep(wait)
		if usbSessBusy(busid) != "" { // shared again meanwhile: leave it bound
			return true
		}
		c := exec.Command(p, "unbind", "--busid", busid)
		hideWindow(c)
		out, err := c.CombinedOutput()
		if err == nil {
			usbBoundNote(busid, false)
			if i > 0 {
				logf("usb: usbipd unbind %s worked on try %d", busid, i+1)
			}
			return true
		}
		logf("usb: usbipd unbind %s failed (try %d): %v %s", busid, i+1, err, strings.TrimSpace(string(out)))
		if wait < 8*time.Second {
			wait *= 2
		}
	}
	logf("usb: %s is still shared by usbipd after 8 tries; it is unbound at the next start", busid)
	return false
}

// usbStartup: unbinds what this node bound before a crash or restart.
func usbStartup(dir string) {
	// a restart or update drops every connection, and usbip-win2 then retries them for two hours
	if exe := usbipWin2Path(); exe != "" {
		c := exec.Command(exe, "attach", "--stop-all")
		hideWindow(c)
		c.Run()
	}
	usbBound.Lock()
	usbBound.file = filepath.Join(dir, "usb-bound.json")
	usbBound.Unlock()
	defer patchUsbipd() // after the unbinding below
	b, err := os.ReadFile(usbBound.file)
	if err != nil {
		return
	}
	m := map[string]bool{}
	json.Unmarshal(b, &m)
	p := usbipdPath()
	if p == "" {
		return
	}
	for busid := range m {
		logf("usb: unbinding %s left shared by an earlier run", busid)
		usbipdUnbind(p, busid)
	}
}

// usbExportLocal: usbipd-win serves the device; this joins its connection to stream.
func usbExportLocal(stream io.ReadWriteCloser, busid string) (func(), error) {
	p := usbipdPath()
	if p == "" {
		return nil, errors.New("usbipd-win is not installed on this PC")
	}
	patchUsbipd() // usbipd-win may have been installed or repaired since this service started
	devs, _ := usbEnumerate()
	shared := false
	for _, d := range devs {
		if d.BusID == busid {
			shared = d.Shared
		}
	}
	bound := false
	if !shared {
		c := exec.Command(p, "bind", "--busid", busid)
		hideWindow(c)
		if out, err := c.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("usbipd could not share it: %s", strings.TrimSpace(string(out)))
		}
		bound = true
		usbBoundNote(busid, true)
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:3240", 5*time.Second)
	if err != nil {
		return nil, errors.New("the usbipd service is not running on this PC")
	}
	conn.(*net.TCPConn).SetNoDelay(true)
	go pipe(conn, conn, stream)
	var once sync.Once
	return func() {
		once.Do(func() {
			stream.Close()
			conn.Close()
			if bound {
				go usbipdUnbind(p, busid)
			}
		})
	}, nil
}

var usbipAttachedPort = regexp.MustCompile(`(?i)port\s+(\d+)`)

// usbAttachLocal: usbip-win2's usbip.exe connects to a one-time listener here, which is joined to stream.
func usbAttachLocal(stream io.ReadWriteCloser, busid, mode string) (func(), error) {
	exe := usbipWin2Path()
	if exe == "" {
		return nil, errors.New("usbip-win2 is not installed on this PC")
	}
	var host string
	var tcpPort int
	conn, out, err := usbAttachVia(stream, mode, 30*time.Second, func(ctx context.Context, h string, p int) ([]byte, error) {
		host, tcpPort = h, p
		run := func(args []string) ([]byte, error) {
			c := exec.CommandContext(ctx, exe, args...)
			c.WaitDelay = 2 * time.Second
			hideWindow(c)
			return c.CombinedOutput()
		}
		// --once: without it usbip-win2 keeps retrying a failed attach for two hours
		b, err := run(append(usbipWin2Args(h, p, busid), "--once"))
		if err != nil && strings.Contains(string(b), "--once") { // an older usbip.exe
			b, err = run(usbipWin2Args(h, p, busid))
		}
		return b, err
	})
	if err != nil {
		return nil, err
	}
	port := ""
	if m := usbipAttachedPort.FindStringSubmatch(out); m != nil {
		port = m[1]
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			// detach before closing: a connection that just drops makes usbip-win2 reattach.
			// The port number may by now belong to another device, so check whose it is.
			if port != "" {
				c := exec.Command(exe, "port", port)
				hideWindow(c)
				if b, _ := c.Output(); usbipPortIs(string(b), host, tcpPort, busid) {
					c = exec.Command(exe, "detach", "-p", port)
					hideWindow(c)
					c.Run()
				}
			}
			stream.Close()
			conn.Close()
			// the other side may have closed first: stop the attempts usbip-win2 then queued
			go func() {
				for _, wait := range []time.Duration{time.Second, 5 * time.Second} {
					time.Sleep(wait)
					c := exec.Command(exe, append(usbipWin2Args(host, tcpPort, busid), "--stop")...)
					hideWindow(c)
					c.Run()
				}
			}()
		})
	}, nil
}

var usbipdPatchMu sync.Mutex

// patchUsbipd: see usbip_patch.go. Does nothing unless an unpatched 5.3.0 is installed, this
// install carries the patched one, and no device is in use.
func patchUsbipd() {
	usbipdPatchMu.Lock()
	defer usbipdPatchMu.Unlock()
	p := usbipdPath()
	self, err := os.Executable()
	if p == "" || err != nil {
		return
	}
	patched := filepath.Join(filepath.Dir(self), "usbipd-patch", "usbipd.exe")
	if !fileExists(patched) || !usbipdReplaceable[fileSHA256(p)] {
		return
	}
	c := exec.Command(p, "state")
	hideWindow(c)
	if out, err := c.Output(); err != nil || usbipdInUse(out) {
		logf("usb: usbipd-win is not patched yet: one of its devices is in use")
		return
	}
	service := func(verb string) func() error {
		return func() error {
			c := exec.Command("net", verb, "usbipd")
			hideWindow(c)
			if out, err := c.CombinedOutput(); err != nil {
				return fmt.Errorf("net %s usbipd: %s", verb, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	if err := swapUsbipd(p, patched, service("stop"), service("start")); err != nil {
		logf("usb: could not patch usbipd-win: %v", err)
		return
	}
	// the service listens a moment after Windows says it has started
	for i := 0; i < 20; i++ {
		if conn, err := net.DialTimeout("tcp", "127.0.0.1:3240", time.Second); err == nil {
			conn.Close()
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	logf("usb: patched usbipd-win 5.3.0 so webcams work (the original is beside it)")
}
