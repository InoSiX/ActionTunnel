package main

// ---------- Play Together (after 1.0.2) ----------
//
// A Windows PC of the cluster shares its screen with friends over the internet and takes their
// game controllers, so they play on it as if they sat next to it. Someone signed in makes a
// link on that PC (Activities › Play Together); a friend opens it in a web browser, types a name,
// plugs in a controller, and sees the screen. Each of their controllers appears on the PC as an
// Xbox controller (ViGEmBus), next to the PC's own.
//
//	guest's browser ──join, offer (the link's page; through the front door, the cluster's internet
//	                  name or a zero-account tunnel, passed on to the PC)──▶ the PC's service
//	guest's browser ◀══ WebRTC: H.265 or H.264 Smooth picture + sound; "pad" channel ══▶ the PC's service
//	                                     ──▶ tray helper ──▶ ViGEmBus (virtual Xbox controller)
//
// Controller delay is what matters most, so the controller has its own data channel that is
// unordered and never resends (a lost packet is replaced by the next one, sent at once and again
// a moment later, and at least every 50 ms), its packets are 20 bytes of binary, the service
// passes them to the helper ahead of everything else, and the helper applies them on its socket
// thread instead of queueing them behind the screen capture. WebRTC always encrypts (DTLS); for
// 20-byte packets that costs microseconds, far less than one frame, so it stays on: the delay
// comes from resending and ordering, which this channel does not do.
//
// Guests see and hear the screen and use controllers only: the service ignores any mouse, key
// or clipboard message from them, and so does the helper. Links live in memory on the PC, last
// the hours chosen (at most a week) and let in up to 3 guests at once; the link's maker, the
// master or an administrator can remove a guest or end a link.

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type playLink struct {
	ID, Hash, Label, By string
	Exp, Created        int64
	Players             int // guests at once, 1…3
	Monitor             int
	Width, FPS          int
	Uses                int
	Tunnel              bool
	TunnelProvider      string
	playRoom                   // the host window's state (playhost.go)
	Voice               string // the voice channel of this game: the guests and the host talk there
	// Mixed: each guest gets the best codec their browser plays, so H.264 and H.265 may run at
	// once. Off (the usual): everyone gets one, H.265 only while all of them play it.
	Mixed bool
}

type playGuest struct {
	sid, link, name, ip string
	joined, seen        int64
	rtc                 string     // the screen session while connected
	playSeat                       // the slot and controller (playhost.go)
	reported            time.Time  // the last "report" from this guest's page
	rate                playRate   // automatic picture quality (playrate.go)
	stream              playStream // what their page says it receives, for the room window
	voiceEnd            func()     // set once the guest was let into voice: takes them out again
}

func (g *playGuest) endVoice() {
	if g.voiceEnd != nil {
		go g.voiceEnd()
	}
}

var playHub = struct {
	sync.Mutex
	links  map[string]*playLink
	guests map[string]*playGuest
}{links: map[string]*playLink{}, guests: map[string]*playGuest{}}

func playLinkLive(l *playLink) bool { return l != nil && l.Exp > time.Now().Unix() }

// playPruneLocked ends what has run out: links past their time (and their guests), and guests
// who never connected or left more than 10 minutes ago.
func playPruneLocked() {
	now := time.Now().Unix()
	for _, l := range playHub.links {
		if l.Exp <= now || playHostGone(l, time.Now()) {
			playEndLocked(l, "the Play Together link ended")
		}
	}
	for sid, g := range playHub.guests {
		if playHub.links[g.link] == nil {
			playDropGuestLocked(sid, "the Play Together link ended")
			continue
		}
		if g.rtc != "" {
			if _, ok := rtcSessions.Load(g.rtc); ok {
				g.seen = now
				continue
			}
			g.rtc = ""
		}
		if now-g.seen > 600 {
			g.endVoice()
			delete(playHub.guests, sid)
			playLeftLocked(playHub.links[g.link], g)
		}
	}
}

