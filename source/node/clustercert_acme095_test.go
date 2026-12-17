package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/acme"
)

func TestACMECheckCfg(t *testing.T) {
	for _, tc := range []struct {
		c     ClusterCertCfg
		names []string
		ok    bool
	}{
		{ClusterCertCfg{}, []string{"home.example.com"}, true},
		{ClusterCertCfg{}, nil, false},
		{ClusterCertCfg{}, []string{"*.example.com"}, false},
		{ClusterCertCfg{ACMEChal: "cloudflare", ACMEDNSToken: "t"}, []string{"*.example.com"}, true},
		{ClusterCertCfg{ACMEChal: "cloudflare"}, []string{"a.example.com"}, false},
		{ClusterCertCfg{ACMEChal: "duckdns", ACMEDNSToken: "t"}, []string{"me.duckdns.org"}, true},
		{ClusterCertCfg{ACMEChal: "duckdns", ACMEDNSToken: "t"}, []string{"a.example.com"}, false},
		{ClusterCertCfg{}, []string{"192.168.1.2"}, false},
		{ClusterCertCfg{ACMECA: "zerossl"}, []string{"a.example.com"}, false},
		{ClusterCertCfg{ACMECA: "zerossl", ACMEEmail: "a@b.c"}, []string{"a.example.com"}, true},
		{ClusterCertCfg{ACMECA: "google"}, []string{"a.example.com"}, false},
		{ClusterCertCfg{ACMECA: "custom", ACMEURL: "http://x/dir"}, []string{"a.example.com"}, false},
		{ClusterCertCfg{ACMECA: "custom", ACMEURL: "https://x/dir"}, []string{"a.example.com"}, true},
		{ClusterCertCfg{ACMECA: "nope"}, []string{"a.example.com"}, false},
	} {
		if err := acmeCheckCfg(&tc.c, tc.names); (err == nil) != tc.ok {
			t.Errorf("%+v %v: err %v, want ok=%v", tc.c, tc.names, err, tc.ok)
		}
	}
}

func TestACMEDue(t *testing.T) {
	mk := func(names []string, from, to time.Time) *certSlot {
		l := &x509.Certificate{DNSNames: names, NotBefore: from, NotAfter: to}
		return &certSlot{cert: &tls.Certificate{Leaf: l}, notAfter: to, conn: "letsencrypt"}
	}
	now := time.Now()
	if acmeDue(mk([]string{"a.x.com"}, now.Add(-10*24*time.Hour), now.Add(80*24*time.Hour)), []string{"a.x.com"}, "letsencrypt") {
		t.Error("fresh certificate is due")
	}
	if !acmeDue(mk([]string{"a.x.com"}, now.Add(-70*24*time.Hour), now.Add(20*24*time.Hour)), []string{"a.x.com"}, "letsencrypt") {
		t.Error("a third of its life left, not due")
	}
	if !acmeDue(mk([]string{"a.x.com"}, now, now.Add(80*24*time.Hour)), []string{"b.x.com"}, "letsencrypt") {
		t.Error("other names, not due")
	}
	if !acmeDue(mk([]string{"a.x.com"}, now, now.Add(80*24*time.Hour)), []string{"a.x.com"}, "zerossl") {
		t.Error("other authority, not due")
	}
	if !acmeDue(&certSlot{}, []string{"a.x.com"}, "letsencrypt") {
		t.Error("empty slot, not due")
	}
}

func TestDecodeEABKey(t *testing.T) {
	for _, s := range []string{"aGVsbG8td29ybGQ", "aGVsbG8td29ybGQ=", " aGVsbG8td29ybGQ= "} {
		if b, err := decodeEABKey(s); err != nil || string(b) != "hello-world" {
			t.Errorf("%q: %q %v", s, b, err)
		}
	}
	if _, err := decodeEABKey("!!"); err == nil {
		t.Error("bad key accepted")
	}
}

