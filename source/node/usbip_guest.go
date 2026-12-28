package main

// ---------- USB over IP from a web browser: guest links (after 1.0.2) ----------
//
// Someone signed in makes a link for one Cluster Node (the device the USB device should be
// used on). A friend opens it in a web browser, with no Action Tunnel and no account, types a
// name, and sees what their browser can reach, likely ones first:
//
//   game controllers  the Gamepad API (every browser): the state goes to the node, which makes
//                     a virtual Xbox 360 controller (usbip_vpad.go). Low Lag: an unordered,
//                     never-retransmitted WebRTC data channel, straight to the node where
//                     possible; the WebSocket below when WebRTC cannot connect.
//   other USB devices WebUSB (Chrome and Edge on computers and Android): the page itself is the
//                     USB/IP server for the device (it answers the node's USB requests with
//                     WebUSB transfers), over the WebSocket. Browsers keep drives, security
//                     keys, keyboards and other protected kinds away from web pages, so those
//                     need Action Tunnel on that computer (Tools › USB over IP).
//
// Links live in memory on the Cluster Master (the device the router, the front door and the
// zero-account tunnel lead to), as Watch Together's do; other devices pass guest calls to it.
// The link is <cluster address>/guest/usb#<token>; the token is after the #, so it never reaches
// a request line, and only its SHA-256 is kept. Ending a link disconnects everything it let in.
//
// Between nodes the guest's messages travel as frames ([u16 length][data]) over a peer
// at-tunnel: GET /api/peer/usb/guest on the target node (and /api/peer/uguest/ws on the Cluster
// Master when the guest reached another device).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

type usbLink struct {
	ID, Hash, Label, By, Target string
	Exp, Created                int64
	Uses                        int
	Tunnel                      bool
	AllowUSB                    bool // other USB devices too (WebUSB), not only controllers
}

type usbGuest struct {
	sid, link, name, ip string
	at                  int64
	closers             []io.Closer
}

var usbGuests struct {
	sync.Mutex
	links  map[string]*usbLink
	guests map[string]*usbGuest
}

func (a *App) usbHolder() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := a.relayHolder(); h != "" {
		return h
	}
	return a.node.NodeID
}

