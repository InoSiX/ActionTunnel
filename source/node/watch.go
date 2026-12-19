package main

// ---------- Watch together (0.7.9) ----------
//
// A room plays one video or music file from a published folder for everyone in it, in step.
// The person who made the room (the host) plays, pauses and seeks; everyone else follows and
// sets only their own volume. Each room has a chat channel named after the file
// (#watch-<file name>), which exists only while someone is in it, and a voice channel of the
// same name on the cluster's Mumble server (temporary there too). Rooms live on the device
// that hosts chat (the Cluster Master by default), in memory: a room nobody is in is gone.

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type watchRoom struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"` // the file's name
	Loc      string  `json:"loc"`  // where it is (a Files location)
	Chan     string  `json:"chan"` // the chat channel
	Voice    string  `json:"voice"`
	Host     string  `json:"host"`     // USER@DEVICE, who plays and pauses
	HostUser string  `json:"hostUser"` // the account
	Playing  bool    `json:"playing"`
	Pos      float64 `json:"pos"` // seconds, at At
	// unix ms when the picture is at Pos. 0.8.2: play, seek and speed set it a moment ahead
	// (watchLead), so every computer, the host's too, starts from Pos at the same instant
	At      int64   `json:"at"`
	Rate    float64 `json:"rate"`
	Ver     int64   `json:"ver"`
	Created int64   `json:"created"`
	Title   string  `json:"title"` // 0.8.2: the room's name, set by the host ("" shows the file's)
	members map[string]*watchMember
	order   []string               // who came first: the next host when the host leaves
	banned  map[string]bool        // 0.8.2: removed by the host; they cannot come back to this room
	links   map[string]*watchLink  // 0.9.5: guest links to this room (watch_guest.go)
	guests  map[string]*watchGuest // 0.9.5: guests in by them, by session id
}

type watchMember struct {
	nick, user string
	seen       time.Time
	seekMs     int64  // 0.8.6: how long a seek takes to play on this member's player, as it says
	guest      string // 0.9.5: a guest's session id (in by a guest link), else ""
}

var watchHub = struct {
	sync.Mutex
	rooms map[string]*watchRoom
	wake  chan struct{}
}{rooms: map[string]*watchRoom{}, wake: make(chan struct{})}

var watchSlugRe = regexp.MustCompile(`[^\p{L}\p{N}_\-.]+`)

// watchChan: "#watch-" and the file's name without its extension, cut to fit IRC's limit.
func watchChan(file string, taken func(string) bool) string {
	stem := strings.TrimSuffix(file, path.Ext(file))
	s := strings.Trim(watchSlugRe.ReplaceAllString(strings.ToLower(stem), "-"), "-.")
	if s == "" {
		s = "media"
	}
	if r := []rune(s); len(r) > 30 {
		s = strings.Trim(string(r[:30]), "-.")
	}
	c := "#watch-" + s
	for i := 2; taken(c); i++ {
		c = "#watch-" + s + "-" + itoa(i)
	}
	return c
}

func itoa(i int) string {
	b := []byte{}
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if len(b) == 0 {
		return "0"
	}
	return string(b)
}

func watchWakeLocked(r *watchRoom) {
	r.Ver++
	close(watchHub.wake)
	watchHub.wake = make(chan struct{})
}

// watchPruneLocked: members who stopped asking leave (45 s for signed-in devices, 15 min for guests so locking a phone/switching tasks keeps them in the room); a room with nobody in it closes.
func watchPruneLocked() {
	for id, r := range watchHub.rooms {
		changed := false
		for n, m := range r.members {
			limit := 45 * time.Second
			if m.guest != "" {
				limit = 15 * time.Minute
			}
			if time.Since(m.seen) > limit {
				watchLeaveLocked(r, n)
				changed = true
			}
		}
		// 0.9.5: guests alone do not keep a room open
		if _, ok := watchHub.rooms[id]; ok && !watchHasPeopleLocked(r) {
			watchCloseLocked(r)
			changed = true
		}
		if changed {
			watchWakeLocked(r)
		}
	}
}

