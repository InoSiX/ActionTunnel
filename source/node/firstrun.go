package main

// First run: join an existing site (found on the network or typed in) by signing in
// with an account allowed to add devices, or create a new site.
//
// The setup code is needed only when setup happens from another machine. It proves
// that whoever sets the device up can see the device itself, so nobody else on the
// network can claim a fresh device first. On the same PC (the Action Tunnel window,
// a loopback connection) and from the Synology install wizard (DSM already proved you
// are its administrator) no code is asked for.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type siteSeen struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Nodes map[string]string `json:"nodes"` // node name -> address
	Ports map[string]int    `json:"ports,omitempty"`
	Seen  time.Time         `json:"-"`
}

// trustedLocal: the request comes from this machine and was not relayed (the DSM
// window relays from loopback but marks it).
func trustedLocal(r *http.Request) bool {
	return isLoopback(r) && (r.Header.Get("X-AT-Forwarded") == "" || theApp != nil && theApp.dsmAdmin(r))
}

func validNewUser(user, pw string) error {
	if len(user) < 2 || len(user) > 40 || strings.ContainsAny(user, "/:* ") || len(pw) < 10 {
		return errors.New("choose a user name (no spaces) and a password of at least 10 characters")
	}
	return nil
}

// createSiteLocked makes a new site with this device and the master account. Caller holds a.mu.
func (a *App) createSiteLocked(user, pw, siteName, devName, totpSecret string) (*UserRec, ed25519.PrivateKey, error) {
	if a.inSite() {
		return nil, nil, errors.New("this device is already set up")
	}
	user = strings.TrimSpace(user)
	if err := validNewUser(user, pw); err != nil {
		return nil, nil, err
	}
	u := &UserRec{Name: user, Master: true, Status: "active", Role: "admin", Perms: map[string][]string{}, Folders: []string{"*"},
		Storage: map[string]string{"*": "rw"}, Created: time.Now().Unix(), TOTP: totpSecret}
	setPassword(u, pw, nil)
	key := u.unlockKey(pw)
	a.node.SiteID = randHex(8)
	a.node.SiteKey = make([]byte, 32)
	rand.Read(a.node.SiteKey)
	a.node.SiteRoot = u.PubKey
	a.node.SiteName = strings.TrimSpace(siteName)
	if a.node.SiteName == "" {
		a.node.SiteName = "Home cluster"
	}
	if n := strings.TrimSpace(devName); n != "" && len(n) <= 40 {
		a.node.Name = n
	}
	if err := a.recPut("user", strings.ToLower(u.Name), u, false, strings.ToLower(u.Name), key); err != nil {
		a.node.SiteID = ""
		return nil, nil, err
	}
	st := a.settings()
	st.PushKey = randHex(32)
	st.RelayOrder = []string{a.node.NodeID}
	a.recPut("settings", "site", st, false, strings.ToLower(u.Name), key)
	a.finishSetupLocked()
	return u, key, nil
}

// installNetLocked applies the install's choice for the router (0.8.8). On (the default):
// the router opens this device's port by UPnP and the device announces its outside port,
// so devices away from home connect to it directly. Off: it is reached on the home
// network, and from outside through the Cluster Master. nil keeps the defaults.
// Caller holds a.mu.
func (a *App) installNetLocked(upnp *bool) {
	if upnp == nil {
		return
	}
	a.node.UPnP = *upnp
	if *upnp && a.node.Mode == "lan" {
		a.node.Mode = "direct"
	} else if !*upnp && a.node.Mode == "direct" {
		a.node.Mode = "lan"
	}
}

func (a *App) finishSetupLocked() {
	a.node.Former = nil
	a.publishSelfLocked()
	a.saveNode()
	a.setupCode = ""
	a.sitesSeen = map[string]*siteSeen{}
	os.Remove(filepath.Join(a.dir, "setup-code.txt"))
}

func (a *App) checkSetupCode(r *http.Request, code string) error {
	if trustedLocal(r) {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code))), []byte(a.setupCode)) != 1 {
		a.setupFailed()
		return errors.New("wrong setup code")
	}
	return nil
}

func (a *App) hSetup(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	var in struct {
		Code, User, Password, Name, Site, Totp, TotpSecret string
		UPnP                                               *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.TotpSecret != "" && !totpOK(in.TotpSecret, in.Totp) {
		fail(w, 400, "the two-factor code does not match; check the time on your phone")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inSite() {
		fail(w, 409, "this device is already set up")
		return
	}
	if err := a.checkSetupCode(r, in.Code); err != nil {
		fail(w, 403, err.Error())
		return
	}
	a.installNetLocked(in.UPnP)
	u, key, err := a.createSiteLocked(in.User, in.Password, in.Site, in.Name, in.TotpSecret)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	s := a.newSession(u, "web", "", key, r)
	setCookie(w, s)
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: clientIP(r)}, "site.create", a.node.SiteName, true)
	writeJSON(w, 200, map[string]any{"ok": true, "token": s.Token})
}

