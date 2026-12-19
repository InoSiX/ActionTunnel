package main

// 0.8.5: the local break-glass, and replacing a lost recovery card.
//
// The recovery card (recovery.go) is the only thing that can sign a recovery order. If the
// owner loses it, the master key alone must not be able to name a new one, because the
// master key may be on the stolen device. Instead:
//
//  1. On the Cluster Master's own host, an administrator runs `actiontunnel -recover-local`
//     (or, on a Synology NAS, opens the recovery page in the DSM window as a DSM
//     administrator). The command prints a single-use code that works for five
//     minutes, on that device only, from the home network. Someone away from home with a
//     stolen device cannot get one.
//  2. With it, the recovery page asks for a new card: a request (record rcard/<epoch>-<id>)
//     signed by that device's own certificate key. Only the Primary or Secondary Cluster
//     Master the master chose (Settings › Connection › The whole cluster, a master-signed
//     setting) may sign one, and never a laptop.
//  3. Every device then waits 72 hours, counted from when it first saw the request, and
//     every device shows it. Within that time the request is cancelled (record rcardx/<id>)
//     with the current card, or with a break-glass code on the Primary or Secondary
//     Cluster Master. After it, the new card is the cluster's recovery key, and the owner
//     runs a normal Master Recovery with it.
//
// The break-glass never signs a recovery order and never acts on the cluster at once: it
// can only start this delayed, visible, cancellable replacement.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// cardSigV2Version is the first version that verifies V=2 (hashed) card replacement records.
const cardSigV2Version = "0.9.0"

const cardWait = 72 * time.Hour

// cardWaitTest shortens the wait in tests.
var cardWaitTest time.Duration

func cardWaitNow() time.Duration {
	if cardWaitTest > 0 {
		return cardWaitTest
	}
	return cardWait
}

type CardReq struct {
	V         int    `json:"v"`
	Site      string `json:"site"`
	Epoch     int    `json:"epoch"`
	Prev      string `json:"prev"` // the chain link it replaces (recovery.go)
	NewPub    string `json:"newPub"`
	Node      string `json:"node"`
	NodeName  string `json:"nodeName"`
	Time      int64  `json:"time"`
	Effective int64  `json:"effective"`
}

type CardCancel struct {
	V        int    `json:"v"`
	Site     string `json:"site"`
	ID       string `json:"id"`
	By       string `json:"by"` // card, node
	Node     string `json:"node,omitempty"`
	NodeName string `json:"nodeName,omitempty"`
	Time     int64  `json:"time"`
}

type cardEnv struct {
	Body string `json:"body"` // base64 of the JSON, exactly as signed
	Sig  string `json:"sig"`
}

const (
	cardReqDomain    = "at-card-request|"
	cardCancelDomain = "at-card-cancel|"
)

func openCardEnv(data []byte, v any) ([]byte, []byte, error) {
	var env cardEnv
	if json.Unmarshal(data, &env) != nil {
		return nil, nil, errors.New("bad record")
	}
	raw, err1 := base64.StdEncoding.DecodeString(env.Body)
	sig, err2 := base64.StdEncoding.DecodeString(env.Sig)
	if err1 != nil || err2 != nil || json.Unmarshal(raw, v) != nil {
		return nil, nil, errors.New("bad record")
	}
	return raw, sig, nil
}

