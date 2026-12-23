package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var longText = strings.Repeat("An ordinary paragraph with things to read. ", 60)

func TestFindGate(t *testing.T) {
	pad := strings.Repeat("x9f", 60000)
	for _, c := range []struct {
		name, body string
		status     int
		hdr        string
		kind       string
		hard       bool
	}{
		{"cloudflare", `<title>Just a moment...</title><script>window._cf_chl_opt={}</script>`, 403, "", "human", true},
		{"header only", `<p>hm</p>`, 403, "challenge", "human", true},
		{"own script, status 200, the page's title", `<html><head><title>The real title</title><script>document.cookie="a=1";fetch("/?n=1")</script><script>` + pad + `</script></head><body></body></html>`, 200, "", "script", true},
		{"hold button", `<title>Shop</title><p>Press &amp; Hold to confirm you are a human (and not a bot).</p><div id="px-captcha"></div>`, 200, "", "human", true},
		{"no scripts", `<title>x</title><noscript>Please enable JavaScript</noscript><script>location.reload()</script><p>Loading</p>`, 200, "", "script", true},
		{"age wall", `<title>x</title><h1>Are you over 18?</h1><button>Yes, enter</button><button>Leave</button>`, 200, "", "age", true},
		{"cookie wall", `<title>x</title><p>Before you continue</p><button>Accept all</button>`, 200, "", "consent", true},
		{"age box over a page", `<title>x</title><div id="age-gate">You must be 18 years or older. Enter</div><p>` + longText + `</p>`, 200, "", "age", false},
		// pages that are pages
		{"article", `<title>How captchas work</title><p>Verify you are human: ` + longText + `</p><script src="https://www.google.com/recaptcha/api.js"></script>`, 200, "", "", false},
		{"cloudflare's script on a page", `<title>x</title><p>` + longText + `</p><script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script>`, 200, "", "", false},
		{"sign-in with captcha", `<title>Sign in</title><form>Email <input name="e"> Password <input type="password"><div class="g-recaptcha"></div></form><script src="https://www.google.com/recaptcha/api.js"></script>`, 200, "", "", false},
		{"short page", `<title>T</title><p>Welcome</p>`, 200, "", "", false},
		{"only a video", `<title>T</title><video src="a.mp4"></video><script>document.cookie="seen=1"</script>`, 200, "", "", false},
		{"plain 404", `<title>404</title><p>Not found</p>`, 404, "", "", false},
	} {
		h := http.Header{}
		if c.hdr != "" {
			h.Set("cf-mitigated", c.hdr)
		}
		g := findGate(htmlFacts([]byte(c.body), c.status, h))
		if (g == nil) != (c.kind == "") || g != nil && (g.Kind != c.kind || g.Hard != c.hard) {
			t.Errorf("%s: got %+v, want %q hard=%v", c.name, g, c.kind, c.hard)
		}
	}
}

func runSite(t *testing.T, j *Job, url string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{url}, new(int), 10, 500
	var st string
	(&JobQueue{}).execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	return dir, st
}

