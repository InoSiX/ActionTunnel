package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testList = `[Adblock Plus 2.0]
! comment
||ads.example^
||track.example^$third-party
/banner-ad/*$image
|https://cdn.example/pop.js|
||media.example^$domain=news.test|~sub.news.test
&ad_slot=
@@||ads.example/allowed/
@@||friendly.test^$document
@@||plain.test^$generichide
||csp.example^$csp=script-src 'none'
/^regex.*rule/
##.ad-box
##.ad-box2
news.test#@#.ad-box2
news.test##.promo
~news.test##.elsewhere
##div[data-x="{"]
###</style><script>
`

func testAdblock(t *testing.T) *adblock {
	ab, err := parseAdblock(strings.NewReader(testList))
	if err != nil {
		t.Fatal(err)
	}
	return ab
}

func TestAdblockRules(t *testing.T) {
	ab := testAdblock(t)
	u := func(s string) *url.URL { v, _ := url.Parse(s); return v }
	for _, c := range []struct {
		url, page string
		typ       int
		want      bool
	}{
		{"https://ads.example/a.js", "https://news.test/", abScript, true},
		{"https://x.ADS.example:8443/a.js", "https://news.test/", abScript, true},
		{"https://badads.example/a.js", "https://news.test/", abScript, false},
		{"https://news.test/?to=ads.example", "https://news.test/", abScript, false},
		{"https://ads.example/allowed/a.js", "https://news.test/", abScript, false},
		{"https://ads.example/a.js", "https://friendly.test/", abScript, false},
		{"https://track.example/p", "https://news.test/", abImage, true},
		{"https://track.example/p", "https://www.track.example/", abImage, false},
		{"https://news.test/banner-ad/1.png", "https://news.test/", abImage, true},
		{"https://news.test/banner-ad/1.js", "https://news.test/", abScript, false},
		{"https://cdn.example/pop.js", "https://news.test/", abScript, true},
		{"https://cdn.example/pop.js?v=2", "https://news.test/", abScript, false},
		{"https://media.example/v.mp4", "https://news.test/", abMedia, true},
		{"https://media.example/v.mp4", "https://sub.news.test/", abMedia, false},
		{"https://media.example/v.mp4", "https://other.test/", abMedia, false},
		{"https://news.test/x?a=1&ad_slot=2", "https://news.test/", abXHR, true},
		{"https://csp.example/a.js", "https://news.test/", abScript, false},
	} {
		if got := ab.blocked(u(c.url), u(c.page), c.typ); got != c.want {
			t.Errorf("%s on %s: blocked=%v, want %v", c.url, c.page, got, c.want)
		}
	}
	if g := ab.hideCSS("news.test", true); g != ".ad-box{display:none!important}\n" {
		t.Errorf("generic on news.test: %q", g)
	}
	if g := ab.hideCSS("other.test", true); !strings.Contains(g, ".ad-box2{") || !strings.Contains(g, ".elsewhere{") || strings.Contains(g, "script") || strings.Contains(g, "data-x") {
		t.Errorf("generic: %q", g)
	}
	if g := ab.hideCSS("www.news.test", false); g != ".promo{display:none!important}\n" {
		t.Errorf("own: %q", g)
	}
}

