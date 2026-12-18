package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// freshGuard gives the process a new flood guard on a fake clock.
func freshGuard(t *testing.T) (*floodGuard, *time.Time) {
	t.Helper()
	fgOnce.Do(func() {})
	now := time.Unix(1_800_000_000, 0)
	fgOne = newFloodGuard()
	fgOne.now = func() time.Time { return now }
	t.Cleanup(func() { fgOne = newFloodGuard() })
	return fgOne, &now
}

func TestFloodGuardLimits(t *testing.T) {
	g, now := freshGuard(t)
	// home network, VPN and loopback are never limited
	for i := 0; i < 500; i++ {
		if !g.allowConn("192.168.1.5") || !g.allowConn("100.88.0.2") || !g.allowReq("127.0.0.1") {
			t.Fatal("private address limited")
		}
	}
	// open connections per internet address
	ip := "203.0.113.7"
	for i := 0; i < fgOpenPerIP; i++ {
		if !g.allowConn(ip) {
			t.Fatalf("connection %d refused", i)
		}
	}
	if g.allowConn(ip) {
		t.Fatal("connection over the per-address limit accepted")
	}
	g.doneConn(ip)
	if !g.allowConn(ip) {
		t.Fatal("closed connection not given back")
	}
	// request budget: the burst, then refusals, then refill
	ip2 := "198.51.100.3"
	for i := 0; i < int(fgReqBurst); i++ {
		if !g.allowReq(ip2) {
			t.Fatalf("request %d refused inside the burst", i)
		}
	}
	if g.allowReq(ip2) {
		t.Fatal("request over the burst accepted")
	}
	*now = now.Add(time.Second)
	if !g.allowReq(ip2) {
		t.Fatal("budget did not refill")
	}
}

func TestFloodGuardBlockAndAttack(t *testing.T) {
	g, now := freshGuard(t)
	attacked := make(chan string, 1)
	g.onAttack = func(r string) { attacked <- r }
	// an address that keeps hammering is blocked for fgBlockFor, even for new connections
	ip := "203.0.113.50"
	for i := 0; i < int(fgReqBurst)+fgStrikes; i++ {
		g.allowReq(ip)
	}
	if g.allowConn(ip) {
		t.Fatal("blocked address connected")
	}
	*now = now.Add(fgBlockFor + time.Second)
	if !g.allowConn(ip) {
		t.Fatal("block did not end")
	}
	g.doneConn(ip)
	// many addresses blocked in ten minutes = attack mode
	if g.strict("203.0.113.99") {
		t.Fatal("strict before any attack")
	}
	for n := 0; n < fgAttackBlocked; n++ {
		bot := "198.18.0." + itoa(n+1)
		for i := 0; i < int(fgReqBurst)+fgStrikes; i++ {
			g.allowReq(bot)
		}
	}
	select {
	case <-attacked:
	case <-time.After(2 * time.Second):
		t.Fatal("attack mode did not start")
	}
	if !g.strict("203.0.113.99") {
		t.Fatal("unknown address not strict in attack mode")
	}
	g.markGood("203.0.113.100")
	if g.strict("203.0.113.100") || g.strict("192.168.1.9") {
		t.Fatal("signed-in or home address strict in attack mode")
	}
	// strict limits for unknown addresses
	for i := 0; i < fgOpenPerIPHot; i++ {
		g.allowConn("203.0.113.101")
	}
	if g.allowConn("203.0.113.101") {
		t.Fatal("hot per-address limit not applied")
	}
	// attack mode ends by itself
	*now = now.Add(fgAttackFor + time.Minute)
	if g.strict("203.0.113.99") {
		t.Fatal("attack mode did not end")
	}
}

func TestFloodGuardTableFull(t *testing.T) {
	g, _ := freshGuard(t)
	for n := 0; n < fgTrackMax; n++ {
		g.allowConn("10.0.0.1") // private: not tracked
		g.ips["t"+itoa(n)] = &fgIP{open: 1, last: g.now()}
	}
	g.markGood("203.0.113.5")
	if g.allowConn("203.0.113.4") {
		t.Fatal("new address accepted with the table full")
	}
	if !g.allowConn("203.0.113.5") {
		t.Fatal("signed-in address refused with the table full")
	}
	if !g.hotLocked(g.now()) {
		t.Fatal("full table did not start attack mode")
	}
}

