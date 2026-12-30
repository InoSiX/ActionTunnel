package main

// ---------- Remote desktop links ----------
//
// A signed-in user makes a link for one Windows PC. Whoever opens it types a one-time password
// and gets that PC's screen, mouse and keyboard over WebRTC until the link runs out (1 hour,
// 24 at most) or is ended. Like Play Together links they live in memory on the shared PC, so a
// restart ends them. The guest has no account: nothing else of Action Tunnel is reachable with
// the link, and on the PC the tray app drops their clicks and keys on Action Tunnel's own
// windows and leaves those windows out of the picture.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	deskDefaultHours = 1.0
	deskMaxHours     = 24.0
	deskMaxLinks     = 10
	deskMaxTries     = 8 // wrong passwords before the link is destroyed
	deskSymbols      = "!@#$%*"
)

type deskLink struct {
	ID, Hash, Label, By string
	URL                 string
	Exp, Created        int64
	Tunnel              bool
	pass                [32]byte // the one-time password, hashed
	tries               int
	// set once the password was used
	sid, name, ip string
	rtc           string // the screen session while connected
	timer         *time.Timer
}

var deskHub = struct {
	sync.Mutex
	links map[string]*deskLink
}{links: map[string]*deskLink{}}

func deskLive(l *deskLink) bool { return l != nil && time.Now().Unix() < l.Exp }

// deskEndLocked forgets a link and disconnects whoever is on it, at once.
func deskEndLocked(l *deskLink, why string) {
	delete(deskHub.links, l.ID)
	if l.timer != nil {
		l.timer.Stop()
	}
	if l.rtc != "" {
		if v, ok := rtcSessions.Load(l.rtc); ok {
			go v.(*rtcSession).close(why)
		}
		l.rtc = ""
	}
}

func deskPruneLocked() {
	for _, l := range deskHub.links {
		if !deskLive(l) {
			deskEndLocked(l, "the link expired")
		}
	}
}

func deskEndAll(why string) {
	deskHub.Lock()
	defer deskHub.Unlock()
	for _, l := range deskHub.links {
		deskEndLocked(l, why)
	}
}

// deskStopped: "Stop screen sharing" on the PC ends the link its guest came in by.
func deskStopped(session string) {
	deskHub.Lock()
	defer deskHub.Unlock()
	for _, l := range deskHub.links {
		if l.rtc == session {
			deskEndLocked(l, "the link was ended at the PC")
		}
	}
}

// deskWatch ends the links when this device is locked down, and catches expiry after a sleep
// (the timers count running time only).
func (a *App) deskWatch() {
	for {
		time.Sleep(2 * time.Second)
		if a.locked() {
			deskEndAll("this PC was locked down")
			continue
		}
		deskHub.Lock()
		deskPruneLocked()
		deskHub.Unlock()
	}
}

func deskRandInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err) // no randomness: never hand out a guessable password
	}
	return int(v.Int64())
}

// deskPassword: 10 digits and 2 symbols in any order, shown as three groups of four.
func deskPassword() string {
	b := make([]byte, 0, 12)
	for i := 0; i < 10; i++ {
		b = append(b, byte('0'+deskRandInt(10)))
	}
	for i := 0; i < 2; i++ {
		b = append(b, deskSymbols[deskRandInt(len(deskSymbols))])
	}
	for i := len(b) - 1; i > 0; i-- {
		j := deskRandInt(i + 1)
		b[i], b[j] = b[j], b[i]
	}
	return string(b[:4]) + " " + string(b[4:8]) + " " + string(b[8:])
}

// deskPassHash ignores the spaces and dashes a person types between the groups.
func deskPassHash(p string) [32]byte {
	p = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, p)
	return sha256.Sum256([]byte(p))
}

func deskMayEnd(l *deskLink, c *Ctx) bool {
	return l.By == c.Name || c.U.Master || c.U.can("users.manage", "*")
}

