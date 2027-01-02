package main

// ---------- Voice guest links (0.8.7) ----------
//
// Someone signed in makes a link (a URL, also shown as a QR code) that lets a friend join the
// cluster's voice from a web browser, with no Action Tunnel and no account: they type a name
// and talk. A link lasts a few hours or days (as chosen) and can be ended at any time, which
// also removes the guests it let in. Links live on the Cluster Master (it holds the voice
// server, and the router's port forward reaches it); the other devices pass requests on.
//
// The link is https://<the site's internet name or address>:<outside port>/guest#<token>.
// The token is never sent in a request line (it is after the #): the page sends it inside the
// WebSocket. Only its SHA-256 is kept.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type voiceGuest struct {
	ID        string `json:"id"`
	Hash      string `json:"hash"`
	Label     string `json:"label"`
	Room      uint32 `json:"room"`
	RoomName  string `json:"roomName,omitempty"` // 0.9.5: made again if that channel went
	Exp       int64  `json:"exp"`
	Unlimited bool   `json:"unlimited,omitempty"`
	Claimed   bool   `json:"claimed,omitempty"`
	ClaimedBy string `json:"claimedBy,omitempty"`
	By        string `json:"by"`
	Created   int64  `json:"created"`
	Uses      int    `json:"uses"`
	Tunnel    bool   `json:"tunnel,omitempty"` // 1.0: made through the zero-account tunnel
	// kept (in this file only) so that whoever made a link can copy it again
	Token     string `json:"token,omitempty"`
	TunnelURL string `json:"tunnelUrl,omitempty"`
}

var guestMu sync.Mutex

func (a *App) guestFile() string { return filepath.Join(a.dir, "voice-guests.json") }

// guestsLocked: the links still in force (guestMu held).
func (a *App) guestsLocked() []voiceGuest {
	var l []voiceGuest
	if b, err := os.ReadFile(a.guestFile()); err == nil {
		json.Unmarshal(b, &l)
	}
	now := time.Now().Unix()
	out := l[:0]
	for _, g := range l {
		if g.Unlimited || g.Exp > now {
			out = append(out, g)
		}
	}
	return out
}

func (a *App) guestsSaveLocked(l []voiceGuest) error {
	b, _ := json.Marshal(l)
	tmp := a.guestFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.guestFile())
}

func (a *App) guestLink(id string) *voiceGuest {
	guestMu.Lock()
	defer guestMu.Unlock()
	for _, g := range a.guestsLocked() {
		if g.ID == id {
			return &g
		}
	}
	return nil
}

// guestTicket: what the guest page's bridge sends the voice server as the password.
func guestTicket(key []byte, id string, exp int64) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "vguest|%s|%d", id, exp)
	return "atg:" + id + ":" + strconv.FormatInt(exp, 10) + ":" + hex.EncodeToString(m.Sum(nil))
}

// guestTicketOK checks a guest ticket, and that its link is still in force.
func (a *App) guestTicketOK(t string) (string, bool) {
	p := strings.Split(t, ":")
	if len(p) != 4 || p[0] != "atg" {
		return "", false
	}
	exp, _ := strconv.ParseInt(p[2], 10, 64)
	a.mu.Lock()
	key := a.node.SiteKey
	a.mu.Unlock()
	if !hmac.Equal([]byte(guestTicket(key, p[1], exp)), []byte(t)) || time.Now().Unix() > exp {
		return "", false
	}
	return p[1], a.guestLink(p[1]) != nil
}

// guestName: what a guest typed, made safe and marked as a guest.
func guestName(n string) string {
	// a name that comes round again (a Play Together guest joining its voice) has the mark already
	n = strings.TrimSpace(n)
	for strings.HasSuffix(strings.ToLower(n), "(guest)") {
		n = strings.TrimSpace(n[:len(n)-len("(guest)")])
	}
	n = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return -1
	}, n)
	n = strings.Join(strings.Fields(n), " ")
	if len([]rune(n)) > 32 {
		n = string([]rune(n)[:32])
	}
	if n == "" {
		n = "Guest"
	}
	return n + " (guest)"
}

// guestBase: the address friends on the internet reach the Cluster Master at, and the path of
// the guest page there. 1.0: with the front door on, "https://name/voice" (the router's HTTPS
// port, the trusted certificate, no port number); else "https://name:port/guest".
func (a *App) guestBase() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if fa := a.frontDoorAddrLocked(a.relayHolder()); fa != "" {
		return "https://" + strings.TrimSuffix(fa, ":443"), "/voice"
	}
	return a.guestBaseLocked(), "/guest"
}

