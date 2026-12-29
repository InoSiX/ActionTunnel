package main

// ---------- Moonlight (after 1.0.18): a second way to play together ----------
//
// Play Together (play.go) needs only a browser on the friend's side. This activity trades that
// for less delay: the PC that shares runs Sunshine and the other PC plays in Moonlight, the two
// GameStream programs, so the picture is decoded and shown by a native program instead of a
// browser's video pipeline. Both are GPL-3.0, so they are installed from their own releases
// when someone asks (deps.go) and only driven from here, never bundled or linked.
//
//	Moonlight ◀══ UDP straight between the two PCs: picture, sound, controllers ══▶ Sunshine
//	Action Tunnel only starts the two, pairs them (the PIN is typed by nobody), picks the
//	fastest address between them and gives Moonlight its low-delay settings. It is never in
//	the path of the picture or the controller.
//
// Sunshine's stock settings already are its lowest-delay ones (NVENC P1, AMF ultra low latency,
// one-frame rate control); what is set here is what differs: Intel's fastest preset, Xbox 360
// controllers, its web page for this PC only, and, unless switched off, no mouse and keyboard
// from players. Sunshine runs only while it is used: started for a game, stopped after 30 quiet
// minutes, when it was this app that started it.

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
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
	moonPort    = 47989 // GameStream's fixed ports: Moonlight counts the others from this one
	moonGuest   = "Friend: "
	moonDevice  = "Action Tunnel: "
	moonIdle    = 30 * time.Minute
	moonMaxOpen = 12 * time.Hour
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
	moonDialPort  = strconv.Itoa(moonPort)
	moonHTTP      = &http.Client{Timeout: 8 * time.Second,
		// Sunshine's page has a certificate it made itself; the address is always this PC
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

func sunshineExe() string  { return programFilesPath(`Sunshine\sunshine.exe`) }
func moonlightExe() string { return programFilesPath(`Moonlight Game Streaming\Moonlight.exe`) }

// moonState is what is kept (moonlight.json): Sunshine's sign-in and the router ports to close.
type moonState struct {
	User, Pass string
	OpenUntil  int64 // the router's ports are open for players outside, until then
	Desk       bool  // players may also use the mouse and keyboard
}

var moon struct {
	sync.Mutex
	loaded  bool
	st      moonState
	job     map[string]*moonPairJob
	started bool // this app started Sunshine, so it also stops it
	extIP   string
	ticking bool
	idle    time.Time
}

// moonOp: one change to Sunshine at a time (starting it, its settings, the router's ports).
var moonOp sync.Mutex

type moonPairJob struct {
	State, Error string // "waiting", "done", "error"
	at           time.Time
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
	moon.Lock()
	moon.idle = time.Now()
	if !moon.ticking {
		moon.ticking = true
		go a.moonTick()
	}
	moon.Unlock()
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

// moonTick runs while Sunshine is used: it closes the router's ports when their time is up and
// stops Sunshine after a quiet while. It ends with Sunshine.
func (a *App) moonTick() {
	for {
		time.Sleep(time.Minute)
		if a.moonTickOnce(time.Now()) {
			return
		}
	}
}

func (a *App) moonTickOnce(now time.Time) (done bool) {
	st := a.moonGet()
	if st.OpenUntil > 0 && st.OpenUntil <= now.Unix() {
		a.moonClose()
		st.OpenUntil = 0
	}
	busy := moonStreaming()
	moonOp.Lock()
	defer moonOp.Unlock()
	moon.Lock()
	if busy || st.OpenUntil > 0 {
		moon.idle = now
	}
	quiet, ours := now.Sub(moon.idle) > moonIdle, moon.started
	if !quiet {
		moon.Unlock()
		return false
	}
	moon.ticking, moon.started = false, false
	moon.Unlock()
	if ours {
		logf("moonlight: nobody played for %s, stopping Sunshine", moonIdle)
		moonService("stop")
	}
	return true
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

// moonPair waits for one of the cluster's PCs to ask with this PIN and lets it in. A PIN is
// never tried on a player who was already waiting; one who asks meanwhile without knowing it
// fails the pairing's own check.
func (a *App) moonPair(name, pin string, seen map[string]bool, j *moonPairJob) {
	set := func(st, e string) {
		moon.Lock()
		j.State, j.Error = st, e
		moon.Unlock()
	}
	for end := time.Now().Add(75 * time.Second); time.Now().Before(end); time.Sleep(400 * time.Millisecond) {
		l, listed := a.sunPending()
		if !listed {
			if a.sunPin("", pin, name) {
				set("done", "")
				return
			}
			continue
		}
		for _, p := range l {
			id, _ := p["id"].(string)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if a.sunPin(id, pin, name) {
				logf("moonlight: paired %s", name)
				set("done", "")
				return
			}
		}
	}
	set("error", "Moonlight did not ask to pair in time: check that both PCs can reach each other")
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
			return errors.New("the router already sends Moonlight's ports to another device; only one PC at a time can be open to the internet")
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
		return errors.New("this network has no public address of its own (the provider shares one), so players outside cannot reach it directly; use Play Together for them")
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

// moonClose closes the ports and forgets the friends: they were let in for this time only.
func (a *App) moonClose() {
	moonOp.Lock()
	defer moonOp.Unlock()
	a.moonUnmapAll()
	if cl, err := a.moonClients(); err == nil {
		for _, c := range cl {
			if strings.HasPrefix(c.Name, moonGuest) {
				a.sunCall("POST", "/api/clients/unpair", map[string]string{"uuid": c.UUID})
			}
		}
	}
	logf("moonlight: closed to the internet")
}

// moonAtStart: ports left open by a stop in the middle of a game. While their time runs they
// are opened again (the router's lease needs renewing), else closed.
func (a *App) moonAtStart() {
	st := a.moonGet()
	if st.OpenUntil == 0 {
		return
	}
	left := time.Until(time.Unix(st.OpenUntil, 0))
	if left > 0 && a.moonReady() == nil && a.moonOpen(left) == nil {
		return
	}
	a.moonReady()
	a.moonClose()
}

// ---------- the PC that plays ----------

type moonPath struct {
	Addr string  `json:"addr"`
	MS   float64 `json:"ms"` // round trip
	Home bool    `json:"home"`
}

// moonProbe finds the address of the sharing PC that answers fastest from here.
func moonProbe(addrs []string) []moonPath {
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := []moonPath{}
	for i, ad := range addrs {
		ip := net.ParseIP(ad)
		if i >= 12 || ip == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			best := time.Duration(-1)
			for range 3 {
				t := time.Now()
				c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), moonDialPort), 1500*time.Millisecond)
				if err != nil {
					if best < 0 {
						return
					}
					continue
				}
				d := time.Since(t)
				c.Close()
				if best < 0 || d < best {
					best = d
				}
			}
			ms := float64(best.Microseconds()) / 1000
			mu.Lock()
			out = append(out, moonPath{ip.String(), ms, !publicIPv4(ip.String()) && ms < 12})
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Home != out[j].Home {
			return out[i].Home
		}
		return out[i].MS < out[j].MS
	})
	return out
}

