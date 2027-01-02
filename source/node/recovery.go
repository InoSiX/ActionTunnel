package main

// 0.8.4: Master Recovery. Replaces the 0.8.3 recovery email.
//
// The cluster has a recovery key: 12 words (BIP-39 English list, 128 random bits and a
// 4-bit checksum) printed on a recovery card. Argon2id(words, cluster ID) gives an Ed25519
// key pair. Devices keep only the public key (record rkey/root, signed by the master when
// it is turned on). The private key exists only in memory for the moment a recovery runs.
//
// A recovery is a signed order (record rorder/<epoch>), accepted only for the next epoch
// and only with a signature by the current recovery key, so an old order cannot be
// replayed and a newer one cannot be undone. Each order names the next recovery key
// (the card is used up), and:
//   - revokes devices (Cluster Nodes by ID, key and certificate; phones; VPN keys),
//   - gives the master account a new key (the old one may be on a stolen device), sealed
//     with the current master password or, if forgotten, a new one,
//   - lists every signed record that existed when it was made ("canon").
//
// Every device that receives the order moves to the new epoch: all sessions end (web,
// apps, MCP tokens), pairing codes and web interface links end, and records written in an
// older epoch are accepted only if the order lists them. A device that was asleep applies
// the order when it next syncs, before any other record in the same batch; anything it
// took from a stolen device in the meantime is set aside (quarantine.dat). Records carry
// their epoch in the signed payload, and records of a later epoch than the device's own
// are refused, so a stolen device cannot write ahead of the recovery either.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

//go:embed recovery_words.txt
var recWordsTxt string

var (
	recWords   []string
	recWordIdx = map[string]int{}
	recPrefix  = map[string]int{} // the first four letters name each word uniquely
)

func init() {
	recWords = strings.Fields(recWordsTxt)
	for i, w := range recWords {
		recWordIdx[w] = i
		if len(w) >= 4 {
			recPrefix[w[:4]] = i
		}
	}
}

const recPhraseWords = 12

// newRecoveryPhrase: 128 random bits and a 4-bit checksum, as 12 words.
func newRecoveryPhrase() string {
	ent := make([]byte, 16)
	if _, err := rand.Read(ent); err != nil {
		panic(err)
	}
	return phraseFromEntropy(ent)
}

func phraseFromEntropy(ent []byte) string {
	h := sha256.Sum256(ent)
	bits := append(append([]byte{}, ent...), h[0]) // 128 bits + the first 4 of the checksum
	out := make([]string, recPhraseWords)
	for i := range out {
		v := 0
		for b := 0; b < 11; b++ {
			pos := i*11 + b
			v = v<<1 | int(bits[pos/8]>>(7-pos%8)&1)
		}
		out[i] = recWords[v]
	}
	return strings.Join(out, " ")
}

// parseRecoveryPhrase accepts the words as typed (any case, spaces, commas, dashes or
// numbering between them, a word's first four letters) or the card's QR code, and returns
// the 12 words in their one exact form.
func parseRecoveryPhrase(s string) (string, error) {
	if strings.HasPrefix(s, "ATRK1|") { // the card's QR code: ATRK1|<cluster>|<words>
		if p := strings.SplitN(s, "|", 3); len(p) == 3 {
			s = p[2]
		}
	}
	toks := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r < 'a' || r > 'z' })
	if len(toks) != recPhraseWords {
		return "", fmt.Errorf("the recovery key has 12 words; %d were entered", len(toks))
	}
	idx := make([]int, len(toks))
	for i, t := range toks {
		v, ok := recWordIdx[t]
		if !ok && len(t) >= 4 {
			v, ok = recPrefix[t[:4]]
		}
		if !ok {
			return "", fmt.Errorf("word %d (%q) is not a recovery key word; check its spelling", i+1, t)
		}
		idx[i] = v
	}
	bits := make([]byte, 17)
	for i, v := range idx {
		for b := 0; b < 11; b++ {
			if v>>(10-b)&1 == 1 {
				pos := i*11 + b
				bits[pos/8] |= 1 << (7 - pos%8)
			}
		}
	}
	h := sha256.Sum256(bits[:16])
	if h[0]>>4 != bits[16]>>4 {
		return "", errors.New("these words do not form a recovery key: check that none is wrong and that they are in the card's order")
	}
	out := make([]string, len(idx))
	for i, v := range idx {
		out[i] = recWords[v]
	}
	return strings.Join(out, " "), nil
}

// recoveryKey derives the recovery key pair from the exact phrase. Argon2 makes each try
// slow; the 128 random bits make guessing hopeless even for someone holding a stolen
// device (the cluster ID is not secret).
func recoveryKey(siteID, phrase string) ed25519.PrivateKey {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()
	salt := sha256.Sum256([]byte("actiontunnel-recovery|" + siteID))
	seed := argon2.IDKey([]byte(phrase), salt[:16], 3, 64*1024, 2, 32)
	k := ed25519.NewKeyFromSeed(seed)
	wipe(seed)
	return k
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// ---------- records ----------

// recoveryKeyRec is rkey/root: the first recovery key, set once by the master.
type recoveryKeyRec struct {
	Pub     string `json:"pub"`
	Site    string `json:"site"`
	Created int64  `json:"created"`
}

type revNode struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Pub  string `json:"pub,omitempty"`
	FP   string `json:"fp,omitempty"`
}

