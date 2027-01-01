package main

// ---------- Play Together: the host window ----------
//
// Making a link opens a window on the host's side: what is shared (a screen or one window), four
// slots and the people in the room. The room lasts only while that window is open (it asks for
// the room's state all the time; a while after it stops, the link ends and sharing stops).
//
// Slot 1 is the PC's own controller. Slots 2-4 are virtual Xbox controllers held by one capture
// helper that shares no picture (the "pad host"), so a person can be moved from one slot to
// another and the games keep their player numbers. A guest takes the next open slot with their
// first button press.

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
)

type playRoom struct {
	URL, token string
	Window     int64 // the window shared, 0 = the screen l.Monitor
	Second     int   // 1 + the second screen shared with l.Monitor, 0 = one screen
	Eco, H264  bool  // picture sent on change only; H.265 not offered to those who join
	srcVer     int64 // counts new lists of screens and windows (they carry pictures)
	Sound      int64 // the sound that goes with it: 0 automatic, -1 the whole PC, -2 none, else a window's program
	ver        int64 // counts changes the host window has to show
	hostSeen   time.Time
	hostBusy   int
	bye        bool // the window said it is closing
	padHost    *rtcSession
	encs       map[string]*playEncoder // shared room encoders ("shared", or codec name when Mixed)
	plugged    [3]bool                 // the virtual controllers already there, in slot order
	padSeq     uint16
	padErr     string
	ownPads    *int   // controllers of the PC's own, as the pad host counts them (nil: not said yet)
	Pct        int    // picture data as a percent of the usual; 0 = automatic, for each guest
	Codec      string // preferred native zero-copy codec ("av1", "h265", "h264"; "" = auto from H264 flag)
	EncSpeed   int    // QualityVsSpeed (0 fastest, 50 balanced, 75 high detail, 100 max detail)
	H264Prof   int    // 0 auto, 66 Baseline, 77 Main, 100 High
	RateCtrl   string // "vbr" (default Peak VBR) or "cbr" (Constant)
	KeySecs    int    // 0 default (10 s), or explicit 2..30 s
	P1Free     bool   // true when the host unassigned P1 (so a guest can use slot 1)
	sources    json.RawMessage
	banned     map[string]bool
}

type playSeat struct {
	slot    int  // 2-4, 0 = not placed
	benched bool // moved out by the host: a button press does not place them again
	state   [12]byte
	padAt   time.Time
	shown   [12]byte  // state as of the last bump of l.ver
	shownAt time.Time // when that was
	away    time.Time // since when they have had no connection
	ping    int
}

const (
	playHostLost  = 10 * time.Second // the host window stopped asking
	playHostNever = 90 * time.Second // it never opened
)

// playHostGone: the room's host window is closed.
func playHostGone(l *playLink, now time.Time) bool {
	if l.hostSeen.IsZero() {
		return l.Created > 0 && now.Sub(time.Unix(l.Created, 0)) > playHostNever
	}
	return (l.hostBusy == 0 || l.bye) && now.Sub(l.hostSeen) > playHostLost
}

// playEndLocked ends a room: its guests leave and the sharing stops.
func playEndLocked(l *playLink, why string) {
	delete(playHub.links, l.ID)
	for _, g := range playPlayersLocked(l.ID) {
		playDropGuestLocked(g.sid, why)
	}
	if p := l.padHost; p != nil {
		l.padHost = nil
		go p.close(why)
	}
	for k, e := range l.encs {
		delete(l.encs, k)
		e.stop(why)
	}
}

