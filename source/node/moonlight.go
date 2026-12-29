package main

// ---------- Moonlight (after 1.0.18; rooms after 1.0.19) ----------
//
// Play Together (play.go) needs only a browser on the guest's side. This activity trades that
// for less delay: the PC that shares runs Sunshine and the guests play in Moonlight, the two
// GameStream programs, so the picture is decoded and shown by a native program instead of a
// browser's video pipeline. Both are GPL-3.0, so they are installed from their own releases
// (deps.go) and only driven from here, never bundled or linked.
//
//	guest's page or applet ──join (the room's link; passed on to the PC)──▶ the PC's service
//	guest's Moonlight ◀══ UDP straight between them: picture, sound, controllers ══▶ Sunshine
//
// Someone makes a room on the PC they sit at and sends its link. In the Windows applet the
// guest presses Join: the applet starts Moonlight to pair with a PIN this service knows, then
// to play, with its low-delay settings. Elsewhere the guest adds the address in Moonlight and
// types the PIN it shows on the room's page. A room opens the router's ports for Sunshine and
// lets its guests in; its end closes them, forgets the guests and stops Sunshine.
//
// Sunshine's stock settings already are its lowest-delay ones (NVENC P1, AMF ultra low latency,
// one-frame rate control); what is set here is what differs: Intel's fastest preset, Xbox 360
// controllers, its web page for this PC only, and, unless switched on, no mouse and keyboard
// from players.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	moonGuest  = "Friend: "        // how Sunshine lists a room's guests
	moonDevice = "Action Tunnel: " // 1.0.19 paired the cluster's own PCs under this
	moonIdle   = 30 * time.Minute  // a room nobody is in ends
	moonMax    = 3                 // guests: with the PC's own controller, four players
)

var (
	moonTCP = []int{47984, 47989, 48010}
	moonUDP = []int{47998, 47999, 48000}

	// replaced by the tests
	moonOS        = runtime.GOOS == "windows"
	moonAPI       = "https://127.0.0.1:47990"
	moonService   = moonServiceWin
	moonStreaming = moonStreamingNow
	moonMap       = upnpMapKept
	moonUnmap     = upnpUnmap
	moonExtIP     = upnpExternalIP
	moonHTTP      = &http.Client{Timeout: 8 * time.Second,
		// Sunshine's page has a certificate it made itself; the address is always this PC
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

func sunshineExe() string { return programFilesPath(`Sunshine\sunshine.exe`) }

// moonState is what is kept (moonlight.json): Sunshine's sign-in and the router ports to close.
type moonState struct {
	User, Pass string
	OpenUntil  int64 // the router's ports were opened for a room that may last until then
	Desk       bool  // players may also use the mouse and keyboard
}

var moon struct {
	sync.Mutex
	loaded  bool
	st      moonState
	room    *moonRoom
	started bool // this app started Sunshine, so it also stops it
	extIP   string
}

// moonOp: one change to Sunshine at a time (starting it, its settings, the router's ports).
var moonOp sync.Mutex

type moonRoom struct {
	id, hash, token, url, warn, by, label string
	exp                                   int64
	tunnel                                bool
	idle                                  time.Time // someone was in it, or it was made
	guests                                map[string]*moonPlayer
	pairing                               string // the guest whose Moonlight is being let in
	pairEnd                               time.Time
	banned                                map[string]bool
}

type moonPlayer struct {
	sid, name, ip string
	cert          string // the name Sunshine keeps it under
	state, err    string // "" (joined), "pairing", "in"
	seen          time.Time
}

func (a *App) moonFile() string { return filepath.Join(a.dir, "moonlight.json") }

func (a *App) moonGet() moonState {
	moon.Lock()
	defer moon.Unlock()
	a.moonLoadLocked()
	return moon.st
}

func (a *App) moonLoadLocked() {
	if !moon.loaded {
		moon.loaded = true
		if b, err := os.ReadFile(a.moonFile()); err == nil {
			json.Unmarshal(b, &moon.st)
		}
	}
}

func (a *App) moonPut(f func(*moonState)) error {
	moon.Lock()
	defer moon.Unlock()
	a.moonLoadLocked()
	f(&moon.st)
	b, _ := json.Marshal(moon.st)
	tmp := a.moonFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.moonFile())
}

// ---------- Sunshine's own API ----------

var errMoonLogin = errors.New("Sunshine on this PC already has a sign-in of its own: type it once so Action Tunnel can pair players")

// sunCall asks Sunshine. A change needs a one-time token first (its guard against web pages);
// versions without one answer 404 there and take the change as it is.
func (a *App) sunCall(method, path string, body any) (map[string]any, error) {
	st := a.moonGet()
	do := func(method, path string, rd io.Reader, tok string) (int, map[string]any, error) {
		req, err := http.NewRequest(method, moonAPI+path, rd)
		if err != nil {
			return 0, nil, err
		}
		if st.User != "" {
			req.SetBasicAuth(st.User, st.Pass)
		}
		if rd != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("X-CSRF-Token", tok)
		}
		resp, err := moonHTTP.Do(req)
		if err != nil {
			return 0, nil, errors.New("Sunshine does not answer")
		}
		defer resp.Body.Close()
		m := map[string]any{}
		json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&m)
		return resp.StatusCode, m, nil
	}
	var rd io.Reader
	tok := ""
	if method != http.MethodGet {
		b, _ := json.Marshal(body)
		if body == nil {
			b = []byte("{}")
		}
		rd = bytes.NewReader(b)
		if code, m, err := do(http.MethodGet, "/api/csrf-token", nil, ""); err == nil && code == 200 {
			tok, _ = m["csrf_token"].(string)
		}
	}
	code, m, err := do(method, path, rd, tok)
	if err != nil {
		return nil, err
	}
	switch {
	case code == 401 || code == 307 || code == 302:
		return nil, errMoonLogin
	case code != 200:
		s, _ := m["error"].(string)
		if s == "" {
			s = "it answered " + strconv.Itoa(code)
		}
		return m, errors.New("Sunshine: " + s)
	}
	return m, nil
}

