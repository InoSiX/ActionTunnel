package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// The Secondary watches the Primary's front door at its home address, takes the port after
// 3 missed answers, hands it back after a minute of answers, and only the Secondary gets the
// certificate copy.
func TestFrontDoorHandoff(t *testing.T) {
	f := recCluster(t) // n1 (this device), n2 laptop, n3 desktop
	a := f.a
	var up atomic.Bool
	up.Store(true)
	prim := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			http.Error(w, "down", 503)
			return
		}
		io.WriteString(w, `{"node":"n4"}`)
	}))
	defer prim.Close()
	_, ps, _ := net.SplitHostPort(prim.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	a.mu.Lock()
	a.recPut("node", "n4", NodeRec{Name: "Server", Kind: "node", CertFP: "EEFF", Port: port - 5, Nets: []ifInfo{{IP: "127.0.0.1", Mask: 8}}}, false, "", nil)
	st := a.settings()
	st.RelayOrder = []string{"n4", "n1"} // the desktop is the Primary, this device the Secondary
	a.recPut("settings", "site", st, false, "root", f.root)
	a.recPut("settings", "frontdoor", FrontDoorCfg{On: true, Cert: "self"}, false, "root", f.root)
	c := a.frontDoorCfgLocked()
	if p, s := a.frontDoorRolesLocked(c); p != "n4" || s != "n1" {
		a.mu.Unlock()
		t.Fatalf("roles %s %s", p, s)
	}
	holds := func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.frontDoorHoldsLocked(a.frontDoorCfgLocked()) }
	a.mu.Unlock()
	fdHand.mu.Lock()
	fdHand.active, fdHand.misses, fdHand.upSince = false, 0, time.Time{}
	fdHand.mu.Unlock()

	a.frontDoorHandoffRound()
	if holds() {
		t.Fatal("took the port while the Primary answers")
	}
	up.Store(false)
	for i := 0; i < fdMissesTake-1; i++ {
		a.frontDoorHandoffRound()
	}
	if holds() {
		t.Fatal("took the port too soon")
	}
	a.frontDoorHandoffRound()
	if !holds() {
		t.Fatal("did not take the port after 3 missed answers")
	}
	if !a.frontDoorStealable(net.JoinHostPort("127.0.0.1", ps)) {
		t.Fatal("the dead Primary's mapping is not taken over")
	}
	up.Store(true)
	if a.frontDoorStealable(net.JoinHostPort("127.0.0.1", ps)) || a.frontDoorStealable("192.168.9.9:1") {
		t.Fatal("a mapping to a device that answers, or to a stranger, would be taken")
	}
	a.frontDoorHandoffRound()
	if !holds() {
		t.Fatal("handed back at the first answer")
	}
	fdHand.mu.Lock()
	fdHand.upSince = time.Now().Add(-fdBackFor - time.Second)
	fdHand.mu.Unlock()
	a.frontDoorHandoffRound()
	if holds() {
		t.Fatal("did not hand the port back")
	}
	// turned off: the Cluster Master holds it, as before
	a.mu.Lock()
	a.recPut("settings", "frontdoor", FrontDoorCfg{On: true, Cert: "self", NoHandoff: true}, false, "root", f.root)
	if _, s := a.frontDoorRolesLocked(a.frontDoorCfgLocked()); s != "" {
		a.mu.Unlock()
		t.Fatal("hand-off off, still a Secondary")
	}
	a.mu.Unlock()
}
