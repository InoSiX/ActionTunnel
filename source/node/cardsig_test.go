package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testCertWithKey(t *testing.T, priv crypto.Signer) tls.Certificate {
	t.Helper()
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "n1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, priv.Public(), priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
}

func setAllNodeVersions(t *testing.T, a *App, ver string) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		n.Version = ver
		if err := putNodeAs(a, rr.ID, n); err != nil {
			t.Fatalf("set version %s on %s: %v", ver, rr.ID, err)
		}
	}
}

// putNodeAs writes a node record as that node itself would (a device publishes its own
// record). Caller holds a.mu.
func putNodeAs(a *App, id string, n *NodeRec) error {
	me := a.node.NodeID
	a.node.NodeID = id
	defer func() { a.node.NodeID = me }()
	return a.recPut("node", id, n, false, "", nil)
}

func setNodeKey(t *testing.T, a *App, priv crypto.Signer) {
	t.Helper()
	a.cert = testCertWithKey(t, priv)
	a.mu.Lock()
	defer a.mu.Unlock()
	n := decode[NodeRec](a.recGet("node", "n1"))
	n.PubKey = a.myPubKey()
	if err := a.recPut("node", "n1", n, false, "", nil); err != nil {
		t.Fatalf("set node key: %v", err)
	}
}

func TestCardSigV2KeyTypes(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		priv crypto.Signer
	}{
		{"ecdsa-p256", ecKey},
		{"rsa-2048", rsaKey},
		{"ed25519", edKey},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := cardCluster(t)
			a, h := f.a, f.h
			setNodeKey(t, a, tc.priv)
			setAllNodeVersions(t, a, "0.9.0")

			cardWaitTest = time.Hour
			defer func() { cardWaitTest = 0 }()

			code, err := newBreakGlassCode(a.dir)
			if err != nil {
				t.Fatal(err)
			}
			w := call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newRecoveryPhrase()+`"}`)
			if w.Code != 200 {
				t.Fatalf("request with %s: %d %s", tc.name, w.Code, w.Body)
			}
			var rq struct{ ID string }
			json.Unmarshal(w.Body.Bytes(), &rq)

			a.mu.Lock()
			rec := a.recGet("rcard", rq.ID)
			var q CardReq
			_, sig, err := openCardEnv(rec.Data, &q)
			if err != nil {
				a.mu.Unlock()
				t.Fatalf("openCardEnv: %v", err)
			}
			if q.V != 2 {
				a.mu.Unlock()
				t.Fatalf("expected V=2, got %d", q.V)
			}

			// Tampering with fields beyond the first 16 bytes of JSON must be rejected.
			tamper := func(label string, mutate func(*CardReq)) {
				t.Helper()
				bad := q
				mutate(&bad)
				badRaw, _ := json.Marshal(bad)
				badEnv, _ := json.Marshal(cardEnv{Body: b64(badRaw), Sig: b64(sig)})
				badRec := &Record{Kind: "rcard", ID: orderID(bad.Epoch) + "-" + randHex(8), Ver: time.Now().UnixNano(), Origin: "n1", Data: badEnv}
				if err := a.validRec(badRec, nil); err == nil {
					t.Fatalf("%s: tampered %s was accepted", tc.name, label)
				}
			}
			tamper("NewPub", func(c *CardReq) {
				pk, _, _ := ed25519.GenerateKey(rand.Reader)
				c.NewPub = b64(pk)
			})
			tamper("Effective", func(c *CardReq) {
				c.Effective += 12345
			})
			tamper("Time", func(c *CardReq) {
				c.Time += 1
				c.Effective += 1
			})
			badEpoch := q
			badEpoch.Epoch = q.Epoch + 1
			badEpochRaw, _ := json.Marshal(badEpoch)
			if a.nodeSigOK(q.Node, append([]byte(cardReqDomain), badEpochRaw...), sig, true) {
				a.mu.Unlock()
				t.Fatalf("%s: tampered Epoch passed V=2 signature check", tc.name)
			}
			a.mu.Unlock()

			// Node-signed V=2 cancellation round trip
			code, err = newBreakGlassCode(a.dir)
			if err != nil {
				t.Fatal(err)
			}
			w = call(h, "POST", "/api/recovery/cancel", "", `{"id":"`+rq.ID+`","code":"`+code+`"}`)
			if w.Code != 200 {
				t.Fatalf("cancel with %s: %d %s", tc.name, w.Code, w.Body)
			}
			a.mu.Lock()
			crec := a.recGet("rcardx", rq.ID)
			var x CardCancel
			_, csig, err := openCardEnv(crec.Data, &x)
			if err != nil || x.V != 2 || x.By != "node" {
				a.mu.Unlock()
				t.Fatalf("cancel record: err=%v x=%+v", err, x)
			}
			// Tampering with cancel Time (past byte 16) must be rejected.
			badX := x
			badX.Time += 10
			badXRaw, _ := json.Marshal(badX)
			badXEnv, _ := json.Marshal(cardEnv{Body: b64(badXRaw), Sig: b64(csig)})
			badXRec := &Record{Kind: "rcardx", ID: rq.ID, Ver: time.Now().UnixNano(), Origin: "n1", Data: badXEnv}
			if err := a.validCardRec(badXRec, nil); err == nil {
				a.mu.Unlock()
				t.Fatalf("%s: tampered V=2 cancel was accepted", tc.name)
			}
			a.mu.Unlock()
		})
	}
}

