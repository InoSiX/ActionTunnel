package main

// ---------- Watch Together guest links (0.9.5) ----------
//
// As voice guest links (voice_guest.go), for a Watch Together room: someone in the room makes a
// link (a URL, also shown as a QR code) that lets a friend watch along from a web browser, with no
// Action Tunnel and no account. The guest types a name and sees the room's picture in step, its
// chat, who is in it, and can talk in the room's voice channel. Guests follow; they never play,
// pause, seek or host.
//
// Links belong to their room and live with it, in memory, on the device that hosts chat (where
// rooms live). A link lasts the hours chosen or until the room closes, whichever comes first. The
// room's host, the link's maker and the master or an administrator can remove a guest or end a
// link (which removes everyone it let in, from the picture, chat and voice).
//
// The link is https://<the cluster's internet name>:<outside port>/guest/watch#<token>. The token
// is after the #, so it never reaches a request line; the page trades it, with the name typed,
// for a session id (POST /api/guest/watch/join), which the other calls carry. Only the token's
// SHA-256 is kept. When the device the guest reaches does not host chat, it passes the calls on
// to the one that does (/api/peer/wguest/*), and that one fetches the picture from the device that
// holds the file (/api/peer/wmedia), read with the host's account, as the host's own player does.

import (
	"bytes"
	"crypto/hmac"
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
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type watchLink struct {
	ID, Hash, Label, By string
	Token, TunnelURL    string // so that the link can be copied again (in memory only)
	Exp, Created        int64
	Uses                int
	Tunnel              bool
	TunnelProvider      string
}

type watchGuest struct {
	sid, link, nick, name, devId string
	notes                        int // lines it has put in the log
}

// watchGuestGone (set by the App): a guest left their room (removed, link ended, room closed or
// gone quiet), so their voice ends too. Called outside watchHub's lock.
var watchGuestGone = func(sid string) {}

// watchHasPeopleLocked: someone signed in is still in the room (guests alone do not keep it open).
func watchHasPeopleLocked(r *watchRoom) bool {
	for _, m := range r.members {
		if m.guest == "" {
			return true
		}
	}
	return false
}

// watchCloseLocked: the room closes; its guests are let go.
func watchCloseLocked(r *watchRoom) {
	for sid := range r.guests {
		go watchGuestGone(sid)
	}
	r.guests = nil
	delete(watchHub.rooms, r.ID)
}

// watchGuestNick: "Sam@guest" (as user@device), unique in the room and its chat channel.
func watchGuestNick(r *watchRoom, name string, taken func(string) bool) string {
	s := strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '-' || c == '_' || c == '.' {
			return c
		}
		if c == ' ' {
			return '_'
		}
		return -1
	}, name)
	s = strings.Trim(s, "_.")
	if r := []rune(s); len(r) > 24 {
		s = string(r[:24])
	}
	if s == "" {
		s = "Guest"
	}
	n := s + "@guest"
	for i := 2; r.members[n] != nil || taken(n); i++ {
		n = s + "-" + itoa(i) + "@guest"
	}
	return n
}

func watchLinkLive(l *watchLink) bool { return l != nil && l.Exp > time.Now().Unix() }

// watchMayManage: the room's host, the link's maker, the master or an administrator.
func watchMayManage(c *Ctx, nick string, r *watchRoom, l *watchLink) bool {
	return nick == r.Host || (l != nil && l.By == c.Name) || c.U.Master || c.U.can("users.manage", "*")
}

// watchRemoveGuestLocked: a guest leaves the room, its chat and voice, and cannot come back by name.
func watchRemoveGuestLocked(a *App, r *watchRoom, sid, why string) {
	g := r.guests[sid]
	if g == nil {
		return
	}
	if r.banned == nil {
		r.banned = map[string]bool{}
	}
	r.banned[g.nick] = true
	if why == "removed" {
		wgMarkRemoved(sid)
	}
	watchLeaveLocked(r, g.nick) // also lets go of the guest's session and voice
	h := a.chat()
	h.mu.Lock()
	if m := h.members[r.Chan]; m != nil && m[g.nick] != nil {
		delete(m, g.nick)
		h.addLocked(chatMsg{Chan: r.Chan, Nick: g.nick, Kind: "part", Text: why})
	}
	h.dropEmptyLocked()
	h.mu.Unlock()
	watchWakeLocked(r)
}

