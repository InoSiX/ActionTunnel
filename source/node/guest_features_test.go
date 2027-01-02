package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWatchGuestDeviceDedup(t *testing.T) {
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
	old := watchGuestGone
	watchGuestGone = func(string) {}
	defer func() { watchGuestGone = old }()
	do := func(method, path, body string, hdr ...string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "203.0.113.10:5000"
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
	code, rm := do("POST", "/api/watch", `{"device":"n1","title":"Dedup test"}`, auth...)
	if code != 200 {
		t.Fatalf("room: %d %v", code, rm)
	}
	id := rm["id"].(string)
	defer func() { watchHub.Lock(); delete(watchHub.rooms, id); watchHub.Unlock() }()
	_, lk := do("POST", "/api/watch/guests", `{"id":"`+id+`","device":"n1","hours":1}`, auth...)
	tok := lk["token"].(string)

	// First join from device A
	code, j1 := do("POST", "/api/guest/watch/join", `{"token":"`+tok+`","name":"Sam","devId":"deviceabcdef123456"}`)
	if code != 200 {
		t.Fatalf("join1: %d %v", code, j1)
	}
	sid1 := j1["sid"].(string)

	// Second join from the SAME device replaces the first cleanly
	code, j2 := do("POST", "/api/guest/watch/join", `{"token":"`+tok+`","name":"Sam","devId":"deviceabcdef123456"}`)
	if code != 200 {
		t.Fatalf("join2: %d %v", code, j2)
	}
	sid2 := j2["sid"].(string)
	if sid1 == sid2 {
		t.Fatal("expected new session id")
	}
	if j2["nick"] != "Sam@guest" {
		t.Fatalf("expected reused clean nick Sam@guest, got %q", j2["nick"])
	}
	// Old session should be marked replaced (410 + replaced=true)
	code, rOld := do("GET", "/api/guest/watch/room?ver=0", "", "X-AT-Guest", sid1)
	if code != 410 || rOld["replaced"] != true {
		t.Fatalf("expected old session replaced, got %d %v", code, rOld)
	}
	// Only 1 guest should be in the room
	watchHub.Lock()
	gCount := len(watchHub.rooms[id].guests)
	watchHub.Unlock()
	if gCount != 1 {
		t.Fatalf("expected 1 guest in room, got %d", gCount)
	}
}

func TestUnlimitedGuestAccountsChatAndVoice(t *testing.T) {
	a, h := mcpTestApp(t)
	vd := t.TempDir()
	vt, err := openVault(vd)
	if err != nil {
		t.Fatal(err)
	}
	a.dir, a.vault = vd, vt
	a.node.SiteKey = make([]byte, 32)
	// Make alice an admin (Master) so she can create unlimited links
	b, _ := json.Marshal(UserRec{Name: "alice", Status: "active", Master: true, Role: "admin"})
	a.db.Recs[rkey("user", "alice")] = &Record{Kind: "user", ID: "alice", Ver: 1, Data: b}
	do := func(method, path, body string, hdr ...string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "203.0.113.20:5000"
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

	// 1. Create unlimited Chat link
	code, cl := do("POST", "/api/chat/guests", `{"unlimited":true,"chan":"#general","label":"Friend Chat"}`, auth...)
	if code != 200 || cl["unlimited"] != true {
		t.Fatalf("chat unlimited link: %d %v", code, cl)
	}
	ctok := cl["token"].(string)
	// Claim it (first visitor creates chat-only account)
	code, cc := do("POST", "/api/guest/chat/claim", `{"token":"`+ctok+`","username":"bobchat","password":"password123","devId":"dev1234567890abcdef"}`)
	if code != 200 || cc["sid"] == "" {
		t.Fatalf("chat claim: %d %v", code, cc)
	}
	// Second claim attempt on the same link MUST fail (409)
	if code, _ := do("POST", "/api/guest/chat/claim", `{"token":"`+ctok+`","username":"evechat","password":"password123"}`); code != 409 {
		t.Fatalf("second chat claim should be 409, got %d", code)
	}
	// Returning safe-listed login works WITHOUT any link token
	code, login := do("POST", "/api/guest/chat/login", `{"username":"bobchat","password":"password123","devId":"dev1234567890abcdef"}`)
	if code != 200 || login["sid"] == "" {
		t.Fatalf("chat login: %d %v", code, login)
	}

	// 2. Create unlimited Voice link
	code, vl := do("POST", "/api/voice/guests", `{"unlimited":true,"room":0,"label":"Friend Voice"}`, auth...)
	if code != 200 || vl["unlimited"] != true {
		t.Fatalf("voice unlimited link: %d %v", code, vl)
	}
	vtok := vl["token"].(string)
	// Claim it
	code, vc := do("POST", "/api/guest/voice/claim", `{"token":"`+vtok+`","username":"bobvoice","password":"password123"}`)
	if code != 200 || !strings.HasPrefix(vc["ticket"].(string), "atga:") {
		t.Fatalf("voice claim: %d %v", code, vc)
	}
	// the way back is the plain guest address: never one that carries the spent link
	if b, _ := vc["back"].(string); strings.Contains(b, "#") || (b != "" && !strings.HasSuffix(b, "/guest") && !strings.HasSuffix(b, "/voice")) {
		t.Fatalf("voice claim way back: %q", b)
	}
	// Ticket validates
	if acc, ok := a.voiceAccountTicketOK(vc["ticket"].(string)); !ok || acc.Username != "bobvoice" {
		t.Fatalf("voice ticket failed: %v %v", acc, ok)
	}
	// Second claim fails
	if code, _ := do("POST", "/api/guest/voice/claim", `{"token":"`+vtok+`","username":"evevoice","password":"password123"}`); code != 409 {
		t.Fatalf("second voice claim should be 409, got %d", code)
	}
	// Returning login works
	code, vlogin := do("POST", "/api/guest/voice/login", `{"username":"bobvoice","password":"password123"}`)
	if code != 200 || !strings.HasPrefix(vlogin["ticket"].(string), "atga:") {
		t.Fatalf("voice login: %d %v", code, vlogin)
	}

	// 3. Unified /api/guest/unlimited aggregates both Chat & Voice
	code, ul := do("GET", "/api/guest/unlimited", "", auth...)
	if code != 200 {
		t.Fatalf("unlimited list: %d %v", code, ul)
	}
	raw, _ := json.Marshal(ul)
	if !strings.Contains(string(raw), "bobchat") || !strings.Contains(string(raw), "bobvoice") {
		t.Fatalf("expected both accounts in unified list: %s", string(raw))
	}

	// 4. Tunnels status endpoint responds cleanly
	code, ts := do("GET", "/api/tunnels/status", "", auth...)
	if code != 200 || ts["tunnels"] == nil {
		t.Fatalf("tunnels status: %d %v", code, ts)
	}

	// 5. Removing a voice account invalidates its ticket immediately
	accID := vc["id"].(string)
	if code, _ := do("DELETE", "/api/guest/unlimited?service=voice&account="+accID, "", auth...); code != 200 {
		t.Fatalf("delete voice account: %d", code)
	}
	time.Sleep(10 * time.Millisecond)
	if _, ok := a.voiceAccountTicketOK(vc["ticket"].(string)); ok {
		t.Fatal("deleted voice account ticket should no longer be valid")
	}
}
