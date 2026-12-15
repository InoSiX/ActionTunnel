package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSecondaryReadiness(t *testing.T) {
	f := recCluster(t) // n1 (this PC), n2 laptop, n3 desktop
	a := f.a
	a.mu.Lock()
	defer a.mu.Unlock()
	setNode := func(id string, n NodeRec) { // node records are signed by their device; the test writes them directly
		b, _ := json.Marshal(n)
		prev := a.db.Recs[rkey("node", id)]
		a.db.Recs[rkey("node", id)] = &Record{Kind: "node", ID: id, Ver: a.nextVer(prev), Origin: id, Data: b}
	}
	st := a.settings()
	st.RelayOrder = []string{a.node.NodeID, "n2"} // the laptop chosen as the fallback
	a.recPut("settings", "site", st, false, "root", f.root)
	setNode("n3", NodeRec{Name: "Desktop", Kind: "node", CertFP: "CCDD", Version: "0.0.1", Port: 47110})
	a.online = map[string]time.Time{"n2": time.Now(), "n3": time.Now()}
	a.lastHolder = ""
	text := func(r map[string]any) string {
		var b strings.Builder
		for _, c := range r["checks"].([]readyCheck) {
			b.WriteString(c.Level + ": " + c.Text + "\n")
		}
		return b.String()
	}
	r := a.secondaryReadyLocked()
	if r == nil || r["id"] != "n3" {
		t.Fatalf("secondary: %v", r)
	}
	s := text(r)
	if !strings.Contains(s, "Laptop is chosen as the fallback but cannot be the Secondary") || r["level"] != "bad" {
		t.Fatalf("laptop fallback not reported:\n%s", s)
	}
	if !strings.Contains(s, "does not pass its ports in") || !strings.Contains(s, "VPN key") {
		t.Fatalf("missing warnings:\n%s", s)
	}
	// a proper fallback, online, same version, ports open, VPN key: ready
	st.RelayOrder = []string{a.node.NodeID, "n3"}
	a.recPut("settings", "site", st, false, "root", f.root)
	me := decode[NodeRec](a.recGet("node", a.node.NodeID))
	setNode("n3", NodeRec{Name: "Desktop", Kind: "node", CertFP: "CCDD", Version: me.Version, UPnP: "ok", VPNPub: "x", Holder: a.relayHolder()})
	r = a.secondaryReadyLocked()
	if r["level"] != "ok" {
		t.Fatalf("expected ready:\n%s", text(r))
	}
	// off: not ready
	delete(a.online, "n3")
	if r = a.secondaryReadyLocked(); r["level"] != "bad" || !strings.Contains(text(r), "cannot take over now") {
		t.Fatalf("offline secondary:\n%s", text(r))
	}
}
