package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func callFrom(h http.Handler, ip, method, path, tok, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = ip + ":5000"
	r.Header.Set("X-AT", "1")
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const internetIP = "203.0.113.9"

func TestLockdown(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	// from the internet: only a signed-in master or user manager
	if w := callFrom(h, internetIP, "POST", "/api/lockdown", "", "{}"); w.Code != 403 {
		t.Fatalf("internet without an account: %d %s", w.Code, w.Body)
	}
	if w := callFrom(h, internetIP, "POST", "/api/lockdown", tokGood, "{}"); w.Code != 403 {
		t.Fatalf("internet as a regular user: %d %s", w.Code, w.Body)
	}
	if a.locked() {
		t.Fatal("locked by a refused request")
	}
	// the request header is required (no cross-site form posts)
	r := httptest.NewRequest("POST", "/api/lockdown", strings.NewReader("{}"))
	r.RemoteAddr = "192.168.1.5:5000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || a.locked() {
		t.Fatalf("without the header: %d", w.Code)
	}
	desk := f.twin(t, "n3")
	desk.sessions["deskTok"] = &Session{Token: "deskTok", User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour)}

	// from the home network, without signing in
	if w := call(h, "POST", "/api/lockdown", "", "{}"); w.Code != 200 {
		t.Fatalf("lockdown from the home network: %d %s", w.Code, w.Body)
	}
	if !a.locked() || len(a.sessions) != 0 {
		t.Fatalf("not locked: sessions %d", len(a.sessions))
	}
	if w := call(h, "POST", "/api/lockdown", "", "{}"); w.Code != 200 || !strings.Contains(w.Body.String(), "already") {
		t.Fatalf("second lockdown: %d %s", w.Code, w.Body)
	}
	// nobody signs in, and sessions saved before do not work
	a.mu.Lock()
	a.sessions[tokRoot] = &Session{Token: tokRoot, User: "root", Kind: "web", Exp: time.Now().Add(time.Hour), Priv: f.root}
	a.mu.Unlock()
	if w := call(h, "GET", "/api/me", tokRoot, ""); w.Code != 423 {
		t.Fatalf("session during lockdown: %d", w.Code)
	}
	if w := call(h, "POST", "/api/login", "", `{"user":"root","password":"master-pass-1"}`); w.Code != 423 {
		t.Fatalf("sign-in during lockdown: %d", w.Code)
	}
	if w := call(h, "POST", "/api/pair", "", `{"code":"12345678"}`); w.Code != 423 {
		t.Fatalf("pairing during lockdown: %d", w.Code)
	}
	if w := mcpPost(h, tokGood, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); w.Code != 423 {
		t.Fatalf("MCP during lockdown: %d", w.Code)
	}
	var st map[string]any
	json.Unmarshal(call(h, "GET", "/api/status", "", "").Body.Bytes(), &st)
	if st["lockdown"] == nil {
		t.Fatalf("status: %v", st)
	}

	// another device obeys it as soon as it syncs, and it cannot be removed
	desk.mu.Lock()
	desk.mergeFrom(allRecs(a), "n1")
	locked, sessions := desk.lockedLocked() != nil, len(desk.sessions)
	lr := *desk.db.Recs[rkey("lockdown", orderID(0))]
	desk.mu.Unlock()
	if !locked || sessions != 0 {
		t.Fatalf("desktop: locked %v, sessions %d", locked, sessions)
	}
	del := lr
	del.Del, del.Ver, del.Origin, del.Data = true, lr.Ver+1, "n2", []byte("{}")
	a.mu.Lock()
	a.mergeFrom([]*Record{&del}, "n2")
	still := a.lockedLocked() != nil
	a.mu.Unlock()
	if !still {
		t.Fatal("a device removed the Lockdown")
	}

	// the recovery page: from the internet it counts as off; from the home network it works
	if w := callFrom(h, internetIP, "POST", "/api/recovery/check", "", `{"phrase":"`+f.phrase+`"}`); w.Code != 403 {
		t.Fatalf("recovery from the internet during lockdown: %d %s", w.Code, w.Body)
	}
	out := f.check(t, f.phrase)
	if out["lockdown"] == nil {
		t.Fatalf("check does not mention the lockdown: %v", out)
	}
	next := out["next"].(map[string]any)["phrase"].(string)
	w = call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, next, "master-pass-1", false, []string{"n2"}, nil))
	if w.Code != 200 {
		t.Fatalf("recovery during lockdown: %d %s", w.Code, w.Body)
	}
	if a.locked() {
		t.Fatal("the recovery did not end the Lockdown")
	}
	// the master is signed in on this browser afterwards
	var res map[string]any
	json.Unmarshal(w.Body.Bytes(), &res)
	ck := w.Result().Cookies()
	if res["signedIn"] != true || len(ck) == 0 {
		t.Fatalf("not signed in after the recovery: %v", res)
	}
	r = httptest.NewRequest("GET", "/api/me", nil)
	r.RemoteAddr = "192.168.1.5:5000"
	r.AddCookie(ck[0])
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("session after the recovery: %d %s", w.Code, w.Body)
	}
	// the desktop applies the recovery and is no longer locked either
	desk.mu.Lock()
	desk.mergeFrom(allRecs(a), "n1")
	dl := desk.lockedLocked() != nil
	desk.mu.Unlock()
	if dl {
		t.Fatal("the desktop is still locked after the recovery")
	}
}

