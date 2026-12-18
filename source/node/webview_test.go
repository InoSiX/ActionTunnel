package main

import (
	"strings"
	"testing"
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
	if !strings.Contains(out, `id="at-missing-style"`) {
		t.Fatalf("missing style in\n%s", out)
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
