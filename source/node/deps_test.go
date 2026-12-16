package main

import (
	"strings"
	"testing"
)

func TestDepCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range depCatalog {
		if seen[d.ID] || d.Name == "" || d.URL == "" || len(d.OS) == 0 {
			t.Fatalf("bad entry %+v", d)
		}
		seen[d.ID] = true
	}
	a := &App{}
	if a.depApplies(depByID("tightvnc"), "linux") || !a.depApplies(depByID("tightvnc"), "windows") {
		t.Fatal("tightvnc is Windows only")
	}
	if !a.depApplies(depByID("ffmpeg"), "synology") {
		t.Fatal("ffmpeg applies to a NAS")
	}
}

func TestDepLinks(t *testing.T) {
	page := `<a href="/download/2.8.88/tightvnc-2.8.88-gpl-setup-64bit.msi">x</a> <a href="https://www.tightvnc.com/download/2.8.88/tightvnc-2.8.88-gpl-setup-32bit.msi">`
	if m := tightvncMSI.FindString(page); m != "/download/2.8.88/tightvnc-2.8.88-gpl-setup-64bit.msi" {
		t.Fatalf("tightvnc link %q", m)
	}
	if m := vlcMSI.FindString(`<a href="vlc-3.0.21-win64.msi">vlc-3.0.21-win64.msi</a>`); m != "vlc-3.0.21-win64.msi" {
		t.Fatalf("vlc link %q", m)
	}
	if p := vncPassword(); len(p) != 8 {
		t.Fatal(p)
	}
}

func TestDepsAPI(t *testing.T) {
	f := recCluster(t)
	h := f.h
	if w := call(h, "GET", "/api/deps", tokGood, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"platform"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/api/deps/catalog", tokGood, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"tightvnc"`) {
		t.Fatalf("catalog: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/deps/install", tokRoot, `{"id":"tightvnc"}`); w.Code != 400 {
		t.Fatalf("tightvnc on linux: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/deps/install", tokRoot, `{"id":"nope"}`); w.Code != 400 {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
}

func TestDepKnownCacheAndPaths(t *testing.T) {
	depCacheClear()
	defer depCacheClear()

	a := newTestApp(t)
	if st := a.ensureDep("ffmpeg", nil); st == "" {
		t.Fatal("empty ensureDep state")
	}
	// Mark ffmpeg known-installed; subsequent ensureDep must return "installed" without re-probing.
	depKnownSet("ffmpeg", true)
	if st := a.ensureDep("ffmpeg", nil); st != "installed" {
		t.Fatalf("ensureDep with depKnownSet = %q, want installed", st)
	}
	// depInstallPath should point inside <a.dir>/bin when not found elsewhere, or to the resolved binary.
	p := a.depInstallPath("rclone", false)
	if p == "" {
		t.Fatal("expected non-empty depInstallPath for rclone")
	}
	depCacheClear()
	if depKnownGet("ffmpeg") {
		t.Fatal("depCacheClear did not clear ffmpeg")
	}
}
