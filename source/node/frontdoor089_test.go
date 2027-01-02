package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func fdTestCert(t *testing.T, name string) ([]byte, []byte) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 3, 0), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
}

func fdTar(files map[string][]byte, gz bool) []byte {
	var buf bytes.Buffer
	var w io.Writer = &buf
	var z *gzip.Writer
	if gz {
		z = gzip.NewWriter(&buf)
		w = z
	}
	tw := tar.NewWriter(w)
	for n, b := range files {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: int64(len(b))})
		tw.Write(b)
	}
	tw.Close()
	if z != nil {
		z.Close()
	}
	return buf.Bytes()
}

// 0.8.9: the ASUS router's certificate download (Export) is read, plain or gzipped.
func TestFrontDoorCertFromRouterTar(t *testing.T) {
	c, k := fdTestCert(t, "myhome.asuscomm.com")
	for _, gz := range []bool{false, true} {
		gc, gk, err := certFromTar(fdTar(map[string][]byte{"etc/cert.pem": c, "etc/key.pem": k}, gz))
		if err != nil || !bytes.Equal(gc, c) || !bytes.Equal(gk, k) {
			t.Fatalf("gz=%v: %v", gz, err)
		}
	}
	if _, _, err := certFromTar(fdTar(map[string][]byte{"readme": []byte("x")}, false)); err == nil {
		t.Fatal("a download without a certificate was accepted")
	}
	if _, _, err := certFromTar([]byte("<html>Main_Login.asp</html>")); err == nil || !strings.Contains(err.Error(), "Let's Encrypt") {
		t.Fatalf("web page answer: %v", err)
	}
	if err := fdInstall(c, k, "asus"); err != nil {
		t.Fatal(err)
	}
	if fd.names[0] != "myhome.asuscomm.com" {
		t.Fatalf("names %v", fd.names)
	}
	_, k2 := fdTestCert(t, "other")
	if err := fdInstall(c, k2, "asus"); err == nil {
		t.Fatal("a key of another certificate was accepted")
	}
}

