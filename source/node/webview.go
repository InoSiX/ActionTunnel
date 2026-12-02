package main

// ---------- Saved website viewer: links that were not saved (0.7.3) ----------
//
// A saved copy keeps a link to the live site for every page it did not download (outside
// the site, or beyond "Links to follow"), and a page that failed to download leaves a link
// to a file that does not exist. When the viewer serves a saved page, each such link gets a
// red ✕ and its click is stopped with a short note, so reading the copy never silently
// leaves it for the internet or ends on an error page.

import (
	"bytes"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

// dirLister answers "is this file in the copy?" with one listing per folder, so a page
// with hundreds of links costs a few listings, not hundreds of lookups.
func dirLister(st Store, root string) func(rel string) bool {
	seen := map[string]map[string]bool{}
	return func(rel string) bool {
		dir, name := path.Split(rel)
		dir = strings.TrimSuffix(dir, "/")
		set, ok := seen[dir]
		if !ok {
			if len(seen) >= 64 { // a very spread-out page: unknown counts as saved
				return true
			}
			set = map[string]bool{}
			if l, err := st.List(cleanRel(root + "/" + dir)); err == nil {
				for _, e := range l {
					if !e.Dir {
						set[e.Name] = true
					} else {
						set[e.Name+"/"] = true
					}
				}
			}
			seen[dir] = set
		}
		return set[name]
	}
}

const missingStyle = `a[data-at-missing]{text-decoration-color:#d92d20!important}
a[data-at-missing]::after{content:"\2715";display:inline-block;margin-left:.25em;font:700 .8em/1 system-ui,sans-serif;color:#d92d20;vertical-align:.1em;text-decoration:none}
#at-miss-note{position:fixed;left:50%;bottom:16px;transform:translateX(-50%);z-index:2147483647;max-width:min(92vw,520px);padding:10px 14px;border-radius:10px;background:#1d1f24;color:#fff;font:14px/1.4 system-ui,sans-serif;box-shadow:0 6px 24px rgba(0,0,0,.35)}
#at-miss-note b{color:#ff8a80}#at-miss-note a{color:#9cd2ff;margin-left:8px}`

const missingScript = `(function(){var t;document.addEventListener("click",function(e){var a=e.target.closest&&e.target.closest("a[data-at-missing]");if(!a)return;e.preventDefault();e.stopPropagation();
var n=document.getElementById("at-miss-note");if(!n){n=document.createElement("div");n.id="at-miss-note";n.setAttribute("role","status");document.body.appendChild(n)}
var live=a.getAttribute("data-at-live");n.innerHTML="<b>✕ Not in this saved copy.</b> ";n.appendChild(document.createTextNode(live?"This page was not downloaded with the backup.":"This page could not be downloaded."));
if(live&&/^https?:/i.test(live)){var o=document.createElement("a");o.href=live;o.target="_blank";o.rel="noopener noreferrer";o.textContent="Open the live page";n.appendChild(o)}
clearTimeout(t);t=setTimeout(function(){n.remove()},6000)},true)})();`

// markMissingLinks marks the links of one saved page (at pageRel inside the copy) whose
// target is not in the copy. has reports whether a file inside the copy exists.
func markMissingLinks(body []byte, pageRel string, has func(rel string) bool) []byte {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return body
	}
	dir := path.Dir(pageRel)
	marked := 0
	var head, bodyEl *html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head":
				if head == nil {
					head = n
				}
			case "body":
				if bodyEl == nil {
					bodyEl = n
				}
			case "a", "area":
				for _, at := range n.Attr {
					if strings.ToLower(at.Key) != "href" {
						continue
					}
					if live, missing := linkMissing(at.Val, dir, has); missing {
						n.Attr = append(n.Attr, html.Attribute{Key: "data-at-missing", Val: "1"})
						if live != "" {
							n.Attr = append(n.Attr, html.Attribute{Key: "data-at-live", Val: live})
						}
						marked++
					}
					break
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if marked == 0 {
		return body
	}
	st := &html.Node{Type: html.ElementNode, Data: "style", Attr: []html.Attribute{{Key: "id", Val: "at-missing-style"}}}
	st.AppendChild(&html.Node{Type: html.TextNode, Data: missingStyle})
	sc := &html.Node{Type: html.ElementNode, Data: "script"}
	sc.AppendChild(&html.Node{Type: html.TextNode, Data: missingScript})
	if head != nil {
		head.AppendChild(st)
	} else if bodyEl != nil {
		bodyEl.AppendChild(st)
	}
	if bodyEl != nil {
		bodyEl.AppendChild(sc)
	}
	var out bytes.Buffer
	if html.Render(&out, doc) != nil {
		return body
	}
	return out.Bytes()
}

// linkMissing: whether a link leaves the copy; live is the address on the internet when
// the link still points there.
func linkMissing(href, dir string, has func(string) bool) (live string, missing bool) {
	h := strings.TrimSpace(href)
	lh := strings.ToLower(h)
	if h == "" || strings.HasPrefix(h, "#") {
		return "", false
	}
	for _, p := range []string{"mailto:", "tel:", "javascript:", "data:", "sms:", "blob:"} {
		if strings.HasPrefix(lh, p) {
			return "", false
		}
	}
	u, err := url.Parse(h)
	if err != nil {
		return "", false
	}
	if u.Scheme != "" || u.Host != "" {
		// the mirror keeps full addresses only for what it did not save
		if u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "" {
			return u.String(), true
		}
		return "", false
	}
	if u.Path == "" { // "?x" or "#x" on the same page
		return "", false
	}
	p := u.Path
	if strings.HasPrefix(p, "/") { // the copy never makes absolute paths: it would leave the copy
		return "", true
	}
	target := path.Join(dir, p)
	if strings.HasPrefix(target, "../") || target == ".." {
		return "", true
	}
	if strings.HasSuffix(p, "/") || target == "." {
		target = strings.TrimPrefix(target+"/index.html", "./")
	}
	return "", !has(target)
}
