package main

// ---------- The cluster's HTTPS certificate (0.9.3) ----------
//
// One certificate browsers and phones trust, for the cluster's internet name: copied from
// the router's configuration (the Let's Encrypt certificate an ASUS router keeps for its
// DDNS name, through the ASUS router addon's sign-in) and refreshed every day, or pasted in
// by the master. It is kept under Settings › Cluster › Connection, and it is the default
// wherever Action Tunnel answers HTTPS: the front door, and every port of the Cluster
// Masters when a request names one of the certificate's names (SNI). Requests by address
// (https://192.168.1.10:47110) and the cluster's own devices still get the device's
// self-made certificate, which the devices pin by fingerprint: device-to-device
// connections name "peer.actiontunnel.invalid", which no public certificate covers.
//
// The VPN can take its certificate from another configured router (the address phones
// fetch their VPN profile from away from home), kept the same way in a second slot.
//
// Who keeps it: the Cluster Master fetches it from the router; the Primary and the
// Secondary Cluster Masters keep a copy of each other's (every 6 hours), so the one that
// takes over answers with the trusted certificate at once. Other devices do not hold the
// key (a laptop is the device most often stolen).

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// peerSNI: the name devices of the cluster send when they connect to each other, so they
// always get the device's own pinned certificate, never the cluster's public one.
const peerSNI = "peer.actiontunnel.invalid"

// ClusterCertCfg: signed record "settings"/"clustercert" (the master only).
type ClusterCertCfg struct {
	Src     string `json:"src,omitempty"`     // "router" (default with an ASUS router addon), "paste", "acme" (0.9.5; default without one), "off"
	Conn    string `json:"conn,omitempty"`    // the ASUS router addon to copy from ("" = the first one)
	VPNConn string `json:"vpnConn,omitempty"` // the router the VPN's certificate comes from ("" = the cluster's)
	CertPEM string `json:"certPem,omitempty"` // pasted
	KeyPEM  string `json:"keyPem,omitempty"`
	NoServe bool   `json:"noServe,omitempty"` // only on the front door, not on the devices' own ports
	// 0.9.5: from a free certificate authority (clustercert_acme.go)
	ACMECA       string   `json:"acmeCa,omitempty"`       // "letsencrypt" (default), "zerossl", "google", "letsencrypt-staging", "custom"
	ACMEURL      string   `json:"acmeUrl,omitempty"`      // the ACME directory, for "custom"
	ACMEEmail    string   `json:"acmeEmail,omitempty"`    // the account's contact (needed by ZeroSSL)
	ACMENames    []string `json:"acmeNames,omitempty"`    // "" = the cluster's internet name (DDNS)
	ACMEChal     string   `json:"acmeChal,omitempty"`     // "auto" (default), "tls", "http", "ddns", or a DNS service id (ddns_providers.go)
	ACMEDNSToken string   `json:"acmeDnsToken,omitempty"` // the DNS host's API token
	EABKid       string   `json:"eabKid,omitempty"`       // external account binding (ZeroSSL, Google, others)
	EABHMAC      string   `json:"eabHmac,omitempty"`
	set     bool   // a record exists (not stored)
}

func (c *ClusterCertCfg) src() string {
	if c.Src == "" {
		return "router"
	}
	return c.Src
}

const (
	ccEvery    = 24 * time.Hour // fetch from the router once a day
	ccRenewIn  = 20 * 24 * time.Hour
	ccRetry    = 30 * time.Minute
	ccCopyEach = 6 * time.Hour
)

type certSlot struct {
	cert     *tls.Certificate
	names    []string
	notAfter time.Time
	source   string // "router", "paste", "copy"
	conn     string // the router addon it came from
	err      string
	fetched  time.Time
	tried    time.Time
	copied   time.Time
	sum      string // the PEM in use (to notice a new one)
}

var cc = struct {
	sync.Mutex
	slots   map[string]*certSlot // "main", "vpn"
	noServe bool
}{slots: map[string]*certSlot{}}

func ccSlot(name string) *certSlot {
	s := cc.slots[name]
	if s == nil {
		s = &certSlot{}
		cc.slots[name] = s
	}
	return s
}

// clusterCertCfgLocked: the saved choice; without one, the router (the one the front door
// used, if it named one), or, when no ASUS router addon is set up (0.9.10), a free
// certificate from Let's Encrypt: copying the router's only works with an ASUS router.
// Caller holds a.mu.
func (a *App) clusterCertCfgLocked() ClusterCertCfg {
	if c := decode[ClusterCertCfg](a.recGet("settings", "clustercert")); c != nil {
		c.set = true
		return *c
	}
	out := ClusterCertCfg{}
	if len(a.asusRoutersLocked()) == 0 {
		out.Src = "acme"
		return out
	}
	if f := a.frontDoorCfgLocked(); f != nil && f.Conn != "" {
		out.Conn = f.Conn
	}
	return out
}