// In attack mode, password sign-in and guest doors are paused for unknown internet
// addresses; signed-in calls, paired-device sign-in and the plain page still work.
func TestFloodGuardHTTP(t *testing.T) {
	a, h, _ := loginTestApp(t)
	g, _ := freshGuard(t)
	fh := a.floodWrap(h)
	do := func(method, path, ip, tok string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.RemoteAddr = ip + ":4000"
		r.Header.Set("X-AT", "1")
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		fh.ServeHTTP(w, r)
		return w
	}
	if w := do("POST", "/api/login", "203.0.113.20", ""); w.Code == 503 {
		t.Fatal("paused outside an attack")
	}
	g.mu.Lock()
	g.attackLocked(g.now(), "test")
	g.mu.Unlock()
	if w := do("POST", "/api/login", "203.0.113.21", ""); w.Code != 503 {
		t.Fatalf("password sign-in not paused: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/guest/watch", "203.0.113.21", ""); w.Code != 503 {
		t.Fatalf("guest link not paused: %d", w.Code)
	}
	if w := do("POST", "/api/login", "192.168.1.30", ""); w.Code == 503 {
		t.Fatal("home network paused")
	}
	if w := do("POST", "/api/login/device", "203.0.113.21", ""); w.Code == 503 {
		t.Fatal("paired-device sign-in paused")
	}
	if w := do("GET", "/", "203.0.113.21", ""); w.Code == 503 { // (403 here: this test cluster keeps the web page off the internet)
		t.Fatalf("plain page: %d", w.Code)
	}
	if w := do("GET", "/api/me", "203.0.113.22", tokRoot); w.Code == 503 {
		t.Fatalf("signed-in call paused: %d %s", w.Code, w.Body)
	}
	// that address is now known: its sign-in page works too
	if w := do("POST", "/api/login", "203.0.113.22", ""); w.Code == 503 {
		t.Fatal("known address paused")
	}
	// request budget: 429 once spent
	code := 0
	for i := 0; i < 100 && code != 429; i++ {
		code = do("GET", "/", "203.0.113.23", "").Code
	}
	if code != 429 {
		t.Fatal("no 429 in attack mode")
	}
	// status and ending attack mode
	if w := call(a.floodWrap(h), "GET", "/api/floodguard", tokRoot, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"attack":true`) {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/floodguard/end", tokRoot, "{}"); w.Code != 200 {
		t.Fatalf("end: %d %s", w.Code, w.Body)
	}
	if g.strict("203.0.113.21") {
		t.Fatal("attack mode not ended")
	}
}

func TestFloodRecords(t *testing.T) {
	a, _, _ := loginTestApp(t)
	g, _ := freshGuard(t)
	g.now = time.Now
	self := a.node.NodeID
	if err := a.validRec(&Record{Kind: "flood", ID: "other", Origin: self, Data: []byte(`{"until":1}`)}, nil); err == nil {
		t.Fatal("record for another device accepted")
	}
	if err := a.validRec(&Record{Kind: "flood", ID: self, Origin: self, Data: []byte(`{"until":99999999999}`)}, nil); err == nil {
		t.Fatal("endless attack record accepted")
	}
	// attack mode writes the record and the queued 12 h blocks
	g.mu.Lock()
	g.attackLocked(g.now(), "test")
	g.toBan = []string{"203.0.113.77"}
	g.mu.Unlock()
	a.floodTick(g)
	a.mu.Lock()
	rec, ban := a.recGet("flood", self), decode[ipBanRec](a.recGet("ipban", "203.0.113.77"))
	a.mu.Unlock()
	if rec == nil || ban == nil || ban.Why != "flood" {
		t.Fatalf("records not written: %v %v", rec, ban)
	}
	a.floodTick(g)
	if !g.cluster["203.0.113.77"] || g.allowConn("203.0.113.77") {
		t.Fatal("cluster block not applied")
	}
	// another device in attack mode makes this one strict
	g2 := newFloodGuard()
	a.mu.Lock()
	a.db.Recs[rkey("flood", "peer1")] = &Record{Kind: "flood", ID: "peer1", Origin: "peer1", Ver: 1, Data: []byte(fmt.Sprintf(`{"node":"NAS","until":%d}`, time.Now().Add(time.Hour).Unix()))}
	a.mu.Unlock()
	a.floodTick(g2)
	if !g2.strict("203.0.113.1") {
		t.Fatal("other device's attack ignored")
	}
}