func sunUp() bool {
	c, err := net.DialTimeout("tcp", strings.TrimPrefix(moonAPI, "https://"), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func moonServiceWin(op string) error {
	if op == "stop" {
		return runOut(exec.Command("net", "stop", "SunshineService"))
	}
	return runOut(exec.Command("net", "start", "SunshineService"))
}

func sunWait(d time.Duration) error {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if sunUp() {
			return nil
		}
	}
	return errors.New("Sunshine did not start on this PC")
}

// moonReady starts Sunshine when it is not running, signs in to it and gives it the settings.
func (a *App) moonReady() error {
	moonOp.Lock()
	defer moonOp.Unlock()
	if runtime.GOOS == "windows" && sunshineExe() == "" {
		return errors.New("Sunshine is not installed on this PC")
	}
	if !sunUp() {
		if err := moonService("start"); err != nil && !sunUp() {
			return errors.New("cannot start Sunshine: " + err.Error())
		}
		if err := sunWait(25 * time.Second); err != nil {
			return err
		}
		moon.Lock()
		moon.started = true
		moon.Unlock()
	}
	if _, err := a.sunCall("GET", "/api/config", nil); err == errMoonLogin {
		// a new Sunshine has no sign-in yet and lets this PC choose the first
		old := a.moonGet()
		user, pass := "actiontunnel", randHex(16)
		if err := a.moonPut(func(s *moonState) { s.User, s.Pass = user, pass }); err != nil {
			return err
		}
		if _, err := a.sunCall("POST", "/api/password", map[string]string{"currentUsername": "", "currentPassword": "",
			"newUsername": user, "newPassword": pass, "confirmNewPassword": pass}); err != nil {
			a.moonPut(func(s *moonState) { s.User, s.Pass = old.User, old.Pass })
			return errMoonLogin
		}
	} else if err != nil {
		return err
	}
	return a.moonConfigure()
}

// moonConfigure writes the settings that differ from Sunshine's own and restarts it when one
// changed. What the owner set by hand stays.
func (a *App) moonConfigure() error {
	cfg, err := a.sunCall("GET", "/api/config", nil)
	if err != nil {
		return err
	}
	for _, k := range []string{"status", "platform", "version", "update_defaults"} { // answers, not settings
		delete(cfg, k)
	}
	changed := false
	set := func(k, v string, force bool) {
		old, has := cfg[k]
		if fmt.Sprint(old) != v && (force || !has) {
			cfg[k], changed = v, true
		}
	}
	onOff := map[bool]string{true: "enabled", false: "disabled"}[a.moonGet().Desk]
	set("mouse", onOff, true)
	set("keyboard", onOff, true)
	set("origin_web_ui_allowed", "pc", false)
	set("qsv_preset", "veryfast", false)
	if moonOS {
		set("gamepad", "x360", false)
		if vigemInstalled() {
			set("gamepad_driver", "vigembus", false)
		}
	}
	if !changed {
		return nil
	}
	if moonStreaming() {
		return errors.New("someone is playing: this change waits until they stop")
	}
	if _, err := a.sunCall("POST", "/api/config", cfg); err != nil {
		return err
	}
	a.sunCall("POST", "/api/restart", nil) // it may go before it answers
	// the old one may answer a moment longer: wait until it has gone, then for the new one
	for end := time.Now().Add(6 * time.Second); sunUp() && time.Now().Before(end); time.Sleep(40 * time.Millisecond) {
	}
	if sunWait(10*time.Second) != nil {
		moonService("start")
	}
	return sunWait(20 * time.Second)
}

var moonUDPLine = regexp.MustCompile(`[:.]47998\s`)

// moonStreamingNow: Sunshine holds its video port only while someone plays.
func moonStreamingNow() bool {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("netstat", "-an", "-p", "UDP")
		hideWindow(cmd)
		out, _ := cmd.Output()
		return moonUDPLine.Match(out)
	}
	for _, f := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte(fmt.Sprintf(":%04X ", 47998))) {
			return true
		}
	}
	return false
}