func (a *App) clusterCertCfg() ClusterCertCfg {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.clusterCertCfgLocked()
}

// certKeeperLocked: "fetch" (this device copies from the router), "copy" (it keeps a copy
// of the other Cluster Master's) or "" (it holds no key). Caller holds a.mu.
func (a *App) certKeeperLocked() string {
	self := a.node.NodeID
	if !a.inSite() || self == "" {
		return ""
	}
	if a.routerDutyLocked() { // updstagger.go: not while it holds the role only for a short while
		return "fetch"
	}
	if f := a.frontDoorCfgLocked(); f.On && a.frontDoorHoldsLocked(f) {
		return "fetch"
	}
	if a.primaryLocked() == self || a.secondaryLocked() == self {
		return "copy"
	}
	return ""
}

func clusterCertPaths(dir, slot string) (string, string) {
	return filepath.Join(dir, "clustercert-"+slot+"-cert.pem"), filepath.Join(dir, "clustercert-"+slot+"-key.pem")
}

func readClusterCert(dir, slot string) ([]byte, []byte, error) {
	cf, kf := clusterCertPaths(dir, slot)
	c, err := os.ReadFile(cf)
	if err != nil {
		if slot == "main" { // before 0.9.3 the front door kept the router's copy
			return readFrontDoorCopy(dir)
		}
		return nil, nil, err
	}
	k, err := os.ReadFile(kf)
	return c, k, err
}

func saveClusterCert(dir, slot string, c, k []byte) {
	cf, kf := clusterCertPaths(dir, slot)
	for _, f := range [][2]any{{cf, c}, {kf, k}} {
		name, data := f[0].(string), f[1].([]byte)
		if os.WriteFile(name+".tmp", data, 0o600) == nil {
			os.Rename(name+".tmp", name)
		}
	}
}

func dropClusterCert(dir, slot string) {
	cf, kf := clusterCertPaths(dir, slot)
	os.Remove(cf)
	os.Remove(kf)
}

// parseCertPair checks a certificate and key; the issuer is added when the router kept
// the leaf only.
func parseCertPair(certPEM, keyPEM []byte) (*tls.Certificate, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, errors.New("the certificate and key do not match or cannot be read: " + err.Error())
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if time.Now().After(leaf.NotAfter) {
		return nil, fmt.Errorf("the certificate ended on %s", leaf.NotAfter.Format("2006-01-02"))
	}
	pair.Leaf = leaf
	if len(pair.Certificate) == 1 && !bytesEqual(leaf.RawIssuer, leaf.RawSubject) {
		if ic := fetchIssuer(leaf); ic != nil {
			pair.Certificate = append(pair.Certificate, ic)
		}
	}
	return &pair, nil
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

// ccInstall puts a certificate in a slot. Caller does not hold cc.
func ccInstall(slot string, certPEM, keyPEM []byte, source, conn string) error {
	cc.Lock()
	s := ccSlot(slot)
	same := s.cert != nil && s.sum == string(certPEM)
	cc.Unlock()
	if same {
		cc.Lock()
		s.source, s.conn, s.err = source, conn, ""
		cc.Unlock()
		return nil
	}
	p, err := parseCertPair(certPEM, keyPEM)
	cc.Lock()
	defer cc.Unlock()
	if err != nil {
		s.err = err.Error()
		return err
	}
	s.cert, s.names, s.notAfter, s.source, s.conn, s.err, s.sum = p, p.Leaf.DNSNames, p.Leaf.NotAfter, source, conn, "", string(certPEM)
	return nil
}

func ccClear(slot string) {
	cc.Lock()
	delete(cc.slots, slot)
	cc.Unlock()
}

// clusterCert: the certificate in a slot, or nil.
func clusterCert(slot string) *tls.Certificate {
	cc.Lock()
	defer cc.Unlock()
	if s := cc.slots[slot]; s != nil && s.cert != nil && time.Now().Before(s.notAfter) {
		return s.cert
	}
	return nil
}

// clusterCertForSNI: the cluster's certificate when the name asked for is one of its names
// (nil otherwise, and for the cluster's own devices).
func clusterCertForSNI(sni string) *tls.Certificate {
	sni = strings.ToLower(strings.TrimSuffix(sni, "."))
	if sni == "" || sni == peerSNI || sni == "localhost" {
		return nil
	}
	cc.Lock()
	defer cc.Unlock()
	if cc.noServe {
		return nil
	}
	for _, name := range []string{"vpn", "main"} { // the VPN's own first: its name may be more specific
		s := cc.slots[name]
		if s == nil || s.cert == nil || s.cert.Leaf == nil || time.Now().After(s.notAfter) {
			continue
		}
		if s.cert.Leaf.VerifyHostname(sni) == nil {
			return s.cert
		}
	}
	return nil
}

// withClusterCert: a server TLS configuration that answers with the cluster's certificate
// for its names and with own otherwise.
func withClusterCert(own tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{own}, MinVersion: tls.VersionTLS12,
		GetConfigForClient: acmeALPNConfig, // 0.9.5: a free certificate authority checking the name (TLS-ALPN-01)
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			return clusterCertForSNI(h.ServerName), nil // nil: the device's own (Certificates)
		}}
}

