package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// packing in Go (no bsdtar): zip and tar.gz come back with the same files
func TestPackGo(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a", "one.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(dir, "a", "sub", "two.txt"), bytes.Repeat([]byte("x"), 70000), 0o644)
	st := &localStore{base: dir}
	open := func(Loc) (Store, error) { return &remoteish{st}, nil } // not a *localStore: the Go path
	src := Loc{Kind: "n", ID: "x", Folder: "f", Path: "a"}
	for _, f := range []string{"zip", "tgz", "store"} {
		var items []jobItem
		var total int64
		walkStore(st, src, "a", &items, &total, false)
		q := &JobQueue{}
		j := &Job{JobSpec: JobSpec{Format: f}}
		var out bytes.Buffer
		var n atomic.Int64
		if err := q.pack(j, "", []Loc{src}, items, open, &out, &n); err != nil {
			t.Fatal(f, err)
		}
		name := filepath.Join(dir, "out"+arcFormats[f].ext)
		os.WriteFile(name, out.Bytes(), 0o644)
		got := map[string]int{}
		if err := walkArchive(name, name, func(e arcEntry, r io.Reader) error {
			if r != nil {
				b, _ := io.ReadAll(r)
				got[e.Name] = len(b)
			}
			return nil
		}); err != nil {
			t.Fatal(f, err)
		}
		if got["a/one.txt"] != 5 || got["a/sub/two.txt"] != 70000 || n.Load() != 70005 {
			t.Fatalf("%s: %v read %d", f, got, n.Load())
		}
	}
}

type remoteish struct{ Store }

// with libarchive: every format packs, and reads back through walkLib / walkArchive
func TestPackLib(t *testing.T) {
	if bsdtar() == "" {
		t.Skip("no bsdtar")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a", "one.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(dir, "a", "sub", "two.txt"), bytes.Repeat([]byte("x"), 70000), 0o644)
	st := &localStore{base: dir}
	open := func(Loc) (Store, error) { return st, nil }
	src := Loc{Kind: "n", ID: "x", Folder: "f", Path: "a"}
	for f, af := range arcFormats {
		q := &JobQueue{a: &App{dir: dir}}
		j := &Job{JobSpec: JobSpec{Format: f}}
		var out bytes.Buffer
		var n atomic.Int64
		if err := q.pack(j, af.flag, []Loc{src}, nil, open, &out, &n); err != nil {
			t.Fatal(f, err)
		}
		name := filepath.Join(dir, "out-"+f+af.ext)
		os.WriteFile(name, out.Bytes(), 0o644)
		got := map[string]int{}
		if err := walkLib(bsdtar(), name, func(e arcEntry, r io.Reader) error {
			if r != nil {
				b, _ := io.ReadAll(r)
				got[e.Name] = len(b)
			}
			return nil
		}); err != nil {
			t.Fatal(f, err)
		}
		if got["a/one.txt"] != 5 || got["a/sub/two.txt"] != 70000 {
			t.Fatalf("%s: %v", f, got)
		}
	}
}
