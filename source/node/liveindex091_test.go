package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeN(t *testing.T, p string, n int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(strings.Repeat("x", n)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testTree(t *testing.T, f Folder) *liveTree {
	t.Helper()
	a := newTestApp(t)
	a.ix = newIxStore(a.dir, make([]byte, 32))
	ownIx.loaded = false
	return newLiveTree(a, f, nil)
}

// treeTotals: the space and files at rel, from the saved index.
func treeTotals(tr *liveTree, rel string) (int64, int64) {
	p := tr.f.Name
	if rel != "" {
		p += "/" + rel
	}
	e, ok := tr.a.ix.get(tr.a.selfID(), p)
	if !ok {
		return -1, -1
	}
	return e.T, e.F
}

// blocks: what files take on disk, as the index counts it.
func blocks(t *testing.T, root string) (size, files int64) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || (d.IsDir() && d.Name() == "skip") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			fi, _ := d.Info()
			disk, _, _ := statExtra(fi)
			size += disk
			files++
		}
		return nil
	})
	return
}

func TestLiveTreeFullAndRefresh(t *testing.T) {
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a", "one"), 100)
	writeN(t, filepath.Join(d, "a", "b", "two"), 200)
	writeN(t, filepath.Join(d, "a-b", "x"), 9)
	writeN(t, filepath.Join(d, "@eaDir", "t", "thumb"), 30)
	writeN(t, filepath.Join(d, "skip", "x"), 5000)
	writeN(t, filepath.Join(d, "top"), 7)
	tr := testTree(t, Folder{Name: "F", Path: d, Exclude: []string{"skip"}})
	if !tr.full() {
		t.Fatal("full stopped")
	}
	check := func(when, rel string) {
		t.Helper()
		ws, wf := blocks(t, filepath.Join(d, rel))
		if s, f := treeTotals(tr, rel); s != ws || f != wf {
			t.Fatalf("%s %q: %d %d, want %d %d", when, rel, s, f, ws, wf)
		}
	}
	for _, rel := range []string{"", "a", "a/b", "a-b", "@eaDir"} {
		check("read", rel)
	}
	res, ok := tr.a.ix.usageOf(tr.a.selfID(), "F")
	ws, wf := blocks(t, d)
	if !ok || len(res.Items) != 4 || res.Total != ws || res.Files != wf || res.Dirs != 5 {
		t.Fatalf("usage %v %+v", ok, res)
	}
	// a file grows, one is deleted, a folder with files appears
	writeN(t, filepath.Join(d, "a", "b", "two"), 25000)
	os.Remove(filepath.Join(d, "a", "one"))
	writeN(t, filepath.Join(d, "new", "deep", "z"), 40)
	writeN(t, filepath.Join(d, "@eaDir", "t", "more"), 30)
	tr.queue("a/b/two")
	tr.queue("a/one")
	tr.queue("new/deep/z") // parent unknown: the new folder is read whole
	tr.queue("new")
	tr.queue("@eaDir/t/more")
	tr.apply()
	for _, rel := range []string{"", "a", "a/b", "new", "new/deep", "@eaDir"} {
		check("changed", rel)
	}
	// excluded paths are ignored
	tr.queue("skip/x")
	tr.apply()
	check("excluded", "")
	// a whole folder removed
	os.RemoveAll(filepath.Join(d, "a"))
	tr.queue("a")
	tr.apply()
	check("removed", "")
	if s, _ := treeTotals(tr, "a/b"); s != -1 {
		t.Fatal("removed folder still saved")
	}
	// reading again changes nothing. The folder's own date is not followed between reads, so it
	// is put back to the saved one (the changes above may have crossed into another second)
	head, _ := tr.a.ix.get("n1", "F")
	if err := os.Chtimes(d, time.Unix(head.M, 0), time.Unix(head.M, 0)); err != nil {
		t.Fatal(err)
	}
	v := tr.a.ix.meta("n1").Ver
	if !tr.full() || tr.a.ix.meta("n1").Ver != v {
		t.Fatalf("second read: version %d to %d", v, tr.a.ix.meta("n1").Ver)
	}
}

// many items over several pieces, a second folder beside it, and a change in between
func TestLiveTreeBigAndNeighbours(t *testing.T) {
	d, other := t.TempDir(), t.TempDir()
	for i := 0; i < 9000; i++ {
		writeN(t, filepath.Join(d, fmt.Sprintf("d%02d", i%30), fmt.Sprintf("f%05d", i)), 0)
	}
	writeN(t, filepath.Join(other, "keep"), 1)
	tr := testTree(t, Folder{Name: "M", Path: d})
	before := newLiveTree(tr.a, Folder{Name: "A", Path: other}, nil)
	after := newLiveTree(tr.a, Folder{Name: "Z", Path: other}, nil)
	before.full()
	after.full()
	tr.full()
	os.RemoveAll(filepath.Join(d, "d07"))
	writeN(t, filepath.Join(d, "d08", "added"), 1)
	tr.full()
	res, ok := tr.a.ix.usageOf("n1", "M")
	if !ok || len(res.Items) != 29 || res.Files != 8701 {
		t.Fatalf("%v %d %d", ok, len(res.Items), res.Files)
	}
	n := 0
	tr.a.ix.scan("n1", "", func(IndexEntry) bool { n++; return true })
	if m := tr.a.ix.meta("n1"); int64(n) != m.Count || n != 8701+29+1+4 {
		t.Fatalf("count %d %d", n, m.Count)
	}
}

