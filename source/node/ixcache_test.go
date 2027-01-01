package main

import (
	"path/filepath"
	"testing"
	"time"
)

// A full cache whose pieces were all used "now or later" (Windows' coarse clock) must still
// evict one instead of crashing.
func TestIxCacheEvictsPieceUsedThisTick(t *testing.T) {
	s := &ixStore{dir: t.TempDir(), key: make([]byte, 32)}
	file := filepath.Join(s.dir, "c.dat")
	if err := s.writeSealed(file, []IndexEntry{{P: "a"}}); err != nil {
		t.Fatal(err)
	}
	ixCache.Lock()
	savedM, savedN := ixCache.m, ixCache.n
	ixCache.m = map[string]*ixCached{"other": {es: make([]IndexEntry, 1), used: time.Now().Add(time.Hour)}}
	ixCache.n = ixCacheMax
	ixCache.Unlock()
	defer func() {
		ixCache.Lock()
		ixCache.m, ixCache.n = savedM, savedN
		ixCache.Unlock()
	}()
	es, err := s.readChunk("", ixChunk{File: "c.dat"})
	if err != nil || len(es) != 1 {
		t.Fatalf("read: %v %v", es, err)
	}
}