// RecoveryOrder is signed by the recovery key of the epoch before it.
type RecoveryOrder struct {
	V              int       `json:"v"`
	Site           string    `json:"site"`
	Epoch          int       `json:"epoch"`
	Prev           string    `json:"prev"` // hash of the previous order, or of the first key
	RevokedNodes   []revNode `json:"revokedNodes,omitempty"`
	RevokedDevices []string  `json:"revokedDevices,omitempty"`
	RevokedVPN     []string  `json:"revokedVpn,omitempty"`
	Master         string    `json:"master"`
	NewRoot        string    `json:"newRoot"` // the master's new public key
	InternetOff    bool      `json:"internetOff,omitempty"`
	NewRecoveryPub string    `json:"newRecoveryPub"`
	Canon          []string  `json:"canon"`
	By             string    `json:"by"`
	ByName         string    `json:"byName,omitempty"`
	Time           int64     `json:"time"`
}

type orderEnv struct {
	Order string `json:"order"` // base64 of the order's JSON, exactly as signed
	Sig   string `json:"sig"`
}

func orderID(e int) string { return fmt.Sprintf("%06d", e) }

// canonID names one exact version of a signed record.
func canonID(r *Record) string {
	d := sha256.Sum256(r.Data)
	h := sha256.Sum256([]byte(r.Kind + "|" + r.ID + "|" + strconv.FormatInt(r.Ver, 10) + "|" + strconv.FormatBool(r.Del) + "|" +
		r.By + "|" + strconv.Itoa(r.Ep) + "|" + r.Sig + "|" + hex.EncodeToString(d[:])))
	return base64.RawURLEncoding.EncodeToString(h[:12])
}

func linkHash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ---------- the chain, as the database holds it ----------

type recovState struct {
	key       string            // cache key: the records it was read from
	Pub       ed25519.PublicKey // the recovery key in force now (nil: none set)
	Created   int64
	Epoch     int // orders 1..Epoch are present and valid
	Orders    []*RecoveryOrder
	link      string // what the next order's Prev must be
	revNodes  map[string]bool
	revDevs   map[string]bool
	revVPN    map[string]bool
	canons    []map[string]bool // per order, filled when first needed
	envelopes [][]byte
	// 0.8.5: card replacements of the current epoch (cardreplace.go)
	pubAt      map[string]ed25519.PublicKey // chain link -> the recovery key in force there
	Pending    []cardPending
	Replaced   *cardPending
	nextMature int64 // when the next pending replacement takes effect (the cache ends then)
}

// recov reads the recovery chain. It is cached and read again whenever the records it
// came from change. Caller holds a.mu.
func (a *App) recov() *recovState {
	var kb strings.Builder
	g := a.recGet("rkey", "root")
	if g != nil {
		kb.WriteString(strconv.FormatInt(g.Ver, 10))
	}
	for e := 1; ; e++ {
		r := a.recGet("rorder", orderID(e))
		if r == nil {
			break
		}
		kb.WriteString("|" + strconv.FormatInt(r.Ver, 10))
	}
	key := kb.String() + "|" + a.node.SiteID + "|c" + strconv.Itoa(a.cardGen)
	if a.rc != nil && a.rc.key == key && (a.rc.nextMature == 0 || time.Now().Unix() < a.rc.nextMature) {
		return a.rc
	}
	st := &recovState{key: key, revNodes: map[string]bool{}, revDevs: map[string]bool{}, revVPN: map[string]bool{}}
	if gk := decode[recoveryKeyRec](g); gk != nil {
		if pk, err := base64.StdEncoding.DecodeString(gk.Pub); err == nil && len(pk) == ed25519.PublicKeySize {
			st.Pub, st.Created, st.link = pk, gk.Created, linkHash(pk)
		}
	}
	for e := 1; st.Pub != nil; e++ {
		r := a.recGet("rorder", orderID(e))
		if r == nil {
			break
		}
		// 0.8.5: signed by the card in force at the end of the previous epoch, which may
		// be a replacement for a lost card (cardreplace.go)
		var o *RecoveryOrder
		err := errors.New("no recovery key")
		for _, c := range a.cardChain(st, e-1) {
			if o, err = openOrder(r.Data, c.pub, e, a.node.SiteID, c.link); err == nil {
				break
			}
		}
		if err != nil {
			logf("recovery order %d is not valid: %v", e, err)
			break
		}
		st.addOrder(o, r.Data)
	}
	a.cardState(st)
	a.rc = st
	return st
}

func (st *recovState) addOrder(o *RecoveryOrder, env []byte) {
	for _, n := range o.RevokedNodes {
		st.revNodes[n.ID] = true
		if n.Pub != "" {
			st.revNodes["pub:"+n.Pub] = true
		}
		if n.FP != "" {
			st.revNodes["fp:"+strings.ToLower(n.FP)] = true
		}
	}
	for _, d := range o.RevokedDevices {
		st.revDevs[d] = true
	}
	for _, v := range o.RevokedVPN {
		st.revVPN[v] = true
	}
	st.Pub, _ = base64.StdEncoding.DecodeString(o.NewRecoveryPub)
	st.link = linkHash(env)
	st.Epoch = o.Epoch
	st.Orders = append(st.Orders, o)
	st.envelopes = append(st.envelopes, env)
	st.canons = append(st.canons, nil)
}

// canon: the records order e listed (nil for epoch 0).
func (st *recovState) canon(e int) map[string]bool {
	if e < 1 || e > len(st.Orders) {
		return nil
	}
	if st.canons[e-1] == nil {
		m := make(map[string]bool, len(st.Orders[e-1].Canon))
		for _, c := range st.Orders[e-1].Canon {
			m[c] = true
		}
		st.canons[e-1] = m
	}
	return st.canons[e-1]
}

