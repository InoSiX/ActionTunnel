package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDupeScan(t *testing.T) {
	a := newTestApp(t)
	a.indexes = map[string]*FolderIndex{}
	dir := t.TempDir()
	a.node.Folders = []Folder{{Name: "Media", Path: dir}}
	putTestRec(t, a, "node", "n1", NodeRec{Name: "PC", Folders: []string{"Media"}})
	putTestRec(t, a, "node", "n2", NodeRec{Name: "NAS", Folders: []string{"Backup"}})
	big := bytes.Repeat([]byte("x"), dupeHeadBytes+10)
	big2 := append(append([]byte{}, big[:len(big)-1]...), 'y') // same start, other end
	write := func(rel string, b []byte) IndexEntry {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return IndexEntry{P: "Media/" + rel, S: int64(len(b))}
	}
	a.indexes["n1"] = &FolderIndex{Node: "n1", At: 1, Entries: []IndexEntry{
		write("a/photo.jpg", []byte("same bytes")), write("b/copy.jpg", []byte("same bytes")),
		write("c/photo.jpg", []byte("other bytes")), write("big1.bin", big), write("big2.bin", big2), write("big3.bin", big),
		write("x/desktop.ini", []byte("ini")), write("y/desktop.ini", []byte("ini")),
	}}
	a.indexes["n2"] = &FolderIndex{Node: "n2", At: 1, Entries: []IndexEntry{{P: "Backup/photo.jpg", S: 10}}}
	u := &UserRec{Name: "bob", Status: "active", Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*:Media", "*:Backup"}}
	anySize := true
	run := func(scope, match string) *dupeScan {
		s := &dupeScan{ID: "t", Owner: "bob", Scope: scope, Match: match, AnySize: anySize, State: "running", stop: make(chan struct{})}
		if scope == "local" {
			s.Node = "n1"
		}
		a.runDupeScan(s, &Ctx{U: u, Name: "bob"})
		if s.State != "done" {
			t.Fatalf("%s/%s: state %s %s", scope, match, s.State, s.Err)
		}
		return s
	}
	s := run("local", "name")
	if len(s.Groups) != 1 || s.Groups[0].Key != "photo.jpg" || len(s.Groups[0].Files) != 2 || s.Groups[0].Same {
		t.Fatalf("local names: %+v", s.Groups)
	}
	if s = run("cluster", "name"); len(s.Groups) != 1 || len(s.Groups[0].Files) != 3 {
		t.Fatalf("cluster names: %+v", s.Groups)
	}
	// 0.9.4: by default a name match needs the same size too; photo.jpg's copies differ in size
	anySize = false
	if s = run("cluster", "name"); len(s.Groups) != 1 || len(s.Groups[0].Files) != 2 || !s.Groups[0].Same || s.NameOnly != 0 {
		t.Fatalf("names with sizes: %+v (left %d)", s.Groups, s.NameOnly)
	}
	if s = run("local", "name"); len(s.Groups) != 0 || s.NameOnly != 1 {
		t.Fatalf("local names with sizes: %+v (left %d)", s.Groups, s.NameOnly)
	}
	anySize = true
	// quick: the three big files start alike; the small pair matches. NAS is offline: skipped
	s = run("cluster", "quick")
	if len(s.Groups) != 2 || len(s.Groups[0].Files) != 3 || s.Groups[0].Waste != 2*int64(len(big)) {
		t.Fatalf("quick: %+v", s.Groups)
	}
	if s.Skipped != 1 || s.SkipNote == "" {
		t.Fatalf("an offline device's file should be skipped: %d %q", s.Skipped, s.SkipNote)
	}
	// exact: big2 differs at its end
	s = run("local", "exact")
	if len(s.Groups) != 2 || len(s.Groups[0].Files) != 2 || s.Groups[1].Files[1].Name != "copy.jpg" {
		t.Fatalf("exact: %+v", s.Groups)
	}
	// a folder the account may not open is not read
	u.Folders = []string{"*:Backup"}
	if s = run("local", "quick"); len(s.Groups) != 0 || s.Files != 0 {
		t.Fatalf("permission ignored: %+v", s)
	}
}
