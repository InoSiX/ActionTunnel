package main

// ---------- a device's own web interface (DSM) from outside, through the relay (0.6.3) ----------
//
// Away from home the apps open a device's web interface (a Synology's DSM) at the
// site's dynamic DNS name. When that does not answer (the router does not forward the
// DSM port), the device the app talks to relays it: it listens on its own port + 3
// (47113 by default, mapped on the router by UPnP like its main port), and passes
// everything to the device's web interface on the home network. A browser gets there
// with a one-time link from the app; that sets a cookie for this relay only, valid for
// eight hours and bound to that one device. The relay's certificate is the Action
// Tunnel device's own, so the browser warns about it once.

import (
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type wuiTicket struct {
	target  string // the device's web interface, e.g. https://192.168.24.101:5001
	expires time.Time
	start   string // the page opened first ("/admin/" for Pi-hole); "/" when empty
	// 0.7.8: sign in for the user: an ASUS router addon with its user name and password
	// signs in to the router when the page opens, so its sign-in page is skipped
	kind, user, pass string
	by               string // 0.9.2: the account that opened it, for the offline page's Wake button
	title            string // the device's (or addon's) name
}

// wuiKick: map the relay's router port again now (remap.go).
var wuiKick = make(chan struct{}, 1)

var wui = struct {
	sync.Mutex
	tickets  map[string]wuiTicket // one-time links
	sessions map[string]wuiTicket // cookie -> target
	port     int                  // outside port of the relay, once listening
	mapped   bool
	err      string
}{tickets: map[string]wuiTicket{}, sessions: map[string]wuiTicket{}}

const wuiCookie = "at_webui"

func (a *App) webUIPort() int { return a.node.Port + 3 }

// wuiOutsideGap keeps the relay's outside port away from the ports upnpMapFree hands out for
// the devices themselves (their port and the 63 above it). A phone remembers those; when the
// relay took one over, the phone asked the relay and got a 403.
const wuiOutsideGap = 100

// webUIRelayLoop listens for relayed web interfaces and keeps the router mapping.
func (a *App) webUIRelayLoop() {
	a.mu.Lock()
	port, upnp := a.webUIPort(), a.node.UPnP
	cert := a.cert
	a.mu.Unlock()
	srv := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: a.floodWrapMode(http.HandlerFunc(a.serveWebUIRelay), false), // 0.9.9: flood guard
		TLSConfig: withClusterCert(cert), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 256 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		ln, err := a.guardListen(srv.Addr)
		if err == nil {
			err = srv.ServeTLS(ln, "", "")
		}
		if err != nil {
			wui.Lock()
			wui.err = err.Error()
			wui.Unlock()
		}
	}()
	wui.Lock()
	wui.port = port
	wui.Unlock()
	for {
		if upnp {
			a.mu.Lock()
			avoid := a.clusterOutsidePortsLocked()
			prefer := a.node.LeaseWeb // the port leased to it, so links stay as they were
			a.mu.Unlock()
			wui.Lock()
			if wui.mapped {
				prefer = wui.port
			}
			wui.Unlock()
			ext, err := upnpMapFreeFrom(port+wuiOutsideGap, port, "TCP", "Action Tunnel web interface relay", prefer, avoid, nil, nil)
			wui.Lock()
			if err == nil {
				wui.port, wui.mapped, wui.err = ext, true, ""
			} else {
				wui.port, wui.mapped, wui.err = port, false, err.Error() // an old outside port no longer applies
			}
			wui.Unlock()
			if err == nil {
				a.keepLease(&a.node.LeaseWeb, ext)
			}
		}
		// forget expired links and sessions
		wui.Lock()
		for k, t := range wui.tickets {
			if time.Now().After(t.expires) {
				delete(wui.tickets, k)
			}
		}
		for k, t := range wui.sessions {
			if time.Now().After(t.expires) {
				delete(wui.sessions, k)
			}
		}
		wui.Unlock()
		select {
		case <-wuiKick:
		case <-time.After(30 * time.Minute):
		}
	}
}

