package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestFindVideoURLs(t *testing.T) {
	base, _ := url.Parse("https://site.example/watch/1")
	page := `<html><head><meta property="og:video:secure_url" content="https://cdn.example/og.mp4?x=1&amp;y=2">
<script type="application/ld+json">{"@type":"VideoObject","contentUrl":"https:\/\/media.example\/stream\/abc","thumbnailUrl":"https://cdn.example/t.jpg"}</script>
<script>var cfg={"hls":"x","sources":[{"file":"//vod.example/v/master.m3u8?token=9"}],"src":"https://cdn.example/poster.jpg","videoUrl":"https://cdn.example/still.jpg"};
player.load('/media/local clip.webm'); var d = "https://dash.example/live/manifest.mpd";</script>
<div data-video="https://cdn.example/a/b/c.MP4"></div><img src="https://cdn.example/x.png"></head></html>`
	got := map[string]bool{}
	for _, u := range findVideoURLs([]byte(page), base) {
		got[u.String()] = true
	}
	for _, w := range []string{"https://cdn.example/og.mp4?x=1&y=2", "https://media.example/stream/abc", "https://vod.example/v/master.m3u8?token=9",
		"https://dash.example/live/manifest.mpd", "https://cdn.example/a/b/c.MP4"} {
		if !got[w] {
			t.Errorf("not found: %s (got %v)", w, got)
		}
	}
	for _, w := range []string{"https://cdn.example/t.jpg", "https://cdn.example/poster.jpg", "https://cdn.example/still.jpg", "https://cdn.example/x.png"} {
		if got[w] {
			t.Errorf("a picture taken for a video: %s", w)
		}
	}
}

func TestBestHLSVariant(t *testing.T) {
	in := "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"audio.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\nlow.m3u8\n#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1,BANDWIDTH=5000000,RESOLUTION=1920x1080\nhigh.m3u8\n#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=90000,URI=\"if.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=2000000\nmid.m3u8\n"
	out := bestHLSVariant(in)
	if !strings.Contains(out, "high.m3u8") || strings.Contains(out, "low.m3u8") || strings.Contains(out, "mid.m3u8") || strings.Contains(out, "if.m3u8") || !strings.Contains(out, "audio.m3u8") {
		t.Fatalf("got:\n%s", out)
	}
	media := "#EXTM3U\n#EXTINF:4,\na.ts\n#EXTINF:4,\nb.ts\n"
	if bestHLSVariant(media) != media {
		t.Fatal("media playlist changed")
	}
}

func TestMPDTimes(t *testing.T) {
	if d := mpdDur("PT1H2M3.5S"); d != 3723.5 {
		t.Fatalf("dur %v", d)
	}
	s := mpdSegs(mpdTmpl{media: "x", start: 1, dur: 4000, timescale: 1000}, 10)
	if len(s) != 3 || s[0][0] != 1 || s[2][0] != 3 {
		t.Fatalf("%v", s)
	}
	s = mpdSegs(mpdTmpl{media: "x", start: 5, hasTimeline: true, timescale: 10, timeline: [][3]int64{{0, 20, 2}, {-1, 10, 0}}}, 0)
	if len(s) != 4 || s[3][1] != 60 || s[3][0] != 8 {
		t.Fatalf("%v", s)
	}
	if f := mpdFill("$RepresentationID$/seg-$Number%05d$-$Time$.m4s", "v1", 0, 7, 99); f != "v1/seg-00007-99.m4s" {
		t.Fatal(f)
	}
}

func TestPlanMPDKeepsBest(t *testing.T) {
	mpd := `<?xml version="1.0"?><MPD type="static" mediaPresentationDuration="PT8S"><BaseURL>https://cdn.example/v/</BaseURL><Period>
<AdaptationSet mimeType="video/mp4"><SegmentTemplate media="$RepresentationID$/$Number$.m4s" initialization="$RepresentationID$/init.mp4" duration="4" timescale="1"/>
<Representation id="lo" bandwidth="100"/><Representation id="hi" bandwidth="900"/></AdaptationSet>
<AdaptationSet mimeType="audio/mp4"><Representation id="aud" bandwidth="64"><BaseURL>audio.mp4</BaseURL><SegmentBase indexRange="0-100"/></Representation></AdaptationSet>
</Period></MPD>`
	mu, _ := url.Parse("https://site.example/m/x.mpd")
	p, err := planMPD([]byte(mpd), mu, false, func(u *url.URL) string { return "D:" + u.Host + u.Path }, func(u *url.URL) string { return "F:" + u.Host + u.Path })
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, u := range p.urls {
		got = append(got, u.String())
	}
	want := "https://cdn.example/v/hi/init.mp4 https://cdn.example/v/hi/1.m4s https://cdn.example/v/hi/2.m4s https://cdn.example/v/audio.mp4"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
	out := string(applyEdits([]byte(mpd), p.edits))
	if strings.Contains(out, `id="lo"`) || !strings.Contains(out, `id="hi"`) || strings.Contains(out, "https://cdn.example") {
		t.Fatalf("saved manifest:\n%s", out)
	}
}

