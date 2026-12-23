package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testUS = `// ==UserScript==
// @name     Tidy
// @version  2
// @match    http://127.0.0.1/*
// @exclude  *private*
// @grant    GM_addStyle
// ==/UserScript==
GM_addStyle(".ad{display:none}");
document.getElementById("greet").textContent="changed by the userscript";
GM_setValue("n",(GM_getValue("n",0))+1);
GM_download("/extra.bin","extra.bin");
const s="</script>";`

func TestUserScriptParse(t *testing.T) {
	m, err := parseUserScript(testUS)
	if err != nil || m.Name != "Tidy" || m.Version != "2" || len(m.Match) != 1 || len(m.Exclude) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	for _, bad := range []string{`alert(1)`, "// ==UserScript==\n// @name x\n// ==/UserScript==\nalert(1)"} {
		if _, err := parseUserScript(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Added through the API, a script runs on its pages in the download browser: what it changes
// is what is saved, a file it asks for is saved too, and an excluded page is left alone.
func TestWebsiteUserScript(t *testing.T) {
	testBrowser(t)
	allowLoopbackDial(t)
	a, h, _ := loginTestApp(t)
	body, _ := json.Marshal(map[string]any{"action": "save", "code": testUS, "viewer": true})
	if w := call(h, "POST", "/api/websites/userscripts", tokRoot, string(body)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := call(h, "GET", "/api/websites/userscripts", tokRoot, ""); !strings.Contains(w.Body.String(), `"name":"Tidy"`) {
		t.Fatal(w.Code, w.Body)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/private":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<!doctype html><html><head><title>T</title></head><body><p id="greet">as sent</p><p>%s</p><a href="/private">more</a></body></html>`, longText)
		case "/extra.bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("the extra file"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	depth := 1
	j := &Job{}
	j.Src, j.Depth, j.MaxPages, j.MaxMB, j.NoAdblock = []string{s.URL + "/"}, &depth, 10, 100, true
	var st string
	(&JobQueue{a: a}).execWebsite(j, &localStore{base: dir}, Loc{}, func(x, m string) { st = x + " " + m })
	if !strings.HasPrefix(st, "done") {
		t.Fatal(st, j.Log)
	}
	read := func(pat string) string {
		f, _ := filepath.Glob(filepath.Join(dir, "*", "*", pat))
		if len(f) != 1 {
			t.Fatalf("%s: %v (%v)", pat, f, j.Log)
		}
		b, _ := os.ReadFile(f[0])
		return string(b)
	}
	if p := read("index.html"); !strings.Contains(p, ">changed by the userscript<") {
		t.Fatalf("the change is not in the saved page:\n%s", p)
	}
	if p := read(filepath.Join("private", "index.html")); !strings.Contains(p, ">as sent<") {
		t.Fatalf("the excluded page was touched:\n%s", p)
	}
	if read("extra.bin") != "the extra file" {
		t.Fatal("the asked-for file is wrong")
	}
	out := string(injectUserScripts([]byte("<html><body></body></html>"), a.userScripts()))
	if strings.Count(out, "</script>") != 1 {
		t.Fatalf("the script can end its own element early: %s", out)
	}
}
