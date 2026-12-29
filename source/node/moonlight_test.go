package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// moonTest points the activity at a stand-in and puts everything back afterwards.
func moonTest(t *testing.T) *App {
	a := newTestApp(t)
	os_, api, svc, str, mp, un, ip := moonOS, moonAPI, moonService, moonStreaming, moonMap, moonUnmap, moonExtIP
	moonOS = true
	moonStreaming = func() bool { return false }
	moonService = func(string) error { return nil }
	moonMap = func(int, int, string, string) error { return nil }
	moonUnmap = func(int, string) error { return nil }
	moonExtIP = func() (string, error) { return "8.8.4.4", nil }
	reset := func() {
		moon.Lock()
		moon.loaded, moon.st, moon.room, moon.started, moon.extIP = false, moonState{}, nil, false, ""
		moon.Unlock()
	}
	reset()
	t.Cleanup(func() {
		reset()
		moonOS, moonAPI, moonService, moonStreaming, moonMap, moonUnmap, moonExtIP = os_, api, svc, str, mp, un, ip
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

// moonAs is a guest's call, from ip.
func moonAs(a *App, ip, op string, in map[string]string) (int, map[string]any) {
	b, _ := json.Marshal(in)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/guest/moon/"+op, strings.NewReader(string(b)))
	r.SetPathValue("op", op)
	r.RemoteAddr = ip + ":5000"
	a.hGuestMoon(w, r)
	m := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func moonRoomOf(t *testing.T, a *App) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	a.hMoon(w, httptest.NewRequest("GET", "/api/moonlight", nil), &Ctx{Name: "ann", U: &UserRec{Master: true}})
	m := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &m)
	rm, _ := m["room"].(map[string]any)
	return rm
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

func TestMoonRoom(t *testing.T) {
	a := moonTest(t)
	f := newFakeSun(t)
	var mu sync.Mutex
	open := map[string]bool{}
	moonMap = func(e, _ int, p, _ string) error { open[p+strconv.Itoa(e)] = true; return nil }
	moonUnmap = func(e int, p string) error { mu.Lock(); delete(open, p+strconv.Itoa(e)); mu.Unlock(); return nil }
	f.cfg["encoder"], f.cfg["qsv_preset"] = "nvenc", "slow" // set by hand: they stay
	f.clients["u0"], f.clients["u1"] = "Friend: Old 123", "my TV"
	if code, m := moonDo(a, `{"action":"create","tunnel":"none","hours":1}`); code != 200 {
		t.Fatal(code, m)
	}
	if code, _ := moonDo(a, `{"action":"create","tunnel":"none"}`); code != 400 {
		t.Fatal("a second room")
	}
	if f.user != "actiontunnel" || f.cfg["keyboard"] != "disabled" || f.cfg["mouse"] != "disabled" || f.cfg["encoder"] != "nvenc" ||
		f.cfg["qsv_preset"] != "slow" || f.cfg["origin_web_ui_allowed"] != "pc" || f.cfg["platform"] != nil || f.restarts != 1 {
		t.Fatalf("%+v", f)
	}
	if len(open) != 6 || open["TCP47990"] || f.clients["u0"] != "" || f.clients["u1"] == "" {
		t.Fatal(open, f.clients)
	}
	if fi, _ := os.Stat(a.moonFile()); fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
	tok := moonRoomOf(t, a)["token"].(string)
	if code, _ := moonAs(a, "9.9.9.9", "join", map[string]string{"token": tok + "0", "name": "Eve"}); code != 410 {
		t.Fatal("in without the link", code)
	}
	// from outside the public address comes first, from home the PC's own
	_, sam := moonAs(a, "9.9.9.9", "join", map[string]string{"token": tok, "name": "Sam"})
	if l := sam["addrs"].([]any); l[0] != "8.8.4.4" {
		t.Fatal(l)
	}
	if l := moonAddrs("8.8.4.4", "8.8.4.4"); l[len(l)-1] != "8.8.4.4" {
		t.Fatal(l)
	}
	me := map[string]string{"token": tok, "sid": sam["sid"].(string)}
	// the applet: the PIN comes from here, and is not spent on someone who was already waiting
	f.Lock()
	f.pending["old"] = "9999"
	f.Unlock()
	code, p := moonAs(a, "9.9.9.9", "pair", me)
	if code != 200 {
		t.Fatal(code, p)
	}
	_, kim := moonAs(a, "7.7.7.7", "join", map[string]string{"token": tok, "name": "Kim"})
	if code, _ := moonAs(a, "7.7.7.7", "pair", map[string]string{"token": tok, "sid": kim["sid"].(string)}); code != 409 {
		t.Fatal("two pair at once", code)
	}
	f.Lock()
	f.pending["new"] = p["pin"].(string)
	f.Unlock()
	st := ""
	for i := 0; i < 50 && st != "in"; i++ {
		time.Sleep(100 * time.Millisecond)
		_, r := moonAs(a, "9.9.9.9", "room", me)
		st, _ = r["state"].(string)
	}
	f.Lock()
	if st != "in" || !strings.HasPrefix(f.clients["u-new"], "Friend: Sam ") || f.pending["old"] == "" {
		t.Fatalf("%q %+v", st, f)
	}
	delete(f.pending, "old")
	f.Unlock()
	// by hand: the PIN their Moonlight shows
	kd := map[string]string{"token": tok, "sid": kim["sid"].(string), "pin": "1234"}
	if code, _ := moonAs(a, "7.7.7.7", "pin", kd); code != 400 {
		t.Fatal("a PIN with nobody waiting", code)
	}
	f.Lock()
	f.pending["k"] = "1234"
	f.Unlock()
	if code, m := moonAs(a, "7.7.7.7", "pin", kd); code != 200 || m["state"] != "in" {
		t.Fatal(code, m)
	}
	// full at three, and a removed guest is out for good
	moonAs(a, "6.6.6.6", "join", map[string]string{"token": tok, "name": "Lee"})
	if code, _ := moonAs(a, "5.5.5.5", "join", map[string]string{"token": tok, "name": "Max"}); code != 409 {
		t.Fatal("four guests", code)
	}
	if code, _ := moonDo(a, `{"action":"remove","sid":"`+kd["sid"]+`"}`); code != 200 || f.clients["u-k"] != "" {
		t.Fatal(code, f.clients)
	}
	if code, _ := moonAs(a, "7.7.7.7", "room", kd); code != 403 {
		t.Fatal(code)
	}
	if code, _ := moonAs(a, "7.7.7.7", "join", map[string]string{"token": tok, "name": "Kim"}); code != 403 {
		t.Fatal(code)
	}
	stopped := 0
	moonService = func(string) error { stopped++; return nil }
	if code, _ := moonDo(a, `{"action":"end"}`); code != 200 || len(open) != 0 || len(f.clients) != 1 || stopped != 0 || a.moonGet().OpenUntil != 0 {
		t.Fatal(open, f.clients, stopped)
	}
	if code, _ := moonAs(a, "9.9.9.9", "room", me); code != 410 {
		t.Fatal(code)
	}
}

func TestMoonRoomAtHomeOnly(t *testing.T) {
	a := moonTest(t)
	newFakeSun(t)
	moonExtIP = func() (string, error) { return "100.70.1.1", nil } // shared by the provider
	if code, m := moonDo(a, `{"action":"create","tunnel":"none"}`); code != 200 {
		t.Fatal(code, m)
	}
	if w := moonRoomOf(t, a)["warn"].(string); !strings.Contains(w, "home network") || a.moonGet().OpenUntil != 0 {
		t.Fatal(w)
	}
}

func TestMoonForeignSignIn(t *testing.T) {
	a := moonTest(t)
	f := newFakeSun(t)
	f.user, f.pass = "me", "mine"
	if code, m := moonDo(a, `{"action":"create","tunnel":"none"}`); code != 409 || m["login"] != true {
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
	if code, m := moonDo(a, `{"action":"create","tunnel":"none"}`); code != 200 {
		t.Fatal(code, m)
	}
}

func TestMoonRoomEndsByItself(t *testing.T) {
	a := moonTest(t)
	newFakeSun(t)
	moonDo(a, `{"action":"create","tunnel":"none","hours":4}`)
	rm, now := moon.room, time.Now()
	if w := moonOver(rm, now.Add(29*time.Minute), false); w != "" {
		t.Fatal(w)
	}
	if w := moonOver(rm, now.Add(40*time.Minute), true); w != "" {
		t.Fatal("ended while someone plays")
	}
	if w := moonOver(rm, now.Add(69*time.Minute), false); w != "" {
		t.Fatal(w)
	}
	if w := moonOver(rm, now.Add(71*time.Minute), false); w == "" {
		t.Fatal("an empty room stays")
	}
	if w := moonOver(rm, now.Add(241*time.Minute), true); w == "" {
		t.Fatal("a room outlives its time")
	}
	stopped := 0
	moonService = func(string) error { stopped++; return nil }
	moon.started = true
	a.moonEnd(rm, "test")
	if stopped != 1 || moon.room != nil {
		t.Fatal("left Sunshine running")
	}
}

// TestMoonLive drives the real Sunshine and Moonlight: MOON_LIVE is a script that runs
// "sunshine-start", "sunshine-stop", "moonlight <arguments>", "moonlight-end" or "shot".
func TestMoonLive(t *testing.T) {
	rig := os.Getenv("MOON_LIVE")
	if rig == "" {
		t.Skip("MOON_LIVE is not set")
	}
	a := moonTest(t)
	moonAPI = "https://127.0.0.1:47990"
	moonStreaming = moonStreamingNow
	run := func(l ...string) error { return exec.Command("bash", append([]string{rig}, l...)...).Run() }
	moonService = func(op string) error { return run("sunshine-" + op) }
	if code, m := moonDo(a, `{"action":"create","tunnel":"none"}`); code != 200 {
		t.Fatal(code, m)
	}
	tok := moonRoomOf(t, a)["token"].(string)
	_, g := moonAs(a, "127.0.0.1", "join", map[string]string{"token": tok, "name": "Sam"})
	me := map[string]string{"token": tok, "sid": g["sid"].(string)}
	pair := func() {
		t.Helper()
		code, p := moonAs(a, "127.0.0.1", "pair", me)
		if code != 200 {
			t.Fatal(code, p)
		}
		go run("moonlight", "pair", "127.0.0.1", "--pin", p["pin"].(string))
		var r map[string]any
		for i := 0; i < 150; i++ {
			time.Sleep(100 * time.Millisecond)
			if _, r = moonAs(a, "127.0.0.1", "room", me); r["state"] != "pairing" {
				break
			}
		}
		if r["state"] != "in" {
			t.Fatal(r)
		}
		time.Sleep(1200 * time.Millisecond)
		run("moonlight-end")
	}
	pair()
	pair() // Pair again
	// as MoonGuest.PlayArgs, but in a window
	go run(strings.Fields("moonlight stream 127.0.0.1 Desktop --resolution 1280x720 --fps 120 --bitrate 50000 --display-mode windowed --no-vsync --no-frame-pacing --performance-overlay --audio-config stereo --audio-on-host --multi-controller --no-game-optimization --no-quit-after")...)
	for i := 0; i < 40 && !moonStreamingNow(); i++ {
		time.Sleep(500 * time.Millisecond)
	}
	if !moonStreamingNow() {
		t.Fatal("no stream")
	}
	time.Sleep(5 * time.Second)
	run("shot")
	if code, m := moonDo(a, `{"action":"end"}`); code != 200 {
		t.Fatal(code, m)
	}
	time.Sleep(time.Second)
	if moonStreamingNow() || sunUp() {
		t.Fatal("still sharing after the room ended")
	}
}
