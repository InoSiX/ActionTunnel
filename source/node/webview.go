package main

// ---------- Saved website viewer: links that were not saved (0.7.3) ----------
//
// A saved copy keeps a link to the live site for every page it did not download (outside
// the site, or beyond "Links to follow"), and a page that failed to download leaves a link
// to a file that does not exist. When the viewer serves a saved page, the click on such a
// link is stopped, so reading the copy never silently leaves it for the internet or ends on
// an error page. Nothing is drawn on the link: the page looks as it did.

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

// missingScript runs before any script of the page: a click on a link that is not in the copy
// does nothing (1.0.7: no note, no way out to the live site). Links a script adds later are
// judged when clicked; forms go nowhere, as a saved copy has no server.
const missingScript = `(function(){var m=/^\/webcopy\/[^\/]+\//.exec(location.pathname),root=m?location.origin+m[0]:"";
function leaves(a){if(a.hasAttribute("data-at-missing"))return true;var h=(a.getAttribute("href")||"").trim();if(!h||h.charAt(0)==="#")return false;
var u;try{u=new URL(h,location.href)}catch(e){return false}if(!/^https?:$/.test(u.protocol))return false;
return !!root&&(u.origin+u.pathname).indexOf(root)!==0}
function stop(e){if(window.__atPicking)return;var a=e.target&&e.target.closest&&e.target.closest("a[href],area[href]");if(a&&leaves(a)){e.preventDefault();e.stopImmediatePropagation()}}
window.addEventListener("click",stop,true);window.addEventListener("auxclick",stop,true);
window.addEventListener("submit",function(e){e.preventDefault()},true)})();`