// masterHostsLocked: the Primary and Secondary Cluster Master as the master chose them (the
// relay order in the site settings, which only the master signs). Caller holds a.mu.
func (a *App) masterHostsLocked() []string {
	out := []string{}
	for _, id := range a.settings().RelayOrder {
		if len(out) == 2 {
			break
		}
		if a.recGet("node", id) != nil && !contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// breakGlassWhyLocked: why the device cannot sign card requests or cancellations ("" when
// it can). Caller holds a.mu.
func (a *App) breakGlassWhyLocked(id string) string {
	rr := a.recGet("node", id)
	n := decode[NodeRec](rr)
	if n == nil {
		return "this device is not in the cluster"
	}
	if a.nodeRevoked(id) || a.nodeRecRevoked(rr) {
		return "this device was revoked by a Master Recovery"
	}
	if n.Laptop || (id == a.node.NodeID && a.node.Laptop) {
		return "a laptop cannot replace the recovery card, because laptops are the devices most often stolen; use the Cluster Master at home (your NAS or home PC)"
	}
	if !contains(a.masterHostsLocked(), id) {
		return "only the Primary or Secondary Cluster Master chosen in Settings › Cluster › Cluster Masters can replace the recovery card"
	}
	return ""
}

// hasLegacyCardNodeLocked reports whether any non-deleted node in the cluster reports
// a version older than cardSigV2Version. Caller holds a.mu.
func (a *App) hasLegacyCardNodeLocked() bool {
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil || newerVersion(cardSigV2Version, n.Version) {
			return true
		}
	}
	return false
}

// nodeSigOK: sig is the device's own certificate signature of d. When hashed is true (V=2),
// ECDSA and RSA keys verify over sha256(d) while Ed25519 verifies over d directly.
// Caller holds a.mu.
func (a *App) nodeSigOK(id string, d, sig []byte, hashed bool) bool {
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		return false
	}
	s := base64.StdEncoding.EncodeToString(sig)
	check := verifyNodeSig
	if hashed {
		check = verifyNodeSigMsg
	}
	return (n.PubKey != "" && check(n.PubKey, s, d)) || (n.NextPub != "" && check(n.NextPub, s, d))
}

// validCardRec: the rules for rcard and rcardx records. Caller holds a.mu.
func (a *App) validCardRec(r, prev *Record) error {
	if r.Del {
		return errors.New("card replacement records are never removed")
	}
	if prev != nil && !prev.Del {
		if string(prev.Data) == string(r.Data) {
			return nil
		}
		return errors.New("card replacement records never change")
	}
	switch r.Kind {
	case "rcard":
		var q CardReq
		raw, sig, err := openCardEnv(r.Data, &q)
		if err != nil {
			return err
		}
		if (q.V != 1 && q.V != 2) || q.Site != a.node.SiteID || !strings.HasPrefix(r.ID, orderID(q.Epoch)+"-") || len(r.ID) != 6+1+16 {
			return errors.New("bad card request")
		}
		if q.Epoch < a.node.Epoch {
			return nil // from before the last recovery: kept, but it has no effect
		}
		if q.Epoch > a.node.Epoch {
			return errors.New("written after a Master Recovery this device has not applied yet")
		}
		if np, err := base64.StdEncoding.DecodeString(q.NewPub); err != nil || len(np) != ed25519.PublicKeySize {
			return errors.New("the request names no new card")
		}
		if q.Effective < q.Time+int64(cardWaitNow()/time.Second) || q.Time > time.Now().Add(10*time.Minute).Unix() {
			return errors.New("the request does not wait long enough")
		}
		if why := a.breakGlassWhyLocked(q.Node); why != "" {
			return errors.New(why)
		}
		if q.V == 1 && !a.hasLegacyCardNodeLocked() {
			return errors.New("legacy v1 card request is no longer accepted")
		}
		if !a.nodeSigOK(q.Node, append([]byte(cardReqDomain), raw...), sig, q.V == 2) {
			return errors.New("the request is not signed by " + q.NodeName)
		}
		if q.V == 1 {
			logf("card replacement: accepted legacy v1 request %s signed by %s", r.ID, q.NodeName)
		}
		return nil
	case "rcardx":
		var x CardCancel
		raw, sig, err := openCardEnv(r.Data, &x)
		if err != nil {
			return err
		}
		if (x.V != 1 && x.V != 2) || x.Site != a.node.SiteID || x.ID != r.ID {
			return errors.New("bad cancellation")
		}
		q, qr := a.cardReqLocked(r.ID)
		if q == nil {
			return errors.New("the request it cancels has not arrived yet")
		}
		if q.Epoch < a.node.Epoch {
			return nil
		}
		if time.Now().Unix() >= a.cardEffectiveLocked(r.ID, q) {
			return errors.New("too late: the new card is already in force")
		}
		if x.V == 1 && !a.hasLegacyCardNodeLocked() {
			return errors.New("legacy v1 card cancellation is no longer accepted")
		}
		d := append([]byte(cardCancelDomain), raw...)
		switch x.By {
		case "card":
			pub := a.recov().pubAt[q.Prev]
			if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, d, sig) {
				return errors.New("the cancellation is not signed by the current recovery card")
			}
			if x.V == 1 {
				logf("card replacement: accepted legacy v1 cancellation %s signed by card", r.ID)
			}
		case "node":
			if why := a.breakGlassWhyLocked(x.Node); why != "" {
				return errors.New(why)
			}
			if !a.nodeSigOK(x.Node, d, sig, x.V == 2) {
				return errors.New("the cancellation is not signed by " + x.NodeName)
			}
			if x.V == 1 {
				logf("card replacement: accepted legacy v1 cancellation %s signed by %s", r.ID, x.NodeName)
			}
		default:
			return errors.New("bad cancellation")
		}
		_ = qr
		return nil
	}
	return errors.New("unknown record kind")
}

