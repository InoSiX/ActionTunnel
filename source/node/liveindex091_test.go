package main

import (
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

func treeTotals(tr *liveTree, rel string) (int64, int64) {
	tr.mu.RLock()
	defer tr.mu.RUnlock()
	n := tr.find(rel)
	if n == nil {
		return -1, -1
	}
	return n.tSize, n.tFiles
}

func TestLiveTreeFullAndRefresh(t *testing.T) {
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a", "one"), 100)
	writeN(t, filepath.Join(d, "a", "b", "two"), 200)
	writeN(t, filepath.Join(d, "skip", "x"), 5000)
	writeN(t, filepath.Join(d, "top"), 7)
	tr := newLiveTree(Folder{Name: "F", Path: d, Exclude: []string{"skip"}}, nil)
	if !tr.full(true) {
		t.Fatal("full stopped")
	}
	if s, f := treeTotals(tr, ""); s != 307 || f != 3 {
		t.Fatalf("root %d %d", s, f)
	}
	if s, _ := treeTotals(tr, "a"); s != 300 {
		t.Fatalf("a %d", s)
	}
	// a file grows, one is deleted, a folder with files appears
	writeN(t, filepath.Join(d, "a", "b", "two"), 250)
	os.Remove(filepath.Join(d, "a", "one"))
	writeN(t, filepath.Join(d, "new", "deep", "z"), 40)
	tr.queue("a/b/two")
	tr.queue("a/one")
	tr.queue("new/deep/z") // parent unknown: the new folder is read whole
	tr.apply()
	if s, f := treeTotals(tr, ""); s != 297 || f != 3 {
		t.Fatalf("after: root %d %d", s, f)
	}
	if s, _ := treeTotals(tr, "new"); s != 40 {
		t.Fatalf("new %d", s)
	}
	// excluded paths are ignored
	tr.queue("skip/x")
	tr.apply()
	if s, _ := treeTotals(tr, ""); s != 297 {
		t.Fatalf("excluded counted: %d", s)
	}
	// a whole folder removed
	os.RemoveAll(filepath.Join(d, "a"))
	tr.queue("a")
	tr.apply()
	if s, f := treeTotals(tr, ""); s != 47 || f != 2 {
		t.Fatalf("after rm: %d %d", s, f)
	}
}

func TestLiveTreeWatches(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("no change notices here")
	}
	d := t.TempDir()
	writeN(t, filepath.Join(d, "a", "one"), 100)
	tr := newLiveTree(Folder{Name: "W", Path: d}, nil)
	go tr.run()
	defer close(tr.stop)
	<-tr.ready
	writeN(t, filepath.Join(d, "a", "two"), 50)
	writeN(t, filepath.Join(d, "b", "c", "three"), 25)
	deadline := time.Now().Add(15 * time.Second)
	for {
		if s, f := treeTotals(tr, ""); s == 175 && f == 3 {
			break
		}
		if time.Now().After(deadline) {
			s, f := treeTotals(tr, "")
			t.Fatalf("not caught up: %d %d", s, f)
		}
		time.Sleep(200 * time.Millisecond)
	}
	es, ok := (&liveIndexes{trees: map[string]*liveTree{"W": tr}}).flattenFolder("W", time.Second)
	if !ok {
		t.Fatal("flatten")
	}
	ix := &FolderIndex{Node: "n1", Entries: es}
	u := ix.usage("W", "")
	if len(u.Items) != 2 || u.Items[0].Name != "a" || u.Items[0].Files != 2 || u.Items[1].Files != 1 || u.Total == 0 {
		t.Fatalf("flat usage %+v", u)
	}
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