// /api/watch/guests (signed in, on the device that hosts chat): GET ?id=room lists the room's
// links and guests; POST {id, device, hours, label} makes a link; DELETE ?id=&link= ends a link,
// ?id=&guest= removes one guest.
func (a *App) hWatchGuests(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	base, _ := a.guestBase() // 1.0: the front door's address (no port) when it is on
	if r.Method == http.MethodPost {
		var in struct {
			ID, Device, Label string
			Hours             float64
			Tunnel            *bool
			TunnelProvider    string
		}
		if !readJSON(w, r, &in) {
			return
		}
		nick := a.chatNick(c, in.Device)
		if in.Hours <= 0 {
			in.Hours = 24
		}
		in.Hours = min(in.Hours, 24*7)
		tunWarn, viaTun, tunProv := "", false, ""
		if tunProv = a.guestTunnelChoice(in.Tunnel, in.TunnelProvider); tunProv != "" {
			if u, err := a.ensureGuestTunnel("watch", tunProv); err == nil {
				base, viaTun = u, true
			} else {
				tunWarn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
			}
		}
		tok := randHex(24)
		sum := sha256.Sum256([]byte(tok))
		l := &watchLink{ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label), By: c.Name,
			Exp: time.Now().Add(time.Duration(in.Hours * float64(time.Hour))).Unix(), Created: time.Now().Unix(),
			Tunnel: viaTun, TunnelProvider: tunProv, Token: tok}
		if viaTun {
			l.TunnelURL = base + "/guest/watch#" + tok
		}
		if r := []rune(l.Label); len(r) > 60 {
			l.Label = string(r[:60])
		}
		watchHub.Lock()
		rm := watchHub.rooms[in.ID]
		switch {
		case rm == nil:
			watchHub.Unlock()
			fail(w, 404, "this room has closed")
			return
		case rm.members[nick] == nil || rm.members[nick].guest != "":
			watchHub.Unlock()
			fail(w, 403, "only people in the room can invite guests to it")
			return
		case len(rm.links) >= 20:
			watchHub.Unlock()
			fail(w, 400, "this room already has 20 guest links: end some first")
			return
		}
		if rm.links == nil {
			rm.links = map[string]*watchLink{}
		}
		rm.links[l.ID] = l
		ch := rm.Chan
		watchHub.Unlock()
		logf("watch: %s made a guest link (%s) for %s until %s", c.Name, l.ID, ch, time.Unix(l.Exp, 0).Format(time.RFC3339))
		a.auditLog(c, "watch together", "guest link for "+ch, true)
		u := ""
		if base != "" {
			u = base + "/guest/watch#" + tok
		}
		warn := tunWarn
		if base == "" {
			warn += "This cluster has no internet address yet (no DDNS name or public address), so the link only works at home."
		} else if viaTun {
			warn += "This link goes through a free zero-account tunnel, so no router port is needed. Its address changes when this device restarts: make a new link then."
		}
		writeJSON(w, 200, map[string]any{"id": l.ID, "url": u, "token": tok, "exp": l.Exp, "tunnel": viaTun,
			"warn": strings.TrimSpace(warn)})
		return
	}
	nick := a.chatNick(c, q.Get("device"))
	if r.Method == http.MethodGet && q.Get("all") == "1" { // every room's links this person may manage
		all := []map[string]any{}
		now := time.Now().Unix()
		watchHub.Lock()
		for _, rm := range watchHub.rooms {
			for _, l := range rm.links {
				if l.Exp > now && watchMayManage(c, nick, rm, l) {
					m := watchLinkView(l, base)
					m["room"] = rm.Chan
					all = append(all, m)
				}
			}
		}
		watchHub.Unlock()
		sort.Slice(all, func(i, j int) bool { return all[i]["created"].(int64) > all[j]["created"].(int64) })
		writeJSON(w, 200, map[string]any{"links": all})
		return
	}
	watchHub.Lock()
	rm := watchHub.rooms[q.Get("id")]
	if rm == nil {
		watchHub.Unlock()
		fail(w, 404, "this room has closed")
		return
	}
	if r.Method == http.MethodDelete {
		var gone []string
		if lid := q.Get("link"); lid != "" {
			l := rm.links[lid]
			if l == nil || !watchMayManage(c, nick, rm, l) {
				watchHub.Unlock()
				fail(w, 404, "no such guest link (or you may not end it)")
				return
			}
			delete(rm.links, lid)
			for sid, g := range rm.guests {
				if g.link == lid {
					gone = append(gone, sid)
				}
			}
		} else {
			g := rm.guests[q.Get("guest")]
			if g == nil || !watchMayManage(c, nick, rm, rm.links[g.link]) {
				watchHub.Unlock()
				fail(w, 404, "that guest is not in the room (or you may not remove them)")
				return
			}
			gone = append(gone, g.sid)
		}
		for _, sid := range gone {
			watchRemoveGuestLocked(a, rm, sid, "removed")
		}
		ch := rm.Chan
		watchHub.Unlock()
		a.auditLog(c, "watch together", fmt.Sprintf("removed %d guest(s) from %s", len(gone), ch), true)
		okJSON(w)
		return
	}
	all := nick == rm.Host || c.U.Master || c.U.can("users.manage", "*")
	links := []map[string]any{}
	now := time.Now().Unix()
	for _, l := range rm.links {
		if l.Exp <= now || (!all && l.By != c.Name) {
			continue
		}
		gs := []map[string]any{}
		for _, g := range rm.guests {
			if g.link == l.ID {
				gs = append(gs, map[string]any{"sid": g.sid, "nick": g.nick, "name": g.name})
			}
		}
		m := watchLinkView(l, base)
		m["guests"] = gs
		links = append(links, m)
	}
	watchHub.Unlock()
	sort.Slice(links, func(i, j int) bool { return links[i]["created"].(int64) > links[j]["created"].(int64) })
	writeJSON(w, 200, map[string]any{"links": links, "base": base, "tunnel": a.voiceTunnelProvider()})
}

