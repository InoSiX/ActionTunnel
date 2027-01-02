package main

// ---------- Front door: one HTTPS address, one certificate, names instead of ports (0.8.9) ----------
//
// The Cluster Master answers on one more HTTPS port (its own port + 5, 47115 by default),
// meant to be reached from outside on port 443, so addresses carry no port number at all:
//
//	https://myhome.asuscomm.com/            the Action Tunnel web interface (and the apps' API)
//	https://myhome.asuscomm.com/voice       any screen of the web interface by its name
//	https://myhome.asuscomm.com/dsm/        a web page on the home network, under a name the
//	                                        master chose (sign-in to Action Tunnel first)
//
// It shows a certificate browsers trust: the Let's Encrypt certificate the ASUS router keeps
// for its ASUS DDNS name (copied from the router through the ASUS router addon's sign-in and
// checked again every day), or one pasted in by the master. The devices' own ports stay as
// they were: the cluster's devices pin each other's self-made certificates, and the VPN, the
// remote screen relay and outside Mumble apps are not web traffic and cannot share a port.
//
// Web pages under a name: their links to their own pages ("/webman/...") leave the name
// behind. A request that matches nothing of Action Tunnel's goes to the page the browser
// came from (Referer), or to the page last opened through the front door (a cookie).

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FrontDoorCfg is the site's front door, saved as the signed "settings" record "frontdoor"
// (the master only). Older devices read it as empty site settings and ignore it.
type FrontDoorCfg struct {
	On        bool     `json:"fdOn"`
	Port      int      `json:"fdPort,omitempty"` // the outside port; 443 when 0
	Name      string   `json:"fdName,omitempty"` // the address's name; the certificate's or the cluster's internet name when empty
	Cert      string   `json:"fdCert,omitempty"` // "cluster" (default; "asus" before 0.9.3), "paste", "self"
	Conn      string   `json:"fdConn,omitempty"` // the ASUS router addon for its port forward ("" = the first one); before 0.9.3 also the certificate's
	CertPEM   string   `json:"fdCertPem,omitempty"`
	KeyPEM    string   `json:"fdKeyPem,omitempty"`
	Paths     []FDPath `json:"fdPaths,omitempty"`
	NoHandoff bool     `json:"fdNoHandoff,omitempty"` // the Secondary does not take over when the Primary is down
	// PagesHomeOnly: the pages under a name follow "Allow the web interface from the
	// internet". Off (the default), they open from the internet by themselves (fdsignin.go).
	PagesHomeOnly bool `json:"fdPagesHomeOnly,omitempty"`
}

// FDPath: a web page on the home network under a name of the front door.
type FDPath struct {
	Name   string `json:"name"`            // lower case letters, digits, - and _
	Target string `json:"target"`          // e.g. https://192.168.24.101:5001
	Who    string `json:"who,omitempty"`   // "" everyone signed in, "master" the master only
	Strip  bool   `json:"strip,omitempty"` // false: the page sees /name/... (pages set up with a base path)
	Title  string `json:"title,omitempty"` // shown in the list
}

func (c *FrontDoorCfg) outPort() int {
	if c.Port > 0 && c.Port < 65536 {
		return c.Port
	}
	return 443
}

// certSrc: 0.9.3: the router's certificate is the cluster's certificate (clustercert.go).
func (c *FrontDoorCfg) certSrc() string {
	if c.Cert == "" || c.Cert == "asus" {
		return "cluster"
	}
	return c.Cert
}

func (c *FrontDoorCfg) path(name string) *FDPath {
	if name == "" {
		return nil
	}
	for i := range c.Paths {
		if strings.EqualFold(c.Paths[i].Name, name) {
			return &c.Paths[i]
		}
	}
	return nil
}

// fdViews: the web interface's screens by the names the front door knows them by.
var fdViews = map[string]string{"voice": "voice", "watch_together": "watch", "watch-together": "watch", "watch": "watch", "watchtogether": "watch",
	"rooms": "rooms", "files": "files", "home": "home", "monitor": "monitor", "remote": "remote", "remote_desktop": "remote", "chat": "chat", "irc": "chat",
	"clipboard": "clip", "clip": "clip", "transfers": "transfers", "tasks": "tasks", "map": "map", "network": "map", "tools": "tools",
	"settings": "settings", "admin": "admin", "deploy": "deploy", "deployment": "deploy", "vpn": "vpn", "wake": "wol", "addons": "addons",
	"activities": "activities", "usage": "usage", "media": "media", "backups": "backups", "connectors": "connectors"}

var fdNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// fdReserved: names a web page cannot take (Action Tunnel's own paths and screens).
func fdReserved(name string) bool {
	if _, ok := fdViews[name]; ok {
		return true
	}
	switch name {
	case "api", "assets", "guest", "drop", "mcp", "webcopy", "dsm.cgi", "favicon.ico", "robots.txt", ".well-known":
		return true
	}
	return false
}

func (a *App) frontDoorCfgLocked() *FrontDoorCfg {
	c := decode[FrontDoorCfg](a.recGet("settings", "frontdoor"))
	if c == nil {
		c = &FrontDoorCfg{}
	}
	return c
}

func (a *App) frontDoorCfg() *FrontDoorCfg {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frontDoorCfgLocked()
}