// openOrder checks an order's signature and place in the chain.
func openOrder(data []byte, pub ed25519.PublicKey, epoch int, site, link string) (*RecoveryOrder, error) {
	var env orderEnv
	if json.Unmarshal(data, &env) != nil {
		return nil, errors.New("bad order")
	}
	raw, err1 := base64.StdEncoding.DecodeString(env.Order)
	sig, err2 := base64.StdEncoding.DecodeString(env.Sig)
	if err1 != nil || err2 != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, raw, sig) {
		return nil, errors.New("not signed by the cluster's current recovery key")
	}
	var o RecoveryOrder
	if json.Unmarshal(raw, &o) != nil {
		return nil, errors.New("bad order")
	}
	if o.V != 1 || o.Site != site || o.Epoch != epoch || o.Prev != link {
		return nil, errors.New("the order does not follow the previous one")
	}
	if np, err := base64.StdEncoding.DecodeString(o.NewRecoveryPub); err != nil || len(np) != ed25519.PublicKeySize {
		return nil, errors.New("the order names no next recovery key")
	}
	if nr, err := base64.StdEncoding.DecodeString(o.NewRoot); err != nil || len(nr) != ed25519.PublicKeySize || o.Master == "" {
		return nil, errors.New("the order names no master key")
	}
	return &o, nil
}

// validRecoveryRec: the rules for rkey and rorder records. Caller holds a.mu.
func (a *App) validRecoveryRec(r, prev *Record) error {
	if r.Del {
		return errors.New("recovery records are never removed")
	}
	if prev != nil && !prev.Del && !bytes.Equal(prev.Data, r.Data) {
		return errors.New("recovery records never change")
	}
	switch r.Kind {
	case "rkey":
		// signed by the master key in force (it is the cluster's root key); signed again,
		// unchanged, when a recovery gives the master a new key
		if r.ID != "root" || r.Sig == "" || a.verifyWith(a.node.SiteRoot, r) != nil {
			return errors.New("the recovery key must be set by the master")
		}
		k := decode[recoveryKeyRec](r)
		if k == nil || k.Site != a.node.SiteID {
			return errors.New("bad recovery key record")
		}
		if pk, err := base64.StdEncoding.DecodeString(k.Pub); err != nil || len(pk) != ed25519.PublicKeySize {
			return errors.New("bad recovery key record")
		}
		return nil
	case "rorder":
		e, err := strconv.Atoi(r.ID)
		if err != nil || e < 1 || orderID(e) != r.ID {
			return errors.New("bad recovery order")
		}
		if prev != nil && !prev.Del {
			return nil // the same order again
		}
		st := a.recov()
		if st.Pub == nil {
			return errors.New("this cluster has no recovery key")
		}
		if e != st.Epoch+1 {
			return fmt.Errorf("recovery order %d does not follow order %d", e, st.Epoch)
		}
		_, err = openOrder(r.Data, st.Pub, e, a.node.SiteID, st.link)
		return err
	}
	return errors.New("unknown record kind")
}

// epochOK: records of a later epoch than this device's wait until it has the order that
// started it; signed records of an earlier one must be listed by that order. Caller holds a.mu.
func (a *App) epochOK(r *Record) error {
	if r.Kind == "rkey" || r.Kind == "rorder" {
		return nil
	}
	e := a.node.Epoch
	if r.Ep > e {
		return errors.New("written after a Master Recovery this device has not applied yet")
	}
	if e > 0 && r.Sig != "" && r.Ep < e && !a.recov().canon(e)[canonID(r)] {
		return errors.New("written before the last Master Recovery and not part of it")
	}
	return nil
}

// nodeRevoked: a Master Recovery revoked this Cluster Node ID. Caller holds a.mu.
func (a *App) nodeRevoked(id string) bool { return id != "" && a.recov().revNodes[id] }

// nodeRecRevoked: the record carries a revoked ID, key or certificate. Caller holds a.mu.
func (a *App) nodeRecRevoked(r *Record) bool {
	if r == nil {
		return false
	}
	rv := a.recov().revNodes
	if len(rv) == 0 {
		return false
	}
	if rv[r.ID] {
		return true
	}
	n := decode[NodeRec](r)
	return n != nil && ((n.PubKey != "" && rv["pub:"+n.PubKey]) || (n.CertFP != "" && rv["fp:"+strings.ToLower(n.CertFP)]) ||
		(n.NextPub != "" && rv["pub:"+n.NextPub]))
}

// devRevoked: the phone was removed, or revoked by a Master Recovery. Caller holds a.mu.
func (a *App) devRevoked(id string, d *DeviceRec) bool {
	return d == nil || d.Revoked || a.recov().revDevs[id]
}

// ---------- applying an order ----------