// watchLinkView: a link as listed to those who may manage it, with its address.
func watchLinkView(l *watchLink, base string) map[string]any {
	url := l.TunnelURL
	if !l.Tunnel && base != "" {
		url = base + "/guest/watch#" + l.Token
	}
	return map[string]any{"id": l.ID, "label": l.Label, "exp": l.Exp, "by": l.By, "created": l.Created, "uses": l.Uses, "tunnel": l.Tunnel, "url": url, "token": l.Token}
}

// GET /guest/watch: the page a Watch Together guest link opens (no sign-in).
func (a *App) hWatchGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/watch-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

// /api/guest/watch/{op} (no sign-in): the guest page's calls, answered by the device that hosts
// chat (passed on to it when this one does not).
func (a *App) hGuestWatch(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	a.mu.Lock()
	holder, self := a.roleHolder("chat"), a.node.NodeID
	a.mu.Unlock()
	op := r.PathValue("op")
	if holder != "" && holder != self {
		a.wgForward(w, r, holder, "/api/peer/wguest/"+op, clientIP(r))
		return
	}
	a.wgServe(w, r, op, clientIP(r))
}

// /api/peer/wguest/{op}: the same, passed on by the device the guest reached.
func (a *App) hPeerWatchGuest(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-AT-Client")
	if net.ParseIP(ip) == nil {
		ip = clientIP(r)
	}
	a.wgServe(w, r, r.PathValue("op"), ip)
}

