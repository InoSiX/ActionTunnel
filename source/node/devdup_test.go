package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A phone app installed again pairs with the same install ID: its old entry goes, its
// sessions end and files waiting for it move to the new entry. Entries from before 0.8.3
// with the same name and owner are marked as old copies once the live app reports its ID,
// while a second app beside it (another install ID) stays.
func TestPhoneReinstallReplacesEntry(t *testing.T) {
	a, _ := mcpTestApp(t)
	vd := t.TempDir()
	v, err := openVault(vd)
	if err != nil {
		t.Fatal(err)
	}
	a.dir, a.vault = vd, v
	put := func(kind, id string, v any) {
		b, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	put("user", "six", UserRec{Name: "six", Status: "active", Master: true, PubKey: base64.StdEncoding.EncodeToString(pub)})
	hw1, hw2 := strings.Repeat("ab", 16), strings.Repeat("cd", 16)
	put("device", "legacy", DeviceRec{Name: "S26 Ultra", Kind: "android", Owner: "alice", Created: 1})
	put("device", "old", DeviceRec{Name: "S26 Ultra", Kind: "android", Owner: "alice", Created: 2, HW: hw1})
	put("device", "test", DeviceRec{Name: "S26 Ultra", Kind: "android", Owner: "alice", Created: 3, HW: hw2})
	put("device", "other", DeviceRec{Name: "Pixel", Kind: "android", Owner: "alice", Created: 1})
	put("inbox", "ib1", InboxRec{Device: "old", Owner: "alice", Items: []string{"x"}})
	tok := strings.Repeat("e5", 32)
	a.sessions[tok] = &Session{Token: tok, User: "alice", Kind: "app", Device: "old", Exp: time.Now().Add(time.Hour)}

	a.mu.Lock()
	put("device", "new", DeviceRec{Name: "S26 Ultra", Kind: "android", Owner: "alice", Created: 4, HW: hw1})
	if n := a.replaceInstallLocked("new", hw1, "six", priv); n != 1 {
		t.Fatalf("replaced %d entries, want 1", n)
	}
	stale := a.staleDevicesLocked()
	a.mu.Unlock()

	if a.recGet("device", "old") != nil {
		t.Fatal("old entry of the same install is still there")
	}
	if a.sessions[tok] != nil {
		t.Fatal("old entry's session survived")
	}
	if x := decode[InboxRec](a.recGet("inbox", "ib1")); x == nil || x.Device != "new" {
		t.Fatalf("waiting files not moved: %+v", x)
	}
	if stale["legacy"] != "new" {
		t.Fatalf("legacy entry: staleOf %q, want new (all %v)", stale["legacy"], stale)
	}
	if stale["test"] != "" || stale["new"] != "" || stale["other"] != "" {
		t.Fatalf("live entries marked stale: %v", stale)
	}
	// a legacy entry that is calling right now is not an old copy
	phoneSeen.Store("legacy", phoneInfo{At: time.Now().Unix()})
	defer phoneSeen.Delete("legacy")
	a.mu.Lock()
	stale = a.staleDevicesLocked()
	a.mu.Unlock()
	if stale["legacy"] != "" {
		t.Fatal("online legacy entry marked stale")
	}
	if hwID("ABCDEF0123456789") != "abcdef0123456789" || hwID("short") != "" || hwID(strings.Repeat("z", 32)) != "" {
		t.Fatal("hwID")
	}
}

// Pairing the same app twice through /api/pair leaves one entry.
func TestPairAgainSameInstall(t *testing.T) {
	a, h := mcpTestApp(t)
	// Pairing saves in the background, so the folder can still be written to when the
	// test ends: removed without failing the test (t.TempDir fails on "not empty").
	vd, err := os.MkdirTemp("", "pairagain")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(200 * time.Millisecond); os.RemoveAll(vd) })
	v, err := openVault(vd)
	if err != nil {
		t.Fatal(err)
	}
	a.dir, a.vault = vd, v
	a.fails = map[string]*failRec{}
	a.pairs = map[string]pairCode{}
	pub, priv, _ := ed25519.GenerateKey(nil)
	b, _ := json.Marshal(UserRec{Name: "six", Status: "active", Master: true, PubKey: base64.StdEncoding.EncodeToString(pub)})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Ver: 1, Data: b}
	hw := strings.Repeat("9f", 16)
	pair := func(code, hw string) string {
		a.mu.Lock()
		a.pairs[code] = pairCode{Exp: time.Now().Add(time.Minute), User: "six", Priv: priv}
		a.mu.Unlock()
		r := httptest.NewRequest("POST", "/api/pair", strings.NewReader(`{"code":"`+code+`","name":"S26 Ultra","kind":"android","hw":"`+hw+`"}`))
		r.RemoteAddr = "192.168.1.5:5000"
		r.Header.Set("X-AT", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var o struct{ Device string }
		json.Unmarshal(w.Body.Bytes(), &o)
		if w.Code != 200 || o.Device == "" {
			t.Fatalf("pair: %d %s", w.Code, w.Body.String())
		}
		return o.Device
	}
	first := pair("111111", hw)
	second := pair("222222", hw)
	other := pair("333333", strings.Repeat("1e", 16)) // a test build beside it
	if a.recGet("device", first) != nil {
		t.Fatal("first entry of the same install survived pairing again")
	}
	if a.recGet("device", second) == nil || a.recGet("device", other) == nil {
		t.Fatal("live entries missing")
	}
}