func TestCardSigV1VersionGate(t *testing.T) {
	f := cardCluster(t)
	a := f.a
	setAllNodeVersions(t, a, "0.9.0")
	cardWaitTest = time.Hour
	defer func() { cardWaitTest = 0 }()

	a.mu.Lock()
	st := a.recov()
	now := time.Now().Unix()
	q := CardReq{V: 1, Site: a.node.SiteID, Epoch: 0, Prev: st.link, NewPub: b64(make([]byte, 32)), Node: "n1", NodeName: "PC", Time: now, Effective: now + 3600}
	raw, _ := json.Marshal(q)
	sig, _ := base64.StdEncoding.DecodeString(a.nodeSign(append([]byte(cardReqDomain), raw...)))
	env, _ := json.Marshal(cardEnv{Body: b64(raw), Sig: b64(sig)})
	reqRec := &Record{Kind: "rcard", ID: orderID(0) + "-" + randHex(8), Ver: time.Now().UnixNano(), Origin: "n1", Data: env}

	// All nodes are 0.9.0: V=1 must be rejected.
	if err := a.validRec(reqRec, nil); err == nil {
		a.mu.Unlock()
		t.Fatal("V=1 rcard accepted when all nodes are 0.9.0")
	}

	// Downgrade one non-deleted node to 0.8.9: V=1 is now accepted.
	n3 := decode[NodeRec](a.recGet("node", "n3"))
	n3.Version = "0.8.9"
	putNodeAs(a, "n3", n3)
	if err := a.validRec(reqRec, nil); err != nil {
		a.mu.Unlock()
		t.Fatalf("V=1 rcard rejected while 0.8.9 peer exists: %v", err)
	}

	// Delete the 0.8.9 node: V=1 must be rejected again.
	a.recPut("node", "n3", struct{}{}, true, "root", f.root)
	if err := a.validRec(reqRec, nil); err == nil {
		a.mu.Unlock()
		t.Fatal("V=1 rcard accepted after 0.8.9 peer was deleted")
	}
	a.mu.Unlock()
}