// ---------- pairing ----------

type moonClient struct {
	Name, UUID string
}

func (a *App) moonClients() ([]moonClient, error) {
	m, err := a.sunCall("GET", "/api/clients/list", nil)
	if err != nil {
		return nil, err
	}
	out := []moonClient{}
	l, _ := m["named_certs"].([]any)
	for _, x := range l {
		if c, ok := x.(map[string]any); ok {
			n, _ := c["name"].(string)
			u, _ := c["uuid"].(string)
			out = append(out, moonClient{n, u})
		}
	}
	return out, nil
}

// sunPending: the players waiting for their PIN, by Sunshine's id. ok is false on versions
// that keep no list (one player at a time, no id).
func (a *App) sunPending() (l []map[string]any, ok bool) {
	m, err := a.sunCall("GET", "/api/pin", nil)
	if err != nil {
		return nil, false
	}
	p, ok := m["pairings"].([]any)
	for _, x := range p {
		if c, is := x.(map[string]any); is {
			l = append(l, c)
		}
	}
	return l, ok
}

func (a *App) sunPin(id, pin, name string) bool {
	in := map[string]string{"pin": pin, "name": name}
	if id != "" {
		in["pairing_id"] = id
	}
	m, err := a.sunCall("POST", "/api/pin", in)
	ok, _ := m["status"].(bool)
	return err == nil && ok
}

func moonPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%04d", n.Int64())
}