// cardReqLocked reads a card request record (it was checked when it was stored). Caller holds a.mu.
func (a *App) cardReqLocked(id string) (*CardReq, *Record) {
	r := a.recGet("rcard", id)
	if r == nil {
		return nil, nil
	}
	var q CardReq
	if _, _, err := openCardEnv(r.Data, &q); err != nil {
		return nil, nil
	}
	return &q, r
}

// cardEffectiveLocked: when the request takes effect on this device: the time it names, but
// never sooner than the full wait after this device first saw it. Caller holds a.mu.
func (a *App) cardEffectiveLocked(id string, q *CardReq) int64 {
	eff := q.Effective
	if seen, ok := a.node.CardSeen[id]; ok {
		if s := seen + int64(cardWaitNow()/time.Second); s > eff {
			eff = s
		}
	} else {
		// in the database but not noted (copied in with a backup, say): the wait starts now
		now := time.Now()
		if a.recGet("rcard", id) != nil {
			if a.node.CardSeen == nil {
				a.node.CardSeen = map[string]int64{}
			}
			a.node.CardSeen[id] = now.Unix()
			a.saveNode()
		}
		if s := now.Add(cardWaitNow()).Unix(); s > eff {
			eff = s
		}
	}
	return eff
}

// noteRecStored runs after any record is stored. Caller holds a.mu.
func (a *App) noteRecStored(r *Record) {
	if r.Kind == "settings" && r.ID == "frontdoor" {
		fdWakeUp() // the front door follows a change at once, also one made on another device
	}
	if r.Kind != "rcard" && r.Kind != "rcardx" {
		return
	}
	a.cardGen++
	if r.Kind == "rcard" && !r.Del {
		if a.node.CardSeen == nil {
			a.node.CardSeen = map[string]int64{}
		}
		if _, ok := a.node.CardSeen[r.ID]; !ok {
			a.node.CardSeen[r.ID] = time.Now().Unix()
			a.saveNode()
		}
	}
}

