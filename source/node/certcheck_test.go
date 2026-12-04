package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPSCheckReadsCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o := (&App{}).httpsCheck(ctx, s.URL, "example.com")
	if o.Written != "https" || !o.HTTPS.Answers || len(o.Chain) == 0 {
		t.Fatalf("no certificate: %+v", o)
	}
	if !o.NameMatch || o.Trusted {
		t.Fatalf("name %v trusted %v", o.NameMatch, o.Trusted)
	}
	o = (&App{}).httpsCheck(ctx, s.URL, "router.lan")
	if o.NameMatch || !strings.Contains(strings.Join(o.Advice, " "), "not for router.lan") {
		t.Fatalf("name mismatch not reported: %v", o.Advice)
	}
}

func TestHTTPSAdviceRedirect(t *testing.T) {
	o := httpsCheckOut{Written: "http", HTTP: httpSide{URL: "http://r", Answers: true, Status: 302, Location: "https://r:8443/", ToHTTPS: true}}
	if a := strings.Join(httpsAdvice(o, "r"), " "); !strings.Contains(a, "sends the browser on to https://r:8443/") {
		t.Fatal(a)
	}
	if !schemeWritten("HTTP://x") || schemeWritten("x:80") {
		t.Fatal("schemeWritten")
	}
}
