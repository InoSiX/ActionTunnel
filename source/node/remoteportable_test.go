package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The portable tool's sign-in: two-factor or nothing, never stays, remote screens only.
func TestPortableSignIn(t *testing.T) {
	a, h, _ := loginTestApp(t)
	const login = `{"user":"alice","password":"old-password-1","kind":"portable"`
	if w := call(h, "POST", "/api/login", "", login+`}`); w.Code != 403 {
		t.Fatalf("an account without two-factor: %d %s", w.Code, w.Body)
	}
	const secret = "JBSWY3DPEHPK3PXP"
	u := a.userRec("alice")
	u.TOTP = secret
	b, _ := json.Marshal(u)
	a.db.Recs[rkey("user", "alice")].Data = b
	if w := call(h, "POST", "/api/login", "", login+`}`); w.Code != 401 {
		t.Fatalf("no code: %d %s", w.Code, w.Body)
	}
	w := call(h, "POST", "/api/login", "", login+`,"totp":"`+totpCode(secret, time.Now().Unix())+`","stay":true}`)
	var out struct {
		Portable bool
		Token    string
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || !out.Portable {
		t.Fatalf("sign-in: %d %s", w.Code, w.Body)
	}
	s := a.sessions[out.Token]
	if s.Kind != portableKind || s.Stay || time.Until(s.Exp) > portableLife {
		t.Fatalf("session %+v", s)
	}
	if w := call(h, "GET", "/api/status", out.Token, ""); !strings.Contains(w.Body.String(), `"loggedIn":true`) {
		t.Fatalf("/api/status: %s", w.Body)
	}
	if w := call(h, "GET", "/api/me", out.Token, ""); w.Code != 200 {
		t.Fatalf("/api/me: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"POST /api/me/totp", "POST /api/me/password", "GET /api/fs/list", "GET /api/users", "POST /api/me/sessions/end"} {
		var m, path string
		for i := range p {
			if p[i] == ' ' {
				m, path = p[:i], p[i+1:]
			}
		}
		if w := call(h, m, path, out.Token, `{}`); w.Code == 200 {
			t.Errorf("%s was allowed: %s", p, w.Body)
		}
	}
}