// frontDoorAddrLocked: "name:port" for the apps, on the Cluster Master's entry in the site
// (the name its certificate is for). "" when the front door is off. Caller holds a.mu.
func (a *App) frontDoorAddrLocked(nodeID string) string {
	c := a.frontDoorCfgLocked()
	if !c.On || nodeID != a.relayHolder() {
		return ""
	}
	name := c.Name
	if name == "" && nodeID == a.node.NodeID {
		fd.Lock()
		if len(fd.names) > 0 && !strings.HasPrefix(fd.names[0], "*") {
			name = fd.names[0]
		}
		fd.Unlock()
	}
	if name == "" {
		name = a.settings().DDNS
		if n := decode[NodeRec](a.recGet("node", nodeID)); name == "" && n != nil {
			name = a.ddnsForLocked(n)
		}
	}
	if name == "" {
		return ""
	}
	return net.JoinHostPort(name, strconv.Itoa(c.outPort()))
}

// ---------- the running front door ----------

var fd = struct {
	sync.Mutex
	cert      *tls.Certificate // the trusted certificate; nil: the device's own
	names     []string
	notAfter  time.Time
	source    string // "asus", "paste"
	certErr   string // the last attempt to get the certificate
	fetched   time.Time
	tried     time.Time
	pasteSum  string // the pasted certificate in use (to notice a new one)
	listening int
	listenErr string
	mapped    bool
	mapErr    string
	mappedExt int
	mapVia    string // "upnp", "router" (the router's own port forward)
	srv       *http.Server
}{}

// fdWake ends the front door loop's wait early (a changed setting, here or from a peer).
var fdWake = make(chan struct{}, 1)

func fdWakeUp() {
	select {
	case fdWake <- struct{}{}:
	default:
	}
}

func (a *App) frontDoorPort() int { return a.node.Port + 5 }

// frontDoorLoop starts and stops the front door as the setting changes, keeps its
// certificate current and, on the Cluster Master, its router mapping.
func (a *App) frontDoorLoop() {
	time.Sleep(5 * time.Second)
	lastMap := time.Time{}
	mapEvery := 20 * time.Minute
	wasOn, holderWas := false, false
	for {
		a.mu.Lock()
		on := a.inSite() && a.frontDoorCfgLocked().On && !a.strand.holding()
		upnp := a.node.UPnP
		port := a.frontDoorPort()
		cfg := *a.frontDoorCfgLocked()
		holder := a.frontDoorHoldsLocked(&cfg)
		a.mu.Unlock()
		fd.Lock()
		running := fd.srv != nil
		fd.Unlock()
		switch {
		case on && !running:
			a.frontDoorStart(port)
		case !on && running:
			a.frontDoorStop()
		}
		if on && holder {
			a.frontDoorCert(&cfg, false)
			// at once when it becomes this device's, every 2 minutes while it is not open, then every 20
			if lastMap.IsZero() || time.Since(lastMap) > mapEvery {
				lastMap = time.Now()
				mapEvery = 2 * time.Minute
				if a.frontDoorMap(port, cfg.outPort(), cfg.Conn, upnp) {
					mapEvery = 20 * time.Minute
				}
			}
		} else if on && cfg.certSrc() == "paste" {
			a.frontDoorCert(&cfg, false) // a pasted certificate costs nothing to load anywhere
		}
		if !holder || !on {
			if a.frontDoorRelease(cfg.Conn) { // another device holds the port now: it opens it
				lastMap, mapEvery = time.Time{}, 20*time.Minute
			}
		}
		if wasOn && !on && holderWas {
			// turned off: Action Tunnel's rule on the router goes too (UPnP mappings end by themselves)
			if err := a.asusUnforward(cfg.Conn, cfg.outPort(), port); err != nil {
				logf("front door: could not remove the router's port forward: %v", err)
			}
		}
		wasOn, holderWas = on, holder
		select {
		case <-fdWake:
			time.Sleep(300 * time.Millisecond) // let the saving request finish
			lastMap = time.Time{}              // a changed setting may move the port: map it again now
		case <-time.After(30 * time.Second):
		}
	}
}

// fdStartMu: the loop and a saved change (frontDoorKick) may both start the front door at
// once; the second must not fail on the port the first just took and report it as an error.
var fdStartMu sync.Mutex

func (a *App) frontDoorStart(port int) {
	fdStartMu.Lock()
	defer fdStartMu.Unlock()
	fd.Lock()
	running := fd.srv != nil
	fd.Unlock()
	if running {
		return
	}
	a.mu.Lock()
	own := a.cert
	root := a.rootH
	a.mu.Unlock()
	if root == nil {
		return // the device's own port is not up yet: the next round
	}
	h := a.frontDoor(root)
	tc := &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: acmeALPNConfig, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		fd.Lock()
		c := fd.cert
		fd.Unlock()
		if c != nil {
			return c, nil
		}
		if c := clusterCert("main"); c != nil { // 0.9.3: the cluster's certificate
			return c, nil
		}
		return &own, nil
	}}
	srv := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: a.floodWrap(h), TLSConfig: tc, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 256 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	ln, err := a.guardListen(srv.Addr) // 0.9.9: flood guard
	fd.Lock()
	defer fd.Unlock()
	if err != nil {
		fd.listenErr = err.Error()
		return
	}
	fd.srv, fd.listening, fd.listenErr = srv, port, ""
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fd.Lock()
			fd.listenErr = err.Error()
			fd.srv, fd.listening = nil, 0
			fd.Unlock()
		}
	}()
	logf("front door listening on port %d", port)
}