// hWebUITicket: a one-time link to a device's web interface through this device.
func (a *App) hWebUITicket(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Node, Connector string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", in.Node))
	ok := c.U.can("devices.config", in.Node) || c.U.can("nas.use", in.Node)
	start := ""
	autoKind, autoUser, autoPass := "", "", ""
	// an addon's own web page (0.7.0): the router's, Pi-hole's or OctoPrint's, through this device
	if in.Connector != "" {
		n, ok = nil, false
		if cr := decode[ConnRec](a.recGet("connector", in.Connector)); cr != nil && cr.Settings["url"] != "" && cr.Type != "exec" {
			ok = c.U.can("connectors.control", a.connectorHost(*cr))
			n = &NodeRec{Name: cr.Name, WebUI: normalizeURL(cr.Settings["url"])}
			if cr.Type == "asus" && cr.Settings["user"] != "" && cr.Settings["pass"] != "" && cr.Settings["autologin"] != "0" {
				autoKind, autoUser, autoPass = "asus", cr.Settings["user"], cr.Settings["pass"]
			}
			if u, err := url.Parse(n.WebUI); err == nil {
				start = strings.TrimSuffix(u.Path, "/") + "/"
				u.Path, u.RawQuery = "", ""
				n.WebUI = u.String()
			}
			if cr.Type == "pihole" && !strings.HasSuffix(start, "/admin/") {
				start = strings.TrimSuffix(start, "/") + "/admin/"
			}
		}
	}
	a.mu.Unlock()
	if n == nil || n.WebUI == "" {
		fail(w, 404, "that device has no web interface")
		return
	}
	if !ok {
		fail(w, 403, "your account may not open that device's web interface")
		return
	}
	n.WebUI = a.webSchemeProbe(n.WebUI, false) // 0.7.6: HTTPS or HTTP, whichever answers
	t := randHex(16)
	wui.Lock()
	wui.tickets[t] = wuiTicket{target: n.WebUI, expires: time.Now().Add(2 * time.Minute), start: start, kind: autoKind, user: autoUser, pass: autoPass, by: c.Name, title: n.Name}
	port, mapped, err := wui.port, wui.mapped, wui.err
	wui.Unlock()
	host := r.Host
	if h, _, e := net.SplitHostPort(host); e == nil {
		host = h
	}
	// 0.8.7: wui.port is the router's outside port, which only works from the internet.
	// A page opened on this device, on the home network or in the VPN reaches the relay
	// at its own port: the outside one is closed there ("localhost refused to connect"
	// once another device held the outside port 47113 and this one got another number).
	if hostInside(host) {
		port = a.webUIPort()
	}
	writeJSON(w, 200, map[string]any{"url": "https://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/__at/open?t=" + t,
		"mapped": mapped, "error": err, "port": port,
		"warning": "Opened through " + a.node.Name + ", because " + n.Name + "'s web interface is not reachable from the internet. Your browser warns about the certificate once: it is the Action Tunnel device's own."})
}

