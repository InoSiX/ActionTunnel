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
func TestFlattenSkipsHousekeeping(t *testing.T) {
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
	var all []IndexEntry
	for _, n := range []string{"Alpha", "Zulu"} {
		es, ok := l.flattenFolder(n, time.Second)
		if !ok {
			t.Fatal("not ready", n)
		}
		all = append(all, es...)
	}
	found := false
	for _, e := range all {
		if strings.Contains(e.P, "@eaDir") {
			t.Fatalf("housekeeping indexed: %s", e.P)
		}
		if e.P == "Zulu/docs/taxes 2026.pdf" {
			found = true
		}
	}
	if !found || len(all) != 303 {
		t.Fatalf("small folder missing or wrong count: %v %d", found, len(all))
	}
}

// a tree still on its first read does not hold the others back
func TestFlattenMissingTree(t *testing.T) {
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a.txt"), 1)
	tr := newLiveTree(Folder{Name: "A", Path: d}, nil)
	tr.full(false)
	slow := newLiveTree(Folder{Name: "B", Path: t.TempDir()}, nil) // never read
	l := &liveIndexes{trees: map[string]*liveTree{"A": tr, "B": slow}}
	if es, ok := l.flattenFolder("A", 100*time.Millisecond); !ok || len(es) != 1 {
		t.Fatal(ok, es)
	}
	if _, ok := l.flattenFolder("B", 100*time.Millisecond); ok {
		t.Fatal("B is not read yet")
	}
	var es []IndexEntry
	walkFolderIndex(&es, Folder{Name: "C", Path: d})
	if len(es) != 1 || es[0].P != "C/a.txt" {
		t.Fatal(es)
	}
}