// clusterCertLoop keeps the certificates current on this device.
func (a *App) clusterCertLoop() {
	time.Sleep(8 * time.Second)
	for {
		a.clusterCertRound(false)
		time.Sleep(30 * time.Second)
	}
}

// clusterCertRound: one round. now: fetch from the router even when the copy is recent.
func (a *App) clusterCertRound(now bool) error {
	a.mu.Lock()
	cfg := a.clusterCertCfgLocked()
	keeper := a.certKeeperLocked()
	other := ""
	if keeper == "copy" {
		other = a.relayHolder()
		if other == a.node.NodeID {
			other = ""
		}
	}
	a.mu.Unlock()
	cc.Lock()
	cc.noServe = cfg.NoServe
	cc.Unlock()
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	// the main slot
	switch cfg.src() {
	case "off":
		ccClear("main")
	case "paste":
		keep(ccInstall("main", []byte(cfg.CertPEM), []byte(cfg.KeyPEM), "paste", ""))
	case "acme":
		switch keeper {
		case "fetch":
			keep(a.ccACME("main", cfg, now))
		case "copy":
			a.ccLoadSavedAs("main", "", "acme")
			if other != "" {
				keep(a.ccCopyFrom(other, "main", now))
			}
		default:
			ccClear("main")
		}
	default:
		switch keeper {
		case "fetch":
			keep(a.ccFetch("main", cfg.Conn, now))
		case "copy":
			a.ccLoadSaved("main", cfg.Conn)
			if other != "" {
				keep(a.ccCopyFrom(other, "main", now))
			}
		default:
			ccClear("main")
		}
	}
	// the VPN's slot: only when it names another router than the main one
	if cfg.VPNConn == "" || (cfg.src() == "router" && cfg.VPNConn == cfg.Conn) {
		ccClear("vpn")
	} else {
		switch keeper {
		case "fetch":
			keep(a.ccFetch("vpn", cfg.VPNConn, now))
		case "copy":
			a.ccLoadSaved("vpn", cfg.VPNConn)
			if other != "" {
				keep(a.ccCopyFrom(other, "vpn", now))
			}
		default:
			ccClear("vpn")
		}
	}
	return first
}

// ccLoadSaved: the copy on disk, when nothing is in use yet.
func (a *App) ccLoadSaved(slot, conn string) { a.ccLoadSavedAs(slot, conn, "router") }

func (a *App) ccLoadSavedAs(slot, conn, source string) {
	cc.Lock()
	have := cc.slots[slot] != nil && cc.slots[slot].cert != nil
	cc.Unlock()
	if have {
		return
	}
	if c, k, err := readClusterCert(a.dir, slot); err == nil {
		ccInstall(slot, c, k, source, conn)
	}
}

// ccFetch: from the router on start (the saved copy), daily, when it ends within 20 days,
// and when another router was chosen.
func (a *App) ccFetch(slot, conn string, now bool) error {
	a.ccLoadSaved(slot, conn)
	cc.Lock()
	s := ccSlot(slot)
	have := s.cert != nil
	fetched, tried, na, was := s.fetched, s.tried, s.notAfter, s.conn
	if s.source == "copy" && s.copied.After(fetched) { // a copy from the other Cluster Master counts as fresh
		fetched = s.copied
	}
	cc.Unlock()
	due := now || !have || was != conn || time.Since(fetched) > ccEvery || time.Until(na) < ccRenewIn
	if !due || (!now && time.Since(tried) < ccRetry) {
		return nil
	}
	cc.Lock()
	s.tried = time.Now()
	cc.Unlock()
	certPEM, keyPEM, err := a.asusFetchCert(conn)
	if err == nil {
		err = ccInstall(slot, certPEM, keyPEM, "router", conn)
	}
	cc.Lock()
	defer cc.Unlock()
	if err != nil {
		s.err = err.Error()
		return err
	}
	s.fetched, s.err = time.Now(), ""
	saveClusterCert(a.dir, slot, certPEM, keyPEM)
	return nil
}

