package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSameVideoFingerprint(t *testing.T) {
	m := &mirror{}
	body := bytes.Repeat([]byte("v"), 2<<20)
	ask := func(raw string) (string, *http.Response) {
		u, _ := url.Parse(raw)
		resp := &http.Response{Header: http.Header{}, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}
		return m.videoFingerprint(mirrorItem{u: u}, resp), resp
	}
	a, resp := ask("https://x.example/vfile/a.mp4?t=1")
	b, _ := ask("https://y.example/media/b.mp4")
	if a == "" || a != b {
		t.Fatalf("%q %q", a, b)
	}
	if got, _ := io.ReadAll(resp.Body); !bytes.Equal(got, body) {
		t.Fatal("the bytes read to tell it apart were lost")
	}
}

func TestWebsiteSameVideoOnce(t *testing.T) {
	allowLoopbackDial(t)
	video := bytes.Repeat([]byte("0123456789abcdef"), 128<<10) // 2 MB
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<title>T</title><video controls src="/a/one.mp4"></video><a href="/b/two.mp4">two</a>`)
			return
		}
		sent.Add(1)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", fmt.Sprint(len(video)))
		w.Write(video)
	}))
	defer srv.Close()
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Direct = true
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{srv.URL + "/"}, new(int), 10, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatal(st)
	}
	var mp4s []string
	page := ""
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			switch {
			case strings.HasSuffix(p, ".mp4"):
				mp4s = append(mp4s, filepath.Base(p))
			case filepath.Base(p) == "index.html":
				b, _ := os.ReadFile(p)
				page = string(b)
			}
		}
		return nil
	})
	if len(mp4s) != 1 || strings.Count(page, `/`+mp4s[0]+`"`)+strings.Count(page, `"`+mp4s[0]+`"`) < 2 || j.FilesDone != j.Files {
		t.Fatalf("saved %v, %d/%d files, page: %s", mp4s, j.FilesDone, j.Files, page)
	}
}