func (a *App) frontDoorStop() {
	fd.Lock()
	s := fd.srv
	fd.srv, fd.listening = nil, 0
	fd.Unlock()
	if s != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.Shutdown(ctx)
		cancel()
		logf("front door stopped")
	}
}

// frontDoorMap opens the outside port: UPnP first when the device uses it (only that
// outside port: another one is no use to names without a port number), then, when UPnP is
// off or the router refuses it, the router's own port forward through the ASUS router addon.
// A mapping or rule that leads to another device of the cluster whose front door no longer
// answers at home (the Primary that went down, or the Secondary that held the port meanwhile)
// is taken over. Reports whether the port is open.
func (a *App) frontDoorMap(port, ext int, connID string, upnp bool) bool {
	var err error
	via := ""
	if upnp {
		if e := upnpEntry(ext, "TCP"); e != nil && e["to"] != "" && e["thisDevice"] != "" && e["to"] != e["thisDevice"]+":"+strconv.Itoa(port) && a.frontDoorStealable(e["to"]) {
			upnpUnmap(ext, "TCP")
		}
		if err = upnpMapExact(ext, port, "TCP", "Action Tunnel front door"); err == nil {
			via = "upnp"
		}
	} else {
		err = errors.New("UPnP is off on this device")
	}
	if via == "" {
		upErr := err
		if ferr := a.asusForward(connID, ext, port); ferr == nil {
			err, via = nil, "router"
		} else {
			err = fmt.Errorf("UPnP: %v; router port forward: %v", upErr, ferr)
		}
	}
	fd.Lock()
	defer fd.Unlock()
	if err == nil {
		fd.mapped, fd.mappedExt, fd.mapErr, fd.mapVia = true, ext, "", via
		return true
	}
	fd.mapped, fd.mapErr, fd.mapVia = false, err.Error(), ""
	return false
}

// frontDoorRelease gives the outside port up when another device holds it now: the UPnP
// mapping, or the router's rule while it still leads here (the next holder adds its own).
// Reports whether this device had it.
func (a *App) frontDoorRelease(connID string) bool {
	fd.Lock()
	ext, via, was := fd.mappedExt, fd.mapVia, fd.mapped
	fd.mapped, fd.mappedExt, fd.mapVia = false, 0, ""
	fd.Unlock()
	if !was {
		return false
	}
	switch via {
	case "upnp":
		upnpUnmap(ext, "TCP")
	case "router":
		if err := a.asusUnforward(connID, ext, a.frontDoorPort()); err != nil {
			logf("front door: could not remove the router's port forward: %v", err)
		}
	}
	return true
}

// frontDoorCert loads or refreshes the certificate. now: fetch from the router even when
// the copy is recent (the Fetch now button).
func (a *App) frontDoorCert(cfg *FrontDoorCfg, now bool) error {
	switch cfg.certSrc() {
	case "self":
		fd.Lock()
		fd.cert, fd.names, fd.source, fd.certErr = nil, nil, "self", ""
		fd.Unlock()
		return nil
	case "paste":
		fd.Lock()
		same := fd.source == "paste" && fd.pasteSum == cfg.CertPEM && fd.cert != nil
		fd.Unlock()
		if same {
			return nil
		}
		err := fdInstall([]byte(cfg.CertPEM), []byte(cfg.KeyPEM), "paste")
		if err == nil {
			fd.Lock()
			fd.pasteSum = cfg.CertPEM
			fd.Unlock()
		}
		return err
	}
	// "cluster": the cluster's certificate, kept by clustercert.go (0.9.3)
	fd.Lock()
	fd.cert, fd.names, fd.source, fd.certErr = nil, nil, "cluster", ""
	fd.Unlock()
	if now {
		return a.clusterCertRound(true)
	}
	return nil
}

// fdInstall checks a certificate and key and puts them in use.
func fdInstall(certPEM, keyPEM []byte, source string) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		e := errors.New("the certificate and key do not match or cannot be read: " + err.Error())
		fd.Lock()
		fd.certErr = e.Error()
		fd.Unlock()
		return e
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	if time.Now().After(leaf.NotAfter) {
		e := fmt.Errorf("the certificate ended on %s", leaf.NotAfter.Format("2006-01-02"))
		fd.Lock()
		fd.certErr = e.Error()
		fd.Unlock()
		return e
	}
	pair.Leaf = leaf
	// a certificate without its issuer (ASUS keeps the leaf only on some firmware): phones
	// do not look the issuer up themselves, so it is fetched once from the address the
	// certificate names
	if len(pair.Certificate) == 1 && !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) {
		if ic := fetchIssuer(leaf); ic != nil {
			pair.Certificate = append(pair.Certificate, ic)
		}
	}
	fd.Lock()
	fd.cert, fd.names, fd.notAfter, fd.source, fd.certErr = &pair, leaf.DNSNames, leaf.NotAfter, source, ""
	fd.Unlock()
	return nil
}