// playWatch ends the room when its host window goes, and lets go of the buttons of a controller
// that stopped sending (a guest's page sends at least every 50 ms).
func (a *App) playWatch(id string) {
	// the room's router port: opened with the room, closed with it (guests share it)
	room := rtcUPNPOpen(nil, "Action Tunnel Play Together", id)
	defer room.close()
	var rated time.Time
	for {
		time.Sleep(200 * time.Millisecond)
		playHub.Lock()
		l := playHub.links[id]
		if l == nil {
			playHub.Unlock()
			return
		}
		now := time.Now()
		if playHostGone(l, now) || l.Exp <= now.Unix() {
			logf("play together: link %s ended (the host window closed, or its time ran out)", id)
			playEndLocked(l, "the host closed the room")
			playHub.Unlock()
			return
		}
		if now.Sub(rated) >= time.Second {
			rated = now
			playRateLocked(l, now)
		}
		for _, g := range playPlayersLocked(id) {
			playAwayLocked(l, g, now)
			if g.state != ([12]byte{}) && now.Sub(g.padAt) > 500*time.Millisecond {
				playNeutralLocked(l, g)
				l.ver++
			}
		}
		playHub.Unlock()
	}
}

// playPadIndex maps a player slot to a virtual controller index (0..2).
// Normally P1 is the host's own controller and guests occupy slots 2-4 (indices 0-2).
// When P1 is unassigned (l.P1Free), guests can occupy slots 1-3 (indices 0-2).
func playPadIndex(l *playLink, slot int) int {
	if l.P1Free {
		if slot >= 1 && slot <= 3 {
			return slot - 1
		}
		return -1
	}
	if slot >= 2 && slot <= 4 {
		return slot - 2
	}
	return -1
}

// playNextSlotLocked: the lowest open slot, 0 when all are taken.
func playNextSlotLocked(link string) int {
	var used [5]bool
	for _, g := range playPlayersLocked(link) {
		used[g.slot] = true
	}
	start, end := 2, 4
	if l := playHub.links[link]; l != nil && l.P1Free {
		start, end = 1, 3
	}
	for s := start; s <= end; s++ {
		if !used[s] {
			return s
		}
	}
	return 0
}

// playSendLocked passes a slot's controller state to the pad host. The controllers up to that
// slot are made first, in order, so that Windows numbers them as the slots are.
func playSendLocked(l *playLink, slot int, state [12]byte) {
	p := l.padHost
	idx := playPadIndex(l, slot)
	if p == nil || idx < 0 {
		return
	}
	select {
	case <-p.ready:
	default:
		return // still starting: the next packet (at most 50 ms on) carries the state
	}
	if !l.plugged[idx] {
		// only when this one is new: a lower one that was taken out stays out while others play
		for i := 0; i < idx; i++ {
			if !l.plugged[i] {
				l.plugged[i] = true
				playPadSend(l, i, [12]byte{}, false)
			}
		}
		l.plugged[idx] = true
	}
	playPadSend(l, idx, state, false)
}

// playPadSend: one packet for virtual controller i to the pad host; gone takes it out of the PC.
func playPadSend(l *playLink, i int, st [12]byte, gone bool) {
	p := l.padHost
	if p == nil {
		return
	}
	l.padSeq++
	b := make([]byte, 20)
	b[0], b[1] = 'P', byte(i)
	binary.LittleEndian.PutUint16(b[2:], l.padSeq)
	copy(b[4:16], st[:])
	if gone {
		b[16] = 1
	}
	if p.padSlots != nil {
		p.padSlots.set(i, b)
		return
	}
	select {
	case p.pad <- b:
	default:
		select {
		case <-p.pad:
		default:
		}
		select {
		case p.pad <- b:
		default:
		}
	}
}

// playUnplugLocked takes virtual controller i out of the PC, if it is there.
func playUnplugLocked(l *playLink, i int) {
	if i >= 0 && l.plugged[i] {
		l.plugged[i] = false
		playPadSend(l, i, [12]byte{}, true)
	}
}

// playLeftLocked: a guest is out of the room (already off the list), so their controller goes
// too. With nobody left, so does any that was left behind by moving someone or to keep the numbers.
func playLeftLocked(l *playLink, g *playGuest) {
	rest := playPlayersLocked(l.ID)
	if len(rest) == 0 {
		for i := range l.plugged {
			playUnplugLocked(l, i)
		}
		return
	}
	idx := playPadIndex(l, g.slot)
	for _, x := range rest {
		if playPadIndex(l, x.slot) == idx {
			return // someone else sits there now
		}
	}
	playUnplugLocked(l, idx)
}

