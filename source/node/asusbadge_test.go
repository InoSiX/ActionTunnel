package main

import "testing"

// 0.9.10: without an ASUS router addon the cluster certificate defaults to Let's Encrypt
// (copying the router's certificate only works with an ASUS router); with one, the router.
func TestClusterCertDefaultWithoutAsus(t *testing.T) {
	a := newTestApp(t)
	if got := a.clusterCertCfgLocked(); got.src() != "acme" || got.set {
		t.Fatalf("no ASUS addon: src %q set %v, want acme, unsaved", got.src(), got.set)
	}
	putTestRec(t, a, "connector", "c1", ConnRec{Name: "Printer", Type: "octoprint", Settings: map[string]string{"url": "http://192.168.24.50"}})
	if got := a.clusterCertCfgLocked(); got.src() != "acme" {
		t.Fatalf("other addon only: src %q, want acme", got.src())
	}
	putTestRec(t, a, "connector", "c2", ConnRec{Name: "Router", Type: "asus", Settings: map[string]string{"url": "http://192.168.24.1"}})
	if got := a.clusterCertCfgLocked(); got.src() != "router" {
		t.Fatalf("ASUS addon: src %q, want router", got.src())
	}
	putTestRec(t, a, "settings", "clustercert", ClusterCertCfg{Src: "paste"})
	if got := a.clusterCertCfgLocked(); got.src() != "paste" || !got.set {
		t.Fatalf("saved choice: src %q set %v, want paste, saved", got.src(), got.set)
	}
}

// Without a name (no internet name set, none typed) nothing is asked of the authority.
func TestACMENoNamesNoRequest(t *testing.T) {
	a := newTestApp(t)
	if err := a.ccACME("acmetest", ClusterCertCfg{Src: "acme"}, true); err != nil {
		t.Fatal(err)
	}
	cc.Lock()
	s := ccSlot("acmetest")
	msg, tried := s.err, s.tried
	cc.Unlock()
	ccClear("acmetest")
	if msg == "" || !tried.IsZero() {
		t.Fatalf("err %q tried %v: want a message and no request", msg, tried)
	}
}