// applyRecoveryLocked moves this device to the newest epoch the database holds a valid
// order for. Caller holds a.mu.
func (a *App) applyRecoveryLocked() {
	st := a.recov()
	if st.Epoch <= a.node.Epoch {
		return
	}
	from := a.node.Epoch
	for e := from + 1; e <= st.Epoch; e++ {
		a.node.SiteRoot = st.Orders[e-1].NewRoot
	}
	a.node.Epoch = st.Epoch
	a.node.CardSeen = nil // requests for a new card belong to the epoch they were made in
	// 0.8.6: a new VPN server key. A phone or laptop that was taken knows the old one and its
	// saved tunnel points at it; the phones kept fetch the new key when they reconnect.
	a.node.VPN.Priv, a.node.VPN.Pub = wgKeypair()
	a.saveNode()
	go vpnDown() // vpnLoop starts it again in seconds, with the new key and the peers that remain
	// every session ends: web, apps, MCP tokens, sign-in links
	a.endAllSessionsLocked("the cluster was recovered with its recovery key") // sessions of an older epoch are not restored either (loadSessions)
	a.pairs = map[string]pairCode{}
	wui.Lock()
	wui.tickets, wui.sessions = map[string]wuiTicket{}, map[string]wuiTicket{}
	wui.Unlock()
	invites.Lock()
	invites.m = map[string]*invite{}
	invites.Unlock()
	q := a.quarantineLocked()
	// a revoked device's own record may have arrived after its removal, with a newer
	// version: it goes, so the signed removal is taken at the next sync
	for id := range st.revNodes {
		if r := a.db.Recs[rkey("node", id)]; r != nil && !r.Del {
			delete(a.db.Recs, rkey("node", id))
			delete(a.online, id)
		}
	}
	a.saveDB()
	if a.nodeRevoked(a.node.NodeID) || (a.certFP != "" && st.revNodes["fp:"+strings.ToLower(a.certFP)]) {
		logf("this device was revoked by a Master Recovery: it leaves the cluster")
		go func() {
			time.Sleep(time.Second)
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.inSite() {
				o := st.Orders[st.Epoch-1]
				a.rememberFormerLocked("revoked", o.ByName, o.Time)
				a.leaveLocked()
			}
		}()
	}
	o := st.Orders[st.Epoch-1]
	logf("Master Recovery %d applied (run on %s): %d Cluster Node(s), %d phone(s) and %d VPN key(s) revoked; everyone signed out; %d record(s) set aside",
		st.Epoch, o.ByName, len(o.RevokedNodes), len(o.RevokedDevices), len(o.RevokedVPN), q)
	revDevs := append([]string{}, o.RevokedDevices...)
	go closeTunnels()                 // remote desktop tunnels opened before the recovery
	go closeShells()                  // remote shells opened before the recovery
	go a.dropLiveConnections(revDevs) // (the alert comes from the device that ran it, once)
}

// quarantineLocked sets aside signed records written before the epoch that its order does
// not list: whatever this device took from a stolen device before it heard of the recovery.
// They go to quarantine.dat, not away for good. Caller holds a.mu.
func (a *App) quarantineLocked() int {
	e := a.node.Epoch
	canon := a.recov().canon(e)
	if canon == nil {
		return 0
	}
	out := []*Record{}
	for k, r := range a.db.Recs {
		if r.Kind == "rkey" || r.Kind == "rorder" || r.Sig == "" || r.Ep >= e {
			continue
		}
		if !canon[canonID(r)] {
			out = append(out, r)
			delete(a.db.Recs, k)
		}
	}
	if len(out) > 0 {
		var old struct{ Recs []*Record }
		if a.vault != nil {
			a.vault.Load("quarantine.dat", &old)
			old.Recs = append(old.Recs, out...)
			if len(old.Recs) > 5000 {
				old.Recs = old.Recs[len(old.Recs)-5000:]
			}
			a.vault.Save("quarantine.dat", old)
		}
		for _, r := range out {
			logf("set aside after the recovery: %s/%s (written by %s)", r.Kind, r.ID, r.By)
		}
		a.saveDB()
	}
	return len(out)
}

// dropLiveConnections closes voice and IRC connections (they were signed in before the
// recovery) and the push streams of revoked phones.
func (a *App) dropLiveConnections(revDevs []string) {
	if a.push != nil {
		a.push.publish([]string{"\x00"}, revDevs, nil)
	}
	a.mumbleMu.Lock()
	ms := a.mumbleS
	a.mumbleMu.Unlock()
	if ms != nil {
		ms.mu.Lock()
		for _, s := range ms.sess {
			if s.c != nil {
				s.c.Close()
			}
		}
		ms.mu.Unlock()
	}
	if h := a.chatH; h != nil {
		h.mu.Lock()
		for _, m := range h.members {
			for _, mb := range m {
				if mb.irc != nil && mb.irc.c != nil {
					mb.irc.c.Close()
				}
			}
		}
		h.mu.Unlock()
	}
	if n := closeLive(); n > 0 { // 0.8.6: also those not signed in or in no channel yet
		logf("closed %d voice and chat connection(s) from before the recovery", n)
	}
}

// ---------- API ----------

func (a *App) routesRecovery(m *http.ServeMux, site func(string, ctxHandler) http.HandlerFunc) {
	m.HandleFunc("GET /api/recovery", site("", a.hRecoveryStatus))
	m.HandleFunc("GET /api/recovery/phrase", site("", a.hRecoveryPhrase))
	m.HandleFunc("POST /api/recovery/key", site("", a.hRecoveryKeySet))
	m.HandleFunc("POST /api/recovery/check", a.hRecoveryCheck)
	m.HandleFunc("POST /api/recovery/run", a.hRecoveryRun)
}

// cardText is what the recovery card's QR code holds.
func (a *App) cardText(phrase string) string { return "ATRK1|" + a.node.SiteID + "|" + phrase }

func (a *App) phraseOut(phrase string) map[string]any {
	t := a.cardText(phrase)
	return map[string]any{"phrase": phrase, "words": strings.Fields(phrase), "qr": "data:image/png;base64," + b64(qrPNG(t, 512)), "site": a.node.SiteName}
}