func playDropGuestLocked(sid, why string) {
	g := playHub.guests[sid]
	if g == nil {
		return
	}
	delete(playHub.guests, sid)
	if l := playHub.links[g.link]; l != nil {
		playLeftLocked(l, g)
		l.ver++
	}
	g.endVoice()
	if g.rtc != "" {
		if v, ok := rtcSessions.Load(g.rtc); ok {
			go v.(*rtcSession).close(why)
		}
	}
}

// playStream: the picture as a guest's page receives it ("stats", every 2 s).
type playStream struct {
	Codec string  `json:"codec"`
	Res   string  `json:"res"`
	FPS   float64 `json:"fps"`
	Mbps  float64 `json:"mbps"`
	Loss  float64 `json:"loss"` // percent of packets
	Held  float64 `json:"held"` // ms the browser keeps a picture before showing it
	at    time.Time
}

const playStreamFresh = 7 * time.Second // older figures are not shown

// clean keeps a browser's figures within reason.
func (s playStream) clean(now time.Time) playStream {
	n := func(v, top float64) float64 { return min(max(v, 0), top) }
	return playStream{Codec: logText(s.Codec, 12), Res: logText(s.Res, 16), FPS: n(s.FPS, 1000),
		Mbps: n(s.Mbps, 10000), Loss: n(s.Loss, 100), Held: n(s.Held, 60000), at: now}
}

// playPlayers: the guests of a link in the order they joined (the PC's own controller is player 1).
func playPlayersLocked(link string) []*playGuest {
	var l []*playGuest
	for _, g := range playHub.guests {
		if g.link == link {
			l = append(l, g)
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].joined < l[j].joined })
	return l
}

func (a *App) playLinkURL(base, tok string) string {
	if base == "" {
		return ""
	}
	a.mu.Lock()
	id := a.node.NodeID
	a.mu.Unlock()
	return base + "/guest/play?n=" + id + "#" + tok
}

// /api/play (signed in, asked of the PC that shares): GET the links and whether this PC can
// do it, POST makes a link, DELETE ?link= ends one, ?guest= removes a guest.
func (a *App) hPlay(w http.ResponseWriter, r *http.Request, c *Ctx) {
	switch r.Method {
	case http.MethodPost:
		a.playCreate(w, r, c)
		return
	case http.MethodDelete:
		q := r.URL.Query()
		playHub.Lock()
		n := 0
		if lid := q.Get("link"); lid != "" {
			l := playHub.links[lid]
			if l == nil || !(l.By == c.Name || c.U.Master || c.U.can("users.manage", "*")) {
				playHub.Unlock()
				fail(w, 404, "no such Play Together link (or you may not end it)")
				return
			}
			n = len(playPlayersLocked(lid))
			playEndLocked(l, "the Play Together link ended")
		} else {
			g := playHub.guests[q.Get("guest")]
			var l *playLink
			if g != nil {
				l = playHub.links[g.link]
			}
			if g == nil || l == nil || !(l.By == c.Name || c.U.Master || c.U.can("users.manage", "*")) {
				playHub.Unlock()
				fail(w, 404, "that guest is not here (or you may not remove them)")
				return
			}
			playDropGuestLocked(g.sid, "the host removed you")
			n = 1
		}
		playHub.Unlock()
		a.auditLog(c, "play together", "ended a link or removed "+strconv.Itoa(n)+" guest(s)", true)
		okJSON(w)
		return
	}
	base, _ := a.guestBase()
	all := c.U.Master || c.U.can("users.manage", "*")
	playHub.Lock()
	playPruneLocked()
	links := []map[string]any{}
	for _, l := range playHub.links {
		if !all && l.By != c.Name {
			continue
		}
		gs := []map[string]any{}
		for _, g := range playPlayersLocked(l.ID) {
			m := map[string]any{"sid": g.sid, "name": g.name, "joined": g.joined, "player": g.slot, "connected": false}
			if v, ok := rtcSessions.Load(g.rtc); ok && g.rtc != "" {
				s := v.(*rtcSession)
				m["connected"] = true
				m["pads"] = s.padN.Load()
				m["frames"] = s.frames.Load()
			}
			gs = append(gs, m)
		}
		url := l.URL
		if !(all || l.By == c.Name) {
			url = ""
		}
		links = append(links, map[string]any{"url": url, "token": l.token, "id": l.ID, "label": l.Label, "by": l.By, "exp": l.Exp, "created": l.Created,
			"players": l.Players, "uses": l.Uses, "voice": l.Voice, "tunnel": l.Tunnel, "monitor": l.Monitor, "width": l.Width, "fps": l.FPS, "guests": gs})
	}
	playHub.Unlock()
	sort.Slice(links, func(i, j int) bool { return links[i]["created"].(int64) > links[j]["created"].(int64) })
	vi, _, vcan, vwhy := a.depState(depByID("vigembus"))
	rtcMonitors.Lock()
	mons := rtcMonitors.n
	rtcMonitors.Unlock()
	writeJSON(w, 200, map[string]any{"links": links, "base": base, "ok": rtcOS, "desktop": a.helper.connected() || a.rtcAgentSession() >= 0,
		"vigem": vi, "vigemCan": vcan, "vigemWhy": vwhy, "monitors": mons})
}

