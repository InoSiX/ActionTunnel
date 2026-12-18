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
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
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

// cleanHideSelector validates a user-picked CSS selector before storing or injecting it into
// a <style> element so it cannot break out of a CSS declaration block or the style tag.
func cleanHideSelector(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 300 {
		return "", false
	}
	if strings.ContainsAny(s, "{}<;\r\n\x00") {
		return "", false
	}
	return s, true
}

func buildHiddenCSS(hidden []string) string {
	var b strings.Builder
	for _, raw := range hidden {
		if sel, ok := cleanHideSelector(raw); ok {
			b.WriteString(sel)
			b.WriteString("{display:none!important}\n")
		}
	}
	return b.String()
}

const viewerPickerScript = `(function(){
var on=false,box=null,cur=null;
function cssPath(el){
 if(!el||el.nodeType!==1)return "";
 if(el.id){var idSel="#"+CSS.escape(el.id);try{if(document.querySelectorAll(idSel).length===1)return idSel}catch(e){}}
 var parts=[];var n=el;
 while(n&&n.nodeType===1&&n.tagName.toLowerCase()!=="html"&&parts.length<6){
  var tag=n.tagName.toLowerCase();
  if(n.id){var s="#"+CSS.escape(n.id);try{if(document.querySelectorAll(s).length===1){parts.unshift(s);break}}catch(e){}}
  var part=tag;
  if(n.classList&&n.classList.length){
   var cls=[];for(var i=0;i<n.classList.length&&cls.length<2;i++){var c=n.classList[i];if(c&&!/^at-/.test(c)&&c.length<40)cls.push("."+CSS.escape(c))}
   if(cls.length)part+=cls.join("")
  }
  var p=n.parentElement;
  if(p){
   var same=0,idx=0;
   for(var k=0;k<p.children.length;k++){if(p.children[k].tagName===n.tagName){same++;if(p.children[k]===n)idx=same}}
   if(same>1)part+=":nth-of-type("+idx+")"
  }
  parts.unshift(part);
  try{if(document.querySelectorAll(parts.join(">")).length===1)break}catch(e){}
  n=p
 }
 return parts.join(">")
}
function ensureBox(){
 if(box)return box;
 box=document.createElement("div");box.id="at-pick-box";
 box.style.cssText="position:fixed;z-index:2147483646;pointer-events:none;border:2px solid #f43f5e;background:rgba(244,63,94,.16);border-radius:3px;display:none;box-sizing:border-box";
 document.documentElement.appendChild(box);return box
}
function ensureStyle(){
 var s=document.getElementById("at-hidden-style");
 if(!s){s=document.createElement("style");s.id="at-hidden-style";(document.head||document.documentElement).appendChild(s)}
 return s
}
function setPick(v){
 on=!!v;
 if(!on){cur=null;if(box)box.style.display="none";document.documentElement.style.cursor=""}
 else{document.documentElement.style.cursor="crosshair"}
}
function move(e){
 if(!on)return;
 var el=e.target;
 if(!el||el.nodeType!==1||el.id==="at-pick-box"||el.tagName==="HTML"||el.tagName==="BODY"){if(box)box.style.display="none";cur=null;return}
 cur=el;var r=el.getBoundingClientRect(),b=ensureBox();
 b.style.display="block";b.style.left=r.left+"px";b.style.top=r.top+"px";b.style.width=r.width+"px";b.style.height=r.height+"px"
}
function click(e){
 if(!on)return;
 var el=e.target;
 if(!el||el.nodeType!==1||el.id==="at-pick-box"||el.tagName==="HTML"||el.tagName==="BODY")return;
 e.preventDefault();e.stopPropagation();
 var sel=cssPath(el);
 if(!sel)return;
 var label=el.tagName.toLowerCase()+(el.id?"#"+el.id:(el.classList&&el.classList[0]?"."+el.classList[0]:""));
 ensureStyle().textContent+="\n"+sel+"{display:none!important}";
 if(box)box.style.display="none";
 try{parent.postMessage({at:"picked",selector:sel,label:label,path:location.pathname},"*")}catch(err){}
}
function key(e){if(on&&e.key==="Escape"){setPick(false);try{parent.postMessage({at:"pickEnd"},"*")}catch(err){}}}
document.addEventListener("mousemove",move,true);
document.addEventListener("click",click,true);
document.addEventListener("keydown",key,true);
window.addEventListener("message",function(e){
 var d=e.data;if(!d||typeof d!=="object")return;
 if(d.at==="pick")setPick(d.on);
 else if(d.at==="setHidden"&&Array.isArray(d.list)){
  ensureStyle().textContent=d.list.map(function(s){return s+"{display:none!important}"}).join("\n")
 }
 else if(d.at==="getScripts"){
  try{parent.postMessage({at:"scripts",list:window.__AT_SCRIPTS||[],path:location.pathname},"*")}catch(err){}
 }
});
try{parent.postMessage({at:"ready",path:location.pathname,scripts:window.__AT_SCRIPTS||[]},"*")}catch(err){}
// Reattach captured local videos when a saved page's JS player fails to load or leaves <video> detached.
(function(){
 var vids=window.__AT_VIDEOS;if(!Array.isArray(vids)||!vids.length)return;
 function needsFallback(v){
  var s=(v.getAttribute("src")||v.currentSrc||"").trim();
  if(!s||/^blob:/i.test(s)||/^https?:/i.test(s))return true;
  if(v.error||v.networkState===3)return true;
  return false;
 }
 function attach(){
  var els=[].slice.call(document.querySelectorAll("video"));
  if(!els.length)return;
  var idx=0;
  els.forEach(function(v){
   if(v.dataset.atBound||idx>=vids.length)return;
   v.addEventListener("error",function(){
    if(v.dataset.atBound||idx>=vids.length)return;
    v.dataset.atBound="1";v.src=vids[idx++];v.controls=true;v.preload="metadata";
   },{once:true});
   if(needsFallback(v)){
    v.dataset.atBound="1";
    while(v.firstChild)v.removeChild(v.firstChild);
    v.src=vids[idx++];v.controls=true;v.preload="metadata";
   }
  });
 }
 setTimeout(attach,400);setTimeout(attach,1800);
})();
})();`

