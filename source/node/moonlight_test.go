package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// moonTest points the activity at a stand-in and puts everything back afterwards.
func moonTest(t *testing.T) *App {
	a := newTestApp(t)
	os_, api, svc, str, mp, un, ip, la := moonOS, moonAPI, moonService, moonStreaming, moonMap, moonUnmap, moonExtIP, moonLaunch
	moonOS = true
	moonStreaming = func() bool { return false }
	reset := func() {
		moon.Lock()
		moon.loaded, moon.st, moon.job, moon.started, moon.extIP = false, moonState{}, nil, false, ""
		moon.ticking = true // the tests tick by hand
		moon.Unlock()
	}
	reset()
	t.Cleanup(func() {
		reset()
		moonOS, moonAPI, moonService, moonStreaming, moonMap, moonUnmap, moonExtIP, moonLaunch = os_, api, svc, str, mp, un, ip, la
	})
	return a
}

func moonDo(a *App, body string) (int, map[string]any) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/moonlight", strings.NewReader(body))
	a.hMoonDo(w, r, &Ctx{Name: "ann", U: &UserRec{Master: true}})
	m := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

// fakeSun answers as Sunshine 2026.914 does.
type fakeSun struct {
	sync.Mutex
	user, pass string
	cfg        map[string]any
	pending    map[string]string // id -> the PIN that player knows
	clients    map[string]string // uuid -> name
	restarts   int
}

func (f *fakeSun) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	in := map[string]any{}
	json.NewDecoder(r.Body).Decode(&in)
	s := func(k string) string { v, _ := in[k].(string); return v }
	u, p, _ := r.BasicAuth()
	if f.user == "" && r.URL.Path == "/api/password" {
		f.user, f.pass = s("newUsername"), s("newPassword")
		writeJSON(w, 200, map[string]any{"status": true})
		return
	}
	if f.user == "" {
		http.Redirect(w, r, "/welcome", 307)
		return
	}
	if u != f.user || p != f.pass {
		w.WriteHeader(401)
		return
	}
	if r.Method == "POST" && r.Header.Get("X-CSRF-Token") != "tok" {
		w.WriteHeader(400)
		return
	}
	switch r.Method + r.URL.Path {
	case "GET/api/csrf-token":
		writeJSON(w, 200, map[string]any{"csrf_token": "tok"})
	case "GET/api/config":
		m := map[string]any{"status": true, "platform": "windows", "version": "1"}
		for k, v := range f.cfg {
			m[k] = v
		}
		writeJSON(w, 200, m)
	case "POST/api/config":
		f.cfg = in
		writeJSON(w, 200, map[string]any{"status": true})
	case "POST/api/restart":
		f.restarts++
	case "GET/api/clients/list":
		l := []any{}
		for id, n := range f.clients {
			l = append(l, map[string]any{"name": n, "uuid": id})
		}
		writeJSON(w, 200, map[string]any{"named_certs": l, "status": true})
	case "POST/api/clients/unpair":
		delete(f.clients, s("uuid"))
		writeJSON(w, 200, map[string]any{"status": true})
	case "GET/api/pin":
		l := []any{}
		for id := range f.pending {
			l = append(l, map[string]any{"id": id, "name": "x", "address": "192.0.2.1"})
		}
		writeJSON(w, 200, map[string]any{"pairings": l})
	case "POST/api/pin":
		id := s("pairing_id")
		ok := f.pending[id] != "" && f.pending[id] == s("pin")
		delete(f.pending, id)
		if ok {
			f.clients["u-"+id] = s("name")
		}
		writeJSON(w, 200, map[string]any{"status": ok})
	default:
		w.WriteHeader(404)
	}
}

func newFakeSun(t *testing.T) *fakeSun {
	f := &fakeSun{cfg: map[string]any{}, pending: map[string]string{}, clients: map[string]string{}}
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	moonAPI = srv.URL
	return f
}

