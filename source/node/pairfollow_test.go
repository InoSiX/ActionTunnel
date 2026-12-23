package main

import (
	"testing"
	"time"
)

// The partner runs a newer release: this Cluster Master follows, but only once the partner
// has answered on it for a moment, and not again right after a try.
func TestStaggerFollowsPartner(t *testing.T) {
	for _, role := range []string{"primary", "secondary"} {
		a := beatPair(t)
		a.mu.Lock()
		a.node.SiteID = "s1"
		peer, r := a.beatPairLocked()
		now := time.Now()
		a.beat = beatState{peer: peer, role: r, peerVer: "99.0.0", peerAt: now, lastOK: now}
		if v := a.stagFollowDueLocked(now); v != "" {
			t.Fatalf("%s: followed at once: %q", role, v)
		}
		later := now.Add(stagFollowAfter + time.Second)
		a.beat.peerAt = later
		if v := a.stagFollowDueLocked(later); v != "99.0.0" {
			t.Fatalf("%s: did not follow: %q", role, v)
		}
		a.stag.followAt = later
		if v := a.stagFollowDueLocked(later); v != "" {
			t.Fatalf("%s: followed twice: %q", role, v)
		}
		a.stag.followAt = time.Time{}
		a.beat.peerUpd = "99.0.1"
		if v := a.stagFollowDueLocked(later); v != "" {
			t.Fatalf("%s: followed while the partner installs", role)
		}
		a.beat.peerUpd, a.beat.peerVer = "", version
		if v := a.stagFollowDueLocked(later); v != "" {
			t.Fatalf("%s: followed the same version", role)
		}
		a.mu.Unlock()
	}
}