// scriptInfo describes one <script> element discovered on a saved HTML page.
type scriptInfo struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // "external" or "inline"
	Src     string   `json:"src,omitempty"`
	Host    string   `json:"host,omitempty"`
	Label   string   `json:"label"`
	Flags   []string `json:"flags,omitempty"`
	Blocked bool     `json:"blocked"`
}

func validScriptBlockID(id string) bool {
	if len(id) < 4 || len(id) > 320 || strings.ContainsAny(id, "\r\n\x00") {
		return false
	}
	return strings.HasPrefix(id, "src:") || strings.HasPrefix(id, "inline:") || strings.HasPrefix(id, "host:")
}

var (
	scPopupRe      = regexp.MustCompile(`(?i)\b(?:window\.open|popunder|popads|popcash|propellerads|adsterra|exoclick)\b|target\s*=\s*["']?_blank|["']_blank["']|\.blur\s*\(\s*\)`)
	scClickRe      = regexp.MustCompile(`(?i)(?:document|window|body)\.addEventListener\s*\(\s*["'](?:click|mousedown|pointerdown|mouseup)["']|(?:document|window|body)\.on(?:click|mousedown|mouseup)\s*=`)
	scObfRe        = regexp.MustCompile(`(?i)\b(?:eval|Function)\s*\(|\batob\s*\(|String\.fromCharCode|_0x[0-9a-f]{4,}|(?:\\x[0-9a-f]{2}){6,}`)
	scNonSpaceRe   = regexp.MustCompile(`\s+`)
)

func isThirdPartyHost(host, siteHost string) bool {
	h := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(siteHost)), "www.")
	if h == "" || s == "" {
		return false
	}
	return h != s && !strings.HasSuffix(h, "."+s)
}

func analyzeScriptFlags(src, body, host, siteHost string) []string {
	flags := []string{}
	add := func(f string) {
		for _, x := range flags {
			if x == f {
				return
			}
		}
		flags = append(flags, f)
	}
	if isThirdPartyHost(host, siteHost) {
		add("3rd-party")
	}
	if scPopupRe.MatchString(src) || scPopupRe.MatchString(body) {
		add("popup")
	}
	if scClickRe.MatchString(body) {
		add("click-hijack")
	}
	if scObfRe.MatchString(body) {
		add("obfuscated")
	}
	return flags
}

// scriptHostFromSavedSrc extracts the original hostname for a saved script src.
// Website backups store files under "<host>/<path>" relative to the backup folder.
func scriptHostFromSavedSrc(src, pageRel string) string {
	s := strings.TrimSpace(src)
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return strings.ToLower(u.Hostname())
	}
	target := path.Clean(path.Join(path.Dir(pageRel), s))
	if strings.HasPrefix(target, "../") || target == ".." || target == "." {
		return ""
	}
	if i := strings.IndexByte(target, '/'); i > 0 {
		h := target[:i]
		// Strip port suffix inserted by mirror.localPath (e.g. "cdn.example.com_8080")
		if j := strings.LastIndexByte(h, '_'); j > 0 {
			allDigits := true
			for _, r := range h[j+1:] {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				h = h[:j]
			}
		}
		return strings.ToLower(h)
	}
	return ""
}