// markMissingLinks marks the links of one saved page (at pageRel inside the copy) whose
// target is not in the copy. has reports whether a file inside the copy exists.
func markMissingLinks(body []byte, pageRel string, has func(rel string) bool) []byte {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return body
	}
	dir := path.Dir(pageRel)
	marked := 0
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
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
var html5On=false,genItems=[],genStandalone=null,genStyleEl=null,osdEl=null,osdTimer=0,lastVidCount=-1;
var vids=Array.isArray(window.__AT_VIDEOS)?window.__AT_VIDEOS:[];
var meta=window.__AT_META||{},origOf=meta.orig||{};
function absURL(s){try{return new URL(s,location.href).href}catch(e){return ""}}
var prevSet={};(meta.previews||[]).forEach(function(s){prevSet[absURL(s)]=1});
var PLAYERS=".video-js,.plyr,.jwplayer,.jw-wrapper,.fluid_video_wrapper,.flowplayer,.mejs__container,.fp-player,.artplayer-app,.dplayer,.xgplayer,.shaka-video-container,[data-plyr-provider]";
// a video inside a link is a thumbnail's preview of another page: never touched
function isThumb(v){return !!(v.closest&&v.closest("a[href]"))}
function srcOf(v){var a=(v.getAttribute("src")||"").trim();if(!a){var s=v.querySelector("source[src]");if(s)a=s.getAttribute("src")||""}return a}
function ownVideos(){return pageVideos().filter(function(v){return !isThumb(v)})}
function mainVideo(){
 var l=ownVideos(),best=null,bs=-1;
 for(var i=0;i<l.length;i++){
  var v=l[i];if(v.dataset.atMain)return v;
  var r=v.getBoundingClientRect(),s=Math.min(r.width*r.height,4e6)/4e6;
  if(v.closest(PLAYERS+",[id*=player i],[class*=player i]"))s+=2;
  if(v.loop&&v.muted&&!v.controls)s-=1;
  if(s>bs){bs=s;best=v}
 }
 return best
}
// which saved video belongs in a page's own <video>: the page's own to its player; the others
// only when they pair up one to one. Never one video in several places.
function videoFor(v){
 if(!vids.length||isThumb(v))return "";
 var m=mainVideo();if(v===m)return vids[0];
 var used={};used[absURL(vids[0])]=1;
 var open=[];ownVideos().forEach(function(x){if(x===m)return;var s=srcOf(x);if(s&&isLocalURL(s)&&!x.dataset.atBound)used[absURL(s)]=1;else open.push(x)});
 var left=vids.filter(function(s){return !used[absURL(s)]});
 return left.length===open.length?(left[open.indexOf(v)]||""):""
}
// copies made before 1.0.3 have the mix-up in their pages: a preview in the player and the
// page's own video in the thumbnails
function repair(){
 if(!vids.length)return;
 var top=absURL(vids[0]);
 pageVideos().forEach(function(v){
  if(!isThumb(v)||v.dataset.atFixed)return;
  var s=(v.getAttribute("src")||"").trim();
  if(s&&absURL(s)===top){v.dataset.atFixed="1";v.removeAttribute("src");v.controls=false;try{v.load()}catch(e){}}
  else if(v.dataset.src)prevSet[absURL(v.dataset.src)]=1
 });
 var m=mainVideo();if(!m||m.dataset.atFixed)return;
 var ms=srcOf(m);
 if(ms&&absURL(ms)!==top&&prevSet[absURL(ms)]){
  m.dataset.atFixed="1";m.dataset.atBound="1";while(m.firstChild)m.removeChild(m.firstChild);
  m.removeAttribute("data-at-src");m.src=vids[0];m.preload="metadata";m.controls=true;try{m.load()}catch(e){}
 }
}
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
function ensureGenStyle(){
 if(genStyleEl)return genStyleEl;
 genStyleEl=document.createElement("style");genStyleEl.id="at-generic-video-style";
 genStyleEl.textContent=".at-gen-standalone{margin:12px auto!important;max-width:1100px!important;width:calc(100% - 24px)!important;box-shadow:0 8px 30px rgba(0,0,0,.45)}.at-gen-osd{position:fixed;left:50%;top:14%;transform:translateX(-50%);z-index:2147483647;background:rgba(0,0,0,.8);color:#fff;padding:8px 14px;border-radius:8px;font:600 15px/1.2 system-ui,sans-serif;pointer-events:none;box-shadow:0 4px 16px rgba(0,0,0,.4);transition:opacity .18s}.at-gen-hidden{display:none!important}";
 (document.head||document.documentElement).appendChild(genStyleEl);
 return genStyleEl
}
function isLocalURL(s){
 s=(s||"").trim();if(!s)return false;
 if(/^blob:|^data:/i.test(s))return false;
 if(!/^https?:/i.test(s))return !/^\/\//.test(s);
 try{var u=new URL(s,location.href);return u.origin===location.origin&&/^\/webcopy\//.test(u.pathname)}catch(e){return false}
}
function hasLocalSource(v){
 var attr=(v.getAttribute("src")||"").trim();
 if(isLocalURL(attr))return true;
 var srcs=v.querySelectorAll("source");
 for(var i=0;i<srcs.length;i++){if(isLocalURL(srcs[i].getAttribute("src")||""))return true}
 if(isLocalURL(v.currentSrc))return true;
 return false
}
function bestVideoURL(v){
 var attr=(v.getAttribute("src")||"").trim();
 if(isLocalURL(attr))return attr;
 var srcs=v.querySelectorAll("source");
 for(var i=0;i<srcs.length;i++){var ss=(srcs[i].getAttribute("src")||"").trim();if(isLocalURL(ss))return ss}
 if(isLocalURL(v.currentSrc))return v.currentSrc;
 return videoFor(v)
}
function isGenericVideo(v){return !!(v&&v.dataset&&v.dataset.atGeneric==="1")}
function pageVideos(){
 var out=[],els=document.querySelectorAll("video");
 for(var i=0;i<els.length;i++){if(!isGenericVideo(els[i]))out.push(els[i])}
 return out
}
function reportVideoState(){
 var cnt=Math.max(pageVideos().length,vids.length);
 if(cnt!==lastVidCount){lastVidCount=cnt;try{parent.postMessage({at:"videoState",count:cnt,html5:html5On},"*")}catch(e){}}
}
function needsFallback(v,allowBlob){
 if(!v||isGenericVideo(v))return false;
 if(v.readyState>=1&&!v.error)return false;
 if(v.error||v.networkState===3)return true;
 var attr=(v.getAttribute("src")||"").trim();
 var hasSrcTag=v.querySelectorAll("source").length>0;
 if(!attr&&!hasSrcTag)return true;
 if(hasLocalSource(v))return false;
 if(/^blob:/i.test(attr)||/^blob:/i.test(v.currentSrc||""))return !!allowBlob;
 return true
}
function attachOne(v,allowBlob){
 if(!v||isGenericVideo(v)||!vids.length||isThumb(v))return;
 if(!v.dataset.atErrHook){
  v.dataset.atErrHook="1";
  v.addEventListener("error",function(){
   if(v.dataset.atBound||isGenericVideo(v))return;
   var next=videoFor(v);if(!next)return;
   v.dataset.atBound="1";
   while(v.firstChild)v.removeChild(v.firstChild);
   v.src=next;v.preload="metadata";
   try{v.load()}catch(e){}
  },true);
 }
 if(v.dataset.atBound)return;
 if(needsFallback(v,allowBlob)){
  var url=videoFor(v);if(!url)return;
  v.dataset.atBound="1";
  while(v.firstChild)v.removeChild(v.firstChild);
  v.src=url;v.preload="metadata";
  if(!v.controls)v.controls=true;
  try{v.load()}catch(e){}
 }
}
// a preview with no picture of its own shows its first frame, so the thumbnail is not blank
var still=document.documentElement.hasAttribute("data-at-static");
function previews(){
 pageVideos().forEach(function(v){
  if(!isThumb(v)||v.dataset.atPrev)return;
  var d=(v.getAttribute("data-src")||"").trim();if(!isLocalURL(d))d="";
  var s=srcOf(v),u=s&&isLocalURL(s)?s:d;if(!u)return;
  v.dataset.atPrev="1";
  if(!v.getAttribute("poster")){v.muted=true;v.preload="metadata";if(u.indexOf("#")<0)u+="#t=0.5";v.src=u;try{v.load()}catch(e){}}
  else if(still&&!s)v.src=u;
  if(still){var a=v.closest("a[href]");a.addEventListener("mouseenter",function(){v.muted=true;var p=v.play();if(p&&p.catch)p.catch(function(){})});a.addEventListener("mouseleave",function(){v.pause()})}
 })
}
function attachAll(allowBlob){
 repair();previews();
 var els=ownVideos();
 for(var i=0;i<els.length;i++)attachOne(els[i],allowBlob);
 reportVideoState()
}
function fmtTime(sec){
 sec=Math.max(0,Math.floor(sec||0));
 var h=Math.floor(sec/3600),m=Math.floor((sec%3600)/60),s=sec%60;
 return (h>0?h+":"+(m<10?"0":""):"")+m+":"+(s<10?"0":"")+s
}
function showOSD(msg){
 ensureGenStyle();
 if(!osdEl){osdEl=document.createElement("div");osdEl.className="at-gen-osd";document.body.appendChild(osdEl)}
 osdEl.textContent=msg;osdEl.style.opacity="1";
 clearTimeout(osdTimer);
 osdTimer=setTimeout(function(){if(osdEl)osdEl.style.opacity="0"},900)
}
function activeGenericVideo(){
 if(!genItems.length)return null;
 for(var i=0;i<genItems.length;i++){if(genItems[i].vid&&!genItems[i].vid.paused)return genItems[i].vid}
 var ae=document.activeElement;
 for(var j=0;j<genItems.length;j++){if(genItems[j].wrap&&(genItems[j].wrap===ae||genItems[j].wrap.contains(ae)))return genItems[j].vid}
 return genItems[0].vid
}
function handleVideoKey(key){
 if(!html5On)return false;
 var v=activeGenericVideo();if(!v)return false;
 if(key==="ArrowRight"){
  var nxt=(isFinite(v.duration)&&v.duration>0)?Math.min(v.duration,v.currentTime+10):v.currentTime+10;
  v.currentTime=nxt;showOSD("+10s · "+fmtTime(v.currentTime));return true
 }
 if(key==="ArrowLeft"){
  v.currentTime=Math.max(0,v.currentTime-10);showOSD("-10s · "+fmtTime(v.currentTime));return true
 }
 if(key==="ArrowUp"){
  if(v.muted)v.muted=false;
  v.volume=Math.min(1,Math.round((v.volume+0.05)*100)/100);
  showOSD("Volume "+Math.round(v.volume*100)+"%");return true
 }
 if(key==="ArrowDown"){
  v.volume=Math.max(0,Math.round((v.volume-0.05)*100)/100);
  if(v.volume===0)v.muted=true;
  showOSD("Volume "+Math.round(v.volume*100)+"%");return true
 }
 if(key===" "||key==="k"||key==="K"){
  if(v.paused){v.play().catch(function(){})}else{v.pause()}
  return true
 }
 return false
}
function findPlayerWrapper(v){
 var known=v.closest&&v.closest(PLAYERS);
 if(known&&known!==document.body&&known!==document.documentElement)return known;
 var vr=v.getBoundingClientRect();
 var curEl=v.parentElement;
 var best=v;
 var steps=0;
 while(curEl&&curEl!==document.body&&curEl!==document.documentElement&&steps<4){
  steps++;
  var tag=curEl.tagName.toLowerCase();
  if(tag==="main"||tag==="article"||tag==="header"||tag==="footer"||tag==="section")break;
  var cls=(curEl.className&&typeof curEl.className==="string"?curEl.className:"")+" "+(curEl.id||"");
  if(/(?:^|[\s_-])(?:video|player|vplayer|vid|media)(?:$|[\s_-]|-?(?:wrap|wrapper|box|container|holder|inner|outer|stage|frame|embed))/i.test(cls)){
   var r=curEl.getBoundingClientRect();
   if(vr.height>0&&r.height>Math.max(vr.height*2.4,600))break;
   best=curEl;
  }
  curEl=curEl.parentElement
 }
 return best
}
var GEN_CSS="video{width:100%;height:auto;max-height:80vh;min-height:160px;display:block;background:#000}.at-gen-bar{display:flex;align-items:center;gap:8px;padding:6px 10px;background:#111;border-top:1px solid rgba(255,255,255,.12);font-size:12px}.at-gen-bar select{background:#222;color:#fff;border:1px solid rgba(255,255,255,.22);border-radius:4px;padding:3px 6px;max-width:100%;font-size:12px}";
var HOST_CSS="display:block!important;visibility:visible!important;opacity:1!important;position:relative!important;z-index:0!important;width:100%;max-width:100%;height:auto!important;min-width:240px;background:#000;border-radius:6px;overflow:hidden;margin:0 auto;box-sizing:border-box;pointer-events:auto!important;transform:none!important;filter:none!important;font:13px/1.3 system-ui,sans-serif;color:#fff;text-align:left;outline:none";
function deepTarget(e){var p=e.composedPath&&e.composedPath();return p&&p.length?p[0]:e.target}
function makeGenericWrap(src,poster,idx,origV){
 ensureGenStyle();
 var wrap=document.createElement("div");wrap.className="at-gen-player";wrap.tabIndex=0;wrap.dataset.atGenericWrap="1";
 wrap.style.cssText=HOST_CSS;
 var root=wrap.attachShadow({mode:"open"});
 var css=document.createElement("style");css.textContent=GEN_CSS;root.appendChild(css);
 // clicks stay here: a page's own "click anywhere" script does not get them
 ["click","mousedown","mouseup","pointerdown","pointerup","dblclick","touchstart","touchend"].forEach(function(n){wrap.addEventListener(n,function(e){if(!on)e.stopPropagation()})});
 var gv=document.createElement("video");
 gv.controls=true;gv.playsInline=true;gv.preload="metadata";gv.dataset.atGeneric="1";
 if(poster)gv.poster=poster;
 if(src)gv.src=src;
 if(origV){
  if(typeof origV.volume==="number")gv.volume=origV.volume;
  gv.muted=!!origV.muted;
  var ct=origV.currentTime||0;
  var wasPlaying=!origV.paused&&!origV.ended;
  if(ct>0||wasPlaying){
   gv.addEventListener("loadedmetadata",function(){
    if(ct>0&&(!isFinite(gv.duration)||ct<gv.duration))try{gv.currentTime=ct}catch(e){}
    if(wasPlaying)gv.play().catch(function(){});
   },{once:true});
  }
 }
 root.appendChild(gv);
 if(origV)origV.addEventListener("play",function(){if(html5On)origV.pause()});
 if(vids.length>1){
  var bar=document.createElement("div");bar.className="at-gen-bar";
  var lbl=document.createElement("span");lbl.textContent="Saved video:";
  var sel=document.createElement("select");sel.setAttribute("aria-label","Choose saved video");
  for(var i=0;i<vids.length;i++){
   var opt=document.createElement("option");opt.value=vids[i];
   var nm=vids[i].split("/").pop()||("Video "+(i+1));
   try{nm=decodeURIComponent(nm)}catch(e){}
   opt.textContent=(i+1)+". "+nm;
   if(vids[i]===src||i===idx&&!src)opt.selected=true;
   sel.appendChild(opt);
  }
  sel.addEventListener("change",function(){
   gv.src=sel.value;gv.load();gv.play().catch(function(){});
  });
  var hint=document.createElement("span");hint.style.cssText="margin-left:auto;opacity:.7;font-size:11px";hint.textContent="←/→ ±10s · ↑/↓ vol";
  bar.appendChild(lbl);bar.appendChild(sel);bar.appendChild(hint);
  root.appendChild(bar);
 }
 return {wrap:wrap,vid:gv}
}
// a page's player box often has a fixed height and cuts off what sticks out (a portrait video's
// controls would be below it): our player then takes exactly that room, the video inside it
function fitPlayer(g,h){
 var w=g.wrap,p=w.parentElement;
 if(!p||h<120||getComputedStyle(p).overflowY==="visible")return;
 if(Math.abs(p.clientHeight-h)<=8||p.clientHeight<8){
  if(getComputedStyle(p).position==="static")p.style.position="relative";
  w.style.setProperty("position","absolute","important");w.style.left="0";w.style.top="0";w.style.setProperty("height","100%","important");
 }else w.style.setProperty("height",h+"px","important");
 w.style.setProperty("display","flex","important");w.style.flexDirection="column";w.style.minHeight="0";
 g.vid.style.cssText="flex:1;min-height:0;height:100%;max-height:100%;object-fit:contain";
}
// a saved video put where the site's player was can end up below the room the page keeps for it
// (a frame shaped by padding, filled by a player laid over it): it is laid over that room, so
// nothing under it moves. Done here, so copies already saved are put right too.
function seatVideo(){
 var b=document.querySelector("div[data-at-video]");if(!b||b.dataset.atSeated||!b.offsetHeight)return;
 for(var p=b.parentElement,i=0;p&&p!==document.body&&i<5;p=p.parentElement,i++){
  var s=getComputedStyle(p),pad=Math.max(parseFloat(s.paddingTop)||0,parseFloat(s.paddingBottom)||0);
  if(!p.clientWidth||pad<p.clientWidth*.3)continue;
  b.dataset.atSeated="1";
  if(p.clientHeight>=pad+b.offsetHeight-2){ // below the room: laid over it
   if(s.position==="static")p.style.position="relative";
   b.style.cssText="position:absolute;left:0;top:0;width:100%;height:100%;z-index:1"
  }
  var v=b.querySelector("video");if(v){v.style.maxHeight="none";v.style.minHeight="0"} // the room sets the size
  return
 }
}
// a saved copy whose scripts are off has a player that cannot work: its bar stays hidden and its
// buttons do nothing. The browser's own controls take over and the dead pieces are put away
var DEAD=".vjs-control-bar,.vjs-poster,.vjs-big-play-button,.vjs-loading-spinner,.vjs-modal-dialog,.vjs-text-track-display,.plyr__controls,.plyr__poster,.plyr__control--overlaid,.jw-controls,.jw-preview,.fluid_controls_container,.fluid_initial_play,.fp-ui,.fp-controls,.mejs__controls,.mejs__overlay";
function nativeControls(){
 if(!still)return;
 ownVideos().forEach(function(v){
  if(v.dataset.atNative||!hasLocalSource(v))return;
  v.dataset.atNative="1";v.controls=true;
  v.style.setProperty("visibility","visible","important");v.style.setProperty("opacity","1","important");v.style.setProperty("pointer-events","auto","important");v.style.objectFit="contain";
  var box=v.closest(PLAYERS);if(!box||box===v)return;
  box.querySelectorAll(DEAD).forEach(function(e){e.style.setProperty("display","none","important")});
 })
}
function playerSpot(){
 var l=document.querySelectorAll("#player,#video,#video-player,.player-container,.video-player,.video-container,[id*=player i],[class*=player i]");
 for(var i=0;i<l.length;i++){var e=l[i];if(/^(DIV|SECTION|FIGURE|ARTICLE)$/.test(e.tagName)&&!e.closest("a[href]")&&e.getBoundingClientRect().width>=280)return e}
 return null
}
function enableHTML5(){
 html5On=true;
 if(genItems.length)return;
 ensureGenStyle();
 repair();previews();
 // the page's own videos only, each with a video of its own: thumbnails stay as they are
 var els=ownVideos().filter(function(v){return !!bestVideoURL(v)});
 if(els.length){
  for(var i=0;i<els.length;i++){
   var v=els[i];
   var target=findPlayerWrapper(v);
   if(!target||!target.parentNode||target.classList.contains("at-gen-hidden"))continue;
   var src=bestVideoURL(v);
   if(!src)continue;
   var wasPlaying=!v.paused;
   try{v.pause()}catch(e){}
   var g=makeGenericWrap(src,v.getAttribute("poster")||"",i,v);
   var boxH=target.getBoundingClientRect().height;
   target.parentNode.insertBefore(g.wrap,target);
   target.classList.add("at-gen-hidden");
   fitPlayer(g,boxH);
   genItems.push({orig:target,origV:v,wrap:g.wrap,vid:g.vid,wasPlaying:wasPlaying});
  }
 }else if(vids.length&&document.body){
  var g2=makeGenericWrap(vids[0],"",0,null);
  genStandalone=g2.wrap;
  // the place the page keeps for its player, when it can be told; else the top
  var spot=playerSpot();
  if(spot)spot.insertBefore(g2.wrap,spot.firstChild);
  else{g2.wrap.classList.add("at-gen-standalone");document.body.insertBefore(g2.wrap,document.body.firstChild)}
  genItems.push({orig:null,origV:null,wrap:g2.wrap,vid:g2.vid,wasPlaying:false});
 }
 try{parent.postMessage({at:"videoState",count:Math.max(pageVideos().length,vids.length),html5:true},"*")}catch(e){}
}
function disableHTML5(){
 html5On=false;
 for(var i=0;i<genItems.length;i++){
  var it=genItems[i];
  var ct=it.vid?it.vid.currentTime:0;
  var vol=it.vid?it.vid.volume:1;
  var mut=it.vid?it.vid.muted:false;
  var playing=it.vid&&!it.vid.paused&&!it.vid.ended;
  try{if(it.vid)it.vid.pause()}catch(e){}
  if(it.wrap&&it.wrap.parentNode)it.wrap.parentNode.removeChild(it.wrap);
  if(it.orig){
   it.orig.classList.remove("at-gen-hidden");
   if(it.origV){
    it.origV.volume=vol;it.origV.muted=mut;
    if(ct>0)try{it.origV.currentTime=ct}catch(e){}
    if(playing)it.origV.play().catch(function(){});
   }
  }
 }
 genItems=[];genStandalone=null;
 try{parent.postMessage({at:"videoState",count:Math.max(pageVideos().length,vids.length),html5:false},"*")}catch(e){}
}
function setPick(v){
 on=!!v;window.__atPicking=on;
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
function key(e){
 if(on&&e.key==="Escape"){setPick(false);try{parent.postMessage({at:"pickEnd"},"*")}catch(err){}return}
 if(html5On&&!on){
  var tg=deepTarget(e);
  if(tg&&(tg.tagName==="INPUT"||tg.tagName==="TEXTAREA"||tg.tagName==="SELECT"||tg.isContentEditable))return;
  if(handleVideoKey(e.key)){e.preventDefault();e.stopPropagation()}
 }
}
// ---- original addresses (1.0.3): Copy link in the browser's or the app's own right-click menu
// takes the address from the link, so while that menu opens the link has its original one.
function origURL(u){
 var a=absURL(u);if(!a)return "";
 var x;try{x=new URL(a)}catch(e){return ""}
 var m=/^\/webcopy\/[^\/]+\/([^\/]+)(\/.*)?$/.exec(x.pathname);
 if(!m)return /^https?:$/.test(x.protocol)&&x.origin!==location.origin?a:"";
 for(var k in origOf){if(absURL(k)===x.origin+x.pathname)return origOf[k]+x.hash}
 var sch="https:";try{sch=new URL(pageURL()).protocol}catch(e){}
 return sch+"//"+m[1].replace(/_(\d+)$/,":$1")+(m[2]||"/").replace(/\/index\.html$/,"/").replace(/_[0-9a-f]{8}(\.\w+)?$/,"$1")+x.hash
}
var savedPage=document.documentElement.getAttribute("data-at-page")||meta.page||"";
function pageURL(){
 if(savedPage)return savedPage+location.hash;
 savedPage=" ";var u=origURL(location.href);savedPage="";return u
}
function mediaURL(e){
 var s=e.getAttribute("src")||"",d=e.getAttribute("data-at-src");if(d)return d;
 if(!s){var q=e.querySelector&&e.querySelector("source");if(q)return q.getAttribute("data-at-src")||origURL(q.getAttribute("src")||"")}
 return origURL(s||e.currentSrc||"")
}
function copyOut(t){
 var a=document.createElement("textarea");a.value=t;a.style.cssText="position:fixed;opacity:0";document.body.appendChild(a);a.select();
 var ok=false;try{ok=document.execCommand("copy")}catch(e){}a.remove();showOSD(ok?"Address copied":"Could not copy")
}
var ctxBox=null;function ctxClose(){if(ctxBox){ctxBox.remove();ctxBox=null}}
function ctxMenu(e,items){
 ctxClose();ctxBox=document.createElement("div");ctxBox.id="at-ctx";
 ctxBox.style.cssText="position:fixed;z-index:2147483647;min-width:210px;padding:5px;background:#1b1d22;color:#eee;border:1px solid #444;border-radius:8px;box-shadow:0 8px 26px rgba(0,0,0,.5);font:13px/1.3 system-ui,sans-serif";
 items.forEach(function(it){
  var b=document.createElement(it[1]?"button":"div");b.textContent=it[0];
  b.style.cssText="display:block;width:100%;box-sizing:border-box;text-align:left;padding:7px 10px;border:0;border-radius:5px;background:none;color:inherit;font:inherit;"+(it[1]?"cursor:pointer":"opacity:.6;font-size:11px");
  if(it[1]){b.type="button";b.onmouseenter=function(){b.style.background="#343842"};b.onmouseleave=function(){b.style.background="none"};b.onclick=function(ev){ev.preventDefault();ev.stopPropagation();ctxClose();it[1]()}}
  ctxBox.appendChild(b)});
 document.documentElement.appendChild(ctxBox);
 var r=ctxBox.getBoundingClientRect();
 ctxBox.style.left=Math.max(4,Math.min(e.clientX,innerWidth-r.width-4))+"px";ctxBox.style.top=Math.max(4,Math.min(e.clientY,innerHeight-r.height-4))+"px"
}
document.addEventListener("pointerdown",function(e){if(ctxBox&&!ctxBox.contains(e.target))ctxClose()},true);
window.addEventListener("scroll",ctxClose,true);window.addEventListener("blur",ctxClose);
document.addEventListener("contextmenu",function(e){
 if(on)return;
 var t=deepTarget(e);if(!t||!t.closest||t.closest("#at-ctx"))return;
 var a=t.closest("a[href],area[href]"),img=t.closest("img"),v=t.closest("video"),link="";
 if(a){link=a.getAttribute("data-at-orig")||origURL(a.href)}
 // the Windows app puts these behind its own menu items
 try{parent.postMessage({at:"ctx",link:link,src:img?mediaURL(img):"",page:pageURL()},"*")}catch(err){}
 if(a&&link&&a.tagName){
  var old=a.getAttribute("href");if(link===old)return;
  a.setAttribute("href",link);
  setTimeout(function(){if(a.getAttribute("href")===link)a.setAttribute("href",old)},400);
  return
 }
 if(v&&!e.shiftKey){
  e.preventDefault();e.stopPropagation();
  var pu=pageURL(),vu=mediaURL(v),its=[];
  if(pu)its.push(["Copy page address",function(){copyOut(pu)}]);
  if(vu)its.push(["Copy video address",function(){copyOut(vu)}]);
  its.push([v.loop?"Stop repeating":"Repeat",function(){v.loop=!v.loop}]);
  its.push(["Shift + right-click: the browser's menu",null]);
  ctxMenu(e,its)
 }
},true);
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
 else if(d.at==="videoPlayer"){
  if(d.mode==="html5"){enableHTML5()}else{disableHTML5()}
 }
 else if(d.at==="getPage"){
  try{parent.postMessage({at:"page",url:pageURL()},"*")}catch(err){}
 }
 else if(d.at==="videoKey"){
  handleVideoKey(d.key)
 }
});
try{parent.postMessage({at:"ready",path:location.pathname,scripts:window.__AT_SCRIPTS||[],videos:Math.max(pageVideos().length,vids.length)},"*")}catch(err){}
// Reattach captured local videos when a saved page's JS player fails to load or leaves <video> detached.
seatVideo();window.addEventListener("load",seatVideo);
setTimeout(function(){attachAll(false);nativeControls()},400);
setTimeout(function(){attachAll(true);nativeControls()},1800);
if(window.MutationObserver&&document.documentElement){
 var mt=0;
 new MutationObserver(function(){
  if(mt)return;
  mt=setTimeout(function(){
   mt=0;
   if(html5On){
    var pv=ownVideos().filter(function(v){return !!bestVideoURL(v)});
    var needNew=false;
    for(var i=0;i<pv.length;i++){
     var found=false;for(var j=0;j<genItems.length;j++){if(genItems[j].origV===pv[i]){found=true;break}}
     if(!found){needNew=true;break}
    }
    if(needNew&&pv.length){disableHTML5();enableHTML5()}
   }else{
    attachAll(false);nativeControls();
   }
  },300);
 }).observe(document.documentElement,{childList:true,subtree:true});
}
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