// moonPair waits for a guest's Moonlight to ask with this PIN and lets it in. A PIN is never
// tried on a player who was already waiting; one who asks meanwhile without knowing it fails
// the pairing's own check.
func (a *App) moonPair(rm *moonRoom, g *moonPlayer, pin string, seen map[string]bool) {
	set := func(st, e string) bool {
		moon.Lock()
		defer moon.Unlock()
		if rm.pairing == g.sid {
			rm.pairing = ""
		}
		g.state, g.err = st, e
		return moon.room == rm && rm.guests[g.sid] == g
	}
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(400 * time.Millisecond) {
		moon.Lock()
		gone := moon.room != rm || rm.guests[g.sid] != g
		moon.Unlock()
		if gone {
			return
		}
		ok := false
		if l, listed := a.sunPending(); !listed {
			ok = a.sunPin("", pin, g.cert)
		} else {
			for _, p := range l {
				id, _ := p["id"].(string)
				if id == "" || seen[id] || ok {
					continue
				}
				seen[id] = true
				ok = a.sunPin(id, pin, g.cert)
			}
		}
		if ok {
			logf("moonlight: %s is in", g.name)
			if !set("in", "") { // the room ended or they were removed meanwhile
				a.moonForget(func(n string) bool { return n == g.cert })
			}
			return
		}
	}
	set("", "Moonlight did not reach the PC in time. Press Join to try again.")
}

// moonForget unpairs the players whose name in Sunshine passes.
func (a *App) moonForget(which func(name string) bool) {
	cl, err := a.moonClients()
	if err != nil {
		return
	}
	for _, c := range cl {
		if which(c.Name) {
			a.sunCall("POST", "/api/clients/unpair", map[string]string{"uuid": c.UUID})
		}
	}
}

func moonOurs(n string) bool {
	return strings.HasPrefix(n, moonGuest) || strings.HasPrefix(n, moonDevice)
}

// ---------- the router, for players outside ----------

func (a *App) moonOpen(d time.Duration) error {
	moonOp.Lock()
	defer moonOp.Unlock()
	// remembered first: a restart in between still closes them
	if err := a.moonPut(func(s *moonState) { s.OpenUntil = time.Now().Add(d).Unix() }); err != nil {
		return err
	}
	fails := func(err error) error {
		a.moonUnmapAll()
		if strings.Contains(err.Error(), "718") {
			return errors.New("the router already sends Moonlight's ports to another device; only one PC of a home can have a Moonlight room open to the internet")
		}
		return errors.New("the router did not open the ports: " + err.Error())
	}
	for _, p := range moonTCP {
		if err := moonMap(p, p, "TCP", "Action Tunnel Moonlight"); err != nil {
			return fails(err)
		}
	}
	for _, p := range moonUDP {
		if err := moonMap(p, p, "UDP", "Action Tunnel Moonlight"); err != nil {
			return fails(err)
		}
	}
	ip, err := moonExtIP()
	if err != nil || !publicIPv4(ip) {
		a.moonUnmapAll()
		return errors.New("this network has no public address of its own (the provider shares one), so guests outside cannot reach it")
	}
	moon.Lock()
	moon.extIP = ip
	moon.Unlock()
	return nil
}

func (a *App) moonUnmapAll() {
	var wg sync.WaitGroup
	un := func(p int, proto string) { defer wg.Done(); moonUnmap(p, proto) }
	wg.Add(len(moonTCP) + len(moonUDP))
	for _, p := range moonTCP {
		go un(p, "TCP")
	}
	for _, p := range moonUDP {
		go un(p, "UDP")
	}
	wg.Wait()
	moon.Lock()
	moon.extIP = ""
	moon.Unlock()
	a.moonPut(func(s *moonState) { s.OpenUntil = 0 })
}

// moonAtStart: ports left open by a stop in the middle of a room, which is gone now.
func (a *App) moonAtStart() {
	if a.moonGet().OpenUntil == 0 {
		return
	}
	moonOp.Lock()
	defer moonOp.Unlock()
	a.moonUnmapAll()
	if sunUp() {
		a.moonForget(moonOurs)
	}
}

// ---------- the room ----------

