package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// 0.9.5: a Watch Together guest link lets someone in without an account: they follow the room,
// chat in its channel, get a voice ticket for its channel only, never host, and leave when
// removed, when the link ends or when everyone signed in has left.
func TestWatchGuestLink(t *testing.T) {
	a, h := mcpTestApp(t)
	vd := t.TempDir()
	vt, err := openVault(vd)
	if err != nil {
		t.Fatal(err)
	}
	a.dir, a.vault = vd, vt
	a.node.SiteKey = make([]byte, 32)
	b, _ := json.Marshal(UserRec{Name: "alice", Status: "active", Perms: map[string][]string{"files.read": {"*"}}})
	a.db.Recs[rkey("user", "alice")] = &Record{Kind: "user", ID: "alice", Ver: 1, Data: b}
	var endedMu sync.Mutex
	var ended []string
	old := watchGuestGone
	watchGuestGone = func(sid string) { endedMu.Lock(); ended = append(ended, sid); endedMu.Unlock() }
	defer func() { watchGuestGone = old }()
	do := func(method, path, body string, hdr ...string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "203.0.113.9:5000"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-AT", "1")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	auth := []string{"Authorization", "Bearer " + tokGood}
	code, rm := do("POST", "/api/watch", `{"device":"n1","title":"Movie night"}`, auth...)
	if code != 200 {
		t.Fatalf("room: %d %v", code, rm)
	}
	id := rm["id"].(string)
	defer func() { watchHub.Lock(); delete(watchHub.rooms, id); watchHub.Unlock() }()
	code, lk := do("POST", "/api/watch/guests", `{"id":"`+id+`","device":"n1","hours":1,"label":"Sam"}`, auth...)
	if code != 200 || lk["token"] == "" {
		t.Fatalf("link: %d %v", code, lk)
	}
	tok := lk["token"].(string)
	if code, _ := do("POST", "/api/guest/watch/join", `{"token":"nope","name":"Eve"}`); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	code, j := do("POST", "/api/guest/watch/join", `{"token":"`+tok+`","name":"Sam Smith"}`)
	if code != 200 {
		t.Fatalf("join: %d %v", code, j)
	}
	sid, nick := j["sid"].(string), j["nick"].(string)
	if nick != "Sam_Smith@guest" {
		t.Fatalf("nick %q", nick)
	}
	g := []string{"X-AT-Guest", sid}
	if code, r := do("GET", "/api/guest/watch/room?ver=0", "", g...); code != 200 || r["me"] != nick || r["amHost"] != false {
		t.Fatalf("room: %d %v", code, r)
	}
	if code, _ := do("POST", "/api/guest/watch/chat", `{"text":"hi all"}`, g...); code != 200 {
		t.Fatalf("chat send: %d", code)
	}
	if code, r := do("GET", "/api/guest/watch/chat?since=0", "", g...); code != 200 || !strings.Contains(string(wgJSON(r["msgs"])), "hi all") {
		t.Fatalf("chat read: %d %v", code, r)
	}
	if code, _ := do("GET", "/api/guest/watch/media", "", g...); code != 404 {
		t.Fatalf("media with nothing chosen: %d", code)
	}
	code, v := do("GET", "/api/guest/watch/voice", "", g...)
	if code != 200 {
		t.Fatalf("voice: %d %v", code, v)
	}
	if s, ch, err := a.watchVoiceTicketOK(v["ticket"].(string)); err != nil || s != sid || ch != rm["voice"] {
		t.Fatalf("ticket: %q %q %v", s, ch, err)
	}
	other := "00" // a session id that starts with "00" (1 in 256) must still be changed
	if sid[:2] == other {
		other = "11"
	}
	if _, _, err := a.watchVoiceTicketOK(strings.Replace(v["ticket"].(string), "atw:"+sid[:2], "atw:"+other, 1)); err == nil {
		t.Fatal("changed ticket accepted")
	}
	// a guest can't be made host
	if code, _ := do("POST", "/api/watch/ctl", `{"id":"`+id+`","device":"n1","op":"host","nick":"`+nick+`"}`, auth...); code != 400 {
		t.Fatalf("guest host: %d", code)
	}
	// the list shows the guest; removing them ends their session and voice
	code, l := do("GET", "/api/watch/guests?id="+id+"&device=n1", "", auth...)
	if code != 200 || !strings.Contains(string(wgJSON(l)), sid) {
		t.Fatalf("list: %d %v", code, l)
	}
	if code, _ := do("DELETE", "/api/watch/guests?id="+id+"&device=n1&guest="+sid, "", auth...); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	// their page is told they were removed, so it says so and does not join again by itself
	if code, r := do("GET", "/api/guest/watch/room", "", g...); code != 410 || r["removed"] != true || r["ended"] != true {
		t.Fatalf("removed guest still in: %d %v", code, r)
	}
	time.Sleep(50 * time.Millisecond)
	endedMu.Lock()
	gone := append([]string(nil), ended...)
	endedMu.Unlock()
	if len(gone) == 0 || gone[0] != sid {
		t.Fatalf("voice not ended: %v", gone)
	}
	// in again by the same link; ending the link lets them go
	_, j = do("POST", "/api/guest/watch/join", `{"token":"`+tok+`","name":"Sam"}`)
	sid2 := j["sid"].(string)
	if code, _ := do("DELETE", "/api/watch/guests?id="+id+"&device=n1&link="+lk["id"].(string), "", auth...); code != 200 {
		t.Fatalf("end link: %d", code)
	}
	if code, _ := do("GET", "/api/guest/watch/room", "", "X-AT-Guest", sid2); code != 410 {
		t.Fatalf("guest of an ended link still in: %d", code)
	}
	if code, _ := do("POST", "/api/guest/watch/join", `{"token":"`+tok+`","name":"Sam"}`); code != 403 {
		t.Fatalf("ended link joins: %d", code)
	}
	// guests alone do not keep a room open
	code, lk = do("POST", "/api/watch/guests", `{"id":"`+id+`","device":"n1"}`, auth...)
	_, j = do("POST", "/api/guest/watch/join", `{"token":"`+lk["token"].(string)+`","name":"Kim"}`)
	if code, _ := do("POST", "/api/watch/ctl", `{"id":"`+id+`","device":"n1","op":"leave"}`, auth...); code != 200 {
		t.Fatalf("leave: %d", code)
	}
	if code, _ := do("GET", "/api/guest/watch/room", "", "X-AT-Guest", j["sid"].(string)); code != 410 {
		t.Fatalf("room kept open by a guest: %d", code)
	}
}

func wgJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// 0.9.5: the voice server puts a Watch Together guest in their room's channel, keeps them there,
// and lets them go (refusing the ticket after) when they leave the room.
func TestWatchGuestVoice(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir()}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	ms := newMumbleServer(a)
	a.mumbleS = ms
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go ms.serve(c)
		}
	}()
	tk := watchVoiceTicket(a.node.SiteKey, "s1", "Watch: Movie", time.Now().Add(time.Hour).Unix())
	var mu sync.Mutex
	var msgs []map[string]any
	mc, err := mumbleDial(l.Addr().String(), "Sam", tk, "")
	if err != nil {
		t.Fatal(err)
	}
	mc.out = func(v any) {
		if m, ok := v.(map[string]any); ok {
			mu.Lock()
			msgs = append(msgs, m)
			mu.Unlock()
		}
	}
	mc.voice = func([]byte) {}
	go mc.reader()
	find := func(f func(m map[string]any) bool) bool {
		for i := 0; i < 100; i++ {
			mu.Lock()
			for _, m := range msgs {
				if f(m) {
					mu.Unlock()
					return true
				}
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	if !find(func(m map[string]any) bool { return m["t"] == "ready" }) {
		t.Fatal("guest not in")
	}
	ms.mu.Lock()
	var s *mumbleSess
	for _, o := range ms.sess {
		s = o
	}
	ch := ms.chans[s.ch]
	ms.mu.Unlock()
	if ch == nil || ch.name != "Watch: Movie" || s.name != "Sam (guest)" || s.guest != "w:s1" {
		t.Fatalf("guest %q in %v (%q)", s.name, ch, s.guest)
	}
	ms.userChange(s, pbuf{}.uint(5, 0))
	if s.ch == 0 {
		t.Fatal("guest left the room's channel")
	}
	a.wgVoiceEndLocal("s1")
	if !find(func(m map[string]any) bool { return m["t"] == "userGone" || m["t"] == "closed" }) {
		t.Fatal("guest not removed from voice")
	}
	if _, _, err := a.watchVoiceTicketOK(tk); err == nil {
		t.Fatal("ticket still works after leaving the room")
	}
}
