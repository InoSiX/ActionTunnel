package main

// ---------- The cluster's HTTPS certificate from a free certificate authority (0.9.5) ----------
//
// A third source for the cluster's certificate (clustercert.go): the Cluster Master asks a
// free certificate authority with a public ACME API (RFC 8555) for one, for the cluster's
// internet name, and renews it by itself when a third of its life is left. Let's Encrypt
// is the default; ZeroSSL and Google Trust Services work the same way (ZeroSSL's account
// binding is fetched with the email address; Google's is pasted from Google Cloud), and
// any other ACME directory can be named.
//
// The authority checks that the cluster answers for the name, in one of these ways:
//   - "tls": TLS-ALPN-01 on outside port 443, which the front door already answers (every
//     Action Tunnel HTTPS port answers the check, so a hand-made forward of 443 to the
//     device's own port works too);
//   - "http": HTTP-01 on outside port 80, mapped by UPnP for the minute the check takes
//     to a small listener on the device (port+8); without UPnP, forward TCP 80 there;
//   - a DNS service's id ("cloudflare", "duckdns", "desec", "dynu", "dynv6", "ipv64",
//     "freemyip", ddns_providers.go): DNS-01, a TXT record set through the service's API
//     (no port needs to be open, and wildcard names work);
//   - "ddns": the same through the service that keeps the internet name, with its saved
//     sign-in (Settings › Cluster › Connection).
// "auto" (the default) tries the internet name's DNS service when it can set TXT records,
// then the front door's 443 when it is on this device, then port 80.
//
// The account key and the certificate's key stay on the Cluster Master (and the copy the
// Secondary keeps, as for the router's certificate).

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
)

// acmeCAs: the free certificate authorities offered by name.
var acmeCAs = map[string]struct{ name, dir string }{
	"letsencrypt":         {"Let's Encrypt", "https://acme-v02.api.letsencrypt.org/directory"},
	"letsencrypt-staging": {"Let's Encrypt (staging, for tests)", "https://acme-staging-v02.api.letsencrypt.org/directory"},
	"zerossl":             {"ZeroSSL", "https://acme.zerossl.com/v2/DV90"},
	"google":              {"Google Trust Services", "https://dv.acme-v02.api.pki.goog/directory"},
}

func (c *ClusterCertCfg) acmeCA() string {
	if c.ACMECA == "" {
		return "letsencrypt"
	}
	return c.ACMECA
}

func (c *ClusterCertCfg) acmeChal() string {
	if c.ACMEChal == "" {
		return "auto"
	}
	return c.ACMEChal
}

func (c *ClusterCertCfg) acmeDir() string {
	if c.acmeCA() == "custom" {
		return c.ACMEURL
	}
	return acmeCAs[c.acmeCA()].dir
}

func acmeCAName(id, dir string) string {
	if ca, ok := acmeCAs[id]; ok {
		return ca.name
	}
	if u, err := url.Parse(dir); err == nil && u.Host != "" {
		return u.Host
	}
	return "the certificate authority"
}

// acmeNames: the names to ask for (the cluster's internet name when none are given).
func (a *App) acmeNamesLocked(c ClusterCertCfg) []string {
	var out []string
	for _, n := range c.ACMENames {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		if s := a.settings(); s != nil && s.DDNS != "" {
			out = []string{strings.ToLower(s.DDNS)}
		}
	}
	return out
}