// wgForward passes a guest call to another device of the cluster and its answer back (streamed:
// the picture comes this way too).
func (a *App) wgForward(w http.ResponseWriter, r *http.Request, target, path, ip string) {
	cl, addr, err := a.peerClient(target, 0)
	if err != nil {
		fail(w, 502, "the device that hosts the room cannot be reached")
		return
	}
	u := "https://" + addr + path
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Method == http.MethodPost {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10)) // a Play Together offer (SDP) can pass 16 KB
		if err != nil {
			fail(w, 400, "bad request")
			return
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, u, body)
	if err != nil {
		fail(w, 502, "cannot pass the request on")
		return
	}
	for _, h := range []string{"Content-Type", "Range", "If-Range", "X-AT-Guest", "User-Agent"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	a.signPeer(req)
	req.Header.Set("X-AT-Client", ip)
	resp, err := cl.Do(req)
	if err != nil {
		if r.Context().Err() == nil {
			fail(w, 502, "the device that hosts the room did not answer")
		}
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Content-Disposition", "Cache-Control", "Last-Modified", "Content-Security-Policy", "X-Content-Type-Options"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.CopyBuffer(w, resp.Body, make([]byte, 256<<10))
}

var wgReplaced = struct {
	sync.Mutex
	m map[string]int64
}{m: map[string]int64{}}

func wgMarkReplaced(sid string) {
	now := time.Now().Unix()
	wgReplaced.Lock()
	for k, t := range wgReplaced.m {
		if now-t > 3600 {
			delete(wgReplaced.m, k)
		}
	}
	wgReplaced.m[sid] = now
	wgReplaced.Unlock()
}

// sessions the host removed: their page says so and does not join again by itself
var wgRemoved sync.Map // session id -> unix time

func wgMarkRemoved(sid string) {
	now := time.Now().Unix()
	wgRemoved.Range(func(k, t any) bool {
		if now-t.(int64) > 3600 {
			wgRemoved.Delete(k)
		}
		return true
	})
	wgRemoved.Store(sid, now)
}

const wgRemovedMsg = "The host removed you from this room."

func wgWasReplaced(sid string) bool {
	wgReplaced.Lock()
	_, ok := wgReplaced.m[sid]
	wgReplaced.Unlock()
	return ok
}

// wgSession: the guest's room and session, from the id the page carries (watchHub held on success).
func (a *App) wgSession(r *http.Request) (*watchRoom, *watchGuest, int, string, string) {
	sid := r.Header.Get("X-AT-Guest")
	if sid == "" {
		sid = r.URL.Query().Get("sid")
	}
	watchHub.Lock()
	watchPruneLocked()
	if sid != "" {
		for _, rm := range watchHub.rooms {
			if g := rm.guests[sid]; g != nil {
				if !watchLinkLive(rm.links[g.link]) {
					watchRemoveGuestLocked(a, rm, sid, "the guest link ended")
					watchHub.Unlock()
					return nil, nil, 410, "This guest link has ended.", "ended"
				}
				return rm, g, 0, "", ""
			}
		}
	}
	watchHub.Unlock()
	if _, ok := wgRemoved.Load(sid); ok {
		return nil, nil, 410, wgRemovedMsg, "removed"
	}
	if sid != "" && wgWasReplaced(sid) {
		return nil, nil, 410, "You opened this room in another tab or window on this device.", "replaced"
	}
	return nil, nil, 410, "You are no longer in the room: it closed, its guest link ended, or you were removed.", "gone"
}

func (a *App) wgServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	switch op {
	case "join":
		if r.Method != http.MethodPost {
			fail(w, 405, "use POST")
			return
		}
		a.wgJoin(w, r, ip)
		return
	case "room", "leave", "chat", "media", "voice", "note":
	default:
		fail(w, 404, "not found")
		return
	}
	rm, g, code, msg, reason := a.wgSession(r)
	if rm == nil {
		resp := map[string]any{"error": msg}
		if reason == "ended" || reason == "replaced" {
			resp["ended"] = true
		}
		if reason == "replaced" {
			resp["replaced"] = true
		}
		if reason == "removed" {
			resp["ended"], resp["removed"] = true, true
		}
		writeJSON(w, code, resp)
		return
	}
	if m := rm.members[g.nick]; m != nil {
		m.seen = time.Now()
	}
	switch op {
	case "leave":
		watchRemoveGuestLocked(a, rm, g.sid, "left")
		delete(rm.banned, g.nick) // leaving is not being removed
		watchHub.Unlock()
		okJSON(w)
	case "voice":
		vc := rm.Voice
		watchHub.Unlock()
		a.mu.Lock()
		key := a.node.SiteKey
		off := a.settings().MumbleOff
		a.mu.Unlock()
		if off {
			fail(w, 400, "voice chat is switched off in this cluster")
			return
		}
		writeJSON(w, 200, map[string]any{"ticket": watchVoiceTicket(key, g.sid, vc, time.Now().Add(12*time.Hour).Unix()), "name": g.name, "chan": vc})
	case "note":
		// what the guest's page saw go wrong, for the log: a friend's phone cannot be looked at
		g.notes++
		n, nick := g.notes, g.nick
		watchHub.Unlock()
		var in struct{ Text string }
		if r.Method != http.MethodPost || n > 40 || json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		if t := []rune(in.Text); len(t) > 300 {
			in.Text = string(t[:300])
		}
		logf("watch: guest %s (%s) reports %q [%q]", nick, ip, in.Text, r.UserAgent())
		okJSON(w)
	case "room":
		a.wgRoom(w, r, rm, g)
	case "chat":
		a.wgChat(w, r, rm, g)
	case "media":
		loc, host := rm.Loc, rm.HostUser
		watchHub.Unlock()
		if loc == "" {
			fail(w, 404, "nothing is playing yet")
			return
		}
		a.wgMedia(w, r, loc, host)
	}
}