// cardState fills in the card replacements of the current epoch: matured ones replace the
// recovery key, pending ones are listed. Called by recov. Caller holds a.mu.
func (a *App) cardState(st *recovState) {
	st.pubAt = map[string]ed25519.PublicKey{st.link: st.Pub}
	st.Pending, st.nextMature, st.Replaced = nil, 0, nil
	if st.Pub == nil {
		return
	}
	type item struct {
		id  string
		q   *CardReq
		r   *Record
		eff int64
	}
	var items []item
	cancelled := map[string]bool{}
	for _, r := range a.db.Recs {
		if r.Del {
			continue
		}
		switch r.Kind {
		case "rcardx":
			cancelled[r.ID] = true
		case "rcard":
			if !strings.HasPrefix(r.ID, orderID(st.Epoch)+"-") {
				continue
			}
			var q CardReq
			if _, _, err := openCardEnv(r.Data, &q); err != nil || q.Epoch != st.Epoch {
				continue
			}
			items = append(items, item{id: r.ID, q: &q, r: r, eff: a.cardEffectiveLocked(r.ID, &q)})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].eff != items[j].eff {
			return items[i].eff < items[j].eff
		}
		return items[i].id < items[j].id
	})
	now := time.Now().Unix()
	for _, it := range items {
		if cancelled[it.id] || it.q.Prev != st.link {
			continue
		}
		if now < it.eff {
			st.Pending = append(st.Pending, cardPending{ID: it.id, Node: it.q.NodeName, Time: it.q.Time, Effective: it.eff})
			if st.nextMature == 0 || it.eff < st.nextMature {
				st.nextMature = it.eff
			}
			continue
		}
		pk, _ := base64.StdEncoding.DecodeString(it.q.NewPub)
		st.Pub, st.link = pk, linkHash(it.r.Data)
		st.pubAt[st.link] = pk
		st.Replaced = &cardPending{ID: it.id, Node: it.q.NodeName, Time: it.q.Time, Effective: it.eff}
	}
}

type chainKey struct {
	link string
	pub  ed25519.PublicKey
}

// cardChain: the recovery keys an order after the epoch may be signed with: the one in force
// at the epoch's start, then each replacement that followed it and was not cancelled. Each
// was checked to be due when the order that uses it arrived (validRecoveryRec). Caller holds a.mu.
func (a *App) cardChain(st *recovState, epoch int) []chainKey {
	out := []chainKey{{st.link, st.Pub}}
	next := map[string]*Record{} // the request that follows each link
	cancelled := map[string]bool{}
	for _, r := range a.db.Recs {
		if r.Kind == "rcardx" && !r.Del {
			cancelled[r.ID] = true
		}
	}
	for _, r := range a.db.Recs {
		if r.Del || cancelled[r.ID] {
			continue
		}
		if r.Kind == "rcard" && strings.HasPrefix(r.ID, orderID(epoch)+"-") {
			var q CardReq
			if _, _, err := openCardEnv(r.Data, &q); err == nil && q.Epoch == epoch {
				if p := next[q.Prev]; p == nil || r.ID < p.ID {
					next[q.Prev] = r
				}
			}
		}
	}
	link := st.link
	for i := 0; i < 16; i++ {
		r := next[link]
		if r == nil {
			break
		}
		var q CardReq
		openCardEnv(r.Data, &q)
		pk, _ := base64.StdEncoding.DecodeString(q.NewPub)
		link = linkHash(r.Data)
		out = append(out, chainKey{link, pk})
	}
	return out
}

type cardPending struct {
	ID        string `json:"id"`
	Node      string `json:"node"`
	Time      int64  `json:"time"`
	Effective int64  `json:"effective"`
}

// cardPendingLocked: requests for a new card that are waiting. Caller holds a.mu.
func (a *App) cardPendingLocked() []cardPending {
	if !a.inSite() {
		return nil
	}
	return a.recov().Pending
}

// ---------- the break-glass code ----------

const breakGlassFile = "recover-local.txt"

var breakGlassMu sync.Mutex

// runRecoverLocal is `actiontunnel -recover-local`: a code for the recovery page of this
// device, valid for five minutes and once. Writing it takes administrator rights (the data
// folder is the service's own).
func runRecoverLocal(dataDir string) {
	if _, err := os.Stat(filepath.Join(dataDir, "node.dat")); err != nil {
		showMessage("Action Tunnel", "This device is not set up (no "+filepath.Join(dataDir, "node.dat")+"). Run this on the Cluster Master, as administrator (sudo on Linux and Synology).")
		os.Exit(1)
	}
	code, err := newBreakGlassCode(dataDir)
	if err != nil {
		showMessage("Action Tunnel", "Cannot write the code: "+err.Error()+"\n\nRun this as administrator (sudo on Linux and Synology).")
		os.Exit(1)
	}
	showMessage("Action Tunnel", "Local recovery code: "+code+
		"\n\nIt works once, for five minutes, on this device only. Open this device's address followed by /#/recover from your home network (or on this device), choose \"Lost the recovery card too?\", and enter the code."+
		"\n\nIt can ask for a new recovery card, which replaces the old one after 72 hours unless it is cancelled. It cannot change anything else.")
}

