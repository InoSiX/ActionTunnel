package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestSavedPageLazyAndStatic(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<img id="a" src="data:," data-original="/t/1.jpg"><video data-poster="/t/2.webp"></video><div data-bg="/t/3.png"></div><img src="/real.jpg" data-src="/other.jpg">`))
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			promoteLazy(n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	var b strings.Builder
	html.Render(&b, doc)
	for _, want := range []string{`src="/t/1.jpg"`, `poster="/t/2.webp"`, `background-image:url(&#39;/t/3.png&#39;)`, `src="/real.jpg"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s in %s", want, b.String())
		}
	}
	out := string(staticPage([]byte(`<html><body><p>x</p><script>document.body.append("x")</script><script type="application/ld+json">{}</script></body></html>`)))
	for _, want := range []string{`data-at-static="1"`, `type="text/at-static"`, `type="application/ld+json"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

// In a real browser: a click on a link that is not in the copy does nothing, even where the
// page's own script would follow it, and the generic player keeps its controls under a style
// sheet that hides them.
func TestSavedPageViewerInBrowser(t *testing.T) {
	testBrowser(t)
	page := `<!doctype html><html><head><style>video::-webkit-media-controls{display:none!important}video{display:none!important}button,div.at-gen-player>*{display:none!important}</style>
<script>window.hits=0;window.addEventListener("click",function(e){var a=e.target.closest("a");if(a&&a.id!=="in"){hits++;location.href=a.href}},true)</script></head>
<body><a id="out" href="https://example.invalid/x">out</a><a id="gone" href="gone.html">gone</a><div class="player-container"><video id="v"></video></div></body></html>`
	body := enhanceSavedHTMLFull([]byte(page), "a/index.html", "", func(rel string) bool { return rel != "a/gone.html" }, nil, nil, nil, false, savedVideos{Videos: []string{"v.webm"}})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/webcopy/t/a/index.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write(body)
	}))
	defer s.Close()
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
	if err := tab.navigate(ctx, mustParseURL(t, s.URL+"/webcopy/t/a/index.html")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	var r struct {
		Path     string
		Hits     int
		Controls bool
		Height   float64
	}
	if err := tab.eval(ctx, `(async()=>{const sl=ms=>new Promise(r=>setTimeout(r,ms));
document.getElementById("out").click();document.getElementById("gone").click();
const a=document.createElement("a");a.href="/elsewhere";a.textContent="later";document.body.appendChild(a);a.click();await sl(500);
window.postMessage({at:"videoPlayer",mode:"html5"},"*");await sl(800);
const v=document.querySelector(".at-gen-player").shadowRoot.querySelector("video");
return {path:location.pathname,hits,controls:v.controls,height:v.getBoundingClientRect().height}})()`, &r); err != nil {
		t.Fatal(err)
	}
	if r.Path != "/webcopy/t/a/index.html" || r.Hits != 0 || !r.Controls || r.Height < 100 {
		t.Fatalf("%+v", r)
	}
}

// A question over the page (an age box) is put to the person before the page is saved, and
// what is saved is the page as they left it.
func TestWebsiteQuestionOverPageAsksPerson(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><html><head><title>Watch</title></head><body><h1>The page</h1><p>` + longText + longText + longText + `</p>
<div id="age-gate" style="position:fixed;inset:0;background:#000;color:#fff">You must be 18 years of age or older. <button>Enter</button></div></body></html>`))
	}))
	defer s.Close()
	asked := 0
	testHumanHook = func(tab *cdpTab) {
		asked++
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tab.eval(ctx, `document.getElementById("age-gate").remove()`, nil)
	}
	defer func() { testHumanHook = nil }()
	_, st := runSite(t, &Job{}, s.URL+"/")
	if !strings.HasPrefix(st, "done") || asked != 1 {
		t.Fatalf("status %q, asked %d times", st, asked)
	}
}

func TestSortableVideos(t *testing.T) {
	out := string(sortableVideos([]byte(`<ol><li><video src="Videos/a.mp4"></video><a href="Videos/a.mp4">a.mp4</a></li><li><a href="x/b%20c.webm">b c.webm</a></li></ol>`),
		func(rel string) int64 { return map[string]int64{"Videos/a.mp4": 5, "x/b c.webm": 900}[rel] }))
	for _, want := range []string{`data-size="5"`, `data-size="900"`, "at-videos-sort", "largest first"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}
