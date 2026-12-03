package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Three folders kept the same: a new file spreads, the newest change wins, the older version is
// kept in the trash folder, and a deletion is mirrored (to the trash) when asked for.
func TestFolderSyncRounds(t *testing.T) {
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	mk := func() []*fsyncPlace {
		ps := []*fsyncPlace{}
		for i, d := range dirs {
			st := &localStore{base: d, strict: true}
			p := &fsyncPlace{loc: "n/x/f" + string(rune('a'+i)), st: st, files: map[string]Entry{}, name: d}
			if err := fsyncWalk(st, "", "", p.files, 0); err != nil {
				t.Fatal(err)
			}
			ps = append(ps, p)
		}
		return ps
	}
	write := func(d, rel, body string, mod time.Time) {
		f := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(f, mod, mod)
	}
	read := func(d, rel string) string { b, _ := os.ReadFile(filepath.Join(d, rel)); return string(b) }
	nop := func(string) {}
	logf := func(f string, v ...any) { t.Logf(f, v...) }
	now := time.Now().Add(-time.Hour)

	// 1: a new file on the first folder reaches the other two
	write(dirs[0], "docs/a.txt", "one", now)
	prev, res := fsyncReconcile(mk(), nil, true, nop, logf)
	if res.Copied != 2 || read(dirs[1], "docs/a.txt") != "one" || read(dirs[2], "docs/a.txt") != "one" {
		t.Fatalf("round 1: copied %d, got %q %q", res.Copied, read(dirs[1], "docs/a.txt"), read(dirs[2], "docs/a.txt"))
	}
	// 2: nothing changed, nothing moves
	prev, res = fsyncReconcile(mk(), prev, true, nop, logf)
	if res.Copied != 0 || res.Deleted != 0 {
		t.Fatalf("round 2 should be quiet: %+v", res)
	}
	// 3: changed in two places: the one modified last wins, the other version is kept
	write(dirs[1], "docs/a.txt", "older edit", now.Add(10*time.Minute))
	write(dirs[2], "docs/a.txt", "newest edit", now.Add(20*time.Minute))
	prev, res = fsyncReconcile(mk(), prev, true, nop, logf)
	for i, d := range dirs {
		if read(d, "docs/a.txt") != "newest edit" {
			t.Fatalf("round 3: folder %d has %q", i, read(d, "docs/a.txt"))
		}
	}
	if res.Conflict != 1 {
		t.Fatalf("round 3: want 1 conflict, got %+v", res)
	}
	day := time.Now().Format("2006-01-02")
	if read(dirs[1], filepath.Join(fsyncTrash, day, "docs/a.txt")) != "older edit" {
		t.Fatal("round 3: the losing version was not kept in the trash folder")
	}
	// 4: deleted on one folder: removed from the others, into their trash
	os.Remove(filepath.Join(dirs[0], "docs/a.txt"))
	prev, res = fsyncReconcile(mk(), prev, true, nop, logf)
	if res.Deleted != 2 {
		t.Fatalf("round 4: want 2 removed, got %+v", res)
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "docs/a.txt")); err == nil {
			t.Fatalf("round 4: %s still has the file", d)
		}
	}
	// 5: deletions not mirrored: a removed file comes back
	write(dirs[0], "b.txt", "keep me", now)
	prev, _ = fsyncReconcile(mk(), prev, false, nop, logf)
	os.Remove(filepath.Join(dirs[2], "b.txt"))
	_, res = fsyncReconcile(mk(), prev, false, nop, logf)
	if read(dirs[2], "b.txt") != "keep me" || res.Deleted != 0 {
		t.Fatalf("round 5: the file did not come back: %+v", res)
	}
}