// newBreakGlassCode writes the hash of a new code (80 random bits) and its expiry.
func newBreakGlassCode(dataDir string) (string, error) {
	const al = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 16)
	rand.Read(b)
	var code strings.Builder
	for i, x := range b {
		if i > 0 && i%4 == 0 {
			code.WriteByte('-')
		}
		code.WriteByte(al[int(x)%len(al)])
	}
	h := sha256.Sum256([]byte(normBreakGlass(code.String())))
	line := hex.EncodeToString(h[:]) + " " + strconv.FormatInt(time.Now().Add(5*time.Minute).Unix(), 10) + "\n"
	breakGlassMu.Lock()
	err := os.WriteFile(filepath.Join(dataDir, breakGlassFile), []byte(line), 0o600)
	breakGlassMu.Unlock()
	if err != nil {
		return "", err
	}
	return code.String(), nil
}

func normBreakGlass(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
}

// breakGlassOK: the request may act as this device's own administrator: it comes from the
// Synology DSM window of a DSM administrator, or carries the code from -recover-local, from
// the home network. (This device's own screen alone is not enough: on a shared PC anyone
// signed in to Windows could use it.) consume uses the code up. Wrong codes count like
// wrong recovery keys.
func (a *App) breakGlassOK(r *http.Request, code string, consume bool) error {
	if dsmLocal(r) {
		return nil
	}
	if !lanCaller(r) {
		return errors.New("the local recovery works only from the home network or on the Cluster Master itself")
	}
	ip := clientIP(r)
	a.mu.Lock()
	f := a.fails[ip]
	if f != nil && time.Now().Before(f.until) {
		a.mu.Unlock()
		return errors.New("too many attempts; wait ten minutes")
	}
	a.mu.Unlock()
	breakGlassMu.Lock()
	p := filepath.Join(a.dir, breakGlassFile)
	b, err := os.ReadFile(p)
	hash, exp, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	t, _ := strconv.ParseInt(exp, 10, 64)
	if err != nil || hash == "" {
		breakGlassMu.Unlock()
		return errors.New("no local recovery code is waiting: run  actiontunnel -recover-local  on this device as administrator")
	}
	if time.Now().Unix() > t {
		os.Remove(p)
		breakGlassMu.Unlock()
		return errors.New("the local recovery code expired: run  actiontunnel -recover-local  again")
	}
	h := sha256.Sum256([]byte(normBreakGlass(code)))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(hash)) != 1 {
		a.mu.Lock()
		if a.fails == nil {
			a.fails = map[string]*failRec{}
		}
		f = a.fails[ip]
		if f == nil {
			f = &failRec{}
			a.fails[ip] = f
		}
		if f.n++; f.n >= 5 {
			f.n, f.until = 0, time.Now().Add(10*time.Minute)
			os.Remove(p)
		}
		a.mu.Unlock()
		breakGlassMu.Unlock()
		time.Sleep(700 * time.Millisecond)
		return errors.New("that is not the local recovery code")
	}
	if consume {
		os.Remove(p)
	}
	breakGlassMu.Unlock()
	return nil
}

// ---------- API ----------

func (a *App) routesCard(m *http.ServeMux) {
	m.HandleFunc("POST /api/recovery/local", a.hRecLocalInfo)
	m.HandleFunc("POST /api/recovery/local/check", a.hRecLocalCheck)
	m.HandleFunc("POST /api/recovery/local/request", a.hRecLocalRequest)
	m.HandleFunc("POST /api/recovery/cancel", a.hRecCancel)
}