// /api/usb/links (signed in): GET lists links, POST {target, hours, label, tunnel,
// tunnelProvider} makes one, DELETE ?id= ends one. Kept on the Cluster Master.
func (a *App) hUsbLinks(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if h := a.usbHolder(); h != a.node.NodeID {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		a.proxy(w, r, c, h)
		return
	}
	all := c.U.Master || c.U.can("users.manage", "*")
	switch r.Method {
	case http.MethodPost:
		var in struct {
			Target, Label, TunnelProvider string
			Hours                         float64
			Tunnel, AllowUSB              bool
		}
		if !readJSON(w, r, &in) {
			return
		}
		a.mu.Lock()
		ok := in.Target != "" && decode[NodeRec](a.recGet("node", in.Target)) != nil && c.U.can("remote.desktop", in.Target)
		a.mu.Unlock()
		if !ok {
			fail(w, 403, "choose a device your account may control (remote.desktop)")
			return
		}
		if in.Hours <= 0 {
			in.Hours = 4
		}
		in.Hours = min(in.Hours, 24*7)
		base, _ := a.guestBase()
		tunWarn, viaTun := "", false
		if in.Tunnel {
			prov := normalizeDropTunnelProvider(in.TunnelProvider)
			if prov == dropTunnelNone || prov == "" {
				prov = dropTunnelCloudflare
			}
			if u, err := a.ensureGuestTunnel("usb", prov); err == nil {
				base, viaTun = u, true
			} else {
				tunWarn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
			}
		}
		tok := randHex(24)
		sum := sha256.Sum256([]byte(tok))
		l := &usbLink{ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label), By: c.Name, Target: in.Target,
			Exp: time.Now().Add(time.Duration(in.Hours * float64(time.Hour))).Unix(), Created: time.Now().Unix(), Tunnel: viaTun, AllowUSB: in.AllowUSB}
		if rr := []rune(l.Label); len(rr) > 60 {
			l.Label = string(rr[:60])
		}
		usbGuests.Lock()
		if usbGuests.links == nil {
			usbGuests.links = map[string]*usbLink{}
		}
		n := 0
		for _, x := range usbGuests.links {
			if x.Exp > time.Now().Unix() {
				n++
			}
		}
		if n >= 50 {
			usbGuests.Unlock()
			fail(w, 400, "50 USB links are already open: end some first")
			return
		}
		usbGuests.links[l.ID] = l
		usbGuests.Unlock()
		a.auditLog(c, "usb over ip", "guest link for "+a.nodeNameOf(in.Target), true)
		u := ""
		if base != "" {
			u = base + "/guest/usb#" + tok
		}
		warn := tunWarn
		if base == "" {
			warn += "This cluster has no internet address yet (no DDNS name or public address), so the link only works at home."
		} else if viaTun {
			warn += "This link goes through a free zero-account tunnel, so no router port is needed. Controllers still try a direct path first; through the tunnel alone they lag more. Its address changes when this device restarts: make a new link then."
		}
		writeJSON(w, 200, map[string]any{"id": l.ID, "url": u, "token": tok, "exp": l.Exp, "tunnel": viaTun, "warn": strings.TrimSpace(warn)})
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		usbGuests.Lock()
		l := usbGuests.links[id]
		if l == nil || (!all && l.By != c.Name) {
			usbGuests.Unlock()
			fail(w, 404, "no such link (or you may not end it)")
			return
		}
		delete(usbGuests.links, id)
		gone := usbDropGuestsLocked(id)
		usbGuests.Unlock()
		a.usbGuestsGone(l.Target, gone)
		a.auditLog(c, "usb over ip", "ended a guest link", true)
		okJSON(w)
	default:
		now := time.Now().Unix()
		out := []map[string]any{}
		usbGuests.Lock()
		for _, l := range usbGuests.links {
			if l.Exp <= now || (!all && l.By != c.Name) {
				continue
			}
			gs := []map[string]any{}
			for _, g := range usbGuests.guests {
				if g.link == l.ID {
					gs = append(gs, map[string]any{"name": g.name, "at": g.at})
				}
			}
			out = append(out, map[string]any{"id": l.ID, "label": l.Label, "by": l.By, "target": l.Target, "targetName": a.nodeNameOf(l.Target),
				"exp": l.Exp, "created": l.Created, "uses": l.Uses, "tunnel": l.Tunnel, "allowUsb": l.AllowUSB, "guests": gs})
		}
		usbGuests.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i]["created"].(int64) > out[j]["created"].(int64) })
		writeJSON(w, 200, map[string]any{"links": out})
	}
}

// usbDropGuestsLocked: the guests a link let in leave (their connections here close).
func usbDropGuestsLocked(link string) []string {
	var gone []string
	for sid, g := range usbGuests.guests {
		if g.link == link {
			for _, c := range g.closers {
				c.Close()
			}
			delete(usbGuests.guests, sid)
			gone = append(gone, sid)
		}
	}
	return gone
}

// usbGuestsGone: the target node lets go of those guests' controllers and devices.
func (a *App) usbGuestsGone(target string, sids []string) {
	if len(sids) == 0 {
		return
	}
	if target == a.node.NodeID {
		for _, s := range sids {
			usbTargetEnd(s)
		}
		return
	}
	b, _ := json.Marshal(map[string]any{"sids": sids})
	go func() {
		if resp, err := a.peerDo(target, "POST", "/api/peer/usb/guestend", strings.NewReader(string(b)), "", 10*time.Second); err == nil {
			resp.Body.Close()
		}
	}()
}

func usbLinkLive(sid string) (*usbGuest, *usbLink) {
	usbGuests.Lock()
	defer usbGuests.Unlock()
	g := usbGuests.guests[sid]
	if g == nil {
		return nil, nil
	}
	l := usbGuests.links[g.link]
	if l == nil || l.Exp <= time.Now().Unix() {
		return nil, nil
	}
	return g, l
}

