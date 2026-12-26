package main

// ---------- the page around a video yt-dlp saved ----------
//
// The saved page is kept as it looked, with the downloaded video where the player was. Its
// scripts are switched off, so that the site's player cannot take the video out again.
// Comments are those the page had loaded; with "all comments" they are the whole list yt-dlp
// gets. Suggested videos stay links to the website, or lead to the saved copy when that video
// was part of the same download. Where this cannot be done, the plain player page is used.

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// pageStylesJS writes into the markup the style rules a page added by script, so that a copy of
// the markup looks like the page did: style elements that are empty or were added to by rule,
// and constructed style sheets, in the page and in the shadow roots of its components.
const pageStylesJS = `(()=>{const roots=[document];for(let i=0;i<roots.length;i++)for(const e of roots[i].querySelectorAll("*"))if(e.shadowRoot)roots.push(e.shadowRoot);
for(const root of roots){
for(const s of root.querySelectorAll("style")){try{const have=s.sheet&&s.sheet.cssRules;if(!have||!have.length)continue;
let more=!s.textContent.trim();if(!more){const t=new CSSStyleSheet();t.replaceSync(s.textContent);more=have.length>t.cssRules.length}
if(more)s.textContent=[...have].map(r=>r.cssText).join("\n")}catch(e){}}
for(const o of root.querySelectorAll("style[data-at-adopted]"))o.remove();
for(const a of root.adoptedStyleSheets||[]){try{const s=document.createElement("style");s.setAttribute("data-at-adopted","1");s.textContent=[...a.cssRules].map(r=>r.cssText).join("\n");(root===document?document.head:root).appendChild(s)}catch(e){}}}})()`

// pageMarkupJS is the page as drawn, written so that reading it again gives the same page.
// A page's scripts can build what HTML cannot say (a button in a button, a link in a link, a
// block in a paragraph); written as it is, the reader closes the outer one early and the rest of
// the page moves to the wrong place, so such an element is written under another name. What
// components draw in their shadow roots is written as declarative shadow DOM, which a browser
// shows again without the page's scripts. The page itself is not changed.
const pageMarkupJS = `(()=>{const HTML="http://www.w3.org/1999/xhtml";
const VOID=/^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr|param|keygen)$/,RAW=/^(style|script|xmp|iframe|noembed|noframes|noscript)$/;
const BLOCK="address,article,aside,blockquote,center,details,dialog,dir,div,dl,fieldset,figcaption,figure,footer,header,hgroup,main,menu,nav,ol,p,search,section,summary,ul,h1,h2,h3,h4,h5,h6,pre,form,li,dd,dt,hr,table";
const text=s=>s.replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;").replace(/\u00a0/g,"&nbsp;");
const value=s=>s.replace(/&/g,"&amp;").replace(/"/g,"&quot;").replace(/\u00a0/g,"&nbsp;");
const out=[];let renamed=false;
const write=(n,open,raw)=>{
if(n.nodeType===3){out.push(raw?n.data:text(n.data));return}
if(n.nodeType===8){out.push("<!--"+n.data+"-->");return}
if(n.nodeType!==1)return;
const html=n.namespaceURI===HTML,name=n.localName;let tag=name,as="";
if(html){if((name==="button"&&open.button)||(name==="a"&&open.a))as="span";
else if((name==="form"&&open.form)||(name==="li"&&open.li)||(name==="p"&&n.querySelector(BLOCK)))as="div";
if(as){tag=as;renamed=true}}
out.push("<"+tag);
for(const a of n.attributes)if(!/[\s"'>\/=<]/.test(a.name))out.push(" "+a.name+'="'+value(a.value)+'"');
if(as)out.push(' data-at-tag="'+name+'"');
out.push(">");
if(html&&VOID.test(name))return;
const inner=Object.assign({},open);
if(!as){if(name==="button"||name==="a"||name==="form"||name==="li")inner[name]=true;if(name==="ul"||name==="ol")inner.li=false}
if(html&&(name==="pre"||name==="textarea")&&n.firstChild&&n.firstChild.nodeType===3&&n.firstChild.data[0]==="\n")out.push("\n");
if(n.shadowRoot){out.push('<template shadowrootmode="open">');for(const c of n.shadowRoot.childNodes)write(c,{},false);out.push("</template>")}
for(const c of (html&&name==="template"?n.content:n).childNodes)write(c,inner,html&&RAW.test(name));
out.push("</"+tag+">")};
write(document.documentElement,{},false);
let page=out.join("");
if(renamed)page=page.replace(/<head[^>]*>/,m=>m+'<style data-at-renamed="1">:where([data-at-tag=p]){display:block;margin:1em 0}:where([data-at-tag=button]){display:inline-block;cursor:pointer}:where([data-at-tag=li]){display:list-item}</style>');
return (document.doctype?new XMLSerializer().serializeToString(document.doctype):"")+page})()`

type videoComment struct {
	ID        string `json:"id"`
	Parent    string `json:"parent"`
	Author    string `json:"author"`
	Text      string `json:"text"`
	Likes     int64  `json:"like_count"`
	Timestamp int64  `json:"timestamp"`
}