func fetchIssuer(leaf *x509.Certificate) []byte {
	for _, u := range leaf.IssuingCertificateURL {
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			continue
		}
		cl := &http.Client{Timeout: 10 * time.Second}
		resp, err := cl.Get(u)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if blk, _ := pem.Decode(b); blk != nil {
			b = blk.Bytes
		}
		if c, err := x509.ParseCertificate(b); err == nil && leaf.CheckSignatureFrom(c) == nil {
			return c.Raw
		}
	}
	return nil
}

func frontDoorCopyPaths(dir string) (string, string) {
	return filepath.Join(dir, "frontdoor-cert.pem"), filepath.Join(dir, "frontdoor-key.pem")
}

func readFrontDoorCopy(dir string) ([]byte, []byte, error) {
	cf, kf := frontDoorCopyPaths(dir)
	c, err := os.ReadFile(cf)
	if err != nil {
		return nil, nil, err
	}
	k, err := os.ReadFile(kf)
	return c, k, err
}

func saveFrontDoorCopy(dir string, c, k []byte) {
	cf, kf := frontDoorCopyPaths(dir)
	for _, f := range [][2]any{{cf, c}, {kf, k}} {
		name, data := f[0].(string), f[1].([]byte)
		if os.WriteFile(name+".tmp", data, 0o600) == nil {
			os.Rename(name+".tmp", name)
		}
	}
}

// ---------- the certificate from the ASUS router ----------

// asusRouter: the ASUS router addon's connection (its own sign-in when it runs on this
// device: ASUS routers allow one session at a time). connID "" = the first one.
func (a *App) asusRouter(connID string) (*asusConn, error) {
	a.mu.Lock()
	var rec *ConnRec
	var rt *connRuntime
	ids := []string{}
	for _, rr := range a.recList("connector") {
		if c := decode[ConnRec](rr); c != nil && c.Type == "asus" && (connID == "" || rr.ID == connID) {
			ids = append(ids, rr.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) > 0 {
		rec = decode[ConnRec](a.recGet("connector", ids[0]))
		rt = a.conns[ids[0]]
	}
	a.mu.Unlock()
	if rec == nil {
		return nil, errors.New("add the ASUS router addon (Addons › Add) with the router's user name and password first; the certificate is copied through it")
	}
	var r *asusConn
	if rt != nil {
		rt.mu.Lock()
		r, _ = rt.c.(*asusConn)
		rt.mu.Unlock()
	}
	if r == nil {
		if rec.Settings["url"] == "" {
			return nil, errors.New("the ASUS router addon has no router address")
		}
		r = newAsus(rec.Settings)
	}
	return r, nil
}

// asusFetchCert copies the router's HTTPS certificate and key: the file its web page's
// Export button downloads (cert_key.tar, holding cert.pem and key.pem): whichever
// certificate the router uses (its Let's Encrypt one, an imported one or its own).
func (a *App) asusFetchCert(connID string) ([]byte, []byte, error) {
	r, err := a.asusRouter(connID)
	if err != nil {
		return nil, nil, err
	}
	b, err := r.req("GET", "/cert_key.tar", nil)
	if err != nil {
		return nil, nil, fmt.Errorf("could not copy the certificate from the router: %v", err)
	}
	c, k, err := certFromTar(b)
	if err != nil {
		return nil, nil, err
	}
	return c, k, nil
}

// certFromTar reads cert.pem and key.pem from the router's download (a tar, gzipped on
// some firmware).
func certFromTar(b []byte) ([]byte, []byte, error) {
	var rd io.Reader = bytes.NewReader(b)
	if len(b) > 2 && b[0] == 0x1f && b[1] == 0x8b {
		z, err := gzip.NewReader(rd)
		if err != nil {
			return nil, nil, err
		}
		rd = z
	}
	tr := tar.NewReader(rd)
	var cert, key []byte
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if bytes.Contains(b, []byte("<html")) || bytes.Contains(b, []byte("<HTML")) {
				return nil, nil, errors.New("the router answered with a web page instead of the certificate: on the router, open WAN › DDNS and check that HTTPS/SSL Certificate is set to Let's Encrypt (Free Certificate) or to your imported certificate")
			}
			return nil, nil, errors.New("the router's certificate download could not be read: " + err.Error())
		}
		data, _ := io.ReadAll(io.LimitReader(tr, 256<<10))
		switch strings.ToLower(path.Base(h.Name)) {
		case "cert.pem", "cert.crt", "fullchain.pem":
			if cert == nil || strings.Contains(strings.ToLower(h.Name), "fullchain") {
				cert = data
			}
		case "key.pem", "key.key", "privkey.pem":
			key = data
		}
	}
	if cert == nil || key == nil {
		return nil, nil, errors.New("the router's download held no certificate: on the router, open WAN › DDNS and set HTTPS/SSL Certificate to Let's Encrypt or import your own certificate")
	}
	return cert, key, nil
}

// ---------- requests ----------

