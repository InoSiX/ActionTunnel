package main

// Action Tunnel VNC: settings, what the device reports, and how a viewer reaches it.
//
// On by default on Linux devices that have a screen. A viewer opened from Action Tunnel
// (Windows app, Linux app, phone, Remote Desktop page) comes through the tunnel
// (tunnel.go, /api/tunnel?port=5900), is served inside this process and is not asked for a
// password: the tunnel already checked the person's Action Tunnel sign-in and their
// remote.desktop permission. Nothing listens on the network for it. Viewers that connect
// straight over the home network (port 5900, with a VNC password) are off until turned on.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type vncBuiltinConf struct {
	Off      bool   `json:"off,omitempty"`      // the device's own VNC server (wayvnc ...) answers instead
	Mode     string `json:"mode,omitempty"`     // "smooth" (default) or "eco": for viewers that don't choose
	LAN      bool   `json:"lan,omitempty"`      // also listen on port 5900 for viewers on the network
	Password string `json:"password,omitempty"` // their VNC password (8 characters)
	Set      bool   `json:"set,omitempty"`      // someone switched it on or off (Windows: otherwise an installed server keeps answering)
}

// VNCBuiltin is what the device reports about it (NodeRec.vnc.builtin).
type VNCBuiltin struct {
	On      bool   `json:"on"`
	Ready   bool   `json:"ready"`             // it can see the screen
	Capture string `json:"capture,omitempty"` // how: "Wayland screencopy", "KMS zero-copy"
	Error   string `json:"error,omitempty"`   // why it can't
	Mode    string `json:"mode"`
	Viewers int    `json:"viewers"`
	LAN     bool   `json:"lan,omitempty"`
	Other   string `json:"other,omitempty"`   // a VNC server installed besides (wayvnc ...)
	Screens bool   `json:"screens,omitempty"` // a viewer may pick one monitor (atvnc_screens.go)
	// after 1.0.4: the last viewer that came through the tunnel, so the page that opened the
	// viewer can say whether it arrived (the Windows app only knows it started a viewer)
	Last *VNCLast `json:"last,omitempty"`
}

type VNCLast struct {
	At     int64  `json:"at"`    // unix ms when it arrived
	Shown  bool   `json:"shown"` // it got the screen
	Error  string `json:"error,omitempty"`
	Viewer string `json:"viewer,omitempty"` // the viewer's RFB version (3.3, 3.7, 3.8)
}

var vncB struct {
	sync.Mutex
	dir     string
	conf    vncBuiltinConf
	loaded  bool
	fb      *vncFB
	probeAt time.Time
	probe   string
	probeE  string
	lan     net.Listener
	last    *VNCLast
}

func vncConfPath() string { return filepath.Join(vncB.dir, "vnc-builtin.json") }

func vncConf() vncBuiltinConf {
	vncB.Lock()
	defer vncB.Unlock()
	if !vncB.loaded && vncB.dir != "" {
		if b, err := os.ReadFile(vncConfPath()); err == nil {
			json.Unmarshal(b, &vncB.conf)
		}
		vncB.loaded = true
	}
	c := vncB.conf
	if !c.Set && vncOtherServer() {
		c.Off = true
	}
	if c.Mode != "eco" {
		c.Mode = "smooth"
	}
	return c
}

func vncSaveConf(c vncBuiltinConf) error {
	vncB.Lock()
	vncB.conf, vncB.loaded = c, true
	vncB.Unlock()
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(vncConfPath(), b, 0o600)
}

func vncEngine() *vncFB {
	vncB.Lock()
	defer vncB.Unlock()
	if vncB.fb == nil {
		vncB.fb = newVNCFB(vncOpenCapture)
	}
	return vncB.fb
}