func findNode(n *xhtml.Node, ok func(*xhtml.Node) bool) *xhtml.Node {
	if n.Type == xhtml.ElementNode && ok(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := findNode(c, ok); f != nil {
			return f
		}
	}
	return nil
}

func byID(n *xhtml.Node, id string) *xhtml.Node {
	return findNode(n, func(x *xhtml.Node) bool { return getAttr(x, "id") == id })
}

// playerNode is the element of a page that holds its video player, or nil.
func playerNode(doc *xhtml.Node, page *url.URL) *xhtml.Node {
	if isYouTube(page) {
		for _, id := range []string{"movie_player", "player-container", "ytd-player"} {
			if n := byID(doc, id); n != nil {
				return n
			}
		}
	}
	v := findNode(doc, func(x *xhtml.Node) bool {
		if x.Data != "video" {
			return false
		}
		own, _ := ownVideo(x)
		return own
	})
	if v != nil { // its player's frame goes with it: controls and overlays of the site's script
		top := v
		for p, up := v.Parent, 0; p != nil && up < 4 && p.Type == xhtml.ElementNode; p, up = p.Parent, up+1 {
			if p.Data == "body" || p.Data == "html" || p.Data == "main" || p.Data == "article" {
				break
			}
			if playerishRe.MatchString(getAttr(p, "class") + " " + getAttr(p, "id")) {
				top = p
			}
		}
		return top
	}
	if f := findNode(doc, func(x *xhtml.Node) bool {
		return x.Data == "iframe" && playerFrameRe.MatchString(getAttr(x, "src")+" "+getAttr(x, "data-src")+" "+getAttr(x, "data-at-orig"))
	}); f != nil {
		return f
	}
	boxes := []*xhtml.Node{} // empty boxes a player's script fills
	for _, id := range []string{"player-wrapper", "player-container", "video-player", "player"} {
		if n := byID(doc, id); n != nil && shownText(n) < 200 {
			boxes = append(boxes, n)
		}
	}
	if n := findNode(doc, func(x *xhtml.Node) bool { // the space a floating player is laid over
		return strings.HasSuffix(strings.ToLower(getAttr(x, "id")), "player-placeholder")
	}); n != nil && shownText(n) < 200 {
		for _, b := range boxes { // the floating player itself would lie over the video
			if b.Parent != nil && !within(n, b) {
				b.Parent.RemoveChild(b)
			}
		}
		return n
	}
	if len(boxes) > 0 {
		return boxes[0]
	}
	return nil
}

// byError finds a player's error overlay in a YouTube page.
func byError(doc *xhtml.Node) *xhtml.Node {
	return findNode(doc, func(x *xhtml.Node) bool {
		return x.Data == "yt-playability-error-supported-renderers" || getAttr(x, "id") == "error-screen"
	})
}

// within reports whether n is box or inside it.
func within(n, box *xhtml.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == box {
			return true
		}
	}
	return false
}

// shownText: how much text a page shows without its scripts.
func shownText(n *xhtml.Node) int {
	if n.Type == xhtml.TextNode {
		return len(strings.TrimSpace(n.Data))
	}
	if n.Type == xhtml.ElementNode {
		switch n.Data {
		case "script", "style", "noscript", "template", "head":
			return 0
		}
	}
	total := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		total += shownText(c)
	}
	return total
}

func (m *mirror) readSaved(lp string) []byte {
	r, err := m.dst.Open(m.base+"/"+lp, 0)
	if err != nil {
		return nil
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return nil
	}
	return b
}

// rewriteSaved writes a changed page of the copy (not counted as another saved file).
func (m *mirror) rewriteSaved(lp string, doc *xhtml.Node) bool {
	var out bytes.Buffer
	if xhtml.Render(&out, doc) != nil {
		return false
	}
	w, err := m.dst.Create(m.base+"/"+lp, 0)
	if err != nil {
		return false
	}
	_, err = w.Write(staticPage(out.Bytes()))
	return w.Close() == nil && err == nil
}

