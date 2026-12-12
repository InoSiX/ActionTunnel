package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 0.9.2: another device refusing this one (401/423) reaches the page as 403, so the page
// keeps its own session instead of signing out and starting again in a loop.
func TestProxyRemoteRefusal(t *testing.T) {
	f := recCluster(t)
	for _, code := range []int{401, 423} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fail(w, code, "node authentication failed")
		}))
		u := strings.TrimPrefix(srv.URL, "https://")
		host, port, _ := net.SplitHostPort(u)
		f.a.mu.Lock()
		f.a.recPut("node", "n9", NodeRec{Name: "Gone", Kind: "node"}, false, "", nil)
		if f.a.online == nil {
			f.a.online, f.a.unreach = map[string]time.Time{}, map[string]time.Time{}
		}
		if f.a.addrs == nil {
			f.a.addrs = map[string]string{}
		}
		f.a.addrs["n9"] = net.JoinHostPort(host, port)
		f.a.mu.Unlock()
		r := httptest.NewRequest("GET", "/api/chat", nil)
		r.RemoteAddr = "192.168.1.5:5000"
		r.Header.Set("X-AT", "1")
		r.Header.Set("X-AT-Node", "n9")
		r.Header.Set("Authorization", "Bearer "+tokRoot)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		srv.Close()
		if w.Code != 403 || w.Header().Get("X-AT-Remote-Refused") != "1" || !strings.Contains(w.Body.String(), "Gone refused this request") {
			t.Fatalf("remote %d: got %d %q %s", code, w.Code, w.Header(), w.Body)
		}
		// this device's own session is untouched
		if w := call(f.h, "GET", "/api/me", tokRoot, ""); w.Code != 200 {
			t.Fatalf("local session after remote %d: %d", code, w.Code)
		}
	}
}