// GET /guest/usb: the page a USB link opens (no sign-in).
func (a *App) hUsbGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/usb-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	// the page asks for controllers and USB devices itself; nothing else
	w.Header().Set("Permissions-Policy", "usb=(self), gamepad=(self), camera=(), microphone=(), geolocation=()")
	w.Write(b)
}

// /api/guest/usb/{op} (no sign-in): join, rtc, leave, ws. Answered by the Cluster Master.
func (a *App) hGuestUsb(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	op := r.PathValue("op")
	h := a.usbHolder()
	if op == "ws" {
		a.usbGuestWS(w, r, h)
		return
	}
	if h != a.node.NodeID {
		a.wgForward(w, r, h, "/api/peer/uguest/"+op, clientIP(r))
		return
	}
	a.usbGuestServe(w, r, op, clientIP(r))
}

// /api/peer/uguest/{op}: the same, passed on by the device the guest reached.
func (a *App) hPeerUsbGuest(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-AT-Client")
	if net.ParseIP(ip) == nil {
		ip = clientIP(r)
	}
	if r.PathValue("op") == "ws" { // at-tunnel from the device the guest's WebSocket reached
		g, l := usbLinkLive(r.URL.Query().Get("sid"))
		if g == nil {
			fail(w, 404, "this link has ended")
			return
		}
		up, err := a.usbGuestUpstream(g, l, r.URL.Query())
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		conn, rw, err := hijack(w)
		if err != nil {
			up.Close()
			return
		}
		usbGuestTrack(g.sid, conn)
		pipe(conn, rw, up)
		return
	}
	a.usbGuestServe(w, r, r.PathValue("op"), ip)
}

func usbGuestTrack(sid string, c io.Closer) {
	usbGuests.Lock()
	if g := usbGuests.guests[sid]; g != nil {
		g.closers = append(g.closers, c)
	} else {
		c.Close()
	}
	usbGuests.Unlock()
}