func TestZeroSSLEAB(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		r.ParseForm()
		if r.Method != "POST" || r.Form.Get("email") != "me@example.com" {
			w.Write([]byte(`{"success":false,"error":{"code":2901}}`))
			return
		}
		w.Write([]byte(`{"success":true,"eab_kid":"kid1","eab_hmac_key":"aGVsbG8"}`))
	}))
	defer srv.Close()
	old := zeroSSLAPI
	zeroSSLAPI = srv.URL
	defer func() { zeroSSLAPI = old }()
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		kid, key, err := zeroSSLEAB(t.Context(), dir, "me@example.com")
		if err != nil || kid != "kid1" || key != "aGVsbG8" {
			t.Fatalf("%s %s %v", kid, key, err)
		}
	}
	if calls != 1 {
		t.Errorf("asked %d times, want once (kept on disk)", calls)
	}
	if _, _, err := zeroSSLEAB(t.Context(), dir, "other@example.com"); err == nil {
		t.Error("refusal not reported")
	}
}

func TestDuckDNSTXT(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.RawQuery)
		if r.URL.Query().Get("token") != "tok" {
			w.Write([]byte("KO"))
			return
		}
		w.Write([]byte("OK"))
	}))
	defer srv.Close()
	old := duckDNSAPI
	duckDNSAPI = srv.URL
	defer func() { duckDNSAPI = old }()
	undo, err := duckDNSTXT(t.Context(), "tok", "*.me.duckdns.org", "VAL")
	if err != nil {
		t.Fatal(err)
	}
	undo()
	if len(got) != 2 || !strings.Contains(got[0], "domains=me") || !strings.Contains(got[0], "txt=VAL") || !strings.Contains(got[1], "clear=true") {
		t.Errorf("requests: %v", got)
	}
	if _, err := duckDNSTXT(t.Context(), "bad", "me.duckdns.org", "VAL"); err == nil {
		t.Error("refused token not reported")
	}
}