// frontDoor: the front door's requests: names of screens, web pages under a name, and
// everything else as the device's own port answers it.
func (a *App) frontDoor(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__at/wake" && r.Method == http.MethodPost {
			a.fdWake(w, r) // the offline page's Wake button (offlinepage.go)
			return
		}
		if r.URL.Path == fdLoginPath && r.Method == http.MethodPost {
			a.fdLogin(w, r) // fdsignin.go
			return
		}
		seg, rest := fdSplit(r.URL.Path)
		cfg := a.frontDoorCfg()
		if p := cfg.path(seg); p != nil {
			if rest == "" {
				http.Redirect(w, r, "/"+seg+"/"+fdQuery(r), http.StatusFound)
				return
			}
			a.fdProxy(w, r, p, true)
			return
		}
		// a page's script asking for "/activities" or "/" (Plex does both) is not a visitor
		// opening a screen: only a browser's own navigation gets Action Tunnel there
		nav := fdNavigation(r)
		if dp := a.dropProxyName(); dp != "" && seg == dp && (rest == "" || rest == "/") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			if a.isDropMaster() {
				a.hDropPage(w, r)
				return
			}
		}
		if seg == "voice" && nav && rest == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			// 1.0: /voice is also where guest links point (https://name/voice#…): the page takes a
			// guest in, and sends anyone without a link on to the Voice screen
			a.hGuestPage(w, r)
			return
		}
		if v, ok := fdViews[seg]; ok && nav && (rest == "" || rest == "/") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			http.Redirect(w, r, "/#/"+v, http.StatusFound)
			return
		}
		if seg == "" && !nav {
			if p := cfg.path(fdRefererSeg(r)); p != nil {
				a.fdProxy(w, r, p, false)
				return
			}
			if ck, err := r.Cookie("at_fd_last"); err == nil && r.URL.RawQuery != "" {
				if p := cfg.path(ck.Value); p != nil {
					a.fdProxy(w, r, p, false)
					return
				}
			}
		}
		if a.mux != nil && seg != "" {
			if _, pat := a.mux.Handler(r); pat == "" {
				// not one of Action Tunnel's: a web page's own link, without its name
				if p := cfg.path(fdRefererSeg(r)); p != nil {
					a.fdProxy(w, r, p, false)
					return
				}
				if ck, err := r.Cookie("at_fd_last"); err == nil {
					if p := cfg.path(ck.Value); p != nil {
						a.fdProxy(w, r, p, false)
						return
					}
				}
			}
		}
		h.ServeHTTP(w, r)
	})
}

// fdNavigation: the browser opening a page (an address typed, a link, a redirect), not a
// page's script fetching something. Browsers without Sec-Fetch-Mode count by Accept.
func fdNavigation(r *http.Request) bool {
	if m := r.Header.Get("Sec-Fetch-Mode"); m != "" {
		return m == "navigate"
	}
	acc := r.Header.Get("Accept")
	return acc == "" || strings.Contains(acc, "text/html") || strings.HasPrefix(acc, "*/*")
}

// fdBounce: a page opened from another site (Plex's sign-in at app.plex.tv sending the
// browser back) comes without Action Tunnel's sign-in cookie, which is SameSite=Strict.
// The page loads itself again from here, which sends it, keeping its address and #part.
// The same address with a #part would only move within the page (Plex comes back to
// ".../index.html#!/login?..."), so it goes once to the address marked with fdMark, which
// is sent back to the address without it: a redirect keeps the #part.
const fdBounce = `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="referrer" content="no-referrer"><title>Action Tunnel</title>` +
	`<noscript><meta http-equiv="refresh" content="0"></noscript></head><body><script>` +
	`var h=location.href,i=h.indexOf("#"),b=i<0?h:h.slice(0,i),f=i<0?"":h.slice(i);` +
	`if(b.indexOf("` + fdMark + `")<0)location.replace(b+(b.indexOf("?")<0?"?":"&")+"` + fdMark + `"+f)` +
	`</script></body></html>`

const fdMark = "at_fdb=1"