// acmeCheckCfg: the settings make sense (before saving).
func acmeCheckCfg(c *ClusterCertCfg, names []string) error {
	switch c.acmeCA() {
	case "letsencrypt", "letsencrypt-staging", "zerossl", "google":
	case "custom":
		u, err := url.Parse(c.ACMEURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("the ACME directory must be an https:// address")
		}
	default:
		return errors.New("unknown certificate authority")
	}
	switch c.acmeChal() {
	case "auto", "tls", "http":
	case "ddns": // the internet name's service and sign-in (checked by acmeDDNSCheck)
	default:
		if p, ok := ddnsProvs[c.acmeChal()]; !ok || !p.TXT {
			return errors.New("unknown way of proving the name")
		}
		if c.ACMEDNSToken == "" {
			return errors.New("the DNS host's API token is needed")
		}
	}
	if len(names) == 0 {
		return errors.New("no name to ask for: type the cluster's internet name, or set the DDNS name first")
	}
	if len(names) > 20 {
		return errors.New("at most 20 names")
	}
	for _, n := range names {
		bare := strings.TrimPrefix(n, "*.")
		if net.ParseIP(bare) != nil || !strings.Contains(bare, ".") || strings.ContainsAny(bare, " /:@*") {
			return fmt.Errorf("%q is not an internet name", n)
		}
		if strings.HasPrefix(n, "*.") && !c.dnsChal() {
			return fmt.Errorf("%s: wildcard names can only be proven through DNS (a DNS service with an API)", n)
		}
		if p := ddnsProvs[c.acmeChal()]; p.Suffix != "" && !strings.HasSuffix(bare, p.Suffix) {
			return fmt.Errorf("%s is not a %s name", n, strings.TrimPrefix(p.Suffix, "."))
		}
	}
	if c.acmeCA() == "zerossl" && c.EABKid == "" && c.ACMEEmail == "" {
		return errors.New("ZeroSSL needs an email address (or its EAB key ID and HMAC key)")
	}
	if c.acmeCA() == "google" && (c.EABKid == "" || c.EABHMAC == "") {
		return errors.New("Google Trust Services needs the EAB key ID and HMAC key from Google Cloud (gcloud publicca external-account-keys create)")
	}
	if (c.EABKid == "") != (c.EABHMAC == "") {
		return errors.New("give both the EAB key ID and the HMAC key, or neither")
	}
	return nil
}

func (c *ClusterCertCfg) dnsChal() bool {
	ch := c.acmeChal()
	return ch == "ddns" || (ch != "url" && ddnsProvs[ch].TXT)
}

// acmeDDNSCheck: "ddns" needs an internet name kept by a service that can set TXT records.
func acmeDDNSCheck(c *ClusterCertCfg, st *SiteSettings) error {
	if c.acmeChal() != "ddns" {
		return nil
	}
	if st == nil || st.DDNSProv == "" || !ddnsProvs[st.DDNSProv].TXT {
		return errors.New("the internet name is not kept by a DNS service that can prove it (Duck DNS, deSEC, Dynu, dynv6, IPv64, FreeMyIP or Cloudflare): choose one under Internet name (DDNS) first")
	}
	if ddnsTXTCred(st.DDNSProv, st.DDNSToken, st.DDNSKey) == "" {
		return errors.New(ddnsProvName(st.DDNSProv) + " needs its API key for certificates: add it under Internet name (DDNS)")
	}
	return nil
}

// acmeDNSWay: the service and secret that set the TXT record for a way.
func (a *App) acmeDNSWay(cfg ClusterCertCfg, way string) (string, string) {
	if way == "ddns" {
		st := a.settings()
		if st == nil {
			return "", ""
		}
		return st.DDNSProv, ddnsTXTCred(st.DDNSProv, st.DDNSToken, st.DDNSKey)
	}
	return way, cfg.ACMEDNSToken
}

// ---------- renewal ----------

var acmeRun struct {
	busy    sync.Mutex // one order at a time
	mu      sync.Mutex
	backoff time.Duration // after failures: the authorities limit failed checks per hour
}

// acmeDue: the certificate in the slot is missing, for other names or from another
// authority, or has a third of its life left.
func acmeDue(s *certSlot, names []string, ca string) bool {
	if s.cert == nil || s.cert.Leaf == nil || s.conn != ca {
		return true
	}
	have := slices.Clone(s.cert.Leaf.DNSNames)
	want := slices.Clone(names)
	sort.Strings(have)
	sort.Strings(want)
	if !slices.Equal(have, want) {
		return true
	}
	life := s.notAfter.Sub(s.cert.Leaf.NotBefore)
	return time.Until(s.notAfter) < life/3
}

