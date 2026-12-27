package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarkMissingLinks(t *testing.T) {
	files := map[string]bool{"ex.com/index.html": true, "ex.com/about/index.html": true, "ex.com/a b.html": true}
	has := func(p string) bool { return files[p] }
	page := `<html><head><title>x</title></head><body>
<a id="ok1" href="about/index.html">a</a>
<a id="ok2" href="a%20b.html#top">b</a>
<a id="ok3" href="#frag">c</a>
<a id="ok4" href="mailto:x@y">d</a>
<a id="live" href="https://ex.com/contact">e</a>
<a id="gone" href="blog/index.html">f</a>
<a id="up" href="../../etc/passwd">g</a>
</body></html>`
	out := string(markMissingLinks([]byte(page), "ex.com/index.html", has))
	for _, id := range []string{"ok1", "ok2", "ok3", "ok4"} {
		if strings.Contains(out, `id="`+id+`" data-at-missing`) || strings.Contains(out, `href="`+id) {
			t.Fatalf("%s marked:\n%s", id, out)
		}
	}
	// x/net/html may write attributes in any order: check each link's tag for its attributes
	tagOf := func(id string) string {
		i := strings.Index(out, `id="`+id+`"`)
		if i < 0 {
			return ""
		}
		st := strings.LastIndex(out[:i], "<")
		en := strings.Index(out[i:], ">")
		return out[st : i+en]
	}
	for id, want := range map[string][]string{
		"live": {`href="https://ex.com/contact"`, `data-at-missing="1"`, `data-at-live="https://ex.com/contact"`},
		"gone": {`href="blog/index.html"`, `data-at-missing="1"`},
		"up":   {`href="../../etc/passwd"`, `data-at-missing="1"`},
	} {
		tag := tagOf(id)
		for _, w := range want {
			if !strings.Contains(tag, w) {
				t.Fatalf("link %s: missing %q in %q\n%s", id, w, tag, out)
			}
		}
	}
	if strings.Contains(out, "<style") {
		t.Fatalf("nothing is drawn on a saved page:\n%s", out)
	}
	if strings.Count(out, "data-at-missing=") != 3 {
		t.Fatalf("want 3 marked:\n%s", out)
	}
	// nothing missing: the page is served unchanged
	clean := `<html><body><a href="about/index.html">a</a></body></html>`
	if got := string(markMissingLinks([]byte(clean), "ex.com/index.html", has)); got != clean {
		t.Fatalf("changed: %s", got)
	}
}

func TestCleanHideSelectorAndEnhanceHTML(t *testing.T) {
	for _, bad := range []string{"", "div{color:red}", "</style><script>alert(1)", "a;b", "div\nspan", strings.Repeat("a", 301)} {
		if _, ok := cleanHideSelector(bad); ok {
			t.Fatalf("expected selector %q to be rejected", bad)
		}
	}
	for _, good := range []string{"#banner", ".ad-box", "main > div:nth-of-type(2)"} {
		if got, ok := cleanHideSelector(good); !ok || got != good {
			t.Fatalf("expected selector %q to be accepted, got %q (%v)", good, got, ok)
		}
	}
	page := `<html><head><title>Hi</title></head><body><div id="ad">promo</div><p>hi</p></body></html>`
	out := string(enhanceSavedHTML([]byte(page), "ex.com/index.html", func(string) bool { return true }, []string{"#ad", "bad{x}"}))
	if !strings.Contains(out, `id="at-hidden-style"`) || !strings.Contains(out, `#ad{display:none!important}`) {
		t.Fatalf("missing hidden style in %s", out)
	}
	if strings.Contains(out, "bad{x}") {
		t.Fatalf("unsafe selector leaked into %s", out)
	}
	if !strings.Contains(out, `id="at-picker-script"`) {
		t.Fatalf("missing picker script in %s", out)
	}
}

func TestParseHTTPRange(t *testing.T) {
	cases := []struct {
		hdr       string
		size      int64
		from, to  int64
		ranged    bool
		wantOK    bool
	}{
		{"", 100, 0, 99, false, true},
		{"bytes=0-", 100, 0, 99, true, true},
		{"bytes=10-19", 100, 10, 19, true, true},
		{"bytes=50-500", 100, 50, 99, true, true},
		{"bytes=-20", 100, 80, 99, true, true},
		{"bytes=-500", 100, 0, 99, true, true},
		{"bytes=100-", 100, 0, 0, true, false},
		{"bytes=20-10", 100, 0, 0, true, false},
		{"items=0-10", 100, 0, 0, true, false},
	}
	for _, tc := range cases {
		f, to, rg, ok := parseHTTPRange(tc.hdr, tc.size)
		if ok != tc.wantOK || rg != tc.ranged || (ok && (f != tc.from || to != tc.to)) {
			t.Fatalf("parseHTTPRange(%q, %d) = (%d,%d,%v,%v), want (%d,%d,%v,%v)",
				tc.hdr, tc.size, f, to, rg, ok, tc.from, tc.to, tc.ranged, tc.wantOK)
		}
	}
}

