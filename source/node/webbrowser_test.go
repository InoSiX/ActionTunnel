package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testBrowser: a Chromium to test with (ACTIONTUNNEL_BROWSER, or the one this machine has).
func testBrowser(t *testing.T) {
	if os.Getenv("ACTIONTUNNEL_BROWSER") == "" {
		for _, p := range []string{"/opt/pw-browsers/chromium"} {
			if fileExists(p) {
				t.Setenv("ACTIONTUNNEL_BROWSER", p)
			}
		}
	}
	if findBrowser() == "" {
		t.Skip("no browser here")
	}
}

// A site that refuses anything but a browser (403 without Sec-Fetch headers or without the
// cookie its script sets), whose player gets its source from script only when played, through
// a redirect to a signed CDN address that needs a same-site Referer and is read in ranges.
func TestWebsiteThroughBrowser(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to make a test video")
	}
	mp4 := filepath.Join(t.TempDir(), "clip.mp4")
	if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=d=20:s=640x360:r=25", "-c:v", "mpeg4", "-q:v", "1", "-movflags", "+faststart", mp4).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	video, _ := os.ReadFile(mp4)
	var mu sync.Mutex
	hits := map[string]int{}
	var siteURL string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits["cdn "+r.URL.Path]++
		mu.Unlock()
		if r.URL.Query().Get("t") != "signed" || !strings.HasPrefix(r.Header.Get("Referer"), siteURL) || r.Header.Get("Sec-Fetch-Mode") == "" {
			http.Error(w, "hotlink", 403)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.ServeContent(w, r, "clip.mp4", time.Time{}, bytes.NewReader(video))
	}))
	defer cdn.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		if r.Header.Get("Sec-Fetch-Mode") == "" || !strings.Contains(r.Header.Get("User-Agent"), "Chrome/") || strings.Contains(r.Header.Get("User-Agent"), "Headless") {
			http.Error(w, "bots go away", 403)
			return
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			// the player's source is put together by script, and only when it plays
			fmt.Fprintf(w, `<!doctype html><html><head><title>Watch</title><link rel="stylesheet" href="/s.css"></head><body>
<video id="v" preload="none" width="320"></video>
<script>document.cookie="ok=1; path=/";const v=document.getElementById("v");const parts=["/vf","ile/","42.mp4"];
v.addEventListener("play",()=>{},{once:true});const orig=v.play.bind(v);v.play=function(){if(!v.src)v.src=location.origin+parts.join("");return orig()};</script></body></html>`)
		case "/s.css":
			if c, _ := r.Cookie("ok"); c == nil {
				http.Error(w, "no cookie", 403)
				return
			}
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "body{color:#333}")
		case "/vfile/42.mp4":
			http.Redirect(w, r, cdn.URL+"/fs/42_720p.mp4?t=signed&exp=9", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	siteURL = site.URL
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{site.URL + "/"}, new(int), 10, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatalf("status %s; log %v; skipped %v", st, j.Log, j.SkipLog)
	}
	if !strings.Contains(strings.Join(j.Log, "\n"), "through") {
		t.Fatalf("not through the browser: %v", j.Log)
	}
	css, _ := filepath.Glob(filepath.Join(dir, "*", "*", "s.css"))
	if len(css) != 1 {
		t.Fatalf("style sheet not saved (cookie from script): %v %v", css, j.SkipLog)
	}
	f, _ := filepath.Glob(filepath.Join(dir, "*", "*", "fs", "42_720p*.mp4"))
	if len(f) != 1 {
		t.Fatalf("video not saved: %v; skipped %v; hits %v", f, j.SkipLog, hits)
	}
	b, _ := os.ReadFile(f[0])
	if !bytes.Equal(b, video) {
		t.Fatalf("saved %d of %d bytes", len(b), len(video))
	}
	vids, _ := filepath.Glob(filepath.Join(dir, "*", "Videos.html"))
	if len(vids) != 1 {
		t.Fatal("no Videos.html")
	}
	t.Logf("hits %v, %s", hits, strconv.Itoa(len(video)))
}

