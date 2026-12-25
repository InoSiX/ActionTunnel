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

// Linked pages chosen in the window are saved with the page and open from its copy; a click
// while choosing does not leave the page.
func TestBrowseChooseLinkedPages(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	browseHeadlessOK = true
	defer func() { browseHeadlessOK = false; browseState.open = nil }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `<!doctype html><title>Root</title><body style="margin:0"><a href="/a" style="display:block;width:200px;height:100px"><img src="/p.png" style="width:200px;height:100px"></a><a href="/b" style="display:block;width:200px;height:100px">b</a><p>%s</p><script>document.addEventListener("click",()=>{location.href="/b"})</script>`, longText)
		case "/a":
			fmt.Fprintf(w, `<!doctype html><title>A</title><h1>page A</h1><a href="/">home</a><p>%s</p>`, longText)
		case "/b":
			fmt.Fprintf(w, `<!doctype html><title>B</title><h1>page B</h1><p>%s</p>`, longText)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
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
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	time.Sleep(2500 * time.Millisecond)
	var sz struct{ W, H float64 }
	if err := tab.eval(ctx, `({w:innerWidth,h:innerHeight})`, &sz); err != nil {
		t.Fatal(err)
	}
	click := func(x, y float64) {
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			if err := bs.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": "left", "clickCount": 1}, nil); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(700 * time.Millisecond)
	}
	click(sz.W-60, sz.H-86) // Choose linked pages
	click(100, 50)          // the thumbnail of A
	if shot := os.Getenv("AT_SHOT"); shot != "" {
		var r struct{ Data []byte }
		if bs.b.call(ctx, tab.session, "Page.captureScreenshot", nil, &r) == nil {
			os.WriteFile(shot, r.Data, 0o600)
		}
	}
	var here string
	if err := tab.eval(ctx, `location.pathname`, &here); err != nil || here != "/" {
		t.Fatalf("a click while choosing left the page: %q %v", here, err)
	}
	click(sz.W-60, sz.H-36) // Download
	var j *Job
	for i := 0; i < 400 && (j == nil || j.Finished == 0); i++ {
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
	pages := map[string]string{}
	filepath.Walk(out, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && strings.HasSuffix(p, ".html") {
			b, _ := os.ReadFile(p)
			pages[filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p)] = string(b)
		}
		return nil
	})
	var root, pageA string
	for k, v := range pages {
		switch {
		case k == "a/index.html":
			pageA = v
		case strings.Contains(v, "<title>Root</title>"):
			root = v
		case strings.Contains(v, "page B"):
			t.Errorf("a page that was not chosen was saved: %s", k)
		}
	}
	if !strings.Contains(pageA, "page A") || !strings.Contains(pageA, `href="../index.html"`) {
		t.Errorf("page A: %d pages\n%s\n%v", len(pages), pageA, j.Log)
	}
	if !strings.Contains(root, `href="a/index.html"`) || !strings.Contains(root, `href="`+s.URL+`/b"`) {
		t.Errorf("root:\n%s", root)
	}
}

// A window that stayed open while Action Tunnel restarted is taken over again: no second
// browser is started, and its pages get their button back.
func TestBrowseTakesOverOpenWindow(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	browseHeadlessOK = true
	defer func() { browseHeadlessOK = false; browseState.open = nil }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><title>%s</title><p>%s</p>`, r.URL.Path, longText)
	}))
	defer s.Close()
	a, h, _ := loginTestApp(t)
	a.node.Folders = []Folder{{Name: "Saves", Path: t.TempDir()}}
	a.power = &PowerState{}
	a.jobs = newJobQueue(a)
	go a.jobs.run()
	open := func(addr string) {
		req := httptest.NewRequest("POST", "/api/webbrowse", strings.NewReader(`{"dst":"n/n1/Saves/Web","url":"`+addr+`"}`))
		req.RemoteAddr = "127.0.0.1:5000"
		req.Header.Set("X-AT", "1")
		req.Header.Set("Authorization", "Bearer "+tokRoot)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	open(s.URL + "/first")
	old := browseState.open
	time.Sleep(2 * time.Second)
	// the restart: the connection is gone, the browser stays
	proc := old.b.proc
	old.b.proc = nil
	defer proc.Kill()
	old.cancel()
	old.b.ws.Close()
	browseState.open = nil
	time.Sleep(time.Second)

	open(s.URL + "/second")
	bs := browseState.open
	defer bs.close()
	if bs.b.proc != nil {
		t.Fatal("a second browser was started")
	}
	time.Sleep(3 * time.Second)
	bs.mu.Lock()
	tabs := []*browseTab{}
	for _, x := range bs.tabs {
		tabs = append(tabs, x)
	}
	bs.mu.Unlock()
	if len(tabs) != 2 {
		t.Fatalf("tabs: %d", len(tabs))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, tab := range tabs {
		var got struct {
			Path string
			N    int
		}
		if err := tab.eval(ctx, `({path:location.pathname,n:document.querySelectorAll("#at-browse-ui").length})`, &got); err != nil || got.N != 1 {
			t.Errorf("%s: %d buttons (%v)", got.Path, got.N, err)
		}
		// and the button works
		before := len(bs.jobs)
		bs.b.call(ctx, tab.session, "Page.bringToFront", nil, nil)
		var sz struct{ W, H float64 }
		tab.eval(ctx, `({w:innerWidth,h:innerHeight})`, &sz)
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			bs.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": sz.W - 60, "y": sz.H - 36, "button": "left", "clickCount": 1}, nil)
		}
		n := before
		for i := 0; i < 100 && n == before; i++ {
			time.Sleep(200 * time.Millisecond)
			bs.mu.Lock()
			n = len(bs.jobs)
			bs.mu.Unlock()
		}
		if n != before+1 {
			t.Errorf("%s: the button did nothing", got.Path)
		}
	}
}
