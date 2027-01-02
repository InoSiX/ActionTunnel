package main

// Rejoin: a device that was removed from its cluster (by hand, or revoked by a Master
// Recovery) while it was off keeps its old copy of the cluster and never learns of it. It
// now notices that the other devices refuse it, says so, and can ask to be let back in with
// a new identity. Anyone who may pair devices approves the request from any device; the old
// identity stays removed.

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// refusedHeader: set by a device that does not accept the caller, so the caller can tell
// its user. Its value is "removed", "revoked" or "refused".
const refusedHeader = "X-AT-Refused"

const (
	strandAfter  = 90 * time.Second // refused this long, with no device accepting, means stranded
	strandFresh  = 3 * time.Minute
	rejoinTTL    = 30 * time.Second // a request not repeated this long is dropped
	rejoinPoll   = 3 * time.Second
	rejoinWait   = 15 * time.Minute
	rejoinMax    = 8
	rejoinPerIP  = 3
	clockSkewMax = 4 * time.Minute
)

// formerSite is what a removed device remembers of its cluster, to ask to come back.
type formerSite struct {
	SiteID   string   `json:"siteId"`
	SiteName string   `json:"siteName"`
	OldID    string   `json:"oldId"`
	Addrs    []string `json:"addrs"`
	// how this device came to leave: "revoked" or "removed", when and by whom
	Why string `json:"why,omitempty"`
	At  int64  `json:"at,omitempty"`
	By  string `json:"by,omitempty"`
	// the certificates of the cluster's devices: only an answer from one of them is taken
	// (a Master Recovery changes the cluster's signing root, but not these)
	Pins []string `json:"pins"`
}

// strandState (this device's own view): which devices refuse it, and since when.
type strandState struct {
	sync.Mutex
	since, last time.Time
	refused     map[string]time.Time
	whyBy       map[string]string
	okAt        time.Time // the last time a device accepted this one
	sticky      bool      // refused long enough: stays until a device accepts
	why         string
	clock       bool // the refusals are explained by a wrong clock
}

func (s *strandState) refuse(id, why string, clockWrong bool) {
	s.Lock()
	defer s.Unlock()
	now := time.Now()
	if s.since.IsZero() || !s.sticky && now.Sub(s.last) > strandFresh {
		s.since = now
	}
	if s.refused == nil {
		s.refused = map[string]time.Time{}
	}
	s.last, s.refused[id], s.clock = now, now, clockWrong
	if s.whyBy == nil {
		s.whyBy = map[string]string{}
	}
	s.whyBy[id] = why
	if now.Sub(s.since) >= strandAfter {
		s.sticky = true
	}
	if why == "removed" || why == "revoked" || s.why == "" {
		s.why = why
	}
}

func (s *strandState) accept(id string) {
	s.Lock()
	defer s.Unlock()
	delete(s.refused, id)
	s.since, s.why, s.clock, s.sticky, s.okAt = time.Time{}, "", false, false, time.Now()
}

func (s *strandState) refusedBy(id string) bool {
	s.Lock()
	defer s.Unlock()
	t, ok := s.refused[id]
	return ok && time.Since(t) < strandFresh
}

// stranded: since when, why, and whether this device's clock is the likely reason.
func (s *strandState) stranded() (time.Time, string, bool, bool) {
	s.Lock()
	defer s.Unlock()
	if s.since.IsZero() || !s.sticky && (time.Since(s.since) < strandAfter || time.Since(s.last) > strandFresh) {
		return time.Time{}, "", false, false
	}
	return s.since, s.why, s.clock, true
}

func (s *strandState) reset() {
	s.Lock()
	defer s.Unlock()
	s.since, s.last, s.refused, s.why, s.clock = time.Time{}, time.Time{}, nil, "", false
	s.whyBy, s.sticky, s.okAt = nil, false, time.Time{}
}

