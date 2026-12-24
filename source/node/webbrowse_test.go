package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Browse and download, in a real browser: a click on the window's own button saves the page as
// it is on screen (also what only its script drew), with its pictures and video, as a job.
func TestBrowseAndDownload(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	browseHeadlessOK = true
	defer func() { browseHeadlessOK = false; browseState.open = nil }()
	tmp := t.TempDir()
	clip := makeClip(t, filepath.Join(tmp, "v.webm"), 3, "320x180")
	// a player in a frame from another site, as many video sites have it
	inFrame := makeClip(t, filepath.Join(tmp, "f.webm"), 2, "160x90")
	var player string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/player":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><video src="/framed.webm" muted autoplay></video>`)
		case "/framed.webm":
			w.Header().Set("Content-Type", "video/webm")
			w.Write(inFrame)
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<!doctype html><html><head><title>Shown</title><link rel="stylesheet" href="/s.css"></head><body><p>%s</p><img src="/p.png"><video id="v" src="/clip.webm" muted autoplay></video><iframe src="%s"></iframe>
<script>document.body.insertAdjacentHTML("afterbegin","<h1>drawn by script</h1>")</script></body></html>`, longText, player)
		case "/s.css":
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte("body{margin:1px}"))
		case "/p.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("\x89PNG picture"))
		case "/clip.webm":
			w.Header().Set("Content-Type", "video/webm")
			w.Write(clip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	player = strings.Replace(s.URL, "127.0.0.1", "localhost", 1) + "/player"
	a, h, _ := loginTestApp(t)
	out := t.TempDir()
	a.node.Folders = []Folder{{Name: "Saves", Path: out}}
	a.power = &PowerState{}
	a.jobs = newJobQueue(a)
	go a.jobs.run()

	req := httptest.NewRequest("POST", "/api/webbrowse", strings.NewReader(`{"dst":"n/n1/Saves/Web","url":"`+s.URL+`/"}`))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("X-AT", "1")
	req.Header.Set("Authorization", "Bearer "+tokRoot)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	bs := browseState.open
	defer bs.close()
	var tab *browseTab
	bs.mu.Lock()
	for _, x := range bs.tabs {
		tab = x
	}
	bs.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	time.Sleep(2500 * time.Millisecond)
	// a window a person browses in is not labelled as automated
	var automated bool
	if err := tab.eval(ctx, `navigator.webdriver`, &automated); err != nil || automated {
		t.Errorf("navigator.webdriver = %v (%v)", automated, err)
	}
	var sz struct{ W, H float64 }
	if err := tab.eval(ctx, `({w:innerWidth,h:innerHeight})`, &sz); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		if err := bs.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": sz.W - 60, "y": sz.H - 36, "button": "left", "clickCount": 1}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var j *Job
	for i := 0; i < 300 && (j == nil || j.Finished == 0); i++ {
		time.Sleep(200 * time.Millisecond)
		bs.mu.Lock()
		ids := append([]string{}, bs.jobs...)
		bs.mu.Unlock()
		if len(ids) == 1 {
			j = a.jobs.snapshot(a.jobs.get(ids[0]))
		}
	}
	if j == nil || j.Status != "done" {
		t.Fatalf("job: %+v", j)
	}
	// the window stays where it is, to browse on
	if err := bs.b.call(ctx, tab.session, "Page.navigate", map[string]any{"url": "about:blank"}, nil); err != nil {
		t.Fatal(err)
	}
	var page, pic, css, video, framed string
	filepath.Walk(out, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			switch filepath.Base(p) {
			case "index.html":
				page = string(b)
			case "p.png":
				pic = string(b)
			case "s.css":
				css = string(b)
			case "framed.webm":
				framed = string(b)
			case "clip.webm":
				video = string(b)
			}
		}
		return nil
	})
	if !strings.Contains(page, "<h1>drawn by script</h1>") || strings.Contains(page, "at-browse-ui") || !strings.Contains(page, "text/at-static") {
		t.Errorf("page:\n%s", page)
	}
	if pic != "\x89PNG picture" || !strings.Contains(css, "margin") || video != string(clip) {
		t.Errorf("files: picture %q, css %q, video %d of %d bytes; %v", pic, css, len(video), len(clip), j.Log)
	}
	if framed != string(inFrame) {
		t.Errorf("the framed player's video: %d of %d bytes; %v", len(framed), len(inFrame), j.Log)
	}
}