func (a *App) recOpenGate(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return false
	}
	a.mu.Lock()
	ok, set := a.inSite(), a.inSite() && a.recov().Pub != nil
	a.mu.Unlock()
	if !ok {
		fail(w, 409, "this device is not set up yet")
		return false
	}
	if !set {
		fail(w, 409, "this cluster has no recovery key")
		return false
	}
	return true
}

// POST /api/recovery/local: can this device replace a lost card, and what is waiting.
func (a *App) hRecLocalInfo(w http.ResponseWriter, r *http.Request) {
	if !a.recOpenGate(w, r) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	hosts := []string{}
	for _, id := range a.masterHostsLocked() {
		if n := decode[NodeRec](a.recGet("node", id)); n != nil {
			hosts = append(hosts, n.Name)
		}
	}
	writeJSON(w, 200, map[string]any{"why": a.breakGlassWhyLocked(a.node.NodeID), "local": dsmLocal(r), "lan": lanCaller(r), "name": a.node.Name,
		"hosts": hosts, "waitHours": int(cardWaitNow() / time.Hour), "pending": a.recov().Pending})
}

// POST /api/recovery/local/check {code}: the code is right; a new card to write down.
func (a *App) hRecLocalCheck(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !readJSON(w, r, &in) || !a.recOpenGate(w, r) {
		return
	}
	a.mu.Lock()
	why := a.breakGlassWhyLocked(a.node.NodeID)
	a.mu.Unlock()
	if why != "" {
		fail(w, 403, why)
		return
	}
	if err := a.breakGlassOK(r, in.Code, false); err != nil {
		fail(w, 401, err.Error())
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "next": a.phraseOut(newRecoveryPhrase()), "waitHours": int(cardWaitNow() / time.Hour)})
}

// POST /api/recovery/local/request {code, newPhrase}: ask for the new card.
func (a *App) hRecLocalRequest(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, NewPhrase string }
	if !readJSON(w, r, &in) || !a.recOpenGate(w, r) {
		return
	}
	next, err := parseRecoveryPhrase(in.NewPhrase)
	if err != nil {
		fail(w, 400, "the new recovery key: "+err.Error())
		return
	}
	a.mu.Lock()
	why, site := a.breakGlassWhyLocked(a.node.NodeID), a.node.SiteID
	a.mu.Unlock()
	if why != "" {
		fail(w, 403, why)
		return
	}
	if err := a.breakGlassOK(r, in.Code, true); err != nil {
		fail(w, 401, err.Error())
		return
	}
	nk := recoveryKey(site, next)
	pub := b64(nk.Public().(ed25519.PublicKey))
	wipe(nk)
	a.mu.Lock()
	st := a.recov()
	if st.Epoch != a.node.Epoch {
		a.mu.Unlock()
		fail(w, 409, "this device is still applying an earlier recovery; try again in a minute")
		return
	}
	now := time.Now()
	v := 2
	if a.hasLegacyCardNodeLocked() {
		v = 1
	}
	q := CardReq{V: v, Site: site, Epoch: a.node.Epoch, Prev: st.link, NewPub: pub, Node: a.node.NodeID, NodeName: a.node.Name,
		Time: now.Unix(), Effective: now.Add(cardWaitNow()).Unix()}
	raw, _ := json.Marshal(q)
	d := append([]byte(cardReqDomain), raw...)
	id := orderID(a.node.Epoch) + "-" + randHex(8)
	var sig []byte
	if v == 2 {
		sig, _ = base64.StdEncoding.DecodeString(a.nodeSignMsg(d))
	} else {
		logf("card replacement: signing request %s with legacy v1 form (older peer in cluster)", id)
		sig, _ = base64.StdEncoding.DecodeString(a.nodeSign(d))
	}
	err = a.recPut("rcard", id, cardEnv{Body: b64(raw), Sig: b64(sig)}, false, "", nil)
	name := a.node.Name
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	when := time.Unix(q.Effective, 0)
	go a.auditLog(&Ctx{IP: clientIP(r)}, "recovery.newcard", id, true)
	go a.raise("recovery_card_request", "", "New recovery card requested", fmt.Sprintf("A new recovery card was requested on %s with a local recovery code. It replaces the current card on %s unless it is cancelled. If this was not you: cancel it on the recovery page with the current card (or with a local recovery code on the Cluster Master), and lock the cluster down.",
		name, when.Format("Mon 2 Jan 15:04 MST")), "critical")
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "effective": q.Effective,
		"message": fmt.Sprintf("Requested. The new card replaces the old one on every device %d hours after it first hears of it (here: %s). Then run a Master Recovery with the new card.", int(cardWaitNow()/time.Hour), when.Format("Mon 2 Jan 15:04"))})
}