func (a *App) usbGuestServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	if r.Method != http.MethodPost {
		fail(w, 405, "POST only")
		return
	}
	switch op {
	case "join":
		var in struct{ Token, Name string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		sum := sha256.Sum256([]byte(strings.TrimSpace(in.Token)))
		h := hex.EncodeToString(sum[:])
		now := time.Now().Unix()
		usbGuests.Lock()
		var l *usbLink
		for _, x := range usbGuests.links {
			if x.Hash == h && x.Exp > now {
				l = x
			}
		}
		if l == nil {
			usbGuests.Unlock()
			fail(w, 404, "this link has ended or is not valid; ask for a new one")
			return
		}
		if usbGuests.guests == nil {
			usbGuests.guests = map[string]*usbGuest{}
		}
		n := 0
		for _, g := range usbGuests.guests {
			if g.link == l.ID {
				n++
			}
		}
		if n >= 8 {
			usbGuests.Unlock()
			fail(w, 429, "eight people are already using this link")
			return
		}
		name := strings.TrimSuffix(guestName(in.Name), " (guest)")
		g := &usbGuest{sid: randHex(16), link: l.ID, name: name, ip: ip, at: now}
		usbGuests.guests[g.sid] = g
		l.Uses++
		target, label, exp, allowUSB := l.Target, l.Label, l.Exp, l.AllowUSB
		usbGuests.Unlock()
		logf("usb: guest %s joined a link for %s from %s", name, a.nodeNameOf(target), ip)
		a.mu.Lock()
		online := a.isOnline(target) || target == a.node.NodeID
		a.mu.Unlock()
		modes := []map[string]any{}
		for _, m := range usbModes {
			modes = append(modes, map[string]any{"id": m.ID, "name": m.Name, "short": m.Short, "long": m.Long})
		}
		writeJSON(w, 200, map[string]any{"sid": g.sid, "name": name, "target": a.nodeNameOf(target), "online": online, "label": label, "exp": exp, "allowUsb": allowUSB,
			"iceServers": a.rtcICE(), "modes": modes})
	case "rtc":
		var in struct{ Sid, SDP string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		g, l := usbLinkLive(in.Sid)
		if g == nil {
			fail(w, 404, "this link has ended")
			return
		}
		b, _ := json.Marshal(map[string]any{"sid": g.sid, "guest": g.name, "sdp": in.SDP})
		if l.Target == a.node.NodeID {
			sdp, err := a.usbRTCAnswer(g.sid, g.name, in.SDP)
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			writeJSON(w, 200, map[string]any{"sdp": sdp})
			return
		}
		resp, err := a.peerDo(l.Target, "POST", "/api/peer/usb/rtc", strings.NewReader(string(b)), "", 20*time.Second)
		if err != nil {
			fail(w, 502, a.nodeNameOf(l.Target)+" did not answer")
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, io.LimitReader(resp.Body, 64<<10))
	case "leave":
		var in struct{ Sid string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		usbGuests.Lock()
		g := usbGuests.guests[in.Sid]
		target := ""
		if g != nil {
			if l := usbGuests.links[g.link]; l != nil {
				target = l.Target
			}
			for _, c := range g.closers {
				c.Close()
			}
			delete(usbGuests.guests, in.Sid)
		}
		usbGuests.Unlock()
		if target != "" {
			a.usbGuestsGone(target, []string{in.Sid})
		}
		okJSON(w)
	default:
		fail(w, 404, "unknown")
	}
}

// usbGuestUpstream: the at-tunnel to the target node for one of a guest's WebSockets.
func (a *App) usbGuestUpstream(g *usbGuest, l *usbLink, in url.Values) (io.ReadWriteCloser, error) {
	kind := in.Get("kind")
	if kind != "pad" && kind != "usb" {
		return nil, errors.New("unknown kind")
	}
	if kind == "usb" && !l.AllowUSB {
		return nil, errors.New("this link is for game controllers only")
	}
	mode := in.Get("mode")
	if !usbModeOK(mode) {
		mode = usbModeLowLag
	}
	q := url.Values{"sid": {g.sid}, "guest": {g.name}, "kind": {kind}, "mode": {mode}, "busid": {in.Get("busid")}, "name": {in.Get("name")}}
	if l.Target == a.node.NodeID {
		mine, theirs := net.Pipe()
		go a.usbTargetGuest(theirs, nil, q)
		return mine, nil
	}
	return a.usbUpgrade(l.Target, "/api/peer/usb/guest", q, mode, "")
}

// usbGuestWS: the guest's WebSocket (binary messages), relayed as frames to the target node.
func (a *App) usbGuestWS(w http.ResponseWriter, r *http.Request, holder string) {
	q := r.URL.Query()
	var up io.ReadWriteCloser
	var err error
	sid := q.Get("sid")
	if holder == a.node.NodeID {
		g, l := usbLinkLive(sid)
		if g == nil {
			fail(w, 404, "this link has ended")
			return
		}
		up, err = a.usbGuestUpstream(g, l, q)
	} else {
		up, err = a.usbUpgrade(holder, "/api/peer/uguest/ws", q, q.Get("mode"), "")
	}
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	websocket.Server{Handshake: func(cfg *websocket.Config, req *http.Request) error {
		if o := req.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != req.Host {
				return errors.New("origin not allowed")
			}
		}
		return nil
	}, Handler: func(ws *websocket.Conn) {
		ws.PayloadType = websocket.BinaryFrame
		ws.MaxPayloadBytes = 1 << 20
		if holder == a.node.NodeID {
			usbGuestTrack(sid, ws)
		}
		f := newFrameConn(up, nil)
		defer f.Close()
		defer ws.Close()
		go func() {
			defer ws.Close()
			for {
				m, err := f.readMsg()
				if err != nil {
					return
				}
				ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if websocket.Message.Send(ws, m) != nil {
					return
				}
			}
		}()
		for {
			if q.Get("kind") == "pad" {
				ws.SetReadDeadline(time.Now().Add(2 * time.Minute)) // the page sends a lag probe every second
			}
			var m []byte
			if err := websocket.Message.Receive(ws, &m); err != nil {
				return
			}
			if f.writeMsg(m) != nil {
				return
			}
		}
	}}.ServeHTTP(w, r)
}

// ---------- on the target node ----------

var usbTargets struct {
	sync.Mutex
	m map[string][]io.Closer // guest session -> what it holds here
}

func usbTargetHold(sid string, c io.Closer) {
	usbTargets.Lock()
	if usbTargets.m == nil {
		usbTargets.m = map[string][]io.Closer{}
	}
	usbTargets.m[sid] = append(usbTargets.m[sid], c)
	usbTargets.Unlock()
}

func usbTargetEnd(sid string) {
	usbTargets.Lock()
	l := usbTargets.m[sid]
	delete(usbTargets.m, sid)
	usbTargets.Unlock()
	for _, c := range l {
		c.Close()
	}
}

type closerFunc func()

func (f closerFunc) Close() error { f(); return nil }

// POST /api/peer/usb/guestend {sids}: those guests' links ended.
func (a *App) hPeerUsbGuestEnd(w http.ResponseWriter, r *http.Request) {
	var in struct{ Sids []string }
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in)
	for _, s := range in.Sids {
		usbTargetEnd(s)
	}
	okJSON(w)
}