// vncBuiltinState: cheap; looks at the screen again at most once a minute while nobody watches.
func vncBuiltinState() *VNCBuiltin {
	if !vncBuiltinOS {
		return nil
	}
	c := vncConf()
	st := &VNCBuiltin{On: !c.Off, Mode: c.Mode, LAN: c.LAN && c.Password != "", Screens: vncPickScreens}
	vncB.Lock()
	if vncB.last != nil {
		l := *vncB.last
		st.Last = &l
	}
	vncB.Unlock()
	fb := vncEngine()
	st.Viewers = fb.viewers() + int(vncHelpers.Load())
	if fb.viewers() > 0 {
		fb.mu.RLock()
		st.Ready, st.Capture = true, fb.capName
		fb.mu.RUnlock()
		return st
	}
	vncB.Lock()
	again := time.Minute
	if vncB.probe == "" {
		again = 15 * time.Second // no screen yet (the desktop is still starting): look again soon
	}
	stale := time.Since(vncB.probeAt) > again
	if stale {
		vncB.probeAt = time.Now()
	}
	st.Capture, st.Error = vncB.probe, vncB.probeE
	vncB.Unlock()
	if stale {
		go vncProbe()
	}
	st.Ready = st.Capture != ""
	return st
}

// vncBuiltinUsable: viewers that come through the tunnel get the built-in server.
func vncBuiltinUsable() bool {
	vncB.Lock()
	never := vncB.probeAt.IsZero()
	vncB.Unlock()
	if never && vncEngine().viewers() == 0 { // the first viewer since start: look now
		vncProbe()
	}
	st := vncBuiltinState()
	return st != nil && st.On && st.Ready
}

// vncProbe opens the screen capture once to see that it works, and closes it.
func vncProbe() {
	if !vncBuiltinOS || vncConf().Off {
		return
	}
	name, e := "", ""
	if n, err := vncProbeScreen(); err == nil {
		name = n
	} else {
		e = err.Error()
	}
	vncB.Lock()
	vncB.probe, vncB.probeE, vncB.probeAt = name, e, time.Now()
	vncB.Unlock()
}

func vncHostName() string {
	h, _ := os.Hostname()
	if h == "" {
		h = "Raspberry Pi"
	}
	return h
}

// bufConn: a hijacked connection whose first bytes may already sit in the HTTP reader.
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// vncServeTunnel serves a tunnel to port 5900 itself; false when the built-in server is
// off or can't see the screen (the tunnel then goes to whatever listens on 5900).
func (a *App) vncServeTunnel(w http.ResponseWriter, r *http.Request, c *Ctx) bool {
	if !vncBuiltinUsable() {
		if st := vncBuiltinState(); st != nil && st.On { // said so to the page that opened the viewer
			vncB.Lock()
			vncB.last = &VNCLast{At: time.Now().UnixMilli(), Error: "Action Tunnel VNC can't see the screen: " + st.Error}
			vncB.Unlock()
		}
		return false
	}
	mode := r.URL.Query().Get("mode")
	if mode != "eco" && mode != "smooth" {
		mode = vncConf().Mode
	}
	conn, rw, err := hijack(w)
	if err != nil {
		fail(w, 500, err.Error())
		return true
	}
	go a.auditLog(c, "remote.desktop", fmt.Sprintf("Action Tunnel VNC (%s) from %s", mode, c.IP), true)
	last := &VNCLast{At: time.Now().UnixMilli()}
	onShown := func(minor int) {
		vncB.Lock()
		last.Shown, last.Viewer = true, fmt.Sprintf("3.%d", minor)
		vncB.last = last
		vncB.Unlock()
	}
	vncB.Lock()
	vncB.last = last
	vncB.Unlock()
	logf("VNC: viewer from %s (%s)", c.IP, mode)
	seen, gone := vncWatch(bufConn{conn, rw.Reader}, c.Name)
	err = vncServeConn(seen, mode, "", true, onShown)
	gone()
	conn.Close()
	if err != nil && !strings.Contains(err.Error(), "closed") && err.Error() != "EOF" {
		logf("VNC: viewer from %s: %v", c.IP, err)
	}
	vncB.Lock()
	if !last.Shown {
		e := "the viewer hung up before the screen was shown"
		switch {
		case err == nil || err.Error() == "EOF" || strings.Contains(err.Error(), "reset by peer"):
		case strings.Contains(err.Error(), "timeout"):
			e = "the viewer connected but stopped answering before the screen was shown (is it waiting on a question?)"
		default:
			e = err.Error()
		}
		last.Error = e
	}
	vncB.Unlock()
	return true
}