// wgJoin: the link's token and a name give a session in the room.
// If the same device (devId) already has an active session in this room, it is replaced cleanly.
func (a *App) wgJoin(w http.ResponseWriter, r *http.Request, ip string) {
	var in struct{ Token, Name, DevID string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	devId := cleanDevID(in.DevID)
	pruneGuestFails()
	guestFails.Lock()
	recent := len(guestFails.m[ip])
	guestFails.Unlock()
	if recent >= 10 {
		fail(w, 429, "too many tries: wait a few minutes")
		return
	}
	sum := sha256.Sum256([]byte(in.Token))
	h := hex.EncodeToString(sum[:])
	name := strings.TrimSuffix(guestName(in.Name), " (guest)")
	hub := a.chat()
	watchHub.Lock()
	watchPruneLocked()
	var rm *watchRoom
	var l *watchLink
	for _, x := range watchHub.rooms {
		for _, y := range x.links {
			if hmac.Equal([]byte(y.Hash), []byte(h)) && watchLinkLive(y) {
				rm, l = x, y
			}
		}
	}
	if rm == nil {
		watchHub.Unlock()
		guestFails.Lock()
		guestFails.m[ip] = append(guestFails.m[ip], time.Now())
		guestFails.Unlock()
		time.Sleep(time.Second)
		fail(w, 403, "This guest link has ended, or its room has closed. Ask for a new one.")
		return
	}
	hub.mu.Lock()
	// Evict any existing guest session from the exact same device in this room (no duplicate appearance!)
	if devId != "" {
		var dup []string
		for sid, og := range rm.guests {
			if og.devId == devId {
				dup = append(dup, sid)
			}
		}
		for _, oldSid := range dup {
			og := rm.guests[oldSid]
			if og == nil {
				continue
			}
			wgMarkReplaced(oldSid)
			watchLeaveLocked(rm, og.nick)
			if m := hub.members[rm.Chan]; m != nil {
				delete(m, og.nick)
			}
		}
	}
	nick := watchGuestNick(rm, name, func(n string) bool { return hub.members[rm.Chan][n] != nil || rm.banned[n] })
	g := &watchGuest{sid: randHex(16), link: l.ID, nick: nick, name: name, devId: devId}
	if rm.guests == nil {
		rm.guests = map[string]*watchGuest{}
	}
	rm.guests[g.sid] = g
	l.Uses++
	rm.joinLocked(nick, "")
	rm.members[nick].guest = g.sid
	watchWakeLocked(rm)
	hub.joinLocked(rm.Chan, nick, "", nil)
	hub.mu.Unlock()
	v := rm.view(nick)
	watchHub.Unlock()
	logf("watch: guest %q joined %s by link %s from %s", name, rm.Chan, l.ID, ip)
	writeJSON(w, 200, map[string]any{"sid": g.sid, "nick": nick, "name": name, "room": v})
}

// wgRoom: the room, as GET /api/watch/room (waits up to 20 s for a change after ver).
func (a *App) wgRoom(w http.ResponseWriter, r *http.Request, rm *watchRoom, g *watchGuest) {
	q := r.URL.Query()
	ver, _ := strconv.ParseInt(q.Get("ver"), 10, 64)
	same := rm.Ver == ver
	wake := watchHub.wake
	id := rm.ID
	watchHub.Unlock()
	if q.Get("wait") == "1" && same {
		select {
		case <-wake:
		case <-time.After(20 * time.Second):
		case <-r.Context().Done():
			return
		}
	}
	watchHub.Lock()
	defer watchHub.Unlock()
	rm = watchHub.rooms[id]
	if _, ok := wgRemoved.Load(g.sid); ok {
		writeJSON(w, 410, map[string]any{"error": wgRemovedMsg, "ended": true, "removed": true})
		return
	}
	if rm == nil || rm.guests[g.sid] == nil {
		fail(w, 410, "You are no longer in the room: it closed, its guest link ended, or you were removed.")
		return
	}
	if m := rm.members[g.nick]; m != nil {
		m.seen = time.Now()
		if ms, err := strconv.ParseInt(q.Get("seek"), 10, 64); err == nil && ms >= 0 {
			m.seekMs = min(ms, 10000)
		}
	}
	writeJSON(w, 200, rm.view(g.nick))
}

// wgChat: GET ?since=&wait=1 the room channel's lines; POST {text} a line (or "/me …").
func (a *App) wgChat(w http.ResponseWriter, r *http.Request, rm *watchRoom, g *watchGuest) {
	ch := rm.Chan
	watchHub.Unlock()
	h := a.chat()
	if r.Method == http.MethodPost {
		var in struct{ Text string }
		if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in) != nil {
			fail(w, 400, "bad request")
			return
		}
		t := strings.TrimSpace(strings.ReplaceAll(in.Text, "\r", ""))
		kind := "msg"
		if rest, ok := strings.CutPrefix(t, "/me "); ok {
			kind, t = "action", stripCRLF(rest)
		}
		if t == "" || len(t) > 2000 {
			fail(w, 400, "type a message (2000 characters at most)")
			return
		}
		h.mu.Lock()
		h.joinLocked(ch, g.nick, "", nil)
		m := h.addLocked(chatMsg{Chan: ch, Nick: g.nick, Kind: kind, Text: t})
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "seq": m.Seq})
		return
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	h.mu.Lock()
	h.joinLocked(ch, g.nick, "", nil)
	wake, newer := h.wake, h.seq > since
	h.mu.Unlock()
	if r.URL.Query().Get("wait") == "1" && since > 0 && !newer {
		select {
		case <-wake:
		case <-time.After(25 * time.Second):
		case <-r.Context().Done():
			return
		}
	}
	h.mu.Lock()
	out := []chatMsg{}
	for _, m := range h.msgs {
		if m.Seq > since && m.Chan == ch && m.Kind != "file" {
			out = append(out, m)
		}
	}
	if len(out) > 200 {
		out = out[len(out)-200:]
	}
	seq := h.seq
	h.mu.Unlock()
	writeJSON(w, 200, map[string]any{"seq": seq, "msgs": out, "me": g.nick})
}