func TestWebCopyServeRangeAndHide(t *testing.T) {
	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatalf("openVault: %v", err)
	}
	a.vault = v
	a.node.SiteKey = []byte("0123456789abcdef0123456789abcdef")
	// Add an active master user and a local shared folder holding the mock saved website.
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	u := UserRec{Name: "alice", Status: "active", Master: true, PubKey: base64.StdEncoding.EncodeToString(pub)}
	a.db.Recs[rkey("user", "alice")] = &Record{Kind: "user", ID: "alice", Data: mustMarshal(u)}
	rootDir := t.TempDir()
	siteDir := filepath.Join(rootDir, "ex.com")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte(`<html><head></head><body><div id="ad">ad</div><video src="v.mp4"></video></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	videoData := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if err := os.WriteFile(filepath.Join(siteDir, "v.mp4"), videoData, 0o644); err != nil {
		t.Fatal(err)
	}
	a.node.Folders = []Folder{{Name: "Backups", Path: rootDir}}
	wc := WebCopy{Website: "ws1", Title: "Ex", URL: "https://ex.com/", Loc: "n/" + a.node.NodeID + "/Backups", Start: "ex.com/index.html", Saved: time.Now().Unix()}
	a.db.Recs[rkey("webcopy", "wc1")] = &Record{Kind: "webcopy", ID: "wc1", Data: mustMarshal(wc)}

	// Build a valid viewer ticket for wc1.
	tb, _ := json.Marshal(webTicket{ID: "wc1", L: wc.Loc, U: "alice", E: time.Now().Add(time.Hour).Unix()})
	tok := base64.RawURLEncoding.EncodeToString(tb) + "." + a.webTicketMAC(tb)

	// 1. Range request on saved video returns 206 Partial Content with exact slice.
	req := httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/v.mp4", nil)
	req.Header.Set("Range", "bytes=10-15")
	rw := httptest.NewRecorder()
	a.hWebCopyServe(rw, req)
	if rw.Code != http.StatusPartialContent || rw.Header().Get("Accept-Ranges") != "bytes" || rw.Header().Get("Content-Range") != "bytes 10-15/36" || rw.Body.String() != "ABCDEF" {
		t.Fatalf("range 10-15: code=%d ar=%q cr=%q body=%q", rw.Code, rw.Header().Get("Accept-Ranges"), rw.Header().Get("Content-Range"), rw.Body.String())
	}

	// 2. Suffix range request works too.
	req = httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/v.mp4", nil)
	req.Header.Set("Range", "bytes=-4")
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, req)
	if rw.Code != http.StatusPartialContent || rw.Body.String() != "WXYZ" {
		t.Fatalf("suffix range: code=%d body=%q", rw.Code, rw.Body.String())
	}

	// 3. Out-of-bounds range returns 416.
	req = httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/v.mp4", nil)
	req.Header.Set("Range", "bytes=999-")
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, req)
	if rw.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range: code=%d, want 416", rw.Code)
	}

	// A style sheet saved without .css on its name still applies, and fonts may be read by the
	// sandboxed page.
	if err := os.WriteFile(filepath.Join(siteDir, "load.php"), []byte("p{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/load.php", nil)
	req.Header.Set("Sec-Fetch-Dest", "style")
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, req)
	if ct := rw.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") || rw.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("style sheet: type %q, allow %q", ct, rw.Header().Get("Access-Control-Allow-Origin"))
	}

	// 4. Hide an element via hWebCopyHide and verify it persists in served HTML with no-cache.
	alice := &Ctx{Name: "alice", U: &u, Sess: &Session{Priv: priv}}
	rw = httptest.NewRecorder()
	a.hWebCopyHide(rw, httptest.NewRequest("POST", "/api/webcopies/hide", bytes.NewBufferString(`{"id":"wc1","page":"ex.com/index.html","selector":"#ad","action":"add"}`)), alice)
	if rw.Code != 200 {
		t.Fatalf("hWebCopyHide add = %d: %s", rw.Code, rw.Body.String())
	}
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/index.html", nil))
	if rw.Code != 200 || rw.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(rw.Body.String(), "#ad{display:none!important}") {
		t.Fatalf("served HTML missing hidden rule: code=%d cc=%q body=%s", rw.Code, rw.Header().Get("Cache-Control"), rw.Body.String())
	}

	// 5. Restore the element and verify it's gone from served HTML.
	rw = httptest.NewRecorder()
	a.hWebCopyHide(rw, httptest.NewRequest("POST", "/api/webcopies/hide", bytes.NewBufferString(`{"id":"wc1","page":"ex.com/index.html","selector":"#ad","action":"remove"}`)), alice)
	if rw.Code != 200 {
		t.Fatalf("hWebCopyHide remove = %d: %s", rw.Code, rw.Body.String())
	}
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/index.html", nil))
	if strings.Contains(rw.Body.String(), "#ad{display:none!important}") {
		t.Fatalf("removed rule still present: %s", rw.Body.String())
	}
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestScriptAnalysisAndBlocking(t *testing.T) {
	page := `<html><head><title>T</title><script type="text/javascript" src="../ads.example/pop.js"></script></head><body><script>document.addEventListener("click",()=>{window.open("https://evil.example")});eval("x")</script><script src="app.js"></script></body></html>`
	readLocal := func(rel string) []byte {
		if rel == "ads.example/pop.js" {
			return []byte(`window.open("https://pop.example");`)
		}
		return []byte(`console.log("ok")`)
	}
	out := string(enhanceSavedHTMLFull([]byte(page), "ex.com/index.html", "ex.com", func(string) bool { return true }, readLocal, nil, []string{"host:ads.example"}, false, savedVideos{}))
	if !strings.Contains(out, `id="at-popup-guard"`) {
		t.Fatalf("expected popup guard when allowPopups=false")
	}
	if !strings.Contains(out, `type="text/blocked-by-at"`) || !strings.Contains(out, `data-at-orig-type="text/javascript"`) {
		t.Fatalf("expected blocked external script to be rewritten: %s", out)
	}
	if !strings.Contains(out, `"3rd-party"`) || !strings.Contains(out, `"popup"`) || !strings.Contains(out, `"click-hijack"`) || !strings.Contains(out, `"obfuscated"`) {
		t.Fatalf("expected heuristic flags in window.__AT_SCRIPTS: %s", out)
	}
	if !strings.Contains(out, `window.__AT_SCRIPTS=`) {
		t.Fatalf("missing scripts metadata in %s", out)
	}
	// With allowPopups=true, popup guard is omitted.
	out2 := string(enhanceSavedHTMLFull([]byte(page), "ex.com/index.html", "ex.com", func(string) bool { return true }, readLocal, nil, nil, true, savedVideos{}))
	if strings.Contains(out2, `id="at-popup-guard"`) {
		t.Fatalf("did not expect popup guard when allowPopups=true")
	}
}

func TestWebCopyScriptsEndpointAndCSP(t *testing.T) {
	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatalf("openVault: %v", err)
	}
	a.vault = v
	a.node.SiteKey = []byte("0123456789abcdef0123456789abcdef")
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	u := UserRec{Name: "alice", Status: "active", Master: true, PubKey: base64.StdEncoding.EncodeToString(pub)}
	a.db.Recs[rkey("user", "alice")] = &Record{Kind: "user", ID: "alice", Data: mustMarshal(u)}
	rootDir := t.TempDir()
	siteDir := filepath.Join(rootDir, "ex.com")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte(`<html><head><script src="../ads.example/pop.js"></script></head><body>ok</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	a.node.Folders = []Folder{{Name: "Backups", Path: rootDir}}
	wc := WebCopy{Website: "ws1", Title: "Ex", URL: "https://ex.com/", Loc: "n/" + a.node.NodeID + "/Backups", Start: "ex.com/index.html", Saved: time.Now().Unix()}
	a.db.Recs[rkey("webcopy", "wc1")] = &Record{Kind: "webcopy", ID: "wc1", Data: mustMarshal(wc)}
	tb, _ := json.Marshal(webTicket{ID: "wc1", L: wc.Loc, U: "alice", E: time.Now().Add(time.Hour).Unix()})
	tok := base64.RawURLEncoding.EncodeToString(tb) + "." + a.webTicketMAC(tb)

	// Default CSP blocks popups and modals.
	rw := httptest.NewRecorder()
	a.hWebCopyServe(rw, httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/index.html", nil))
	if csp := rw.Header().Get("Content-Security-Policy"); strings.Contains(csp, "allow-popups") || strings.Contains(csp, "allow-modals") {
		t.Fatalf("expected popups/modals blocked by default CSP, got %q", csp)
	}

	// Block ads.example host via POST /api/webcopies/scripts.
	alice := &Ctx{Name: "alice", U: &u, Sess: &Session{Priv: priv}}
	rw = httptest.NewRecorder()
	a.hWebCopyScripts(rw, httptest.NewRequest("POST", "/api/webcopies/scripts", bytes.NewBufferString(`{"id":"wc1","action":"toggle","scriptId":"host:ads.example","blocked":true}`)), alice)
	if rw.Code != 200 {
		t.Fatalf("toggle block failed: %d %s", rw.Code, rw.Body.String())
	}
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/index.html", nil))
	if !strings.Contains(rw.Body.String(), `type="text/blocked-by-at"`) {
		t.Fatalf("expected script to be blocked in served HTML: %s", rw.Body.String())
	}

	// Allow popups explicitly -> CSP updates and popup guard disappears.
	rw = httptest.NewRecorder()
	a.hWebCopyScripts(rw, httptest.NewRequest("POST", "/api/webcopies/scripts", bytes.NewBufferString(`{"id":"wc1","action":"popups","allowPopups":true}`)), alice)
	if rw.Code != 200 {
		t.Fatalf("popups toggle failed: %d %s", rw.Code, rw.Body.String())
	}
	rw = httptest.NewRecorder()
	a.hWebCopyServe(rw, httptest.NewRequest("GET", "/webcopy/"+tok+"/ex.com/index.html", nil))
	if csp := rw.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "allow-popups") {
		t.Fatalf("expected allow-popups after enabling, got %q", csp)
	}
	if strings.Contains(rw.Body.String(), `id="at-popup-guard"`) {
		t.Fatalf("did not expect popup guard after enabling popups")
	}
}

