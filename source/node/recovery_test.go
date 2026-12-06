package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecoveryPhrase(t *testing.T) {
	if len(recWords) != 2048 || recWords[0] != "abandon" || recWords[2047] != "zoo" {
		t.Fatalf("word list: %d", len(recWords))
	}
	for i := 0; i < 50; i++ {
		p := newRecoveryPhrase()
		if len(strings.Fields(p)) != 12 {
			t.Fatalf("not 12 words: %q", p)
		}
		got, err := parseRecoveryPhrase(p)
		if err != nil || got != p {
			t.Fatalf("round trip %q: %q %v", p, got, err)
		}
	}
	// BIP-39 test vector: 16 zero bytes
	zero := phraseFromEntropy(make([]byte, 16))
	if zero != "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about" {
		t.Fatalf("test vector: %q", zero)
	}
	ent, _ := hex.DecodeString("7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f7f")
	p := phraseFromEntropy(ent)
	if p != "legal winner thank year wave sausage worth useful legal winner thank yellow" {
		t.Fatalf("test vector 2: %q", p)
	}
	w := strings.Fields(p)
	// typed loosely: capitals, numbering, dashes, first four letters
	loose := "1. LEGAL 2-winn thank, year\nwave saus worth useful legal winner thank yell"
	if got, err := parseRecoveryPhrase(loose); err != nil || got != p {
		t.Fatalf("loose: %q %v", got, err)
	}
	if got, err := parseRecoveryPhrase("ATRK1|site1|" + p); err != nil || got != p {
		t.Fatalf("QR form: %q %v", got, err)
	}
	if _, err := parseRecoveryPhrase(strings.Join(w[:11], " ")); err == nil || !strings.Contains(err.Error(), "11") {
		t.Fatalf("11 words: %v", err)
	}
	bad := append([]string{}, w...)
	bad[4] = "xyzzy"
	if _, err := parseRecoveryPhrase(strings.Join(bad, " ")); err == nil || !strings.Contains(err.Error(), "word 5") {
		t.Fatalf("unknown word: %v", err)
	}
	bad = append([]string{}, w...)
	bad[11] = "zoo" // the last word carries the checksum
	if _, err := parseRecoveryPhrase(strings.Join(bad, " ")); err == nil || !strings.Contains(err.Error(), "order") {
		t.Fatalf("checksum: %v", err)
	}
	k1, k2, k3 := recoveryKey("site1", p), recoveryKey("site1", p), recoveryKey("site2", p)
	if !k1.Equal(k2) || k1.Equal(k3) {
		t.Fatal("key derivation must depend on the words and the cluster only")
	}
}

// ---------- a small cluster: PC (n1, runs the recovery), desktop (n3, asleep), laptop (n2, stolen) ----------

type recFixture struct {
	a       *App // n1
	h       http.Handler
	root    ed25519.PrivateKey
	phrase  string
	alice   ed25519.PrivateKey
	laptopP string // the laptop's certificate key
}

func signedPut(t *testing.T, a *App, kind, id string, v any, by string, key ed25519.PrivateKey) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.recPut(kind, id, v, false, by, key); err != nil {
		t.Fatalf("%s/%s: %v", kind, id, err)
	}
}