func TestAdblockPage(t *testing.T) {
	root, _ := url.Parse("https://news.test/")
	m := &mirror{root: root, ab: testAdblock(t), local: map[string]string{}, noVideos: true, q: &JobQueue{}, j: &Job{}}
	m.dst, m.base, m.maxBytes = &localStore{base: t.TempDir()}, "copy", 1<<30
	if err := m.dst.Mkdir("copy"); err != nil {
		t.Fatal(err)
	}
	var added []string
	out := string(m.rewriteHTML([]byte(`<html><head><script src="https://ads.example/a.js"></script><link rel="stylesheet" href="/s.css"></head>`+
		`<body><img src="/banner-ad/1.png" srcset="/banner-ad/2.png 2x, /ok.png 1x"><iframe src="https://ads.example/f"></iframe><a href="https://ads.example/click">x</a></body></html>`),
		root, "news.test/index.html", 0, func(u *url.URL, _ int, _ bool) { added = append(added, u.String()) }))
	if got := strings.Join(added, " "); got != "https://news.test/s.css https://news.test/ok.png" {
		t.Errorf("downloaded: %s", got)
	}
	for _, want := range []string{`src="data:,"`, `src="about:blank"`, `href="https://ads.example/click"`, `href="../_adblock.css"`, `srcset="ok.png 1x"`, ".promo{display:none!important}"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if len(m.ads) != 4 {
		t.Errorf("counted %d: %v", len(m.ads), m.ads)
	}
}

func TestEasyListDownload(t *testing.T) {
	body, hits := testList, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("If-None-Match") == `"1"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"1"`)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	old := easyListURL
	easyListURL = srv.URL
	defer func() { easyListURL = old }()
	dir, ctx := t.TempDir(), context.Background()
	path := filepath.Join(dir, easyListFile)
	ab, warn, err := loadAdblock(ctx, dir, 0, nil)
	if err != nil || warn != nil || len(ab.hideAll) == 0 {
		t.Fatal(warn, err)
	}
	if refreshList(ctx, http.DefaultClient, easyListURL, path, 0); hits != 1 {
		t.Fatal("a fresh list was asked for again")
	}
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(path, past, past)
	if err := refreshList(ctx, http.DefaultClient, easyListURL, path, 0); err != nil || hits != 2 {
		t.Fatal(err, hits)
	}
	if st, _ := os.Stat(path); time.Since(st.ModTime()) > time.Hour {
		t.Fatal("not marked as checked")
	}
	// a sign-in page does not replace the list
	body = "<html>sign in</html>"
	os.Remove(path + ".etag")
	os.Chtimes(path, past, past)
	if ab, warn, err := loadAdblock(ctx, dir, 0, nil); err != nil || warn == nil || ab == nil {
		t.Fatal(warn, err)
	}
}

// The backup's browser does not load what the list blocks; the page and the rest arrive.
func TestAdblockInBrowser(t *testing.T) {
	testBrowser(t)
	var mu sync.Mutex
	hits := map[string]int{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head><title>t</title><script src="/ok.js"></script></head><body><img src="/banner-ad/1.png"><iframe src="/banner-ad/f.js"></iframe></body></html>`))
			return
		}
	}))
	defer site.Close()
	root, _ := url.Parse(site.URL + "/")
	ab := testAdblock(t)
	ab.add("/banner-ad/*")
	m := &mirror{root: root, ab: ab, noVideos: true, q: &JobQueue{}, j: &Job{}}
	if _, err := m.openBrowser(); err != nil {
		t.Skip(err)
	}
	defer m.closeBrowser()
	p, err := m.browserLoad(root)
	if err != nil || p.status != 200 {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits["/"] != 1 || hits["/ok.js"] != 1 || hits["/banner-ad/1.png"] != 0 || hits["/banner-ad/f.js"] != 0 || len(m.ads) != 2 {
		t.Fatalf("loaded %v, blocked %v", hits, m.ads)
	}
}

func TestCheckFilterList(t *testing.T) {
	for _, good := range []string{testList, "||ads.example^\n", "\ufeff! mine\r\n# a note\r\n##.ad\r\n||x.test^$csp=script-src 'none'\r\n||y.test^\r\n"} {
		if n, _, err := checkFilterList([]byte(good)); err != nil || n == 0 {
			t.Errorf("%.30q refused: %d %v", good, n, err)
		}
	}
	for in, want := range map[string]string{"": "empty", "<html></html>": "web page", `{"a":1}`: "not an Adblock", "0.0.0.0 ads.test\n0.0.0.0 b.test\n": "hosts file",
		"Dear diary,\ntoday was fine\n": "line 1", "||a.test^\nshopping list: eggs\n": "line 2", "! only a comment\n": "no rule", "a\x00b": "not a text"} {
		if _, _, err := checkFilterList([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}

// An added list counts beside EasyList, also when EasyList cannot be had.
func TestAdblockOwnList(t *testing.T) {
	old := easyListURL
	easyListURL = "http://127.0.0.1:1/none"
	defer func() { easyListURL = old }()
	ab, warn, err := loadAdblock(context.Background(), t.TempDir(), 0, []filterList{{"fl-1", WebFilterRec{Name: "mine", Text: "||mine.test^"}}})
	u, _ := url.Parse("https://mine.test/a.js")
	if err != nil || warn == nil || !ab.blocked(u, u, abScript) {
		t.Fatal(warn, err)
	}
}