func hasAttr(n *html.Node, key string) bool {
	for _, at := range n.Attr {
		if strings.EqualFold(at.Key, key) {
			return true
		}
	}
	return false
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

// localPathCandidates returns possible saved file paths (matching mirror.localPath) for a URL
// so Videos.html entries can be matched to the served page path on multi-page backups.
func localPathCandidates(rawURL string) []string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil
	}
	host := u.Hostname()
	if u.Port() != "" {
		host += "_" + u.Port()
	}
	host = unsafeName.ReplaceAllString(host, "_")
	build := func(addIndex bool) string {
		p := u.EscapedPath()
		if dp, err := url.PathUnescape(p); err == nil {
			p = dp
		}
		if p == "" || strings.HasSuffix(p, "/") {
			p += "index.html"
		}
		ext := path.Ext(p)
		if addIndex && ext == "" {
			p += "/index.html"
			ext = ".html"
		}
		if u.RawQuery != "" {
			h := sha1.Sum([]byte(u.RawQuery))
			q := hex.EncodeToString(h[:])[:8]
			p = strings.TrimSuffix(p, ext) + "_" + q + ext
		}
		parts := []string{host}
		for _, s := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
			if s == "" || s == "." || s == ".." {
				continue
			}
			s = unsafeName.ReplaceAllString(s, "_")
			if len(s) > 120 {
				h := sha1.Sum([]byte(s))
				s = s[:100] + "_" + hex.EncodeToString(h[:])[:8] + path.Ext(s)
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, "/")
	}
	a := build(true)
	b := build(false)
	if a == b {
		return []string{a}
	}
	return []string{a, b}
}

