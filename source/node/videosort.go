package main

// ---------- A saved copy's Videos page, sorted (1.0.7) ----------
//
// Added when the page is viewed, so copies made before get it too: every video says its size,
// the largest comes first, and the order can be changed. The list only points at the saved
// files; nothing is copied.

import (
	"bytes"
	"net/url"
	"strconv"

	"golang.org/x/net/html"
)

const videoSortJS = `(function(){var ol=document.querySelector("ol");if(!ol)return;var items=[].slice.call(ol.children);
function mb(n){return n>=1073741824?(n/1073741824).toFixed(2)+" GB":n>=1048576?(n/1048576).toFixed(1)+" MB":Math.ceil(n/1024)+" KB"}
items.forEach(function(li,i){li._n=i;li._size=+li.getAttribute("data-size")||0;var a=li.querySelector("a[href]");li._name=a?a.textContent:"";
 var t=document.createElement("b");t.textContent=li._size?mb(li._size):"";t.style.cssText="display:block;margin-top:10px";li.insertBefore(t,li.firstChild)});
var by={big:function(a,b){return b._size-a._size},small:function(a,b){return a._size-b._size},name:function(a,b){return a._name.localeCompare(b._name,undefined,{numeric:true})},found:function(a,b){return a._n-b._n}};
var l=document.createElement("label");l.textContent="Sort by ";var s=document.createElement("select");
[["big","Size, largest first"],["small","Size, smallest first"],["name","Name"],["found","Order found"]].forEach(function(o){var x=document.createElement("option");x.value=o[0];x.textContent=o[1];s.appendChild(x)});
s.style.cssText="font:inherit;padding:4px 8px";l.appendChild(s);ol.parentNode.insertBefore(l,ol);
function go(){items.slice().sort(function(a,b){return by[s.value](a,b)||a._n-b._n}).forEach(function(li){ol.appendChild(li)})}
s.addEventListener("change",go);go()})();`

// sortableVideos gives each listed video its size and the page its sort control. size answers
// for a file inside the copy.
func sortableVideos(body []byte, size func(rel string) int64) []byte {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return body
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "li" {
			var best int64
			var in func(x *html.Node)
			in = func(x *html.Node) {
				if x.Type == html.ElementNode && (x.Data == "video" || x.Data == "a") {
					ref := getAttr(x, "src")
					if x.Data == "a" {
						ref = getAttr(x, "href")
					}
					if u, err := url.Parse(ref); err == nil && u.Scheme == "" && u.Host == "" && u.Path != "" {
						if rel, ok := safeWebCopyRel(u.Path); ok {
							best = max(best, size(rel))
						}
					}
				}
				for c := x.FirstChild; c != nil; c = c.NextSibling {
					in(c)
				}
			}
			in(n)
			setAttr(n, "data-size", strconv.FormatInt(best, 10))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	var out bytes.Buffer
	if html.Render(&out, doc) != nil {
		return body
	}
	b := out.Bytes()
	i := bytes.LastIndex(b, []byte("</body>"))
	if i < 0 {
		return body
	}
	return append(append(append([]byte{}, b[:i]...), "<script id=\"at-videos-sort\">"+videoSortJS+"</script>"...), b[i:]...)
}