// A site's own verification script: status 200, the page's title, an empty page.
func ownShield(t *testing.T, script string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, _ := r.Cookie("shield"); c == nil {
			fmt.Fprintf(w, `<!doctype html><html><head><title>The page</title><script>%s</script></head><body></body></html>`, script)
			return
		}
		fmt.Fprintf(w, `<!doctype html><html><head><title>The page</title></head><body><h1>Real content</h1><p>%s</p></body></html>`, longText)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestWebsiteOwnVerificationScript(t *testing.T) {
	allowLoopbackDial(t)
	s := ownShield(t, `setTimeout(()=>{document.cookie="shield=1;path=/";location.reload()},2500)`)
	// directly: not saved as if it were the page, and the app knows to offer the browser
	j := &Job{}
	j.Direct = true
	_, st := runSite(t, j, s.URL+"/")
	if !strings.HasPrefix(st, "failed") || j.Gate == nil || j.Gate.Kind != "script" || !j.Gate.Hard {
		t.Fatalf("direct: %s, gate %+v", st, j.Gate)
	}
	// in the browser the script passes by itself
	testBrowser(t)
	testHumanHook = func(*cdpTab) { t.Error("the person was asked for a check that passes by itself") }
	defer func() { testHumanHook = nil }()
	j = &Job{}
	dir, st := runSite(t, j, s.URL+"/")
	b, _ := filepath.Glob(filepath.Join(dir, "*", "*", "index.html"))
	if !strings.HasPrefix(st, "done") || len(b) != 1 {
		t.Fatalf("browser: %s %v", st, b)
	}
	if x, _ := os.ReadFile(b[0]); !strings.Contains(string(x), "Real content") {
		t.Fatal("saved the verification script instead of the page")
	}
}

// The script puts the page in place without loading it again: what is saved is what is shown.
func TestWebsiteScriptPutsPageInPlace(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	s := ownShield(t, `document.cookie="other=1";setTimeout(()=>{document.body.innerHTML="<h1>Real content</h1><p>"+"word ".repeat(400)+"</p>"},300)`)
	dir, st := runSite(t, &Job{}, s.URL+"/")
	b, _ := filepath.Glob(filepath.Join(dir, "*", "*", "index.html"))
	if !strings.HasPrefix(st, "done") || len(b) != 1 {
		t.Fatalf("%s %v", st, b)
	}
	if x, _ := os.ReadFile(b[0]); !strings.Contains(string(x), "Real content</h1>") {
		t.Fatalf("saved what the server sent, not the page")
	}
}

// Opened in a visible browser: the page waits for the person, who changes it, then saves it.
func TestWebsiteAssist(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, _ := r.Cookie("in"); c != nil {
			fmt.Fprint(w, `<title>In</title><p>Behind the button</p>`)
			return
		}
		fmt.Fprintf(w, `<title>Out</title><p>%s</p><button id="go" onclick="document.cookie='in=1;path=/';location.reload()">go</button>`, longText)
	}))
	defer s.Close()
	j := &Job{ID: "j-assist"}
	j.Assist = true
	testHumanHook = func(tab *cdpTab) {
		tab.eval(context.Background(), `document.getElementById("go").click()`, nil)
		time.Sleep(2 * time.Second)
		hc := getHumanCheck("j-assist")
		hc.mu.Lock()
		hc.cont = true
		hc.mu.Unlock()
	}
	defer func() { testHumanHook = nil }()
	dir, st := runSite(t, j, s.URL+"/")
	b, _ := filepath.Glob(filepath.Join(dir, "*", "*", "index.html"))
	if !strings.HasPrefix(st, "done") || len(b) != 1 {
		t.Fatalf("%s %v", st, b)
	}
	if x, _ := os.ReadFile(b[0]); !strings.Contains(string(x), "Behind the button") {
		t.Fatalf("saved the page as it was before the person used it")
	}
}

// ---- progress ----