// fdUnmark: the query without fdMark, and whether it had it.
func fdUnmark(q string) (string, bool) {
	if q == "" {
		return q, false
	}
	parts := strings.Split(q, "&")
	out := parts[:0]
	had := false
	for _, p := range parts {
		if p == fdMark {
			had = true
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, "&"), had
}

func fdQuery(r *http.Request) string {
	if r.URL.RawQuery != "" {
		return "?" + r.URL.RawQuery
	}
	return ""
}

// fdSplit: "/dsm/webman/x" -> "dsm", "/webman/x"; "/voice" -> "voice", "".
func fdSplit(p string) (string, string) {
	p = strings.TrimPrefix(p, "/")
	seg, rest, ok := strings.Cut(p, "/")
	if ok {
		rest = "/" + rest
	}
	return strings.ToLower(seg), rest
}

func fdRefererSeg(r *http.Request) string {
	ref := r.Header.Get("Referer")
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil || !strings.EqualFold(u.Host, r.Host) {
		return ""
	}
	seg, _ := fdSplit(u.Path)
	return seg
}

// fdSignedIn: the browser's Action Tunnel session, for web pages under a name.
func (a *App) fdSignedIn(r *http.Request, p *FDPath) (string, int, string) {
	var tokens []string
	for _, name := range []string{"at_session", pagesCookie} {
		if ck, err := r.Cookie(name); err == nil && ck.Value != "" {
			tokens = append(tokens, ck.Value)
		}
	}
	if len(tokens) == 0 {
		return "", 401, "sign in first"
	}
	ip := clientIP(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lockedLocked() != nil {
		return "", 423, lockMsg
	}
	var s *Session
	for _, tok := range tokens {
		if x := a.sessions[tok]; x != nil && !time.Now().After(x.Exp) && x.Epoch == a.node.Epoch {
			s = x
			break
		}
	}
	if s == nil {
		return "", 401, "sign in first"
	}
	if s.Kind == portableKind {
		return "", 403, "this sign-in is for remote screens only"
	}
	if s.DCert != "" && s.Priv == nil {
		if _, err := a.verifyDelegation(s.DCert, s.User); err != nil {
			return "", 401, "sign in first"
		}
	}
	if s.Kind == "app" {
		if dv := decode[DeviceRec](a.recGet("device", s.Device)); a.devRevoked(s.Device, dv) {
			return "", 401, "this device has been removed from the cluster"
		}
	} else if !privateIP(ip) && !a.settings().WebInternet && !a.fdPagesOnlyLocked(r) {
		return "", 403, "the web interface is not enabled for internet access (Settings › Cluster › Connection › Allow the web interface from the internet)"
	}
	u := a.userRec(s.User)
	if u == nil || u.Status != "active" {
		return "", 401, "sign in first"
	}
	if p.Who == "master" && !u.Master {
		return "", 403, "only the master can open this page"
	}
	return s.User, 0, ""
}

var fdTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // home devices' own certificates
	t.ResponseHeaderTimeout = 60 * time.Second
	return t
}()

// fdProxy passes a request to a web page on the home network. strip: the request came
// with the page's name, which is taken off (unless the page is set up to keep it).
func (a *App) fdProxy(w http.ResponseWriter, r *http.Request, p *FDPath, strip bool) {
	q, marked := fdUnmark(r.URL.RawQuery)
	if marked {
		r.URL.RawQuery = q
	}
	user, code, msg := a.fdSignedIn(r, p)
	if code != 0 {
		if code == 401 && r.Method == http.MethodGet && fdNavigation(r) && strings.Contains(r.Header.Get("Accept"), "text/html") {
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, fdBounce)
				return
			}
			if a.fdPagesOnly(r) {
				// the web interface's sign-in is closed to this visitor: the page's own
				title := p.Title
				if title == "" {
					title = p.Name
				}
				fdSignInPage(w, title)
				return
			}
			// back to the same address (and its query) after signing in, not just the page's start
			next := "/" + p.Name + "/"
			if strip {
				if _, rest := fdSplit(r.URL.Path); len(rest) > 1 {
					next += strings.TrimPrefix(rest, "/")
				}
			}
			next += fdQuery(r)
			http.Redirect(w, r, "/?next="+url.QueryEscape(next), http.StatusFound)
			return
		}
		http.Error(w, msg, code)
		return
	}
	if marked {
		// back from fdBounce with the sign-in cookie: the page's own address (the browser keeps the #part)
		http.Redirect(w, r, r.URL.EscapedPath()+fdQuery(r), http.StatusFound)
		return
	}
	target, err := url.Parse(normalizeURL(p.Target))
	if err != nil || target.Host == "" {
		http.Error(w, "this page's address is not valid: "+p.Target, 502)
		return
	}
	title := p.Title
	if title == "" {
		title = p.Name
	}
	// 0.9.2: a device known to be off or asleep gets its page at once (offlinepage.go)
	if a.knownDown(target) {
		a.downPage(w, r, target, nil, title, p.Name, user)
		return
	}
	prefix := "/" + p.Name
	rp := &httputil.ReverseProxy{
		Transport: fdTransport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			in := pr.In.URL.Path
			if strip && !p.Strip {
				_, in = fdSplit(in)
				if in == "" {
					in = "/"
				}
			}
			pr.Out.URL.Scheme, pr.Out.URL.Host = target.Scheme, target.Host
			pr.Out.URL.Path = strings.TrimRight(target.Path, "/") + in
			pr.Out.URL.RawPath = ""
			pr.Out.Host = target.Host
			pr.SetXForwarded()
			pr.Out.Header.Set("X-Forwarded-Prefix", prefix)
			pr.Out.Header.Set("X-Script-Name", prefix) // OctoPrint and other Flask pages
			// the page gets its own cookies, never Action Tunnel's sign-in
			var keep []string
			for _, c := range pr.In.Cookies() {
				if !strings.HasPrefix(c.Name, "at_") {
					keep = append(keep, c.Name+"="+c.Value)
				}
			}
			pr.Out.Header.Del("Cookie")
			if len(keep) > 0 {
				pr.Out.Header.Set("Cookie", strings.Join(keep, "; "))
			}
			if o := pr.In.Header.Get("Origin"); o != "" {
				pr.Out.Header.Set("Origin", target.Scheme+"://"+target.Host)
			}
			if ref := pr.In.Header.Get("Referer"); ref != "" {
				if u, err := url.Parse(ref); err == nil {
					rp := u.Path
					if s, rest := fdSplit(u.Path); s == p.Name && !p.Strip {
						rp = rest
					}
					pr.Out.Header.Set("Referer", target.Scheme+"://"+target.Host+rp)
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// its own addresses back under the name
			if loc := resp.Header.Get("Location"); loc != "" {
				resp.Header.Set("Location", fdLocation(loc, target, prefix, p.Strip))
			}
			// a cookie for the page's path stays with it: "/" would be every page's
			if sc := resp.Header.Values("Set-Cookie"); len(sc) > 0 && !p.Strip {
				resp.Header.Del("Set-Cookie")
				for _, c := range sc {
					resp.Header.Add("Set-Cookie", fdCookie(c))
				}
			}
			// pages that refuse to be shown inside another page are fine here: this is the top page
			if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") && resp.StatusCode < 300 {
				resp.Header.Add("Set-Cookie", (&http.Cookie{Name: "at_fd_last", Value: p.Name, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}).String())
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			a.downPage(w, r, target, err, title, p.Name, user)
		},
	}
	rp.ServeHTTP(w, r)
}