func TestCardSigSignerVersionChoice(t *testing.T) {
	f := cardCluster(t)
	a, h := f.a, f.h
	setAllNodeVersions(t, a, "0.9.0")
	cardWaitTest = time.Hour
	defer func() { cardWaitTest = 0 }()

	// With an 0.8.9 peer present, signer writes V=1.
	a.mu.Lock()
	n3 := decode[NodeRec](a.recGet("node", "n3"))
	n3.Version = "0.8.9"
	putNodeAs(a, "n3", n3)
	a.mu.Unlock()

	code, _ := newBreakGlassCode(a.dir)
	w := call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newRecoveryPhrase()+`"}`)
	if w.Code != 200 {
		t.Fatalf("v1 request: %d %s", w.Code, w.Body)
	}
	var rq1 struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &rq1)
	a.mu.Lock()
	var q1 CardReq
	openCardEnv(a.recGet("rcard", rq1.ID).Data, &q1)
	a.mu.Unlock()
	if q1.V != 1 {
		t.Fatalf("expected signer to pick V=1 with 0.8.9 peer, got %d", q1.V)
	}
	// Cancel by card while 0.8.9 peer exists -> V=1.
	w = call(h, "POST", "/api/recovery/cancel", "", `{"id":"`+rq1.ID+`","phrase":"`+f.phrase+`"}`)
	if w.Code != 200 {
		t.Fatalf("v1 cancel: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	var x1 CardCancel
	openCardEnv(a.recGet("rcardx", rq1.ID).Data, &x1)
	a.mu.Unlock()
	if x1.V != 1 {
		t.Fatalf("expected cancel V=1 with 0.8.9 peer, got %d", x1.V)
	}

	// Upgrade n3 to 0.9.0: signer now picks V=2.
	setAllNodeVersions(t, a, "0.9.0")
	code, _ = newBreakGlassCode(a.dir)
	w = call(h, "POST", "/api/recovery/local/request", "", `{"code":"`+code+`","newPhrase":"`+newRecoveryPhrase()+`"}`)
	if w.Code != 200 {
		t.Fatalf("v2 request: %d %s", w.Code, w.Body)
	}
	var rq2 struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &rq2)
	a.mu.Lock()
	var q2 CardReq
	openCardEnv(a.recGet("rcard", rq2.ID).Data, &q2)
	a.mu.Unlock()
	if q2.V != 2 {
		t.Fatalf("expected signer to pick V=2 when all nodes >= 0.9.0, got %d", q2.V)
	}
	w = call(h, "POST", "/api/recovery/cancel", "", `{"id":"`+rq2.ID+`","phrase":"`+f.phrase+`"}`)
	if w.Code != 200 {
		t.Fatalf("v2 cancel: %d %s", w.Code, w.Body)
	}
	a.mu.Lock()
	var x2 CardCancel
	openCardEnv(a.recGet("rcardx", rq2.ID).Data, &x2)
	a.mu.Unlock()
	if x2.V != 2 {
		t.Fatalf("expected cancel V=2 when all nodes >= 0.9.0, got %d", x2.V)
	}
}

func TestLockdownWithoutRecoveryCard(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	// Remove the recovery key so the cluster has no recovery card configured.
	a.mu.Lock()
	delete(a.db.Recs, rkey("rkey", "root"))
	a.rc = nil
	a.mu.Unlock()

	// Unauthenticated LAN lockdown must be refused.
	w := callFrom(h, "192.168.40.1", "POST", "/api/lockdown", "", "{}")
	if w.Code != 409 || !strings.Contains(w.Body.String(), "set up a recovery card first") {
		t.Fatalf("unauthenticated LAN lockdown without card: %d %s", w.Code, w.Body)
	}
	if a.locked() {
		t.Fatal("cluster locked by unauthenticated LAN request without recovery card")
	}

	// Signed-in master can still lock down.
	w = callFrom(h, "192.168.40.1", "POST", "/api/lockdown", tokRoot, "{}")
	if w.Code != 200 || !a.locked() {
		t.Fatalf("signed-in master lockdown without card: %d %s", w.Code, w.Body)
	}
}

func TestBreakGlassPermissionsAndSingleUse(t *testing.T) {
	f := cardCluster(t)
	a := f.a
	code, err := newBreakGlassCode(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(a.dir, breakGlassFile))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600, got %o", st.Mode().Perm())
		}
	}

	// Concurrent consume attempts must succeed at most once.
	const n = 8
	var okCount atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "/api/recovery/local/request", nil)
			r.RemoteAddr = "192.168.41.1:5000"
			<-start
			if a.breakGlassOK(r, code, true) == nil {
				okCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 successful consume, got %d", okCount.Load())
	}
}