func TestWebsiteProgressWhileDownloading(t *testing.T) {
	allowLoopbackDial(t)
	const size = 24 << 20
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/long.mp4" {
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", fmt.Sprint(size))
			for i := 0; i < 48; i++ { // 24 MB in about 5 s
				w.Write(make([]byte, size/48))
				w.(http.Flusher).Flush()
				time.Sleep(100 * time.Millisecond)
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>T</title><p>%s</p><video src="/long.mp4"></video>`, longText)
	}))
	defer s.Close()
	j := &Job{}
	j.Direct = true
	q := &JobQueue{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{s.URL + "/"}, new(int), 5, 500
	end := make(chan string, 1)
	go func() {
		q.execWebsite(j, &localStore{base: t.TempDir()}, Loc{}, func(s, m string) { end <- s + " " + m })
	}()
	good, last := 0, int64(0)
	for st := ""; st == ""; {
		select {
		case st = <-end:
			if !strings.HasPrefix(st, "done") {
				t.Fatal(st)
			}
		case <-time.After(400 * time.Millisecond):
			q.mu.Lock()
			d, tot, sp, cur := j.Done, j.Total, j.Speed, j.Current
			q.mu.Unlock()
			if d < last {
				t.Errorf("done went back from %d to %d", last, d)
			}
			last = d
			if d > 2<<20 && d < size && tot > size*9/10 && tot < size*11/10 && sp > 1<<20 && strings.Contains(cur, "long.mp4 (") {
				good++
			}
		}
	}
	if good < 4 {
		t.Fatalf("the video's progress was seen only %d times (last %d of %d, %.0f B/s, %q)", good, j.Done, j.Total, j.Speed, j.Current)
	}
	if j.Done != j.Total || j.TotalEst || j.Done < size {
		t.Fatalf("at the end: %d of %d", j.Done, j.Total)
	}
}

func TestProgressEstimate(t *testing.T) {
	m := &mirror{bytes: 10 << 20, maxBytes: 1 << 40}
	m.xfer.of("piece").files, m.xfer.of("piece").bytes, m.xfer.of("piece").waiting = 10, 10<<20, 90
	done, total, est, _ := m.progressLocked()
	if done != 10<<20 || total != 100<<20 || !est {
		t.Fatalf("%d of %d est %v", done, total, est)
	}
	m = &mirror{bytes: 5000}
	if d, tot, _, _ := m.progressLocked(); tot <= d {
		t.Fatal("100% while still at work")
	}
}

// ---- the page's own video, thumbnails and original addresses ----

func makeClip(t *testing.T, p string, sec int, size string) []byte {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if b, err := exec.Command(ff, "-loglevel", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=%s:r=10:d=%d", size, sec), "-c:v", "libvpx", "-b:v", "600k", p).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %s", b)
	}
	b, _ := os.ReadFile(p)
	return b
}

func TestWebsiteMainVideoAndThumbnails(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	tmp := t.TempDir()
	long, short := makeClip(t, filepath.Join(tmp, "l.webm"), 40, "640x360"), makeClip(t, filepath.Join(tmp, "s.webm"), 2, "160x90")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/vfile/"):
			w.Header().Set("Content-Type", "video/webm")
			http.ServeContent(w, r, "a.webm", time.Time{}, bytes.NewReader(long))
		case strings.HasPrefix(r.URL.Path, "/tmb/"):
			w.Header().Set("Content-Type", "video/webm")
			http.ServeContent(w, r, "a.webm", time.Time{}, bytes.NewReader(short))
		case r.URL.Path == "/video/1/":
			w.Header().Set("Content-Type", "text/html")
			card := func(n int) string {
				return fmt.Sprintf(`<div class="card"><a class="card-a" id="c%d" href="/video/%d/?from=rel"><span class="thumb"><video muted playsinline loop preload="none" data-src="/tmb/%d/preview.webm" width="280" height="160"></video></span></a></div>`, n, n, n)
			}
			// the previews start first (as they scroll in), the player gets its video late
			fmt.Fprintf(w, `<!doctype html><html><head><title>Watch</title></head><body><p>%s</p>%s<div class="player-container"><video id="player" class="video-js" width="640" height="360" preload="none"></video></div>%s%s
<script>document.querySelectorAll("a video").forEach(v=>{v.src=v.dataset.src;v.play()});
const p=document.getElementById("player");setTimeout(()=>{p.src="/vfile/9/1_1080p.webm"},1200)</script></body></html>`, longText, card(2), card(3), card(4))
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	dir, st := runSite(t, &Job{}, s.URL+"/video/1/")
	if !strings.HasPrefix(st, "done") {
		t.Fatal(st)
	}
	root, _ := filepath.Glob(filepath.Join(dir, "*"))
	pg, _ := filepath.Glob(filepath.Join(root[0], "*", "video", "1", "index.html"))
	if len(pg) != 1 {
		t.Fatalf("page not saved: %v", pg)
	}
	raw, _ := os.ReadFile(pg[0])
	if n := strings.Count(string(raw), `data-at-main="1"`); n != 1 {
		t.Fatalf("%d main videos marked:\n%s", n, raw[max(0, len(raw)-2500):])
	}
	if n := strings.Count(string(raw), "1_1080p.webm\""); n < 1 || strings.Contains(string(raw), `loop="" preload="none" data-src="../../tmb/2/preview.webm" width="280" height="160" src=`) {
		t.Fatalf("videos in the wrong place:\n%s", raw)
	}

	rel, _ := filepath.Rel(root[0], pg[0])
	rel = filepath.ToSlash(rel)
	vh, _ := os.ReadFile(filepath.Join(root[0], "Videos.html"))
	size := func(r string) int64 {
		if fi, err := os.Stat(filepath.Join(root[0], filepath.FromSlash(r))); err == nil {
			return fi.Size()
		}
		return 0
	}
	// a copy made before: the preview in the player, the long video in the thumbnails, no marks
	old := string(raw)
	old = strings.ReplaceAll(old, ` data-at-main="1"`, "")
	for _, k := range []string{"data-at-orig", "data-at-src", "data-at-page"} {
		for {
			i := strings.Index(old, " "+k+`="`)
			if i < 0 {
				break
			}
			e := strings.Index(old[i+len(k)+3:], `"`)
			old = old[:i] + old[i+len(k)+3+e+1:]
		}
	}
	long1 := "../../vfile/9/1_1080p.webm"
	old = strings.Replace(old, `src="`+long1+`"`, `src="../../tmb/2/preview.webm"`, 1)
	old = strings.ReplaceAll(old, `loop="" preload="none"`, `loop="" preload="none" src="`+long1+`"`)
	oldVH := strings.ReplaceAll(string(vh), ` data-main="1"`, "")

	view := func(name, page, vhtml string) {
		v := rankVideos(savedVideoEntries([]byte(vhtml), rel, s.URL+"/video/1/"), size, rel)
		v.Page = s.URL + "/video/1/"
		if len(v.Videos) != 1 || !strings.HasSuffix(v.Videos[0], "1_1080p.webm") {
			t.Fatalf("%s: videos %v, previews %v", name, v.Videos, v.Previews)
		}
		// page scripts blocked, as the person does
		body := string(enhanceSavedHTMLFull([]byte(page), rel, "", func(string) bool { return true }, nil, nil, nil, false, v))
		body = strings.Replace(body, `<script>document.querySelectorAll("a video")`, `<script type="x">document.querySelectorAll("a video")`, 1)
		fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := strings.TrimPrefix(r.URL.Path, "/webcopy/tick/")
			if p == rel {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, body)
				return
			}
			http.ServeFile(w, r, filepath.Join(root[0], filepath.FromSlash(p)))
		}))
		defer fs.Close()
		b, err := startBrowser(findBrowser())
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		tab, err := b.newTab(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := tab.navigate(ctx, mustParseURL(t, fs.URL+"/webcopy/tick/"+rel)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2500 * time.Millisecond)
		var r struct {
			Player  string
			Thumbs  []string
			Gen     []string
			InPlace bool
			After   []string
			Link    string
			Back    string
			Page    string
			Menu    []string
		}
		if err := tab.eval(ctx, `(async()=>{const sl=ms=>new Promise(r=>setTimeout(r,ms));const nm=s=>(s||"").split("/").slice(-2).join("/");const o={};
o.player=nm(document.getElementById("player").src);
const th=()=>[...document.querySelectorAll("a video")].map(v=>nm(v.getAttribute("src")));o.thumbs=th();
window.postMessage({at:"videoPlayer",mode:"html5"},"*");await sl(1500);
const g=[...document.querySelectorAll(".at-gen-player")].map(h=>h.shadowRoot.querySelector("video"));o.gen=g.map(v=>nm(v.src)+":"+Math.round(v.duration));
o.inPlace=g.length===1&&!!g[0].getRootNode().host.closest(".player-container");o.after=th();
const a=document.getElementById("c3"),was=a.getAttribute("href");a.querySelector("video").dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,cancelable:true}));
o.link=a.href;await sl(700);o.back=String(a.getAttribute("href")===was);
const got=new Promise(r=>addEventListener("message",e=>{if(e.data&&e.data.at==="page")r(e.data.url)}));window.postMessage({at:"getPage"},"*");o.page=await got;
g[0].dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,composed:true,cancelable:true,clientX:50,clientY:50}));o.menu=[...document.querySelectorAll("#at-ctx button")].map(b=>b.textContent);
return o})()`, &r); err != nil {
			t.Fatal(err)
		}
		if r.Player != "9/1_1080p.webm" || len(r.Gen) != 1 || r.Gen[0] != "9/1_1080p.webm:40" || !r.InPlace {
			t.Errorf("%s: the page's own video is not in its player: %+v", name, r)
		}
		for _, x := range append(r.Thumbs, r.After...) {
			if x != "" && !strings.HasSuffix(x, "/preview.webm#t=0.5") { // its own preview, as its still picture
				t.Errorf("%s: a thumbnail got a video: %+v", name, r)
				break
			}
		}
		if !strings.HasSuffix(r.Link, "/video/3/?from=rel") && name == "new copy" || !strings.Contains(r.Link, "127.0.0.1") || strings.Contains(r.Link, "/webcopy/") || r.Back != "true" {
			t.Errorf("%s: Copy link gives %q (put back: %s)", name, r.Link, r.Back)
		}
		if r.Page != s.URL+"/video/1/" || len(r.Menu) != 3 || r.Menu[0] != "Copy page address" {
			t.Errorf("%s: page %q, menu %v", name, r.Page, r.Menu)
		}
	}
	view("new copy", string(raw), string(vh))
	view("older copy", old, oldVH)
}
