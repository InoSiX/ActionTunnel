package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 1.0: the tunnel's loopback server offers the guest page, its files and its voice, nothing else.
func TestVoiceTunnelHandler(t *testing.T) {
	a := &App{dir: t.TempDir()}
	h := a.voiceGuestHandler()
	get := func(p string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:5555"+p, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, p := range []string{"/voice", "/guest"} {
		w := get(p)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "/api/guest/voice") || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	if w := get("/assets/voice-kit.js"); w.Code != 200 {
		t.Fatalf("asset: %d", w.Code)
	}
	for _, p := range []string{"/", "/api/site", "/api/voice/guests", "/drop", "/api/mumble"} {
		if w := get(p); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s reachable through the tunnel: %d", p, w.Code)
		}
	}
	// the guest's own address and the public name, as the tunnel passed them on
	voiceTun.Lock()
	voiceTun.host = "abc-def.trycloudflare.com"
	voiceTun.Unlock()
	defer func() { voiceTun.Lock(); voiceTun.host = ""; voiceTun.Unlock() }()
	r := httptest.NewRequest("GET", "http://127.0.0.1:5555/api/guest/voice", nil)
	r.Header.Set("Cf-Connecting-Ip", "198.51.100.7")
	r.Header.Set("Origin", "https://abc-def.trycloudflare.com")
	voiceTunFixRequest(r)
	if clientIP(r) != "198.51.100.7" || r.Host != "abc-def.trycloudflare.com" {
		t.Fatalf("ip %s host %s", clientIP(r), r.Host)
	}
	r = httptest.NewRequest("GET", "http://127.0.0.1:5555/api/guest/voice", nil)
	r.Header.Set("Origin", "https://evil.example")
	voiceTunFixRequest(r)
	if r.Host == "evil.example" {
		t.Fatal("another site's origin was taken as the host")
	}
}