// wgMedia: what the room plays, read with the host's account (as the host's own player reads it),
// from this device or the one that holds it.
func (a *App) wgMedia(w http.ResponseWriter, r *http.Request, loc, host string) {
	l, err := parseLoc(loc)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	self := a.node.NodeID
	target := ""
	if l.Kind == "n" && l.ID != self {
		target = l.ID
	} else if l.Kind == "s" {
		if s := decode[StorageRec](a.recGet("storage", l.ID)); s != nil {
			if v := a.storageViaLocked(s); v != "" && v != self && a.isOnline(v) {
				target = v
			}
		}
	}
	a.mu.Unlock()
	q := url.Values{"loc": {loc}, "user": {host}}
	wgPlayArgs(r.URL.Query(), q)
	if target != "" {
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = q.Encode()
		a.wgForward(w, r2, target, "/api/peer/wmedia", clientIP(r))
		return
	}
	a.wgMediaLocal(w, r, loc, host)
}

// GET /api/peer/wmedia?loc=&user=: a Watch Together room's file, for its guests, read with the
// host's account (passed on by the device that hosts the room, which checked the guest).
func (a *App) hPeerWatchMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.wgMediaLocal(w, r, q.Get("loc"), q.Get("user"))
}

func (a *App) wgMediaLocal(w http.ResponseWriter, r *http.Request, loc, user string) {
	if !watchMedia.MatchString(loc) {
		fail(w, 400, "not a video or music file")
		return
	}
	a.mu.Lock()
	u := a.userRec(strings.ToLower(user))
	a.mu.Unlock()
	if u == nil {
		fail(w, 403, "the room's host has no account here any more")
		return
	}
	r2 := r.Clone(r.Context())
	q := url.Values{"loc": {loc}, "preview": {"1"}}
	wgPlayArgs(r.URL.Query(), q)
	r2.URL.RawQuery = q.Encode()
	// Proxied: read here only, never passed on again
	c := &Ctx{U: u, Name: u.Name, IP: r.Header.Get("X-AT-Client"), Proxied: true}
	if q.Get("play") == "1" {
		// 0.9.5b: the guest's browser could not play the file: ffmpeg on the device that has it
		// turns it into MP4 as it plays (as /api/fs/play does for members), only then
		a.hFsPlay(w, r2, c)
		return
	}
	a.hFsRead(w, r2, c)
}