// GET /api/peer/usb/guest (at-tunnel, from the Cluster Master): one of a guest's WebSockets.
func (a *App) hPeerUsbGuestStream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("kind") == "usb" {
		if s := usbSupport(); s["canUse"] != true {
			fail(w, 409, fmt.Sprint(s["useWhy"]))
			return
		}
	}
	conn, rw, err := hijack(w)
	if err != nil {
		return
	}
	usbTune(conn, q.Get("mode"))
	a.usbTargetGuest(conn, rw.Reader, q)
}

// padSession: one guest's controllers on this node (by the page's pad index, at most four).
type padSession struct {
	a     *App
	owner string
	send  func([]byte)
	mu    sync.Mutex
	pads  map[byte]*vpad
	dead  bool
	errs  int
}

func (ps *padSession) handle(m []byte) {
	if len(m) >= 8 && len(m) <= 64 && m[0] == 3 { // a lag probe: back as it came
		ps.send(m)
		return
	}
	if len(m) < padWireLen || m[0] != 1 {
		return
	}
	idx := m[1]
	ps.mu.Lock()
	if ps.dead {
		ps.mu.Unlock()
		return
	}
	p := ps.pads[idx]
	if p == nil && len(ps.pads) < 4 && ps.errs < 3 {
		ps.mu.Unlock()
		np, err := ps.a.openPad(ps.owner, fmt.Sprintf("%s · controller %d", ps.owner, idx+1), func(large, small uint8) {
			ps.send([]byte{padRumbleKind, idx, large, small})
		})
		ps.mu.Lock()
		if err != nil {
			ps.errs++
			ps.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"t": "error", "pad": idx, "error": err.Error()})
			ps.send(b) // a JSON object: the page tells it from rumble by its '{'
			return
		}
		if ps.dead || ps.pads[idx] != nil {
			ps.mu.Unlock()
			np.close()
			return
		}
		if ps.pads == nil {
			ps.pads = map[byte]*vpad{}
		}
		ps.pads[idx] = np
		p = np
		b, _ := json.Marshal(map[string]any{"t": "pad", "pad": idx, "num": np.num})
		ps.mu.Unlock()
		ps.send(b)
	} else {
		ps.mu.Unlock()
	}
	if p != nil {
		p.applyWire(m)
	}
}

func (ps *padSession) Close() error {
	ps.mu.Lock()
	ps.dead = true
	l := ps.pads
	ps.pads = nil
	ps.mu.Unlock()
	for _, p := range l {
		p.close()
	}
	return nil
}