// ccACME keeps the slot's certificate from the certificate authority.
func (a *App) ccACME(slot string, cfg ClusterCertCfg, now bool) error {
	a.mu.Lock()
	names := a.acmeNamesLocked(cfg)
	a.mu.Unlock()
	ca := cfg.acmeCA()
	if ca == "custom" {
		ca = "custom:" + cfg.ACMEURL
	}
	a.ccLoadSavedAs(slot, ca, "acme")
	if len(names) == 0 { // 0.9.10: the default without an ASUS router; nothing to ask for until there is a name
		cc.Lock()
		ccSlot(slot).err = "no name to ask for yet: set the cluster's internet name (Settings › Cluster › Connection) or type the names here"
		cc.Unlock()
		return nil
	}
	cc.Lock()
	s := ccSlot(slot)
	due := acmeDue(s, names, ca)
	tried := s.tried
	cc.Unlock()
	if !due { // "now" only skips the wait after a failure: a new certificate is not asked for while this one is good (the authorities limit repeats)
		return nil
	}
	acmeRun.mu.Lock()
	wait := acmeRun.backoff
	acmeRun.mu.Unlock()
	if wait == 0 {
		wait = time.Hour
	}
	if !now && time.Since(tried) < wait {
		return nil
	}
	if !acmeRun.busy.TryLock() { // an order is under way (a "now" press during a renewal)
		return errors.New("a certificate is being requested already; try again in a minute")
	}
	cc.Lock()
	s.tried = time.Now()
	cc.Unlock()
	certPEM, keyPEM, err := a.acmeObtain(cfg, names)
	if err == nil {
		err = ccInstall(slot, certPEM, keyPEM, "acme", ca)
	}
	acmeRun.busy.Unlock()
	acmeRun.mu.Lock()
	if err != nil {
		acmeRun.backoff = min(max(2*acmeRun.backoff, time.Hour), 24*time.Hour)
	} else {
		acmeRun.backoff = 0
	}
	acmeRun.mu.Unlock()
	cc.Lock()
	defer cc.Unlock()
	if err != nil {
		s.err = err.Error()
		logf("cluster certificate: %v", err)
		return err
	}
	s.fetched, s.err = time.Now(), ""
	saveClusterCert(a.dir, slot, certPEM, keyPEM)
	logf("cluster certificate: new one from %s for %s", acmeCAName(cfg.acmeCA(), cfg.ACMEURL), strings.Join(names, ", "))
	return nil
}

