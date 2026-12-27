package main

// Remote desktop: an encrypted TCP tunnel to the Remote Desktop (3389) or VNC (5900)
// port of a PC in the site, carried over the site's own HTTPS connection and relayed by
// the device the phone or PC is connected to. Nothing extra is opened on the router.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var tunnelPorts = map[int]string{3389: "Remote Desktop", 5900: "VNC"}

func tunnelPort(r *http.Request) (int, error) {
	p, _ := strconv.Atoi(r.URL.Query().Get("port"))
	if p == 0 {
		p = 3389
	}
	if _, ok := tunnelPorts[p]; !ok {
		return 0, errors.New("only Remote Desktop (3389) and VNC (5900) can be tunnelled")
	}
	return p, nil
}

// hijack takes over the client connection and answers 101.
func hijack(w http.ResponseWriter) (net.Conn, *bufio.ReadWriter, error) { return hijackWith(w, "") }

// hijackWith adds header lines (each ending in CRLF) to the answer.
func hijackWith(w http.ResponseWriter, header string) (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("this connection cannot carry a tunnel (HTTP/2); connect with HTTP/1.1")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}
	conn.SetDeadline(time.Time{})
	conn = track(conn) // 0.8.5: a Lockdown closes it
	rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: at-tunnel\r\nConnection: Upgrade\r\n" + header + "\r\n")
	rw.Flush()
	return conn, rw, nil
}

func pipe(a io.ReadWriteCloser, aR io.Reader, b io.ReadWriteCloser) {
	var once sync.Once
	done := func() { once.Do(func() { a.Close(); b.Close() }) }
	go func() { io.Copy(b, aR); done() }()
	io.Copy(a, b)
	done()
}

// hTunnel runs on the PC being controlled: it connects the caller to its own desktop port.
func (a *App) hTunnel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	port, err := tunnelPort(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "at-tunnel") {
		fail(w, 400, "a tunnel request needs Upgrade: at-tunnel")
		return
	}
	if port == 5900 && a.vncServeTunnel(w, r, c) { // after 1.0.3: Action Tunnel VNC (atvnc.go)
		return
	}
	d, err := dialDesktopPort(port)
	if err != nil {
		fail(w, 502, tunnelPorts[port]+" is not accepting connections on "+a.node.Name+". Turn it on from Tools › Remote desktop.")
		return
	}
	conn, rw, err := hijack(w)
	if err != nil {
		d.Close()
		fail(w, 500, err.Error())
		return
	}
	go a.auditLog(c, "remote.desktop", fmt.Sprintf("%s from %s", tunnelPorts[port], c.IP), true)
	pipe(conn, rw, d)
}

// openTunnel connects to the desktop port of another device in the site, through the
// site's peer connection, on behalf of the signed-in user.
// mode: "smooth" or "eco" for Action Tunnel VNC, "" for the device's default.
func (a *App) openTunnel(c *Ctx, target string, port int, mode string) (io.ReadWriteCloser, error) {
	path := "/api/tunnel"
	as, err := a.userAssert(c, target, "GET", path)
	if err != nil {
		return nil, err
	}
	cl, addr, err := a.peerClient(target, 0)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(context.Background(), "GET", "https://"+addr+path+"?port="+strconv.Itoa(port)+vncModeQuery(mode), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Upgrade", "at-tunnel")
	req.Header.Set("Connection", "Upgrade")
	a.signPeer(req)
	req.Header.Set("X-AT-Assert", as)
	req.Header.Set("X-AT-Client", c.IP)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the device did not answer: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		resp.Body.Close()
		return nil, errors.New(strings.TrimSpace(jsonErr(b, resp.Status)))
	}
	rwc, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		resp.Body.Close()
		return nil, errors.New("the device answered without a tunnel")
	}
	return rwc, nil
}

func jsonErr(b []byte, def string) string {
	s := string(b)
	if i := strings.Index(s, `"error":"`); i >= 0 {
		s = s[i+9:]
		if j := strings.Index(s, `"`); j >= 0 {
			return s[:j]
		}
	}
	if s == "" {
		return def
	}
	return s
}

// hTunnelRelay: the request named another device; relay the tunnel to it.
func (a *App) hTunnelRelay(w http.ResponseWriter, r *http.Request, c *Ctx, target string) {
	port, err := tunnelPort(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	ok := c.U.can("remote.desktop", target)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account does not have permission for this (remote.desktop)")
		return
	}
	up, err := a.openTunnel(c, target, port, r.URL.Query().Get("mode"))
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	conn, rw, err := hijack(w)
	if err != nil {
		up.Close()
		fail(w, 500, err.Error())
		return
	}
	pipe(conn, rw, up)
}

// ---------- local listener for a desktop client on this PC ----------

type rdpListener struct {
	ln     net.Listener
	target string
	port   int
	last   time.Time
	active int
	mode   string // Action Tunnel VNC: smooth or eco, for the next connection
}

var rdpMu sync.Mutex
var rdpLns = map[string]*rdpListener{}

