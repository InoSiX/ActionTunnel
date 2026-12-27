package main

import (
	"testing"
	"time"
)

func TestWebRelayOutsidePortsStayOffDevicePorts(t *testing.T) {
	device := map[int]bool{}
	for _, p := range upnpCandidates(47110, 0, map[int]bool{}) {
		device[p] = true
	}
	busy := map[int]bool{}
	for p := 47111; p <= 47163; p++ { // device ports pushed as far up as they go
		busy[p] = true
	}
	for _, p := range upnpCandidates(47110, 0, busy) {
		device[p] = true
	}
	for _, p := range upnpCandidates(47113+wuiOutsideGap, 0, map[int]bool{}) {
		if device[p] {
			t.Fatalf("the web relay may take device port %d", p)
		}
	}
}

func TestNetWaitShortAfterTakeover(t *testing.T) {
	a := &App{}
	a.node.NodeID, a.node.UPnP = "pi", true
	a.relayChg = relayChange{From: "nas", To: "pi", T: time.Now().Add(-3 * time.Minute)}
	if d := a.netWaitLocked(false); d != 30*time.Second {
		t.Fatalf("unmapped after a takeover: %s", d)
	}
	if d := a.netWaitLocked(true); d != 10*time.Minute {
		t.Fatalf("mapped: %s", d)
	}
	a.relayChg.T = time.Now().Add(-time.Hour)
	if d := a.netWaitLocked(false); d != 10*time.Minute {
		t.Fatalf("long after: %s", d)
	}
}