// playAway is how long a guest may be without a connection (a reconnect takes a few seconds)
// before their controller is taken out. It comes back with their next packet.
const playAway = 5 * time.Second

func playConnected(g *playGuest) bool {
	v, ok := rtcSessions.Load(g.rtc)
	if !ok || g.rtc == "" {
		return false
	}
	pc := v.(*rtcSession).pc
	return pc == nil || pc.ConnectionState() == webrtc.PeerConnectionStateConnected
}

// playAwayLocked takes out the controller of a guest who lost their connection without leaving.
func playAwayLocked(l *playLink, g *playGuest, now time.Time) {
	switch idx := playPadIndex(l, g.slot); {
	case playConnected(g):
		g.away = time.Time{}
	case g.away.IsZero():
		g.away = now
	case now.Sub(g.away) >= playAway && idx >= 0 && l.plugged[idx]:
		g.state = [12]byte{}
		playUnplugLocked(l, idx)
		l.ver++
	}
}

func playNeutralLocked(l *playLink, g *playGuest) {
	g.state = [12]byte{}
	if idx := playPadIndex(l, g.slot); idx >= 0 && l.plugged[idx] {
		playSendLocked(l, g.slot, g.state)
	}
}

// playPad: one controller packet of a guest (only their first controller counts).
func playPad(sid string, d []byte) {
	if d[1] != 0 {
		return
	}
	playHub.Lock()
	defer playHub.Unlock()
	g := playHub.guests[sid]
	if g == nil {
		return
	}
	l := playHub.links[g.link]
	if l == nil {
		return
	}
	var st [12]byte
	if d[16]&1 == 0 {
		copy(st[:], d[4:16])
	}
	pressed := binary.LittleEndian.Uint16(st[0:]) != 0 || st[2] > 40 || st[3] > 40
	buttonsChanged := st[0] != g.state[0] || st[1] != g.state[1]
	now := time.Now()
	g.state, g.padAt = st, now
	slotChanged := false
	if g.slot == 0 && pressed && !g.benched {
		if g.slot = playNextSlotLocked(l.ID); g.slot != 0 {
			slotChanged = true
		}
	}
	// The room window hears of buttons and slots at once, of sticks and triggers at most every
	// 65 ms (how often hPlayHost looks). Compared with what it was last told, not with the
	// last packet, so that the page's resends deliver a change that was held back.
	if buttonsChanged || slotChanged || st != g.shown && now.Sub(g.shownAt) >= 65*time.Millisecond {
		g.shown, g.shownAt = st, now
		l.ver++
	}
	if g.slot != 0 {
		playSendLocked(l, g.slot, st)
	}
}

func playPing(sid string, ms int) {
	playHub.Lock()
	defer playHub.Unlock()
	if g := playHub.guests[sid]; g != nil && g.ping != ms {
		g.ping = ms
		if l := playHub.links[g.link]; l != nil {
			l.ver++
		}
	}
}

// playPadHost starts (once) the helper that holds the room's virtual controllers and lists what
// can be shared.
func (a *App) playPadHost(id string) {
	if !rtcOS || (!a.helper.connected() && a.rtcAgentSession() < 0) {
		return
	}
	playHub.Lock()
	l := playHub.links[id]
	if l == nil {
		playHub.Unlock()
		return
	}
	if p := l.padHost; p != nil {
		if _, ok := rtcSessions.Load(p.id); ok {
			playHub.Unlock()
			return
		}
	}
	s := &rtcSession{id: randHex(8), user: "Play Together", input: make(chan string, 16), ready: make(chan struct{}),
		started: time.Now(), play: "room", pad: make(chan []byte, 64), padSlots: newPadSlotBuf()}
	s.onNote = func(msg []byte) { playNote(id, msg) }
	s.onRumble = func(msg []byte) { playRumble(id, msg) }
	l.padHost, l.plugged = s, [3]bool{}
	rtcSessions.Store(s.id, s)
	playHub.Unlock()
	s.input <- `{"t":"sources"}`
	a.rtcStartCapture(s, map[string]any{"play": true, "soundOnly": true, "padsOnly": true}, "Play Together", "room")
}