// noteSyncAnswer reads a peer's answer to a sync: accepted, or refused.
func (a *App) noteSyncAnswer(id, path string, resp *http.Response) {
	if path != "/api/peer/sync" && path != "/api/peer/sync2" {
		return
	}
	why := resp.Header.Get(refusedHeader)
	if why == "" && resp.StatusCode == http.StatusUnauthorized {
		why = "refused" // a device not yet updated sends no header
	}
	switch {
	case why != "":
		skew := false
		if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
			skew = time.Since(t).Abs() > clockSkewMax
		}
		a.strand.refuse(id, why, skew)
		a.noteCutOff(false)
	case resp.StatusCode == http.StatusOK:
		a.strand.accept(id)
		a.noteCutOff(true)
	}
}

// refusalFor: what to tell a sender that is not accepted. Caller holds a.mu.
func (a *App) refusalFor(from string) string {
	if a.nodeRevoked(from) {
		return "revoked"
	}
	if t := a.db.Recs[rkey("node", from)]; t != nil && t.Del {
		return "removed"
	}
	return "refused"
}

// reachListLocked: every address the other devices of the cluster are known by.
func (a *App) reachListLocked() []string {
	seen, out := map[string]bool{}, []string{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil || rr.ID == a.node.NodeID || n.Port <= 0 {
			continue
		}
		add(a.addrs[rr.ID])
		for _, x := range bestNetsFirst(n.Nets, localNets(), a.clusterRoutesLocked()) {
			add(net.JoinHostPort(x.IP, strconv.Itoa(n.Port)))
		}
		if d := a.ddnsForLocked(n); d != "" {
			add(net.JoinHostPort(d, strconv.Itoa(n.outsidePort())))
		} else if n.PublicIP != "" {
			add(net.JoinHostPort(n.PublicIP, strconv.Itoa(n.outsidePort())))
		}
	}
	return out
}

// formerLocked: what is known of the cluster now.
func (a *App) formerLocked() formerSite {
	f := formerSite{SiteID: a.node.SiteID, SiteName: a.node.SiteName, OldID: a.node.NodeID, Addrs: a.reachListLocked()}
	for _, rr := range a.recList("node") {
		if n := decode[NodeRec](rr); n != nil && rr.ID != a.node.NodeID {
			for _, fp := range []string{n.CertFP, n.NextFP} {
				if fp != "" {
					f.Pins = append(f.Pins, strings.ToLower(fp))
				}
			}
		}
	}
	return f
}

// rememberFormerLocked is called before this device leaves because it was removed.
func (a *App) rememberFormerLocked(why, by string, at int64) {
	f := a.formerLocked()
	f.Why, f.By, f.At = why, by, at
	a.node.Former = &f
}

// ---------- the asking device ----------

type rejoinAsk struct {
	SiteID string  `json:"siteId"`
	OldID  string  `json:"oldId"`
	NodeID string  `json:"nodeId"`
	Node   NodeRec `json:"node"`
	Pub    []byte  `json:"pub"` // X25519: the answer is sealed to it
}

type rejoinReply struct {
	State  string `json:"state"` // waiting, denied, approved
	By     string `json:"by,omitempty"`
	Pub    []byte `json:"pub,omitempty"`
	Sealed []byte `json:"sealed,omitempty"`
	Error  string `json:"error,omitempty"`
}

type rejoinRun struct {
	sync.Mutex
	state, code, msg string // state: "", waiting, joining, denied, failed
	stop             chan struct{}
	until            time.Time // when an unanswered request gives up
	reached          bool      // a device of the cluster has the request
}

func (j *rejoinRun) view() map[string]any {
	j.Lock()
	defer j.Unlock()
	out := map[string]any{"state": j.state, "code": j.code, "message": j.msg, "reached": j.reached}
	if !j.until.IsZero() && j.state == "waiting" {
		out["until"] = j.until.Unix()
	}
	return out
}

func (j *rejoinRun) set(state, msg string) {
	j.Lock()
	j.state, j.msg = state, msg
	j.Unlock()
}

// rejoinCode: shown on both screens, so the person approving knows it is their request.
func rejoinCode(pub []byte, fp, id string) string {
	h := sha256.Sum256(append(append([]byte("at-rejoin|"), pub...), []byte("|"+fp+"|"+id)...))
	n := binary.BigEndian.Uint32(h[:4]) % 1000000
	return fmt.Sprintf("%03d %03d", n/1000, n%1000)
}