type moonStream struct {
	Addr           string
	Home           bool
	Width, Height  int
	FPS, Kbps      int // 0 = by the connection
	Even, Stats    bool
	HostSound, HDR bool
	Window         bool
}

// moonArgs: Moonlight's command line. Least delay: each picture is shown the moment it is
// decoded (no V-sync, no frame pacing), at 120 pictures a second at home, where a picture also
// waits half as long for its turn; 60 and a gentle bitrate outside, where a queue in the
// connection costs far more than that.
func moonArgs(s moonStream) []string {
	fps, kbps := 60, 15000
	if s.Home {
		fps, kbps = 120, 50000
	}
	fps, kbps = clampInt(s.FPS, 30, 240, fps), clampInt(s.Kbps, 1000, 150000, kbps)
	w, h := clampInt(s.Width, 640, 3840, 1920), clampInt(s.Height, 360, 2160, 1080)
	tog := func(on bool, n string) string {
		if on {
			return "--" + n
		}
		return "--no-" + n
	}
	mode := "fullscreen"
	if s.Window {
		mode = "windowed"
	}
	return []string{"stream", s.Addr, "Desktop", "--resolution", fmt.Sprintf("%dx%d", w, h), "--fps", strconv.Itoa(fps),
		"--bitrate", strconv.Itoa(kbps), "--display-mode", mode, tog(s.Even, "vsync"), tog(s.Even, "frame-pacing"),
		"--audio-config", "stereo", tog(s.HostSound, "audio-on-host"), tog(s.Stats, "performance-overlay"), tog(s.HDR, "hdr"),
		"--multi-controller", "--no-game-optimization", "--no-quit-after"}
}

// moonLaunch starts Moonlight on the desktop of the person at this PC.
var moonLaunch = func(a *App, args []string) error {
	exe := moonlightExe()
	if exe == "" {
		return errors.New("Moonlight is not installed on this PC")
	}
	if !a.helper.connected() {
		return errors.New("nobody is signed in to this PC's desktop, or the Action Tunnel tray app is not running there")
	}
	// no argument holds a space or a quote: addresses are parsed, the rest is ours
	a.helper.add(HelperCmd{Type: "launch", Exe: exe, Cmd: `"` + exe + `" ` + strings.Join(args, " ")})
	return nil
}

