//go:build linux

package main

import (
	"os"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// A watch that ran out of room watches again once the limit has been raised.
func TestInotifyWatchRecoversAfterLimitRaised(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root raises the limit itself")
	}
	fakeWatchLimit(t, 8192)
	old := inotifyAddWatch
	t.Cleanup(func() { inotifyAddWatch = old })
	inotifyAddWatch = func(fd int, path string, mask uint32) (int, error) {
		if inotifyWatchLimit() <= 8192 {
			return -1, unix.ENOSPC
		}
		return 1, nil
	}
	w := &inotifyWatch{t: &liveTree{}, rels: map[int32]string{}}
	before := inotifyFull.Load()
	if w.addDir("", "/x") {
		t.Fatal("added past the limit")
	}
	if w.retry() || inotifyFull.Load() != before+1 {
		t.Fatal("still full while the limit is the same")
	}
	os.WriteFile(inotifyWatchesFile, []byte(strconv.Itoa(inotifyWatchesWant)), 0o644)
	if !w.retry() || inotifyFull.Load() != before || !w.addDir("", "/x") {
		t.Fatal("not watching again after the limit was raised")
	}
}