type newIdentity struct {
	id, fp, pub     string
	certPEM, keyPEM []byte
	cert            tls.Certificate
}

func (a *App) makeIdentity() (*newIdentity, error) {
	cp, kp, err := a.newCertPEM()
	if err != nil {
		return nil, err
	}
	c, err := tls.X509KeyPair(cp, kp)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return nil, err
	}
	k, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("unexpected key type")
	}
	pb, err := x509.MarshalPKIXPublicKey(k)
	if err != nil {
		return nil, err
	}
	c.Leaf = leaf
	fp := sha256.Sum256(c.Certificate[0])
	return &newIdentity{id: randHex(8), fp: fmt.Sprintf("%x", fp[:]), pub: base64.StdEncoding.EncodeToString(pb), certPEM: cp, keyPEM: kp, cert: c}, nil
}

// startRejoin begins (or restarts) asking the cluster to take this device back.
func (a *App) startRejoin() error {
	a.mu.Lock()
	var f formerSite
	switch {
	case a.inSite():
		f = a.formerLocked()
	case a.node.Former != nil:
		f = *a.node.Former
	default:
		a.mu.Unlock()
		return errors.New("this device has no earlier cluster to rejoin")
	}
	a.updateWakeMACs()
	self := NodeRec{Name: a.node.Name, Kind: a.node.Kind, OS: osName(), Arch: runtime.GOARCH, Version: version, Nets: localNets(), Port: a.node.Port,
		Caps: caps(a.node.Kind), Mode: a.node.Mode, Wake: "unknown", WakeMACs: a.node.WakeMACs}
	for _, x := range a.node.Folders {
		self.Folders = append(self.Folders, x.Name)
	}
	a.mu.Unlock()
	if len(f.Addrs) == 0 {
		return errors.New("no address of another device of the cluster is known here")
	}
	id, err := a.makeIdentity()
	if err != nil {
		return err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	self.CertFP, self.PubKey = id.fp, id.pub
	ask := rejoinAsk{SiteID: f.SiteID, OldID: f.OldID, NodeID: id.id, Node: self, Pub: eph.PublicKey().Bytes()}
	stop := make(chan struct{})
	a.rejoin.Lock()
	if a.rejoin.stop != nil {
		close(a.rejoin.stop)
	}
	a.rejoin.stop, a.rejoin.state, a.rejoin.msg = stop, "waiting", "Looking for the cluster…"
	a.rejoin.until, a.rejoin.reached = time.Now().Add(rejoinWait), false
	a.rejoin.code = rejoinCode(ask.Pub, id.fp, id.id)
	a.rejoin.Unlock()
	go a.rejoinLoop(f, ask, id, eph, stop)
	return nil
}

func (a *App) cancelRejoin() {
	a.rejoin.Lock()
	defer a.rejoin.Unlock()
	if a.rejoin.stop != nil {
		close(a.rejoin.stop)
		a.rejoin.stop = nil
	}
	a.rejoin.state, a.rejoin.code, a.rejoin.msg = "", "", ""
}

// askOnce sends the request to one address. It only goes on when the certificate there is
// one of a device of the cluster this one remembers, so nothing else can answer "approved".
func askOnce(addr string, pins []string, body []byte) (*rejoinReply, error) {
	tc := &tls.Config{InsecureSkipVerify: true, ServerName: peerSNI, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) > 0 {
			h := sha256.Sum256(raw[0])
			if contains(pins, fmt.Sprintf("%x", h[:])) {
				return nil
			}
		}
		return errors.New("certificate does not match the cluster record")
	}}
	cl := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: tc, Proxy: nil, DisableKeepAlives: true}}
	resp, err := cl.Post("https://"+addr+"/api/site/rejoin", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out rejoinReply
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return nil, errors.New("a device there is not updated yet")
	}
	if resp.StatusCode != 200 {
		if out.Error == "" {
			out.Error = fmt.Sprintf("refused (%d)", resp.StatusCode)
		}
		return nil, errors.New(out.Error)
	}
	return &out, nil
}