// usbTargetGuest serves one guest stream (frames) on this node: controllers or a browser USB device.
func (a *App) usbTargetGuest(rw io.ReadWriteCloser, r io.Reader, q url.Values) {
	f := newFrameConn(rw, r)
	sid, guest := q.Get("sid"), q.Get("guest")
	usbTargetHold(sid, f)
	switch q.Get("kind") {
	case "pad":
		ps := &padSession{a: a, owner: guest + " (guest)", send: func(b []byte) { f.writeMsg(b) }}
		usbTargetHold(sid, ps)
		defer ps.Close()
		defer f.Close()
		for {
			m, err := f.readMsg()
			if err != nil {
				return
			}
			ps.handle(m)
		}
	case "usb":
		mode := q.Get("mode")
		if !usbModeOK(mode) {
			mode = usbModeLossless
		}
		// the page describes the device itself: only kinds a browser could really share get through
		guard := newUsbGuard(&frameStream{f: f}, func(why string) {
			logf("usb: refused guest %s's %q: it presented a %s", guest, q.Get("name"), why)
			b, _ := json.Marshal(map[string]any{"t": "error", "error": "Refused: a web page may not plug in a " + why + ". Share it from the desktop app on that computer instead."})
			f.writeMsg(append([]byte{0xFF}, b...))
		})
		st := newUsbStream(guard, nil)
		detach, err := usbAttachLocal(st, q.Get("busid"), mode)
		if err != nil {
			logf("usb: guest %s's %s could not be used here: %v", guest, q.Get("name"), err)
			b, _ := json.Marshal(map[string]any{"t": "error", "error": err.Error()})
			f.writeMsg(append([]byte{0xFF}, b...)) // 0xFF: a message for the page, not USB/IP
			st.Close()
			return
		}
		s := &usbSess{ID: randHex(6), Role: "guest", BusID: q.Get("busid"), Name: q.Get("name"), Mode: mode,
			PeerName: guest + " (guest, web browser)", By: guest, Since: time.Now().Unix(), st: st, stop: detach}
		usbSessAdd(s)
		usbTargetHold(sid, closerFunc(func() { usbSessEnd(s.ID) }))
	default:
		f.Close()
	}
}

// POST /api/peer/usb/rtc {sid, guest, sdp}: a guest's WebRTC offer for controllers; the answer.
func (a *App) hPeerUsbRTC(w http.ResponseWriter, r *http.Request) {
	var in struct{ Sid, Guest, SDP string }
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	sdp, err := a.usbRTCAnswer(in.Sid, in.Guest, in.SDP)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"sdp": sdp})
}

// usbRTCAnswer: a WebRTC connection whose "pad" channel (unordered, no retransmits) carries
// controller states, and rumble back.
func (a *App) usbRTCAnswer(sid, guest, offer string) (string, error) {
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(5*time.Second, 20*time.Second, time.Second)
	// controller connections share one router port, open while any of them is
	port := rtcUPNPOpen(&se, "Action Tunnel controller", "pads")
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(a.rtcICE())})
	if err != nil {
		port.close()
		return "", err
	}
	var once sync.Once
	var ps *padSession
	end := func() {
		once.Do(func() {
			pc.Close()
			port.close()
			if ps != nil {
				ps.Close()
			}
		})
	}
	usbTargetHold(sid, closerFunc(end))
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "pad" {
			return
		}
		ps = &padSession{a: a, owner: guest + " (guest)", send: func(b []byte) { dc.Send(b) }}
		dc.OnMessage(func(m webrtc.DataChannelMessage) {
			if !m.IsString {
				ps.handle(m.Data)
			}
		})
		dc.OnClose(func() { go end() })
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		rtcTrouble("controller of guest "+guest, pc, port, st)
		switch st {
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			go end()
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		end()
		return "", errors.New("the browser's offer was not understood: " + err.Error())
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		end()
		return "", err
	}
	gather := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		end()
		return "", err
	}
	select {
	case <-gather:
	case <-time.After(4 * time.Second):
	}
	go func() { // never connected: let go
		time.Sleep(30 * time.Second)
		if s := pc.ConnectionState(); s != webrtc.PeerConnectionStateConnected {
			end()
		}
	}()
	return port.advertise(pc.LocalDescription().SDP), nil
}