func (a *App) playCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Label          string
		Hours          float64
		Players        int
		Monitor        int
		Width, FPS     int
		Tunnel         bool
		TunnelProvider string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !rtcOS {
		fail(w, 400, "Play Together shares a Windows PC's screen: choose a Windows PC")
		return
	}
	if in.Hours <= 0 {
		in.Hours = 4
	}
	in.Hours = min(in.Hours, 24*7)
	base, _ := a.guestBase()
	tunWarn, viaTun, tunProv := "", false, ""
	if in.Tunnel {
		tunProv = normalizeDropTunnelProvider(in.TunnelProvider)
		if tunProv == dropTunnelNone || tunProv == "" {
			tunProv = dropTunnelCloudflare
		}
		if u, err := a.ensureGuestTunnel("play", tunProv); err == nil {
			base, viaTun = u, true
		} else {
			tunWarn = "The zero-account tunnel did not start (" + err.Error() + "), so this link uses the cluster's internet name. "
		}
	}
	tok := randHex(24)
	sum := sha256.Sum256([]byte(tok))
	l := &playLink{ID: randHex(6), Hash: hex.EncodeToString(sum[:]), Label: strings.TrimSpace(in.Label), By: c.Name,
		Exp: time.Now().Add(time.Duration(in.Hours * float64(time.Hour))).Unix(), Created: time.Now().Unix(),
		Players: clampInt(in.Players, 1, 3, 3), Monitor: in.Monitor, Width: clampInt(in.Width, 640, 3840, 1920),
		FPS: clampInt(in.FPS, 30, 60, 60), Tunnel: viaTun, TunnelProvider: tunProv}
	if rl := []rune(l.Label); len(rl) > 60 {
		l.Label = string(rl[:60])
	}
	playHub.Lock()
	playPruneLocked()
	if len(playHub.links) >= 20 {
		playHub.Unlock()
		fail(w, 400, "this PC already has 20 Play Together links: end some first")
		return
	}
	l.token, l.URL = tok, a.playLinkURL(base, tok)
	of := l.Label
	if of == "" {
		a.mu.Lock()
		of = a.node.Name
		a.mu.Unlock()
	}
	if rl := []rune(of); len(rl) > 40 {
		of = string(rl[:40])
	}
	l.Voice = "Play: " + of + " " + l.ID[:4]
	playHub.links[l.ID] = l
	playHub.Unlock()
	go a.playWatch(l.ID)
	a.auditLog(c, "play together", "made a link for "+strconv.Itoa(l.Players)+" guest(s)", true)
	logf("play together: %s made link %s until %s", c.Name, l.ID, time.Unix(l.Exp, 0).Format(time.RFC3339))
	warn := tunWarn
	if base == "" {
		warn += "This cluster has no internet address yet (no DDNS name or public address), so the link only works at home."
	} else if viaTun {
		warn += "This link goes through a free zero-account tunnel, so no router port is needed for the page. Its address changes when this PC restarts: make a new link then."
	}
	writeJSON(w, 200, map[string]any{"id": l.ID, "url": l.URL, "token": tok, "exp": l.Exp, "tunnel": viaTun, "voice": l.Voice,
		"warn": strings.TrimSpace(warn)})
}