func (a *App) moonCreate(by, label, tunnel string, hours float64) (*moonRoom, error) {
	moon.Lock()
	have := moon.room != nil
	moon.Unlock()
	if have {
		return nil, errors.New("this PC already has a Moonlight room: end it first")
	}
	if err := a.moonReady(); err != nil {
		return nil, err
	}
	a.moonForget(moonOurs) // guests of a room that did not end properly
	if !(hours > 0) {
		hours = 4
	}
	d := time.Duration(min(hours, 24) * float64(time.Hour))
	base, _ := a.guestBase()
	warn := []string{}
	viaTun := false
	if p := normalizeDropTunnelProvider(tunnel); p != dropTunnelNone && p != "" {
		if u, err := a.ensureGuestTunnel("play", p); err == nil {
			base, viaTun = u, true
		} else {
			warn = append(warn, "The zero-account tunnel did not start ("+err.Error()+"), so this link uses the cluster's internet name.")
		}
	}
	if err := a.moonOpen(d); err != nil {
		warn = append(warn, "Only guests on your home network can join: "+err.Error()+". Play Together works for the others.")
	}
	if base == "" {
		warn = append(warn, "This cluster has no internet address yet, so the link only works at home.")
	}
	tok := randHex(24)
	sum := sha256.Sum256([]byte(tok))
	rm := &moonRoom{id: randHex(6), token: tok, hash: hex.EncodeToString(sum[:]), by: by, label: label, exp: time.Now().Add(d).Unix(),
		tunnel: viaTun, warn: strings.Join(warn, " "), idle: time.Now(), guests: map[string]*moonPlayer{}, banned: map[string]bool{}}
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if base != "" {
		rm.url = base + "/guest/moon?n=" + self + "#" + tok
	}
	moon.Lock()
	defer moon.Unlock()
	if moon.room != nil { // made twice at once: the first stands
		return nil, errors.New("this PC already has a Moonlight room: end it first")
	}
	moon.room = rm
	return rm, nil
}

func (a *App) moonWatch(rm *moonRoom) {
	for {
		time.Sleep(20 * time.Second)
		moon.Lock()
		gone := moon.room != rm
		moon.Unlock()
		if gone {
			return
		}
		if why := moonOver(rm, time.Now(), moonStreaming()); why != "" {
			a.moonEnd(rm, why)
			return
		}
	}
}

// moonOver: why a room should end now, "" while it goes on.
func moonOver(rm *moonRoom, now time.Time, playing bool) string {
	moon.Lock()
	defer moon.Unlock()
	if playing {
		rm.idle = now
	}
	for sid, g := range rm.guests {
		if now.Sub(g.seen) < time.Minute {
			rm.idle = now
		} else if g.state == "" && now.Sub(g.seen) > 5*time.Minute { // closed the page before getting in
			delete(rm.guests, sid)
		}
	}
	switch {
	case rm.exp <= now.Unix():
		return "its time ran out"
	case now.Sub(rm.idle) > moonIdle:
		return "nobody was in it"
	}
	return ""
}

// moonEnd ends a room: whoever plays drops out, the guests are forgotten, the router's ports
// close, and Sunshine stops when it was started from here.
func (a *App) moonEnd(rm *moonRoom, why string) {
	moon.Lock()
	if moon.room != rm {
		moon.Unlock()
		return
	}
	moon.room = nil
	moon.Unlock()
	moonOp.Lock()
	defer moonOp.Unlock()
	a.moonForget(moonOurs)
	if a.moonGet().OpenUntil > 0 {
		a.moonUnmapAll()
	}
	moon.Lock()
	ours := moon.started
	moon.started = false
	moon.Unlock()
	if ours { // this cuts the streams as well; a restart first would race it
		moonService("stop")
	} else {
		a.moonDrop()
	}
	logf("moonlight: the room ended (%s)", why)
}

// moonDrop ends the streams that are on: unpairing alone only stops the next one. Sunshine has
// no way to end one player's, so the others come back in by themselves or with Join.
func (a *App) moonDrop() {
	if moonStreaming() {
		a.sunCall("POST", "/api/restart", nil)
	}
}

// ---------- the host's page ----------