// placeInPage puts a saved video where the player was in the saved page lp.
func (m *mirror) placeInPage(lp string, page *url.URL, v savedByYtdlp) bool {
	raw := m.readSaved(lp)
	if raw == nil {
		return false
	}
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil || shownText(doc) < 200 { // an app's empty shell: it shows nothing by itself
		return false
	}
	player, atTop := playerNode(doc, page), false
	if player == nil || player.Parent == nil { // no player to be found: the video goes above the page's content
		main := findNode(doc, func(x *xhtml.Node) bool { return x.Data == "main" })
		if main == nil {
			main = findNode(doc, func(x *xhtml.Node) bool { return x.Data == "body" })
		}
		if main == nil {
			return false
		}
		player, atTop = &xhtml.Node{Type: xhtml.ElementNode, Data: "span"}, true
		main.InsertBefore(player, main.FirstChild)
	}
	box := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", Attr: []xhtml.Attribute{{Key: "data-at-video", Val: "1"}, {Key: "style", Val: "width:100%;height:100%"}}}
	video := &xhtml.Node{Type: xhtml.ElementNode, Data: "video", Attr: []xhtml.Attribute{{Key: "controls"}, {Key: "preload", Val: "metadata"},
		{Key: "src", Val: rel(lp, v.local)}, {Key: "style", Val: "display:block;width:100%;height:100%;max-height:80vh;min-height:200px;object-fit:contain;background:#000"}}}
	if v.poster != "" {
		setAttr(video, "poster", rel(lp, v.poster))
	}
	if atTop { // there is no player box to fill
		setAttr(box, "style", "width:100%;max-width:1280px;margin:0 auto")
	}
	if st := getAttr(player.Parent, "style"); !atTop && (strings.Contains(st, "padding-top") || strings.Contains(st, "padding-bottom")) {
		setAttr(box, "style", "position:absolute;inset:0;z-index:1") // a fixed-shape frame: fill it
		setAttr(player.Parent, "style", st+";position:relative")
	}
	box.AppendChild(video)
	player.Parent.InsertBefore(box, player)
	player.Parent.RemoveChild(player)
	if isYouTube(page) { // "sign in to continue" and the like lie over where the video now is
		for n := byError(doc); n != nil && n.Parent != nil; n = byError(doc) {
			n.Parent.RemoveChild(n)
		}
	}
	if len(v.info.Comments) > 0 {
		placeComments(doc, v.info.Comments)
	}
	return m.rewriteSaved(lp, doc)
}

// placeComments puts the whole comment list where the page's comments were.
func placeComments(doc *xhtml.Node, list []videoComment) {
	at := byID(doc, "comments")
	if at == nil {
		at = findNode(doc, func(x *xhtml.Node) bool { return x.Data == "body" })
		if at == nil {
			return
		}
		box := &xhtml.Node{Type: xhtml.ElementNode, Data: "div"}
		at.AppendChild(box)
		at = box
	}
	for at.FirstChild != nil {
		at.RemoveChild(at.FirstChild)
	}
	for i := 0; i < len(at.Attr); i++ {
		if at.Attr[i].Key == "hidden" {
			at.Attr = append(at.Attr[:i], at.Attr[i+1:]...)
			i--
		}
	}
	nodes, err := xhtml.ParseFragment(strings.NewReader(commentsHTML(list)), &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return
	}
	for _, n := range nodes {
		at.AppendChild(n)
	}
}

func commentsHTML(list []videoComment) string {
	replies, ids := map[string][]videoComment{}, map[string]bool{}
	for _, c := range list {
		ids[c.ID] = true
	}
	top := []videoComment{}
	for _, c := range list {
		if c.Parent != "" && c.Parent != "root" && ids[c.Parent] {
			replies[c.Parent] = append(replies[c.Parent], c)
		} else {
			top = append(top, c)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<section data-at-comments="1" style="margin:16px 0;font:14px/1.45 system-ui,sans-serif;text-align:left"><h2 style="font-size:18px">%d comments</h2>`, len(list))
	var one func(c videoComment, depth int)
	one = func(c videoComment, depth int) {
		info := []string{}
		if c.Timestamp > 0 {
			info = append(info, time.Unix(c.Timestamp, 0).Format("2 January 2006"))
		}
		if c.Likes > 0 {
			info = append(info, fmt.Sprintf("%d likes", c.Likes))
		}
		fmt.Fprintf(&b, `<div style="margin:10px 0 0 %dpx"><b>%s</b> <span style="opacity:.6">%s</span><div style="white-space:pre-wrap;word-break:break-word">%s</div></div>`,
			min(depth, 1)*32, html.EscapeString(c.Author), html.EscapeString(strings.Join(info, " · ")), html.EscapeString(c.Text))
		kids := replies[c.ID]
		delete(replies, c.ID)
		sort.SliceStable(kids, func(i, k int) bool { return kids[i].Timestamp < kids[k].Timestamp })
		for _, k := range kids {
			one(k, depth+1)
		}
	}
	for _, c := range top {
		one(c, 0)
	}
	b.WriteString("</section>")
	return b.String()
}

// sameVideoKey tells two addresses of one video apart from addresses of different ones.
func sameVideoKey(u *url.URL) string {
	if id := youtubeID(u); id != "" {
		return "youtube:" + id
	}
	return keyOf(u)
}

// linkBatch points a saved page's links to videos of the same download at their saved copies.
func (m *mirror) linkBatch(lp string, page *url.URL, saved map[string]string) {
	raw := m.readSaved(lp)
	if raw == nil {
		return
	}
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return
	}
	changed := false
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "a" {
			addr := firstNonEmpty(getAttr(n, "data-at-orig"), getAttr(n, "href"))
			if u, err := page.Parse(strings.TrimSpace(addr)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
				if to := saved[sameVideoKey(u)]; to != "" && to != lp {
					setAttr(n, "href", rel(lp, to))
					changed = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if changed {
		m.rewriteSaved(lp, doc)
	}
}
