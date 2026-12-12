package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// 0.9.2: three wrong web sign-ins from an internet address block it for twelve hours (a
// record the whole cluster gets); home network addresses and paired phones are never
// blocked; a user manager lifts the block.
func TestWebSigninBan(t *testing.T) {
	a, h, _ := loginTestApp(t)
	b, _ := json.Marshal(SiteSettings{WebInternet: true})
	a.db.Recs[rkey("settings", "site")] = &Record{Kind: "settings", ID: "site", Ver: 1, Data: b}
	from := func(ip, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(body))
		r.RemoteAddr = ip + ":5000"
		r.Header.Set("X-AT", "1")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	wrong, right := `{"user":"alice","password":"nope-nope-nope"}`, `{"user":"alice","password":"old-password-1"}`
	for i := 0; i < 2; i++ {
		if w := from("203.0.113.9", wrong); w.Code != 401 {
			t.Fatalf("try %d: %d %s", i, w.Code, w.Body)
		}
	}
	if a.recGet("ipban", "203.0.113.9") != nil {
		t.Fatal("blocked after two tries")
	}
	from("203.0.113.9", wrong)
	if a.recGet("ipban", "203.0.113.9") == nil {
		t.Fatal("not blocked after three tries")
	}
	if w := from("203.0.113.9", right); w.Code != 403 || !strings.Contains(w.Body.String(), "blocked") {
		t.Fatalf("blocked address signed in: %d %s", w.Code, w.Body)
	}
	// a paired phone at the same address is not blocked
	if w := from("203.0.113.9", `{"user":"alice","password":"old-password-1","kind":"app"}`, "X-AT-Device", "ph1:phonesecret"); w.Code != 200 {
		t.Fatalf("paired phone refused: %d %s", w.Code, w.Body)
	}
	// home network: never blocked
	for i := 0; i < 3; i++ {
		from("192.168.1.20", wrong)
	}
	if a.recGet("ipban", "192.168.1.20") != nil || !a.ipBannedLocked("192.168.1.20").IsZero() {
		t.Fatal("home network address blocked")
	}
	// another device's record blocks here too, a forged long block is refused
	if err := a.validRec(&Record{Kind: "ipban", ID: "198.51.100.1", Origin: a.node.NodeID, Data: []byte(`{"until":99999999999}`)}, nil); err == nil {
		t.Fatal("block longer than 12 hours accepted")
	}
	if w := call(h, "GET", "/api/ipbans", tokRoot, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "203.0.113.9") {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/ipbans/lift", tokRoot, `{"ip":"203.0.113.9"}`); w.Code != 200 {
		t.Fatalf("lift: %d %s", w.Code, w.Body)
	}
	if w := from("203.0.113.9", right); w.Code != 200 {
		t.Fatalf("sign-in after lift: %d %s", w.Code, w.Body)
	}
}
