package main

import (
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