func recCluster(t *testing.T) *recFixture {
	a, h, priv := loginTestApp(t)
	f := &recFixture{a: a, h: h, root: priv}
	root := a.userRec("root")
	root.Status, root.Role = "active", "admin"
	setPassword(root, "master-pass-1", priv)
	signedPut(t, a, "user", "root", root, "root", priv)
	al := a.userRec("alice")
	f.alice = al.unlockKey("old-password-1")
	signedPut(t, a, "user", "alice", al, "root", priv)
	sh := sha256.Sum256([]byte("phonesecret"))
	signedPut(t, a, "device", "ph1", DeviceRec{Name: "S26", Kind: "android", Owner: "alice", SecretHash: hex.EncodeToString(sh[:])}, "root", priv)
	sh2 := sha256.Sum256([]byte("tabletsecret"))
	signedPut(t, a, "device", "ph2", DeviceRec{Name: "Tablet", Kind: "android", Owner: "root", SecretHash: hex.EncodeToString(sh2[:])}, "root", priv)
	signedPut(t, a, "vpnpeer", "v1", VPNPeerRec{User: "alice", Name: "S26", Pub: base64.StdEncoding.EncodeToString(make([]byte, 32)), IP: "10.77.0.2", Dev: "ph1"}, "alice", f.alice)
	lp, _, _ := ed25519.GenerateKey(nil)
	f.laptopP = base64.StdEncoding.EncodeToString(lp)
	a.mu.Lock()
	a.recPut("node", "n2", NodeRec{Name: "Laptop", Kind: "node", CertFP: "AABB", PubKey: f.laptopP, Laptop: true}, false, "", nil)
	a.recPut("node", "n3", NodeRec{Name: "Desktop", Kind: "node", CertFP: "CCDD"}, false, "", nil)
	a.mu.Unlock()
	signedPut(t, a, "settings", "site", SiteSettings{WebInternet: true, PushKey: "oldpushkey"}, "root", priv)
	grant := signAssertion(priv, assertion{U: "root", N: "*", E: time.Now().AddDate(1, 0, 0).Unix(), M: "*", P: "*", J: "schedule:s1", Sc: []string{"power"}})
	signedPut(t, a, "schedule", "s1", SchedRec{Name: "Nightly", Owner: "root", Grant: grant}, "root", priv)
	signedPut(t, a, "script", "sc1", map[string]any{"name": "hello", "body": "echo hi"}, "root", priv)
	// turn the recovery key on, as Settings › Account does
	w := call(h, "GET", "/api/recovery/phrase", tokRoot, "")
	var ph struct{ Phrase string }
	json.Unmarshal(w.Body.Bytes(), &ph)
	if w.Code != 200 || ph.Phrase == "" {
		t.Fatalf("phrase: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/recovery/key", tokGood, `{"phrase":"`+ph.Phrase+`"}`); w.Code != 403 {
		t.Fatalf("non-master set the key: %d", w.Code)
	}
	if w := call(h, "POST", "/api/recovery/key", tokRoot, `{"phrase":"`+ph.Phrase+`"}`); w.Code != 200 {
		t.Fatalf("set key: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/recovery/key", tokRoot, `{"phrase":"`+newRecoveryPhrase()+`"}`); w.Code != 409 {
		t.Fatalf("second key: %d", w.Code)
	}
	f.phrase = ph.Phrase
	return f
}

// another device of the same cluster with a copy of the database
func (f *recFixture) twin(t *testing.T, id string) *App {
	dir, _ := os.MkdirTemp("", "attwin")
	t.Cleanup(func() { time.Sleep(200 * time.Millisecond); os.RemoveAll(dir) })
	v, _ := openVault(dir)
	b := &App{db: SiteDB{Recs: map[string]*Record{}}, sessions: map[string]*Session{}, vault: v, dir: dir, fails: map[string]*failRec{}, push: newPushHub()}
	b.node = f.a.node
	b.node.NodeID, b.node.Name = id, id
	f.a.mu.Lock()
	for k, r := range f.a.db.Recs {
		c := *r
		b.db.Recs[k] = &c
	}
	f.a.mu.Unlock()
	return b
}

func allRecs(a *App) []*Record {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []*Record{}
	for _, r := range a.db.Recs {
		c := *r
		out = append(out, &c)
	}
	return out
}

func (f *recFixture) check(t *testing.T, phrase string) map[string]any {
	t.Helper()
	w := call(f.h, "POST", "/api/recovery/check", "", `{"phrase":"`+phrase+`"}`)
	if w.Code != 200 {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func runBody(phrase, next, password string, newPw bool, nodes, devs []string) string {
	b, _ := json.Marshal(map[string]any{"phrase": phrase, "newPhrase": next, "password": password, "newPassword": newPw,
		"revokeNodes": nodes, "revokeDevices": devs, "internetOff": true})
	return string(b)
}

func TestMasterRecovery(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	desk := f.twin(t, "n3")   // asleep during the recovery
	laptop := f.twin(t, "n2") // stolen
	desk.sessions["deskTok"] = &Session{Token: "deskTok", User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour)}
	oldRoot := a.node.SiteRoot

	// a wrong key: refused, and counted
	if w := call(h, "POST", "/api/recovery/check", "", `{"phrase":"`+newRecoveryPhrase()+`"}`); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	// from the internet with web access from the internet on: allowed; the check lists what can be revoked
	out := f.check(t, f.phrase)
	next := out["next"].(map[string]any)["phrase"].(string)
	if len(out["nodes"].([]any)) != 3 || len(out["devices"].([]any)) != 2 || out["master"] != "root" {
		t.Fatalf("check listing: %v", out)
	}
	// the current password must be right unless a new one is chosen
	if w := call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, next, "wrong-password", false, []string{"n2"}, []string{"ph1"})); w.Code != 401 {
		t.Fatalf("wrong master password: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, f.phrase, "master-pass-1", false, nil, nil)); w.Code != 400 {
		t.Fatalf("same key again: %d", w.Code)
	}
	if w := call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, next, "master-pass-1", false, []string{"n1"}, nil)); w.Code != 400 {
		t.Fatalf("revoked itself: %d", w.Code)
	}

	// the stolen laptop holds the master's old key: before the desktop hears of the
	// recovery, it pushes a script signed with that key to it
	evil := &Record{Kind: "script", ID: "evil", Ver: time.Now().UnixNano(), Origin: "n2", By: "root", Data: []byte(`{"name":"evil","body":"format c:"}`)}
	evil.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(f.root, evil.payload()))
	desk.mu.Lock()
	if n := desk.mergeFrom([]*Record{evil}, "n2"); n != 1 {
		t.Fatalf("before the recovery the desktop takes it: %d", n)
	}
	desk.mu.Unlock()

	w := call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, next, "master-pass-1", false, []string{"n2"}, []string{"ph1"}))
	if w.Code != 200 {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	if a.node.Epoch != 1 || a.node.SiteRoot == oldRoot || len(a.sessions) != 1 { // 0.8.5: the master, signed in here
		t.Fatalf("not applied: epoch %d, sessions %d", a.node.Epoch, len(a.sessions))
	}
	root := a.userRec("root")
	if root.PubKey != a.node.SiteRoot || !root.checkPw("master-pass-1") || root.unlockKey("master-pass-1") == nil {
		t.Fatal("the master's new key does not open with the old password")
	}
	newKey := root.unlockKey("master-pass-1")
	if d := decode[DeviceRec](a.recGet("device", "ph1")); d == nil || !d.Revoked {
		t.Fatal("phone not revoked")
	}
	if a.recGet("node", "n2") != nil || !a.nodeRevoked("n2") {
		t.Fatal("laptop not removed")
	}
	if st := a.settings(); st.WebInternet || st.PushKey == "oldpushkey" {
		t.Fatalf("settings: internet %v push key %q", st.WebInternet, st.PushKey)
	}
	if vp := a.vpnPeersLocked(true); len(vp) != 0 {
		t.Fatalf("revoked phone's VPN key still served: %v", vp)
	}
	// the master's schedule grant was signed again and still works
	s := decode[SchedRec](a.recGet("schedule", "s1"))
	if _, _, err := a.verifyAssertion(s.Grant, "POST", "/api/power"); err != nil {
		t.Fatalf("grant after the recovery: %v", err)
	}
	// every record still checks out for a device that sees them for the first time
	for k, r := range a.db.Recs {
		if r.Sig != "" && r.Kind != "rorder" && a.validRec(r, nil) != nil {
			t.Errorf("%s does not check out: %v", k, a.validRec(r, nil))
		}
	}
	a.mu.Unlock()

	// the old card is used up; the new one works
	if w := call(h, "POST", "/api/recovery/check", "", `{"phrase":"`+f.phrase+`"}`); w.Code != 401 {
		t.Fatalf("old card: %d", w.Code)
	}
	f.check(t, next)
	// revoked phone: no sign-in with its key, no pairing secret
	if w := call(h, "POST", "/api/login/device", "", `{"user":"alice","seed":"`+base64.StdEncoding.EncodeToString(f.alice.Seed())+`"}`, "X-AT-Device", "ph1:phonesecret"); w.Code != 401 {
		t.Fatalf("revoked phone signed in: %d", w.Code)
	}
	// a phone that was kept signs in again with its saved key (keys of other accounts did not change)
	a.mu.Lock()
	if _, ok := a.deviceOK("ph2:tabletsecret"); !ok {
		t.Fatal("kept phone refused")
	}
	// an assertion made before the recovery (epoch 0) is refused; one made now works
	old := signAssertion(f.alice, assertion{U: "alice", N: "*", E: time.Now().Add(time.Minute).Unix(), M: "GET", P: "/api/x"})
	if _, _, err := a.verifyAssertion(old, "GET", "/api/x"); err == nil {
		t.Fatal("old assertion accepted")
	}
	cur := signAssertion(f.alice, assertion{U: "alice", N: "*", E: time.Now().Add(time.Minute).Unix(), M: "GET", P: "/api/x", Ep: 1})
	if _, _, err := a.verifyAssertion(cur, "GET", "/api/x"); err != nil {
		t.Fatalf("new assertion: %v", err)
	}
	a.mu.Unlock()
	// the stolen laptop cannot rejoin under its identity or certificate
	adm, _ := json.Marshal(admitReq{User: "root", Password: "master-pass-1", NodeID: "n9", Node: NodeRec{Name: "x", CertFP: "AABB", PubKey: f.laptopP}})
	if w := call(h, "POST", "/api/site/admit", "", string(adm)); w.Code != 403 {
		t.Fatalf("revoked certificate admitted: %d %s", w.Code, w.Body)
	}

	// the stolen laptop pushes again: a forged record signed with the old master key
	// (claiming the new epoch), and its own record back
	evil2 := &Record{Kind: "script", ID: "evil2", Ver: time.Now().UnixNano(), Origin: "n2", By: "root", Ep: 1, Data: []byte(`{"name":"evil2"}`)}
	evil2.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(f.root, evil2.payload()))
	lap := allRecs(laptop)
	a.mu.Lock()
	if n := a.mergeFrom(append(lap, evil2), "n2"); n != 0 {
		t.Fatalf("took %d record(s) from the revoked laptop", n)
	}
	if n := a.mergeFrom([]*Record{evil2, evil}, "n3"); n != 0 { // even through a device that is kept
		t.Fatalf("took %d forged record(s)", n)
	}
	a.mu.Unlock()

	// the desktop wakes; the laptop reaches it first and republishes its own record, newer
	// than its removal. Then the desktop syncs with the PC: it applies the order first, sets
	// aside what the laptop gave it, and drops the laptop's record
	desk.mu.Lock()
	lr := *desk.db.Recs[rkey("node", "n2")]
	lr.Ver = time.Now().UnixNano()
	desk.mergeFrom([]*Record{&lr}, "n2")
	desk.mergeFrom(allRecs(a), "n1")
	if desk.recGet("node", "n2") != nil {
		t.Fatal("the laptop's record is live on the desktop")
	}
	desk.mergeFrom(allRecs(a), "n1") // the next sync brings the signed removal

	if r := desk.db.Recs[rkey("node", "n2")]; r == nil || !r.Del {
		t.Fatal("the laptop's removal did not arrive")
	}
	if desk.mergeFrom([]*Record{&lr}, "n3") != 0 {
		t.Fatal("the laptop's record came back")
	}
	if desk.node.Epoch != 1 || desk.node.SiteRoot != a.node.SiteRoot || len(desk.sessions) != 0 {
		t.Fatalf("desktop: epoch %d sessions %d", desk.node.Epoch, len(desk.sessions))
	}
	if desk.recGet("script", "evil") != nil {
		t.Fatal("the laptop's script survived on the desktop")
	}
	if desk.recGet("script", "sc1") == nil || desk.userRec("root").PubKey != a.node.SiteRoot || !desk.nodeRevoked("n2") {
		t.Fatal("desktop did not take the recovered records")
	}
	desk.mu.Unlock()

	// the laptop syncs: it gets only the recovery records, checks the order, and leaves
	a.mu.Lock()
	rr := a.recoveryRecs()
	a.mu.Unlock()
	laptop.mu.Lock()
	laptop.mergeFrom(rr, "n1")
	laptop.mu.Unlock()
	time.Sleep(1500 * time.Millisecond)
	laptop.mu.Lock()
	if laptop.inSite() {
		t.Fatal("the revoked laptop did not leave")
	}
	laptop.mu.Unlock()

	// a device added now gets the chain with the other records and checks every record
	fresh := f.twin(t, "n4")
	fresh.db.Recs = map[string]*Record{}
	fresh.node.Epoch = 0
	fresh.mu.Lock()
	var bundle, others []*Record
	for _, r := range allRecs(a) {
		if bundleKind(r.Kind) {
			bundle = append(bundle, r)
		} else {
			others = append(others, r)
		}
	}
	fresh.merge(bundle)
	fresh.mergeFrom(others, "n1")
	delete(a.db.Recs, rkey("user", "bob")) // a test fixture written unsigned, refused anywhere
	if fresh.node.Epoch != 1 || len(fresh.db.Recs) != len(a.db.Recs) {
		t.Fatalf("fresh device: epoch %d, %d of %d records", fresh.node.Epoch, len(fresh.db.Recs), len(a.db.Recs))
	}
	fresh.mu.Unlock()

	// replay and rollback: an order signed with the used-up key, or out of turn, is refused
	a.mu.Lock()
	st := a.recov()
	forged := &RecoveryOrder{V: 1, Site: a.node.SiteID, Epoch: 2, Prev: st.link, Master: "root", NewRoot: a.node.SiteRoot, NewRecoveryPub: b64(make([]byte, 32)), Time: 1}
	raw, _ := json.Marshal(forged)
	oldK := recoveryKey(a.node.SiteID, f.phrase)
	env, _ := json.Marshal(orderEnv{Order: b64(raw), Sig: b64(ed25519.Sign(oldK, raw))})
	if a.mergeList([]*Record{{Kind: "rorder", ID: orderID(2), Ver: time.Now().UnixNano(), Origin: "n3", Data: env}}) != 0 {
		t.Fatal("order signed with the old card accepted")
	}
	if a.mergeList([]*Record{{Kind: "rorder", ID: orderID(1), Ver: time.Now().UnixNano() + 5, Origin: "n3", Data: env}}) != 0 {
		t.Fatal("order 1 replaced")
	}
	newK := recoveryKey(a.node.SiteID, next)
	forged.Epoch = 3
	raw, _ = json.Marshal(forged)
	env, _ = json.Marshal(orderEnv{Order: b64(raw), Sig: b64(ed25519.Sign(newK, raw))})
	if a.mergeList([]*Record{{Kind: "rorder", ID: orderID(3), Ver: time.Now().UnixNano(), Origin: "n3", Data: env}}) != 0 {
		t.Fatal("order out of turn accepted")
	}
	a.mu.Unlock()

	// a second recovery with the new card, choosing a new password and keeping everything
	out2 := f.check(t, next)
	next2 := out2["next"].(map[string]any)["phrase"].(string)
	if w := call(h, "POST", "/api/recovery/run", "", runBody(next, next2, "brand-new-pass", true, nil, nil)); w.Code != 200 {
		t.Fatalf("second run: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	if a.node.Epoch != 2 || !a.userRec("root").checkPw("brand-new-pass") || a.userRec("root").unlockKey("brand-new-pass") == nil {
		t.Fatal("second recovery")
	}
	if _, _, err := a.verifyAssertion(decode[SchedRec](a.recGet("schedule", "s1")).Grant, "POST", "/api/power"); err != nil {
		t.Fatalf("grant after the second recovery: %v", err)
	}
	a.mu.Unlock()
	_ = newKey
}