// /api/desk (signed in, asked of the PC to be shared): GET the links, POST makes one,
// DELETE ?link= ends one.
func (a *App) hDesk(w http.ResponseWriter, r *http.Request, c *Ctx) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodPost:
		a.deskCreate(w, r, c)
		return
	case http.MethodDelete:
		deskHub.Lock()
		l := deskHub.links[r.URL.Query().Get("link")]
		if l == nil || !deskMayEnd(l, c) {
			deskHub.Unlock()
			fail(w, 404, "no such link (or you may not end it)")
			return
		}
		deskEndLocked(l, "the link was ended")
		deskHub.Unlock()
		a.auditLog(c, "remote desktop link", "ended", true)
		okJSON(w)
		return
	}
	base, _ := a.guestBase()
	deskHub.Lock()
	deskPruneLocked()
	links := []map[string]any{}
	for _, l := range deskHub.links {
		if !deskMayEnd(l, c) {
			continue
		}
		_, on := rtcSessions.Load(l.rtc)
		links = append(links, map[string]any{"id": l.ID, "url": l.URL, "label": l.Label, "by": l.By, "exp": l.Exp,
			"created": l.Created, "tunnel": l.Tunnel, "used": l.sid != "", "guest": l.name, "connected": on && l.rtc != ""})
	}
	deskHub.Unlock()
	sort.Slice(links, func(i, j int) bool { return links[i]["created"].(int64) > links[j]["created"].(int64) })
	writeJSON(w, 200, map[string]any{"links": links, "base": base, "ok": rtcOS, "desktop": a.helper.connected()})
}

func (a *App) deskCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.can("guests.invite", "*") {
		fail(w, 403, "your account may not invite guests")
		return
	}
	var in struct {
		Label  string
		Hours  float64
		Tunnel bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !rtcOS {
		fail(w, 400, "remote desktop links are for Windows PCs")
		return
	}
	if in.Hours == 0 {
		in.Hours = deskDefaultHours
	}
	if !(in.Hours > 0 && in.Hours <= deskMaxHours) {
		fail(w, 400, "a link lasts up to 24 hours")
		return
	}
	base, _ := a.guestBase()
	warn, viaTun := "", false
	if in.Tunnel {
		if u, err := a.ensureGuestTunnel("desk", dropTunnelCloudflare); err == nil {
			base, viaTun = u, true
		} else {
			warn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
		}
	}
	a.mu.Lock()
	node, name := a.node.NodeID, a.node.Name
	a.mu.Unlock()
	tok, pass := randHex(24), deskPassword()
	sum := sha256.Sum256([]byte(tok))
	ttl := time.Duration(in.Hours * float64(time.Hour))
	l := &deskLink{ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label), By: c.Name,
		Exp: time.Now().Add(ttl).Unix(), Created: time.Now().Unix(), Tunnel: viaTun, pass: deskPassHash(pass)}
	if rl := []rune(l.Label); len(rl) > 60 {
		l.Label = string(rl[:60])
	}
	if l.Label == "" {
		l.Label = name
	}
	if base != "" {
		l.URL = base + "/guest/desk?n=" + node + "#" + tok
	}
	deskHub.Lock()
	deskPruneLocked()
	if len(deskHub.links) >= deskMaxLinks {
		deskHub.Unlock()
		fail(w, 400, "this PC already has 10 remote desktop links: end some first")
		return
	}
	deskHub.links[l.ID] = l
	l.timer = time.AfterFunc(ttl, func() {
		deskHub.Lock()
		defer deskHub.Unlock()
		if deskHub.links[l.ID] == l {
			deskEndLocked(l, "the link expired")
		}
	})
	deskHub.Unlock()
	a.auditLog(c, "remote desktop link", "made one for "+ttl.Round(time.Minute).String(), true)
	logf("remote desktop link: %s made link %s until %s", c.Name, l.ID, time.Unix(l.Exp, 0).Format(time.RFC3339))
	switch {
	case base == "":
		warn += "This cluster has no internet address yet, so open the link on the home network."
	case viaTun:
		warn += "This link goes through a free zero-account tunnel. Its address changes if this PC restarts."
	}
	writeJSON(w, 200, map[string]any{"id": l.ID, "url": l.URL, "token": tok, "password": pass, "exp": l.Exp,
		"tunnel": viaTun, "warn": strings.TrimSpace(warn)})
}

// GET /guest/desk: the page a remote desktop link opens (no sign-in).
func (a *App) hDeskGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/desk-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

// /api/guest/desk/{op}?n=<PC> (no sign-in): answered by the PC that is shared.
func (a *App) hGuestDesk(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	target := r.URL.Query().Get("n")
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if target != "" && target != self {
		a.wgForward(w, r, target, "/api/peer/dguest/"+r.PathValue("op"), clientIP(r))
		return
	}
	a.deskServe(w, r, r.PathValue("op"), clientIP(r))
}

// /api/peer/dguest/{op}: the same, passed on by the device the guest reached.
func (a *App) hPeerDeskGuest(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-AT-Client")
	if net.ParseIP(ip) == nil {
		ip = clientIP(r)
	}
	a.deskServe(w, r, r.PathValue("op"), ip)
}