// acmeObtain orders a certificate, trying each way of proving the names in turn.
func (a *App) acmeObtain(cfg ClusterCertCfg, names []string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	cl, err := a.acmeClient(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	var ways []string
	switch ch := cfg.acmeChal(); ch {
	case "auto":
		// 1.0.x: the internet name's own DNS service first, when it can prove the name
		if st := a.settings(); st != nil && st.DDNSProv != "" && ddnsProvs[st.DDNSProv].TXT && ddnsTXTCred(st.DDNSProv, st.DDNSToken, st.DDNSKey) != "" {
			ways = append(ways, "ddns")
		}
		fd.Lock()
		fdOn := fd.listening != 0
		fd.Unlock()
		if fdOn {
			ways = append(ways, "tls")
		}
		ways = append(ways, "http")
	default:
		ways = []string{ch}
	}
	var errs []string
	for _, way := range ways {
		chain, key, err := a.acmeOrder(ctx, cl, cfg, names, way)
		if err == nil {
			return chain, key, nil
		}
		errs = append(errs, acmeWayName(way)+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
	}
	return nil, nil, errors.New(acmeCAName(cfg.acmeCA(), cfg.ACMEURL) + " could not check the name. " + strings.Join(errs, "; "))
}

func acmeWayName(way string) string {
	switch way {
	case "tls":
		return "port 443"
	case "http":
		return "port 80"
	case "ddns":
		return "the internet name's DNS service"
	}
	if p, ok := ddnsProvs[way]; ok {
		return p.Name + " DNS"
	}
	return way
}

// acmeHTTPClient: nil (the default client) except in tests.
var acmeHTTPClient *http.Client

// acmeClient: an account with the authority (made on first use; the key is kept).
func (a *App) acmeClient(ctx context.Context, cfg ClusterCertCfg) (*acme.Client, error) {
	key, err := acmeAccountKey(a.dir)
	if err != nil {
		return nil, err
	}
	cl := &acme.Client{Key: key, DirectoryURL: cfg.acmeDir(), UserAgent: "ActionTunnel", HTTPClient: acmeHTTPClient}
	acct := &acme.Account{}
	if cfg.ACMEEmail != "" {
		acct.Contact = []string{"mailto:" + cfg.ACMEEmail}
	}
	kid, hmacKey := cfg.EABKid, cfg.EABHMAC
	if kid == "" && cfg.acmeCA() == "zerossl" {
		if kid, hmacKey, err = zeroSSLEAB(ctx, a.dir, cfg.ACMEEmail); err != nil {
			return nil, fmt.Errorf("ZeroSSL account: %v", err)
		}
	}
	if kid != "" {
		hk, err := decodeEABKey(hmacKey)
		if err != nil {
			return nil, err
		}
		acct.ExternalAccountBinding = &acme.ExternalAccountBinding{KID: kid, Key: hk}
	}
	if _, err := cl.Register(ctx, acct, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return nil, fmt.Errorf("account with %s: %v", acmeCAName(cfg.acmeCA(), cfg.ACMEURL), acmeErr(err))
	}
	return cl, nil
}

// decodeEABKey: the HMAC key as the authorities hand it out (base64url, sometimes padded
// or in standard base64).
func decodeEABKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(s, "="))
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, errors.New("the EAB HMAC key cannot be read (it should be base64)")
	}
	return b, nil
}