func (a *App) hRecoveryStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.recov()
	out := map[string]any{"set": st.Pub != nil, "created": st.Created, "epoch": a.node.Epoch, "master": c.U.Master}
	if n := len(st.Orders); n > 0 {
		o := st.Orders[n-1]
		out["lastAt"], out["lastOn"], out["lastRevoked"] = o.Time, o.ByName, len(o.RevokedNodes)+len(o.RevokedDevices)
	}
	out["pending"], out["replaced"], out["lockdown"] = st.Pending, st.Replaced, a.lockStatusLocked()
	writeJSON(w, 200, out)
}

// GET /api/recovery/phrase: a new random recovery key to show; nothing is kept.
func (a *App) hRecoveryPhrase(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master {
		fail(w, 403, "only the master sets the recovery key")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, 200, a.phraseOut(newRecoveryPhrase()))
}

// POST /api/recovery/key {phrase}: turn the recovery key on. Only once: replacing it later
// takes the current card (a recovery), so a stolen master key cannot swap it.
func (a *App) hRecoveryKeySet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Phrase string }
	if !readJSON(w, r, &in) {
		return
	}
	if !c.U.Master {
		fail(w, 403, "only the master sets the recovery key")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in with your password on this device first")
		return
	}
	phrase, err := parseRecoveryPhrase(in.Phrase)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	site := a.node.SiteID
	exists := a.recov().Pub != nil
	a.mu.Unlock()
	if exists {
		fail(w, 409, "this cluster already has a recovery key; to replace it, run a recovery with the current card")
		return
	}
	k := recoveryKey(site, phrase)
	pub := b64(k.Public().(ed25519.PublicKey))
	wipe(k)
	a.mu.Lock()
	if a.recov().Pub != nil {
		a.mu.Unlock()
		fail(w, 409, "this cluster already has a recovery key")
		return
	}
	err = a.recPut("rkey", "root", recoveryKeyRec{Pub: pub, Site: site, Created: time.Now().Unix()}, false, c.Name, c.Sess.Priv)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "recovery.key", "", true)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// recGate: the recovery page works from the home network, from a paired phone, or from the
// internet when web access from the internet is on. Wrong keys count as failed sign-ins.
func (a *App) recGate(w http.ResponseWriter, r *http.Request) (string, bool) {
	ip := clientIP(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.inSite() {
		fail(w, 409, "this device is not set up yet")
		return ip, false
	}
	if f := a.fails[ip]; f != nil && time.Now().Before(f.until) {
		fail(w, 429, "too many attempts; wait ten minutes")
		return ip, false
	}
	_, devOK := a.deviceOK(r.Header.Get("X-AT-Device"))
	if !devOK && a.webBlockLocked(w, ip) {
		return ip, false
	}
	if !lanCaller(r) && !devOK && (!a.settings().WebInternet || a.lockedLocked() != nil) {
		fail(w, 403, "open the recovery page from your home network (or the VPN)")
		return ip, false
	}
	if a.recov().Pub == nil {
		fail(w, 409, "this cluster has no recovery key")
		return ip, false
	}
	return ip, true
}

// recOpen checks the typed key against the cluster's. It has answered when ok is false.
// The caller must wipe the returned key.
func (a *App) recOpen(w http.ResponseWriter, ip, typed string) (ed25519.PrivateKey, bool) {
	phrase, err := parseRecoveryPhrase(typed)
	if err != nil {
		fail(w, 400, err.Error())
		return nil, false
	}
	a.mu.Lock()
	site := a.node.SiteID
	a.mu.Unlock()
	k := recoveryKey(site, phrase)
	a.mu.Lock()
	cur := a.recov().Pub
	good := subtle.ConstantTimeCompare(cur, k.Public().(ed25519.PublicKey)) == 1
	if !good {
		f := a.fails[ip]
		if f == nil {
			f = &failRec{}
			a.fails[ip] = f
		}
		if f.n++; f.n >= 5 {
			f.n, f.until = 0, time.Now().Add(10*time.Minute)
			go a.raise("recovery_failed", "", "Wrong recovery keys", "Five wrong recovery keys were entered from "+ip+" on "+a.node.Name+". The recovery page is locked for that address for ten minutes.", "warning")
		}
		a.noteWebFailLocked(ip, "", "recovery keys")
	}
	a.mu.Unlock()
	if !good {
		wipe(k)
		time.Sleep(700 * time.Millisecond)
		msg := "that is not this cluster's recovery key"
		if a.recovEpoch() > 0 {
			msg += " (after a recovery only the newest card works)"
		}
		fail(w, 401, msg)
		return nil, false
	}
	return k, true
}

func (a *App) recovEpoch() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.node.Epoch
}

