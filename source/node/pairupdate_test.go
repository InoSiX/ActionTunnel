package main

import (
	"strings"
	"testing"
	"time"
)

// Each step of a pair update has a line for the apps, and nothing shows when both match.
func TestPairUpdateSaysEachStep(t *testing.T) {
	a := beatPair(t) // n2 SiX-NAS is the Primary, n1 SiX-MegaServer the Secondary
	a.mu.Lock()
	defer a.mu.Unlock()
	a.node.NodeID, a.node.Name = "n1", "SiX-MegaServer"
	a.online["n2"] = time.Now()
	set := func(pv, pu, sv string) string {
		putStabilityTestRec(t, a, "node", "n2", &NodeRec{Name: "SiX-NAS", Kind: "nas", Type: "nas", Port: 47110, Version: pv, Updating: pu})
		putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "SiX-MegaServer", Kind: "pc", Type: "server", Port: 47110, Version: sv})
		if m := a.pairUpdateLocked(); m != nil {
			return m["text"].(string)
		}
		return ""
	}
	if s := set("1.0.9", "", "1.0.9"); s != "" {
		t.Fatalf("same release: %q", s)
	}
	if n := a.pairNoteLocked("1.0.10"); !strings.Contains(n, "SiX-NAS installs 1.0.10 right after SiX-MegaServer") {
		t.Fatalf("note: %q", n)
	}
	if s := set("1.0.9", "1.0.10", "1.0.9"); !strings.Contains(s, "SiX-MegaServer installs it next") {
		t.Fatalf("installing: %q", s)
	}
	if s := set("1.0.10", "", "1.0.9"); !strings.Contains(s, "SiX-MegaServer still runs 1.0.9") {
		t.Fatalf("between: %q", s)
	}
	if n := a.pairNoteLocked("1.0.10"); n != "" {
		t.Fatalf("note when the other runs it: %q", n)
	}
	if title, more := a.pairDoneLocked("1.0.9"); title != "" || more != "" {
		t.Fatalf("older one done: %q %q", title, more)
	}
	if s := set("1.0.10", "", "1.0.10"); s != "" {
		t.Fatalf("done: %q", s)
	}
	if title, _ := a.pairDoneLocked("1.0.10"); title != "Both Cluster Masters now run 1.0.10" {
		t.Fatalf("done title: %q", title)
	}
}