func (a *App) rejoinLoop(f formerSite, ask rejoinAsk, id *newIdentity, eph *ecdh.PrivateKey, stop chan struct{}) {
	body, _ := json.Marshal(ask)
	end := time.After(rejoinWait)
	for {
		type res struct {
			addr string
			r    *rejoinReply
			err  error
		}
		ch := make(chan res, len(f.Addrs))
		for _, ad := range f.Addrs {
			go func() {
				r, err := askOnce(ad, f.Pins, body)
				ch <- res{ad, r, err}
			}()
		}
		reached, why := 0, ""
		for range f.Addrs {
			x := <-ch
			select {
			case <-stop:
				return
			default:
			}
			if x.err != nil {
				var ne net.Error
				if !errors.As(x.err, &ne) && why == "" {
					why = x.err.Error()
				}
				continue
			}
			reached++
			switch x.r.State {
			case "denied":
				a.rejoin.set("denied", "The request was turned down.")
				return
			case "approved":
				a.rejoin.set("joining", "Approved by "+x.r.By+". Joining…")
				if err := a.applyRejoin(f, x.addr, x.r, id, eph); err != nil {
					logf("rejoin failed: %v", err)
					a.rejoin.set("failed", err.Error())
				}
				return
			}
		}
		a.rejoin.Lock()
		a.rejoin.reached = reached > 0
		a.rejoin.Unlock()
		switch {
		case reached > 0:
			a.rejoin.set("waiting", "Waiting for approval.")
		case why != "":
			a.rejoin.set("waiting", why)
		default:
			a.rejoin.set("waiting", "No device of the cluster answers yet. Still trying.")
		}
		select {
		case <-stop:
			return
		case <-end:
			a.rejoin.set("failed", "Nobody approved the request in time. Try again.")
			return
		case <-time.After(rejoinPoll):
		}
	}
}

func rejoinKey(priv *ecdh.PrivateKey, pub []byte) ([]byte, error) {
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, err
	}
	s, err := priv.ECDH(p)
	if err != nil {
		return nil, err
	}
	k := sha256.Sum256(append([]byte("at-rejoin-key|"), s...))
	return k[:], nil
}

// applyRejoin takes the new identity and the cluster's data, then restarts the service.
// The device's own settings (name, shared folders, ports, names) stay as they are.
func (a *App) applyRejoin(f formerSite, addr string, r *rejoinReply, id *newIdentity, eph *ecdh.PrivateKey) error {
	key, err := rejoinKey(eph, r.Pub)
	if err != nil {
		return err
	}
	plain, err := unseal(key, r.Sealed)
	if err != nil {
		return errors.New("the answer could not be read")
	}
	var in admitResp
	if json.Unmarshal(plain, &in) != nil || len(in.SiteKey) != 32 || in.SiteID != f.SiteID {
		return errors.New("the answer is not from this device's cluster")
	}
	a.mu.Lock()
	// the old certificate goes first: a recovery that revoked it must not apply to this device
	for name, data := range map[string][]byte{"cert.pem": id.certPEM, "key.pem": id.keyPEM} {
		p := filepath.Join(a.dir, name)
		os.Rename(p, p+".old")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			a.mu.Unlock()
			return err
		}
	}
	a.cert, a.certFP = id.cert, id.fp
	a.node.NodeID, a.node.NextFP, a.node.NextPub = id.id, "", ""
	a.node.SiteID, a.node.SiteName, a.node.SiteRoot, a.node.SiteKey, a.node.KeyGen, a.node.Epoch = in.SiteID, in.SiteName, in.SiteRoot, in.SiteKey, in.KeyGen, 0
	a.node.PrevKeys, a.node.Former, a.node.VPN, a.node.CutOff, a.node.LastSync = nil, nil, VPNConf{}, nil, 0
	a.db = SiteDB{Recs: map[string]*Record{}}
	a.rc = nil
	a.addrs = map[string]string{in.From: addr}
	a.online = map[string]time.Time{}
	a.merge(in.Recs)
	a.endAllSessionsLocked("this device rejoined the cluster")
	a.finishSetupLocked()
	a.saveDB()
	a.saveNode()
	a.strand.reset()
	a.mu.Unlock()
	logf("rejoined cluster %s as a new device; restarting", in.SiteName)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		a.restartKeep()
	}()
	return nil
}