// savedVideosForPage reads Videos.html from a saved copy and returns relative paths from
// pageRel to any captured playable video files (preferring entries whose source page matches
// pageRel or pageURL when multiple pages have videos).
func savedVideosForPage(videosHTML []byte, pageRel, pageURL string) []string {
	out := []string{}
	for _, e := range savedVideoEntries(videosHTML, pageRel, pageURL) {
		out = append(out, rel(pageRel, e.src))
	}
	return out
}

// savedVideo: a video listed on Videos.html.
type savedVideo struct {
	src  string // inside the copy
	url  string // its original address
	page string
	main bool // what its page's own player played (since 1.0.3)
}

// savedVideos: what the viewer's script gets to know about a page's videos.
type savedVideos struct {
	Videos   []string          `json:"-"`        // the page's own first; no previews
	Previews []string          `json:"previews"` // previews of other pages (thumbnails)
	Orig     map[string]string `json:"orig"`     // saved file -> its original address
	Page     string            `json:"page,omitempty"`
}

// rankVideos puts the page's own video first and tells previews apart. A copy made before
// 1.0.3 has no mark, so there the size tells: the page's own video is the largest, and what
// is named like a preview, or tiny next to it, is one.
func rankVideos(in []savedVideo, size func(rel string) int64, pageRel string) savedVideos {
	out := savedVideos{Orig: map[string]string{}}
	best, marked := -1, false
	sizes := make([]int64, len(in))
	for i, e := range in {
		if i < 60 {
			sizes[i] = size(e.src)
		}
		if e.main && !marked {
			best, marked = i, true
		} else if !marked && (best < 0 || sizes[i] > sizes[best]) {
			best = i
		}
	}
	rest := []string{}
	for i, e := range in {
		r := rel(pageRel, e.src)
		if e.url != "" {
			out.Orig[r] = e.url
		}
		switch {
		case i == best:
			out.Videos = append(out.Videos, r)
		case previewRe.MatchString(e.src), sizes[i] > 0 && sizes[i] < 30<<20 && sizes[i]*20 < sizes[best]:
			out.Previews = append(out.Previews, r)
		default:
			rest = append(rest, r)
		}
	}
	out.Videos = append(out.Videos, rest...)
	return out
}

