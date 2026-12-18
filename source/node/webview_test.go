package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	for _, want := range []string{
		`id="live" href="https://ex.com/contact" data-at-missing="1" data-at-live="https://ex.com/contact"`,
		`id="gone" href="blog/index.html" data-at-missing="1"`,
		`id="up" href="../../etc/passwd" data-at-missing="1"`,
		`id="at-missing-style"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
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