// GET /api/moonlight: what this PC has, and its room.
func (a *App) hMoon(w http.ResponseWriter, r *http.Request, c *Ctx) {
	vi, _, _, _ := a.depState(depByID("vigembus"))
	m := map[string]any{"ok": moonOS, "sunshine": sunshineExe() != "" || !(runtime.GOOS == "windows"), "vigem": vi, "desk": a.moonGet().Desk}
	moon.Lock()
	if rm := moon.room; rm != nil {
		gs := []map[string]any{}
		for _, g := range rm.guests {
			gs = append(gs, map[string]any{"sid": g.sid, "name": g.name, "in": g.state == "in"})
		}
		sort.Slice(gs, func(i, j int) bool { return gs[i]["name"].(string) < gs[j]["name"].(string) })
		m["room"] = map[string]any{"url": rm.url, "token": rm.token, "warn": rm.warn, "exp": rm.exp, "label": rm.label, "guests": gs, "max": moonMax}
	}
	has := moon.room != nil
	moon.Unlock()
	if has {
		m["playing"] = moonStreaming()
	}
	writeJSON(w, 200, m)
}

// POST /api/moonlight {action}: "create", "end", "remove", "desk", "login".
func (a *App) hMoonDo(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Action, Label, Tunnel, SID, User, Pass string
		Hours                                  float64
		Desk                                   bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !moonOS {
		fail(w, 400, "Moonlight rooms are made on a Windows PC")
		return
	}
	bad := func(err error) bool {
		if err == nil {
			return false
		}
		if err == errMoonLogin {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "login": true})
		} else {
			fail(w, 400, err.Error())
		}
		return true
	}
	moon.Lock()
	rm := moon.room
	moon.Unlock()
	audit := func(what string) { a.auditLog(c, "moonlight", what, true) }
	switch in.Action {
	case "create":
		label := strings.TrimSpace(in.Label)
		if rl := []rune(label); len(rl) > 60 {
			label = string(rl[:60])
		}
		n, err := a.moonCreate(c.Name, label, in.Tunnel, in.Hours)
		if bad(err) {
			return
		}
		go a.moonWatch(n)
		audit("made a room")
	case "end":
		if rm != nil {
			a.moonEnd(rm, c.Name+" ended it")
			audit("ended the room")
		}
	case "remove":
		moon.Lock()
		var g *moonPlayer
		if rm != nil {
			if g = rm.guests[in.SID]; g != nil {
				delete(rm.guests, in.SID)
				rm.banned[in.SID], rm.banned[g.ip+"|"+g.name] = true, true
			}
		}
		moon.Unlock()
		if g == nil {
			fail(w, 404, "that guest is not here any more")
			return
		}
		if g.state == "in" {
			a.moonForget(func(n string) bool { return n == g.cert })
			a.moonDrop()
		}
		audit("removed " + g.name)
	case "desk":
		old := a.moonGet().Desk
		if bad(a.moonPut(func(s *moonState) { s.Desk = in.Desk })) {
			return
		}
		if rm != nil { // else it is set when the next room is made
			if err := a.moonReady(); err != nil {
				a.moonPut(func(s *moonState) { s.Desk = old })
				bad(err)
				return
			}
		}
		audit("mouse and keyboard of players: " + strconv.FormatBool(in.Desk))
	case "login":
		old := a.moonGet()
		if bad(a.moonPut(func(s *moonState) { s.User, s.Pass = in.User, in.Pass })) {
			return
		}
		if _, err := a.sunCall("GET", "/api/config", nil); err != nil {
			a.moonPut(func(s *moonState) { s.User, s.Pass = old.User, old.Pass })
			if err == errMoonLogin {
				err = errors.New("Sunshine did not take that name and password")
			}
			bad(err)
			return
		}
	default:
		fail(w, 400, "no such action")
		return
	}
	okJSON(w)
}

// ---------- the guest's page ----------

// GET /guest/moon: the page a room's link opens (no sign-in).
func (a *App) hMoonGuestPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/moon-guest.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

// /api/guest/moon/{op}?n=<PC> (no sign-in): the guest page's calls, answered by the PC that
// shares (passed on to it when the guest reached another device of the cluster).
func (a *App) hGuestMoon(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	target := r.URL.Query().Get("n")
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if target != "" && target != self {
		a.wgForward(w, r, target, "/api/peer/mguest/"+r.PathValue("op"), clientIP(r))
		return
	}
	a.moonServe(w, r, r.PathValue("op"), clientIP(r))
}