func isAtInternalScript(n *html.Node, body string) bool {
	for _, at := range n.Attr {
		k := strings.ToLower(at.Key)
		if k == "id" && (at.Val == "at-picker-script" || at.Val == "at-popup-guard" || at.Val == "at-scripts-data") {
			return true
		}
	}
	return strings.Contains(body, "at-miss-note")
}

func isExecutableScriptType(n *html.Node) bool {
	for _, at := range n.Attr {
		if strings.ToLower(at.Key) != "type" {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(strings.Split(at.Val, ";")[0]))
		if t == "" || t == "module" || t == "text/javascript" || t == "application/javascript" || t == "text/ecmascript" || t == "application/ecmascript" {
			return true
		}
		return false
	}
	return true
}

func setAttr(n *html.Node, key, val string) {
	for i := range n.Attr {
		if strings.ToLower(n.Attr[i].Key) == strings.ToLower(key) {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func getAttr(n *html.Node, key string) string {
	for _, at := range n.Attr {
		if strings.ToLower(at.Key) == strings.ToLower(key) {
			return at.Val
		}
	}
	return ""
}

const viewerPopupGuardScript = `(function(){
var origOpen=window.open;
function note(u){try{parent.postMessage({at:"popupBlocked",url:String(u||"")},"*")}catch(e){}}
window.open=function(u){note(u);return null};
document.addEventListener("click",function(e){
 if(e.isTrusted)return;
 var a=e.target&&e.target.closest&&e.target.closest("a[target]");
 if(a&&/^_blank$/i.test(a.getAttribute("target")||"")){e.preventDefault();e.stopPropagation();note(a.href)}
},true);
})();`

// savedVideosForPage reads Videos.html from a saved copy and returns relative paths from
// pageRel to any captured playable video files (preferring entries whose source page matches
// pageURL when multiple pages have videos).
func savedVideosForPage(videosHTML []byte, pageRel, pageURL string) []string {
	doc, err := html.Parse(bytes.NewReader(videosHTML))
	if err != nil {
		return nil
	}
	type entry struct {
		src  string
		page string
	}
	var all []entry
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "li" {
			var src, pg string
			var inner func(*html.Node)
			inner = func(x *html.Node) {
				if x.Type == html.ElementNode {
					if x.Data == "video" && src == "" {
						src = strings.TrimSpace(getAttr(x, "src"))
					} else if x.Data == "small" && pg == "" {
						for c := x.FirstChild; c != nil; c = c.NextSibling {
							if c.Type == html.ElementNode && c.Data == "a" {
								pg = strings.TrimSpace(getAttr(c, "href"))
								break
							}
						}
					}
				}
				for c := x.FirstChild; c != nil; c = c.NextSibling {
					inner(c)
				}
			}
			inner(n)
			if src != "" {
				all = append(all, entry{src: src, page: pg})
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(all) == 0 {
		return nil
	}
	normURL := func(s string) string {
		u, err := url.Parse(strings.TrimSpace(s))
		if err != nil {
			return strings.TrimRight(strings.TrimSpace(s), "/")
		}
		u.Fragment = ""
		return strings.TrimRight(u.String(), "/")
	}
	wantPage := normURL(pageURL)
	var matched []entry
	if wantPage != "" {
		for _, e := range all {
			if normURL(e.page) == wantPage {
				matched = append(matched, e)
			}
		}
	}
	pick := matched
	if len(pick) == 0 && len(all) <= 3 {
		// Small / single-page backup: fall back to the captured video(s) directly.
		pick = all
	}
	out := make([]string, 0, len(pick))
	seen := map[string]bool{}
	for _, e := range pick {
		dec, err := url.PathUnescape(e.src)
		if err != nil {
			dec = e.src
		}
		dec = strings.TrimPrefix(dec, "/")
		if seen[dec] || strings.HasPrefix(dec, "..") {
			continue
		}
		seen[dec] = true
		out = append(out, rel(pageRel, dec))
	}
	return out
}

// enhanceSavedHTML applies missing-link markers, persisted hidden-element CSS rules, and the
// dormant element-picker bridge script (controlled via postMessage from the viewer shell).
func enhanceSavedHTML(body []byte, pageRel string, has func(rel string) bool, hidden []string) []byte {
	return enhanceSavedHTMLFull(body, pageRel, "", has, nil, hidden, nil, true, nil)
}

// enhanceSavedHTMLFull adds script inventory, heuristic popup/obfuscation flags, non-destructive
// script blocking (rewriting blocked <script> tags to type="text/blocked-by-at"), a
// top-of-<head> popup guard when popups are disabled, and local video reattachment.
func enhanceSavedHTMLFull(body []byte, pageRel, siteHost string, has func(rel string) bool, readLocal func(rel string) []byte, hidden, blockedScripts []string, allowPopups bool, fallbackVideos []string) []byte {
	body = markMissingLinks(body, pageRel, has)
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return body
	}
	blocked := make(map[string]bool, len(blockedScripts))
	for _, b := range blockedScripts {
		blocked[strings.TrimSpace(b)] = true
	}
	var head, bodyEl *html.Node
	scripts := []scriptInfo{}
	seenID := map[string]bool{}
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
			case "script":
				if !isExecutableScriptType(n) {
					return
				}
				var sb strings.Builder
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.TextNode {
						sb.WriteString(c.Data)
					}
				}
				inlineBody := sb.String()
				if isAtInternalScript(n, inlineBody) {
					return
				}
				src := strings.TrimSpace(getAttr(n, "src"))
				var info scriptInfo
				if src != "" {
					id := "src:" + src
					if len(id) > 320 {
						h := sha1.Sum([]byte(src))
						id = "src:" + hex.EncodeToString(h[:8])
					}
					host := scriptHostFromSavedSrc(src, pageRel)
					sample := ""
					if readLocal != nil {
						if u, err := url.Parse(src); err == nil && u.Scheme == "" && u.Host == "" && u.Path != "" && !strings.HasPrefix(u.Path, "/") {
							rel := path.Clean(path.Join(path.Dir(pageRel), u.Path))
							if !strings.HasPrefix(rel, "../") && rel != ".." {
								sample = string(readLocal(rel))
							}
						}
					}
					label := path.Base(src)
					if label == "" || label == "." || label == "/" {
						label = src
					}
					if i := strings.IndexByte(label, '?'); i > 0 {
						label = label[:i]
					}
					info = scriptInfo{
						ID:      id,
						Kind:    "external",
						Src:     src,
						Host:    host,
						Label:   label,
						Flags:   analyzeScriptFlags(src, sample, host, siteHost),
						Blocked: blocked[id] || (host != "" && blocked["host:"+host]),
					}
				} else {
					trimmed := strings.TrimSpace(inlineBody)
					if trimmed == "" {
						return
					}
					h := sha1.Sum([]byte(trimmed))
					id := "inline:" + hex.EncodeToString(h[:6])
					preview := strings.TrimSpace(scNonSpaceRe.ReplaceAllString(trimmed, " "))
					if len(preview) > 72 {
						preview = preview[:72] + "…"
					}
					info = scriptInfo{
						ID:      id,
						Kind:    "inline",
						Label:   preview,
						Flags:   analyzeScriptFlags("", inlineBody, "", siteHost),
						Blocked: blocked[id],
					}
				}
				if info.Blocked {
					orig := getAttr(n, "type")
					if orig != "" {
						setAttr(n, "data-at-orig-type", orig)
					}
					setAttr(n, "type", "text/blocked-by-at")
				}
				if !seenID[info.ID] {
					seenID[info.ID] = true
					scripts = append(scripts, info)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if !allowPopups {
		pg := &html.Node{Type: html.ElementNode, Data: "script", Attr: []html.Attribute{{Key: "id", Val: "at-popup-guard"}}}
		pg.AppendChild(&html.Node{Type: html.TextNode, Data: viewerPopupGuardScript})
		if head != nil {
			head.InsertBefore(pg, head.FirstChild)
		} else if bodyEl != nil {
			bodyEl.InsertBefore(pg, bodyEl.FirstChild)
		}
	}
	if css := buildHiddenCSS(hidden); css != "" {
		st := &html.Node{Type: html.ElementNode, Data: "style", Attr: []html.Attribute{{Key: "id", Val: "at-hidden-style"}}}
		st.AppendChild(&html.Node{Type: html.TextNode, Data: css})
		if head != nil {
			head.AppendChild(st)
		} else if bodyEl != nil {
			bodyEl.AppendChild(st)
		}
	}
	sjson, _ := json.Marshal(scripts)
	// Escape </script inside JSON so inline previews cannot break out of the script element.
	sjsonStr := strings.ReplaceAll(string(sjson), "</", `<\/`)
	vjson, _ := json.Marshal(fallbackVideos)
	vjsonStr := strings.ReplaceAll(string(vjson), "</", `<\/`)
	dataSc := &html.Node{Type: html.ElementNode, Data: "script", Attr: []html.Attribute{{Key: "id", Val: "at-scripts-data"}}}
	dataSc.AppendChild(&html.Node{Type: html.TextNode, Data: "window.__AT_SCRIPTS=" + sjsonStr + ";window.__AT_VIDEOS=" + vjsonStr + ";"})
	sc := &html.Node{Type: html.ElementNode, Data: "script", Attr: []html.Attribute{{Key: "id", Val: "at-picker-script"}}}
	sc.AppendChild(&html.Node{Type: html.TextNode, Data: viewerPickerScript})
	if bodyEl != nil {
		bodyEl.AppendChild(dataSc)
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
