package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With the web interface closed to the internet, pages under a name still open from it
// after their own sign-in, which opens nothing else; the option turns that off.
func TestFrontDoorPagesFromInternet(t *testing.T) {
	back := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := r.Header.Get("Cookie"); strings.Contains(c, "at_") {
			t.Errorf("page got %q", c)
		}
		io.WriteString(w, "the page")
	}))
	defer back.Close()
	a, h, _ := loginTestApp(t)
	fdh := a.frontDoor(h)
	save := func(extra string) {
		body := `{"fdOn":true,"fdCert":"self"` + extra + `,"fdPaths":[{"name":"plex","target":"` + back.URL + `"}]}`
		if w := call(h, "POST", "/api/frontdoor", tokRoot, body); w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
	}
	do := func(method, path, body string, hdr map[string]string, ck ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "203.0.113.9:5000"
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		for _, c := range ck {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		fdh.ServeHTTP(w, r)
		return w
	}
	nav := map[string]string{"Accept": "text/html", "Sec-Fetch-Mode": "navigate"}
	xat := map[string]string{"X-AT": "1", "Content-Type": "application/json"}
	good := `{"user":"alice","password":"old-password-1"}`

	save("")
	if w := do("GET", "/plex/", "", nav); w.Code != 401 || !strings.Contains(w.Body.String(), "/__at/signin") {
		t.Fatalf("signed out: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/__at/signin", good, nil); w.Code != 403 {
		t.Fatalf("without X-AT: %d", w.Code)
	}
	if w := do("POST", "/api/login", good, xat); w.Code != 403 {
		t.Fatalf("web sign-in from outside: %d %s", w.Code, w.Body)
	}
	w := do("POST", "/__at/signin", good, xat)
	if w.Code != 200 || strings.Contains(w.Body.String(), "token") {
		t.Fatalf("sign-in: %d %s", w.Code, w.Body)
	}
	var ck *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == pagesCookie {
			ck = c
		}
		if c.Name == "at_session" {
			t.Fatal("got a web session cookie")
		}
	}
	if ck == nil {
		t.Fatal("no pages cookie")
	}
	if w := do("GET", "/plex/", "", nav, ck); w.Code != 200 || w.Body.String() != "the page" {
		t.Fatalf("page: %d %s", w.Code, w.Body)
	}
	// the session opens nothing of Action Tunnel's, however it is sent
	as := &http.Cookie{Name: "at_session", Value: ck.Value}
	for _, p := range []string{"/", "/api/frontdoor", "/api/site"} {
		if w := do("GET", p, "", nil, as); w.Code < 400 {
			t.Fatalf("%s with a pages session as at_session: %d", p, w.Code)
		}
	}
	if w := do("GET", "/api/site", "", map[string]string{"Authorization": "Bearer " + ck.Value}); w.Code < 400 {
		t.Fatalf("bearer: %d", w.Code)
	}
	// turned off: the session no longer gets through, and there is no sign-in
	save(`,"fdPagesHomeOnly":true`)
	if w := do("GET", "/plex/", "", nav, ck); w.Code != 403 {
		t.Fatalf("option off: %d", w.Code)
	}
	if w := do("POST", "/__at/signin", good, xat); w.Code != 403 {
		t.Fatalf("sign-in with option off: %d", w.Code)
	}
}