// wgPlayArgs: the conversion's settings (play=1, probe, t, v, a), passed along unchanged.
func wgPlayArgs(from, to url.Values) {
	if from.Get("play") != "1" {
		return
	}
	to.Set("play", "1")
	for _, k := range []string{"probe", "t", "v", "a", "ac"} {
		if v := from.Get(k); v != "" && len(v) < 32 {
			to.Set(k, v)
		}
	}
}

// ---------- voice ----------

// watchVoiceTicket: lets a guest into the room's voice channel (only), signed with the cluster key
// so the device with the voice server can check it. "atw:<sid>:<exp>:<hex channel>:<mac>".
func watchVoiceTicket(key []byte, sid, ch string, exp int64) string {
	body := sid + ":" + strconv.FormatInt(exp, 10) + ":" + hex.EncodeToString([]byte(ch))
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "wguest|%s", body)
	return "atw:" + body + ":" + hex.EncodeToString(m.Sum(nil))
}

// wgVoiceEnded: guests removed from their room; their tickets no longer let them in (until expiry).
var wgVoiceEnded = struct {
	sync.Mutex
	m map[string]int64
}{m: map[string]int64{}}

// watchVoiceTicketOK gives the guest's session and the room's voice channel.
func (a *App) watchVoiceTicketOK(t string) (sid, ch string, err error) {
	p := strings.Split(t, ":")
	if len(p) != 5 || p[0] != "atw" {
		return "", "", errors.New("not a room ticket")
	}
	exp, _ := strconv.ParseInt(p[2], 10, 64)
	a.mu.Lock()
	key := a.node.SiteKey
	a.mu.Unlock()
	b, herr := hex.DecodeString(p[3])
	if herr != nil || !hmac.Equal([]byte(watchVoiceTicket(key, p[1], string(b), exp)), []byte(t)) || time.Now().Unix() > exp {
		return "", "", errors.New("this guest link has ended")
	}
	wgVoiceEnded.Lock()
	_, ended := wgVoiceEnded.m[p[1]]
	wgVoiceEnded.Unlock()
	if ended {
		return "", "", errors.New("you were removed from the room")
	}
	return p[1], string(b), nil
}

// wgVoiceEnd: a guest left their room; they leave its voice too, wherever the voice server runs.
func (a *App) wgVoiceEnd(sid string) {
	a.mu.Lock()
	holder, self := a.roleHolder("voice"), a.node.NodeID
	a.mu.Unlock()
	if holder != "" && holder != self {
		b, _ := json.Marshal(map[string]string{"sid": sid})
		if resp, err := a.peerDo(holder, "POST", "/api/peer/wguestend", bytes.NewReader(b), "", 8*time.Second); err == nil {
			resp.Body.Close()
		}
		return
	}
	a.wgVoiceEndLocal(sid)
}

func (a *App) wgVoiceEndLocal(sid string) {
	now := time.Now().Unix()
	wgVoiceEnded.Lock()
	for k, t := range wgVoiceEnded.m {
		if now-t > 13*3600 { // tickets last 12 hours
			delete(wgVoiceEnded.m, k)
		}
	}
	wgVoiceEnded.m[sid] = now
	wgVoiceEnded.Unlock()
	a.mumbleMu.Lock()
	ms := a.mumbleS
	a.mumbleMu.Unlock()
	if ms != nil {
		ms.endGuests("w:" + sid)
	}
}

// POST /api/peer/wguestend {sid}
func (a *App) hPeerWatchGuestEnd(w http.ResponseWriter, r *http.Request) {
	var in struct{ Sid string }
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || in.Sid == "" {
		fail(w, 400, "bad request")
		return
	}
	a.wgVoiceEndLocal(in.Sid)
	okJSON(w)
}
