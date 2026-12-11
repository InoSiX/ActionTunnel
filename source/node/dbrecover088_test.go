package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.8.8: a sealed file damaged by a crash falls back to its previous copy; a file deleted on
// purpose stays deleted; a crash between Save's two renames keeps the new copy.
func TestVaultSurvivesDamage(t *testing.T) {
	dir := t.TempDir()
	v, err := openVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	type doc struct{ N int }
	v.Save("x.dat", doc{1})
	v.Save("x.dat", doc{2})
	var d doc
	if v.Load("x.dat", &d); d.N != 2 {
		t.Fatalf("want 2, got %d", d.N)
	}
	p := filepath.Join(dir, "x.dat")
	os.WriteFile(p, make([]byte, 4096), 0o600) // zeros, as NTFS can leave after a blue screen
	d = doc{}
	if err := v.Load("x.dat", &d); err != nil || d.N != 1 {
		t.Fatalf("damaged: want the previous copy (1), got %d, %v", d.N, err)
	}
	v.Save("x.dat", doc{3}) // a save after that works again
	d = doc{}
	if v.Load("x.dat", &d); d.N != 3 {
		t.Fatalf("want 3, got %d", d.N)
	}
	// stopped between the renames: x.dat moved to .bak, x.dat.tmp not yet renamed
	os.Rename(p, p+".bak")
	os.WriteFile(p+".tmp", seal(v.key, []byte(`{"N":4}`)), 0o600)
	d = doc{}
	if err := v.Load("x.dat", &d); err != nil || d.N != 4 {
		t.Fatalf("interrupted save: want the new copy (4), got %d, %v", d.N, err)
	}
	// deleted on purpose (leaving the cluster): not brought back from .bak
	os.Remove(p + ".tmp")
	os.Remove(p)
	if err := v.Load("x.dat", &doc{}); !os.IsNotExist(err) {
		t.Fatalf("deleted file came back: %v", err)
	}
	// damaged with no good copy: the error is reported
	os.WriteFile(p, []byte("garbage"), 0o600)
	os.WriteFile(p+".bak", []byte("garbage"), 0o600)
	if err := v.Load("x.dat", &doc{}); err == nil {
		t.Fatal("garbage loaded")
	}
}

// 0.8.8: a device whose database was set aside starts empty and takes the whole cluster
// database from another device, the recovery key, users and signed records included.
func TestEmptyDatabaseRefills(t *testing.T) {
	f := recCluster(t)
	b := f.twin(t, "n3")
	b.db = SiteDB{Recs: map[string]*Record{}}
	b.rebuilding.Store(true)
	recs := []*Record{}
	for _, r := range allRecs(f.a) {
		if r.Kind == "user" && r.Sig == "" {
			continue // fixture users written straight into the map, unsigned: no real device has those
		}
		recs = append(recs, r)
	}
	b.mu.Lock()
	n := b.mergeFrom(recs, f.a.node.NodeID)
	b.mu.Unlock()
	if n != len(recs) {
		missing := []string{}
		for _, r := range recs {
			if b.db.Recs[rkey(r.Kind, r.ID)] == nil {
				missing = append(missing, r.Kind+"/"+r.ID)
			}
		}
		t.Fatalf("took %d of %d records; missing %v", n, len(recs), missing)
	}
	if u := b.userRec("root"); u == nil || u.Role != "admin" {
		t.Fatal("master account not restored")
	}
}