func (a *App) hPeerMoonGuest(w http.ResponseWriter, r *http.Request) {
	ip := r.Header.Get("X-AT-Client")
	if net.ParseIP(ip) == nil {
		ip = clientIP(r)
	}
	a.moonServe(w, r, r.PathValue("op"), ip)
}

// moonAddrs: where a guest's Moonlight finds this PC, the likeliest first. A guest who comes
// from the home network, or from the router's own public address, is at home.
func moonAddrs(ip, ext string) []string {
	home := ownIPv4s()
	if len(home) > 4 {
		home = home[:4]
	}
	if ext == "" {
		return home
	}
	p := net.ParseIP(ip)
	if ip == ext || p != nil && !p.IsLoopback() && privateIP(ip) {
		return append(home, ext)
	}
	return append([]string{ext}, home...)
}

const moonGone = "This Moonlight room has ended, or the link is not complete."

func (a *App) moonServe(w http.ResponseWriter, r *http.Request, op, ip string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST")
		return
	}
	var in struct{ Token, SID, Name, PIN string }
	if !readJSON(w, r, &in) {
		return
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(in.Token)))
	a.mu.Lock()
	host := a.node.Name
	a.mu.Unlock()
	moon.Lock()
	defer moon.Unlock()
	rm := moon.room
	if rm == nil || rm.exp <= time.Now().Unix() || rm.hash != hex.EncodeToString(sum[:]) {
		fail(w, 410, moonGone)
		return
	}
	if rm.banned[in.SID] {
		fail(w, 403, "The host removed you from this room.")
		return
	}
	g := rm.guests[in.SID]
	if g != nil {
		g.seen = time.Now()
	}
	state := func() {
		busy := rm.pairing != "" && rm.pairing != g.sid && time.Now().Before(rm.pairEnd)
		writeJSON(w, 200, map[string]any{"sid": g.sid, "name": g.name, "host": host, "label": rm.label, "state": g.state, "error": g.err,
			"busy": busy, "addrs": moonAddrs(ip, moon.extIP), "exp": rm.exp})
	}
	// startPair: g is the one whose Moonlight is let in now; one at a time, or a PIN could be
	// tried on another guest's
	startPair := func() bool {
		if rm.pairing != "" && rm.pairing != g.sid && time.Now().Before(rm.pairEnd) {
			fail(w, 409, "Someone else is just joining. Try again in a moment.")
			return false
		}
		rm.pairing, rm.pairEnd = g.sid, time.Now().Add(65*time.Second)
		return true
	}
	if op != "info" && op != "join" && g == nil {
		fail(w, 404, "You are not in this room any more. Join again.")
		return
	}
	switch op {
	case "info":
		writeJSON(w, 200, map[string]any{"host": host, "label": rm.label, "full": g == nil && len(rm.guests) >= moonMax})
	case "join":
		if g == nil {
			if len(rm.guests) >= moonMax {
				fail(w, 409, "This room is full ("+strconv.Itoa(moonMax)+" guests).")
				return
			}
			name := strings.TrimSuffix(guestName(in.Name), " (guest)")
			if rm.banned[ip+"|"+name] {
				fail(w, 403, "The host removed you from this room.")
				return
			}
			sid := randHex(16)
			g = &moonPlayer{sid: sid, name: name, ip: ip, seen: time.Now(), cert: moonGuest + name + " " + sid[:6]}
			rm.guests[sid] = g
			logf("moonlight: %s joined the room from %s", name, ip)
		}
		state()
	case "room":
		state()
	case "pair": // the applet: its Moonlight asks with the PIN given here
		if g.state == "pairing" {
			fail(w, 409, "Already joining.")
			return
		}
		if !startPair() {
			return
		}
		g.state, g.err = "pairing", ""
		old := g.cert
		g.cert = moonGuest + g.name + " " + randHex(3)
		pin := moonPIN()
		moon.Unlock()
		a.moonForget(func(n string) bool { return n == old }) // the same guest, pairing anew
		seen := map[string]bool{}
		l, _ := a.sunPending()
		for _, p := range l {
			id, _ := p["id"].(string)
			seen[id] = true
		}
		moon.Lock()
		go a.moonPair(rm, g, pin, seen)
		writeJSON(w, 200, map[string]any{"pin": pin})
	case "pin": // by hand: the PIN their Moonlight shows
		if !moonPINre.MatchString(in.PIN) {
			fail(w, 400, "The PIN is the 4 digits Moonlight shows.")
			return
		}
		if g.state == "pairing" || !startPair() {
			if g.state == "pairing" {
				fail(w, 409, "Already joining.")
			}
			return
		}
		cert := g.cert
		moon.Unlock()
		err := a.moonByHand(in.PIN, cert, ip)
		moon.Lock()
		rm.pairing = ""
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		g.state, g.err = "in", ""
		if moon.room != rm || rm.guests[g.sid] != g {
			go a.moonForget(func(n string) bool { return n == cert })
			fail(w, 410, moonGone)
			return
		}
		logf("moonlight: %s is in", g.name)
		state()
	case "leave":
		delete(rm.guests, g.sid)
		cert := g.cert
		if g.state == "in" {
			go a.moonForget(func(n string) bool { return n == cert })
		}
		okJSON(w)
	default:
		fail(w, 404, "no such call")
	}
}

