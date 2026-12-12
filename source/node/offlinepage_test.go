package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 0.9.2: a front door page whose device is asleep shows a page naming it, with Wake.
func TestOfflinePage(t *testing.T) {
	a, h, priv := loginTestApp(t)
	signedPut(t, a, "settings", "site", SiteSettings{WebInternet: true}, "root", priv)
	signedPut(t, a, "node", "n9", NodeRec{Name: "SiX-PC", Nets: []ifInfo{{Name: "eth", MAC: "aa:bb:cc:dd:ee:ff", IP: "127.0.0.2", Bcast: "127.255.255.255"}}}, "root", priv)
	body := `{"fdOn":true,"fdName":"myhome.asuscomm.com","fdCert":"self","fdPaths":[{"name":"plex","title":"Plex","target":"http://127.0.0.2:1"},{"name":"other","target":"http://127.0.0.3:1"}]}`
	if w := call(h, "POST", "/api/frontdoor", tokRoot, body); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	departs.Lock()
	departs.m["n9"] = departure{State: "sleep", T: time.Now()}
	departs.Unlock()
	f := a.frontDoor(h)
	req := func(method, p, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://myhome.asuscomm.com"+p, strings.NewReader(body))
		r.RemoteAddr = "192.168.24.9:5000"
		r.Header.Set("Cookie", "at_session="+tokRoot)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	nav := []string{"Accept", "text/html", "Sec-Fetch-Mode", "navigate"}
	w := req("GET", "/plex/web/", "", nav...)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SiX-PC is asleep") || !strings.Contains(w.Body.String(), `id="wake"`) {
		t.Fatalf("asleep: %d %s", w.Code, w.Body)
	}
	// a script gets the plain error
	if w := req("GET", "/plex/api", "", "Accept", "application/json", "Sec-Fetch-Mode", "cors"); w.Code != 502 || strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("script: %d %s", w.Code, w.Body)
	}
	// an unknown device: no Wake button
	w = req("GET", "/other/", "", nav...)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "Nothing answers at 127.0.0.3:1") || strings.Contains(w.Body.String(), `id="wake"`) {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
	// Wake: only from the page itself
	if w := req("POST", "/__at/wake", `{"name":"plex"}`); w.Code != 403 {
		t.Fatalf("wake without origin: %d %s", w.Code, w.Body)
	}
	if w := req("POST", "/__at/wake", `{"name":"plex"}`, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != 403 {
		t.Fatalf("cross-site wake: %d", w.Code)
	}
	w = req("POST", "/__at/wake", `{"name":"plex"}`, "Origin", "https://myhome.asuscomm.com", "Sec-Fetch-Site", "same-origin")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("wake: %d %s", w.Code, w.Body)
	}
	if w := req("POST", "/__at/wake", `{"name":"other"}`, "Origin", "https://myhome.asuscomm.com"); w.Code != 404 {
		t.Fatalf("wake unknown: %d %s", w.Code, w.Body)
	}
	_ = http.MethodGet
}