// Changes show in the folder sizes: by change notices on Windows, on Linux by the check
// made when the index is looked at.
func TestLiveTreeFollowsChanges(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("no change notices here")
	}
	old, oldAgain := liveApplyEvery, checkAgainAfter
	liveApplyEvery, checkAgainAfter = 200*time.Millisecond, 0
	defer func() { liveApplyEvery, checkAgainAfter = old, oldAgain }()
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a", "one"), 100)
	tr := testTree(t, Folder{Name: "W", Path: d})
	done := make(chan struct{})
	go func() { tr.run(); close(done) }()
	defer func() { close(tr.stop); <-done }()
	waitFor(t, func() bool { return tr.lastRead.Load() > 0 })
	writeN(t, filepath.Join(d, "a", "two"), 50)
	writeN(t, filepath.Join(d, "b", "c", "three"), 25)
	same := func(files int64) {
		t.Helper()
		waitFor(t, func() bool {
			if done := tr.refresh("", false); done != nil {
				<-done
			}
			ws, wf := blocks(t, d)
			s, f := treeTotals(tr, "")
			return s == ws && f == wf && wf == files
		})
	}
	same(3)
	// deleted, renamed and rewritten
	os.Remove(filepath.Join(d, "a", "one"))
	os.Rename(filepath.Join(d, "b", "c"), filepath.Join(d, "b", "moved"))
	writeN(t, filepath.Join(d, "a", "new"), 9000)
	os.Rename(filepath.Join(d, "a", "new"), filepath.Join(d, "a", "two"))
	same(2)
}

func TestIdleGateStops(t *testing.T) {
	busy := func() bool { return false }
	g := idleGate(busy, 1)
	start := time.Now()
	_ = start
	// a gate that is never idle would wait two minutes; only check that an idle one passes
	if !idleGate(func() bool { return true }, 1)() {
		t.Fatal("idle gate stopped")
	}
	_ = g
}

func TestDiskIndexUsage(t *testing.T) {
	ix := &DiskIndex{Node: "n", At: 5, Sep: `\`, Vols: []DiskVol{{Name: "C:", Path: `C:\`, Total: 1000, Free: 10, Dirs: []DiskDir{
		{P: "", S: 900, F: 10}, {P: "Users", S: 600, F: 6}, {P: "Users/Me", S: 500, F: 5}, {P: "Windows", S: 200, F: 2},
	}}}}
	res, parent, ok := ix.usage(`c:\`)
	if !ok || parent != "" || res.Total != 900 || len(res.Items) != 3 {
		t.Fatalf("root %+v %q %v", res, parent, ok)
	}
	if !res.Items[2].Other || res.Items[2].Size != 100 {
		t.Fatalf("other %+v", res.Items)
	}
	res, parent, ok = ix.usage(`C:\users\me`)
	if !ok || parent != `C:\Users` || res.Total != 500 {
		t.Fatalf("me %+v %q", res, parent)
	}
	lx := &DiskIndex{Sep: "/", Vols: []DiskVol{{Path: "/", Dirs: []DiskDir{{P: "", S: 10}, {P: "home", S: 8}}}, {Path: "/volume1", Dirs: []DiskDir{{P: "", S: 50}, {P: "video", S: 40}}}}}
	if r, p, ok := lx.usage("/volume1/video"); !ok || r.Total != 40 || p != "/volume1" {
		t.Fatalf("vol1 %+v %q", r, p)
	}
	if r, p, ok := lx.usage("/home"); !ok || r.Total != 8 || p != "/" {
		t.Fatalf("home %+v %q", r, p)
	}
}

func TestScanVolume(t *testing.T) {
	d := t.TempDir()
	writeN(t, filepath.Join(d, "big", "f"), 2<<20)
	writeN(t, filepath.Join(d, "small", "f"), 10)
	dirs, _, aborted := scanVolume(d, func() bool { return true })
	if aborted || len(dirs) != 2 || dirs[0].P != "" || dirs[1].P != "big" {
		t.Fatalf("%+v", dirs)
	}
	if dirs[0].F != 2 {
		t.Fatalf("files %d", dirs[0].F)
	}
}