func playNote(id string, msg []byte) {
	var n struct {
		Sources  json.RawMessage `json:"sources"`
		PadError string          `json:"padError"`
		OwnPads  *int            `json:"ownPads"`
	}
	if json.Unmarshal(msg, &n) != nil {
		return
	}
	playHub.Lock()
	defer playHub.Unlock()
	if l := playHub.links[id]; l != nil {
		if n.Sources != nil {
			l.sources = n.Sources
			l.srcVer++
			l.ver++
		}
		if n.OwnPads != nil {
			l.ownPads = n.OwnPads
			l.ver++
		}
		if n.PadError != "" {
			l.padErr = n.PadError
			l.ver++
		}
	}
}

// playRumble: a game's rumble on a slot's controller goes to whoever sits there.
func playRumble(id string, m []byte) {
	playHub.Lock()
	var s *rtcSession
	if l := playHub.links[id]; l != nil {
		for _, g := range playPlayersLocked(id) {
			if playPadIndex(l, g.slot) == int(m[1]) {
				if v, ok := rtcSessions.Load(g.rtc); ok && g.rtc != "" {
					s = v.(*rtcSession)
				}
			}
		}
	}
	playHub.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	dc := s.padDC
	s.mu.Unlock()
	if dc != nil {
		dc.Send([]byte{'R', 0, m[2], m[3]})
	}
}

// playMoveLocked puts a guest in a slot (2-4) or out of all (0); whoever sat there swaps places.
func playMoveLocked(l *playLink, g *playGuest, slot int) {
	if slot == g.slot {
		g.benched = slot == 0
		return
	}
	var other *playGuest
	if slot != 0 {
		for _, x := range playPlayersLocked(l.ID) {
			if x != g && x.slot == slot {
				other = x
			}
		}
	}
	was := g.slot
	playNeutralLocked(l, g)
	g.slot, g.benched = slot, slot == 0
	if other != nil {
		playNeutralLocked(l, other)
		other.slot, other.benched = was, was == 0
		if was != 0 {
			playSendLocked(l, was, other.state)
		}
	}
	if slot != 0 {
		playSendLocked(l, slot, g.state)
	}
}

// playTellLocked passes a change of what is shared to each shared room encoder.
func playTellLocked(l *playLink, m map[string]any) {
	for _, e := range l.encs {
		e.sendCtrl(m)
	}
}

// playTellGuest: a setting for one guest's screen session, when they have one.
func playTellGuest(g *playGuest, m map[string]any) {
	msg, _ := json.Marshal(m)
	if v, ok := rtcSessions.Load(g.rtc); ok && g.rtc != "" {
		select {
		case v.(*rtcSession).input <- string(msg):
		default:
		}
	}
}

// playStateLocked: what the host window shows.
// The list of screens and windows carries pictures, so it goes only to a window that does not
// have it yet (sv is the one it has).
func playStateLocked(l *playLink, sv string) map[string]any {
	gs := []map[string]any{}
	for _, g := range playPlayersLocked(l.ID) {
		_, live := rtcSessions.Load(g.rtc)
		st := g.state
		ax := func(i int) int { return int(int16(binary.LittleEndian.Uint16(st[i:]))) }
		var stream any
		if live && g.rtc != "" && time.Since(g.stream.at) < playStreamFresh {
			stream = g.stream
		}
		gs = append(gs, map[string]any{"stream": stream, "sid": g.sid, "name": strings.TrimSuffix(g.name, " (guest)"), "slot": g.slot,
			"connected": live && g.rtc != "", "ping": g.ping, "pct": playPct(l, g), "buttons": int(binary.LittleEndian.Uint16(st[0:])),
			"lt": int(st[2]), "rt": int(st[3]), "axes": []int{ax(4), ax(6), ax(8), ax(10)}})
	}
	st := map[string]any{"v": l.ver, "sv": l.srcVer, "monitor2": l.Second - 1, "width": l.Width, "fps": l.FPS, "eco": l.Eco, "h264": l.H264, "codec": playRoomCodec(l), "nativeCodecs": rtcNativeCodecs(), "mixed": l.Mixed, "id": l.ID, "url": l.URL, "token": l.token, "label": l.Label, "exp": l.Exp,
		"voice": l.Voice, "monitor": l.Monitor, "window": l.Window, "sound": l.Sound, "by": l.By, "padError": l.padErr, "guests": gs, "pct": l.Pct, "encSpeed": l.EncSpeed, "h264Prof": l.H264Prof, "rateCtrl": l.RateCtrl, "keySecs": l.KeySecs, "ownPads": l.ownPads, "p1free": l.P1Free}
	if sv != itoa(int(l.srcVer)) {
		st["sources"] = l.sources
	}
	return st
}