func watchLeaveLocked(r *watchRoom, nick string) {
	if m := r.members[nick]; m != nil && m.guest != "" {
		delete(r.guests, m.guest)
		go watchGuestGone(m.guest)
	}
	delete(r.members, nick)
	for i, n := range r.order {
		if n == nick {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	// the host left: whoever came next plays and pauses now
	// (0.9.5: never a guest)
	if nick == r.Host {
		for _, n := range r.order {
			if m := r.members[n]; m != nil && m.guest == "" {
				r.Host, r.HostUser = n, m.user
				break
			}
		}
	}
}

func (r *watchRoom) view(me string) map[string]any {
	mem := []map[string]any{}
	for _, n := range r.order {
		if m := r.members[n]; m != nil {
			e := map[string]any{"nick": n, "user": m.user, "host": n == r.Host}
			if m.guest != "" { // 0.9.5: in by a guest link; their voice name is "<name> (guest)"
				e["guest"] = true
				if g := r.guests[m.guest]; g != nil {
					e["sid"], e["name"], e["vname"] = g.sid, g.name, guestName(g.name)
				}
			}
			mem = append(mem, e)
		}
	}
	return map[string]any{"id": r.ID, "name": r.Name, "title": r.Title, "loc": r.Loc, "chan": r.Chan, "voice": r.Voice, "host": r.Host,
		"playing": r.Playing, "pos": r.Pos, "at": r.At, "rate": r.Rate, "ver": r.Ver, "created": r.Created,
		"members": mem, "me": me, "amHost": me == r.Host, "now": time.Now().UnixMilli()}
}

func (r *watchRoom) joinLocked(nick, user string) {
	if m := r.members[nick]; m != nil {
		m.seen = time.Now()
		return
	}
	r.members[nick] = &watchMember{nick: nick, user: user, seen: time.Now()}
	r.order = append(r.order, nick)
	watchWakeLocked(r)
}

// watchLead: how far ahead play, seek and speed changes take effect, so the news reaches every
// computer (a long poll away) and each has sought to the spot before they all start together.
const watchLead = 1000 * time.Millisecond

// watchLeadLocked (0.8.6): the lead, long enough for the slowest player in the room to have sought
// and be ready, so a phone on slow Wi-Fi starts with everyone instead of catching up after them.
func watchLeadLocked(r *watchRoom) int64 {
	lead := watchLead.Milliseconds()
	for _, m := range r.members {
		if m.seekMs > 0 {
			lead = max(lead, m.seekMs+300)
		}
	}
	return min(lead, 6000)
}

// watchTitle: a room name as typed, on one line and at most 60 characters.
func watchTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	return s
}

var watchMedia = regexp.MustCompile(`(?i)\.(mp4|mkv|webm|mov|m4v|avi|wmv|ts|mpe?g|mp3|flac|wav|aac|ogg|opus|m4a)$`)

// GET /api/watch: the open rooms. POST /api/watch {loc, device}: a new room for that file, made
// by the caller, who is its host.
func (a *App) hWatch(w http.ResponseWriter, r *http.Request, c *Ctx) {
	watchHub.Lock()
	watchPruneLocked()
	if r.Method == http.MethodGet {
		out := []map[string]any{}
		for _, rm := range watchHub.rooms {
			out = append(out, rm.view(""))
		}
		watchHub.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i]["created"].(int64) > out[j]["created"].(int64) })
		writeJSON(w, 200, map[string]any{"rooms": out})
		return
	}
	watchHub.Unlock()
	var in struct{ Loc, Device, Title string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Loc = strings.Trim(strings.TrimSpace(in.Loc), "/")
	name := path.Base(in.Loc)
	// 0.8.0: a room may open before its host has chosen what to play
	if in.Loc != "" && (strings.Contains(in.Loc, "..") || !watchMedia.MatchString(name)) {
		fail(w, 400, "choose a video or music file")
		return
	}
	nick := a.chatNick(c, in.Device)
	chanName := name
	if in.Loc == "" {
		name, chanName = "", c.Name
	}
	b := make([]byte, 6)
	rand.Read(b)
	h := a.chat()
	watchHub.Lock()
	h.mu.Lock()
	ch := watchChan(chanName, func(s string) bool {
		if h.members[s] != nil {
			return true
		}
		for _, rm := range watchHub.rooms {
			if rm.Chan == s {
				return true
			}
		}
		return false
	})
	h.topics[ch] = "Watching " + map[bool]string{true: name, false: "with " + c.Name}[name != ""] + " together"
	h.mu.Unlock()
	voice := "Watch: " + strings.TrimSuffix(chanName, path.Ext(chanName))
	if rr := []rune(voice); len(rr) > 60 {
		voice = string(rr[:60])
	}
	rm := &watchRoom{ID: hex.EncodeToString(b), Name: name, Loc: in.Loc, Chan: ch, Voice: voice, Host: nick, HostUser: c.Name,
		At: time.Now().UnixMilli(), Rate: 1, Created: time.Now().Unix(), Title: watchTitle(in.Title),
		members: map[string]*watchMember{}, banned: map[string]bool{}}
	rm.joinLocked(nick, c.Name)
	watchHub.rooms[rm.ID] = rm
	v := rm.view(nick)
	watchHub.Unlock()
	a.auditLog(c, "watch together", "room for "+map[bool]string{true: in.Loc, false: "(nothing chosen yet)"}[in.Loc != ""], true)
	writeJSON(w, 200, v)
}