func acmeAccountKey(dir string) (crypto.Signer, error) {
	f := filepath.Join(dir, "acme-account-key.pem")
	if b, err := os.ReadFile(f); err == nil {
		if blk, _ := pem.Decode(b); blk != nil {
			if k, err := x509.ParseECPrivateKey(blk.Bytes); err == nil {
				return k, nil
			}
		}
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, _ := x509.MarshalECPrivateKey(k)
	if err := os.WriteFile(f+".tmp", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0o600); err == nil {
		os.Rename(f+".tmp", f)
	}
	return k, nil
}

// zeroSSLEAB: ZeroSSL's account binding for an email address (its public API), kept on disk.
var zeroSSLAPI = "https://api.zerossl.com/acme/eab-credentials-email"

func zeroSSLEAB(ctx context.Context, dir, email string) (string, string, error) {
	if email == "" {
		return "", "", errors.New("an email address is needed")
	}
	f := filepath.Join(dir, "acme-zerossl-eab.json")
	var saved struct{ Email, Kid, Key string }
	if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &saved) == nil && saved.Email == email && saved.Kid != "" {
		return saved.Kid, saved.Key, nil
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", zeroSSLAPI, strings.NewReader(url.Values{"email": {email}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var out struct {
		Success bool   `json:"success"`
		Kid     string `json:"eab_kid"`
		Key     string `json:"eab_hmac_key"`
		Error   any    `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return "", "", fmt.Errorf("unexpected answer (%s)", resp.Status)
	}
	if !out.Success || out.Kid == "" {
		return "", "", fmt.Errorf("refused: %v", out.Error)
	}
	saved.Email, saved.Kid, saved.Key = email, out.Kid, out.Key
	if b, err := json.Marshal(saved); err == nil {
		os.WriteFile(f, b, 0o600)
	}
	return out.Kid, out.Key, nil
}

func acmeErr(err error) string {
	var ae *acme.Error
	if errors.As(err, &ae) {
		if ae.Detail != "" {
			return ae.Detail
		}
		return ae.ProblemType
	}
	var oe *acme.OrderError
	if errors.As(err, &oe) {
		return "the order is " + oe.Status
	}
	return err.Error()
}

// acmeOrder: one order, every name proven the one way.
func (a *App) acmeOrder(ctx context.Context, cl *acme.Client, cfg ClusterCertCfg, names []string, way string) ([]byte, []byte, error) {
	order, err := cl.AuthorizeOrder(ctx, acme.DomainIDs(names...))
	if err != nil {
		return nil, nil, errors.New(acmeErr(err))
	}
	var stop []func()
	defer func() {
		for _, f := range stop {
			f()
		}
	}()
	if way == "http" {
		done, err := a.acmeHTTPStart()
		if err != nil {
			return nil, nil, err
		}
		stop = append(stop, done)
	}
	typ := map[string]string{"tls": "tls-alpn-01", "http": "http-01"}[way]
	if typ == "" {
		typ = "dns-01"
	}
	for _, zu := range order.AuthzURLs { // one at a time: DuckDNS keeps one TXT record per name
		z, err := cl.GetAuthorization(ctx, zu)
		if err != nil {
			return nil, nil, errors.New(acmeErr(err))
		}
		if z.Status == acme.StatusValid {
			continue
		}
		var ch *acme.Challenge
		for _, c := range z.Challenges {
			if c.Type == typ {
				ch = c
			}
		}
		if ch == nil {
			return nil, nil, fmt.Errorf("%s does not offer the %s check for %s", acmeCAName(cfg.acmeCA(), cfg.ACMEURL), typ, z.Identifier.Value)
		}
		undo, err := a.acmePrepare(ctx, cl, cfg, way, z.Identifier.Value, z.Wildcard, ch)
		if err != nil {
			return nil, nil, err
		}
		if _, err = cl.Accept(ctx, ch); err == nil {
			_, err = cl.WaitAuthorization(ctx, z.URI)
		}
		undo()
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %s", z.Identifier.Value, acmeErr(err))
		}
	}
	orderURI := order.URI
	if order, err = cl.WaitOrder(ctx, orderURI); err != nil {
		return nil, nil, errors.New(acmeErr(err))
	}
	if order.URI == "" { // the order's answer to a POST-as-GET has no Location
		order.URI = orderURI
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: subjectFor(names), DNSNames: names}, key)
	if err != nil {
		return nil, nil, err
	}
	der, _, err := cl.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil { // an authority whose finalize answer has no Location: the order's own address
		o, err2 := cl.WaitOrder(ctx, order.URI)
		if err2 != nil || o.CertURL == "" {
			return nil, nil, errors.New(acmeErr(err))
		}
		if der, err = cl.FetchCert(ctx, o.CertURL, true); err != nil {
			return nil, nil, errors.New(acmeErr(err))
		}
	}
	var chain []byte
	for _, d := range der {
		chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d})...)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return chain, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}), nil
}

// acmePrepare puts the answer where the authority looks; the returned func takes it away.
func (a *App) acmePrepare(ctx context.Context, cl *acme.Client, cfg ClusterCertCfg, way, name string, wildcard bool, ch *acme.Challenge) (func(), error) {
	switch way {
	case "tls":
		c, err := cl.TLSALPN01ChallengeCert(ch.Token, name)
		if err != nil {
			return nil, err
		}
		acmeALPN.Lock()
		acmeALPN.m[name] = &c
		acmeALPN.Unlock()
		return func() {
			acmeALPN.Lock()
			delete(acmeALPN.m, name)
			acmeALPN.Unlock()
		}, nil
	case "http":
		body, err := cl.HTTP01ChallengeResponse(ch.Token)
		if err != nil {
			return nil, err
		}
		path := cl.HTTP01ChallengePath(ch.Token)
		acmeHTTP.Lock()
		acmeHTTP.m[path] = body
		acmeHTTP.Unlock()
		return func() {
			acmeHTTP.Lock()
			delete(acmeHTTP.m, path)
			acmeHTTP.Unlock()
		}, nil
	default:
		val, err := cl.DNS01ChallengeRecord(ch.Token)
		if err != nil {
			return nil, err
		}
		rec := "_acme-challenge." + strings.TrimPrefix(name, "*.")
		prov, cred := a.acmeDNSWay(cfg, way)
		undo, err := ddnsTXT(ctx, prov, cred, name, rec, val)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", acmeWayName(way), err)
		}
		wait := 2 * time.Minute
		if prov == "desec" { // deSEC publishes within about a minute; its TTL is an hour
			wait = 3 * time.Minute
		}
		waitTXT(ctx, rec, val, wait)
		return undo, nil
	}
}

func subjectFor(names []string) (s pkix.Name) {
	s.CommonName = strings.TrimPrefix(names[0], "*.")
	if len(s.CommonName) > 64 {
		s.CommonName = ""
	}
	return
}

// ---------- TLS-ALPN-01: every Action Tunnel HTTPS port answers the check ----------

var acmeALPN = struct {
	sync.Mutex
	m map[string]*tls.Certificate
}{m: map[string]*tls.Certificate{}}

// acmeALPNConfig: GetConfigForClient for the servers: a check from the authority (ALPN
// "acme-tls/1") for a name being proven gets the check's certificate; anything else gets
// the server's usual configuration (nil).
func acmeALPNConfig(h *tls.ClientHelloInfo) (*tls.Config, error) {
	if !slices.Contains(h.SupportedProtos, acme.ALPNProto) {
		return nil, nil
	}
	acmeALPN.Lock()
	c := acmeALPN.m[strings.ToLower(strings.TrimSuffix(h.ServerName, "."))]
	acmeALPN.Unlock()
	if c == nil {
		return nil, nil
	}
	return &tls.Config{Certificates: []tls.Certificate{*c}, NextProtos: []string{acme.ALPNProto}, MinVersion: tls.VersionTLS12}, nil
}

// ---------- HTTP-01: outside port 80 for the length of the check ----------

var acmeHTTP = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func acmeHTTPHandler(w http.ResponseWriter, r *http.Request) {
	acmeHTTP.Lock()
	body, ok := acmeHTTP.m[r.URL.Path]
	acmeHTTP.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, body)
}

// acmeHTTPPort: the device's port the outside port 80 leads to during the check.
func (a *App) acmeHTTPPort() int { return a.node.Port + 8 }

var acmeUseUPnP = true // off in tests

// acmeHTTPStart listens on port+8 and asks the router (UPnP) for outside port 80.
func (a *App) acmeHTTPStart() (func(), error) {
	port := a.acmeHTTPPort()
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, fmt.Errorf("cannot listen on port %d: %v", port, err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(acmeHTTPHandler), ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(ln)
	mapped := false
	if !acmeUseUPnP {
	} else if err := upnpMapExact(80, port, "TCP", "Action Tunnel certificate check"); err != nil {
		logf("cluster certificate: outside port 80 by UPnP: %v (a hand-made forward of TCP 80 to port %d works too)", err, port)
	} else {
		mapped = true
	}
	return func() {
		srv.Close()
		if mapped {
			upnpUnmap(80, "TCP")
		}
	}, nil
}

// ---------- DNS-01 ----------

var cloudflareAPI = "https://api.cloudflare.com/client/v4"

// cfCall: one Cloudflare API call with an API token.
func cfCall(ctx context.Context, token, method, path string, in any, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = strings.NewReader(string(b))
	}
	req, _ := http.NewRequestWithContext(ctx, method, cloudflareAPI+path, body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env struct {
		Success bool                       `json:"success"`
		Errors  []struct{ Message string } `json:"errors"`
		Result  json.RawMessage            `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&env); err != nil {
		return fmt.Errorf("unexpected answer (%s)", resp.Status)
	}
	if !env.Success {
		msg := resp.Status
		if len(env.Errors) > 0 {
			msg = env.Errors[0].Message
		}
		return errors.New(msg)
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// cfZone: the zone holding the name (the longest parent Cloudflare has).
func cfZone(ctx context.Context, token, name string) (string, error) {
	labels := strings.Split(name, ".")
	for i := 0; i < len(labels)-1; i++ {
		var zs []struct{ ID string }
		if err := cfCall(ctx, token, "GET", "/zones?name="+url.QueryEscape(strings.Join(labels[i:], ".")), nil, &zs); err != nil {
			return "", err
		}
		if len(zs) > 0 {
			return zs[0].ID, nil
		}
	}
	return "", fmt.Errorf("no Cloudflare zone for %s with that token", strings.TrimPrefix(name, "_acme-challenge."))
}

// cloudflareTXT adds the TXT record with an API token (Zone › DNS › Edit).
func cloudflareTXT(ctx context.Context, token, rec, val string) (func(), error) {
	zone, err := cfZone(ctx, token, rec)
	if err != nil {
		return nil, err
	}
	var made struct{ ID string }
	if err := cfCall(ctx, token, "POST", "/zones/"+zone+"/dns_records", map[string]any{"type": "TXT", "name": rec, "content": val, "ttl": 60}, &made); err != nil {
		return nil, err
	}
	return func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cfCall(ctx2, token, "DELETE", "/zones/"+zone+"/dns_records/"+made.ID, nil, nil)
	}, nil
}

// cloudflareA points the name's A record at ip (made when missing), for DDNS.
func cloudflareA(ctx context.Context, token, name, ip string) error {
	zone, err := cfZone(ctx, token, name)
	if err != nil {
		return err
	}
	var recs []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	}
	if err := cfCall(ctx, token, "GET", "/zones/"+zone+"/dns_records?type=A&name="+url.QueryEscape(name), nil, &recs); err != nil {
		return err
	}
	if len(recs) == 0 {
		return cfCall(ctx, token, "POST", "/zones/"+zone+"/dns_records", map[string]any{"type": "A", "name": name, "content": ip, "ttl": 120, "proxied": false}, nil)
	}
	if recs[0].Content == ip {
		return nil
	}
	return cfCall(ctx, token, "PATCH", "/zones/"+zone+"/dns_records/"+recs[0].ID, map[string]any{"content": ip}, nil)
}