// ccCopyFrom: the other Cluster Master's copy, every 6 hours.
func (a *App) ccCopyFrom(peer, slot string, now bool) error {
	cc.Lock()
	s := ccSlot(slot)
	due := now || time.Since(s.copied) > ccCopyEach
	cc.Unlock()
	if !due {
		return nil
	}
	err := func() error {
		resp, err := a.peerDo(peer, "GET", "/api/peer/clustercert?slot="+slot, nil, "", 15*time.Second)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode == 404 && slot == "main" { // a Cluster Master before 0.9.3
			resp.Body.Close()
			if resp, err = a.peerDo(peer, "GET", "/api/peer/fdcert", nil, "", 15*time.Second); err != nil {
				return err
			}
			defer resp.Body.Close()
		}
		if resp.StatusCode != 200 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
			return errors.New(strings.TrimSpace(string(b)))
		}
		var in struct {
			Cert string `json:"cert"`
			Key  string `json:"key"`
			Conn string `json:"conn"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&in); err != nil {
			return err
		}
		if err := ccInstall(slot, []byte(in.Cert), []byte(in.Key), "copy", in.Conn); err != nil {
			return err
		}
		saveClusterCert(a.dir, slot, []byte(in.Cert), []byte(in.Key))
		return nil
	}()
	cc.Lock()
	defer cc.Unlock()
	if err != nil {
		s.err = "copy from the Cluster Master: " + err.Error()
		s.copied = time.Now().Add(-ccCopyEach + 10*time.Minute) // again in 10 minutes
		return err
	}
	s.copied, s.err = time.Now(), ""
	return nil
}

// hPeerClusterCert: the certificate and key, for the other Cluster Master only.
func (a *App) hPeerClusterCert(w http.ResponseWriter, r *http.Request) {
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	p, s := a.primaryLocked(), a.secondaryLocked()
	a.mu.Unlock()
	if from == "" || (from != p && from != s) {
		fail(w, 403, "only the Primary and Secondary Cluster Masters keep a copy of the cluster's certificate")
		return
	}
	slot := r.URL.Query().Get("slot")
	if slot != "vpn" {
		slot = "main"
	}
	cc.Lock()
	sl := cc.slots[slot]
	conn := ""
	if sl != nil {
		conn = sl.conn
	}
	cc.Unlock()
	cert, key, err := readClusterCert(a.dir, slot)
	if err != nil {
		fail(w, 404, "this device has no copy of the certificate yet")
		return
	}
	writeJSON(w, 200, map[string]string{"cert": string(cert), "key": string(key), "conn": conn})
}

// clusterCertStatus: what each slot holds, for the settings page.
func clusterCertStatus() map[string]any {
	cc.Lock()
	defer cc.Unlock()
	out := map[string]any{}
	for name, s := range cc.slots {
		st := map[string]any{"source": s.source, "conn": s.conn, "err": s.err, "fetched": unixOr0(s.fetched), "copied": unixOr0(s.copied), "names": s.names}
		if s.cert != nil && s.cert.Leaf != nil {
			st["notAfter"] = s.notAfter.Unix()
			st["issuer"] = certIssuer(s.cert.Leaf)
		}
		out[name] = st
	}
	return out
}

func certIssuer(l *x509.Certificate) string {
	if len(l.Issuer.Organization) > 0 {
		return l.Issuer.Organization[0] + " (" + l.Issuer.CommonName + ")"
	}
	return l.Issuer.CommonName
}

// asusRouters: the configured ASUS router addons, for the pickers.
func (a *App) asusRoutersLocked() []map[string]string {
	out := []map[string]string{}
	for _, rr := range a.recList("connector") {
		if cr := decode[ConnRec](rr); cr != nil && cr.Type == "asus" {
			out = append(out, map[string]string{"id": rr.ID, "name": cr.Name, "url": cr.Settings["url"]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"] < out[j]["id"] })
	return out
}

// hClusterCert: GET /api/clustercert, the choice (without the key) and what is in use.
func (a *App) hClusterCert(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	cfg := a.clusterCertCfgLocked()
	routers := a.asusRoutersLocked()
	holder := a.relayHolder()
	self := a.node.NodeID
	keeper := a.certKeeperLocked()
	ddns := a.settings().DDNS
	a.mu.Unlock()
	hasKey := cfg.KeyPEM != ""
	cfg.KeyPEM = ""
	if hasKey {
		cfg.KeyPEM = "set"
	}
	cfg.ACMEDNSToken, cfg.EABHMAC = acmeSecretMark(cfg.ACMEDNSToken), acmeSecretMark(cfg.EABHMAC)
	cas := []map[string]string{}
	for _, id := range []string{"letsencrypt", "zerossl", "google", "letsencrypt-staging"} {
		cas = append(cas, map[string]string{"id": id, "name": acmeCAs[id].name})
	}
	writeJSON(w, 200, map[string]any{"cfg": cfg, "saved": cfg.set, "acmeCas": cas, "acmeHttpPort": a.acmeHTTPPort(), "status": clusterCertStatus(), "routers": routers, "holder": holder,
		"holderName": a.nodeNameOf(holder), "isHolder": holder == self, "keeper": keeper, "ddns": ddns})
}

// hClusterCertSave: POST /api/clustercert (the master).
func (a *App) hClusterCertSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in ClusterCertCfg
	if !readJSON(w, r, &in) {
		return
	}
	if !c.U.Master {
		fail(w, 403, "only the master can change the cluster's certificate")
		return
	}
	switch in.Src {
	case "", "router", "paste", "acme", "off":
	default:
		fail(w, 400, "unknown certificate source")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.clusterCertCfgLocked()
	if in.Src == "paste" {
		if in.KeyPEM == "" || in.KeyPEM == "set" {
			in.KeyPEM = old.KeyPEM
		}
		if in.CertPEM == "" {
			in.CertPEM = old.CertPEM
		}
		pair, err := tls.X509KeyPair([]byte(in.CertPEM), []byte(in.KeyPEM))
		if err != nil {
			fail(w, 400, "the certificate and key do not match or cannot be read: "+err.Error())
			return
		}
		if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && time.Now().After(leaf.NotAfter) {
			fail(w, 400, "that certificate has expired")
			return
		}
	} else {
		in.CertPEM, in.KeyPEM = "", ""
	}
	if in.Src == "acme" { // 0.9.5
		in.ACMEDNSToken = acmeKeepSecret(in.ACMEDNSToken, old.ACMEDNSToken)
		in.EABHMAC = acmeKeepSecret(in.EABHMAC, old.EABHMAC)
		in.ACMEEmail, in.EABKid, in.ACMEURL = strings.TrimSpace(in.ACMEEmail), strings.TrimSpace(in.EABKid), strings.TrimSpace(in.ACMEURL)
		if in.ACMEEmail != "" && (!strings.Contains(in.ACMEEmail, "@") || strings.ContainsAny(in.ACMEEmail, " <>")) {
			fail(w, 400, "that email address does not look right")
			return
		}
		if err := acmeCheckCfg(&in, a.acmeNamesLocked(in)); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if err := acmeDDNSCheck(&in, a.settings()); err != nil {
			fail(w, 400, err.Error())
			return
		}
	} else {
		in.ACMECA, in.ACMEURL, in.ACMEEmail, in.ACMENames, in.ACMEChal, in.ACMEDNSToken, in.EABKid, in.EABHMAC = "", "", "", nil, "", "", "", ""
	}
	known := map[string]bool{"": true}
	for _, rt := range a.asusRoutersLocked() {
		known[rt["id"]] = true
	}
	if !known[in.Conn] || !known[in.VPNConn] {
		fail(w, 400, "that router is not set up as an addon")
		return
	}
	if err := a.sput(c, "settings", "clustercert", in, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "clustercert.save", in.src(), true)
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.clusterCertRound(false)
	}()
	okJSON(w)
}

// hClusterCertFetch: POST /api/clustercert/fetch, copy from the router now (on the device
// that keeps it: the request goes to the Cluster Master).
func (a *App) hClusterCertFetch(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master {
		fail(w, 403, "only the master can change the cluster's certificate")
		return
	}
	a.mu.Lock()
	keeper := a.certKeeperLocked()
	a.mu.Unlock()
	if keeper == "" {
		fail(w, 400, "this device does not keep the cluster's certificate; ask the Cluster Master")
		return
	}
	if err := a.clusterCertRound(true); err != nil {
		fail(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "status": clusterCertStatus()})
}