// GET /api/watch/room?id=&device=&ver=&wait=1: the room (waits up to 20 s for a change after
// ver). Asking keeps the caller in it.
func (a *App) hWatchRoom(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	nick := a.chatNick(c, q.Get("device"))
	var ver int64
	for _, ch := range q.Get("ver") {
		if ch < '0' || ch > '9' {
			break
		}
		ver = ver*10 + int64(ch-'0')
	}
	watchHub.Lock()
	watchPruneLocked()
	rm := watchHub.rooms[q.Get("id")]
	if rm == nil {
		watchHub.Unlock()
		fail(w, 404, "this room has closed: everyone left")
		return
	}
	if rm.banned[nick] {
		watchHub.Unlock()
		fail(w, 403, rm.Host+", who hosts the room, removed you from it")
		return
	}
	rm.joinLocked(nick, c.Name)
	wake := watchHub.wake
	same := rm.Ver == ver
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
	rm = watchHub.rooms[q.Get("id")]
	if rm == nil {
		fail(w, 404, "this room has closed: everyone left")
		return
	}
	if rm.banned[nick] {
		fail(w, 403, rm.Host+", who hosts the room, removed you from it")
		return
	}
	if m := rm.members[nick]; m != nil {
		m.seen = time.Now()
		if ms, err := strconv.ParseInt(q.Get("seek"), 10, 64); err == nil && ms >= 0 {
			m.seekMs = min(ms, 10000)
		}
	}
	writeJSON(w, 200, rm.view(nick))
}

