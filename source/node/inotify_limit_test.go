package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func fakeWatchLimit(t *testing.T, n int) {
	t.Helper()
	old := inotifyWatchesFile
	inotifyWatchesFile = filepath.Join(t.TempDir(), "max_user_watches")
	t.Cleanup(func() { inotifyWatchesFile = old })
	if err := os.WriteFile(inotifyWatchesFile, []byte(strconv.Itoa(n)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRaiseInotifyWatchLimit(t *testing.T) {
	for _, c := range [][2]int{{8192, inotifyWatchesWant}, {1 << 20, 1 << 20}} {
		fakeWatchLimit(t, c[0])
		if err := raiseInotifyWatchLimit(); err != nil || inotifyWatchLimit() != c[1] {
			t.Fatalf("from %d: got %d (%v), want %d", c[0], inotifyWatchLimit(), err, c[1])
		}
	}
}

func TestInotifyWarningOnDSM(t *testing.T) {
	cmd := "helper -dsm-helper"
	w := limitsFor(limitState{dsm: true, watch: true}, cmd)
	if len(w) != 1 || w[0].Command != cmd {
		t.Fatalf("without the helper the task is asked for: %+v", w)
	}
	w = limitsFor(limitState{dsm: true, watch: true, help: true}, cmd)
	if len(w) != 1 || w[0].Command != "" {
		t.Fatalf("with an old helper it is only restarted: %+v", w)
	}
}
