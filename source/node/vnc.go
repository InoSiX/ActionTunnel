package main

// 0.8.8: which VNC server a device has, whether it is accepting connections on 5900, and
// which sign-in it offers. Before this the Remote Desktop tab never looked: its (i) always
// said "TightVNC is not installed", even on PCs where TightVNC was running.
//
// The sign-in matters because TightVNC 4 (Oct 2026) added its own SRP sign-in; a server set
// to offer only that is refused by AVNC and most other viewers with "authentication error"
// before any password is asked.

import (
	"bufio"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// VNCState is reported in NodeRec (vnc, vncOn, vncAuth) and by GET /api/rdp/status.
type VNCState struct {
	Server string `json:"server"` // "TightVNC", "RealVNC", "x11vnc", "wayvnc", ... or "" when none is installed
	On     bool   `json:"on"`     // something accepts connections on port 5900
	Auth   string `json:"auth"`   // "vnc" (password), "user" (user name + password), "none", "other" (only sign-ins most viewers lack), "refused", "" unknown
	Types  []int  `json:"types,omitempty"`
	// PiConnect: Raspberry Pi Connect is installed ("on" while its service runs, "off" otherwise, "" not installed)
	PiConnect string `json:"piConnect,omitempty"`
	Pi        bool   `json:"pi,omitempty"` // a Raspberry Pi (Pi Connect and raspi-config's VNC switch apply)
	// after 1.0.3: Action Tunnel's own VNC server (atvnc.go); when on and able to see the
	// screen, it is what VNC connections through Action Tunnel reach
	Builtin *VNCBuiltin `json:"builtin,omitempty"`
}

var vncCache struct {
	sync.Mutex
	at      time.Time
	st      VNCState
	running bool
}

// vncState answers from a cache at once (callers may hold a.mu) and refreshes in the
// background at most once a minute.
func vncState() VNCState {
	vncCache.Lock()
	defer vncCache.Unlock()
	if time.Since(vncCache.at) > time.Minute && !vncCache.running {
		vncCache.running = true
		go func() {
			st := detectVNC()
			vncCache.Lock()
			vncCache.st, vncCache.at, vncCache.running = st, time.Now(), false
			vncCache.Unlock()
		}()
	}
	return vncCache.st
}

// vncServer is the short form for other features (deps.go): the server's name, "" when none.
func vncServer() (name string, running bool) {
	vncCache.Lock()
	fresh := !vncCache.at.IsZero()
	vncCache.Unlock()
	st := vncState()
	if !fresh {
		st = detectVNC() // first call: answer properly rather than "missing"
	}
	return st.Server, st.On
}

func detectVNC() VNCState {
	st := VNCState{Server: vncInstalled(), PiConnect: piConnectState(), Pi: isRaspberryPi()}
	vncB.Lock()
	never := vncB.probeAt.IsZero()
	vncB.Unlock()
	if never { // the first report after start says whether it can see the screen
		vncProbe()
	}
	if b := vncBuiltinState(); b != nil {
		st.Builtin = b
		if b.On && b.Ready { // the tunnel is served by Action Tunnel itself: no password, any viewer
			b.Other = st.Server
			st.Server, st.On, st.Auth, st.Types = "Action Tunnel VNC", true, "none", []int{1}
			return st
		}
	}
	if c, err := dialDesktopPort(5900); err == nil {
		st.On = true
		st.Types = rfbSecurityTypes(c)
		c.Close()
		st.Auth = rfbAuthKind(st.Types)
		if st.Server == "" {
			st.Server = "VNC server"
		}
	}
	return st
}

// rfbSecurityTypes reads the server's greeting and the sign-in types it offers (RFC 6143
// 7.1.1-7.1.2), then hangs up before choosing one, so no failed sign-in is counted.
func rfbSecurityTypes(c net.Conn) []int {
	c.SetDeadline(time.Now().Add(3 * time.Second))
	r := bufio.NewReader(c)
	ver := make([]byte, 12)
	if _, err := io.ReadFull(r, ver); err != nil || string(ver[:4]) != "RFB " {
		return nil
	}
	minor, _ := strconv.Atoi(string(ver[8:11]))
	if string(ver[4:7]) == "003" && minor < 7 {
		// 3.3: the server picks the type: a 4-byte number
		if _, err := c.Write([]byte("RFB 003.003\n")); err != nil {
			return nil
		}
		b := make([]byte, 4)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil
		}
		return []int{int(b[3]) | int(b[2])<<8 | int(b[1])<<16 | int(b[0])<<24}
	}
	if _, err := c.Write([]byte("RFB 003.008\n")); err != nil {
		return nil
	}
	n, err := r.ReadByte()
	if err != nil || n == 0 {
		return []int{} // refused: the reason follows ("not configured properly", "loopback")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil
	}
	t := make([]int, n)
	for i, x := range b {
		t[i] = int(x)
	}
	return t
}

// rfbAuthKind: 2 is the classic VNC password every viewer knows, and 16 (Tight) wraps it;
// 19 (VeNCrypt), 30 (Apple) and 5/6 (RSA-AES, wayvnc on Raspberry Pi OS) sign in with a user
// name and password; 1 is none. Anything else alone (TightVNC 4's SRP, RealVNC's own) is
// "other": AVNC and most viewers refuse it before asking for a password.
func rfbAuthKind(types []int) string {
	if types == nil {
		return ""
	}
	if len(types) == 0 {
		return "refused"
	}
	kind := "other"
	for _, t := range types {
		switch t {
		case 2, 16:
			return "vnc"
		case 19, 30, 5, 6:
			kind = "user"
		case 1:
			if kind == "other" {
				kind = "none"
			}
		}
	}
	return kind
}
