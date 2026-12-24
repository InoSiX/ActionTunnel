package main

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestCutOffHoldsSharedRoles(t *testing.T) {
	a := newTestApp(t)
	a.node.NodeID = "n1"
	if a.ownRole("n1") != "n1" {
		t.Fatal("a healthy device keeps its role")
	}
	a.strand.accept("n2")
	a.strand.refuse("n3", "removed", false)
	if a.strand.holding() {
		t.Fatal("one stale device that refuses must not pause anything")
	}
	a.strand.reset()
	a.strand.restore(&cutOffMark{Since: time.Now().Unix(), Why: "removed"})
	if a.ownRole("n1") != "" || a.ownRole("n2") != "n2" {
		t.Fatal("a cut-off device is never the holder itself")
	}
	if _, why, _, cut := a.strand.stranded(); !cut || why != "removed" {
		t.Fatal("the mark survives a restart")
	}
	a.strand.accept("n2")
	if a.strand.holding() || a.ownRole("n1") != "n1" {
		t.Fatal("one accepted sync puts it back")
	}
}

func TestKnocksListedOnlyWhenPersistent(t *testing.T) {
	a := newTestApp(t)
	r := httptest.NewRequest("POST", "/api/peer/sync", nil)
	a.noteKnockLocked("gone1", r)
	a.noteKnockLocked("gone1", r) // sync2 then sync: one knock
	if len(a.knocksJSONLocked()) != 0 {
		t.Fatal("a device that leaves at its first sync is not listed")
	}
	k := a.knocks["gone1"]
	k.first, k.last, k.count, k.alerted = time.Now().Add(-3*time.Minute), time.Now().Add(-time.Minute), 2, true
	a.noteKnockLocked("gone1", r)
	if got := a.knocksJSONLocked(); len(got) != 1 || got[0]["count"] != 3 {
		t.Fatalf("knocks = %v", got)
	}
}
