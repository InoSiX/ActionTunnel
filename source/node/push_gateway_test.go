package main

import (
	"encoding/json"
	"testing"
)

// The push gateway follows the device it should run on: a stream on a device that is no
// longer the gateway ends, so phones reconnect to the new one (0.8.9).
func TestPushGatewayFollows(t *testing.T) {
	a, _, priv := loginTestApp(t)
	a.node.SiteID, a.node.NodeID = "s1", "self"
	for _, id := range []string{"self", "other"} {
		b, _ := json.Marshal(NodeRec{Name: id})
		a.db.Recs[rkey("node", id)] = &Record{Kind: "node", ID: id, Ver: 1, Data: b}
	}
	set := func(mode, node string) {
		t.Helper()
		st := *a.settings()
		st.PushMode, st.PushNode, st.PushKey = mode, node, "k"
		signedPut(t, a, "settings", "site", st, "root", priv)
	}
	set("node", "self")
	if !a.stillPushGateway() {
		t.Fatal("chosen device is not the gateway")
	}
	set("node", "other")
	if a.stillPushGateway() {
		t.Fatal("device kept the stream after another became the gateway")
	}
	set("node", "gone") // a removed device: falls back to the Cluster Master
	a.mu.Lock()
	gw, holder := a.pushGatewayLocked(a.settings()), a.relayHolder()
	a.mu.Unlock()
	if gw != holder {
		t.Fatalf("gateway %q, want the Cluster Master %q", gw, holder)
	}
	set("", "") // never set: defaults to node mode on the Cluster Master
	if a.settings().PushMode != "node" {
		t.Fatalf("default push mode %q", a.settings().PushMode)
	}
	set("external", "")
	if !a.stillPushGateway() {
		t.Fatal("external mode should not end streams here")
	}
}
