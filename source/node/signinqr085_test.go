package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 0.8.5: a sign-in QR code has a scan window (minutes/days) and a login length. When the
// window closes the code no longer signs in, but sign-ins already made keep going until
// their own login length ends; revoking the code still ends them.
func TestSigninQRTimeoutAndLoginLength(t *testing.T) {
	a, h, _ := loginTestApp(t)
	w := call(h, "POST", "/api/signinqr", tokRoot, `{"user":"alice","minutes":10,"loginMinutes":60}`)
	var mk struct {
		Code       string
		Exp, Login int64
	}
	json.Unmarshal(w.Body.Bytes(), &mk)
	if w.Code != 200 || mk.Login != 3600 {
		t.Fatalf("make code: %d %s", w.Code, w.Body)
	}
	id := strings.TrimPrefix(strings.SplitN(mk.Code, ".", 2)[0], "atsignin:")
	dev := []string{"X-AT-Device", "ph1:phonesecret"}

	// phone and browser scan it
	w = call(h, "POST", "/api/login/qr", "", `{"code":"`+mk.Code+`","kind":"app"}`, dev...)
	var ph struct {
		Token, KeySeed, KeyCert string
		Until                   int64
	}
	json.Unmarshal(w.Body.Bytes(), &ph)
	if w.Code != 200 || ph.Until < time.Now().Add(59*time.Minute).Unix() || ph.Until > time.Now().Add(61*time.Minute).Unix() {
		t.Fatalf("phone scan: %d %s", w.Code, w.Body)
	}
	if s := a.sessions[ph.Token]; s.Until.Unix() != ph.Until || s.Exp.After(s.Until) {
		t.Fatalf("phone session: until %v exp %v", s.Until, s.Exp)
	}
	w = call(h, "POST", "/api/login/qr", "", `{"code":"`+mk.Code+`"}`)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "at_session=") {
		t.Fatalf("browser scan: %d %s", w.Code, w.Body)
	}

	// the scan window closes: no new scans, but the sign-ins keep working
	r := a.db.Recs[rkey("signinqr", id)]
	x := decode[SigninQRRec](r)
	x.Exp = time.Now().Add(-time.Minute).Unix()
	r.Data, _ = json.Marshal(x)
	if w := call(h, "POST", "/api/login/qr", "", `{"code":"`+mk.Code+`"}`); w.Code != 401 || !strings.Contains(w.Body.String(), "expired") {
		t.Fatalf("scan after the window: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/api/me", ph.Token, ""); w.Code != 200 {
		t.Fatalf("phone after the window closed: %d %s", w.Code, w.Body)
	}

	// renewing never goes past the login length
	s := a.sessions[ph.Token]
	s.Exp = time.Now().Add(time.Minute)
	call(h, "GET", "/api/me", ph.Token, "")
	if s.Exp.After(s.Until) {
		t.Fatalf("renewed past the login length: exp %v until %v", s.Exp, s.Until)
	}

	// signing in again with the saved key keeps the same end
	b, _ := json.Marshal(map[string]any{"user": "alice", "seed": ph.KeySeed, "cert": ph.KeyCert, "until": ph.Until})
	w = call(h, "POST", "/api/login/device", "", string(b), dev...)
	var r2 struct{ Token string }
	json.Unmarshal(w.Body.Bytes(), &r2)
	if w.Code != 200 || a.sessions[r2.Token].Until.Unix() != ph.Until {
		t.Fatalf("device sign-in: %d %s", w.Code, w.Body)
	}
	b, _ = json.Marshal(map[string]any{"user": "alice", "seed": ph.KeySeed, "cert": ph.KeyCert, "until": time.Now().Add(-time.Second).Unix()})
	if w := call(h, "POST", "/api/login/device", "", string(b), dev...); w.Code != 401 {
		t.Fatalf("device sign-in after the login length: %d %s", w.Code, w.Body)
	}

	// the login length ends: signed out, with a message saying why
	s.Until, s.Exp = time.Now().Add(-time.Second), time.Now().Add(-time.Second)
	if w := call(h, "GET", "/api/me", ph.Token, ""); w.Code != 401 || !strings.Contains(w.Body.String(), "sign-in time") {
		t.Fatalf("after the login length: %d %s", w.Code, w.Body)
	}

	// revoking the code still ends every sign-in made with it
	if w := call(h, "DELETE", "/api/signinqr?id="+id, tokRoot, ""); w.Code != 200 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/api/me", r2.Token, ""); w.Code != 401 {
		t.Fatalf("after revoking: %d", w.Code)
	}
}