func TestSavedVideosForPageAndRewrite(t *testing.T) {
	vhtml := `<!doctype html><ol><li><video controls preload="metadata" src="cdn.example/fs/clip%201.mp4"></video><a href="cdn.example/fs/clip%201.mp4">clip 1.mp4</a> (video file)<br><small>From <a href="https://ex.com/watch/42/">https://ex.com/watch/42/</a><br>Address: https://cdn.example/fs/clip%201.mp4</small></li></ol>`
	got := savedVideosForPage([]byte(vhtml), "ex.com/watch/42/index.html", "https://ex.com/watch/42/")
	if len(got) != 1 || got[0] != "../../../cdn.example/fs/clip%201.mp4" {
		t.Fatalf("savedVideosForPage = %v, want [../../../cdn.example/fs/clip%%201.mp4]", got)
	}
	// Multi-page backup with >3 videos: match subpage by local path even when pageURL is empty or root.
	multi := `<!doctype html><ol>` +
		`<li><video controls src="cdn.example/1.mp4"></video><small><a href="https://ex.com/watch/1/">1</a></small></li>` +
		`<li><video controls src="cdn.example/2.mp4"></video><small><a href="https://ex.com/watch/2/">2</a></small></li>` +
		`<li><video controls src="cdn.example/3.mp4"></video><small><a href="https://ex.com/watch/3/">3</a></small></li>` +
		`<li><video controls src="cdn.example/4.mp4"></video><small><a href="https://ex.com/watch/4/">4</a></small></li>` +
		`</ol>`
	gotMulti := savedVideosForPage([]byte(multi), "ex.com/watch/3/index.html", "https://ex.com/")
	if len(gotMulti) != 1 || gotMulti[0] != "../../../cdn.example/3.mp4" {
		t.Fatalf("savedVideosForPage multi = %v, want [../../../cdn.example/3.mp4]", gotMulti)
	}
	// Also match when pageURL has query string (hashed filename like watch_xxxxxxxx.html).
	withQ := `<!doctype html><ol>` +
		`<li><video controls src="cdn.example/q.mp4"></video><small><a href="https://ex.com/watch.php?v=99">q</a></small></li>` +
		`<li><video controls src="cdn.example/a.mp4"></video><small><a href="https://ex.com/a/">a</a></small></li>` +
		`<li><video controls src="cdn.example/b.mp4"></video><small><a href="https://ex.com/b/">b</a></small></li>` +
		`<li><video controls src="cdn.example/c.mp4"></video><small><a href="https://ex.com/c/">c</a></small></li>` +
		`</ol>`
	cands := localPathCandidates("https://ex.com/watch.php?v=99")
	if len(cands) == 0 {
		t.Fatal("localPathCandidates returned empty")
	}
	gotQ := savedVideosForPage([]byte(withQ), cands[0], "")
	if len(gotQ) != 1 || gotQ[0] != "../cdn.example/q.mp4" {
		t.Fatalf("savedVideosForPage query (%s) = %v, want [../cdn.example/q.mp4]", cands[0], gotQ)
	}
	// Verify viewerPickerScript includes generic HTML5 video player toggle and arrow key handlers.
	for _, want := range []string{`d.at==="videoPlayer"`, `ArrowRight`, `ArrowLeft`, `ArrowUp`, `ArrowDown`, `isLocalURL`} {
		if !strings.Contains(viewerPickerScript, want) {
			t.Fatalf("viewerPickerScript missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(viewerPickerScript), "</script") {
		t.Fatal("viewerPickerScript must not contain </script")
	}
	// Verify rewriteHTML resolves redirected videos via m.moved and binds empty <video> tags from m.captured.
	base := mustParseURL(t, "https://ex.com/watch/42/")
	m := &mirror{
		root:     base,
		local:    map[string]string{},
		queued:   map[string]bool{},
		moved:    map[string]string{"https://ex.com/vfile/42.mp4": "https://cdn.example/fs/42_720p.mp4?t=signed"},
		captured: map[string][]*url.URL{keyOf(base): {mustParseURL(t, "https://cdn.example/fs/42_720p.mp4?t=signed")}},
	}
	noopAdd := func(*url.URL, int, bool) {}
	raw := `<html><body><video id="a" src="/vfile/42.mp4"></video><video id="b"></video></body></html>`
	rewritten := string(m.rewriteHTML([]byte(raw), base, "ex.com/watch/42/index.html", 0, noopAdd))
	if strings.Contains(rewritten, `src="/vfile/42.mp4`) || strings.Contains(rewritten, `../ex.com/vfile/42`) {
		t.Fatalf("expected redirected video URL to be rewritten to CDN path: %s", rewritten)
	}
	if strings.Count(rewritten, "cdn.example/fs/42_720p_") < 2 {
		t.Fatalf("expected both redirected and empty <video> tags to bind saved CDN video: %s", rewritten)
	}
}

func TestWebCopyTree(t *testing.T) {
	a := newTestApp(t)
	rootDir := t.TempDir()
	mustWrite := func(rel string, n int) {
		p := filepath.Join(rootDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("ex.com/index.html", 100)
	mustWrite("cdn.example/videos/big.mp4", 5000)
	mustWrite("cdn.example/img/thumb.jpg", 300)
	a.node.Folders = []Folder{{Name: "Backups", Path: rootDir}}
	wc := WebCopy{Website: "ws1", Title: "Ex", URL: "https://ex.com/", Loc: "n/" + a.node.NodeID + "/Backups", Start: "ex.com/index.html"}
	a.db.Recs[rkey("webcopy", "wc1")] = &Record{Kind: "webcopy", ID: "wc1", Data: mustMarshal(wc)}
	alice := &Ctx{Name: "alice", U: &UserRec{Name: "alice", Status: "active", Master: true}}
	rw := httptest.NewRecorder()
	a.hWebCopyTree(rw, httptest.NewRequest("GET", "/api/webcopies/tree?id=wc1", nil), alice)
	if rw.Code != 200 {
		t.Fatalf("hWebCopyTree = %d: %s", rw.Code, rw.Body.String())
	}
	var resp struct {
		Tree    *copyTreeNode `json:"tree"`
		Entries int           `json:"entries"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Tree == nil || resp.Tree.Size != 5400 || resp.Tree.Files != 3 {
		t.Fatalf("unexpected tree root: %+v", resp.Tree)
	}
	if len(resp.Tree.Kids) != 2 || resp.Tree.Kids[0].Name != "cdn.example" || resp.Tree.Kids[0].Size != 5300 {
		t.Fatalf("expected largest folder first (cdn.example=5300), got %+v", resp.Tree.Kids)
	}
}

// A served copy lays a saved video that fell below its player's room back over it.
func TestViewerSeatsSavedVideo(t *testing.T) {
	out := string(enhanceSavedHTML([]byte(`<html><body><div data-at-video="1"><video src="v.mp4"></video></div></body></html>`), "p.html", func(string) bool { return true }, nil))
	if !strings.Contains(out, "seatVideo();") {
		t.Fatal("the viewer does not place the saved video")
	}
}