// fakeCloudflare: zones example.com; TXT records go to set (and to challtestsrv when given).
func fakeCloudflare(t *testing.T, set func(name, val string, del bool)) *httptest.Server {
	recs := map[string][2]string{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-token" {
			w.WriteHeader(403)
			w.Write([]byte(`{"success":false,"errors":[{"message":"Invalid API Token"}]}`))
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/zones":
			if r.URL.Query().Get("name") == "example.com" {
				w.Write([]byte(`{"success":true,"result":[{"id":"z1"}]}`))
			} else {
				w.Write([]byte(`{"success":true,"result":[]}`))
			}
		case r.Method == "POST" && r.URL.Path == "/zones/z1/dns_records":
			var in struct{ Type, Name, Content string }
			json.NewDecoder(r.Body).Decode(&in)
			id := fmt.Sprint("r", len(recs)+1)
			recs[id] = [2]string{in.Name, in.Content}
			set(in.Name, in.Content, false)
			fmt.Fprintf(w, `{"success":true,"result":{"id":%q}}`, id)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records/"):
			id := strings.TrimPrefix(r.URL.Path, "/zones/z1/dns_records/")
			if rc, ok := recs[id]; ok {
				set(rc[0], rc[1], true)
				delete(recs, id)
			}
			w.Write([]byte(`{"success":true,"result":{}}`))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"success":false,"errors":[{"message":"not found"}]}`))
		}
	}))
}

func TestCloudflareTXT(t *testing.T) {
	var log []string
	srv := fakeCloudflare(t, func(n, v string, del bool) { log = append(log, fmt.Sprint(n, "=", v, " del=", del)) })
	defer srv.Close()
	old := cloudflareAPI
	cloudflareAPI = srv.URL
	defer func() { cloudflareAPI = old }()
	undo, err := cloudflareTXT(t.Context(), "cf-token", "_acme-challenge.a.example.com", "V1")
	if err != nil {
		t.Fatal(err)
	}
	undo()
	if len(log) != 2 || log[0] != "_acme-challenge.a.example.com=V1 del=false" || log[1] != "_acme-challenge.a.example.com=V1 del=true" {
		t.Errorf("records: %v", log)
	}
	if _, err := cloudflareTXT(t.Context(), "cf-token", "_acme-challenge.a.other.org", "V1"); err == nil || !strings.Contains(err.Error(), "no Cloudflare zone") {
		t.Errorf("no zone: %v", err)
	}
	if _, err := cloudflareTXT(t.Context(), "bad", "_acme-challenge.a.example.com", "V1"); err == nil || !strings.Contains(err.Error(), "Invalid API Token") {
		t.Errorf("bad token: %v", err)
	}
}

// TestACMEALPNConfig: a TLS-ALPN-01 hello gets the check's certificate; others the usual one.
func TestACMEALPNConfig(t *testing.T) {
	own := selfCertForTest(t)
	cfg := withClusterCert(own)
	chk := &tls.Certificate{Certificate: [][]byte{{1}}}
	acmeALPN.Lock()
	acmeALPN.m["home.example.com"] = chk
	acmeALPN.Unlock()
	defer func() { acmeALPN.Lock(); delete(acmeALPN.m, "home.example.com"); acmeALPN.Unlock() }()
	c, _ := cfg.GetConfigForClient(&tls.ClientHelloInfo{ServerName: "home.example.com", SupportedProtos: []string{acme.ALPNProto}})
	if c == nil || len(c.Certificates) != 1 || c.NextProtos[0] != acme.ALPNProto {
		t.Fatalf("check hello: %+v", c)
	}
	if c, _ := cfg.GetConfigForClient(&tls.ClientHelloInfo{ServerName: "home.example.com", SupportedProtos: []string{"h2"}}); c != nil {
		t.Error("an ordinary hello got the check's certificate")
	}
	if c, _ := cfg.GetConfigForClient(&tls.ClientHelloInfo{ServerName: "other.example.com", SupportedProtos: []string{acme.ALPNProto}}); c != nil {
		t.Error("a name not being checked got a certificate")
	}
}

func selfCertForTest(t *testing.T) tls.Certificate {
	dir := t.TempDir()
	c, err := tls.LoadX509KeyPair(writeSelfCert(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func writeSelfCert(t *testing.T, dir string) (string, string) {
	cmd := exec.Command("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-days", "1", "-subj", "/CN=test",
		"-keyout", filepath.Join(dir, "k.pem"), "-out", filepath.Join(dir, "c.pem"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("openssl: %v %s", err, out)
	}
	return filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
}

// TestACMEPebble: the whole order against Pebble (Let's Encrypt's test server), each way of
// proving the name. Runs when PEBBLE_DIR names a folder with pebble and pebble-challtestsrv
// (go install github.com/letsencrypt/pebble/v2/cmd/...@latest) and PEBBLE_SRC the pebble
// module's source (for its test certificates).
func TestACMEPebble(t *testing.T) {
	bin, src := os.Getenv("PEBBLE_DIR"), os.Getenv("PEBBLE_SRC")
	if bin == "" || src == "" {
		t.Skip("PEBBLE_DIR / PEBBLE_SRC not set")
	}
	const nodePort = 48110
	tlsPort := nodePort + 1
	httpPort := nodePort + 8
	dir := t.TempDir()
	conf := fmt.Sprintf(`{"pebble":{"listenAddress":"127.0.0.1:14000","managementListenAddress":"127.0.0.1:15000","certificate":%q,"privateKey":%q,"httpPort":%d,"tlsPort":%d,"externalAccountBindingRequired":false,"retryAfter":{"authz":1,"order":1},"keyAlgorithm":"ecdsa","profiles":{"default":{"validityPeriod":7776000}}}}`,
		filepath.Join(src, "test/certs/localhost/cert.pem"), filepath.Join(src, "test/certs/localhost/key.pem"), httpPort, tlsPort)
	os.WriteFile(filepath.Join(dir, "pebble.json"), []byte(conf), 0o600)
	cts := exec.Command(filepath.Join(bin, "pebble-challtestsrv"), "-defaultIPv4", "127.0.0.1", "-defaultIPv6", "", "-http01", "", "-https01", "", "-tlsalpn01", "", "-doh", "",
		"-dnsserver", "127.0.0.1:8053", "-management", "127.0.0.1:8055")
	peb := exec.Command(filepath.Join(bin, "pebble"), "-config", filepath.Join(dir, "pebble.json"), "-dnsserver", "127.0.0.1:8053")
	peb.Env = append(os.Environ(), "PEBBLE_VA_NOSLEEP=1", "PEBBLE_WFE_NONCEREJECT=0", "PEBBLE_AUTHZREUSE=0")
	for _, c := range []*exec.Cmd{cts, peb} {
		c.Stdout, c.Stderr = io.Discard, io.Discard
		if os.Getenv("PEBBLE_LOG") != "" {
			c.Stdout, c.Stderr = os.Stderr, os.Stderr
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer c.Process.Kill()
	}
	// trust Pebble's own HTTPS certificate
	pool := x509.NewCertPool()
	ca, _ := os.ReadFile(filepath.Join(src, "test/certs/pebble.minica.pem"))
	pool.AppendCertsFromPEM(ca)
	acmeHTTPClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 30 * time.Second}
	acmeUseUPnP = false
	oldRes := txtResolvers
	txtResolvers = []string{"127.0.0.1:8053"}
	defer func() { acmeHTTPClient, acmeUseUPnP, txtResolvers = nil, true, oldRes }()
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", "127.0.0.1:14000"); err == nil {
			c.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// a device port that answers TLS-ALPN-01 (as every Action Tunnel port does)
	own := selfCertForTest(t)
	ln, err := tls.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", tlsPort), withClusterCert(own))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	// Cloudflare stand-in that sets the TXT records in challtestsrv's DNS
	cf := fakeCloudflare(t, func(name, val string, del bool) {
		path := "/set-txt"
		if del {
			path = "/clear-txt"
		}
		b, _ := json.Marshal(map[string]string{"host": name + ".", "value": val})
		if r, err := http.Post("http://127.0.0.1:8055"+path, "application/json", bytes.NewReader(b)); err == nil {
			r.Body.Close()
		}
	})
	defer cf.Close()
	oldCF := cloudflareAPI
	cloudflareAPI = cf.URL
	defer func() { cloudflareAPI = oldCF }()

	a := &App{dir: dir}
	a.node.Port = nodePort
	for _, tc := range []struct {
		way   string
		names []string
	}{
		{"tls", []string{"home.example.com"}},
		{"http", []string{"home.example.com", "www.example.com"}},
		{"cloudflare", []string{"example.com", "*.example.com"}},
	} {
		t.Run(tc.way, func(t *testing.T) {
			cfg := ClusterCertCfg{Src: "acme", ACMECA: "custom", ACMEURL: "https://127.0.0.1:14000/dir", ACMEChal: tc.way, ACMEDNSToken: "cf-token", ACMENames: tc.names}
			if err := acmeCheckCfg(&cfg, tc.names); err != nil {
				t.Fatal(err)
			}
			chain, key, err := a.acmeObtain(cfg, tc.names)
			if err != nil {
				t.Fatal(err)
			}
			pair, err := tls.X509KeyPair(chain, key)
			if err != nil {
				t.Fatal(err)
			}
			leaf, _ := x509.ParseCertificate(pair.Certificate[0])
			if strings.Join(leaf.DNSNames, ",") != strings.Join(tc.names, ",") && len(leaf.DNSNames) != len(tc.names) {
				t.Errorf("names %v, want %v", leaf.DNSNames, tc.names)
			}
			// it goes into the slot and is served for its names
			ccClear("main")
			defer ccClear("main")
			if err := ccInstall("main", chain, key, "acme", "custom:"+cfg.ACMEURL); err != nil {
				t.Fatal(err)
			}
			if c := clusterCertForSNI(strings.TrimPrefix(tc.names[len(tc.names)-1], "*.")); c == nil {
				t.Error("not served for its name")
			}
		})
	}
	// the renewal loop: a fresh certificate is not asked for again
	t.Run("loop", func(t *testing.T) {
		ccClear("main")
		defer ccClear("main")
		cfg := ClusterCertCfg{Src: "acme", ACMECA: "custom", ACMEURL: "https://127.0.0.1:14000/dir", ACMEChal: "tls", ACMENames: []string{"home.example.com"}}
		if err := a.ccACME("main", cfg, true); err != nil {
			t.Fatal(err)
		}
		cc.Lock()
		first := cc.slots["main"].sum
		cc.Unlock()
		if err := a.ccACME("main", cfg, true); err != nil {
			t.Fatal(err)
		}
		cc.Lock()
		again := cc.slots["main"].sum
		src := cc.slots["main"].source
		cc.Unlock()
		if first == "" || first != again || src != "acme" {
			t.Errorf("renewed while fresh (%v) or source %q", first != again, src)
		}
		if _, _, err := readClusterCert(dir, "main"); err != nil {
			t.Errorf("not saved: %v", err)
		}
	})
}
