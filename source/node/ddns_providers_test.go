package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeDNS records every request and answers from a route table.
type fakeDNS struct {
	seen []string
	hdr  []http.Header
	body []string
}

func (f *fakeDNS) serve(t *testing.T, routes map[string]func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.seen = append(f.seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		f.hdr = append(f.hdr, r.Header.Clone())
		f.body = append(f.body, string(b))
		best := ""
		for k := range routes {
			if strings.HasPrefix(r.Method+" "+r.URL.Path, k) && len(k) > len(best) {
				best = k
			}
		}
		if best != "" {
			routes[best](w, r)
			return
		}
		t.Logf("unrouted %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
}

func swap(p *string, v string) func() { old := *p; *p = v; return func() { *p = old } }

func TestDDNSUpdates(t *testing.T) {
	ctx := context.Background()
	f := &fakeDNS{}
	srv := f.serve(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"GET /desec":    func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "good") },
		"GET /noip":     func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "nochg 1.2.3.4") },
		"GET /ydns":     func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "badauth") },
		"GET /afraid/u": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "Updated 1 host(s)") },
		"GET /ipv64":    func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "good") },
		"GET /fmi":      func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "OK") },
	})
	defer srv.Close()
	defer swap(&desecUpdateAPI, srv.URL+"/desec")()
	defer swap(&noipAPI, srv.URL+"/noip")()
	defer swap(&ydnsAPI, srv.URL+"/ydns")()
	defer swap(&freednsAPI, srv.URL+"/afraid/u/")()
	defer swap(&ipv64UpdateAPI, srv.URL+"/ipv64")()
	defer swap(&freemyipAPI, srv.URL+"/fmi")()

	if err := ddnsUpdate(ctx, "desec", "Home.dedyn.io.", "", "tok1", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if f.hdr[0].Get("Authorization") != "Token tok1" || !strings.Contains(f.seen[0], "hostname=home.dedyn.io") || !strings.Contains(f.seen[0], "myipv4=1.2.3.4") {
		t.Fatalf("desec request %v %v", f.seen[0], f.hdr[0])
	}
	if err := ddnsUpdate(ctx, "noip", "me.ddns.net", "", "pw", "", "1.2.3.4"); err == nil {
		t.Fatal("No-IP without a user name should fail")
	}
	if err := ddnsUpdate(ctx, "noip", "me.ddns.net", "bob", "pw", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if u, p, ok := (&http.Request{Header: f.hdr[len(f.hdr)-1]}).BasicAuth(); !ok || u != "bob" || p != "pw" {
		t.Fatal("No-IP basic auth missing")
	}
	if err := ddnsUpdate(ctx, "ydns", "me.ydns.eu", "u", "s", "", "1.2.3.4"); err == nil || !strings.Contains(err.Error(), "badauth") {
		t.Fatalf("YDNS refusal not reported: %v", err)
	}
	if err := ddnsUpdate(ctx, "freedns", "", "", "https://sync.afraid.org/u/AbC123/", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if last := f.seen[len(f.seen)-1]; !strings.HasPrefix(last, "GET /afraid/u/AbC123/?ip=1.2.3.4") {
		t.Fatalf("FreeDNS token from the link: %s", last)
	}
	if err := ddnsUpdate(ctx, "ipv64", "me.home64.de", "", "upd", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if err := ddnsUpdate(ctx, "freemyip", "me.freemyip.com", "", "t", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if err := ddnsUpdate(ctx, "desec", "me.dedyn.io", "", "", "", "1.2.3.4"); err == nil {
		t.Fatal("a missing token should fail")
	}
}

func TestDDNSTXT(t *testing.T) {
	ctx := context.Background()
	f := &fakeDNS{}
	srv := f.serve(t, map[string]func(w http.ResponseWriter, r *http.Request){
		// deSEC
		"GET /desec/domains/": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `[{"name":"me.dedyn.io"}]`)
		},
		"PATCH /desec/domains/me.dedyn.io/rrsets/": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `[]`) },
		// Dynu
		"GET /dynu/dns/getroot/": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"statusCode":200,"id":77,"domainName":"me.freeddns.org","hostname":"www.me.freeddns.org","node":"www"}`)
		},
		"POST /dynu/dns/77/record":    func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"statusCode":200,"id":5}`) },
		"DELETE /dynu/dns/77/record/": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"statusCode":200}`) },
		// dynv6: the zone is the parent
		"GET /dynv6/zones/by-name/me.dynv6.net": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"id":9,"name":"me.dynv6.net"}`) },
		"GET /dynv6/zones/by-name/":             func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"POST /dynv6/zones/9/records":           func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"id":3}`) },
		"DELETE /dynv6/zones/9/records/3":       func(w http.ResponseWriter, r *http.Request) {},
		// IPv64
		"GET /ipv64":    func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"subdomains":{"me.home64.de":{}}}`) },
		"POST /ipv64":   func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201); io.WriteString(w, `{}`) },
		"DELETE /ipv64": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) },
		// FreeMyIP
		"GET /fmi": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "OK") },
	})
	defer srv.Close()
	defer swap(&desecAPI, srv.URL+"/desec")()
	defer swap(&dynuAPI, srv.URL+"/dynu")()
	defer swap(&dynv6API, srv.URL+"/dynv6")()
	defer swap(&ipv64API, srv.URL+"/ipv64")()
	defer swap(&freemyipAPI, srv.URL+"/fmi")()

	last := func() (string, string, http.Header) {
		i := len(f.seen) - 1
		return f.seen[i], f.body[i], f.hdr[i]
	}

	undo, err := ddnsTXT(ctx, "desec", "tk", "me.dedyn.io", "_acme-challenge.me.dedyn.io", "VAL")
	if err != nil {
		t.Fatal(err)
	}
	_, body, h := last()
	var rr []map[string]any
	json.Unmarshal([]byte(body), &rr)
	if h.Get("Authorization") != "Token tk" || len(rr) != 1 || rr[0]["subname"] != "_acme-challenge" || rr[0]["records"].([]any)[0] != `"VAL"` {
		t.Fatalf("deSEC rrset: %s", body)
	}
	undo()
	if _, body, _ = last(); !strings.Contains(body, `"records":[]`) {
		t.Fatalf("deSEC clean-up: %s", body)
	}

	undo, err = ddnsTXT(ctx, "dynu", "KEY", "www.me.freeddns.org", "_acme-challenge.www.me.freeddns.org", "V2")
	if err != nil {
		t.Fatal(err)
	}
	if _, body, h = last(); h.Get("API-Key") != "KEY" || !strings.Contains(body, `"nodeName":"_acme-challenge.www"`) || !strings.Contains(body, `"textData":"V2"`) {
		t.Fatalf("Dynu record: %s", body)
	}
	undo()
	if s, _, _ := last(); s != "DELETE /dynu/dns/77/record/5?" {
		t.Fatalf("Dynu clean-up: %s", s)
	}
	if _, err := ddnsTXT(ctx, "dynu", "", "x", "_acme-challenge.x", "v"); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("Dynu without a key: %v", err)
	}

	undo, err = ddnsTXT(ctx, "dynv6", "T6", "*.me.dynv6.net", "_acme-challenge.me.dynv6.net", "V3")
	if err != nil {
		t.Fatal(err)
	}
	if _, body, h = last(); h.Get("Authorization") != "Bearer T6" || !strings.Contains(body, `"name":"_acme-challenge"`) {
		t.Fatalf("dynv6 record: %s", body)
	}
	undo()

	undo, err = ddnsTXT(ctx, "ipv64", "AK", "me.home64.de", "_acme-challenge.me.home64.de", "V4")
	if err != nil {
		t.Fatal(err)
	}
	if _, body, h = last(); h.Get("Authorization") != "Bearer AK" || !strings.Contains(body, "add_record=me.home64.de") || !strings.Contains(body, "praefix=_acme-challenge") {
		t.Fatalf("IPv64 record: %s", body)
	}
	undo()
	if s, body, _ := last(); !strings.HasPrefix(s, "DELETE /ipv64") || !strings.Contains(body, "del_record=me.home64.de") {
		t.Fatalf("IPv64 clean-up: %s %s", s, body)
	}

	undo, err = ddnsTXT(ctx, "freemyip", "FT", "*.me.freemyip.com", "_acme-challenge.me.freemyip.com", "V5")
	if err != nil {
		t.Fatal(err)
	}
	if s, _, _ := last(); !strings.Contains(s, "domain=me.freemyip.com") || !strings.Contains(s, "txt=V5") {
		t.Fatalf("FreeMyIP: %s", s)
	}
	undo()
	if s, _, _ := last(); !strings.Contains(s, "txt=null") {
		t.Fatalf("FreeMyIP clean-up: %s", s)
	}

	if _, err := ddnsTXT(ctx, "noip", "x", "a.ddns.net", "_acme-challenge.a.ddns.net", "v"); err == nil {
		t.Fatal("No-IP cannot set TXT records")
	}
}