func TestLockdownSignedIn(t *testing.T) {
	f := recCluster(t)
	// from the internet, the master signed in
	if w := callFrom(f.h, internetIP, "POST", "/api/lockdown", tokRoot, "{}"); w.Code != 200 {
		t.Fatalf("master from the internet: %d %s", w.Code, w.Body)
	}
	f.a.mu.Lock()
	l := f.a.lockedLocked()
	f.a.mu.Unlock()
	if l == nil || l.How != "account" || l.User != "root" {
		t.Fatalf("lockdown record: %+v", l)
	}
}

func TestLockRate(t *testing.T) {
	ip := "192.168.9.9"
	for i := 0; i < 3; i++ {
		if !lockRate(ip) {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if lockRate(ip) {
		t.Fatal("fourth attempt allowed")
	}
}

// ---------- replacing a lost card ----------

func testCert(t *testing.T) tls.Certificate {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "n1"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, priv.Public(), priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
}

// cardCluster: the recovery cluster, with n1 (the PC) as the Primary Cluster Master.
func cardCluster(t *testing.T) *recFixture {
	f := recCluster(t)
	a := f.a
	a.cert = testCert(t)
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", "n1"))
	n.PubKey = a.myPubKey()
	a.recPut("node", "n1", n, false, "", nil)
	a.mu.Unlock()
	signedPut(t, a, "settings", "site", SiteSettings{WebInternet: true, PushKey: "oldpushkey", RelayOrder: []string{"n1"}}, "root", f.root)
	return f
}

func TestCardReplace(t *testing.T) {
	f := cardCluster(t)
	a, h := f.a, f.h
	a.mu.Lock()
	why1, why2, why3 := a.breakGlassWhyLocked("n1"), a.breakGlassWhyLocked("n2"), a.breakGlassWhyLocked("n3")
	a.mu.Unlock()
	if why1 != "" || !strings.Contains(why2, "laptop") || !strings.Contains(why3, "Primary or Secondary") {
		t.Fatalf("eligibility: %q / %q / %q", why1, why2, why3)
	}
	// from the internet: never
	if w := callFrom(h, internetIP, "POST", "/api/recovery/local/check", "", `{"code":"x"}`); w.Code != 401 {
		t.Fatalf("break-glass from the internet: %d %s", w.Code, w.Body)
	}
	// no code yet, then a wrong one, then the right one
	if w := call(h, "POST", "/api/recovery/local/check", "", `{"code":"AAAA-BBBB-CCCC-DDDD"}`); w.Code != 401 || !strings.Contains(w.Body.String(), "-recover-local") {
		t.Fatalf("no code: %d %s", w.Code, w.Body)
	}
	code, err := newBreakGlassCode(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(h, "POST", "/api/recovery/local/check", "", `{"code":"AAAA-BBBB-CCCC-DDDD"}`); w.Code != 401 {
		t.Fatalf("wrong code: %d", w.Code)
	}
	w := call(h, "POST", "/api/recovery/local/check", "", `{"code":"`+strings.ToLower(code)+`"}`)
	if w.Code != 200 {
		t.Fatalf("right code: %d %s", w.Code, w.Body)
	}
	var chk struct{ Next struct{ Phrase string } }
	json.Unmarshal(w.Body.Bytes(), &chk)
	newCard := chk.Next.Phrase
	w = call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newCard+`"}`)
	if w.Code != 200 {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	var rq struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &rq)
	// the code works once
	if w := call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newRecoveryPhrase()+`"}`); w.Code != 401 {
		t.Fatalf("code used twice: %d", w.Code)
	}
	// waiting: the old card still works, and everyone sees the request
	f.check(t, f.phrase)
	var st map[string]any
	json.Unmarshal(call(h, "GET", "/api/status", "", "").Body.Bytes(), &st)
	if l, _ := st["cardRequests"].([]any); len(l) != 1 {
		t.Fatalf("status lists no request: %v", st)
	}
	// the holder of the current card cancels it
	if w := call(h, "POST", "/api/recovery/cancel", "", `{"id":"`+rq.ID+`","phrase":"`+newRecoveryPhrase()+`"}`); w.Code != 401 {
		t.Fatalf("cancel with a wrong card: %d", w.Code)
	}
	if w := call(h, "POST", "/api/recovery/cancel", "", `{"id":"`+rq.ID+`","phrase":"`+f.phrase+`"}`); w.Code != 200 {
		t.Fatalf("cancel with the card: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	pend := len(a.recov().Pending)
	a.mu.Unlock()
	if pend != 0 {
		t.Fatal("still pending after the cancellation")
	}

	// again, with a short wait: the new card takes over after it
	cardWaitTest = 2 * time.Second
	defer func() { cardWaitTest = 0 }()
	code, _ = newBreakGlassCode(a.dir)
	newCard = newRecoveryPhrase()
	if w := call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newCard+`"}`); w.Code != 200 {
		t.Fatalf("second request: %d %s", w.Code, w.Body)
	}
	desk := f.twin(t, "n3")
	desk.mu.Lock()
	desk.node.CardSeen = nil
	desk.mergeFrom(allRecs(a), "n1")
	desk.mu.Unlock()
	time.Sleep(2100 * time.Millisecond)
	if w := call(h, "POST", "/api/recovery/check", "", `{"phrase":"`+f.phrase+`"}`); w.Code != 401 {
		t.Fatalf("old card after the wait: %d", w.Code)
	}
	out := f.check(t, newCard)
	next := out["next"].(map[string]any)["phrase"].(string)
	if w := call(h, "POST", "/api/recovery/run", "", runBody(newCard, next, "master-pass-1", false, []string{"n2"}, nil)); w.Code != 200 {
		t.Fatalf("recovery with the new card: %d %s", w.Code, w.Body)
	}
	// the desktop, which saw the request a little later, accepts the order too
	time.Sleep(300 * time.Millisecond)
	desk.mu.Lock()
	desk.mergeFrom(allRecs(a), "n1")
	ep := desk.node.Epoch
	desk.mu.Unlock()
	if ep != 1 {
		t.Fatalf("desktop did not follow the recovery made with the replaced card: epoch %d", ep)
	}
}

func TestCardRequestForged(t *testing.T) {
	f := cardCluster(t)
	a := f.a
	cardWaitTest = time.Hour
	defer func() { cardWaitTest = 0 }()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.recov()
	mk := func(node string, sign func([]byte) []byte, tm, eff int64) *Record {
		q := CardReq{V: 1, Site: a.node.SiteID, Epoch: 0, Prev: st.link, NewPub: base64.StdEncoding.EncodeToString(make([]byte, 32)), Node: node, NodeName: node, Time: tm, Effective: eff}
		raw, _ := json.Marshal(q)
		env, _ := json.Marshal(cardEnv{Body: b64(raw), Sig: b64(sign(append([]byte(cardReqDomain), raw...)))})
		return &Record{Kind: "rcard", ID: orderID(0) + "-" + randHex(8), Ver: time.Now().UnixNano(), Origin: node, Data: env}
	}
	now := time.Now().Unix()
	_, other, _ := ed25519.GenerateKey(nil)
	bySelf := func(d []byte) []byte { s, _ := base64.StdEncoding.DecodeString(a.nodeSign(d)); return s }
	byOther := func(d []byte) []byte { return ed25519.Sign(other, d) }
	if err := a.validRec(mk("n2", byOther, now, now+3600), nil); err == nil || !strings.Contains(err.Error(), "laptop") {
		t.Fatalf("the stolen laptop asked for a new card: %v", err)
	}
	if err := a.validRec(mk("n1", byOther, now, now+3600), nil); err == nil {
		t.Fatal("a request in the PC's name with another key was accepted")
	}
	if err := a.validRec(mk("n1", bySelf, now, now+60), nil); err == nil {
		t.Fatal("a request with a short wait was accepted")
	}
	// backdated: it claims to be due already, but every device counts the wait itself
	r := mk("n1", bySelf, now-5*3600, now-3600)
	if err := a.validRec(r, nil); err != nil {
		t.Fatalf("backdated request refused outright: %v", err)
	}
	a.db.Recs[rkey(r.Kind, r.ID)] = r
	a.noteRecStored(r)
	st = a.recov()
	if st.Replaced != nil || len(st.Pending) != 1 {
		t.Fatalf("backdated request took effect at once: replaced %v, pending %d", st.Replaced, len(st.Pending))
	}
	// records are never removed
	del := *r
	del.Del, del.Ver = true, r.Ver+1
	if a.validRec(&del, r) == nil {
		t.Fatal("a request was removed")
	}
}
