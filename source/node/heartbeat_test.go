package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

// beatPair: n1 (this device) is the Secondary, n2 the Primary. n2 has no address, so every
// beat to it fails without touching the network.
func beatPair(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t)
	a.online, a.unreach = map[string]time.Time{}, map[string]time.Time{}
	putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "SiX-MegaServer", Kind: "pc", Type: "server", Port: 47110})
	putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Type: "nas", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n1"}})
	return a
}

func TestHeartbeatThreeMissesHandOver(t *testing.T) {
	a := beatPair(t)
	a.mu.Lock()
	if p, r := a.beatPairLocked(); p != "n2" || r != "secondary" {
		t.Fatalf("pair: %q %q", p, r)
	}
	// the primary answered a beat a moment ago and holds the relay
	a.beat = beatState{peer: "n2", role: "secondary", seq: 65534, lastOK: time.Now()}
	a.online["n2"] = time.Now()
	a.lastHolder = "n2"
	a.mu.Unlock()

	// one failed call of another kind does not count it offline while its heartbeat answers
	a.markReach("n2", false)
	a.mu.Lock()
	if a.notAnswering("n2") || a.relayHolder() != "n2" {
		a.mu.Unlock()
		t.Fatal("a single failed call moved the relay")
	}
	a.mu.Unlock()

	for i := 1; i <= 2; i++ {
		a.beatOnce()
		a.mu.Lock()
		if a.beat.down || a.notAnswering("n2") || a.relayHolder() != "n2" {
			a.mu.Unlock()
			t.Fatalf("handed over after %d misses", i)
		}
		a.mu.Unlock()
	}
	a.mu.Lock()
	if a.beat.seq != 0 { // 65534 -> 65535 -> 0
		t.Fatalf("counter did not wrap: %d", a.beat.seq)
	}
	a.mu.Unlock()

	a.beatOnce() // the third miss
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.beat.down || a.beat.misses != 3 || a.beat.handovers != 1 || a.beat.seq != 1 {
		t.Fatalf("not declared down: %+v", a.beat)
	}
	if h := a.relayHolder(); h != "n1" {
		t.Fatalf("relay holder after 3 misses: %q, want n1", h)
	}
	if !a.beatDownRecentLocked("n2") {
		t.Fatal("holderWatch would wait the usual 20 seconds")
	}
	if k, _ := a.holdBackReasonLocked("n2", "n1"); k != "heartbeat" {
		t.Fatalf("hold-back reason %q", k)
	}
	if l, _ := a.beatCheckLocked(); l != "bad" {
		t.Fatalf("readiness line %q", l)
	}
	if j := a.beatJSONLocked(); j == nil || j["down"] != true {
		t.Fatalf("site JSON %v", j)
	}
}

func TestHeartbeatAnswerEchoesAndCountsGaps(t *testing.T) {
	a := beatPair(t)
	a.beat = beatState{peer: "n2", role: "secondary", seq: 7}
	send := func(seq uint16) uint16 {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"seq": seq})
		req := httptest.NewRequest("POST", "/api/peer/heartbeat", bytes.NewReader(b))
		req.Header.Set("X-AT-From", "n2")
		w := httptest.NewRecorder()
		a.hPeerHeartbeat(w, req)
		var out struct{ Echo, Seq uint16 }
		if w.Code != 200 || json.NewDecoder(w.Body).Decode(&out) != nil {
			t.Fatalf("answer %d %s", w.Code, w.Body.String())
		}
		if out.Seq != 7 {
			t.Fatalf("own counter %d", out.Seq)
		}
		return out.Echo
	}
	for _, s := range []uint16{65534, 65535, 0, 3} { // wraps, then two beats lost (1, 2)
		if e := send(s); e != s {
			t.Fatalf("echo %d for %d", e, s)
		}
	}
	if a.beat.inSeq != 3 || a.beat.inGaps != 2 {
		t.Fatalf("inSeq %d gaps %d", a.beat.inSeq, a.beat.inGaps)
	}
}

func TestHeartbeatNoPairForOthers(t *testing.T) {
	a := beatPair(t)
	putStabilityTestRec(t, a, "node", "n3", &NodeRec{Name: "SiX-PC", Kind: "pc", Type: "desktop", Port: 47110})
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"n2", "n3", "n1"}})
	a.mu.Lock()
	defer a.mu.Unlock()
	if p, _ := a.beatPairLocked(); p != "" {
		t.Fatalf("a third device beats with %q", p)
	}
}