// POST /api/recovery/check {phrase}: the key is right; list what can be revoked, and a
// new recovery key for the card that replaces this one.
func (a *App) hRecoveryCheck(w http.ResponseWriter, r *http.Request) {
	var in struct{ Phrase string }
	if !readJSON(w, r, &in) {
		return
	}
	ip, ok := a.recGate(w, r)
	if !ok {
		return
	}
	k, ok := a.recOpen(w, ip, in.Phrase)
	if !ok {
		return
	}
	wipe(k)
	a.mu.Lock()
	defer a.mu.Unlock()
	nodes := []map[string]any{}
	for _, rr := range a.recList("node") {
		if n := decode[NodeRec](rr); n != nil {
			nodes = append(nodes, map[string]any{"id": rr.ID, "name": n.Name, "os": n.OS, "kind": n.Kind, "laptop": a.laptopNode(rr.ID), "self": rr.ID == a.node.NodeID,
				"online": rr.ID == a.node.NodeID || a.isOnline(rr.ID), "lastSeen": unixOr0(a.online[rr.ID]), "ip": hostOnly(a.addrs[rr.ID])})
		}
	}
	devs := []map[string]any{}
	for _, rr := range a.recList("device") {
		if d := decode[DeviceRec](rr); d != nil && !a.devRevoked(rr.ID, d) {
			v := map[string]any{"id": rr.ID, "name": d.Name, "owner": d.Owner, "kind": d.Kind, "created": d.Created}
			if p, ok := phoneSeen.Load(rr.ID); ok {
				v["lastSeen"], v["ip"] = p.(phoneInfo).At, p.(phoneInfo).IP
			}
			devs = append(devs, v)
		}
	}
	vpn := []map[string]any{}
	for _, rr := range a.recList("vpnpeer") {
		if p := decode[VPNPeerRec](rr); p != nil && p.Pub != "" && !a.recov().revVPN[p.Pub] {
			vpn = append(vpn, map[string]any{"pub": p.Pub, "name": p.Name, "user": p.User, "dev": p.Dev})
		}
	}
	master := ""
	if mu := a.masterRec(); mu != nil {
		master = mu.Name
	}
	writeJSON(w, 200, map[string]any{"ok": true, "nodes": nodes, "devices": devs, "vpn": vpn, "master": master, "internet": a.settings().WebInternet,
		"epoch": a.node.Epoch, "self": a.node.NodeID, "selfName": a.node.Name, "next": a.phraseOut(newRecoveryPhrase()), "lockdown": a.lockStatusLocked()})
}

// masterRec: the master account's record. Caller holds a.mu.
func (a *App) masterRec() *UserRec {
	for _, rr := range a.recList("user") {
		if u := decode[UserRec](rr); u != nil && u.Master && u.Status == "active" {
			return u
		}
	}
	return nil
}

type recoverReq struct {
	Phrase, NewPhrase                     string
	RevokeNodes, RevokeDevices, RevokeVPN []string
	Password                              string
	NewPassword, TotpOff, InternetOff     bool
}

// POST /api/recovery/run: sign and apply a recovery order.
func (a *App) hRecoveryRun(w http.ResponseWriter, r *http.Request) {
	var in recoverReq
	if !readJSON(w, r, &in) {
		return
	}
	ip, ok := a.recGate(w, r)
	if !ok {
		return
	}
	next, err := parseRecoveryPhrase(in.NewPhrase)
	if err != nil {
		fail(w, 400, "the new recovery key: "+err.Error())
		return
	}
	if p, _ := parseRecoveryPhrase(in.Phrase); p == next {
		fail(w, 400, "the new recovery key must differ from the one used now")
		return
	}
	if in.NewPassword && len(in.Password) < 10 {
		fail(w, 400, "choose a master password of at least 10 characters")
		return
	}
	rk, ok := a.recOpen(w, ip, in.Phrase)
	if !ok {
		return
	}
	defer wipe(rk)
	a.mu.Lock()
	mu := a.masterRec()
	site := a.node.SiteID
	a.mu.Unlock()
	if mu == nil {
		fail(w, 500, "this cluster has no active master account")
		return
	}
	if !in.NewPassword && !mu.checkPw(in.Password) {
		a.mu.Lock()
		if a.recordFailLocked(ip, 5, 10*time.Minute) {
			go a.raise("recovery_failed", "", "Wrong recovery keys", "Five wrong recovery attempts were entered from "+ip+" on "+a.node.Name+". The recovery page is locked for that address for ten minutes.", "warning")
		}
		a.mu.Unlock()
		time.Sleep(700 * time.Millisecond)
		fail(w, 401, "that is not the current master password. If it is forgotten, tick \"Set a new master password\".")
		return
	}
	nk := recoveryKey(site, next)
	nextPub := b64(nk.Public().(ed25519.PublicKey))
	wipe(nk)
	// the master's new key, sealed with the password (Argon2 work, outside the lock)
	newPub, newPriv, _ := ed25519.GenerateKey(rand.Reader)
	defer wipe(newPriv)
	nm := *mu
	nm.PubKey, nm.PrivEnc = b64(newPub), b64(sealWithPass(in.Password, newPriv))
	if in.NewPassword {
		salt := make([]byte, 16)
		rand.Read(salt)
		nm.Salt, nm.Hash = hex.EncodeToString(salt), hashPw(in.Password, salt)
	}
	if in.TotpOff {
		nm.TOTP = ""
	}

	a.mu.Lock()
	res, err := a.runRecoveryLocked(&in, rk, nextPub, &nm, newPriv)
	if err == nil {
		delete(a.fails, ip)
		// 0.8.5: the master is signed in on this browser, to pair phones and add PCs again
		s := a.newSessionStay(&nm, "web", "", append(ed25519.PrivateKey(nil), newPriv...), r, false)
		setCookie(w, s)
		res["signedIn"] = true
	}
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(&Ctx{Name: strings.ToLower(nm.Name), IP: ip}, "recovery.run", fmt.Sprintf("epoch %v", res["epoch"]), true)
	go a.raise("master_recovery", "", "Master Recovery", fmt.Sprintf("The cluster was recovered with the recovery key from %s on %s. Everyone was signed out; revoked: %d Cluster Node(s), %d phone(s), %d VPN key(s).",
		ip, a.node.Name, len(in.RevokeNodes), len(in.RevokeDevices), len(in.RevokeVPN)), "critical")
	writeJSON(w, 200, res)
}