// ---------- sites found on the network ----------

func (a *App) hSetupSites(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []*siteSeen{}
	if !a.inSite() {
		for _, s := range a.sitesSeen {
			if time.Since(s.Seen) < 2*time.Minute {
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, 200, map[string]any{"sites": out, "local": trustedLocal(r), "os": runtime.GOOS})
}

// ---------- joining an existing site ----------

type admitReq struct {
	User     string  `json:"user"`
	Password string  `json:"password"`
	Totp     string  `json:"totp"`
	NodeID   string  `json:"nodeId"`
	Node     NodeRec `json:"node"`
}

type admitResp struct {
	SiteID   string    `json:"siteId"`
	SiteName string    `json:"siteName"`
	SiteRoot string    `json:"siteRoot"`
	SiteKey  []byte    `json:"siteKey"`
	KeyGen   int       `json:"keyGen"`
	Recs     []*Record `json:"recs"`
	From     string    `json:"from"`
	Error    string    `json:"error"`
	Totp     bool      `json:"totp"`
}

// joinSite asks a device already in a site to admit this one. Caller does not hold a.mu.
// With fp set (from the handshake), the certificate must be the one checked then.
func (a *App) joinSite(addr, user, pw, totp, fp string) error {
	addr = normAddr(addr)
	a.mu.Lock()
	if a.inSite() {
		a.mu.Unlock()
		return errors.New("this device is already in a cluster")
	}
	a.updateWakeMACs()
	self := NodeRec{Name: a.node.Name, Kind: a.node.Kind, OS: osName(), Arch: runtime.GOARCH, Version: version, Nets: localNets(), Port: a.node.Port,
		CertFP: a.certFP, PubKey: a.myPubKey(), Caps: caps(a.node.Kind), Mode: a.node.Mode, Wake: "unknown", WakeMACs: a.node.WakeMACs}
	for _, f := range a.node.Folders {
		self.Folders = append(self.Folders, f.Name)
	}
	req := admitReq{User: user, Password: pw, Totp: totp, NodeID: a.node.NodeID, Node: self}
	a.mu.Unlock()
	b, _ := json.Marshal(req)
	cl := insecureClient(40 * time.Second)
	if fp != "" {
		cl = pinnedClient(fp, 40*time.Second)
	}
	resp, err := cl.Post("https://"+addr+"/api/site/admit", "application/json", bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("cannot reach %s: %v", addr, err)
	}
	defer resp.Body.Close()
	var out admitResp
	json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out)
	if resp.StatusCode != 200 {
		if out.Totp {
			return errTotpNeeded
		}
		if resp.StatusCode == 409 && (strings.Contains(out.Error, "not in a cluster") || strings.Contains(out.Error, "not in a site")) {
			return errTargetNotSite
		}
		if out.Error == "" {
			out.Error = fmt.Sprintf("the device at %s refused (%d)", addr, resp.StatusCode)
		}
		return errors.New(out.Error)
	}
	if len(out.SiteKey) != 32 || out.SiteID == "" {
		return errors.New("bad answer from the cluster")
	}
	a.mu.Lock()
	a.node.SiteID, a.node.SiteName, a.node.SiteRoot, a.node.SiteKey, a.node.KeyGen, a.node.Epoch = out.SiteID, out.SiteName, out.SiteRoot, out.SiteKey, out.KeyGen, 0
	a.merge(out.Recs)
	a.addrs[out.From] = addr
	a.finishSetupLocked()
	a.mu.Unlock()
	logf("joined cluster %s through %s", out.SiteName, addr)
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	return nil
}

var errTotpNeeded = errors.New("enter the six-digit code from your authenticator app")
var errTargetNotSite = errors.New("that device is not set up yet, so there is no cluster to join. Create the cluster on this device instead; the other device then shows up under Admin › Devices › Add, or finish its own setup and choose Join")

func (a *App) hSetupJoin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	var in struct {
		Address, User, Password, Totp, Code, FP string
		UPnP                                    *bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	if a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "this device is already set up")
		return
	}
	if err := a.checkSetupCode(r, in.Code); err != nil {
		a.mu.Unlock()
		fail(w, 403, err.Error())
		return
	}
	a.installNetLocked(in.UPnP)
	a.mu.Unlock()
	if err := a.joinSite(in.Address, strings.TrimSpace(in.User), in.Password, in.Totp, in.FP); err != nil {
		if errors.Is(err, errTotpNeeded) {
			writeJSON(w, 401, map[string]any{"error": err.Error(), "totp": true})
			return
		}
		if errors.Is(err, errTargetNotSite) {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "notSite": true})
			return
		}
		fail(w, 400, err.Error())
		return
	}
	// sign the person in here as well
	a.mu.Lock()
	u := a.userRec(in.User)
	a.mu.Unlock()
	if u != nil && u.checkPw(in.Password) {
		key := u.unlockKey(in.Password)
		a.mu.Lock()
		s := a.newSession(u, "web", "", key, r)
		a.mu.Unlock()
		setCookie(w, s)
	}
	go a.auditLog(&Ctx{Name: trimLower(in.User), IP: clientIP(r)}, "site.join", in.Address, true)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// hAdmit runs on a device already in the site: it checks the account and returns
