package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func putStabilityTestRec(t *testing.T, a *App, kind, id string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
}

func TestRelayHolderWakeSettleWindow(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{}
	putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "SiX-PC", Kind: "pc", Port: 47110})
	putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n1"}})

	a.mu.Lock()
	a.lastHolder = "n2"
	// Simulate onResume: n2 is marked offline and resumedAt is now.
	a.resumedAt = time.Now()
	a.online["n2"] = time.Now().Add(-3 * time.Minute)
	got := a.relayHolder()
	a.mu.Unlock()
	if got != "n2" {
		t.Fatalf("within wake settle window: got %q, want n2", got)
	}

	// Once the 25s wake settle window expires and n2 is still offline, n1 takes over.
	a.mu.Lock()
	a.resumedAt = time.Now().Add(-30 * time.Second)
	got = a.relayHolder()
	a.mu.Unlock()
	if got != "n1" {
		t.Fatalf("after wake settle window: got %q, want n1", got)
	}
}

func TestShouldCachePeerIP(t *testing.T) {
	prevGW, _ := lastGatewayIP.Load().(string)
	lastGatewayIP.Store("192.168.24.1")
	t.Cleanup(func() {
		lastGatewayIP.Store(prevGW)
	})

	peer := &NodeRec{
		Name: "SiX-ENT",
		Nets: []ifInfo{{IP: "192.168.24.196", Mask: 24}},
	}
	if shouldCachePeerIP("192.168.24.1", peer) {
		t.Fatal("expected router gateway IP 192.168.24.1 not to be cached")
	}
	if !shouldCachePeerIP("192.168.24.196", peer) {
		t.Fatal("expected peer's own LAN IP 192.168.24.196 to be cached")
	}
	if shouldCachePeerIP("192.168.24.250", peer) {
		t.Fatal("expected unknown IP on same subnet as peer's Nets not to be cached")
	}
	if !shouldCachePeerIP("69.110.132.124", peer) {
		t.Fatal("expected public IP to be cached")
	}
}

func TestHPeerByeDeduplicatesRapidRepeats(t *testing.T) {
	a := newTestApp(t)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/api/peer/bye", bytes.NewBufferString(`{"state":"sleep"}`))
		req.Header.Set("X-AT-From", "peer-dup-test")
		rec := httptest.NewRecorder()
		a.hPeerBye(rec, req)
		if rec.Code != 200 {
			t.Fatalf("call %d: status %d", i, rec.Code)
		}
	}
	departs.Lock()
	d, ok := departs.m["peer-dup-test"]
	delete(departs.m, "peer-dup-test")
	departs.Unlock()
	if !ok || d.State != "sleep" {
		t.Fatalf("expected sleep departure recorded, got %+v (ok=%v)", d, ok)
	}
}