// runRecoveryLocked builds, signs and applies the order, then signs again with the master's
// new key what the old key had signed. Caller holds a.mu.
func (a *App) runRecoveryLocked(in *recoverReq, rk ed25519.PrivateKey, nextPub string, nm *UserRec, newPriv ed25519.PrivateKey) (map[string]any, error) {
	st := a.recov()
	if st.Epoch != a.node.Epoch {
		return nil, errors.New("this device is still applying an earlier recovery; try again in a minute")
	}
	if subtle.ConstantTimeCompare(st.Pub, rk.Public().(ed25519.PublicKey)) != 1 {
		return nil, errors.New("the recovery key changed meanwhile")
	}
	masterID := strings.ToLower(nm.Name)
	if cur := a.masterRec(); cur == nil || strings.ToLower(cur.Name) != masterID {
		return nil, errors.New("the master account changed meanwhile")
	}
	o := &RecoveryOrder{V: 1, Site: a.node.SiteID, Epoch: st.Epoch + 1, Prev: st.link, Master: masterID, NewRoot: nm.PubKey,
		InternetOff: in.InternetOff, NewRecoveryPub: nextPub, By: a.node.NodeID, ByName: a.node.Name, Time: time.Now().Unix()}
	seen := map[string]bool{}
	for _, id := range in.RevokeNodes {
		if seen[id] {
			continue
		}
		seen[id] = true
		if id == a.node.NodeID {
			return nil, errors.New("this device cannot revoke itself; run the recovery on a device you keep")
		}
		rr := a.recGet("node", id)
		n := decode[NodeRec](rr)
		if n == nil {
			return nil, errors.New("unknown Cluster Node " + id)
		}
		o.RevokedNodes = append(o.RevokedNodes, revNode{ID: id, Name: n.Name, Pub: n.PubKey, FP: n.CertFP})
		if n.NextPub != "" {
			o.RevokedNodes = append(o.RevokedNodes, revNode{ID: id, Pub: n.NextPub, FP: n.NextFP})
		}
	}
	for _, id := range in.RevokeDevices {
		if a.recGet("device", id) == nil {
			return nil, errors.New("unknown phone " + id)
		}
		if !seen["d:"+id] {
			seen["d:"+id] = true
			o.RevokedDevices = append(o.RevokedDevices, id)
		}
	}
	vpnByPub := map[string]*Record{}
	for _, rr := range a.recList("vpnpeer") {
		if p := decode[VPNPeerRec](rr); p != nil {
			vpnByPub[p.Pub] = rr
		}
	}
	revDev := map[string]bool{}
	for _, d := range o.RevokedDevices {
		revDev[d] = true
	}
	for _, pub := range in.RevokeVPN {
		if vpnByPub[pub] == nil {
			return nil, errors.New("unknown VPN key")
		}
		if !seen["v:"+pub] {
			seen["v:"+pub] = true
			o.RevokedVPN = append(o.RevokedVPN, pub)
		}
	}
	for pub, rr := range vpnByPub { // a revoked phone's VPN key goes with it
		if p := decode[VPNPeerRec](rr); p != nil && revDev[p.Dev] && !seen["v:"+pub] {
			seen["v:"+pub] = true
			o.RevokedVPN = append(o.RevokedVPN, pub)
		}
	}
	for _, rr := range a.db.Recs {
		if rr.Sig != "" && rr.Kind != "rkey" && rr.Kind != "rorder" {
			o.Canon = append(o.Canon, canonID(rr))
		}
	}
	sort.Strings(o.Canon)
	raw, _ := json.Marshal(o)
	env, _ := json.Marshal(orderEnv{Order: b64(raw), Sig: b64(ed25519.Sign(rk, raw))})
	oldRoot := a.node.SiteRoot
	if err := a.recPut("rorder", orderID(o.Epoch), json.RawMessage(env), false, "", nil); err != nil {
		return nil, err
	}
	a.applyRecoveryLocked()
	if a.node.Epoch != o.Epoch {
		return nil, errors.New("the order could not be applied")
	}

	// the master's record with its new key, then everything the old key signed
	put := func(kind, id string, data any, del bool) {
		if err := a.recPut(kind, id, data, del, masterID, newPriv); err != nil {
			logf("after the recovery, %s/%s could not be signed again: %v", kind, id, err)
		}
	}
	put("user", masterID, nm, false)
	revoked := 0
	for _, n := range o.RevokedNodes { // applying the order took their records away
		if r := a.db.Recs[rkey("node", n.ID)]; r == nil || !r.Del {
			put("node", n.ID, nodeGone{n.Name}, true)
			revoked++
		}
	}
	oldPub, _ := base64.StdEncoding.DecodeString(oldRoot)
	revVPN := map[string]bool{}
	for _, v := range o.RevokedVPN {
		revVPN[v] = true
	}
	keys := make([]string, 0, len(a.db.Recs))
	for k := range a.db.Recs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	resigned := 0
	for _, k := range keys {
		rr := a.db.Recs[k]
		if rr == nil || rr.Kind == "rorder" || (rr.Kind == "user" && rr.ID == masterID) {
			continue
		}
		data, del, change := json.RawMessage(rr.Data), rr.Del, false
		byOld := rr.Sig != "" && (rr.By == masterID || (rr.Kind == "user" && a.verifyWith(oldRoot, rr) == nil))
		if !rr.Del {
			switch rr.Kind {
			case "device":
				if revDev[rr.ID] {
					if d := decode[DeviceRec](rr); d != nil && !d.Revoked {
						d.Revoked = true
						b, _ := json.Marshal(d)
						data, change = b, true
						revoked++
					}
				}
			case "vpnpeer":
				if p := decode[VPNPeerRec](rr); p != nil && revVPN[p.Pub] {
					data, del, change = json.RawMessage("{}"), true, true
				}
			case "signinqr": // sign-in QR codes may be on a stolen device
				data, del, change = json.RawMessage("{}"), true, true
			case "settings":
				if rr.ID == "frontdoor" { // its own shape: never rewrite it as the site's settings
					if c := decode[FrontDoorCfg](rr); c != nil && in.InternetOff && !c.PagesHomeOnly {
						c.PagesHomeOnly = true
						b, _ := json.Marshal(c)
						data, change = b, true
					}
				} else if s := decode[SiteSettings](rr); s != nil {
					if in.InternetOff && s.WebInternet {
						s.WebInternet, change = false, true
					}
					if s.PushMode != "external" { // a stolen device knows the push key
						s.PushKey, change = randHex(32), true
					}
					if change {
						b, _ := json.Marshal(s)
						data = b
					}
				}
			}
			if byOld && !change {
				if nb, ok := reissueGrants(rr.Data, masterID, oldPub, newPriv); ok {
					data = nb
				}
			}
		}
		if !change && !byOld {
			continue
		}
		if rr.Kind == "node" && !del {
			continue // a node signs its own record; only its removal is signed by the master
		}
		put(rr.Kind, rr.ID, data, del)
		resigned++
	}
	a.rotateSiteKeyLocked()
	a.dirtyDB()
	// 0.8.6: a revoked Cluster Node had a copy of the passwords and tokens for services
	// outside the cluster; phones never do
	secrets := []extSecret{}
	if len(o.RevokedNodes) > 0 {
		secrets = a.externalSecretsLocked()
	}
	return map[string]any{"ok": true, "epoch": o.Epoch, "revoked": revoked, "signed": resigned, "user": nm.Name, "secrets": secrets, "nodesRevoked": len(o.RevokedNodes) > 0,
		"message": "The cluster was recovered. Everyone was signed out. Sign in as " + nm.Name + " with the master password, and keep the new recovery card: the old one no longer works."}, nil
}