// vncLANSync starts or stops the listener on port 5900 for viewers on the network.
func vncLANSync() error {
	c := vncConf()
	want := vncBuiltinOS && !c.Off && c.LAN && c.Password != ""
	vncB.Lock()
	defer vncB.Unlock()
	if !want {
		if vncB.lan != nil {
			vncB.lan.Close()
			vncB.lan = nil
		}
		return nil
	}
	if vncB.lan != nil {
		return nil
	}
	ln, err := net.Listen("tcp", ":5900")
	if err != nil {
		return fmt.Errorf("port 5900 is taken (another VNC server?): %v", err)
	}
	vncB.lan = ln
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				cc := vncConf()
				seen, gone := vncWatch(conn, clientHost(conn))
				defer gone()
				if err := vncServeConn(seen, cc.Mode, cc.Password, false, nil); err != nil && err.Error() != "EOF" {
					logf("VNC: network viewer %s: %v", conn.RemoteAddr(), err)
				}
			}()
		}
	}()
	return nil
}

func (a *App) vncBuiltinStart() {
	vncB.Lock()
	vncB.dir = a.dir
	vncB.Unlock()
	if !vncBuiltinOS {
		return
	}
	if err := vncLANSync(); err != nil {
		logf("VNC: %v", err)
	}
}

func (a *App) hVNCBuiltinGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	st := vncBuiltinState()
	if st == nil {
		fail(w, 400, "Action Tunnel VNC runs on Windows, Linux and Raspberry Pi devices")
		return
	}
	out := map[string]any{"state": st}
	a.mu.Lock()
	cfg := c.U.can("devices.config", a.node.NodeID)
	a.mu.Unlock()
	if cfg {
		out["password"] = vncConf().Password
	}
	writeJSON(w, 200, out)
}

func (a *App) hVNCBuiltinSet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !vncBuiltinOS {
		fail(w, 400, "Action Tunnel VNC runs on Windows, Linux and Raspberry Pi devices")
		return
	}
	var in struct {
		On          *bool
		Mode        string
		LAN         *bool
		NewPassword bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	cf := vncConf()
	if in.On != nil {
		cf.Off, cf.Set = !*in.On, true
	}
	if in.Mode == "smooth" || in.Mode == "eco" {
		cf.Mode = in.Mode
	}
	if in.LAN != nil {
		cf.LAN = *in.LAN
	}
	if cf.LAN && (cf.Password == "" || in.NewPassword) {
		cf.Password = vncPassword()
	}
	if err := vncSaveConf(cf); err != nil {
		fail(w, 500, err.Error())
		return
	}
	vncCache.Lock()
	vncCache.at = time.Time{} // report it at the next sync
	vncCache.Unlock()
	go a.auditLog(c, "remote.vnc-builtin", fmt.Sprintf("on=%v mode=%s lan=%v", !cf.Off, cf.Mode, cf.LAN), true)
	if err := vncLANSync(); err != nil {
		fail(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "state": vncBuiltinState(), "password": cf.Password})
}

// vncHelpers: viewers served by a helper process in the desktop's session (Windows).
var vncHelpers atomic.Int32

// vncServeInProcess runs one viewer in this process, from this process's view of the screen.
func vncServeInProcess(conn net.Conn, mode, password string, trust bool, onShown func(minor int)) error {
	in, err := vncSharedInput()
	if err != nil {
		logf("VNC: %v (view only)", err)
		in = nil
	}
	cl := newVNCClient(conn, vncEngine(), in, mode, "Action Tunnel · "+vncHostName(), trust)
	cl.onShown = onShown
	cl.clip = setClipboard
	cl.watch = watchClipboard
	return cl.serve(password)
}
