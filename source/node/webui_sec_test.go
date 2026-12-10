package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSafeOctoStreamCT(t *testing.T) {
	okCases := []struct {
		in   string
		want string
	}{
		{"image/jpeg", "image/jpeg"},
		{"IMAGE/PNG; charset=binary", "image/png"},
		{"image/webp", "image/webp"},
		{"image/gif", "image/gif"},
		{"multipart/x-mixed-replace; boundary=boundarydonotcross", "multipart/x-mixed-replace; boundary=boundarydonotcross"},
		{"multipart/x-mixed-replace; boundary=frame; extra=drop", "multipart/x-mixed-replace; boundary=frame"},
	}
	for _, tc := range okCases {
		got, ok := safeOctoStreamCT(tc.in)
		if !ok || got != tc.want {
			t.Errorf("safeOctoStreamCT(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
		}
	}
	badCases := []string{
		"",
		"text/html",
		"text/html; charset=utf-8",
		"image/svg+xml",
		"application/javascript",
		"application/octet-stream",
		"not a media type /;;",
	}
	for _, raw := range badCases {
		if got, ok := safeOctoStreamCT(raw); ok {
			t.Errorf("safeOctoStreamCT(%q) = (%q, true), want false", raw, got)
		}
	}
}

func TestOctoStreamContentTypeAndHeaders(t *testing.T) {
	var upstreamCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", upstreamCT)
		w.WriteHeader(200)
		w.Write([]byte("frame-bytes"))
	}))
	defer srv.Close()

	o := &octo{
		base:      srv.URL,
		cl:        srv.Client(),
		stream:    srv.Client(),
		streamURL: srv.URL,
	}

	for _, bad := range []string{"text/html; charset=utf-8", "image/svg+xml", ""} {
		upstreamCT = bad
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/connector/stream", nil)
		o.Stream(rec, req)
		if rec.Code != 502 {
			t.Errorf("upstream Content-Type %q: got status %d, want 502", bad, rec.Code)
		}
	}

	for _, good := range []struct {
		in   string
		want string
	}{
		{"image/jpeg", "image/jpeg"},
		{"multipart/x-mixed-replace; boundary=mjpeg", "multipart/x-mixed-replace; boundary=mjpeg"},
	} {
		upstreamCT = good.in
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/connector/stream", nil)
		o.Stream(rec, req)
		if rec.Code != 200 {
			t.Fatalf("upstream Content-Type %q: got status %d, want 200", good.in, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != good.want {
			t.Errorf("Content-Type = %q, want %q", got, good.want)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
			t.Errorf("Content-Security-Policy = %q, want default-src 'none'", got)
		}
		if rec.Body.String() != "frame-bytes" {
			t.Errorf("body = %q, want frame-bytes", rec.Body.String())
		}
	}
}

func TestCSPHeaders(t *testing.T) {
	a := &App{db: SiteDB{Recs: map[string]*Record{}}}
	h := a.routes()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	h.ServeHTTP(rec, req)
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"object-src 'none'", "base-uri 'self'", "'unsafe-inline'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q missing %q", csp, want)
		}
	}
}

func TestApplyKeepAwake(t *testing.T) {
	var nn NodeConf
	if nn.KeepAwakeOff {
		t.Fatal("default KeepAwakeOff should be false (keep awake ON by default)")
	}
	applyKeepAwake(&nn, map[string]json.RawMessage{"keepAwake": json.RawMessage("false")})
	if !nn.KeepAwakeOff {
		t.Error("keepAwake=false should set KeepAwakeOff=true")
	}
	applyKeepAwake(&nn, map[string]json.RawMessage{"name": json.RawMessage(`"pc"`)})
	if !nn.KeepAwakeOff {
		t.Error("unrelated setting update should preserve KeepAwakeOff=true")
	}
	applyKeepAwake(&nn, map[string]json.RawMessage{"keepAwake": json.RawMessage("true")})
	if nn.KeepAwakeOff {
		t.Error("keepAwake=true should set KeepAwakeOff=false")
	}
	nn.KeepAwakeOff = true
	applyKeepAwake(&nn, map[string]json.RawMessage{
		"keepAwake":    json.RawMessage("true"),
		"keepAwakeOff": json.RawMessage("true"),
	})
	if !nn.KeepAwakeOff {
		t.Error("explicit keepAwakeOff should not be overridden by keepAwake")
	}
}