func (a *App) guestBaseLocked() string {
	n := decode[NodeRec](a.recGet("node", a.roleHolder("voice")))
	if n == nil {
		return ""
	}
	host := a.ddnsForLocked(n)
	if host == "" {
		host = n.PublicIP
	}
	if host == "" {
		return ""
	}
	return "https://" + net.JoinHostPort(host, strconv.Itoa(n.outsidePort()))
}

// /api/voice/guests: GET lists the links in force, POST {hours,room,label} makes one, DELETE
// ?id= ends one. Any signed-in person may make links; they are passed to the Cluster Master.
func (a *App) hVoiceGuests(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	master := a.roleHolder("voice")
	self := a.node.NodeID
	off := a.settings().MumbleOff
	a.mu.Unlock()
	if off {
		fail(w, 400, "the cluster's voice server is switched off")
		return
	}
	if master != self && master != "" {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		a.proxy(w, r, c, master)
		return
	}
	base, page := a.guestBase()
	switch r.Method {
	case http.MethodPost:
		var in struct {
			Hours          float64 `json:"hours"`
			Unlimited      bool    `json:"unlimited"`
			Room           uint32  `json:"room"`
			Label          string  `json:"label"`
			RoomName       string  `json:"roomName"`
			Tunnel         *bool   `json:"tunnel"`
			TunnelProvider string  `json:"tunnelProvider"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		admin := isAdminCtx(c)
		if in.Unlimited && !admin {
			fail(w, 403, "only admins can create unlimited duration guest links")
			return
		}
		exp := int64(0)
		if !in.Unlimited {
			if in.Hours <= 0 {
				in.Hours = 24
			}
			if in.Hours > 24*7 {
				in.Hours = 24 * 7
			}
			exp = time.Now().Add(time.Duration(in.Hours * float64(time.Hour))).Unix()
		}
		// 1.0: zero-account tunnel — per-link toggle (off by default), or cluster setting if omitted
		tunWarn, viaTun, tunProv := "", false, ""
		tunProv = a.guestTunnelChoice(in.Tunnel, in.TunnelProvider)
		if tunProv != "" {
			if u, err := a.ensureVoiceTunnel(tunProv); err == nil {
				base, page, viaTun = u, "/voice", true
			} else {
				tunWarn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
			}
		}
		tok := randHex(24)
		sum := sha256.Sum256([]byte(tok))
		g := voiceGuest{ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label), Room: in.Room,
			Exp: exp, Unlimited: in.Unlimited, By: c.Name, Created: time.Now().Unix(),
			Tunnel: viaTun, Token: tok}
		if viaTun {
			g.TunnelURL = base + page + "#" + tok
		}
		if len(g.Label) > 60 {
			g.Label = g.Label[:60]
		}
		if n := strings.TrimSpace(in.RoomName); in.Room != 0 && len(n) <= 64 {
			g.RoomName = n
		}
		guestMu.Lock()
		l := a.guestsLocked()
		if len(l) >= 50 {
			guestMu.Unlock()
			fail(w, 400, "there are already 50 guest links: end some first")
			return
		}
		err := a.guestsSaveLocked(append(l, g))
		guestMu.Unlock()
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		expStr := "unlimited"
		if !g.Unlimited {
			expStr = time.Unix(g.Exp, 0).Format(time.RFC3339)
		}
		logf("voice: %s made a guest link (%s, unlimited=%v) until %s", c.Name, g.ID, g.Unlimited, expStr)
		url := ""
		if base != "" {
			url = base + page + "#" + tok
		}
		warn := tunWarn
		if base == "" {
			warn += "This cluster has no internet address yet (no DDNS name or public address), so the link only works at home."
		} else if g.Tunnel {
			warn += "This link goes through a free zero-account tunnel, so no router port is needed. Its address is new whenever the voice server's device restarts: make a new link then."
		}
		writeJSON(w, 200, map[string]any{"id": g.ID, "url": url, "token": tok, "exp": g.Exp, "unlimited": g.Unlimited, "tunnel": g.Tunnel, "warn": strings.TrimSpace(warn)})
	case http.MethodDelete:
		admin := isAdminCtx(c)
		if aid := r.URL.Query().Get("account"); aid != "" {
			if !admin {
				fail(w, 403, "only admins can remove voice guest accounts")
				return
			}
			voiceAccMu.Lock()
			accs := a.voiceAccountsLocked()
			out := accs[:0]
			found := false
			for _, acc := range accs {
				if acc.ID == aid {
					found = true
					continue
				}
				out = append(out, acc)
			}
			saveJSONList(a.voiceAccFile(), out)
			voiceAccMu.Unlock()
			if !found {
				fail(w, 404, "no such voice guest account")
				return
			}
			a.mumbleMu.Lock()
			ms := a.mumbleS
			a.mumbleMu.Unlock()
			if ms != nil {
				ms.endGuests("ga:" + aid)
			}
			a.auditLog(c, "voice.guest", "removed account "+aid, true)
			okJSON(w)
			return
		}
		id := r.URL.Query().Get("id")
		guestMu.Lock()
		l := a.guestsLocked()
		out := l[:0]
		found := false
		for _, g := range l {
			if g.ID == id && (g.By == c.Name || admin) {
				if g.Unlimited && !admin {
					continue
				}
				found = true
				continue
			}
			out = append(out, g)
		}
		a.guestsSaveLocked(out)
		guestMu.Unlock()
		if !found {
			fail(w, 404, "no such guest link (or it is someone else's)")
			return
		}
		a.mumbleMu.Lock()
		ms := a.mumbleS
		a.mumbleMu.Unlock()
		if ms != nil {
			ms.endGuests(id)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		admin := isAdminCtx(c)
		guestMu.Lock()
		l := a.guestsLocked()
		guestMu.Unlock()
		in := map[string]int{}
		a.mumbleMu.Lock()
		if a.mumbleS != nil {
			in = a.mumbleS.guestCount()
		}
		a.mumbleMu.Unlock()
		sort.Slice(l, func(i, j int) bool { return l[i].Created > l[j].Created })
		list := []map[string]any{}
		for _, g := range l {
			if g.Unlimited && !admin {
				continue
			}
			if g.By != c.Name && !admin {
				continue
			}
			m := map[string]any{"id": g.ID, "label": g.Label, "room": g.Room, "exp": g.Exp, "unlimited": g.Unlimited, "claimed": g.Claimed, "claimedBy": g.ClaimedBy, "by": g.By, "created": g.Created, "uses": g.Uses, "here": in[g.ID], "tunnel": g.Tunnel}
			if g.Token != "" && !g.Claimed {
				m["token"], m["url"] = g.Token, g.TunnelURL
				if !g.Tunnel && base != "" {
					m["url"] = base + page + "#" + g.Token
				}
			}
			list = append(list, m)
		}
		rooms := []map[string]any{}
		for i, n := range mumbleRooms {
			rooms = append(rooms, map[string]any{"id": i + 1, "name": n})
		}
		resp := map[string]any{"links": list, "rooms": rooms, "base": base, "page": page, "tunnel": a.voiceTunnelProvider(), "tunnelUrl": voiceTunnelURL(), "isAdmin": admin}
		if admin {
			voiceAccMu.Lock()
			accs := a.voiceAccountsLocked()
			voiceAccMu.Unlock()
			// accounts made before the tunnel mark was kept: ask their link
			viaTun := map[string]bool{}
			for _, g := range l {
				if g.Tunnel {
					viaTun[g.ID] = true
				}
			}
			outAcc := []map[string]any{}
			for _, acc := range accs {
				v := acc.publicView()
				v["back"], v["backTemp"] = a.voiceBack(acc.Tunnel || viaTun[acc.LinkID])
				outAcc = append(outAcc, v)
			}
			resp["accounts"] = outAcc
		}
		writeJSON(w, 200, resp)
	}
}

// guestFails: wrong tokens by address, so the open page cannot be used to guess them.
var guestFails = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func pruneGuestFails() {
	now := time.Now()
	guestFails.Lock()
	for ip, l := range guestFails.m {
		kept := l[:0]
		for _, t := range l {
			if now.Sub(t) < 10*time.Minute {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(guestFails.m, ip)
		} else {
			guestFails.m[ip] = kept
		}
	}
	guestFails.Unlock()
}

// GET /guest: the page a guest link opens (no sign-in).
func (a *App) hGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// 0.9.5: SAMEORIGIN, so a Watch Together guest page can hold it for the room's voice
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	h := w.Header()
	h.Set("Content-Security-Policy", strings.ReplaceAll(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors 'self'"))
	w.Write(b)
}

// guestVoiceElsewhere passes the voice connection on to the device that runs the voice server:
// a Play Together link through a zero-account tunnel serves its page from the PC that shares.
func (a *App) guestVoiceElsewhere(w http.ResponseWriter, r *http.Request) bool {
	a.mu.Lock()
	holder, self := a.roleHolder("voice"), a.node.NodeID
	a.mu.Unlock()
	if holder == "" || holder == self || r.Header.Get("X-AT-Voice-Hop") != "" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" { // the same-page check happens here
		if u, err := url.Parse(o); err != nil || u.Host != r.Host {
			fail(w, 403, "origin not allowed")
			return true
		}
	}
	cl, addr, err := a.peerClient(holder, 0)
	if err != nil {
		fail(w, 502, "the voice server cannot be reached")
		return true
	}
	(&httputil.ReverseProxy{
		Transport: cl.Transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "https", addr, addr
			p.Out.Header.Del("Origin")
			p.Out.Header.Set("X-AT-Voice-Hop", "1")
		},
	}).ServeHTTP(w, r)
	return true
}

// GET /api/guest/voice (WebSocket, no sign-in): the guest page's voice. The first message is
// {"t":"connect","token":…,"user":name}; after that it is the same as /api/mumble.
func (a *App) hGuestVoice(w http.ResponseWriter, r *http.Request) {
	if a.guestVoiceElsewhere(w, r) {
		return
	}
	ip := clientIP(r)
	a.mumbleWS(w, r, func(in mumbleConnect) (server, user, pass, pin string, local bool, err error) {
		guestFails.Lock()
		now := time.Now()
		kept := guestFails.m[ip][:0]
		for _, t := range guestFails.m[ip] {
			if now.Sub(t) < 10*time.Minute {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(guestFails.m, ip)
		} else {
			guestFails.m[ip] = kept
		}
		recent := len(kept)
		guestFails.Unlock()
		if recent >= 10 {
			return "", "", "", "", false, errors.New("too many tries: wait a few minutes")
		}
		if strings.HasPrefix(in.Password, "atw:") {
			// 0.9.5: a Watch Together guest (watch_guest.go): the ticket is checked again by the voice server
			if _, _, err := a.watchVoiceTicketOK(in.Password); err != nil {
				return "", "", "", "", false, err
			}
			a.mu.Lock()
			self := a.roleHolder("voice") == a.node.NodeID
			off := a.settings().MumbleOff
			a.mu.Unlock()
			if off || !self {
				return "", "", "", "", false, errors.New("voice chat is not available here right now")
			}
			return net.JoinHostPort("127.0.0.1", strconv.Itoa(mumblePort)), guestName(in.User), in.Password, a.mumblePins(a.node.Name), true, nil
		}
		if strings.HasPrefix(in.Password, "atga:") {
			// Unlimited voice guest account ticket (scoped to Voice only)
			acc, ok := a.voiceAccountTicketOK(in.Password)
			if !ok {
				return "", "", "", "", false, errors.New("your voice session expired: sign in again")
			}
			a.mu.Lock()
			self := a.roleHolder("voice") == a.node.NodeID
			off := a.settings().MumbleOff
			a.mu.Unlock()
			if off || !self {
				return "", "", "", "", false, errors.New("voice chat is not available here right now")
			}
			return net.JoinHostPort("127.0.0.1", strconv.Itoa(mumblePort)), acc.Username + " (guest)", in.Password, a.mumblePins(a.node.Name), true, nil
		}
		sum := sha256.Sum256([]byte(in.Password))
		h := hex.EncodeToString(sum[:])
		var g *voiceGuest
		guestMu.Lock()
		l := a.guestsLocked()
		for i := range l {
			if hmac.Equal([]byte(l[i].Hash), []byte(h)) && !l[i].Unlimited {
				l[i].Uses++
				g = &l[i]
			}
		}
		if g != nil {
			a.guestsSaveLocked(l)
		}
		guestMu.Unlock()
		if g == nil {
			guestFails.Lock()
			guestFails.m[ip] = append(guestFails.m[ip], time.Now())
			guestFails.Unlock()
			time.Sleep(time.Second)
			return "", "", "", "", false, errors.New("this guest link has ended or is not valid: ask for a new one")
		}
		a.mu.Lock()
		key := a.node.SiteKey
		self := a.roleHolder("voice") == a.node.NodeID
		off := a.settings().MumbleOff
		a.mu.Unlock()
		if off || !self {
			return "", "", "", "", false, errors.New("voice chat is not available here right now")
		}
		logf("voice: guest %q joined by link %s from %s", guestName(in.User), g.ID, ip)
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(mumblePort)), guestName(in.User), guestTicket(key, g.ID, g.Exp), a.mumblePins(a.node.Name), true, nil
	})
}