// GET /guest/play: the page a Play Together link opens (no sign-in).
func (a *App) hPlayGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/play-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

// /api/guest/play/{op}?n=<PC> (no sign-in): the guest page's calls, answered by the PC that
// shares (passed on to it when the guest reached another device of the cluster).
func (a *App) hGuestPlay(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	target := r.URL.Query().Get("n")
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if target != "" && target != self {
		a.wgForward(w, r, target, "/api/peer/pguest/"+r.PathValue("op"), clientIP(r))
		return
	}
	a.playServe(w, r, r.PathValue("op"), clientIP(r))
}

// /api/peer/pguest/{op}: the same, passed on by the device the guest reached.
func (a *App) hPeerPlayGuest(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-AT-Client")
	if net.ParseIP(ip) == nil {
		ip = clientIP(r)
	}
	a.playServe(w, r, r.PathValue("op"), ip)
}

func (a *App) playServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST")
		return
	}
	var in struct {
		Token, Name, SID, SDP string
		Why, Stats            string     // "report": what a guest's page saw go wrong
		Stream                playStream // "stats": what a guest's page receives
		Direct                bool
		NoHEVC                bool // this guest's browser could not show the H.265 it offered
		Wrap265               bool // this guest's page decodes H.265 itself (rtc_wrap265.go)
		Smoother              bool // this guest wants even motion more than the least delay
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	host := a.node.Name
	a.mu.Unlock()
	switch op {
	case "join":
		sum := sha256.Sum256([]byte(strings.TrimSpace(in.Token)))
		h := hex.EncodeToString(sum[:])
		name := guestName(in.Name) // "Sam (guest)"; "Guest (guest)" with no name
		playHub.Lock()
		playPruneLocked()
		var l *playLink
		for _, x := range playHub.links {
			if x.Hash == h {
				l = x
			}
		}
		if !playLinkLive(l) {
			playHub.Unlock()
			fail(w, 410, "This Play Together link has ended, or it is not a link of this PC.")
			return
		}
		// the same browser coming back (a reload) takes its old place
		var seat playSeat
		if old := playHub.guests[in.SID]; old != nil && old.link == l.ID {
			seat = playSeat{slot: old.slot, benched: old.benched}
			playDropGuestLocked(old.sid, "you opened Play Together again")
		}
		if l.banned[in.SID] || l.banned[ip+"|"+name] {
			playHub.Unlock()
			fail(w, 403, "The host removed you from this room.")
			return
		}
		if len(playPlayersLocked(l.ID)) >= l.Players {
			playHub.Unlock()
			fail(w, 409, "This game is full ("+strconv.Itoa(l.Players)+" guest"+map[bool]string{true: "s", false: ""}[l.Players != 1]+"). Ask the host to make room or another link.")
			return
		}
		now := time.Now().Unix()
		g := &playGuest{sid: randHex(16), link: l.ID, name: name, ip: ip, joined: now, seen: now, playSeat: seat}
		playHub.guests[g.sid] = g
		l.Uses++
		l.ver++
		player := playNextSlotLocked(l.ID) // the slot their first button press takes
		lid := l.ID
		label := l.Label
		playHub.Unlock()
		logf("play together: %s joined link %s from %s", name, lid, ip)
		a.playPadHost(lid) // the controllers are ready before the first press
		writeJSON(w, 200, map[string]any{"sid": g.sid, "name": name, "host": host, "label": label, "player": player,
			"ice": a.rtcICE(), "ok": rtcOS, "appVersion": version})
	case "info": // the room's name, for the page before anyone joins
		sum := sha256.Sum256([]byte(strings.TrimSpace(in.Token)))
		h := hex.EncodeToString(sum[:])
		playHub.Lock()
		defer playHub.Unlock()
		for _, l := range playHub.links {
			if l.Hash == h && playLinkLive(l) {
				writeJSON(w, 200, map[string]any{"label": l.Label})
				return
			}
		}
		fail(w, 410, "This Play Together link has ended, or it is not a link of this PC.")
	case "room": // who sits where, for the seats under the picture
		playHub.Lock()
		defer playHub.Unlock()
		playPruneLocked()
		g := playHub.guests[in.SID]
		var l *playLink
		if g != nil {
			l = playHub.links[g.link]
		}
		if g == nil || !playLinkLive(l) {
			fail(w, 410, "You are no longer in this game: the link ended or the host removed you.")
			return
		}
		ps := []map[string]any{}
		for _, x := range playPlayersLocked(l.ID) {
			ps = append(ps, map[string]any{"name": strings.TrimSuffix(x.name, " (guest)"), "slot": x.slot, "ping": x.ping, "you": x == g})
		}
		writeJSON(w, 200, map[string]any{"by": l.By, "max": l.Players, "players": ps, "p1free": l.P1Free})
	case "offer":
		playHub.Lock()
		playPruneLocked()
		g := playHub.guests[in.SID]
		var l *playLink
		if g != nil {
			l = playHub.links[g.link]
		}
		if g == nil || !playLinkLive(l) {
			playHub.Unlock()
			fail(w, 410, "You are no longer in this game: the link ended or the host removed you.")
			return
		}
		old := g.rtc
		g.rate = playRate{}
		pct := playPct(l, g)
		g.rtc, g.seen = "", time.Now().Unix()
		name, lk := g.name, *l
		playHub.Unlock()
		if v, ok := rtcSessions.Load(old); ok && old != "" {
			v.(*rtcSession).close("the guest reconnected")
		}
		cur := true
		// each guest has a connection and an encoder of their own. With one codec for the room
		// (the usual), a guest who cannot play H.265 moves everyone to H.264 while they are in.
		codec, mode := playWanted(&lk)
		takes265 := !in.NoHEVC && (strings.Contains(strings.ToUpper(in.SDP), " H265/90000") || offerTakesWrap(in.SDP, in.Wrap265))
		if codec == "h265" && (!takes265 || !lk.Mixed && !playAll265(lk.ID, in.SID)) {
			codec = "h264"
		}
		// AV1 only to a guest whose browser offers it; the others get H.264
		if codec == "av1" {
			codec = rtcPickCodec("av1", in.SDP, []string{"av1"})
		}
		res, code, msg := a.rtcOpen(rtcOfferIn{Room: lk.ID, SDP: in.SDP, FPS: lk.FPS, Width: lk.Width, Quality: 70, Monitor: lk.Monitor,
			Window: lk.Window, Sound: lk.Sound, Direct: in.Direct, Codec: codec, H264Mode: mode, Second: lk.Second, Cursor: &cur, Audio: true, AtOnce: !in.Smoother, Wrap265: in.Wrap265 && !in.NoHEVC, Pct: pct,
			EncSpeed: lk.EncSpeed, H264Prof: lk.H264Prof, RateCtrl: lk.RateCtrl, KeySecs: lk.KeySecs, Shared: true}, name, in.SID)
		if code != 0 {
			fail(w, code, msg)
			return
		}
		var subSess *rtcSession
		playHub.Lock()
		if g2 := playHub.guests[in.SID]; g2 == g {
			g.rtc = res["id"].(string)
			l.ver++
			if v, ok := rtcSessions.Load(g.rtc); ok {
				subSess = v.(*rtcSession)
			}
		} else if v, ok := rtcSessions.Load(res["id"].(string)); ok { // removed meanwhile
			go v.(*rtcSession).close("the host removed you")
		}
		playHub.Unlock()
		if subSess != nil {
			if in.NoHEVC {
				subSess.mu.Lock()
				subSess.no265 = true
				subSess.mu.Unlock()
			}
			// what the session really got: this PC may have no AV1 encoder after all
			if codec == "av1" {
				subSess.mu.Lock()
				if subSess.codec != "av1" {
					codec = "h264"
				}
				subSess.mu.Unlock()
			}
			a.playSubscribe(lk.ID, in.SID, subSess, codec, mode, pct, offerTakesMain(in.SDP), offerTakesHigh(in.SDP))
		}
		a.playRecodec(lk.ID) // the others, when this guest changes what the room can have
		writeJSON(w, 200, res)
	case "voice":
		// the game's voice channel, with the ticket Watch Together rooms use (watch_guest.go)
		a.mu.Lock()
		key := a.node.SiteKey
		off := a.settings().MumbleOff
		a.mu.Unlock()
		if off {
			fail(w, 400, "voice chat is switched off in this cluster")
			return
		}
		playHub.Lock()
		playPruneLocked()
		g := playHub.guests[in.SID]
		var l *playLink
		if g != nil {
			l = playHub.links[g.link]
		}
		if g == nil || !playLinkLive(l) {
			playHub.Unlock()
			fail(w, 410, "You are no longer in this game: the link ended or the host removed you.")
			return
		}
		sid := g.sid
		g.voiceEnd = func() { a.wgVoiceEnd(sid) }
		name, ch := g.name, l.Voice
		exp := min(l.Exp, time.Now().Add(12*time.Hour).Unix())
		playHub.Unlock()
		writeJSON(w, 200, map[string]any{"ticket": watchVoiceTicket(key, sid, ch, exp), "name": name, "chan": ch})
	case "report": // what the guest's page saw go wrong, for the log
		playHub.Lock()
		g := playHub.guests[in.SID]
		if g != nil && time.Since(g.reported) >= 2*time.Second {
			g.reported = time.Now()
			logf("play together: %s's page reports %s (%s)", g.name, logText(in.Why, 100), logText(in.Stats, 250))
		}
		playHub.Unlock()
		okJSON(w)
	case "stats":
		playHub.Lock()
		if g := playHub.guests[in.SID]; g != nil {
			g.stream = in.Stream.clean(time.Now())
			if l := playHub.links[g.link]; l != nil {
				l.ver++
			}
		}
		playHub.Unlock()
		okJSON(w)
	case "leave":
		playHub.Lock()
		if g := playHub.guests[in.SID]; g != nil {
			logf("play together: %s left", g.name)
			playDropGuestLocked(in.SID, "the guest left")
		}
		playHub.Unlock()
		okJSON(w)
	default:
		fail(w, 404, "no such call")
	}
}