// ---------- the asking device's own page ----------

func (a *App) hRejoinStart(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if err := a.startRejoin(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "node.rejoin.ask", "", true)
	writeJSON(w, 200, a.rejoin.view())
}

func (a *App) hRejoinCancel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.cancelRejoin()
	okJSON(w)
}

// hSetupRejoin is the same for a device that already dropped its old copy and shows the
// setup screen: allowed on this device itself, or with the setup code.
func (a *App) hSetupRejoin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	var in struct {
		Code   string
		Cancel bool
		Status bool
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
	err := a.checkSetupCode(r, in.Code)
	a.mu.Unlock()
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	switch {
	case in.Cancel:
		a.cancelRejoin()
	case !in.Status:
		if err := a.startRejoin(); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, a.rejoin.view())
}

// ---------- the cluster's side ----------

type rejoinPending struct {
	ask         rejoinAsk
	ip, code    string
	first, seen time.Time
	state, by   string
	revoked     bool
	oldName     string
}

type rejoinList struct {
	sync.Mutex
	m       map[string]*rejoinPending // by the new node ID
	alerted map[string]time.Time      // by the old node ID
}

func (l *rejoinList) pruneLocked() {
	for k, p := range l.m {
		if time.Since(p.seen) > rejoinTTL {
			delete(l.m, k)
		}
	}
}

// hRejoinAsk (POST /api/site/rejoin, no sign-in): records the request, and once someone has
// approved it answers with what hAdmit would give, sealed to the request's key.
func (a *App) hRejoinAsk(w http.ResponseWriter, r *http.Request) {
	var in rejoinAsk
	if !readJSON(w, r, &in) {
		return
	}
	refuse := func(code int, msg string) { writeJSON(w, code, rejoinReply{Error: msg}) }
	ip := clientIP(r)
	if len(in.NodeID) != 16 || len(in.Pub) != 32 || len(in.Node.CertFP) != 64 || in.Node.PubKey == "" || len(in.Node.Name) > 80 {
		refuse(400, "bad request")
		return
	}
	a.mu.Lock()
	if !a.inSite() || in.SiteID != a.node.SiteID {
		a.mu.Unlock()
		refuse(404, "that device is not in this cluster")
		return
	}
	rec := &Record{Kind: "node", ID: in.NodeID, Data: mustJSON(in.Node)}
	old := a.db.Recs[rkey("node", in.OldID)]
	revoked := a.nodeRevoked(in.OldID)
	if !revoked && (old == nil || !old.Del) {
		a.mu.Unlock()
		refuse(409, "the cluster does not list this device as removed; it catches up by itself")
		return
	}
	if a.nodeRevoked(in.NodeID) || a.nodeRecRevoked(rec) {
		a.mu.Unlock()
		refuse(403, "this identity was revoked")
		return
	}
	existing := a.recGet("node", in.NodeID) != nil
	oldName := a.goneNamesLocked()[in.OldID]
	holder := a.relayHolder() == a.node.NodeID
	a.mu.Unlock()

	l := &a.rejoins
	l.Lock()
	if l.m == nil {
		l.m, l.alerted = map[string]*rejoinPending{}, map[string]time.Time{}
	}
	l.pruneLocked()
	p := l.m[in.NodeID]
	if p != nil && (!bytes.Equal(p.ask.Pub, in.Pub) || p.ask.Node.CertFP != in.Node.CertFP) {
		l.Unlock()
		refuse(409, "bad request")
		return
	}
	alert := false
	if p == nil {
		n := 0
		for _, x := range l.m {
			if x.ip == ip {
				n++
			}
		}
		if existing || len(l.m) >= rejoinMax || n >= rejoinPerIP {
			l.Unlock()
			refuse(429, "too many requests; try again in a minute")
			return
		}
		p = &rejoinPending{ask: in, ip: ip, code: rejoinCode(in.Pub, in.Node.CertFP, in.NodeID), first: time.Now(), state: "waiting", revoked: revoked, oldName: oldName}
		l.m[in.NodeID] = p
		if holder && time.Since(l.alerted[in.OldID]) > 10*time.Minute {
			l.alerted[in.OldID], alert = time.Now(), true
		}
	}
	p.seen = time.Now()
	state, by, code, name := p.state, p.by, p.code, p.ask.Node.Name
	l.Unlock()
	if alert {
		go a.raiseRejoin(name, code)
	}
	if state != "approved" {
		writeJSON(w, 200, rejoinReply{State: state})
		return
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		refuse(500, "cannot answer")
		return
	}
	key, err := rejoinKey(eph, in.Pub)
	if err != nil {
		refuse(400, "bad request")
		return
	}
	a.mu.Lock()
	recs := []*Record{}
	for _, rr := range a.db.Recs {
		if bundleKind(rr.Kind) {
			recs = append(recs, rr)
		}
	}
	plain, _ := json.Marshal(admitResp{SiteID: a.node.SiteID, SiteName: a.node.SiteName, SiteRoot: a.node.SiteRoot, SiteKey: a.node.SiteKey,
		KeyGen: a.node.KeyGen, Recs: recs, From: a.node.NodeID})
	a.mu.Unlock()
	writeJSON(w, 200, rejoinReply{State: "approved", By: by, Pub: eph.PublicKey().Bytes(), Sealed: seal(key, plain)})
}