func TestLockdownPeerAndPreAuthEndpoints(t *testing.T) {
	f := cardCluster(t)
	a, h := f.a, f.h
	if len(a.node.SiteKey) == 0 {
		a.node.SiteKey = make([]byte, 32)
		rand.Read(a.node.SiteKey)
	}
	// Set up peer n3 with its own cert key so it can make authenticated peer calls.
	_, n3Priv, _ := ed25519.GenerateKey(rand.Reader)
	n3App := f.twin(t, "n3")
	n3App.cert = testCertWithKey(t, n3Priv)
	a.mu.Lock()
	n3 := decode[NodeRec](a.recGet("node", "n3"))
	n3.PubKey = n3App.myPubKey()
	putNodeAs(a, "n3", n3)
	a.mu.Unlock()

	// Behind-epoch peer calling /api/peer/hop must get 409.
	a.mu.Lock()
	a.node.Epoch = 1
	a.mu.Unlock()
	req := httptest.NewRequest("GET", "/api/peer/hop?to=n2", nil)
	req.RemoteAddr = "192.168.42.2:5000"
	n3App.signPeer(req) // n3App is still at epoch 0
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatalf("behind-epoch peer hop: %d %s", w.Code, w.Body)
	}

	// Restore epoch 0 and enter Lockdown.
	a.mu.Lock()
	a.node.Epoch = 0
	a.mu.Unlock()
	if w := callFrom(h, "192.168.42.1", "POST", "/api/lockdown", tokRoot, "{}"); w.Code != 200 {
		t.Fatalf("lockdown: %d %s", w.Code, w.Body)
	}

	// /api/peer/hop refused while locked down.
	req = httptest.NewRequest("GET", "/api/peer/hop?to=n2", nil)
	req.RemoteAddr = "192.168.42.2:5000"
	n3App.signPeer(req)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 423 {
		t.Fatalf("peer hop during lockdown: %d %s", w.Code, w.Body)
	}

	// /api/site/admit, /api/account/reset, /api/push/send all refused while locked down.
	for _, path := range []string{"/api/site/admit", "/api/account/reset", "/api/push/send"} {
		if w := callFrom(h, "192.168.42.1", "POST", path, "", "{}"); w.Code != 423 {
			t.Fatalf("%s during lockdown: %d %s", path, w.Code, w.Body)
		}
	}

	// Web UI relay refuses both new tickets and existing sessions while locked down.
	wui.Lock()
	wui.tickets["tk1"] = wuiTicket{target: "http://127.0.0.1:5000", expires: time.Now().Add(time.Hour)}
	wui.sessions["sid1"] = wuiTicket{target: "http://127.0.0.1:5000", expires: time.Now().Add(time.Hour)}
	wui.Unlock()
	t.Cleanup(func() {
		wui.Lock()
		delete(wui.tickets, "tk1")
		delete(wui.sessions, "sid1")
		wui.Unlock()
	})
	rOpen := httptest.NewRequest("GET", "/__at/open?t=tk1", nil)
	wOpen := httptest.NewRecorder()
	a.serveWebUIRelay(wOpen, rOpen)
	if wOpen.Code != 423 {
		t.Fatalf("webui relay open during lockdown: %d %s", wOpen.Code, wOpen.Body)
	}
	rSess := httptest.NewRequest("GET", "/", nil)
	rSess.AddCookie(&http.Cookie{Name: wuiCookie, Value: "sid1"})
	wSess := httptest.NewRecorder()
	a.serveWebUIRelay(wSess, rSess)
	if wSess.Code != 423 {
		t.Fatalf("webui relay session during lockdown: %d %s", wSess.Code, wSess.Body)
	}
}