// what the new device needs (users, devices, settings, the site key). The rest syncs.
func (a *App) hAdmit(w http.ResponseWriter, r *http.Request) {
	var in admitReq
	if !readJSON(w, r, &in) {
		return
	}
	ip := clientIP(r)
	a.mu.Lock()
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		a.mu.Unlock()
		fail(w, 429, "too many attempts; wait five minutes")
		return
	}
	if !a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "that device is not in a cluster yet")
		return
	}
	u := a.userRec(in.User)
	a.mu.Unlock()
	ok := u != nil && u.Status == "active" && u.checkPw(in.Password)
	if ok && u.TOTP != "" {
		if in.Totp == "" {
			writeJSON(w, 401, admitResp{Error: errTotpNeeded.Error(), Totp: true})
			return
		}
		ok = totpOK(u.TOTP, in.Totp)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !ok {
		f := a.fails[ip]
		if f == nil {
			f = &failRec{}
			a.fails[ip] = f
		}
		if f.n++; f.n >= a.settings().LockoutN {
			f.n, f.until = 0, time.Now().Add(5*time.Minute)
		}
		fail(w, 401, "wrong user name or password")
		return
	}
	if !u.Master && !canSome(u, "devices.pair") {
		fail(w, 403, "this account may not add devices; ask the master")
		return
	}
	id := strings.TrimSpace(in.NodeID)
	if id == "" || len(id) > 64 || in.Node.CertFP == "" {
		fail(w, 400, "bad request")
		return
	}
	if a.nodeRevoked(id) || a.nodeRecRevoked(&Record{Kind: "node", ID: id, Data: mustJSON(in.Node)}) {
		fail(w, 403, "this device was revoked by a Master Recovery; reinstall Action Tunnel on it to add it again")
		return
	}
	if cur := a.recGet("node", id); cur != nil {
		if n := decode[NodeRec](cur); n == nil || n.CertFP != in.Node.CertFP {
			fail(w, 409, "a different device with this identity is already in the cluster")
			return
		}
	} else {
		n := in.Node
		if n.Name == "" {
			n.Name = "New device"
		}
		if err := a.recPut("node", id, n, false, "", nil); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	recs := []*Record{}
	for _, rr := range a.db.Recs {
		if bundleKind(rr.Kind) {
			recs = append(recs, rr)
		}
	}
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip}, "node.admit", in.Node.Name, true)
	writeJSON(w, 200, admitResp{SiteID: a.node.SiteID, SiteName: a.node.SiteName, SiteRoot: a.node.SiteRoot, SiteKey: a.node.SiteKey,
		KeyGen: a.node.KeyGen, Recs: recs, From: a.node.NodeID})
}

// ---------- unattended first run (Synology install wizard, scripted installs) ----------

// firstRun reads firstrun.json (written by the Synology package wizard) and creates or
// joins a site without anyone opening a browser. The file is deleted afterwards.
func (a *App) firstRun() {
	p := filepath.Join(a.dir, "firstrun.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	os.Remove(p)
	var f struct{ Mode, Site, Name, User, Password, Address, Totp, UPnP string }
	if json.Unmarshal(b, &f) != nil {
		return
	}
	if f.UPnP == "true" || f.UPnP == "false" { // the install wizard's choice (0.8.8)
		on := f.UPnP == "true"
		a.mu.Lock()
		a.installNetLocked(&on)
		a.saveNode()
		a.mu.Unlock()
	}
	result := "ok"
	switch f.Mode {
	case "create":
		a.mu.Lock()
		_, _, err = a.createSiteLocked(f.User, f.Password, f.Site, f.Name, "")
		a.mu.Unlock()
	case "join":
		addr := f.Address
		for i := 0; addr == "" && i < 45; i++ { // wait for a site to be found on the network
			time.Sleep(2 * time.Second)
			a.mu.Lock()
			for _, s := range a.sitesSeen {
				for _, ad := range s.Nodes {
					addr = ad
				}
			}
			a.mu.Unlock()
		}
		if addr == "" {
			err = errors.New("no Action Tunnel cluster was found on the network; enter the address of a PC in the cluster")
		} else {
			err = a.joinSite(addr, f.User, f.Password, f.Totp, "")
		}
	}
	if err != nil {
		result = err.Error()
		logf("first-run setup failed: %v", err)
	} else {
		logf("first-run setup done (%s)", f.Mode)
	}
	os.WriteFile(filepath.Join(a.dir, "firstrun-result.txt"), []byte(result+"\n"), 0o600)
}