// POST /api/watch/ctl {id, device, op: play|pause|seek|leave|end, pos}: play, pause and seek
// are the host's; anyone may leave; the host may end the room for everyone.
func (a *App) hWatchCtl(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID, Device, Op string
		Pos            float64
		Loc            string  // op media (0.8.0)
		Rate           float64 // op rate (0.8.0)
		Nick           string  // ops host and kick (0.8.2): who
		Title          string  // op rename (0.8.2)
	}
	if !readJSON(w, r, &in) {
		return
	}
	nick := a.chatNick(c, in.Device)
	watchHub.Lock()
	defer watchHub.Unlock()
	rm := watchHub.rooms[in.ID]
	if rm == nil {
		fail(w, 404, "this room has closed")
		return
	}
	switch in.Op {
	case "leave":
		watchLeaveLocked(rm, nick)
		if !watchHasPeopleLocked(rm) {
			watchCloseLocked(rm)
		}
		watchWakeLocked(rm)
		okJSON(w)
		return
	case "play", "pause", "seek", "end", "media", "rate", "host", "kick", "rename":
	default:
		fail(w, 400, "unknown op")
		return
	}
	if nick != rm.Host {
		fail(w, 403, "only "+rm.Host+", who hosts the room, plays and pauses")
		return
	}
	// 0.8.2: the host names the room, hands the room to someone in it, or removes someone
	switch in.Op {
	case "rename":
		rm.Title = watchTitle(in.Title)
		watchWakeLocked(rm)
		writeJSON(w, 200, rm.view(nick))
		return
	case "host", "kick":
		m := rm.members[in.Nick]
		if m == nil {
			fail(w, 404, in.Nick+" is not in the room any more")
			return
		}
		if in.Nick == nick {
			fail(w, 400, "that is you")
			return
		}
		if in.Op == "host" && m.guest != "" {
			fail(w, 400, "guests cannot host the room")
			return
		}
		if in.Op == "host" {
			rm.Host, rm.HostUser = in.Nick, m.user
		} else if m.guest != "" {
			watchRemoveGuestLocked(a, rm, m.guest, "removed")
		} else {
			if rm.banned == nil {
				rm.banned = map[string]bool{}
			}
			rm.banned[in.Nick] = true
			watchLeaveLocked(rm, in.Nick)
		}
		watchWakeLocked(rm)
		a.auditLog(c, "watch together", in.Op+" "+in.Nick+" in "+rm.Chan, true)
		writeJSON(w, 200, rm.view(nick))
		return
	}
	if in.Op == "end" {
		watchCloseLocked(rm)
		watchWakeLocked(rm)
		okJSON(w)
		return
	}
	// 0.8.0: the host changes what plays (from the published folders), or the speed
	if in.Op == "media" {
		loc := strings.Trim(strings.TrimSpace(in.Loc), "/")
		name := path.Base(loc)
		if loc == "" || strings.Contains(loc, "..") || !watchMedia.MatchString(name) {
			fail(w, 400, "choose a video or music file")
			return
		}
		rm.Loc, rm.Name, rm.Pos, rm.Playing, rm.At, rm.Rate = loc, name, 0, false, time.Now().UnixMilli(), 1
		watchWakeLocked(rm)
		writeJSON(w, 200, rm.view(nick))
		return
	}
	now := time.Now().UnixMilli()
	if in.Op == "rate" {
		// the speed changes where the picture is now, on the shared clock, without a pause
		if rm.Playing && now > rm.At {
			rm.Pos += float64(now-rm.At) / 1000 * rm.Rate
		}
		if rm.At < now {
			rm.At = now
		}
		rm.Rate = max(0.25, min(4, in.Rate))
		if in.Rate == 0 {
			rm.Rate = 1
		}
		watchWakeLocked(rm)
		writeJSON(w, 200, rm.view(nick))
		return
	}
	if in.Pos < 0 {
		in.Pos = 0
	}
	if in.Op == "play" {
		rm.Playing = true
	} else if in.Op == "pause" {
		rm.Playing = false
	}
	// 0.8.2: playing (or a seek while playing) starts a moment from now, on every computer at once;
	// a pause holds everyone at the host's spot straight away
	rm.Pos, rm.At = in.Pos, now
	if rm.Playing {
		rm.At = now + watchLeadLocked(rm)
	}
	watchWakeLocked(rm)
	writeJSON(w, 200, rm.view(nick))
}

// watchChans: the chat channels the rooms use (only its room keeps one alive).
func watchChans() map[string]bool {
	watchHub.Lock()
	defer watchHub.Unlock()
	out := map[string]bool{}
	for _, r := range watchHub.rooms {
		out[r.Chan] = true
	}
	return out
}

// watchVoiceFor (0.8.2): the voice channel of the room this phone is in, so Mumla, opened from a
// room in the Android app, lands in the same channel as the room's computers (whose web page
// makes the channel by name). "" when the phone is in no room on this device.
func (a *App) watchVoiceFor(user, dev string) string {
	a.mu.Lock()
	name := ""
	if d := decode[DeviceRec](a.recGet("device", dev)); d != nil {
		name = strings.SplitN(d.Name, " (", 2)[0]
	}
	a.mu.Unlock()
	if name == "" {
		return ""
	}
	nick := user + "@" + strings.ReplaceAll(name, " ", "-") // as chatNick makes it
	watchHub.Lock()
	defer watchHub.Unlock()
	var best *watchRoom
	var seen time.Time
	for _, r := range watchHub.rooms {
		for n, m := range r.members {
			if strings.EqualFold(n, nick) && m.seen.After(seen) {
				best, seen = r, m.seen
			}
		}
	}
	if best == nil {
		return ""
	}
	return best.Voice
}