var duckDNSAPI = "https://www.duckdns.org/update"

// duckDNSTXT sets the name's TXT record (DuckDNS keeps one per name).
func duckDNSTXT(ctx context.Context, token, name, val string) (func(), error) {
	sub := strings.TrimSuffix(strings.TrimPrefix(name, "*."), ".duckdns.org")
	if i := strings.LastIndex(sub, "."); i >= 0 {
		sub = sub[i+1:]
	}
	set := func(ctx context.Context, q url.Values) error {
		q.Set("domains", sub)
		q.Set("token", token)
		req, _ := http.NewRequestWithContext(ctx, "GET", duckDNSAPI+"?"+q.Encode(), nil)
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return errors.New("cannot reach DuckDNS")
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		if !strings.HasPrefix(strings.TrimSpace(string(b)), "OK") {
			return errors.New("DuckDNS refused the token or the name")
		}
		return nil
	}
	if err := set(ctx, url.Values{"txt": {val}}); err != nil {
		return nil, err
	}
	return func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		set(ctx2, url.Values{"txt": {""}, "clear": {"true"}})
	}, nil
}

var txtResolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}

// waitTXT: until public resolvers see the record (or the time is up: the authority may
// still see it).
func waitTXT(ctx context.Context, rec, val string, limit time.Duration) {
	end := time.Now().Add(limit)
	resolvers := txtResolvers
	for time.Now().Before(end) && ctx.Err() == nil {
		seen := 0
		for _, rs := range resolvers {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, rs)
			}}
			c, cancel := context.WithTimeout(ctx, 6*time.Second)
			txts, _ := r.LookupTXT(c, rec)
			cancel()
			if slices.Contains(txts, val) {
				seen++
			}
		}
		if seen == len(resolvers) {
			time.Sleep(5 * time.Second)
			return
		}
		time.Sleep(5 * time.Second)
	}
}

// acmeSecretMark: what the settings page sees for a kept secret.
func acmeSecretMark(s string) string {
	if s == "" {
		return ""
	}
	return "set"
}

func acmeKeepSecret(in, old string) string {
	if in == "set" {
		return old
	}
	return strings.TrimSpace(in)
}