// hRDPOpen (from a browser or the Windows app on this same PC) opens a local port that
// leads to another PC's desktop, for mstsc or any VNC viewer.
func (a *App) hRDPOpen(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Node string
		Port int
		Mode string // after 1.0.3: Action Tunnel VNC's Smooth or Eco
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !trustedLocal(r) {
		fail(w, 403, "open remote desktop from Action Tunnel on the PC you are sitting at (or from the phone app)")
		return
	}
	if in.Port == 0 {
		in.Port = 3389
	}
	if _, ok := tunnelPorts[in.Port]; !ok {
		fail(w, 400, "only Remote Desktop (3389) and VNC (5900)")
		return
	}
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", in.Node))
	ok := n != nil && c.U.can("remote.desktop", in.Node)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account does not have permission for this (remote.desktop)")
		return
	}
	if in.Node == a.node.NodeID {
		fail(w, 400, "that is this PC")
		return
	}
	key := in.Node + ":" + strconv.Itoa(in.Port)
	rdpMu.Lock()
	l := rdpLns[key]
	if l == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			rdpMu.Unlock()
			fail(w, 500, err.Error())
			return
		}
		l = &rdpListener{ln: ln, target: in.Node, port: in.Port, last: time.Now()}
		rdpLns[key] = l
		go a.serveRDP(key, l, c)
	}
	l.last = time.Now()
	l.mode = in.Mode
	lp := l.ln.Addr().(*net.TCPAddr).Port
	rdpMu.Unlock()
	addr := "127.0.0.1:" + strconv.Itoa(lp)
	rdp := "full address:s:" + addr + "\r\nprompt for credentials:i:1\r\nadministrative session:i:0\r\nscreen mode id:i:2\r\nauthentication level:i:2\r\n"
	writeJSON(w, 200, map[string]any{"address": addr, "port": lp, "rdp": rdp, "name": n.Name, "kind": tunnelPorts[in.Port]})
}

func (a *App) serveRDP(key string, l *rdpListener, c *Ctx) {
	go func() { // close after 15 minutes without connections
		for range time.Tick(time.Minute) {
			rdpMu.Lock()
			idle := l.active == 0 && time.Since(l.last) > 15*time.Minute
			if idle {
				delete(rdpLns, key)
				l.ln.Close()
			}
			rdpMu.Unlock()
			if idle {
				return
			}
		}
	}()
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return
		}
		go func() {
			rdpMu.Lock()
			mode := l.mode
			rdpMu.Unlock()
			up, err := a.openTunnel(c, l.target, l.port, mode)
			if err != nil {
				logf("remote desktop to %s: %v", l.target, err)
				conn.Close()
				return
			}
			rdpMu.Lock()
			l.active++
			rdpMu.Unlock()
			pipe(conn, conn, up)
			rdpMu.Lock()
			l.active--
			l.last = time.Now()
			rdpMu.Unlock()
		}()
	}
}

// hRDPEnable turns on Remote Desktop on this PC (Windows Pro and up) and allows it
// through the firewall on private networks.
func (a *App) hRDPEnable(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if runtime.GOOS != "windows" {
		fail(w, 400, "on Linux and NAS devices install a VNC server (port 5900) instead")
		return
	}
	if out, err := runCmd(20*time.Second, "reg", "add", `HKLM\SYSTEM\CurrentControlSet\Control\Terminal Server`, "/v", "fDenyTSConnections", "/t", "REG_DWORD", "/d", "0", "/f"); err != nil {
		fail(w, 500, "could not turn Remote Desktop on: "+out)
		return
	}
	runCmd(20*time.Second, "netsh", "advfirewall", "firewall", "set", "rule", "group=@FirewallAPI.dll,-28752", "new", "enable=Yes")
	a.auditLog(c, "remote.enable", "", true)
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Remote Desktop is on. Windows Home editions cannot accept Remote Desktop connections; use a VNC server there."})
}

func (a *App) hRDPStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	out := map[string]any{}
	for p, name := range tunnelPorts {
		var d net.Conn
		var err error
		if p == 5900 {
			d, err = dialDesktopPort(5900)
		} else {
			d, err = net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), 1500*time.Millisecond)
		}
		if err == nil {
			d.Close()
		}
		out[strconv.Itoa(p)] = map[string]any{"name": name, "open": err == nil}
	}
	writeJSON(w, 200, map[string]any{"ports": out, "os": runtime.GOOS, "vnc": detectVNC()})
}

// dialDesktopPort connects to this device's own Remote Desktop or VNC server. 0.8.0: VNC is
// reached through the device's own network address, not 127.0.0.1: TightVNC (and others)
// refuse loopback connections unless told otherwise ("Sorry, loopback connections are not
// enabled"), and the tunnel's end is this device itself.
func dialDesktopPort(port int) (net.Conn, error) {
	ps := strconv.Itoa(port)
	if port == 5900 {
		for _, ip := range ownIPv4s() {
			if d, err := net.DialTimeout("tcp", net.JoinHostPort(ip, ps), 2*time.Second); err == nil {
				return d, nil
			}
		}
	}
	return net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", ps), 4*time.Second)
}

// ownIPv4s: this device's IPv4 addresses on interfaces that are up, not loopback; private
// (home network) addresses first.
func ownIPv4s() []string {
	var priv, other []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() {
				continue
			}
			if n.IP.IsPrivate() {
				priv = append(priv, n.IP.String())
			} else {
				other = append(other, n.IP.String())
			}
		}
	}
	return append(priv, other...)
}

func vncModeQuery(mode string) string {
	if mode == "smooth" || mode == "eco" {
		return "&mode=" + mode
	}
	return ""
}