// POST /api/recovery/cancel {id, phrase | code}: stop a request for a new card.
func (a *App) hRecCancel(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Phrase, Code string }
	if !readJSON(w, r, &in) || !a.recOpenGate(w, r) {
		return
	}
	a.mu.Lock()
	q, _ := a.cardReqLocked(in.ID)
	site := a.node.SiteID
	v := 2
	if a.hasLegacyCardNodeLocked() {
		v = 1
	}
	a.mu.Unlock()
	if q == nil {
		fail(w, 404, "no such request")
		return
	}
	x := CardCancel{V: v, Site: site, ID: in.ID, Time: time.Now().Unix()}
	var sig []byte
	if strings.TrimSpace(in.Phrase) != "" {
		ip, ok := a.recGate(w, r)
		if !ok {
			return
		}
		k, ok := a.recOpen(w, ip, in.Phrase)
		if !ok {
			return
		}
		x.By = "card"
		raw, _ := json.Marshal(x)
		sig = ed25519.Sign(k, append([]byte(cardCancelDomain), raw...))
		wipe(k)
	} else {
		a.mu.Lock()
		why := a.breakGlassWhyLocked(a.node.NodeID)
		a.mu.Unlock()
		if why != "" {
			fail(w, 403, why)
			return
		}
		if err := a.breakGlassOK(r, in.Code, true); err != nil {
			fail(w, 401, err.Error())
			return
		}
		a.mu.Lock()
		x.By, x.Node, x.NodeName = "node", a.node.NodeID, a.node.Name
		a.mu.Unlock()
	}
	raw, _ := json.Marshal(x)
	a.mu.Lock()
	if x.By == "node" {
		v = 2
		if a.hasLegacyCardNodeLocked() {
			v = 1
		}
		x.V = v
		raw, _ = json.Marshal(x)
		d := append([]byte(cardCancelDomain), raw...)
		if v == 2 {
			sig, _ = base64.StdEncoding.DecodeString(a.nodeSignMsg(d))
		} else {
			logf("card replacement: signing cancellation %s with legacy v1 form (older peer in cluster)", in.ID)
			sig, _ = base64.StdEncoding.DecodeString(a.nodeSign(d))
		}
	} else if x.V == 1 {
		logf("card replacement: signing cancellation %s with legacy v1 form (older peer in cluster)", in.ID)
	}
	err := a.recPut("rcardx", in.ID, cardEnv{Body: b64(raw), Sig: b64(sig)}, false, "", nil)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(&Ctx{IP: clientIP(r)}, "recovery.newcard.cancel", in.ID, true)
	go a.raise("recovery_card_cancel", "", "Recovery card request cancelled", "The request for a new recovery card made on "+q.NodeName+" was cancelled. The current card stays in force.", "warning")
	writeJSON(w, 200, map[string]any{"ok": true})
}

// dsmLocal: the request comes through the Synology DSM window, and DSM confirms that the
// person is signed in to DSM as an administrator of this NAS.
func dsmLocal(r *http.Request) bool {
	return isLoopback(r) && r.Header.Get("X-AT-Forwarded") != "" && theApp != nil && theApp.dsmAdmin(r)
}