func (a *App) raiseRejoin(name, code string) {
	a.mu.Lock()
	users := []string{}
	for _, r := range a.recList("user") {
		if u := decode[UserRec](r); u != nil && u.Status == "active" && (u.Master || canSome(u, "devices.pair")) {
			users = append(users, r.ID)
		}
	}
	a.mu.Unlock()
	a.raiseFor(users, "rejoin_request", "", name+" asks to rejoin",
		"A removed device asks to be let back in. Code "+code+". Approve it only if that code is on its screen.", "warning")
}

// rejoinViewLocked: the requests waiting for an answer, for those who may give one.
func (a *App) rejoinViewLocked() []map[string]any {
	l := &a.rejoins
	l.Lock()
	defer l.Unlock()
	l.pruneLocked()
	out := []map[string]any{}
	for id, p := range l.m {
		if p.state != "waiting" || a.recGet("node", id) != nil {
			continue
		}
		out = append(out, map[string]any{"id": id, "name": p.ask.Node.Name, "os": p.ask.Node.OS, "code": p.code, "ip": p.ip,
			"revoked": p.revoked, "oldName": p.oldName, "version": p.ask.Node.Version, "since": p.first.Unix()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["since"].(int64) < out[j]["since"].(int64) })
	return out
}

// hRejoinDecide: POST /api/rejoin/approve and /api/rejoin/deny {id, code}.
func (a *App) hRejoinDecide(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	approve := strings.HasSuffix(r.URL.Path, "/approve")
	l := &a.rejoins
	a.mu.Lock()
	defer a.mu.Unlock()
	l.Lock()
	defer l.Unlock()
	l.pruneLocked()
	p := l.m[in.ID]
	if p == nil || p.state != "waiting" || p.code != in.Code {
		fail(w, 404, "that request is no longer waiting; press Rejoin on the device again")
		return
	}
	if approve {
		delete(a.knocks, p.ask.OldID) // it is coming back
	}
	name := p.ask.Node.Name
	if name == "" {
		name = "New device"
	}
	if !approve {
		p.state = "denied"
		go a.auditLog(c, "node.rejoin.deny", name, true)
		okJSON(w)
		return
	}
	n := p.ask.Node
	n.Name = name
	if err := a.recPut("node", in.ID, n, false, "", nil); err != nil {
		fail(w, 400, err.Error())
		return
	}
	p.state, p.by = "approved", c.Name
	go a.auditLog(c, "node.rejoin", name, true)
	go func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.removeStaleTwinsLocked(c, in.ID)
	}()
	okJSON(w)
}
