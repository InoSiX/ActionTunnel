package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// NAS housekeeping folders are measured but not listed, and every published folder is saved.
func TestIndexHidesHousekeeping(t *testing.T) {
	big, small := t.TempDir(), t.TempDir()
	for i := 0; i < 300; i++ {
		writeN(t, filepath.Join(big, "photos", fmt.Sprintf("p%03d.jpg", i)), 1)
		writeN(t, filepath.Join(big, "photos", "@eaDir", fmt.Sprintf("p%03d.jpg", i), "SYNOPHOTO_THUMB_M.jpg"), 1)
	}
	writeN(t, filepath.Join(small, "docs", "taxes 2026.pdf"), 1)
	tr := testTree(t, Folder{Name: "Alpha", Path: big})
	tr.full()
	newLiveTree(tr.a, Folder{Name: "Zulu", Path: small}, nil).full()
	found, n := false, 0
	tr.a.ix.scan("n1", "", func(e IndexEntry) bool {
		if strings.Contains(e.P, "@eaDir/") {
			t.Fatalf("housekeeping indexed: %s", e.P)
		}
		if !e.H {
			n++
		}
		found = found || e.P == "Zulu/docs/taxes 2026.pdf"
		return true
	})
	if !found || n != 303 {
		t.Fatalf("small folder missing or wrong count: %v %d", found, n)
	}
	for _, e := range tr.a.ixList("n1", "Alpha", "photos") {
		if e.Name == "@eaDir" {
			t.Fatal("listed")
		}
	}
}
