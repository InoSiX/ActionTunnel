package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWebsiteDepthZero(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/s.css":
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, `body{background:url(bg.png)}`)
		case "/missing.png":
			http.NotFound(w, r)
		case "/bg.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte{0x89, 'P', 'N', 'G'})
		default:
			n++
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><head><title>T</title><link rel="stylesheet" href="/s.css"><link rel="next" href="/p%d"><link rel="amphtml" href="/amp%d"></head><body><a href="/p%d">next</a><img src="/missing.png"></body></html>`, n, n, n)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{srv.URL + "/"}, 0, 100, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if j.Files != 4 || j.FilesDone != 3 || j.Skipped != 1 {
		t.Fatalf("found %d saved %d skipped %d (%v), status %s", j.Files, j.FilesDone, j.Skipped, j.Reasons, st)
	}
	if n != 2 { // the reachability check, then the page
		t.Fatalf("%d pages fetched, want 2", n)
	}
	m, _ := filepath.Glob(filepath.Join(dir, "*", "Open *.html"))
	if len(m) != 1 {
		t.Fatal("no start page")
	}
	_ = os.Remove
}
