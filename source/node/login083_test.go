package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// loginTestApp: a site with a master ("root", whose key is the site root), alice and a
// paired phone of alice's.
func loginTestApp(t *testing.T) (*App, http.Handler, ed25519.PrivateKey) {
	t.Helper()
	a, h := mcpTestApp(t)
	// not t.TempDir: audit lines are written in the background and may land after the test
	dir, _ := os.MkdirTemp("", "atlogin")
	t.Cleanup(func() { time.Sleep(200 * time.Millisecond); os.RemoveAll(dir) })
	v, err := openVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.dir, a.vault, a.push, a.fails = dir, v, newPushHub(), map[string]*failRec{}
	pub, priv, _ := ed25519.GenerateKey(nil)
	a.node.SiteRoot = base64.StdEncoding.EncodeToString(pub)
	put := func(kind, id string, v any) {
		b, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
	}
	root := UserRec{Name: "root", Master: true, Status: "active", PubKey: a.node.SiteRoot}
	put("user", "root", root)
	al := UserRec{Name: "alice", Status: "active", Perms: map[string][]string{}}
	setPassword(&al, "old-password-1", nil)
	put("user", "alice", al)
	sh := sha256.Sum256([]byte("phonesecret"))
	put("device", "ph1", DeviceRec{Name: "S26", Kind: "android", Owner: "alice", SecretHash: hex.EncodeToString(sh[:])})
	a.sessions[tokRoot] = &Session{Token: tokRoot, User: "root", Kind: "web", Exp: time.Now().Add(time.Hour), Priv: priv}
	return a, h, priv
}

var tokRoot = strings.Repeat("e5", 32)