// sessions saved before a recovery do not come back after a restart
func TestRecoverySessionsNotRestored(t *testing.T) {
	dir := t.TempDir()
	v, _ := openVault(dir)
	a := &App{dir: dir, vault: v, sessions: map[string]*Session{
		"t0": {Token: "t0", User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour)},
		"t1": {Token: "t1", User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour), Epoch: 1},
	}}
	a.writeSessions()
	b := &App{dir: dir, vault: v, sessions: map[string]*Session{}}
	b.node.Epoch = 1
	b.loadSessions()
	if b.sessions["t0"] != nil || b.sessions["t1"] == nil {
		t.Fatalf("restored: %v", b.sessions)
	}
}

// the 0.8.3 recovery email record is removed, and its endpoints are gone
func TestOldRecoveryEmailGone(t *testing.T) {
	a, h, _ := loginTestApp(t)
	a.db.Recs[rkey("recovery", "master")] = &Record{Kind: "recovery", ID: "master", Ver: 1, Data: []byte(`{"sealed":"x"}`)}
	a.dropOldRecovery()
	if a.db.Recs[rkey("recovery", "master")] != nil {
		t.Fatal("old record kept")
	}
	if w := call(h, "POST", "/api/me/recovery", tokRoot, `{"email":"me@example.test"}`); w.Code == 200 {
		t.Fatal("recovery email endpoint still there")
	}
}