// /api/play/host (the link's maker, the master or an administrator):
// GET ?link=&v= answers when the room differs from version v, or after 8 seconds (this is also
// how the service knows the host window is open). POST {link, op}: "source" {monitor, window},
// "sound" {sound},
// "sources" (list again), "move" {guest, slot}, "remove" {guest}, "bye" (the window closes).
func (a *App) hPlayHost(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Link, Op, Guest string
		Slot, Monitor   int
		Window, Sound   int64
		Monitor2        *int
		Pct             *int `json:"pct"`
		Codec           string
		EncSpeed        *int
		H264Prof        *int
		RateCtrl        string
		KeySecs         *int
		Width, FPS      int
		Eco, H264       bool
		Mixed           *bool
		Free            bool
	}
	if r.Method == http.MethodPost {
		if !readJSON(w, r, &in) {
			return
		}
	} else {
		in.Link = r.URL.Query().Get("link")
	}
	mine := func() *playLink {
		l := playHub.links[in.Link]
		if !playLinkLive(l) || !(l.By == c.Name || c.U.Master || c.U.can("users.manage", "*")) {
			return nil
		}
		return l
	}
	const ended = "This room has ended."
	playHub.Lock()
	l := mine()
	if l == nil {
		playHub.Unlock()
		fail(w, 410, ended)
		return
	}
	if r.Method == http.MethodGet {
		l.hostSeen, l.bye = time.Now(), false
		l.hostBusy++
		playHub.Unlock()
		a.playPadHost(in.Link)
		defer func() {
			playHub.Lock()
			if l.hostBusy--; !l.bye {
				l.hostSeen = time.Now()
			}
			playHub.Unlock()
		}()
		have := r.URL.Query().Get("v")
		ch := l.Voice // set when the room is made, never changed
		_, was := a.voiceHere(ch)
		for end := time.Now().Add(8 * time.Second); ; {
			// at most about 15 answers a second while buttons move
			select {
			case <-r.Context().Done():
				return
			case <-time.After(65 * time.Millisecond):
			}
			here, now := a.voiceHere(ch)
			playHub.Lock()
			if mine() == nil {
				playHub.Unlock()
				fail(w, 410, ended)
				return
			}
			if have == "" || itoa(int(l.ver)) != have || now != was || time.Now().After(end) {
				st := playStateLocked(l, r.URL.Query().Get("sv"))
				st["here"] = here
				playHub.Unlock()
				writeJSON(w, 200, st)
				return
			}
			playHub.Unlock()
		}
	}
	defer playHub.Unlock()
	switch in.Op {
	case "bye": // a reload asks again within seconds; a closed window does not
		l.bye = true
		l.hostSeen = time.Now().Add(3*time.Second - playHostLost)
	case "sources":
		if p := l.padHost; p != nil {
			select {
			case p.input <- `{"t":"sources"}`:
			default:
			}
		}
	case "source":
		l.Monitor, l.Window, l.Second = max(in.Monitor, 0), max(in.Window, 0), 0
		if l.Window == 0 && in.Monitor2 != nil && *in.Monitor2 >= 0 && *in.Monitor2 != l.Monitor {
			l.Second = *in.Monitor2 + 1
		}
		playTellLocked(l, map[string]any{"t": "src", "mon": l.Monitor, "win": l.Window, "mon2": l.Second})
		l.ver++
	case "video": // picture settings: size, rate and mode reach those connected at once
		l.Width, l.FPS = clampInt(in.Width, 640, 3840, l.Width), clampInt(in.FPS, 1, 60, l.FPS)
		l.Eco, l.H264 = in.Eco, in.H264
		if in.Codec == "av1" || in.Codec == "h265" || in.Codec == "h264" {
			l.Codec = in.Codec
			l.H264 = in.Codec == "h264"
		}
		if in.EncSpeed != nil {
			l.EncSpeed = clampInt(*in.EncSpeed, 0, 100, 50)
		}
		if in.H264Prof != nil && (*in.H264Prof == 0 || *in.H264Prof == 66 || *in.H264Prof == 77 || *in.H264Prof == 100) {
			l.H264Prof = *in.H264Prof
		}
		if in.RateCtrl == "vbr" || in.RateCtrl == "cbr" {
			l.RateCtrl = in.RateCtrl
		}
		if in.KeySecs != nil && (*in.KeySecs == 0 || *in.KeySecs >= 2 && *in.KeySecs <= 30) {
			l.KeySecs = *in.KeySecs
		}
		pct := l.Pct
		if in.Pct != nil {
			pct = 0
			if *in.Pct > 0 {
				pct = min(max(*in.Pct, 25), 400)
			}
		}
		if pct != l.Pct { // automatic starts again from the usual
			l.Pct = pct
			for _, g := range playPlayersLocked(l.ID) {
				g.rate = playRate{}
			}
		}
		if in.Mixed != nil {
			l.Mixed = *in.Mixed
		}
		go a.playRecodec(l.ID) // connected guests change codec and mode without reconnecting
		mode := "smooth"
		if l.Eco {
			mode = "eco"
		}
		rc := l.RateCtrl
		if rc == "" {
			rc = "vbr"
		}
		playTellLocked(l, map[string]any{"t": "pq", "width": l.Width, "fps": l.FPS, "h264Mode": mode, "pct": max(l.Pct, 0),
			"encSpeed": l.EncSpeed, "h264Prof": l.H264Prof, "rateCtrl": rc, "keySecs": l.KeySecs})
		l.ver++
	case "p1": // assign or unassign P1 so a guest can occupy slot 1
		if l.P1Free != in.Free {
			l.P1Free = in.Free
			if !l.P1Free {
				for _, g := range playPlayersLocked(l.ID) {
					if g.slot == 1 {
						playNeutralLocked(l, g)
						g.slot = 0
					}
				}
			} else {
				// Shift any guest in slot 4 down/out since slots 1-3 map to virtual pads 0-2.
				for _, g := range playPlayersLocked(l.ID) {
					if g.slot == 4 {
						playNeutralLocked(l, g)
						g.slot = 0
					}
				}
			}
			l.ver++
		}
	case "sound":
		l.Sound = max(in.Sound, -2)
		playTellLocked(l, map[string]any{"t": "snd", "snd": l.Sound})
		l.ver++
	case "move", "remove":
		g := playHub.guests[in.Guest]
		if g == nil || g.link != l.ID {
			fail(w, 404, "they are no longer in the room")
			return
		}
		if in.Op == "remove" {
			if l.banned == nil {
				l.banned = map[string]bool{}
			}
			l.banned[g.sid], l.banned[g.ip+"|"+g.name] = true, true
			a.auditLog(c, "play together", "removed a guest", true)
			playDropGuestLocked(g.sid, "the host removed you")
		} else if in.Slot == 0 || (l.P1Free && in.Slot >= 1 && in.Slot <= 3) || (!l.P1Free && in.Slot >= 2 && in.Slot <= 4) {
			playMoveLocked(l, g, in.Slot)
			l.ver++
		}
	default:
		fail(w, 400, "no such call")
		return
	}
	okJSON(w)
}
