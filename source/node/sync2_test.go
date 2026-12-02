package main

import "testing"

func TestDeltaSync(t *testing.T) {
	mk := func(recs ...*Record) *App {
		a := &App{db: SiteDB{Recs: map[string]*Record{}}}
		for _, r := range recs {
			a.db.Recs[rkey(r.Kind, r.ID)] = r
		}
		return a
	}
	a := mk(&Record{Kind: "settings", ID: "site", Ver: 5, Origin: "A"}, &Record{Kind: "script", ID: "x", Ver: 1, Origin: "A"})
	b := mk(&Record{Kind: "settings", ID: "site", Ver: 5, Origin: "A"}, &Record{Kind: "script", ID: "x", Ver: 1, Origin: "A"})
	da, ha := a.digestLocked()
	_, hb := b.digestLocked()
	if ha != hb {
		t.Fatal("same records must hash the same")
	}
	if n := len(b.recsNewerLocked(da)); n != 0 {
		t.Fatalf("nothing to send, got %d", n)
	}
	// one setting changes on B: only that record travels
	b.db.Recs["settings/site"] = &Record{Kind: "settings", ID: "site", Ver: 6, Origin: "B"}
	b.db.Recs["wakedev/w1"] = &Record{Kind: "wakedev", ID: "w1", Ver: 1, Origin: "B"}
	_, hb = b.digestLocked()
	if ha == hb {
		t.Fatal("a change must change the hash")
	}
	send := b.recsNewerLocked(da)
	if len(send) != 2 {
		t.Fatalf("want the changed and the new record, got %d", len(send))
	}
	db, _ := b.digestLocked()
	if n := len(a.recsNewerLocked(db)); n != 0 {
		t.Fatalf("A has nothing newer, got %d", n)
	}
	// same version, origin breaks the tie as merge() does
	if !(recVer{6, "B"}).newerThan(recVer{6, "A"}) || (recVer{6, "A"}).newerThan(recVer{6, "B"}) {
		t.Fatal("tie-break by origin")
	}
}