// playTunnelNeeded: a live link goes through this PC's zero-account tunnel.
func playTunnelNeeded() bool {
	now := time.Now().Unix()
	playHub.Lock()
	defer playHub.Unlock()
	for _, l := range playHub.links {
		if l.Tunnel && l.Exp > now {
			return true
		}
	}
	return false
}

// playRoomCodec returns the active preferred codec id for the room ("av1", "h265", or "h264").
func playRoomCodec(l *playLink) string {
	if l.Codec == "av1" || l.Codec == "h265" || l.Codec == "h264" {
		return l.Codec
	}
	if l.H264 {
		return "h264"
	}
	return "h265"
}

// playWanted: the codec and mode the host chose. Two screens shared together, or all of them,
// go as H.264.
func playWanted(l *playLink) (codec, mode string) {
	codec, mode = playRoomCodec(l), "smooth"
	if l.Monitor < 0 || l.Second > 0 {
		codec = "h264"
	}
	if l.Eco {
		mode = "eco"
	}
	return
}

// playSessions: the screen sessions of a link's connected guests, by guest.
func playSessions(link string) map[string]*rtcSession {
	playHub.Lock()
	defer playHub.Unlock()
	m := map[string]*rtcSession{}
	for sid, g := range playHub.guests {
		if v, ok := rtcSessions.Load(g.rtc); ok && g.link == link && g.rtc != "" {
			s := v.(*rtcSession)
			s.mu.Lock()
			if !s.closed {
				m[sid] = s
			}
			s.mu.Unlock()
		}
	}
	return m
}

