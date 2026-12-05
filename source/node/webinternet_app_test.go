package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The app's in-app screens (remote screen, media rooms, voice) load the web interface's page
// with the phone's own session; away from home that page must open even when the web
// interface is off for the internet, while a browser still gets the refusal.
func TestRootPageFromInternet(t *testing.T) {
	a, h := mcpTestApp(t)
	put := func(kind, id string, v any) {
		b, _ := json.Marshal(v)
		a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
	}
	tokApp, tokGone := strings.Repeat("c3", 32), strings.Repeat("d4", 32)
	put("device", "ph1", DeviceRec{Name: "S26", Kind: "android", Owner: "alice"})
	put("device", "ph2", DeviceRec{Name: "Old", Kind: "android", Owner: "alice", Revoked: true})
	a.sessions[tokApp] = &Session{Token: tokApp, User: "alice", Kind: "app", Device: "ph1", Exp: time.Now().Add(time.Hour)}
	a.sessions[tokGone] = &Session{Token: tokGone, User: "alice", Kind: "app", Device: "ph2", Exp: time.Now().Add(time.Hour)}

	get := func(ip, tok string) int {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = ip + ":5000"
		if tok != "" {
			r.AddCookie(&http.Cookie{Name: "at_session", Value: tok})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const away = "203.0.113.9"
	if c := get(away, ""); c != 403 {
		t.Fatalf("browser from the internet: %d, want 403", c)
	}
	if c := get(away, tokGood); c != 403 {
		t.Fatalf("browser session from the internet: %d, want 403", c)
	}
	if c := get(away, tokGone); c != 403 {
		t.Fatalf("removed phone from the internet: %d, want 403", c)
	}
	if c := get(away, tokApp); c == 403 {
		t.Fatalf("paired phone from the internet was refused")
	}
	if c := get("192.168.1.5", ""); c == 403 {
		t.Fatalf("home network was refused")
	}
}
