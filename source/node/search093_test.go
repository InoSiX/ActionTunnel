package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 0.9.3: a big folder (sorted first) no longer crowds a small one out of the index, and NAS
// housekeeping folders are left out, so search finds files in every published folder.
func TestFlattenSharesAndSkipsHousekeeping(t *testing.T) {
	big, small := t.TempDir(), t.TempDir()
	for i := 0; i < 300; i++ {
		writeN(t, filepath.Join(big, "photos", fmt.Sprintf("p%03d.jpg", i)), 1)
		writeN(t, filepath.Join(big, "photos", "@eaDir", fmt.Sprintf("p%03d.jpg", i), "SYNOPHOTO_THUMB_M.jpg"), 1)
	}
	writeN(t, filepath.Join(small, "docs", "taxes 2026.pdf"), 1)
	l := &liveIndexes{trees: map[string]*liveTree{}}
	for name, p := range map[string]string{"Alpha": big, "Zulu": small} {
		tr := newLiveTree(Folder{Name: name, Path: p}, nil)
		tr.full(false)
		l.trees[name] = tr
	}
	ix, missing, ok := l.flatten("n1", 200, time.Second)
	if !ok || len(missing) != 0 {
		t.Fatal("flatten", ok, missing)
	}
	found := false
	for _, e := range ix.Entries {
		if strings.Contains(e.P, "@eaDir") {
			t.Fatalf("housekeeping indexed: %s", e.P)
		}
		if e.P == "Zulu/docs/taxes 2026.pdf" {
			found = true
		}
	}
	if !found || len(ix.Entries) > 200 {
		t.Fatalf("small folder missing or cap broken: %v %d", found, len(ix.Entries))
	}
}

// a tree still on its first read does not hold the others back
func TestFlattenMissingTree(t *testing.T) {
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a.txt"), 1)
	tr := newLiveTree(Folder{Name: "A", Path: d}, nil)
	tr.full(false)
	slow := newLiveTree(Folder{Name: "B", Path: t.TempDir()}, nil) // never read
	ix, missing, ok := (&liveIndexes{trees: map[string]*liveTree{"A": tr, "B": slow}}).flatten("n1", 100, 100*time.Millisecond)
	if !ok || len(missing) != 1 || missing[0] != "B" || len(ix.Entries) != 1 {
		t.Fatal(ok, missing, ix)
	}
	walkFolderIndex(ix, Folder{Name: "C", Path: d}, 100)
	if len(ix.Entries) != 2 || ix.Entries[1].P != "C/a.txt" {
		t.Fatal(ix.Entries)
	}
}
