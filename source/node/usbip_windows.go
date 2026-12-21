package main

// USB over IP on Windows: usbipd-win shares this PC's devices (it listens on 127.0.0.1:3240,
// Action Tunnel connects there and carries the connection to the other node), and usbip-win2
// (its signed virtual USB controller) uses devices from other nodes (its usbip.exe is pointed
// at a one-connection listener on 127.0.0.1 that Action Tunnel joins to the other node).
// Both are free programs, installed from Settings › Deployment › Other programs or from the
// device's Programs list.

import (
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
	usbBound.Lock()
	usbBound.file = filepath.Join(dir, "usb-bound.json")
	usbBound.Unlock()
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
	try := func(host string, port int, args ...string) (net.Conn, string, error) {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, "", err
		}
		defer ln.Close()
		got := make(chan net.Conn, 1)
		go func() {
			if c, err := ln.Accept(); err == nil {
				got <- c
			}
		}()
		c := exec.Command(exe, append([]string{"attach", "-r", host}, append(args, "-b", busid)...)...)
		hideWindow(c)
		out, err := c.CombinedOutput()
		select {
		case conn := <-got:
			if err != nil {
				conn.Close()
				return nil, "", fmt.Errorf("usbip-win2: %s", strings.TrimSpace(string(out)))
			}
			return conn, string(out), nil
		case <-time.After(2 * time.Second):
		}
		if err == nil {
			err = errors.New("usbip-win2 did not connect")
		}
		return nil, "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	// usbip.exe's --tcp-port where it has one; else the standard port on a spare loopback address
	var conn net.Conn
	out, err := "", errors.New("no free local port")
	if ln, e := net.Listen("tcp", "127.0.0.1:0"); e == nil {
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		conn, out, err = try("127.0.0.1", port, "--tcp-port", strconv.Itoa(port))
	}
	for i := 2; conn == nil && i < 6; i++ {
		conn, out, err = try(fmt.Sprintf("127.0.0.%d", i), 3240)
	}
	if conn == nil {
		return nil, err
	}
	usbTune(conn, mode)
	go pipe(conn, conn, stream)
	port := ""
	if m := usbipAttachedPort.FindStringSubmatch(out); m != nil {
		port = m[1]
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			stream.Close()
			conn.Close()
			if port != "" {
				c := exec.Command(exe, "detach", "-p", port)
				hideWindow(c)
				c.Run()
			}
		})
	}, nil
}
