package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHoldBackReasons(t *testing.T) {
	f := recCluster(t) // n1 (this PC), n2 laptop, n3 desktop
	a := f.a
	a.mu.Lock()
	st := a.settings()
	st.RelayOrder = []string{"n3", "n1"} // the desktop is the chosen primary
	a.recPut("settings", "site", st, false, "root", f.root)
	want := func(key, frag string) {
		t.Helper()
		k, txt := a.holdBackReasonLocked("n3", "n1")
		if k != key || !strings.Contains(txt, frag) {
			t.Fatalf("want %s/%q, got %s: %s", key, frag, k, txt)
		}
	}
	a.online = map[string]time.Time{}
	want("never", "has not been heard from")
	a.online["n3"] = time.Now().Add(-2 * time.Minute)
	want("quiet", "last heard from")
	a.online["n3"] = time.Now()
	a.unreach = map[string]time.Time{"n3": time.Now()}
	a.mu.Unlock()
	a.noteFail("n3", "GET", "/api/peer/vpnstate?x=1", errors.New("timeout"))
	a.mu.Lock()
	want("failing", "GET /api/peer/vpnstate: timeout")
	delete(a.unreach, "n3")
	a.upSince = map[string]time.Time{"n3": time.Now().Add(-10 * time.Second)}
	a.noteUpReset("n3")
	want("settling", "started over 1 times")
	a.node.Epoch = 1
	want("epoch", "Master Recovery 1")
	a.node.Epoch = 0
	st.RelayOrder = []string{"n2", "n1"}
	a.recPut("settings", "site", st, false, "root", f.root)
	if k, _ := a.holdBackReasonLocked("n2", "n1"); k != "laptop" {
		t.Fatalf("laptop: %s", k)
	}
	a.logHoldBackLocked("n1")
	if !strings.Contains(a.hb.key, "laptop") {
		t.Fatalf("not logged: %q", a.hb.key)
	}
	a.mu.Unlock()
}

func TestDeviceTypeAndHoldBackFeedback(t *testing.T) {
	f := recCluster(t) // n1 (this PC), n2 laptop, n3 desktop
	a := f.a
	a.mu.Lock()
	defer a.mu.Unlock()
	// a NAS with a notebook board, from 0.8.7: its type wins over the old flag
	n3 := decode[NodeRec](a.recGet("node", "n3"))
	n3.Portable, n3.Type = false, "nas"
	setNodeRec(a, "n3", n3)
	if a.laptopNode("n3") || a.typeRank("n3") != 0 {
		t.Fatal("a NAS counts as a laptop or is not ranked first")
	}
	n2 := decode[NodeRec](a.recGet("node", "n2"))
	n2.Type, n2.TypeSet = "desktop", true // set by hand: no longer a laptop
	setNodeRec(a, "n2", n2)
	if a.laptopNode("n2") {
		t.Fatal("type set by hand to desktop still a laptop")
	}
	// this device holds the relay while the preferred one is a laptop: the apps see why
	n2.Type = "laptop"
	setNodeRec(a, "n2", n2)
	st := a.settings()
	st.RelayOrder = []string{"n2"}
	a.recPut("settings", "site", st, false, "root", f.root)
	a.online = map[string]time.Time{"n2": time.Now()}
	a.logHoldBackLocked(a.node.NodeID)
	hb, _ := a.holdBackJSON().(map[string]any)
	if hb == nil || hb["kind"] != "laptop" || !strings.Contains(hb["why"].(string), "Laptop") || hb["fix"] == "" {
		t.Fatalf("holdBack: %v", hb)
	}
	a.hb.since = time.Now().Add(-5 * time.Minute)
	a.logHoldBackLocked(a.node.NodeID)
	if a.hb.alerted == "" {
		t.Fatal("no alert after 5 minutes")
	}
	st.RelayOrder = []string{a.node.NodeID}
	a.recPut("settings", "site", st, false, "root", f.root)
	a.logHoldBackLocked(a.node.NodeID)
	if a.holdBackJSON() != nil {
		t.Fatal("holdBack shown while the preferred device holds the role")
	}
}

// setNodeRec changes a node record in place (tests only: node records are signed by their node).
func setNodeRec(a *App, id string, n *NodeRec) {
	b, _ := json.Marshal(n)
	a.db.Recs[rkey("node", id)].Data = b
}
