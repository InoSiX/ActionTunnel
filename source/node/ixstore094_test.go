package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// putTestIx saves ix as the copy of its device (tests).
func putTestIx(t *testing.T, a *App, ix *FolderIndex) {
	t.Helper()
	if a.ix == nil {
		a.ix = newIxStore(a.dir, make([]byte, 32))
	}
	if err := a.ix.replaceSlice(ix.Node, "b", 1, ix.At, append([]IndexEntry{}, ix.Entries...)); err != nil {
		t.Fatal(err)
	}
}

func ixAll(t *testing.T, s *ixStore, node, prefix string) []string {
	var out []string
	if err := s.scan(node, prefix, func(e IndexEntry) bool { out = append(out, e.P); return true }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIxCmpOrder(t *testing.T) {
	if !(ixCmp("a", "a/x") < 0 && ixCmp("a/x", "a-b") < 0 && ixCmp("a-b", "a0") < 0) {
		t.Fatal("component order")
	}
}

// changes touch only the pieces they fall in, and a folder removed goes with everything in it
func TestIxStoreApply(t *testing.T) {
	s := newIxStore(t.TempDir(), make([]byte, 32))
	var es []IndexEntry
	for i := 0; i < 3*ixChunkN; i++ {
		es = append(es, IndexEntry{P: fmt.Sprintf("F/d%02d/f%05d", i/500, i), S: int64(i)})
	}
	for d := 0; d*500 < 3*ixChunkN; d++ {
		es = append(es, IndexEntry{P: fmt.Sprintf("F/d%02d", d), D: true})
	}
	if err := s.replaceSlice("n", "b", 1, 1, es); err != nil {
		t.Fatal(err)
	}
	m := s.meta("n")
	if m.Count != int64(len(es)) || len(m.Chunks) != 4 {
		t.Fatalf("chunks %d count %d", len(m.Chunks), m.Count)
	}
	before := map[string]bool{}
	for _, c := range m.Chunks {
		before[c.File] = true
	}
	ops := []ixOp{{P: "F/d00/f00003", Del: true}, {P: "F/d00/new", E: &IndexEntry{S: 7}}}
	if err := s.apply("n", 2, 2, ops); err != nil {
		t.Fatal(err)
	}
	m2 := s.meta("n")
	same := 0
	for _, c := range m2.Chunks {
		if before[c.File] {
			same++
		}
	}
	if same != len(m.Chunks)-1 || m2.Ver != 2 || m2.Count != m.Count {
		t.Fatalf("only one piece should change: same %d of %d, ver %d count %d", same, len(m.Chunks), m2.Ver, m2.Count)
	}
	got := ixAll(t, s, "n", "F/d00")
	if got[0] != "F/d00" || contains(got, "F/d00/f00003") || !contains(got, "F/d00/new") {
		t.Fatalf("after apply: %v", got[:5])
	}
	// a whole folder that spans pieces
	if err := s.apply("n", 3, 3, []ixOp{{P: "F/d03", Del: true}}); err != nil {
		t.Fatal(err)
	}
	if got := ixAll(t, s, "n", "F/d03"); len(got) != 0 {
		t.Fatalf("folder left: %d", len(got))
	}
	if len(ixAll(t, s, "n", "")) != len(es)-501 {
		t.Fatal("count after folder delete")
	}
	// unreferenced pieces are removed
	ents, _ := os.ReadDir(filepath.Join(s.dir, "n"))
	if len(ents) > len(s.meta("n").Chunks)+2 {
		t.Fatalf("old pieces left: %d files for %d chunks", len(ents), len(s.meta("n").Chunks))
	}
	// reopened from disk
	s2 := newIxStore(filepath.Dir(s.dir), make([]byte, 32))
	if m := s2.meta("n"); m == nil || m.Ver != 3 {
		t.Fatal("not reloaded")
	}
}

func TestIxDiff(t *testing.T) {
	s := newIxStore(t.TempDir(), make([]byte, 32))
	s.replaceSlice("n", "b", 1, 1, []IndexEntry{{P: "F/a", D: true}, {P: "F/a/x"}, {P: "F/b", S: 1}, {P: "G/z"}})
	ops, err := s.ixDiff("n", "F", []IndexEntry{{P: "F/b", S: 2}, {P: "F/c"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 3 || !ops[0].Del || ops[0].P != "F/a" || ops[1].E.S != 2 || ops[2].P != "F/c" {
		t.Fatalf("%+v", ops)
	}
	s.apply("n", 2, 2, ops)
	if got := ixAll(t, s, "n", ""); fmt.Sprint(got) != "[F/b F/c G/z]" {
		t.Fatal(got)
	}
}

// a keeper gets only the changes since its version, and the whole index when it is behind the log
func TestIxPeerDelta(t *testing.T) {
	src := newTestApp(t)
	src.ix = newIxStore(src.dir, make([]byte, 32))
	dir := t.TempDir()
	for i := 0; i < 50; i++ {
		writeN(t, filepath.Join(dir, "sub", fmt.Sprintf("f%02d", i)), 1)
	}
	src.node.Folders = []Folder{{Name: "W", Path: dir}}
	live = &liveIndexes{trees: map[string]*liveTree{}}
	defer func() {
		tr := live.get("W")
		live.sync(src, nil, nil)
		tr.wmu.Lock() // wait for it to be done with the files
		tr.wmu.Unlock()
	}()
	src.refreshOwnIndex()
	waitFor(t, func() bool { return live.get("W").lastRead.Load() > 0 })
	m := src.ix.meta("n1")
	if m == nil || m.Count != 52 || m.Base == "" {
		t.Fatalf("own index %+v", m)
	}
	ask := func(q string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		src.hPeerIndex(w, httptest.NewRequest("GET", "/api/peer/index?"+q, nil))
		return w
	}
	if w := ask(fmt.Sprintf("v=2&base=%s&ver=%d", m.Base, m.Ver)); w.Code != 304 {
		t.Fatal("current copy", w.Code)
	}
	// a change: one file added
	writeN(t, filepath.Join(dir, "new.txt"), 3)
	live.get("W").queue("new.txt")
	live.get("W").apply()
	m2 := src.ix.meta("n1")
	if m2.Ver <= m.Ver || m2.Count != 53 {
		t.Fatalf("after change %+v", m2)
	}
	w := ask(fmt.Sprintf("v=2&base=%s&ver=%d", m.Base, m.Ver))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-at-index2" {
		t.Fatal(w.Code)
	}
	if body := gunzipStr(t, w.Body.Bytes()); !strings.Contains(body, `"mode":"delta"`) || strings.Contains(body, "sub/f01") {
		t.Fatalf("not a delta: %s", body)
	}
	if body := gunzipStr(t, ask("v=2&base=other&ver=1").Body.Bytes()); !strings.Contains(body, `"mode":"full"`) || !strings.Contains(body, "sub/f49") {
		t.Fatal("a copy of another base should get everything")
	}
	if body := gunzipStr(t, ask("since=0").Body.Bytes()); !strings.Contains(body, `"entries":[`) || !strings.Contains(body, "new.txt") {
		t.Fatal("old format")
	}
	_ = http.StatusOK
	_ = time.Second
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func gunzipStr(t *testing.T, b []byte) string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(gz)
	return string(out)
}