// A page whose player reads the video from JSON, on a CDN that wants the page as Referer;
// an HLS stream (two qualities) and a DASH stream made by ffmpeg, joined into .mp4 files.
func TestWebsiteVideos(t *testing.T) {
	allowLoopbackDial(t)
	ff, _ := exec.LookPath("ffmpeg")
	media := t.TempDir()
	if ff != "" {
		for _, q := range []string{"lo", "hi"} {
			os.MkdirAll(filepath.Join(media, "hls", q), 0o755)
			size := map[string]string{"lo": "160x90", "hi": "320x180"}[q]
			if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=3:s="+size+":r=10", "-c:v", "mpeg2video", "-f", "hls", "-hls_time", "1", "-hls_list_size", "0",
				filepath.Join(media, "hls", q, "index.m3u8")).CombinedOutput(); err != nil {
				t.Fatalf("ffmpeg: %v %s", err, b)
			}
		}
		os.WriteFile(filepath.Join(media, "hls", "master.m3u8"), []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\nlo/index.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=900000\nhi/index.m3u8\n"), 0o644)
		os.MkdirAll(filepath.Join(media, "dash"), 0o755)
		if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=3:s=160x90:r=10", "-c:v", "mpeg4", "-f", "dash", "-seg_duration", "1",
			filepath.Join(media, "dash", "s.mpd")).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg dash: %v %s", err, b)
		}
	}
	var pageURL string
	cdnHits := map[string]int{}
	var hitMu sync.Mutex
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Referer"), pageURL) {
			http.Error(w, "no hotlinking", 403)
			return
		}
		hitMu.Lock()
		cdnHits[r.URL.Path]++
		hitMu.Unlock()
		if r.URL.Path == "/v/clip" {
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("not really an mp4"))
			return
		}
		switch filepath.Ext(r.URL.Path) {
		case ".m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		case ".mpd":
			w.Header().Set("Content-Type", "application/dash+xml")
		}
		http.ServeFile(w, r, filepath.Join(media, filepath.FromSlash(r.URL.Path)))
	}))
	defer cdn.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<html><head><title>Clips</title></head><body><div id="p"></div><script>
window.__DATA__={"video":{"videoUrl":"%s\/v\/clip","streams":["%s/hls/master.m3u8","%s/dash/s.mpd"]}};</script></body></html>`,
			strings.ReplaceAll(cdn.URL, "/", `\/`), cdn.URL, cdn.URL)
	}))
	defer site.Close()
	pageURL = site.URL + "/"
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Direct = true // the direct way; TestWebsiteThroughBrowser covers the browser
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{pageURL}, new(int), 10, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatalf("status %s (%v %v)", st, j.Reasons, j.SkipLog)
	}
	if cdnHits["/v/clip"] != 1 {
		t.Fatalf("the CDN video was not fetched with the page as Referer: %v %v", cdnHits, j.SkipLog)
	}
	vh, _ := filepath.Glob(filepath.Join(dir, "*", "Videos.html"))
	if len(vh) != 1 {
		t.Fatal("no Videos.html")
	}
	b, _ := os.ReadFile(vh[0])
	if !strings.Contains(string(b), "/v/clip") {
		t.Fatalf("Videos.html:\n%s", b)
	}
	if ff == "" {
		t.Skip("no ffmpeg here: streams not checked")
	}
	if cdnHits["/hls/lo/index.m3u8"] != 0 || cdnHits["/hls/hi/index.m3u8"] != 1 || cdnHits["/hls/hi/index2.ts"] != 1 {
		t.Fatalf("best quality only: %v", cdnHits)
	}
	segs := 0
	for p := range cdnHits {
		if strings.HasPrefix(p, "/dash/chunk-") {
			segs++
		}
	}
	if segs < 3 || cdnHits["/dash/init-stream0.m4s"] != 1 {
		t.Fatalf("DASH pieces: %v %v", cdnHits, j.SkipLog)
	}
	mp4s, _ := filepath.Glob(filepath.Join(dir, "*", "Videos", "*.mp4"))
	if len(mp4s) != 2 {
		t.Fatalf("joined videos %v; skipped %v", mp4s, j.SkipLog)
	}
	for _, f := range mp4s {
		if fi, err := os.Stat(f); err != nil || fi.Size() < 1000 {
			t.Fatalf("%s too small", f)
		}
	}
}

func TestFindVideoURLsEncoded(t *testing.T) {
	base, _ := url.Parse("https://site.example/v/9")
	b64 := base64.StdEncoding.EncodeToString([]byte("https://site.example/vfile/9/mp4/9_2160p.mp4"))
	page := `<script>player.setup({'src':'` + b64 + `','res':'2160'},{'src':'aGVsbG8gd29ybGQgdGhpcyBpcyBub3QgYSB1cmw=','res':'1'});</script>