// fdLocation: a redirect from the page, to the same page under its name.
func fdLocation(loc string, target *url.URL, prefix string, keep bool) string {
	u, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	if u.IsAbs() {
		if !strings.EqualFold(u.Host, target.Host) {
			return loc // somewhere else altogether
		}
		u.Scheme, u.Host = "", ""
	}
	if !strings.HasPrefix(u.Path, "/") {
		return u.String() // relative: stays under the name by itself
	}
	if keep {
		return u.String()
	}
	if tp := strings.TrimRight(target.Path, "/"); tp != "" && strings.HasPrefix(u.Path, tp) {
		u.Path = strings.TrimPrefix(u.Path, tp)
	}
	u.Path = prefix + u.Path
	return u.String()
}

// fdCookie leaves a page's cookie as it is but for "Domain" (the page's own address).
func fdCookie(c string) string {
	parts := strings.Split(c, ";")
	out := parts[:1]
	for _, p := range parts[1:] {
		if k := strings.ToLower(strings.TrimSpace(strings.SplitN(p, "=", 2)[0])); k == "domain" {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, ";")
}

// ---------- settings ----------

func (a *App) hFrontDoor(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	cfg := *a.frontDoorCfgLocked()
	holder := a.relayHolder()
	holderName := ""
	if n := decode[NodeRec](a.recGet("node", holder)); n != nil {
		holderName = n.Name
	}
	addr := a.frontDoorAddrLocked(holder)
	webInternet := a.settings().WebInternet
	asus := []map[string]string{}
	for _, rr := range a.recList("connector") {
		if cr := decode[ConnRec](rr); cr != nil && cr.Type == "asus" {
			asus = append(asus, map[string]string{"id": rr.ID, "name": cr.Name, "url": cr.Settings["url"]})
		}
	}
	port := a.frontDoorPort()
	self := a.node.NodeID
	a.mu.Unlock()
	hasKey := cfg.KeyPEM != ""
	cfg.KeyPEM = ""
	if hasKey {
		cfg.KeyPEM = "set"
	}
	fd.Lock()
	st := map[string]any{"listening": fd.listening, "listenErr": fd.listenErr, "mapped": fd.mapped, "mapErr": fd.mapErr, "mapVia": fd.mapVia, "source": fd.source, "certErr": fd.certErr,
		"names": fd.names, "fetched": unixOr0(fd.fetched)}
	if fd.cert != nil {
		st["notAfter"] = fd.notAfter.Unix()
		st["issuer"] = certIssuer(fd.cert.Leaf)
	}
	fd.Unlock()
	if cfg.certSrc() == "cluster" { // 0.9.3: what the cluster's certificate holds
		if m, ok := clusterCertStatus()["main"].(map[string]any); ok {
			for _, k := range []string{"names", "notAfter", "issuer", "fetched"} {
				st[k] = m[k]
			}
			if e, _ := m["err"].(string); e != "" {
				st["certErr"] = e
			}
		}
	}
	views := []string{}
	for k := range fdViews {
		views = append(views, k)
	}
	sort.Strings(views)
	link := ""
	if addr != "" {
		h, p, _ := net.SplitHostPort(addr)
		link = "https://" + h
		if p != "443" {
			link += ":" + p
		}
	}
	writeJSON(w, 200, map[string]any{"cfg": cfg, "status": st, "holder": holder, "holderName": holderName, "isHolder": holder == self, "insidePort": port,
		"url": link, "webInternet": webInternet, "asus": asus, "views": views, "fixed": a.frontDoorFixed(), "handoff": a.frontDoorHandoffStatus()})
}

// frontDoorFixed: what the front door already answers by itself (not configurable), and
// what keeps its own port, as listed under the front door's settings.
func (a *App) frontDoorFixed() map[string]any {
	a.mu.Lock()
	p := a.node.Port
	a.mu.Unlock()
	web := "TCP " + strconv.Itoa(p)
	by := map[string][]string{}
	for k, v := range fdViews {
		by[v] = append(by[v], k)
	}
	screens := []map[string]any{}
	for v, ns := range by {
		sort.Slice(ns, func(i, j int) bool { return ns[i] == v || (ns[j] != v && ns[i] < ns[j]) })
		screens = append(screens, map[string]any{"view": v, "names": ns, "port": web})
	}
	sort.Slice(screens, func(i, j int) bool { return screens[i]["view"].(string) < screens[j]["view"].(string) })
	own := []map[string]any{
		{"names": []string{""}, "what": "The web interface and the apps", "port": web},
		{"names": []string{"api"}, "what": "The apps' and the web interface's API", "port": web},
		{"names": []string{"assets", "favicon.ico", "robots.txt"}, "what": "The web interface's files", "port": web},
		{"names": []string{"guest"}, "what": "Guest links", "port": web},
		{"names": []string{a.dropProxyName()}, "what": "Guest file drop", "port": web},
		{"names": []string{"webcopy"}, "what": "Web copies", "port": web},
		{"names": []string{"mcp"}, "what": "Claude (MCP)", "port": web},
		{"names": []string{"dsm.cgi", ".well-known"}, "what": "Reserved", "port": web},
	}
	apart := []map[string]any{
		{"what": "The front door itself (from outside)", "port": "TCP " + strconv.Itoa(p+5)},
		{"what": "Guest file drop (direct port)", "port": "TCP " + strconv.Itoa(a.dropConfig().Port)},
		{"what": "Devices and apps, directly", "port": web},
		{"what": "Relayed device web pages", "port": "TCP " + strconv.Itoa(p+3)},
		{"what": "VPN", "port": "UDP " + strconv.Itoa(vpnPort)},
		{"what": "VPN over TCP", "port": "TCP " + strconv.Itoa(vpnPort)},
		{"what": "Remote screen relay", "port": "UDP " + strconv.Itoa(p+4)},
		{"what": "Voice (Mumble apps)", "port": "TCP " + strconv.Itoa(mumblePort)},
		{"what": "Chat (IRC apps)", "port": "TCP " + strconv.Itoa(ircPort)},
	}
	return map[string]any{"screens": screens, "own": own, "apart": apart}
}

func (a *App) hFrontDoorSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in FrontDoorCfg
	if !readJSON(w, r, &in) {
		return
	}
	if !c.U.Master {
		fail(w, 403, "only the master can change the front door")
		return
	}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	if in.Name != "" && (strings.ContainsAny(in.Name, "/: ") || !strings.Contains(in.Name, ".")) {
		fail(w, 400, "the name is an internet name, like myhome.asuscomm.com (no https:// and no port)")
		return
	}
	if in.Port < 0 || in.Port > 65535 {
		fail(w, 400, "the outside port is a number from 1 to 65535")
		return
	}
	switch in.Cert {
	case "", "asus", "cluster", "paste", "self":
	default:
		fail(w, 400, "unknown certificate source")
		return
	}
	seen := map[string]bool{}
	for i := range in.Paths {
		p := &in.Paths[i]
		p.Name = strings.ToLower(strings.Trim(strings.TrimSpace(p.Name), "/"))
		p.Target = strings.TrimSpace(p.Target)
		if !fdNameRe.MatchString(p.Name) {
			fail(w, 400, "“"+p.Name+"”: a name is lower case letters, digits, - and _ (up to 32)")
			return
		}
		if fdReserved(p.Name) {
			fail(w, 400, "“"+p.Name+"” is taken by Action Tunnel itself; choose another name")
			return
		}
		if seen[p.Name] {
			fail(w, 400, "“"+p.Name+"” is listed twice")
			return
		}
		seen[p.Name] = true
		u, err := url.Parse(normalizeURL(p.Target))
		if err != nil || u.Host == "" {
			fail(w, 400, "“"+p.Name+"”: enter the page's address on the home network, like https://192.168.1.10:5001")
			return
		}
		p.Target = u.String()
		if p.Who != "master" {
			p.Who = ""
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.frontDoorCfgLocked()
	if in.Cert == "paste" {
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
	if err := a.sput(c, "settings", "frontdoor", in, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "frontdoor.save", map[bool]string{true: "on", false: "off"}[in.On], true)
	go func() { // take effect now rather than at the next round
		time.Sleep(300 * time.Millisecond)
		a.frontDoorKick(in)
	}()
	okJSON(w)
}

// frontDoorKick applies a saved change on this device straight away.
func (a *App) frontDoorKick(cfg FrontDoorCfg) {
	a.mu.Lock()
	holder := a.relayHolder() == a.node.NodeID
	port := a.frontDoorPort()
	a.mu.Unlock()
	fd.Lock()
	running := fd.srv != nil
	fd.Unlock()
	if cfg.On && !running {
		a.frontDoorStart(port)
	} else if !cfg.On && running {
		a.frontDoorStop()
	}
	if cfg.On && (holder || cfg.certSrc() == "paste") {
		fd.Lock()
		if fd.source != cfg.certSrc() {
			fd.cert, fd.fetched, fd.tried = nil, time.Time{}, time.Time{}
		}
		fd.Unlock()
		a.frontDoorCert(&cfg, false)
	}
}

// hFrontDoorFetch: copy the certificate from the router now (on the Cluster Master).
func (a *App) hFrontDoorFetch(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master {
		fail(w, 403, "only the master can change the front door")
		return
	}
	cfg := a.frontDoorCfg()
	if cfg.certSrc() != "cluster" {
		fail(w, 400, "the front door does not use the cluster's certificate")
		return
	}
	if err := a.frontDoorCert(cfg, true); err != nil {
		fail(w, 502, err.Error())
		return
	}
	m, _ := clusterCertStatus()["main"].(map[string]any)
	writeJSON(w, 200, map[string]any{"ok": true, "names": m["names"], "notAfter": m["notAfter"]})
}

// fdJSON: for tests and diagnostics.
func fdJSON() string {
	fd.Lock()
	defer fd.Unlock()
	b, _ := json.Marshal(map[string]any{"source": fd.source, "names": fd.names, "err": fd.certErr, "listening": fd.listening})
	return string(b)
}