func TestFrontDoorLocation(t *testing.T) {
	tg, _ := url.Parse("https://192.168.24.101:5001")
	for in, want := range map[string]string{
		"/webman/index.cgi":                 "/dsm/webman/index.cgi",
		"https://192.168.24.101:5001/x?y=1": "/dsm/x?y=1",
		"https://example.com/login":         "https://example.com/login",
		"index.cgi":                         "index.cgi",
	} {
		if got := fdLocation(in, tg, "/dsm", false); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if got := fdCookie("id=1; Path=/; Domain=192.168.24.101; Secure"); strings.Contains(strings.ToLower(got), "domain") || !strings.Contains(got, "Secure") {
		t.Errorf("cookie %q", got)
	}
}

// 0.8.9: screens by name, a home web page under its name (signed in only, without
// Action Tunnel's cookie), its own absolute links by Referer, and the API as it was.
func TestFrontDoorPaths(t *testing.T) {
	var got *http.Request
	back := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(r.Context())
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "dsm", Path: "/", Domain: "192.168.24.101"})
		io.WriteString(w, "page "+r.URL.Path)
	}))
	defer back.Close()
	a, h, priv := loginTestApp(t)
	// a non-master cannot save the front door
	if w := call(h, "POST", "/api/frontdoor", tokGood, `{"fdOn":true}`); w.Code == 200 {
		t.Fatalf("alice saved the front door")
	}
	if w := call(h, "POST", "/api/frontdoor", tokRoot, `{"fdOn":true,"fdPaths":[{"name":"voice","target":"http://1.2.3.4"}]}`); w.Code != 400 {
		t.Fatalf("reserved name: %d %s", w.Code, w.Body)
	}
	body := `{"fdOn":true,"fdName":"myhome.asuscomm.com","fdCert":"self","fdPagesHomeOnly":true,"fdPaths":[{"name":"dsm","target":"` + back.URL + `"},{"name":"vault","target":"` + back.URL + `","who":"master"}]}`
	if w := call(h, "POST", "/api/frontdoor", tokRoot, body); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if c := a.frontDoorCfg(); !c.On || len(c.Paths) != 2 || c.outPort() != 443 {
		t.Fatalf("saved %+v", c)
	}
	// the names Action Tunnel already answers, listed with their ports
	if w := call(h, "GET", "/api/frontdoor", tokRoot, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"view":"voice"`) || !strings.Contains(w.Body.String(), `"UDP 47112"`) {
		t.Fatalf("fixed names: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/frontdoor", tokRoot, `{"fdOn":true,"fdPaths":[{"name":"webcopy","target":"http://1.2.3.4"}]}`); w.Code != 400 {
		t.Fatalf("webcopy taken by a page: %d", w.Code)
	}
	f := a.frontDoor(h)
	req := func(method, p, cookie string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://myhome.asuscomm.com"+p, nil)
		r.RemoteAddr = "203.0.113.9:5000"
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	// 1.0: /voice is the guest page (guest links point there); without a link it goes on to /#/voice
	if w := req("GET", "/voice", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "/api/guest/voice") || !strings.Contains(w.Body.String(), `location.replace("/#/voice")`) {
		t.Fatalf("/voice: %d", w.Code)
	}
	if w := req("GET", "/watch_together", ""); w.Header().Get("Location") != "/#/watch" {
		t.Fatalf("/watch_together: %s", w.Header().Get("Location"))
	}
	for p, want := range map[string]string{"/files": "/#/files", "/monitor": "/#/monitor", "/remote": "/#/remote", "/chat": "/#/chat", "/clipboard": "/#/clip", "/irc": "/#/chat"} {
		if w := req("GET", p, ""); w.Code != 302 || w.Header().Get("Location") != want {
			t.Fatalf("%s: %d %s", p, w.Code, w.Header().Get("Location"))
		}
	}
	if w := req("GET", "/dsm", ""); w.Code != 302 || w.Header().Get("Location") != "/dsm/" {
		t.Fatalf("/dsm: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := req("GET", "/dsm/", "", "Accept", "text/html"); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/?next=") {
		t.Fatalf("signed out: %d %s", w.Code, w.Header().Get("Location"))
	}
	// signed in but back from another site (Plex's sign-in): the strict cookie is not sent; the
	// page loads itself again rather than going to Action Tunnel's start and losing its address
	if w := req("GET", "/dsm/web/index.html?x=1", "", "Accept", "text/html", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Site", "cross-site"); w.Code != 200 || !strings.Contains(w.Body.String(), "location.replace(") || !strings.Contains(w.Body.String(), fdMark) {
		t.Fatalf("cross-site return: %d %s", w.Code, w.Body)
	}
	// the marked address, still without the cookie: sign in, and come back without the mark
	if w := req("GET", "/dsm/web/index.html?x=1&"+fdMark, "", "Accept", "text/html", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Site", "same-origin"); w.Header().Get("Location") != "/?next="+url.QueryEscape("/dsm/web/index.html?x=1") {
		t.Fatalf("marked, signed out: %s", w.Header().Get("Location"))
	}
	if w := req("GET", "/dsm/web/index.html?x=1", "", "Accept", "text/html", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Site", "same-origin"); w.Header().Get("Location") != "/?next="+url.QueryEscape("/dsm/web/index.html?x=1") {
		t.Fatalf("signed out, next: %s", w.Header().Get("Location"))
	}
	got = nil
	if w := req("GET", "/dsm/", "at_session=nobody");w.Code != 401 || got != nil {
		t.Fatalf("bad session reached the page: %d", w.Code)
	}
	ck := "at_session=" + tokRoot + "; id=dsm"
	// from the internet, as the web interface: only with that setting on
	if w := req("GET", "/dsm/", ck); w.Code != 403 {
		t.Fatalf("internet access off: %d", w.Code)
	}
	signedPut(t, a, "settings", "site", SiteSettings{WebInternet: true}, "root", priv)
	w := req("GET", "/dsm/webman/index.cgi?a=1", ck)
	if w.Code != 200 || got == nil || got.URL.Path != "/webman/index.cgi" || got.URL.RawQuery != "a=1" {
		t.Fatalf("proxied: %d %v %s", w.Code, got, w.Body)
	}
	if c := got.Header.Get("Cookie"); strings.Contains(c, "at_session") || !strings.Contains(c, "id=dsm") {
		t.Fatalf("cookies passed on: %q", c)
	}
	if got.Header.Get("X-Forwarded-Prefix") != "/dsm" {
		t.Fatalf("prefix header: %v", got.Header)
	}
	sc := strings.Join(w.Header().Values("Set-Cookie"), "\n")
	if strings.Contains(strings.ToLower(sc), "domain=") || !strings.Contains(sc, "at_fd_last=dsm") {
		t.Fatalf("set-cookie: %s", sc)
	}
	// the marked address with the cookie: back to the page's own address, not passed to the page
	got = nil
	if w := req("GET", "/dsm/web/index.html?"+fdMark, ck, "Accept", "text/html", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Site", "same-origin"); w.Code != 302 || w.Header().Get("Location") != "/dsm/web/index.html" || got != nil {
		t.Fatalf("marked, signed in: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := req("GET", "/dsm/web/index.html?a=1&"+fdMark+"&b=2", ck); w.Header().Get("Location") != "/dsm/web/index.html?a=1&b=2" {
		t.Fatalf("marked with a query: %s", w.Header().Get("Location"))
	}
	if w := req("GET", "/dsm/old", ck); w.Header().Get("Location") != "/dsm/new" {
		t.Fatalf("redirect: %s", w.Header().Get("Location"))
	}
	// the page's own absolute link, by the page it came from
	got = nil
	if w := req("GET", "/webapi/entry.cgi", ck, "Referer", "https://myhome.asuscomm.com/dsm/webman/index.cgi"); w.Code != 200 || got == nil || got.URL.Path != "/webapi/entry.cgi" {
		t.Fatalf("referer fallback: %d %v", w.Code, got)
	}
	// or by the last page opened
	got = nil
	if w := req("GET", "/scripts/x.js", ck+"; at_fd_last=dsm"); w.Code != 200 || got == nil {
		t.Fatalf("cookie fallback: %d", w.Code)
	}
	// Action Tunnel's own paths are never taken by a page
	got = nil
	if w := req("GET", "/api/status", ck+"; at_fd_last=dsm", "Referer", "https://myhome.asuscomm.com/dsm/"); got != nil || w.Code != 200 {
		t.Fatalf("API went to the page: %d", w.Code)
	}
	// Plex: its script asks for "/" and "/activities"; a visitor's navigation still gets Action Tunnel
	got = nil
	if w := req("GET", "/?X-Plex-Token=t", ck, "Referer", "https://myhome.asuscomm.com/dsm/web/index.html", "Accept", "application/json", "Sec-Fetch-Mode", "cors"); w.Code != 200 || got == nil || got.URL.Path != "/" {
		t.Fatalf("root fetch by the page: %d %v", w.Code, got)
	}
	got = nil
	if w := req("GET", "/activities", ck, "Referer", "https://myhome.asuscomm.com/dsm/web/index.html", "Accept", "application/json", "Sec-Fetch-Mode", "cors"); w.Code != 200 || got == nil || got.URL.Path != "/activities" {
		t.Fatalf("/activities by the page: %d %v", w.Code, got)
	}
	if w := req("GET", "/activities", ck, "Accept", "text/html", "Sec-Fetch-Mode", "navigate"); w.Header().Get("Location") != "/#/activities" {
		t.Fatalf("/activities opened: %d", w.Code)
	}
	got = nil
	if w := req("GET", "/", ck+"; at_fd_last=dsm", "Accept", "text/html", "Sec-Fetch-Mode", "navigate"); got != nil {
		t.Fatalf("Action Tunnel's start went to the page: %d", w.Code)
	}
	// master only
	a.mu.Lock()
	a.sessions["al"] = &Session{Token: "al", User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour)}
	a.mu.Unlock()
	if w := req("GET", "/vault/", "at_session=al"); w.Code != 403 {
		t.Fatalf("alice opened a master-only page: %d", w.Code)
	}
	if w := req("GET", "/dsm/", "at_session=al"); w.Code != 200 {
		t.Fatalf("alice: %d %s", w.Code, w.Body)
	}
	// the address the apps get, on the Cluster Master's entry
	a.mu.Lock()
	addr := a.frontDoorAddrLocked(a.relayHolder())
	a.mu.Unlock()
	if addr != "myhome.asuscomm.com:443" {
		t.Fatalf("app address %q", addr)
	}
}