// moonEndPairing closes the Moonlight window that did the pairing: it stays on "Pairing
// completed" until someone presses OK.
func moonEndPairing() {
	if runtime.GOOS != "windows" {
		return
	}
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq Moonlight.exe", "/FO", "CSV", "/NH")
	hideWindow(cmd)
	out, _ := cmd.Output()
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, `","`)
		if len(f) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(f[1])
		if _, line, err := procCmdline(pid); err == nil && strings.Contains(line, " pair ") {
			killProc(pid)
		}
	}
}

// ---------- the page's calls ----------

// GET /api/moonlight: what this PC has and who may play.
func (a *App) hMoon(w http.ResponseWriter, r *http.Request, c *Ctx) {
	st := a.moonGet()
	m := map[string]any{"ok": moonOS, "sunshine": sunshineExe() != "", "moonlight": moonlightExe() != "", "desktop": a.helper.connected(),
		"desk": st.Desk, "openUntil": st.OpenUntil, "addrs": ownIPv4s(), "up": false}
	vi, _, _, _ := a.depState(depByID("vigembus"))
	m["vigem"] = vi
	moon.Lock()
	if moon.extIP != "" {
		m["ip"] = moon.extIP
		m["addrs"] = append(ownIPv4s(), moon.extIP)
	}
	jobs := map[string]any{}
	for id, j := range moon.job {
		jobs[id] = map[string]string{"state": j.State, "error": j.Error}
	}
	moon.Unlock()
	m["jobs"] = jobs
	if sunUp() {
		m["up"] = true
		if cl, err := a.moonClients(); err == errMoonLogin {
			m["login"] = st.User != "" // no sign-in kept yet: it is made when first used
		} else if err == nil {
			l := []map[string]any{}
			for _, x := range cl {
				l = append(l, map[string]any{"name": x.Name, "uuid": x.UUID})
			}
			m["clients"] = l
			m["streaming"] = moonStreaming()
			if p, ok := a.sunPending(); ok {
				w := []map[string]any{}
				for _, x := range p {
					w = append(w, map[string]any{"id": x["id"], "name": x["name"], "address": x["address"]})
				}
				m["waiting"] = w
			}
		}
	}
	writeJSON(w, 200, m)
}

var moonPINre = regexp.MustCompile(`^\d{4}$`)

// POST /api/moonlight {action}: "ready", "pair", "friend", "unpair", "open", "close", "desk",
// "login" and "stop" on the PC that shares; "probe", "join" and "play" on the PC that plays.
func (a *App) hMoonDo(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Action, Name, PIN, ID, UUID string
		User, Pass                  string
		Addrs                       []string
		Hours                       float64
		Desk, Again                 bool
		moonStream
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !moonOS {
		fail(w, 400, "Moonlight is used between Windows PCs here: choose a Windows PC")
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
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, in.Name))
	if rl := []rune(name); len(rl) > 25 {
		name = string(rl[:25]) // Sunshine takes 128 bytes, the prefix included
	}
	audit := func(what string) { a.auditLog(c, "moonlight", what, true) }
	switch in.Action {
	case "ready":
		if bad(a.moonReady()) {
			return
		}
	case "pair": // answers {paired:true}, or the PIN the other PC's Moonlight has to use
		if name == "" {
			fail(w, 400, "which PC?")
			return
		}
		if bad(a.moonReady()) {
			return
		}
		cl, err := a.moonClients()
		if bad(err) {
			return
		}
		name = moonDevice + name
		for _, x := range cl {
			if x.Name != name {
				continue
			}
			if !in.Again {
				writeJSON(w, 200, map[string]any{"paired": true})
				return
			}
			a.sunCall("POST", "/api/clients/unpair", map[string]string{"uuid": x.UUID})
		}
		seen := map[string]bool{}
		l, _ := a.sunPending()
		for _, p := range l {
			id, _ := p["id"].(string)
			seen[id] = true
		}
		pin, id := moonPIN(), randHex(8)
		j := &moonPairJob{State: "waiting", at: time.Now()}
		moon.Lock()
		if moon.job == nil {
			moon.job = map[string]*moonPairJob{}
		}
		for k, x := range moon.job {
			if time.Since(x.at) > 10*time.Minute {
				delete(moon.job, k)
			}
		}
		moon.job[id] = j
		moon.Unlock()
		go a.moonPair(name, pin, seen, j)
		audit("pairing " + name)
		writeJSON(w, 200, map[string]any{"pin": pin, "job": id})
		return
	case "friend": // someone without Action Tunnel: the PIN their Moonlight shows
		if !moonPINre.MatchString(in.PIN) {
			fail(w, 400, "the PIN is the 4 digits their Moonlight shows")
			return
		}
		if name == "" {
			name = "Player"
		}
		l, listed := a.sunPending()
		if listed {
			if len(l) == 0 {
				fail(w, 400, "nobody is waiting: they add this PC in Moonlight first, then read you the PIN")
				return
			}
			if in.ID == "" && len(l) == 1 {
				in.ID, _ = l[0]["id"].(string)
			}
			if in.ID == "" {
				fail(w, 400, "more than one player is waiting: choose which one this PIN is from")
				return
			}
		}
		if !a.sunPin(in.ID, in.PIN, moonGuest+name) {
			fail(w, 400, "that PIN was not right: they start again in Moonlight for a new one")
			return
		}
		audit("let in a friend: " + name)
	case "unpair":
		if _, err := a.sunCall("POST", "/api/clients/unpair", map[string]string{"uuid": in.UUID}); bad(err) {
			return
		}
		audit("removed a player")
	case "open":
		h := in.Hours
		if !(h > 0) {
			h = 4
		}
		d := min(time.Duration(min(h, 100)*float64(time.Hour)), moonMaxOpen)
		if bad(a.moonReady()) || bad(a.moonOpen(d)) {
			return
		}
		audit("opened to the internet for " + d.String())
	case "close":
		a.moonClose()
		audit("closed to the internet")
	case "desk":
		old := a.moonGet().Desk
		if bad(a.moonPut(func(s *moonState) { s.Desk = in.Desk })) {
			return
		}
		if err := a.moonReady(); err != nil {
			a.moonPut(func(s *moonState) { s.Desk = old })
			bad(err)
			return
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
	case "stop":
		a.moonClose()
		moonOp.Lock()
		moon.Lock()
		moon.started = false
		moon.Unlock()
		err := moonService("stop")
		moonOp.Unlock()
		if bad(err) {
			return
		}
		audit("stopped sharing")
	case "probe":
		writeJSON(w, 200, map[string]any{"paths": moonProbe(in.Addrs)})
		return
	case "join", "play":
		ip := net.ParseIP(in.Addr)
		if ip == nil {
			fail(w, 400, "not an address")
			return
		}
		in.Addr = ip.String()
		args := []string{"pair", in.Addr, "--pin", in.PIN}
		if in.Action == "play" {
			moonEndPairing()
			args = moonArgs(in.moonStream)
		} else if !moonPINre.MatchString(in.PIN) {
			fail(w, 400, "the PIN has 4 digits")
			return
		}
		if bad(moonLaunch(a, args)) {
			return
		}
		if in.Action == "play" {
			audit("plays on " + in.Addr)
		}
	default:
		fail(w, 400, "no such action")
		return
	}
	okJSON(w)
}

