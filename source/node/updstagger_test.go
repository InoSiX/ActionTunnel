package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func stagClaimReq(t *testing.T, a *App, from string, body map[string]any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/peer/updclaim", bytes.NewReader(b))
	req.Header.Set("X-AT-From", from)
	w := httptest.NewRecorder()
	a.hPeerUpdClaim(w, req)
	out := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

// The Primary (n2) announces its update: the Secondary (n1) waits until n2 is back on the
// new version and has the Cluster Master role again, and leaves the router alone meanwhile.
func TestStaggerSecondaryWaitsForPrimary(t *testing.T) {
	a := beatPair(t)
	a.mu.Lock()
	a.beat = beatState{peer: "n2", role: "secondary", lastOK: time.Now()}
	a.online["n2"] = time.Now()
	a.lastHolder = "n2"
	a.mu.Unlock()

	if a.stagClaim() != "" { // n2 has no address: an unreachable partner holds nothing back
		t.Fatal("an unreachable partner held the update back")
	}
	if out := stagClaimReq(t, a, "n2", map[string]any{"phase": "claim", "ver": "1.0.3", "from": "1.0.2"}); out["ok"] != true {
		t.Fatalf("claim refused: %v", out)
	}
	if out := stagClaimReq(t, a, "n9", map[string]any{"phase": "claim"}); out["ok"] != true {
		t.Fatalf("a device outside the pair: %v", out)
	}

	// n2 restarts: it stops answering, the role moves here
	a.mu.Lock()
	delete(a.online, "n2")
	a.unreach["n2"] = time.Now()
	if why := a.stagPeerBusyLocked(); !strings.Contains(why, "SiX-NAS is installing 1.0.3") {
		t.Fatalf("busy: %q", why)
	}
	if h := a.relayHolder(); h != "n1" {
		t.Fatalf("holder %q", h)
	}
	if held, _ := a.routerHoldLocked(); !held || a.routerDutyLocked() {
		t.Fatal("the Secondary would change the router during a short update")
	}
	a.mu.Unlock()
	if why := a.stagClaim(); why == "" {
		t.Fatal("the Secondary did not wait")
	}

	// n2 answers again on the new version, but n1 still holds the role
	a.mu.Lock()
	a.lastHolder = "n1"
	delete(a.unreach, "n2")
	a.online["n2"] = time.Now()
	a.upSince["n2"] = time.Now()
	a.beat.lastOK, a.beat.peerAt, a.beat.peerVer, a.beat.peerUpd = time.Now().Add(time.Second), time.Now().Add(time.Second), "1.0.3", ""
	if why := a.stagPeerBusyLocked(); !strings.Contains(why, "takes the Cluster Master role back") {
		t.Fatalf("back but not master: %q", why)
	}
	// it has been online a minute: relayHolder gives it the role back
	a.upSince["n2"] = time.Now().Add(-2 * time.Minute)
	if why := a.stagPeerBusyLocked(); why != "" {
		t.Fatalf("still waiting: %q", why)
	}
	if a.stag.peerID != "" {
		t.Fatal("claim not cleared")
	}
	a.mu.Unlock()
}

// A partner that says in its heartbeat answer that it installs (without having asked) holds an
// update back too; a release clears an announced one.
func TestStaggerHeartbeatAndRelease(t *testing.T) {
	a := beatPair(t)
	a.mu.Lock()
	a.beat = beatState{peer: "n2", role: "secondary", lastOK: time.Now(), peerAt: time.Now(), peerUpd: "1.0.3", peerVer: "1.0.2"}
	if why := a.stagPeerBusyLocked(); !strings.Contains(why, "installing 1.0.3") {
		t.Fatalf("heartbeat busy: %q", why)
	}
	a.beat.peerUpd = ""
	a.mu.Unlock()
	stagClaimReq(t, a, "n2", map[string]any{"phase": "claim", "ver": "1.0.3", "from": "1.0.2"})
	stagClaimReq(t, a, "n2", map[string]any{"phase": "release"})
	a.mu.Lock()
	defer a.mu.Unlock()
	if why := a.stagPeerBusyLocked(); why != "" {
		t.Fatalf("after release: %q", why)
	}
}

// Both ask at the same moment: the Primary refuses the Secondary while it starts its own.
func TestStaggerPrimaryGoesFirst(t *testing.T) {
	a := beatPair(t)
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n1", "n2"}})
	a.mu.Lock()
	if p, r := a.beatPairLocked(); p != "n2" || r != "primary" {
		a.mu.Unlock()
		t.Fatalf("pair %q %q", p, r)
	}
	a.stag.claiming = true
	a.mu.Unlock()
	if out := stagClaimReq(t, a, "n2", map[string]any{"phase": "claim", "ver": "1.0.3", "from": "1.0.2"}); out["ok"] != false {
		t.Fatalf("the Primary let the Secondary go while starting its own: %v", out)
	}
	a.mu.Lock()
	a.stag.claiming = false
	a.mu.Unlock()
	if out := stagClaimReq(t, a, "n2", map[string]any{"phase": "claim", "ver": "1.0.3", "from": "1.0.2"}); out["ok"] != true {
		t.Fatalf("refused with nothing going on: %v", out)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if held, _ := a.routerHoldLocked(); held {
		t.Fatal("the Primary never holds back the router")
	}
}

// An unplanned handover: the router is left alone for 2 minutes, then taken over.
func TestStaggerUnplannedHold(t *testing.T) {
	a := beatPair(t)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beat = beatState{peer: "n2", role: "secondary", down: true, downAt: time.Now()}
	a.lastHolder = "n1"
	if held, _ := a.routerHoldLocked(); !held {
		t.Fatal("no hold right after the handover")
	}
	a.beat.downAt = time.Now().Add(-3 * time.Minute)
	a.relayChg = relayChange{From: "n2", To: "n1", T: time.Now().Add(-3 * time.Minute)}
	if held, _ := a.routerHoldLocked(); held {
		t.Fatal("still holding after 2 minutes")
	}
}
