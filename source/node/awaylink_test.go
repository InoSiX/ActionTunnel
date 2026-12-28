package main

import (
	"context"
	"testing"
	"time"
)

func TestAwayLinkWhenWanted(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{"nas": time.Now()}
	a.node.Mode = "direct"
	home := []ifInfo{{Name: "eth0", IP: "192.168.1.2", Mask: 24}}
	away := []ifInfo{{Name: "wlan0", IP: "172.20.10.3", Mask: 28}}
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"nas", "n1"}})
	putStabilityTestRec(t, a, "node", "nas", &NodeRec{Name: "NAS", Kind: "nas", Port: 47110, Nets: home})
	at := func(nets []ifInfo) string {
		putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "PC", Kind: "pc", Port: 47110, Nets: nets})
		return a.linkWanted()
	}
	if got := at(home); got != "" {
		t.Fatalf("at home: %q, want no link", got)
	}
	if got := at(away); got != "nas" {
		t.Fatalf("away: %q, want a link to nas", got)
	}
	for _, mode := range []string{"lan", "vpn"} {
		a.node.Mode = mode
		if got := at(away); got != "" {
			t.Fatalf("mode %s: %q, want no link", mode, got)
		}
	}
}

func TestAwayLinkRecord(t *testing.T) {
	a := newTestApp(t)
	a.online = map[string]time.Time{"nas": time.Now()}
	putStabilityTestRec(t, a, "settings", "site", &SiteSettings{RelayOrder: []string{"nas", "n1", "pc"}})
	putStabilityTestRec(t, a, "node", "nas", &NodeRec{Name: "NAS", Kind: "nas", Linked: []string{"pc"}})
	putStabilityTestRec(t, a, "node", "n1", &NodeRec{Name: "Home", Kind: "pc"})
	putStabilityTestRec(t, a, "node", "pc", &NodeRec{Name: "Away", Kind: "pc"})
	if !a.linked("pc") || a.linked("n1") || a.linked("nas") {
		t.Fatal("only the device in the Cluster Master's record is linked")
	}
	if _, linked, _ := a.linkDial(context.Background(), "pc"); linked {
		t.Fatal("this device holds no link itself")
	}
	if shouldCachePeerIP("0.0.0.0", &NodeRec{}) {
		t.Fatal("a link stream's address must not be remembered")
	}
}