func TestMoonPairsWithoutTyping(t *testing.T) {
	a := moonTest(t)
	f := newFakeSun(t)
	f.cfg["encoder"], f.cfg["qsv_preset"] = "nvenc", "slow" // set by hand: they stay
	f.pending["old"] = "9999"                               // someone who was already waiting
	code, m := moonDo(a, `{"action":"pair","name":"SiX-ROG"}`)
	if code != 200 || m["pin"] == nil {
		t.Fatal(code, m)
	}
	f.Lock()
	if f.user != "actiontunnel" || f.cfg["keyboard"] != "disabled" || f.cfg["mouse"] != "disabled" || f.cfg["encoder"] != "nvenc" ||
		f.cfg["qsv_preset"] != "slow" || f.cfg["origin_web_ui_allowed"] != "pc" || f.cfg["platform"] != nil || f.restarts != 1 {
		t.Fatalf("%+v", f)
	}
	f.pending["new"] = m["pin"].(string)
	f.Unlock()
	state := func() string {
		moon.Lock()
		defer moon.Unlock()
		return moon.job[m["job"].(string)].State
	}
	for i := 0; i < 50 && state() == "waiting"; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	f.Lock()
	if state() != "done" || f.clients["u-new"] != "Action Tunnel: SiX-ROG" || f.pending["old"] == "" {
		t.Fatalf("%s %+v", state(), f)
	}
	f.Unlock()
	if _, m := moonDo(a, `{"action":"pair","name":"SiX-ROG"}`); m["paired"] != true {
		t.Fatal(m)
	}
	if f.restarts != 1 {
		t.Fatal("restarted with nothing to change")
	}
	if fi, _ := os.Stat(a.moonFile()); fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
}

func TestMoonForeignSignIn(t *testing.T) {
	a := moonTest(t)
	f := newFakeSun(t)
	f.user, f.pass = "me", "mine"
	if code, m := moonDo(a, `{"action":"ready"}`); code != 409 || m["login"] != true {
		t.Fatal(code, m)
	}
	if a.moonGet().User != "" {
		t.Fatal("kept a sign-in that does not work")
	}
	if code, _ := moonDo(a, `{"action":"login","user":"me","pass":"no"}`); code != 400 {
		t.Fatal(code)
	}
	if code, m := moonDo(a, `{"action":"login","user":"me","pass":"mine"}`); code != 200 {
		t.Fatal(code, m)
	}
	if code, m := moonDo(a, `{"action":"ready"}`); code != 200 {
		t.Fatal(code, m)
	}
}

func TestMoonOpenAndClose(t *testing.T) {
	a := moonTest(t)
	f := newFakeSun(t)
	var mu sync.Mutex
	open := map[string]bool{}
	moonMap = func(e, _ int, p, _ string) error { open[p+strconv.Itoa(e)] = true; return nil }
	moonUnmap = func(e int, p string) error { mu.Lock(); delete(open, p+strconv.Itoa(e)); mu.Unlock(); return nil }
	moonExtIP = func() (string, error) { return "100.70.1.1", nil } // shared by the provider
	if code, _ := moonDo(a, `{"action":"open","hours":1}`); code != 400 || len(open) != 0 || a.moonGet().OpenUntil != 0 {
		t.Fatal(code, open)
	}
	moonExtIP = func() (string, error) { return "8.8.4.4", nil }
	if code, m := moonDo(a, `{"action":"open","hours":1}`); code != 200 || len(open) != 6 || open["TCP47990"] {
		t.Fatal(code, m, open)
	}
	f.pending["a"], f.clients["u1"] = "1234", "Action Tunnel: SiX-ROG"
	if code, m := moonDo(a, `{"action":"friend","pin":"1234","name":"Sam"}`); code != 200 {
		t.Fatal(code, m)
	}
	if a.moonTickOnce(time.Now().Add(30*time.Minute)) || len(open) != 6 || len(f.clients) != 2 {
		t.Fatal("closed early")
	}
	a.moonTickOnce(time.Now().Add(61 * time.Minute))
	if len(open) != 0 || len(f.clients) != 1 || f.clients["u1"] == "" {
		t.Fatal(open, f.clients)
	}
}

