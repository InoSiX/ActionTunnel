package main

import "testing"

// 0.8.8: UPnP on and "Direct" by default, once; later choices are kept.
func TestUPnPDefaultOnce(t *testing.T) {
	for _, c := range []struct {
		mode, want string
	}{{"", "direct"}, {"lan", "direct"}, {"relay", "relay"}, {"vpn", "vpn"}, {"direct", "direct"}} {
		a := &App{}
		a.node.Mode = c.mode
		a.defaults()
		if !a.node.UPnP || a.node.Mode != c.want || a.node.NetDefaults != 1 {
			t.Fatalf("%q: upnp %v mode %q", c.mode, a.node.UPnP, a.node.Mode)
		}
	}
	a := &App{}
	a.defaults()
	a.node.UPnP, a.node.Mode = false, "lan" // the user turned it off afterwards
	a.defaults()
	if a.node.UPnP || a.node.Mode != "lan" {
		t.Fatalf("a later choice was overridden: upnp %v mode %q", a.node.UPnP, a.node.Mode)
	}
	off := false
	a.installNetLocked(&off)
	a.node.Mode = "direct"
	a.installNetLocked(&off)
	if a.node.UPnP || a.node.Mode != "lan" {
		t.Fatalf("install with UPnP off: upnp %v mode %q", a.node.UPnP, a.node.Mode)
	}
}

// 0.8.8: only devices whose outside port leads to them are offered an outside address.
func TestAnnouncesOutside(t *testing.T) {
	f := recCluster(t)
	a := f.a
	a.mu.Lock()
	defer a.mu.Unlock()
	holder := a.relayHolder()
	for _, c := range []struct {
		id   string
		n    NodeRec
		want bool
	}{
		{"x1", NodeRec{Mode: "lan"}, false},
		{"x2", NodeRec{Mode: "relay"}, false},
		{"x3", NodeRec{Mode: "lan", UPnP: "ok"}, true},
		{"x4", NodeRec{Mode: "direct", UPnP: "no router"}, true}, // forwarded by hand
		{"x5", NodeRec{Mode: "relay", PubPort: 47120}, true},
		{"x6", NodeRec{Mode: "vpn", UPnP: "ok"}, false},
		{holder, NodeRec{Mode: "lan"}, true},
	} {
		if got := a.announcesOutsideLocked(c.id, &c.n); got != c.want {
			t.Fatalf("%s %+v: got %v", c.id, c.n, got)
		}
	}
}