func TestSiteSessionIDHashedAndRevoke(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	victimTok := strings.Repeat("c3", 32)
	a.mu.Lock()
	a.sessions[victimTok] = &Session{Token: victimTok, User: "alice", Kind: "web", Exp: time.Now().Add(time.Hour), Created: time.Now()}
	a.mu.Unlock()

	w := call(h, "GET", "/api/site", tokRoot, "")
	if w.Code != 200 {
		t.Fatalf("site: %d %s", w.Code, w.Body)
	}
	var out struct {
		WebSessions []struct {
			ID   string `json:"id"`
			User string `json:"user"`
		} `json:"webSessions"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	wantID := sessID(victimTok)
	found := false
	for _, s := range out.WebSessions {
		if s.ID == victimTok[:12] {
			t.Fatalf("hSite leaked raw session token prefix %q", s.ID)
		}
		if s.ID == wantID && s.User == "alice" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected hashed session id %q in webSessions: %+v", wantID, out.WebSessions)
	}

	// Revoking by raw token prefix must not delete the session.
	call(h, "POST", "/api/devices/revoke", tokRoot, `{"session":"`+victimTok[:12]+`"}`)
	a.mu.Lock()
	_, stillThere := a.sessions[victimTok]
	a.mu.Unlock()
	if !stillThere {
		t.Fatal("raw token prefix revoked the session")
	}

	// Revoking by hashed sessID must delete the session.
	call(h, "POST", "/api/devices/revoke", tokRoot, `{"session":"`+wantID+`"}`)
	a.mu.Lock()
	_, stillThere = a.sessions[victimTok]
	a.mu.Unlock()
	if stillThere {
		t.Fatal("hashed sessID did not revoke the session")
	}
}

func TestExternalPushKeyRecoveryText(t *testing.T) {
	f := recCluster(t)
	a := f.a
	signedPut(t, a, "settings", "site", SiteSettings{PushMode: "external", PushKey: "extkey"}, "root", f.root)
	a.mu.Lock()
	secs := a.externalSecretsLocked()
	a.mu.Unlock()
	for _, s := range secs {
		if s.What == "Your push server" {
			if strings.Contains(strings.ToLower(s.Do), "gave the cluster a new push key") {
				t.Fatalf("external push text still claims key was rotated: %q", s.Do)
			}
			if !strings.Contains(strings.ToLower(s.Do), "by hand") {
				t.Fatalf("external push text should tell user to change key by hand: %q", s.Do)
			}
			return
		}
	}
	t.Fatal("expected external push server entry in externalSecretsLocked")
}

func TestAuthThrottlingAndOracles(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	signedPut(t, a, "settings", "site", SiteSettings{WebInternet: true, LockoutN: 3, PushKey: "oldpushkey"}, "root", f.root)

	// hAccountRequest: repeated taken-username failures trigger per-IP throttle.
	for i := 0; i < 3; i++ {
		w := callFrom(h, "192.168.50.2", "POST", "/api/account/request", "", `{"user":"alice","password":"some-password-1"}`)
		if w.Code != 409 {
			t.Fatalf("account request try %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if w := callFrom(h, "192.168.50.2", "POST", "/api/account/request", "", `{"user":"brandnew","password":"some-password-1"}`); w.Code != 429 {
		t.Fatalf("expected 429 throttle on hAccountRequest, got %d %s", w.Code, w.Body)
	}

	// hLoginQR: repeated invalid QR logins trigger per-IP throttle.
	for i := 0; i < 3; i++ {
		w := callFrom(h, "192.168.50.3", "POST", "/api/login/qr", "", `{"code":"sq-bad.secret"}`)
		if w.Code != 401 {
			t.Fatalf("login qr try %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if w := callFrom(h, "192.168.50.3", "POST", "/api/login/qr", "", `{"code":"sq-bad.secret"}`); w.Code != 429 {
		t.Fatalf("expected 429 throttle on hLoginQR, got %d %s", w.Code, w.Body)
	}

	// hRecoveryRun: wrong phrase is rejected before checking master password, and wrong master password counts toward throttle.
	wBadPhrase := callFrom(h, "192.168.50.4", "POST", "/api/recovery/run", "", runBody(newRecoveryPhrase(), newRecoveryPhrase(), "wrong-pw", false, nil, nil))
	if wBadPhrase.Code != 401 || strings.Contains(wBadPhrase.Body.String(), "master password") {
		t.Fatalf("wrong phrase checked password first: %d %s", wBadPhrase.Code, wBadPhrase.Body)
	}
	for i := 0; i < 4; i++ {
		w := callFrom(h, "192.168.50.4", "POST", "/api/recovery/run", "", runBody(f.phrase, newRecoveryPhrase(), "wrong-pw", false, nil, nil))
		if w.Code != 401 {
			t.Fatalf("wrong master pw try %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if w := callFrom(h, "192.168.50.4", "POST", "/api/recovery/run", "", runBody(f.phrase, newRecoveryPhrase(), "master-pass-1", false, nil, nil)); w.Code != 429 {
		t.Fatalf("expected 429 throttle after wrong recovery attempts, got %d %s", w.Code, w.Body)
	}
}

func TestMumbleDisplayAndKickIsolation(t *testing.T) {
	f := recCluster(t)
	a := f.a
	if len(a.node.SiteKey) == 0 {
		a.node.SiteKey = make([]byte, 32)
		rand.Read(a.node.SiteKey)
	}
	ms := newMumbleServer(a)

	// at1 ticket for alice attempting to spoof root@PC
	at1 := mumbleTicket(a.node.SiteKey, "alice", "PC")
	user, disp, err := ms.authenticate("root@PC", at1, "192.168.51.1")
	if err != nil || !strings.EqualFold(user, "alice") || disp != "alice@PC" {
		t.Fatalf("at1 spoof: user=%q disp=%q err=%v", user, disp, err)
	}

	// at2 ticket for alice attempting to spoof root
	at2 := mumlaTicketV2(a.node.SiteKey, "alice", "ph1", time.Now().Add(time.Hour).Unix())
	user, disp, err = ms.authenticate("root", at2, "192.168.51.1")
	if err != nil || !strings.EqualFold(user, "alice") || !strings.HasPrefix(disp, "alice") {
		t.Fatalf("at2 spoof: user=%q disp=%q err=%v", user, disp, err)
	}

	// Password auth for alice attempting to spoof root@Desktop
	user, disp, err = ms.authenticate("root@Desktop", "alice:old-password-1", "192.168.51.1")
	if err != nil || !strings.EqualFold(user, "alice") || disp != "alice@Desktop" {
		t.Fatalf("password spoof: user=%q disp=%q err=%v", user, disp, err)
	}

	// Guest voice still works.
	guestMu.Lock()
	g := voiceGuest{ID: "g1", Hash: "unused", Exp: time.Now().Add(time.Hour).Unix(), By: "alice"}
	if err := a.guestsSaveLocked([]voiceGuest{g}); err != nil {
		guestMu.Unlock()
		t.Fatal(err)
	}
	guestMu.Unlock()
	gt := guestTicket(a.node.SiteKey, g.ID, g.Exp)
	user, disp, err = ms.authenticate("Friend", gt, "192.168.51.2")
	if err != nil || user != "guest:g1" || disp != "Friend (guest)" {
		t.Fatalf("guest auth: user=%q disp=%q err=%v", user, disp, err)
	}

	// serve() must not kick root when alice connects, and must kick alice's own earlier session on reconnect.
	connect := func(name, pass string) (net.Conn, <-chan struct{}) {
		sc, cc := net.Pipe()
		done := make(chan struct{})
		go ms.serve(sc)
		cc.Write(mframe(mAuthenticate, pbuf{}.str(1, name).str(2, pass)))
		go func() {
			io.Copy(io.Discard, cc)
			close(done)
		}()
		return cc, done
	}
	rootConn, rootDone := connect("root@PC", mumbleTicket(a.node.SiteKey, "root", "PC"))
	defer rootConn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for ms.count() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	aliceConn1, aliceDone1 := connect("root@PC", mumbleTicket(a.node.SiteKey, "alice", "PC"))
	defer aliceConn1.Close()
	for ms.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-rootDone:
		t.Fatal("alice kicked root's voice session")
	default:
	}
	aliceConn2, _ := connect("alice@PC", mumbleTicket(a.node.SiteKey, "alice", "PC"))
	defer aliceConn2.Close()
	select {
	case <-aliceDone1:
	case <-time.After(2 * time.Second):
		t.Fatal("alice's own reconnect did not replace her earlier session")
	}
}

func TestLoginDeviceClampsQRUntil(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h

	// Create a 10-minute login QR code for alice, valid for 24h.
	now := time.Now()
	qid, secret := "sq-clamp1", "secretvalue1234567890"
	loginSec := int64(600)
	exp := now.Add(24 * time.Hour)
	certExp := exp.Add(time.Duration(loginSec) * time.Second)
	dpriv, cert := newDelegationL("alice", "root", f.root, certExp, qid, loginSec)
	rec := SigninQRRec{
		User: "alice", By: "root", Created: now.Unix(), Exp: exp.Unix(), Login: loginSec,
		Hash: sqHash(qid, secret), Cert: cert,
		Sealed: b64(seal(sqKey(qid, secret), dpriv)),
	}
	signedPut(t, a, "signinqr", qid, rec, "root", f.root)

	doDeviceLogin := func(until int64) *Session {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"user":  "alice",
			"seed":  b64(dpriv.Seed()),
			"cert":  cert,
			"until": until,
		})
		r := httptest.NewRequest("POST", "/api/login/device", strings.NewReader(string(body)))
		r.RemoteAddr = "192.168.52.1:5000"
		r.Header.Set("X-AT-Device", "ph1:phonesecret")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("login/device (until=%d): %d %s", until, w.Code, w.Body)
		}
		var out struct{ Token string }
		json.Unmarshal(w.Body.Bytes(), &out)
		a.mu.Lock()
		s := a.sessions[out.Token]
		a.mu.Unlock()
		return s
	}

	// Client supplies a far-future Until: clamped to the latest end the signed certificate allows.
	farFuture := now.AddDate(5, 0, 0).Unix()
	s1 := doDeviceLogin(farFuture)
	if s1.Until.IsZero() || s1.Until.Unix() > certExp.Unix() || s1.Exp.Unix() > certExp.Unix() {
		t.Fatalf("far-future until not clamped: until=%v exp=%v max=%v", s1.Until, s1.Exp, certExp)
	}
	// Client omits Until (0): the session still ends by then.
	s2 := doDeviceLogin(0)
	if s2.Until.IsZero() || s2.Until.Unix() > certExp.Unix() {
		t.Fatalf("omitted until not clamped: until=%v max=%v", s2.Until, certExp)
	}
	// A client's own, earlier end is kept.
	own := now.Add(5 * time.Minute).Unix()
	if s3 := doDeviceLogin(own); s3.Until.Unix() != own {
		t.Fatalf("own end not kept: %v", s3.Until)
	}
}

func TestShellAuditAndLockdown(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h

	// Grant alice scripts.edit so she can use a shell.
	a.mu.Lock()
	al := a.userRec("alice")
	a.mu.Unlock()
	al.Perms = map[string][]string{"scripts.edit": {"*"}}
	signedPut(t, a, "user", "alice", al, "root", f.root)

	pr, pw := io.Pipe()
	go io.Copy(io.Discard, pr)
	defer pw.Close()

	sid := "sh-test-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	s := &shellSess{id: sid, user: "alice", kind: "sh", stdin: pw, wake: make(chan struct{}), used: time.Now()}
	shells.Store(sid, s)
	t.Cleanup(func() { shells.Delete(sid) })

	// Write a secret line and verify audit.log records activity without the typed text.
	w := call(h, "POST", "/api/shell/write", tokGood, `{"id":"`+sid+`","data":"export DB_PASS=super-secret-xyz\n"}`)
	if w.Code != 200 {
		t.Fatalf("shell write: %d %s", w.Code, w.Body)
	}
	auditPath := filepath.Join(a.dir, "audit.log")
	var auditBytes []byte
	for i := 0; i < 40; i++ {
		if b, err := os.ReadFile(auditPath); err == nil && strings.Contains(string(b), `"action":"shell"`) {
			auditBytes = b
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !strings.Contains(string(auditBytes), "input sent") {
		t.Fatalf("expected shell input audit entry, got: %s", string(auditBytes))
	}
	if strings.Contains(string(auditBytes), "super-secret-xyz") || strings.Contains(string(auditBytes), "DB_PASS") {
		t.Fatalf("shell input text leaked to audit.log: %s", string(auditBytes))
	}

	// Revoking scripts.edit must block shellGet for alice.
	al.Perms = map[string][]string{}
	signedPut(t, a, "user", "alice", al, "root", f.root)
	a.mu.Lock()
	alCur := a.userRec("alice")
	a.mu.Unlock()
	if _, err := a.shellGet(&Ctx{U: alCur, Name: "alice"}, sid); !errors.Is(err, errShellDenied) {
		t.Fatalf("expected errShellDenied after permission revoked, got %v", err)
	}

	// Lockdown must close open shells and refuse shellGet even for master.
	if w := callFrom(h, "192.168.53.1", "POST", "/api/lockdown", tokRoot, "{}"); w.Code != 200 {
		t.Fatalf("lockdown: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := shells.Load(sid); !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := shells.Load(sid); ok {
		t.Fatal("open shell survived Lockdown")
	}
	a.mu.Lock()
	rootCur := a.userRec("root")
	a.mu.Unlock()
	if _, err := a.shellGet(&Ctx{U: rootCur, Name: "root"}, sid); !errors.Is(err, errShellLocked) {
		t.Fatalf("expected errShellLocked during lockdown, got %v", err)
	}
}