func TestCloudflareA(t *testing.T) {
	f := &fakeDNS{}
	srv := f.serve(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"GET /zones/z1/dns_records": func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"success":true,"result":[{"id":"r1","content":"9.9.9.9"}]}`)
		},
		"PATCH /zones/z1/dns_records/r1": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"success":true,"result":{}}`) },
		"GET /zones": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("name") == "example.com" {
				io.WriteString(w, `{"success":true,"result":[{"id":"z1"}]}`)
				return
			}
			io.WriteString(w, `{"success":true,"result":[]}`)
		},
	})
	defer srv.Close()
	defer swap(&cloudflareAPI, srv.URL)()
	if err := ddnsUpdate(context.Background(), "cloudflare", "home.example.com", "", "cf", "", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if s := f.seen[len(f.seen)-1]; !strings.HasPrefix(s, "PATCH /zones/z1/dns_records/r1") || !strings.Contains(f.body[len(f.body)-1], "1.2.3.4") {
		t.Fatalf("Cloudflare A update: %s", s)
	}
}

func TestACMEDDNSChecks(t *testing.T) {
	c := ClusterCertCfg{Src: "acme", ACMEChal: "ddns"}
	if err := acmeCheckCfg(&c, []string{"*.me.dedyn.io"}); err != nil {
		t.Fatalf("ddns with a wildcard: %v", err)
	}
	if err := acmeDDNSCheck(&c, &SiteSettings{DDNSProv: "noip", DDNSToken: "x"}); err == nil {
		t.Fatal("No-IP cannot prove the name")
	}
	if err := acmeDDNSCheck(&c, &SiteSettings{DDNSProv: "dynu", DDNSToken: "pw"}); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("Dynu without the API key: %v", err)
	}
	if err := acmeDDNSCheck(&c, &SiteSettings{DDNSProv: "desec", DDNSToken: "t"}); err != nil {
		t.Fatal(err)
	}
	d := ClusterCertCfg{Src: "acme", ACMEChal: "freemyip", ACMEDNSToken: "t"}
	if err := acmeCheckCfg(&d, []string{"home.example.com"}); err == nil {
		t.Fatal("FreeMyIP only proves freemyip.com names")
	}
	if err := acmeCheckCfg(&ClusterCertCfg{ACMEChal: "noip", ACMEDNSToken: "t"}, []string{"a.ddns.net"}); err == nil {
		t.Fatal("noip is not a DNS-01 way")
	}
	if err := acmeCheckCfg(&ClusterCertCfg{ACMEChal: "url", ACMEDNSToken: "t"}, []string{"a.b.c"}); err == nil {
		t.Fatal("url is not a DNS-01 way")
	}
}