<a href="/out?u=https%3A%2F%2Fcdn.example%2Fv%2Fclip_720p.mp4%3Ft%3Dabc">x</a>`
	got := map[string]bool{}
	for _, u := range findVideoURLs([]byte(page), base) {
		got[u.String()] = true
	}
	for _, w := range []string{"https://site.example/vfile/9/mp4/9_2160p.mp4", "https://cdn.example/v/clip_720p.mp4?t=abc"} {
		if !got[w] {
			t.Errorf("not found: %s (got %v)", w, got)
		}
	}
	if len(got) != 2 {
		t.Errorf("extra: %v", got)
	}
}

func TestPickVideos(t *testing.T) {
	var in []*url.URL
	for _, s := range []string{"https://a.example/v/9_480p.mp4", "https://a.example/v/9_2160p.mp4?t=1", "https://a.example/v/9_1080p.mp4",
		"https://a.example/preview/9.mp4", "https://a.example/v/other.mp4", "https://a.example/s/master.m3u8"} {
		u, _ := url.Parse(s)
		in = append(in, u)
	}
	got := []string{}
	for _, u := range pickVideos(in, false) {
		got = append(got, u.String())
	}
	if strings.Join(got, " ") != "https://a.example/v/9_2160p.mp4?t=1 https://a.example/v/other.mp4 https://a.example/s/master.m3u8" {
		t.Fatalf("got %v", got)
	}
	if len(pickVideos(in, true)) != len(in) {
		t.Fatal("all qualities dropped some")
	}
}

// A site whose page hands out a signed link that has run out by the time it is used (the page
// gives a new one), behind a redirect, and a video connection that breaks half way (resumed).
func TestWebsiteVideoSignedAndResume(t *testing.T) {
	allowLoopbackDial(t)
	video := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MB
	var mu sync.Mutex
	token, broke, ranges := 0, false, 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/":
			token++
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<script type="application/ld+json">{"@type":"VideoObject","contentUrl":"%s/vfile/9_720p.mp4?t=tok%d"}</script>`, srv.URL, token)
		case r.URL.Path == "/vfile/9_720p.mp4":
			// the page fetched once for the copy, once more for the check: only the newest token works
			if r.URL.Query().Get("t") != fmt.Sprintf("tok%d", token) || token < 3 {
				http.Error(w, "expired", 403)
				return
			}
			http.Redirect(w, r, "/fs/9_720p.mp4?t=signed&exp=1", http.StatusFound)
		case r.URL.Path == "/fs/9_720p.mp4":
			if r.Header.Get("Referer") == "" {
				http.Error(w, "no referer", 403)
				return
			}
			if rg := r.Header.Get("Range"); rg != "" {
				ranges++
				var off int
				fmt.Sscanf(rg, "bytes=%d-", &off)
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, len(video)-1, len(video)))
				w.Header().Set("Content-Length", strconv.Itoa(len(video)-off))
				w.WriteHeader(206)
				w.Write(video[off:])
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", strconv.Itoa(len(video)))
			if !broke {
				broke = true
				w.Write(video[:300000])
				w.(http.Flusher).Flush()
				c, _, _ := w.(http.Hijacker).Hijack()
				c.Close()
				return
			}
			w.Write(video)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	q := &JobQueue{}
	j := &Job{}
	j.Direct = true // the direct way; TestWebsiteThroughBrowser covers the browser
	j.Src, j.Depth, j.MaxPages, j.MaxMB = []string{srv.URL + "/"}, new(int), 10, 100
	var st string
	q.execWebsite(j, &localStore{base: dir}, Loc{}, func(s, m string) { st = s + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatalf("status %s (%v)", st, j.SkipLog)
	}
	f, _ := filepath.Glob(filepath.Join(dir, "*", "*", "vfile", "9_720p*.mp4"))
	if len(f) != 1 {
		t.Fatalf("video not saved: %v %v", f, j.SkipLog)
	}
	b, _ := os.ReadFile(f[0])
	if !bytes.Equal(b, video) || ranges != 1 {
		t.Fatalf("saved %d of %d bytes, %d range requests; %v", len(b), len(video), ranges, j.SkipLog)
	}
}