// A site behind a "prove you are human" check that needs a click: the window is shown, the
// job asks for the person, and once they pass the backup carries on (window mode); without a
// window it fails saying why.
func TestWebsiteHumanCheck(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, _ := r.Cookie("passed"); c == nil {
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(403)
			fmt.Fprint(w, `<!doctype html><title>Just a moment...</title><p>Verify you are human</p><input type="checkbox" id="ok" onclick="document.cookie='passed=1; path=/';location.reload()">`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>The site</title><p>Welcome</p>`)
	}))
	defer site.Close()
	asked := make(chan struct{}, 1)
	testHumanHook = func(tab *cdpTab) {
		asked <- struct{}{}
		time.Sleep(2 * time.Second) // the person reads, then ticks the box
		tab.eval(context.Background(), `document.getElementById("ok").click()`, nil)
	}
	defer func() { testHumanHook = nil }()
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{site.URL + "/"}, new(int), 10, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !canShowBrowserWindow() {
		if !strings.Contains(st, "prove you are human") || !strings.Contains(st, "cannot show its browser") {
			t.Fatalf("headless: %s", st)
		}
		return
	}
	select {
	case <-asked:
	default:
		t.Fatal("the person was not asked")
	}
	if !strings.HasPrefix(st, "done") {
		t.Fatalf("status %s; log %v", st, j.Log)
	}
	b, _ := filepath.Glob(filepath.Join(dir, "*", "*", "index.html"))
	if len(b) != 1 {
		t.Fatalf("page not saved: %v", b)
	}
	if x, _ := os.ReadFile(b[0]); !strings.Contains(string(x), "Welcome") {
		t.Fatalf("saved the check, not the site: %s", x)
	}
}

func TestBuildUAMetadataAndDeviceHW(t *testing.T) {
	hw := deviceHWInfo()
	if hw.Cores != runtime.NumCPU() {
		t.Fatalf("cores = %d, want %d", hw.Cores, runtime.NumCPU())
	}
	if hw.Platform == "" || hw.Architecture == "" || hw.Bitness == "" {
		t.Fatalf("incomplete hardware info: %+v", hw)
	}
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.6998.89 Safari/537.36"
	meta := buildUAMetadata(`C:\Program Files\Google\Chrome\Application\chrome.exe`, ua, hw)
	if len(meta.Brands) < 3 || len(meta.FullVersionList) < 3 {
		t.Fatalf("expected populated brands and fullVersionList, got %+v", meta)
	}
	if meta.FullVersion != "134.0.6998.89" || meta.Platform != hw.Platform || meta.Architecture != hw.Architecture || meta.Bitness != hw.Bitness {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	hasChrome := false
	for _, br := range meta.Brands {
		if br.Brand == "Google Chrome" && br.Version == "134" {
			hasChrome = true
		}
	}
	if !hasChrome {
		t.Fatalf("missing Google Chrome brand: %+v", meta.Brands)
	}
	if dUA := deviceMirrorUA(); runtime.GOOS == "windows" && !strings.Contains(dUA, "Windows") {
		t.Fatalf("expected Windows in deviceMirrorUA, got %s", dUA)
	}
}

func TestBrowserIdentityAndHeaders(t *testing.T) {
	testBrowser(t)
	var mu sync.Mutex
	var acceptLang, userAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		acceptLang = r.Header.Get("Accept-Language")
		userAgent = r.Header.Get("User-Agent")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html><head><title>Check</title></head><body>ok</body></html>`)
	}))
	defer srv.Close()

	b, err := startBrowser(findBrowser())
	if err != nil {
		t.Fatalf("startBrowser: %v", err)
	}
	defer b.Close()
	// Force UA override path (as in headless mode) to verify userAgentMetadata and Accept-Language.
	if b.ua == "" {
		var ver struct{ UserAgent string }
		if err := b.call(context.Background(), "", "Browser.getVersion", nil, &ver); err != nil {
			t.Fatalf("getVersion: %v", err)
		}
		b.ua = strings.Replace(ver.UserAgent, "HeadlessChrome", "Chrome", 1)
		b.uaMeta = buildUAMetadata(findBrowser(), b.ua, b.hw)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab, err := b.newTab(ctx)
	if err != nil {
		t.Fatalf("newTab: %v", err)
	}
	if err := tab.navigate(ctx, mustParseURL(t, srv.URL+"/")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	var info struct {
		Webdriver bool `json:"webdriver"`
		Brands    int  `json:"brands"`
		Cores     int  `json:"cores"`
	}
	if err := tab.eval(ctx, `({webdriver: navigator.webdriver, brands: (navigator.userAgentData && navigator.userAgentData.brands ? navigator.userAgentData.brands.length : 0), cores: navigator.hardwareConcurrency})`, &info); err != nil {
		t.Fatalf("eval: %v", err)
	}
	if info.Webdriver {
		t.Fatalf("navigator.webdriver = true, want false")
	}
	if info.Brands == 0 {
		t.Fatalf("navigator.userAgentData.brands is empty")
	}
	if info.Cores != runtime.NumCPU() {
		t.Fatalf("navigator.hardwareConcurrency = %d, want %d", info.Cores, runtime.NumCPU())
	}
	mu.Lock()
	al, ua := acceptLang, userAgent
	mu.Unlock()
	if strings.Contains(al, ";q=0.9;q=0.9") || al == "" {
		t.Fatalf("malformed Accept-Language: %q", al)
	}
	if strings.Contains(ua, "Headless") {
		t.Fatalf("Headless still present in User-Agent: %q", ua)
	}
}

func TestBrowserCDNVideoDownload(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	payload := bytes.Repeat([]byte("MP4DATA!"), 1024)
	var mu sync.Mutex
	cdnHits := 0
	var siteURL string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sig") != "ok" || !strings.HasPrefix(r.Header.Get("Referer"), siteURL) || r.Header.Get("Sec-Fetch-Mode") == "" {
			http.Error(w, "hotlink", 403)
			return
		}
		mu.Lock()
		cdnHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.ServeContent(w, r, "clip.mp4", time.Time{}, bytes.NewReader(payload))
	}))
	defer cdn.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<!doctype html><html><head><title>CDN Video</title></head><body>