const deskGone = "This link has expired or was ended."

func (a *App) deskServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST")
		return
	}
	var in struct {
		Token, Password, Name, SID, SDP string
		Direct                          bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(in.Token)))
	h := hex.EncodeToString(sum[:])
	a.mu.Lock()
	host := a.node.Name
	a.mu.Unlock()
	deskHub.Lock()
	deskPruneLocked()
	var l *deskLink
	for _, x := range deskHub.links {
		if x.Hash == h {
			l = x
		}
	}
	if l == nil {
		deskHub.Unlock()
		fail(w, 410, deskGone)
		return
	}
	// mine: the browser that typed the password
	mine := l.sid != "" && subtle.ConstantTimeCompare([]byte(l.sid), []byte(in.SID)) == 1
	switch op {
	case "info":
		res := map[string]any{"host": host, "exp": l.Exp, "now": time.Now().Unix(), "used": l.sid != "", "mine": mine}
		if mine {
			res["ice"] = a.rtcICE()
		}
		deskHub.Unlock()
		writeJSON(w, 200, res)
	case "login":
		if l.sid != "" {
			deskHub.Unlock()
			fail(w, 409, "This link's password has already been used. Ask for a new link.")
			return
		}
		got := deskPassHash(in.Password)
		if subtle.ConstantTimeCompare(got[:], l.pass[:]) != 1 {
			l.tries++
			left := deskMaxTries - l.tries
			if left <= 0 {
				deskEndLocked(l, "too many wrong passwords")
			}
			deskHub.Unlock()
			logf("remote desktop link: wrong password from %s", ip)
			if left <= 0 {
				fail(w, 410, "Too many wrong passwords: this link has been destroyed.")
				return
			}
			fail(w, 403, "Wrong password.")
			return
		}
		name := guestName(in.Name)
		l.sid, l.name, l.ip, l.pass = randHex(24), name, ip, [32]byte{}
		sid, exp := l.sid, l.Exp
		deskHub.Unlock()
		logf("remote desktop link: %s signed in from %s", name, ip)
		writeJSON(w, 200, map[string]any{"sid": sid, "host": host, "exp": exp, "now": time.Now().Unix(), "ice": a.rtcICE()})
	case "offer":
		if !mine {
			deskHub.Unlock()
			fail(w, 403, "Enter the password first.")
			return
		}
		old, name := l.rtc, l.name
		l.rtc = ""
		deskHub.Unlock()
		if v, ok := rtcSessions.Load(old); ok && old != "" {
			v.(*rtcSession).close("the guest reconnected")
		}
		cur := true
		res, code, msg := a.rtcOpen(rtcOfferIn{GuestDesk: l.ID, Room: l.ID, SDP: in.SDP, FPS: 30, Width: 1920, Quality: 70,
			Codec: "h264", H264Mode: "smooth", Audio: true, Cursor: &cur, Direct: in.Direct}, name, "")
		if code != 0 {
			fail(w, code, msg)
			return
		}
		id := res["id"].(string)
		deskHub.Lock()
		// ended or expired while the answer was made, or a second offer overtook this one
		if deskHub.links[l.ID] == l && deskLive(l) && l.rtc == "" {
			l.rtc = id
			deskHub.Unlock()
			writeJSON(w, 200, res)
			return
		}
		deskHub.Unlock()
		if v, ok := rtcSessions.Load(id); ok {
			v.(*rtcSession).close("the link was ended")
		}
		fail(w, 410, deskGone)
	case "leave":
		if mine && l.rtc != "" {
			if v, ok := rtcSessions.Load(l.rtc); ok {
				go v.(*rtcSession).close("the guest left")
			}
			l.rtc = ""
		}
		deskHub.Unlock()
		okJSON(w)
	default:
		deskHub.Unlock()
		fail(w, 404, "no such call")
	}
}

func deskTunnelNeeded() bool {
	deskHub.Lock()
	defer deskHub.Unlock()
	for _, l := range deskHub.links {
		if l.Tunnel && deskLive(l) {
			return true
		}
	}
	return false
}

// deskInputAllowed: what a guest's page may send to the PC. Everything else (Ctrl+Alt+Del,
// shared clipboard, file drops, controllers) is dropped here.
func deskInputAllowed(data []byte) bool {
	var m struct {
		T string `json:"t"`
	}
	if json.Unmarshal(data, &m) != nil {
		return false
	}
	switch m.T {
	case "m", "d", "u", "w", "k", "kf", "mon", "ping", "clip", "clipget":
		return true
	}
	return false
}