// takes265: this guest's browser can be sent H.265.
func (s *rtcSession) takes265() bool {
	s.mu.Lock()
	no := s.no265
	s.mu.Unlock()
	t, ok := s.video.(*swapTrack)
	return !no && ok && t.has("h265")
}

// playAll265: every connected guest of the link, but the one named, can be sent H.265.
func playAll265(link, but string) bool {
	for sid, s := range playSessions(link) {
		if sid != but && !s.takes265() {
			return false
		}
	}
	return true
}

// playRecodec moves the room's shared encoder(s) and connected guests to what they should get
// now: after someone joins or leaves, or the host changes the video choice.
func (a *App) playRecodec(link string) {
	playHub.Lock()
	l := playHub.links[link]
	if !playLinkLive(l) {
		playHub.Unlock()
		return
	}
	lk := *l
	playHub.Unlock()
	gs := playSessions(link)
	if len(gs) == 0 {
		return
	}
	have, _ := a.rtcCodecs()
	want, mode := playWanted(&lk)
	all := true
	for _, s := range gs {
		all = all && s.takes265()
	}
	// A guest already connected is never moved to AV1 (a new connection gets it), and one
	// on AV1 stays on it: that track carries nothing else.
	if want == "av1" {
		want = "h264"
	}
	if !lk.Mixed {
		c := want
		if c == "h265" && !all {
			c = "h264"
		}
		ok := false
		for _, hc := range have {
			if hc == c {
				ok = true
			}
		}
		if !ok {
			c = "h264"
		}
		playHub.Lock()
		curLink := playHub.links[link]
		if curLink == nil {
			playHub.Unlock()
			return
		}
		enc := curLink.encs["shared"]
		playHub.Unlock()
		if enc != nil {
			enc.mu.Lock()
			changed := enc.codec != c || enc.mode != mode
			enc.mode = mode
			enc.mu.Unlock()
			if changed {
				enc.sendCtrl(map[string]any{"t": "codec", "c": c, "m": mode})
			}
		}
		return
	}
	// Mixed mode: ensure each guest is subscribed to the encoder matching their best codec.
	for sid, s := range gs {
		c := want
		if c == "h265" && !s.canSwitch("h265", have) {
			c = "h264"
		}
		s.mu.Lock()
		cur := s.codec
		s.mu.Unlock()
		if cur == c || cur == "av1" {
			continue
		}
		if unsub := s.onUnsub; unsub != nil {
			s.onUnsub = nil
			unsub()
		}
		a.playSubscribe(link, sid, s, c, mode, lk.Pct, false, false)
	}
}

// playRecodecSoon: a guest left. A moment first: one who is only reconnecting is back by then.
func (a *App) playRecodecSoon(guest string) {
	playHub.Lock()
	link := ""
	if g := playHub.guests[guest]; g != nil {
		link = g.link
	}
	playHub.Unlock()
	time.AfterFunc(3*time.Second, func() {
		if link != "" {
			a.playRecodec(link)
			return
		}
		playHub.Lock() // the guest was removed: every room is looked at
		var all []string
		for id := range playHub.links {
			all = append(all, id)
		}
		playHub.Unlock()
		for _, id := range all {
			a.playRecodec(id)
		}
	})
}