func TestMoonStopsWhenQuiet(t *testing.T) {
	a := moonTest(t)
	newFakeSun(t)
	stopped := 0
	moonService = func(op string) error { stopped++; return nil }
	moonDo(a, `{"action":"ready"}`)
	playing := true
	moonStreaming = func() bool { return playing }
	if a.moonTickOnce(time.Now().Add(2 * time.Hour)) {
		t.Fatal("stopped while someone plays")
	}
	playing = false
	if !a.moonTickOnce(time.Now().Add(3*time.Hour)) || stopped != 0 {
		t.Fatal("stopped a Sunshine that was already running before")
	}
	moon.started = true
	if !a.moonTickOnce(time.Now().Add(3*time.Hour)) || stopped != 1 {
		t.Fatal("left Sunshine running")
	}
}

func TestMoonArgs(t *testing.T) {
	has := func(l []string, w ...string) {
		t.Helper()
		for _, x := range w {
			if !slices.Contains(l, x) {
				t.Fatalf("no %s in %v", x, l)
			}
		}
	}
	has(moonArgs(moonStream{Addr: "192.168.1.5", Home: true}), "120", "50000", "1920x1080", "--no-vsync", "--no-frame-pacing", "fullscreen", "--no-audio-on-host")
	has(moonArgs(moonStream{Addr: "8.8.4.4", Even: true, HostSound: true, Stats: true}), "60", "15000", "--vsync", "--frame-pacing", "--audio-on-host", "--performance-overlay")
	a := moonTest(t)
	var got []string
	moonLaunch = func(_ *App, l []string) error { got = l; return nil }
	for _, b := range []string{`{"action":"play","addr":"1.2.3.4 --x"}`, `{"action":"play","addr":"pc"}`, `{"action":"join","addr":"1.2.3.4","pin":"12 4"}`} {
		if code, _ := moonDo(a, b); code != 400 || got != nil {
			t.Fatal(b, code, got)
		}
	}
}

// TestMoonLive drives the real Sunshine and Moonlight: MOON_LIVE is a script that runs
// "sunshine" (in the background) or "moonlight <arguments>".
func TestMoonLive(t *testing.T) {
	rig := os.Getenv("MOON_LIVE")
	if rig == "" {
		t.Skip("MOON_LIVE is not set")
	}
	a := moonTest(t)
	moonAPI = "https://127.0.0.1:47990"
	moonStreaming = moonStreamingNow
	moonService = func(op string) error { return exec.Command("bash", rig, "sunshine-"+op).Run() }
	moonLaunch = func(_ *App, l []string) error {
		return exec.Command("bash", append([]string{rig, "moonlight"}, l...)...).Start()
	}
	step := func(b string) map[string]any {
		t.Helper()
		s := time.Now()
		code, m := moonDo(a, b)
		t.Logf("%s -> %d %v (%s)", b, code, m, time.Since(s).Round(time.Millisecond))
		if code != 200 {
			t.FailNow()
		}
		return m
	}
	m := step(`{"action":"pair","name":"Test PC"}`)
	step(`{"action":"probe","addrs":["127.0.0.1"]}`)
	step(`{"action":"join","addr":"127.0.0.1","pin":"` + m["pin"].(string) + `"}`)
	for i := 0; i < 300; i++ {
		moon.Lock()
		j := *moon.job[m["job"].(string)]
		moon.Unlock()
		if j.State != "waiting" {
			t.Logf("pairing: %+v", j)
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if m := step(`{"action":"pair","name":"Test PC"}`); m["paired"] != true {
		t.Fatal("not paired")
	}
	time.Sleep(time.Second)
	exec.Command("bash", rig, "moonlight-end").Run()
	step(`{"action":"play","addr":"127.0.0.1","home":true,"width":1280,"height":720,"window":true,"stats":true}`)
	for i := 0; i < 40 && !moonStreamingNow(); i++ {
		time.Sleep(500 * time.Millisecond)
	}
	if !moonStreamingNow() {
		t.Fatal("no stream")
	}
	time.Sleep(6 * time.Second)
	exec.Command("bash", rig, "shot").Run()
	w := httptest.NewRecorder()
	a.hMoon(w, httptest.NewRequest("GET", "/api/moonlight", nil), &Ctx{Name: "ann", U: &UserRec{Master: true}})
	t.Log(w.Body.String())
}