func savedVideoEntries(videosHTML []byte, pageRel, pageURL string) []savedVideo {
	doc, err := html.Parse(bytes.NewReader(videosHTML))
	if err != nil {
		return nil
	}
	var all []savedVideo
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "li" {
			var src, pg, addr string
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
						if x.LastChild != nil && x.LastChild.Type == html.TextNode {
							if _, v, ok := strings.Cut(x.LastChild.Data, "Address: "); ok {
								addr = strings.TrimSpace(v)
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
				all = append(all, savedVideo{src: src, page: pg, url: addr, main: getAttr(n, "data-main") != ""})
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
	wantRel := strings.ToLower(strings.TrimPrefix(path.Clean(pageRel), "./"))
	wantPage := normURL(pageURL)
	var matched []savedVideo
	for _, e := range all {
		if wantRel != "" {
			hit := false
			for _, cand := range localPathCandidates(e.page) {
				if strings.ToLower(cand) == wantRel {
					hit = true
					break
				}
			}
			if hit {
				matched = append(matched, e)
				continue
			}
		}
		if wantPage != "" && normURL(e.page) == wantPage {
			matched = append(matched, e)
		}
	}
	pick := matched
	if len(pick) == 0 && len(all) <= 3 && pageURL != "" {
		// Small backup, its first page: fall back to the captured video(s) directly. Another page
		// does not get them: they are not its own.
		pick = all
	}
	out := make([]savedVideo, 0, len(pick))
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
		e.src = dec
		out = append(out, e)
	}
	return out
}

// enhanceSavedHTML applies missing-link markers, persisted hidden-element CSS rules, and the
// dormant element-picker bridge script (controlled via postMessage from the viewer shell).
func enhanceSavedHTML(body []byte, pageRel string, has func(rel string) bool, hidden []string) []byte {
	return enhanceSavedHTMLFull(body, pageRel, "", has, nil, hidden, nil, true, savedVideos{})
}

// enhanceSavedHTMLFull adds script inventory, heuristic popup/obfuscation flags, non-destructive
// script blocking (rewriting blocked <script> tags to type="text/blocked-by-at"), a
// top-of-<head> popup guard when popups are disabled, and local video reattachment.
func enhanceSavedHTMLFull(body []byte, pageRel, siteHost string, has func(rel string) bool, readLocal func(rel string) []byte, hidden, blockedScripts []string, allowPopups bool, fallback savedVideos) []byte {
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
			if hasAttr(n, "crossorigin") {
				setAttr(n, "crossorigin", "anonymous")
			}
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
	// first in the head, so it hears a click before any script of the page does
	guard := &html.Node{Type: html.ElementNode, Data: "script", Attr: []html.Attribute{{Key: "id", Val: "at-missing-script"}}}
	guard.AppendChild(&html.Node{Type: html.TextNode, Data: missingScript})
	if head != nil {
		head.InsertBefore(guard, head.FirstChild)
	}
	sjson, _ := json.Marshal(scripts)
	// Escape </script inside JSON so inline previews cannot break out of the script element.
	sjsonStr := strings.ReplaceAll(string(sjson), "</", `<\/`)
	vjson, _ := json.Marshal(fallback.Videos)
	vjsonStr := strings.ReplaceAll(string(vjson), "</", `<\/`)
	mjson, _ := json.Marshal(fallback) // Marshal writes < as an escape, so </script cannot appear
	dataSc := &html.Node{Type: html.ElementNode, Data: "script", Attr: []html.Attribute{{Key: "id", Val: "at-scripts-data"}}}
	dataSc.AppendChild(&html.Node{Type: html.TextNode, Data: "window.__AT_SCRIPTS=" + sjsonStr + ";window.__AT_VIDEOS=" + vjsonStr + ";window.__AT_META=" + string(mjson) + ";"})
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