func call(h http.Handler, method, path, tok, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.168.1.5:5000"
	r.Header.Set("X-AT", "1")
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 0.8.3: the saved sessions come back whatever the file's age, and a signed-out session
// does not come back.
func TestSessionsKeptWhateverAge(t *testing.T) {
	dir := t.TempDir()
	v, _ := openVault(dir)
	a := &App{dir: dir, vault: v, sessions: map[string]*Session{
		"tok1": {Token: "tok1", User: "alice", Kind: "app", Exp: time.Now().Add(48 * time.Hour)},
	}}
	a.writeSessions()
	// a file written three hours ago (the device was off during a long update)
	var in map[string]any
	v.Load(sessionsFile, &in)
	in["at"] = time.Now().Add(-3 * time.Hour).Unix()
	v.Save(sessionsFile, in)
	b := &App{dir: dir, vault: v, sessions: map[string]*Session{}}
	b.loadSessions()
	if b.sessions["tok1"] == nil {
		t.Fatal("session from an older file not restored")
	}
	delete(b.sessions, "tok1")
	b.writeSessions()
	c := &App{dir: dir, vault: v, sessions: map[string]*Session{}}
	c.loadSessions()
	if len(c.sessions) != 0 {
		t.Fatal("a signed-out session came back")
	}
}

func TestStaySignedInRenews(t *testing.T) {
	a, h, _ := loginTestApp(t)
	life := stayDays * 24 * time.Hour
	stay, short := strings.Repeat("f1", 32), strings.Repeat("f2", 32)
	a.sessions[stay] = &Session{Token: stay, User: "alice", Kind: "web", Stay: true, Life: life, Exp: time.Now().Add(24 * time.Hour)}
	a.sessions[short] = &Session{Token: short, User: "alice", Kind: "web", Life: life, Exp: time.Now().Add(24 * time.Hour)}
	get := func(tok string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/me/sessions?local=1", nil)
		r.RemoteAddr = "192.168.1.5:5000"
		r.AddCookie(&http.Cookie{Name: "at_session", Value: tok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := get(stay)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "at_session="+stay) {
		t.Fatalf("stay session not renewed: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if d := time.Until(a.sessions[stay].Exp); d < life-time.Minute {
		t.Fatalf("expiry not moved: %v", d)
	}
	w = get(short)
	if w.Header().Get("Set-Cookie") != "" || time.Until(a.sessions[short].Exp) > 25*time.Hour {
		t.Fatal("a session without Stay was renewed")
	}
}

func TestLoginStayCookie(t *testing.T) {
	_, h, _ := loginTestApp(t)
	w := call(h, "POST", "/api/login", "", `{"user":"alice","password":"old-password-1","stay":false}`)
	if w.Code != 200 || strings.Contains(w.Header().Get("Set-Cookie"), "Expires") {
		t.Fatalf("without stay: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	w = call(h, "POST", "/api/login", "", `{"user":"alice","password":"old-password-1"}`)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "Expires") {
		t.Fatalf("stay by default: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
}

func TestMySessionsListAndEnd(t *testing.T) {
	a, h, _ := loginTestApp(t)
	other := strings.Repeat("b2", 32)
	a.sessions[other] = &Session{Token: other, User: "alice", Kind: "app", Device: "ph1", Exp: time.Now().Add(time.Hour)}
	w := call(h, "GET", "/api/me/sessions", tokGood, "")
	var out struct{ Sessions []map[string]any }
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || len(out.Sessions) != 2 || out.Sessions[0]["current"] != true {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), other) || strings.Contains(w.Body.String(), tokRoot) {
		t.Fatal("tokens or other accounts' sessions in the list")
	}
	if out.Sessions[1]["device"] != "S26" {
		t.Fatalf("phone name missing: %v", out.Sessions[1])
	}
	w = call(h, "POST", "/api/me/sessions/end", tokGood, `{"id":"`+sessID(other)+`"}`)
	if w.Code != 200 || a.sessions[other] != nil {
		t.Fatalf("end one: %d %s", w.Code, w.Body)
	}
	a.sessions[other] = &Session{Token: other, User: "alice", Kind: "app", Device: "ph1", Exp: time.Now().Add(time.Hour)}
	w = call(h, "POST", "/api/me/sessions/end", tokGood, `{"others":true}`)
	if w.Code != 200 || a.sessions[other] != nil || a.sessions[tokGood] == nil || a.sessions[tokRoot] == nil {
		t.Fatalf("end others: %d %s", w.Code, w.Body)
	}
}

func TestPasswordResetRequest(t *testing.T) {
	a, h, _ := loginTestApp(t)
	w := call(h, "POST", "/api/account/reset", "", `{"user":"Alice","password":"new-password-2","note":"lost it"}`)
	if w.Code != 200 || a.recGet("pwreset", "alice") == nil {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	// the old password still works until approved
	if !a.userRec("alice").checkPw("old-password-1") {
		t.Fatal("password changed before approval")
	}
	// unknown accounts get the same answer and no record
	if w := call(h, "POST", "/api/account/reset", "", `{"user":"nobody","password":"new-password-2"}`); w.Code != 200 || a.recGet("pwreset", "nobody") != nil {
		t.Fatalf("unknown: %d", w.Code)
	}
	if w := call(h, "POST", "/api/account/reset", "", `{"user":"root","password":"new-password-2"}`); w.Code != 400 {
		t.Fatalf("master reset: %d", w.Code)
	}
	// nobody may remove or overwrite a request unsigned once handled; a plain user may not approve
	if err := a.recPut("pwreset", "alice", struct{}{}, true, "", nil); err == nil {
		t.Fatal("unsigned removal accepted")
	}
	if w := call(h, "POST", "/api/users/reset", tokGood, `{"name":"alice"}`); w.Code != 403 {
		t.Fatalf("alice approved her own reset: %d", w.Code)
	}
	w = call(h, "GET", "/api/users", tokRoot, "")
	if !strings.Contains(w.Body.String(), `"resets":[{`) {
		t.Fatalf("reset not listed: %s", w.Body)
	}
	w = call(h, "POST", "/api/users/reset", tokRoot, `{"name":"alice"}`)
	if w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	u := a.userRec("alice")
	if !u.checkPw("new-password-2") || u.unlockKey("new-password-2") == nil || u.checkPw("old-password-1") {
		t.Fatal("new password not in place")
	}
	if a.recGet("pwreset", "alice") != nil || a.sessions[tokGood] != nil {
		t.Fatal("request or old session left")
	}
}

func TestPhoneSignsInWithQRCode(t *testing.T) {
	a, h, _ := loginTestApp(t)
	w := call(h, "POST", "/api/signinqr", tokRoot, `{"user":"alice","days":1}`)
	var mk struct{ Code string }
	json.Unmarshal(w.Body.Bytes(), &mk)
	if w.Code != 200 || mk.Code == "" {
		t.Fatalf("make code: %d %s", w.Code, w.Body)
	}
	// not paired: refused
	if w := call(h, "POST", "/api/login/qr", "", `{"code":"`+mk.Code+`","kind":"app"}`); w.Code != 401 {
		t.Fatalf("unpaired phone: %d", w.Code)
	}
	dev := []string{"X-AT-Device", "ph1:phonesecret"}
	w = call(h, "POST", "/api/login/qr", "", `{"code":"`+mk.Code+`","kind":"app"}`, dev...)
	var r struct{ Token, KeySeed, KeyCert, User string }
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || r.Token == "" || r.KeySeed == "" || r.KeyCert == "" || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("phone QR sign-in: %d %s", w.Code, w.Body)
	}
	if s := a.sessions[r.Token]; s == nil || s.Kind != "app" || s.Device != "ph1" || s.DPriv == nil {
		t.Fatalf("session: %+v", s)
	}
	if w := call(h, "GET", "/api/me", r.Token, ""); w.Code != 200 {
		t.Fatalf("using the token: %d %s", w.Code, w.Body)
	}
	// later, on another device (or after the session ended): sign in again with the key
	delete(a.sessions, r.Token)
	b, _ := json.Marshal(map[string]string{"user": "alice", "seed": r.KeySeed, "cert": r.KeyCert})
	w = call(h, "POST", "/api/login/device", "", string(b), dev...)
	var r2 struct{ Token string }
	json.Unmarshal(w.Body.Bytes(), &r2)
	if w.Code != 200 || a.sessions[r2.Token] == nil || a.sessions[r2.Token].DCert == "" {
		t.Fatalf("device sign-in with the delegated key: %d %s", w.Code, w.Body)
	}
	// a wrong key for that certificate is refused
	_, other, _ := ed25519.GenerateKey(nil)
	b, _ = json.Marshal(map[string]string{"user": "alice", "seed": base64.StdEncoding.EncodeToString(other.Seed()), "cert": r.KeyCert})
	if w := call(h, "POST", "/api/login/device", "", string(b), dev...); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	// revoking the code ends the phone's session
	id := strings.TrimPrefix(strings.SplitN(mk.Code, ".", 2)[0], "atsignin:")
	if w := call(h, "DELETE", "/api/signinqr?id="+id, tokRoot, ""); w.Code != 200 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/api/me", r2.Token, ""); w.Code != 401 {
		t.Fatalf("session after revoking the code: %d", w.Code)
	}
}

// Signing a phone out keeps it from signing straight back in with its saved key; a password
// sign-in on the phone lifts that.
func TestSignPhoneOut(t *testing.T) {
	a, h, _ := loginTestApp(t)
	dev := []string{"X-AT-Device", "ph1:phonesecret"}
	w := call(h, "POST", "/api/login", "", `{"user":"alice","password":"old-password-1","kind":"app"}`, dev...)
	var ph struct{ Token, KeySeed string }
	json.Unmarshal(w.Body.Bytes(), &ph)
	if w.Code != 200 || ph.KeySeed == "" {
		t.Fatalf("phone sign-in: %d %s", w.Code, w.Body)
	}
	// alice, in a browser signed in with her password, signs the phone out
	key := a.userRec("alice").unlockKey("old-password-1")
	web := strings.Repeat("c7", 32)
	a.sessions[web] = &Session{Token: web, User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour), Priv: key}
	w = call(h, "POST", "/api/me/sessions/end", web, `{"id":"`+sessID(ph.Token)+`","device":"ph1"}`)
	if w.Code != 200 || a.sessions[ph.Token] != nil {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if d := decode[DeviceRec](a.recGet("device", "ph1")); d == nil || d.SignedOut == 0 {
		t.Fatal("phone not marked signed out")
	}
	b, _ := json.Marshal(map[string]string{"user": "alice", "seed": ph.KeySeed})
	if w := call(h, "POST", "/api/login/device", "", string(b), dev...); w.Code != 401 {
		t.Fatalf("saved key after sign-out: %d %s", w.Code, w.Body)
	}
	time.Sleep(1100 * time.Millisecond)
	if w := call(h, "POST", "/api/login", "", `{"user":"alice","password":"old-password-1","kind":"app"}`, dev...); w.Code != 200 {
		t.Fatalf("password sign-in: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/login/device", "", string(b), dev...); w.Code != 200 {
		t.Fatalf("saved key after password sign-in: %d %s", w.Code, w.Body)
	}
}
