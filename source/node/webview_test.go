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
