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

func TestOnResumeResetsHoldBackAndSkipsConfirmingAlert(t *testing.T) {
	a := newTestApp(t)
	a.mu.Lock()
	a.hb = holdBack{
		pair:    "n2|n1",
		since:   time.Now().Add(-6 * time.Hour),
		kind:    "settling",
		text:    "SiX-NAS is back (online for 4s)",
		alerted: "n2|n1|failing",
		failWhy: map[string]string{"n2": "POST /api/peer/sync: timeout"},
		resets:  map[string]int{"n2": 1},
		resetAt: map[string]time.Time{"n2": time.Now().Add(-6 * time.Hour)},
	}
	a.mu.Unlock()

	a.onResume(6 * time.Hour)

	a.mu.Lock()
	if a.hb.pair != "" || !a.hb.since.IsZero() || a.hb.alerted != "" || a.hb.failWhy != nil || a.hb.resets != nil || a.hb.resetAt != nil {
		a.mu.Unlock()
		t.Fatalf("expected onResume to clear stale holdBack state, got %+v", a.hb)
	}
	// Confirming state should never raise a "Cluster Master not handed back" alert.
	a.hb.pair = "n2|" + a.node.NodeID
	a.hb.since = time.Now().Add(-10 * time.Minute)
	a.hb.kind = "confirming"
	a.hb.text = "SiX-NAS is ready"
	a.alertHoldBackLocked("n2", a.node.NodeID)
	alerted := a.hb.alerted
	a.mu.Unlock()
	if alerted != "" {
		t.Fatalf("expected confirming state not to alert, got alerted=%q", alerted)
	}
}

func TestPlannedRestartGraceAndFastReturn(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{}
	a.unreach = map[string]time.Time{}
	putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "SiX-PC", Kind: "pc", Port: 47110})
	putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n1"}})

	departs.Lock()
	departs.m["n2"] = departure{State: "restart", T: time.Now()}
	departs.restarted["n2"] = time.Now()
	t.Cleanup(func() {
		departs.Lock()
		delete(departs.m, "n2")
		delete(departs.restarted, "n2")
		departs.Unlock()
	})
	departs.Unlock()

	a.mu.Lock()
	a.lastHolder = "n2"
	if got := a.relayHolder(); got != "n2" {
		a.mu.Unlock()
		t.Fatalf("during restart grace window: got %q, want n2", got)
	}

	// After the 45s restart grace window expires, n1 may take over.
	departs.Lock()
	departs.m["n2"] = departure{State: "restart", T: time.Now().Add(-50 * time.Second)}
	departs.Unlock()
	if got := a.relayHolder(); got != "n1" {
		a.mu.Unlock()
		t.Fatalf("after restart grace window: got %q, want n1", got)
	}

	// When n2 comes back from a planned restart, it retakes the role after 15s (not 60s).
	a.lastHolder = "n1"
	a.online["n2"] = time.Now()
	a.upSince = map[string]time.Time{"n2": time.Now().Add(-20 * time.Second), "n1": time.Now().Add(-2 * time.Minute)}
	if got := a.relayHolder(); got != "n2" {
		a.mu.Unlock()
		t.Fatalf("fast return after planned restart: got %q, want n2", got)
	}
	a.mu.Unlock()
}

func TestNotAnsweringExpiresAfter45Seconds(t *testing.T) {
	a := newTestApp(t)
	a.mu.Lock()
	a.unreach = map[string]time.Time{"n2": time.Now().Add(-30 * time.Second)}
	if !a.notAnswering("n2") {
		a.mu.Unlock()
		t.Fatal("expected n2 to be notAnswering at 30s")
	}
	a.unreach["n2"] = time.Now().Add(-50 * time.Second)
	if a.notAnswering("n2") {
		a.mu.Unlock()
		t.Fatal("expected n2 to recover from notAnswering at 50s")
	}
	a.mu.Unlock()
}

func TestDefinedMastersOnlyAndOptionalFallback(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{}
	a.unreach = map[string]time.Time{}
	putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "SiX-PC", Kind: "pc", Port: 47110})
	putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Port: 47110})
	putStabilityTestRec(t, a, "node", "n3", &NodeRec{Name: "SiX-Pi", Kind: "pc", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n3"}})

	a.mu.Lock()
	// Both defined masters offline; default AllowOtherMaster=false must NOT elect n1.
	if got := a.relayHolder(); got != "" {
		a.mu.Unlock()
		t.Fatalf("expected no holder when defined masters offline and AllowOtherMaster=false, got %q", got)
	}
	if a.allMastersDownSince.IsZero() {
		a.mu.Unlock()
		t.Fatal("expected allMastersDownSince to be recorded")
	}

	// Enable AllowOtherMaster: still waits 5 minutes before electing an unlisted device.
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n3"}, AllowOtherMaster: true})
	if got := a.relayHolder(); got != "" {
		a.mu.Unlock()
		t.Fatalf("expected no fallback before 5m outage, got %q", got)
	}
	a.allMastersDownSince = time.Now().Add(-6 * time.Minute)
	if got := a.relayHolder(); got != a.node.NodeID {
		a.mu.Unlock()
		t.Fatalf("expected fallback to self after 5m outage, got %q", got)
	}

	// When a defined master comes back online, allMastersDownSince clears.
	a.online["n2"] = time.Now()
	if got := a.relayHolder(); got != "n2" {
		a.mu.Unlock()
		t.Fatalf("expected n2 when back online, got %q", got)
	}
	if !a.allMastersDownSince.IsZero() {
		a.mu.Unlock()
		t.Fatal("expected allMastersDownSince cleared when defined master is online")
	}

	// Empty RelayOrder keeps automatic selection.
	a.online = map[string]time.Time{}
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: nil})
	if got := a.relayHolder(); got != a.node.NodeID {
		a.mu.Unlock()
		t.Fatalf("expected automatic election when RelayOrder empty, got %q", got)
	}
	a.mu.Unlock()
}

func TestHPeerMastersReportsVisibility(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{"n2": time.Now()}
	a.addrs = map[string]string{"n2": "192.168.24.101:47110"}
	putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Port: 47110})
	putStabilityTestRec(t, a, "node", "n3", &NodeRec{Name: "SiX-Pi", Kind: "pc", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n3"}})

	req := httptest.NewRequest("GET", "/api/peer/masters", nil)
	rec := httptest.NewRecorder()
	a.hPeerMasters(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Masters []masterVis `json:"masters"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Masters) != 2 {
		t.Fatalf("want 2 masters, got %d", len(out.Masters))
	}
	if out.Masters[0].ID != "n2" || !out.Masters[0].Online || out.Masters[0].Addr != "192.168.24.101:47110" {
		t.Fatalf("unexpected n2 entry: %+v", out.Masters[0])
	}
	if out.Masters[1].ID != "n3" || out.Masters[1].Online || out.Masters[1].SeenAgoSec != -1 {
		t.Fatalf("unexpected n3 entry: %+v", out.Masters[1])
	}
}