// reissueGrants signs again, with the master's new key, the grants (job, schedule, folder
// sync and addon rule) the master made with the old one, so they keep working.
func reissueGrants(data []byte, masterID string, oldPub []byte, newKey ed25519.PrivateKey) ([]byte, bool) {
	if !bytes.Contains(data, []byte(`"grant"`)) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return nil, false
	}
	changed := false
	fix := func(o map[string]any) {
		g, _ := o["grant"].(string)
		if g == "" {
			return
		}
		i := strings.IndexByte(g, '.')
		if i < 0 {
			return
		}
		pb, err1 := base64.RawURLEncoding.DecodeString(g[:i])
		sig, err2 := base64.RawURLEncoding.DecodeString(g[i+1:])
		var as assertion
		if err1 != nil || err2 != nil || json.Unmarshal(pb, &as) != nil || as.Dl != "" || !strings.EqualFold(as.U, masterID) ||
			len(oldPub) != ed25519.PublicKeySize || !ed25519.Verify(oldPub, []byte(g[:i]), sig) {
			return
		}
		o["grant"] = signAssertion(newKey, as)
		changed = true
	}
	fix(m)
	if rules, ok := m["rules"].([]any); ok {
		for _, x := range rules {
			if o, ok := x.(map[string]any); ok {
				fix(o)
			}
		}
	}
	if !changed {
		return nil, false
	}
	b, err := json.Marshal(m)
	return b, err == nil
}

// dropOldRecovery removes the 0.8.3 recovery email record from this device's copy of the
// database: it held the master key sealed with the emailed secret. Caller holds a.mu.
func (a *App) dropOldRecovery() {
	if _, ok := a.db.Recs[rkey("recovery", "master")]; ok {
		delete(a.db.Recs, rkey("recovery", "master"))
		a.saveDB()
		logf("removed the old recovery email record (replaced by the recovery key in 0.8.4)")
	}
}

// ---------- small helpers ----------

const errBehindRecovery = "this device missed a Master Recovery; it is catching up"

// peerEpochOK: the calling device has applied every recovery this one has. One that is
// behind is refused (it syncs and so applies it); one that is ahead makes this device sync
// now. Caller holds a.mu.
func (a *App) peerEpochOK(r *http.Request) bool {
	e, _ := strconv.Atoi(r.Header.Get("X-AT-Epoch"))
	if e > a.node.Epoch {
		select {
		case a.syncNow <- struct{}{}:
		default:
		}
	}
	return e >= a.node.Epoch
}

func (a *App) epochNow() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.node.Epoch
}

// recoveryRecs: the recovery key and orders. A revoked device that syncs gets only these
// (and its own removal), so it can check the order that revoked it, and leave. They hold
// public keys and hashes only. Caller holds a.mu.
func (a *App) recoveryRecs() []*Record {
	out := []*Record{}
	for _, r := range a.db.Recs {
		if r.Kind == "rkey" || r.Kind == "rorder" {
			out = append(out, r)
		}
	}
	return out
}

// devRevokedLocking is devRevoked for callers that do not hold a.mu.
func (a *App) devRevokedLocking(id string, d *DeviceRec) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.devRevoked(id, d)
}

// bundleKind: what a device being added gets at once (the rest syncs): accounts, devices,
// settings, and the recovery chain, which it must apply before the others check out.
func bundleKind(k string) bool {
	return k == "user" || k == "node" || k == "settings" || k == "rkey" || k == "rorder"
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// hostOnly: the address without its port.
func hostOnly(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}
