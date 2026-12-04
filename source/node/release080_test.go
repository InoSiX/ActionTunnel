package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWatchMarksFile(t *testing.T) {
	if got := marksName("Movie Night.mkv"); got != ".Movie Night.bookmarks" {
		t.Fatalf("marksName = %q", got)
	}
	if !isMarksFile(".Movie Night.bookmarks") || isMarksFile("Movie.bookmarks") || isMarksFile(".hidden") {
		t.Fatal("isMarksFile")
	}
	dir := t.TempDir()
	f := filepath.Join(dir, marksName("a.mp4"))
	m := watchMarks{File: "a.mp4", Marks: []watchMark{{ID: "1", T: 12.5, Note: "here"}}}
	if err := writeMarks(f, m); err != nil {
		t.Fatal(err)
	}
	if got := readMarks(f); len(got.Marks) != 1 || got.Marks[0].Note != "here" {
		t.Fatalf("read back %+v", got)
	}
	// rewriting works (hidden files cannot be overwritten by name on Windows)
	m.Marks = append(m.Marks, watchMark{ID: "2", T: 1})
	if err := writeMarks(f, m); err != nil || len(readMarks(f).Marks) != 2 {
		t.Fatal("rewrite", err)
	}
	// no bookmarks left: the file goes
	if err := writeMarks(f, watchMarks{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("the empty bookmarks file stayed")
	}
	// Files does not list it
	os.WriteFile(filepath.Join(dir, "a.mp4"), []byte("x"), 0o644)
	writeMarks(f, m)
	ls := &localStore{base: dir}
	ents, err := ls.List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if isMarksFile(e.Name) {
			t.Fatal("the bookmarks file is listed")
		}
	}
}

func TestOwnIPv4s(t *testing.T) {
	for _, ip := range ownIPv4s() {
		if ip == "127.0.0.1" {
			t.Fatal("loopback in ownIPv4s")
		}
	}
}