<video id="v" preload="none"></video>
<script>const v=document.getElementById("v");const orig=v.play.bind(v);
v.play=function(){if(!v.src)v.src=location.origin+"/play/clip.mp4";return orig()};</script></body></html>`)
		case "/play/clip.mp4":
			http.Redirect(w, r, cdn.URL+"/media/clip.mp4?sig=ok", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	siteURL = site.URL

	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{site.URL + "/"}, new(int), 5, 50
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatalf("status %s; log %v; skipped %v", st, j.Log, j.SkipLog)
	}
	f, _ := filepath.Glob(filepath.Join(dir, "*", "*", "media", "clip*.mp4"))
	if len(f) != 1 {
		t.Fatalf("CDN video not downloaded through browser: %v; skipped %v", f, j.SkipLog)
	}
	got, _ := os.ReadFile(f[0])
	if !bytes.Equal(got, payload) {
		t.Fatalf("saved %d bytes, want %d", len(got), len(payload))
	}
	mu.Lock()
	hits := cdnHits
	mu.Unlock()
	if hits == 0 {
		t.Fatal("CDN was never hit through browser")
	}
}

func TestWebsite403SuggestsWindowsOrLinux(t *testing.T) {
	allowLoopbackDial(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", 403)
	}))
	defer srv.Close()
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{NodeName: "NAS"}
	j.Src, j.Depth, j.MaxPages, j.MaxMB, j.Direct = []string{srv.URL + "/"}, new(int), 5, 50, true
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "failed") || !strings.Contains(st, "403") || !strings.Contains(st, "Windows or Linux") {
		t.Fatalf("expected 403 message suggesting Windows or Linux, got: %s", st)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