func (a *App) serveWebUIRelay(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		http.Error(w, lockMsg, 423)
		return
	}
	if r.URL.Path == "/__at/open" {
		t := r.URL.Query().Get("t")
		wui.Lock()
		tk, ok := wui.tickets[t]
		delete(wui.tickets, t)
		var sid string
		if ok && time.Now().Before(tk.expires) {
			sid = randHex(24)
			wui.sessions[sid] = wuiTicket{target: tk.target, expires: time.Now().Add(8 * time.Hour), by: tk.by, title: tk.title}
		}
		wui.Unlock()
		if sid == "" {
			http.Error(w, "This link was already used or has expired. Open the web interface again from Action Tunnel.", 403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: wuiCookie, Value: sid, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 8 * 3600})
		to := "/"
		if strings.HasPrefix(tk.start, "/") && !strings.HasPrefix(tk.start, "//") {
			to = tk.start
		}
		// 0.7.8: the router's sign-in, done here with the addon's credentials; the browser gets
		// only the session cookie. On failure the router's own sign-in page shows as before.
		if tk.kind == "asus" {
			cl := &http.Client{Transport: wuiTransport, Timeout: 10 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			ua := r.UserAgent()
			if ua == "" {
				ua = "Mozilla/5.0"
			}
			if tok, err := asusLogin(cl, strings.TrimRight(tk.target, "/"), tk.user, tk.pass, ua); err == nil {
				http.SetCookie(w, &http.Cookie{Name: "asus_token", Value: tok, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
				if to == "/" {
					to = "/index.asp"
				}
			} else {
				log.Printf("webui: signing in to %s for the user failed: %v", tk.target, err)
			}
		}
		http.Redirect(w, r, to, http.StatusFound)
		return
	}
	ck, err := r.Cookie(wuiCookie)
	if err != nil {
		http.Error(w, "Open the web interface from Action Tunnel.", 403)
		return
	}
	wui.Lock()
	s, ok := wui.sessions[ck.Value]
	wui.Unlock()
	if !ok || time.Now().After(s.expires) {
		http.Error(w, "This session has ended. Open the web interface again from Action Tunnel.", 403)
		return
	}
	u, err := url.Parse(s.target)
	if err != nil {
		http.Error(w, "bad target", 500)
		return
	}
	// 0.9.2: the device being off or asleep gets a page saying so, with a Wake button
	if r.URL.Path == "/__at/wake" && r.Method == http.MethodPost {
		a.downWake(w, r, u.Hostname(), s.by)
		return
	}
	if a.knownDown(u) {
		a.downPage(w, r, u, nil, s.title, s.target, s.by)
		return
	}
	p := httputil.NewSingleHostReverseProxy(u)
	p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		a.downPage(w, r, u, err, s.title, s.target, s.by)
	}
	p.Transport = wuiTransport // DSM's own certificate, on the home network; one transport for all requests (0.6.6)
	base := p.Director
	p.Director = func(q *http.Request) {
		base(q)
		q.Host = u.Host
		// DSM 7.2 checks where requests come from: they come from itself
		if q.Header.Get("Origin") != "" {
			q.Header.Set("Origin", u.Scheme+"://"+u.Host)
		}
		if ref := q.Header.Get("Referer"); ref != "" {
			if ru, e := url.Parse(ref); e == nil {
				ru.Scheme, ru.Host = u.Scheme, u.Host
				q.Header.Set("Referer", ru.String())
			}
		}
		// our cookie stays here
		cs := q.Cookies()
		q.Header.Del("Cookie")
		for _, c := range cs {
			if c.Name != wuiCookie {
				q.AddCookie(c)
			}
		}
	}
	p.ModifyResponse = func(resp *http.Response) error {
		if loc := resp.Header.Get("Location"); strings.HasPrefix(loc, s.target) {
			resp.Header.Set("Location", strings.TrimPrefix(loc, s.target))
		}
		// The DSM window of Action Tunnel (0.6.8) shows DSM in a frame. DSM 7.2 refuses
		// frames from other sites ("Do not allow DSM to be embedded with iFrame", on by
		// default): its X-Frame-Options and CSP frame-ancestors apply to that frame only,
		// and the relay serves just one signed-in browser, so they are taken out here.
		resp.Header.Del("X-Frame-Options")
		if csp := resp.Header.Get("Content-Security-Policy"); csp != "" {
			parts := []string{}
			for _, d := range strings.Split(csp, ";") {
				if !strings.HasPrefix(strings.TrimSpace(strings.ToLower(d)), "frame-ancestors") {
					parts = append(parts, d)
				}
			}
			resp.Header.Set("Content-Security-Policy", strings.Join(parts, ";"))
		}
		return nil
	}
	p.ServeHTTP(w, r)
}

var wuiTransport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Proxy: nil, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 8}

// hostInside: the page was opened by a name or address that does not come in through the
// router (this device, a home-network address, the VPN, a .local or bare name).
func hostInside(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	return privateIP(h) || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || (net.ParseIP(h) == nil && !strings.Contains(h, "."))
}