// moonByHand gives Sunshine the PIN a guest read off their Moonlight.
func (a *App) moonByHand(pin, cert, ip string) error {
	id := ""
	if l, listed := a.sunPending(); listed {
		for _, p := range l {
			pid, _ := p["id"].(string)
			if ad, _ := p["address"].(string); len(l) == 1 || ad == ip {
				id = pid
			}
		}
		if len(l) == 0 {
			return errors.New("Moonlight is not asking to join yet. Click this PC in Moonlight, then type the PIN it shows.")
		}
		if id == "" {
			return errors.New("Two people are joining at once. Close the PIN window in Moonlight, wait a moment and try again.")
		}
	}
	if !a.sunPin(id, pin, cert) {
		return errors.New("That PIN was not right. Click this PC in Moonlight again for a new one.")
	}
	return nil
}

var moonPINre = regexp.MustCompile(`^\d{4}$`)

// ---------- installing Sunshine ----------

func (a *App) installSunshine() (string, error) {
	const id = "sunshine"
	if runtime.GOOS != "windows" {
		return "", errors.New("this program is for Windows")
	}
	depStep(id, "Finding the newest release")
	u, err := ghLatestAsset("LizardByte/Sunshine", func(n string) bool {
		return strings.HasSuffix(n, "-installer.msi") && strings.Contains(n, runtime.GOARCH)
	})
	if err != nil {
		return "", err
	}
	f, err := a.downloadTo(id, u, "sunshine.msi")
	if err != nil {
		return "", errors.New("cannot download Sunshine: " + err.Error())
	}
	defer os.Remove(f)
	depStep(id, "Checking the installer's signature")
	if err := verifyAuthenticode(f); err != nil {
		return "", errors.New("refused the Sunshine installer: " + err.Error())
	}
	depStep(id, "Installing Sunshine")
	if err := runOut(exec.Command("msiexec", "/i", f, "/quiet", "/norestart")); err != nil && !msiRebootOnly(err) {
		return "", errors.New("the Sunshine installer failed: " + err.Error())
	}
	if sunshineExe() == "" {
		return "", errors.New("the installer ended but Sunshine is not there")
	}
	// it runs only while there is a room: Action Tunnel starts it
	runOut(exec.Command("sc", "config", "SunshineService", "start=", "demand"))
	moon.Lock()
	moon.started = true // the installer started it
	moon.Unlock()
	// at once: until it has a sign-in, any program on this PC could choose one
	if err := sunWait(25 * time.Second); err == nil {
		if err := a.moonReady(); err != nil {
			logf("moonlight: Sunshine is installed, but: %v", err)
		}
	}
	return "Sunshine is installed.", nil
}

// moonTunnelNeeded: the room's link goes through this PC's zero-account tunnel.
func moonTunnelNeeded() bool {
	moon.Lock()
	defer moon.Unlock()
	return moon.room != nil && moon.room.tunnel
}
