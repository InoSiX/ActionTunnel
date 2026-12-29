package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestMoonGone(t *testing.T) {
	un, st := moonGoneUnmap, moonGoneStop
	t.Cleanup(func() { moonGoneUnmap, moonGoneStop = un, st })
	for _, c := range []struct {
		file         string
		ports, stops int
	}{{"", 0, 0}, {`{"User":"actiontunnel","OpenUntil":1}`, 6, 1}, {`{"User":"actiontunnel"}`, 0, 1}, {`{"User":"mine","OpenUntil":5}`, 6, 0}} {
		var mu sync.Mutex
		ports, stops := 0, 0
		moonGoneUnmap = func(int, string) error { mu.Lock(); ports++; mu.Unlock(); return nil }
		moonGoneStop = func() { stops++ }
		a := &App{dir: t.TempDir()}
		f := filepath.Join(a.dir, "moonlight.json")
		if c.file != "" {
			os.WriteFile(f, []byte(c.file), 0o600)
		}
		a.moonGone()
		if _, err := os.Stat(f); ports != c.ports || stops != c.stops || err == nil {
			t.Fatalf("%q: %d ports, %d stops, file %v", c.file, ports, stops, err)
		}
	}
}