// ---------- installing the two programs ----------

func (a *App) installMoon(id string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("this program is for Windows")
	}
	repo, name, prog, exe := "LizardByte/Sunshine", "sunshine.msi", "Sunshine", sunshineExe
	pick := func(n string) bool {
		return strings.HasSuffix(n, "-installer.msi") && strings.Contains(n, runtime.GOARCH)
	}
	if id == "moonlight" {
		repo, name, prog, exe = "moonlight-stream/moonlight-qt", "moonlight-setup.exe", "Moonlight", moonlightExe
		pick = func(n string) bool { return strings.HasPrefix(n, "moonlightsetup-") && strings.HasSuffix(n, ".exe") }
	}
	depStep(id, "Finding the newest release")
	u, err := ghLatestAsset(repo, pick)
	if err != nil {
		return "", err
	}
	f, err := a.downloadTo(id, u, name)
	if err != nil {
		return "", errors.New("cannot download " + prog + ": " + err.Error())
	}
	defer os.Remove(f)
	depStep(id, "Checking the installer's signature")
	if err := verifyAuthenticode(f); err != nil {
		return "", errors.New("refused the " + prog + " installer: " + err.Error())
	}
	depStep(id, "Installing "+prog)
	cmd := exec.Command(f, "/quiet", "/norestart")
	if id == "sunshine" {
		cmd = exec.Command("msiexec", "/i", f, "/quiet", "/norestart")
	}
	if err := runOut(cmd); err != nil && !msiRebootOnly(err) {
		return "", errors.New("the " + prog + " installer failed: " + err.Error())
	}
	if exe() == "" {
		return "", errors.New("the installer ended but " + prog + " is not there")
	}
	if id == "sunshine" {
		// it runs only while someone plays: Action Tunnel starts it
		runOut(exec.Command("sc", "config", "SunshineService", "start=", "demand"))
		moon.Lock()
		moon.started = true // the installer started it
		moon.Unlock()
		// at once: until it has a sign-in, any program on this PC could choose one
		if err := sunWait(25 * time.Second); err == nil {
			err = a.moonReady()
			if err != nil {
				logf("moonlight: Sunshine is installed, but: %v", err)
			}
		}
	}
	return prog + " is installed.", nil
}
