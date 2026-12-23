package main

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPSUpgrade(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	s.Listener = upgradeListener{s.Listener}
	s.StartTLS()
	defer s.Close()
	resp, err := s.Client().Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "ok" {
		t.Fatalf("HTTPS answered %q", b)
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	plain := strings.Replace(s.URL, "https://", "http://", 1)
	resp, err = cl.Get(plain + "/x/y?z=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 307 || resp.Header.Get("Location") != s.URL+"/x/y?z=1" {
		t.Fatalf("got %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestTrustedLink(t *testing.T) {
	page := http.StatusOK
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/status" {
			io.WriteString(w, `{"node":"n1","siteId":"s1"}`)
			return
		}
		w.WriteHeader(page)
	}))
	defer s.Close()
	old := trustedTransport
	defer func() { trustedTransport = old }()
	// the test server's certificate is for example.com; dial it whatever name is asked
	tr := s.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = nil
	tr.Dial = func(network, _ string) (net.Conn, error) { return net.Dial(network, s.Listener.Addr().String()) }
	trustedTransport = tr
	node := func(id string) func(trustedStatus) bool { return func(st trustedStatus) bool { return st.Node == id } }
	list := []string{"https://untrusted.invalid", "https://example.com:47110"}
	if got := trustedLink(list, node("n1")); got != list[1] {
		t.Fatalf("got %q", got)
	}
	if got := trustedLink(list, node("other")); got != "" {
		t.Fatalf("another device answered, got %q", got)
	}
	page = http.StatusForbidden
	if got := trustedLink(list, node("n1")); got != "" {
		t.Fatalf("refused page, got %q", got)
	}
	// a certificate nothing trusts
	trustedTransport = &http.Transport{Dial: tr.Dial, TLSClientConfig: &tls.Config{}}
	page = http.StatusOK
	if got := trustedLink(list, node("n1")); got != "" {
		t.Fatalf("untrusted certificate, got %q", got)
	}
}
