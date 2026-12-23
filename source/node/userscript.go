package main

// ---------- Userscripts in website backups (1.0.7) ----------
//
// Tampermonkey-style scripts a person adds: they run by themselves on the pages their @match
// and @include lines name, in the browser that downloads a website backup (before the page is
// saved, so what they change is what gets saved) and, when asked, when a saved copy is read.
// They are cluster records signed by someone who may write scripts.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	userScriptKind       = "userscript"
	userScriptMax        = 256 << 10
	userScriptRequireMax = 512 << 10
	userScriptsMax       = 20
)

// UserScriptRec is one added script. Requires is the text of its @require files, fetched
// when it was saved.
type UserScriptRec struct {
	Code     string `json:"code"`
	Requires string `json:"requires,omitempty"`
	Off      bool   `json:"off,omitempty"`
	Viewer   bool   `json:"viewer,omitempty"` // also when a saved copy is read
	Added    int64  `json:"added"`
}

// userScriptMeta is what the header of a script says.
type userScriptMeta struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Match    []string `json:"match"`
	Include  []string `json:"include"`
	Exclude  []string `json:"exclude"`
	ExMatch  []string `json:"excludeMatch"`
	RunAt    string   `json:"runAt"`
	NoFrames bool     `json:"noframes"`
	Requires []string `json:"-"`
}

type userScript struct {
	ID string
	UserScriptRec
	Meta userScriptMeta
}

var usLineRe = regexp.MustCompile(`^\s*//\s*@([\w:-]+)(?:\s+(.*?))?\s*$`)

func parseUserScript(code string) (userScriptMeta, error) {
	var m userScriptMeta
	_, rest, ok := strings.Cut(code, "==UserScript==")
	head, _, ok2 := strings.Cut(rest, "==/UserScript==")
	if !ok || !ok2 {
		return m, errors.New("this is not a userscript: it has no // ==UserScript== … // ==/UserScript== header")
	}
	for _, line := range strings.Split(head, "\n") {
		x := usLineRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if x == nil {
			continue
		}
		v := x[2]
		if x[1] == "noframes" {
			m.NoFrames = true
		}
		if v == "" {
			continue
		}
		switch x[1] {
		case "name":
			m.Name = v
		case "version":
			m.Version = v
		case "match":
			m.Match = append(m.Match, v)
		case "include":
			m.Include = append(m.Include, v)
		case "exclude":
			m.Exclude = append(m.Exclude, v)
		case "exclude-match":
			m.ExMatch = append(m.ExMatch, v)
		case "run-at":
			m.RunAt = v
		case "require":
			m.Requires = append(m.Requires, v)
		}
	}
	if len(m.Match)+len(m.Include) == 0 {
		return m, errors.New("the script names no pages: add a @match or @include line (@match *://*/* for every page)")
	}
	if m.Name == "" {
		m.Name = "Userscript"
	}
	return m, nil
}

// userScripts: the added scripts, oldest first. Takes a.mu.
func (a *App) userScripts() []userScript {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []userScript{}
	for _, r := range a.recList(userScriptKind) {
		x := decode[UserScriptRec](r)
		if x == nil {
			continue
		}
		if m, err := parseUserScript(x.Code); err == nil {
			out = append(out, userScript{r.ID, *x, m})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Added < out[j].Added || out[i].Added == out[j].Added && out[i].ID < out[j].ID
	})
	return out
}

// userScriptJS wraps one script: it runs only on its pages, at its moment, with the usual GM_
// functions. saved is set for a saved copy, where the page's address is the original one.
func userScriptJS(s userScript, saved bool) string {
	meta, _ := json.Marshal(s.Meta)
	return "(" + userScriptRuntime + ")(" + string(meta) + "," + fmt.Sprint(saved) + ",function(GM,GM_info,GM_addStyle,GM_getValue,GM_setValue,GM_deleteValue,GM_listValues,GM_log,GM_xmlhttpRequest,GM_download,GM_openInTab,GM_setClipboard,GM_notification,GM_registerMenuCommand,unsafeWindow){\n" +
		s.Requires + "\n" + s.Code + "\n});"
}

const userScriptRuntime = `function(meta,saved,body){
var href=(saved&&document.documentElement&&document.documentElement.getAttribute("data-at-page"))||location.href;
var u;try{u=new URL(href)}catch(e){return}
if(!/^(https?|file):$/.test(u.protocol))return;
if(meta.noframes&&window!==window.top)return;
function glob(g){return new RegExp("^"+g.split("*").map(function(p){return p.replace(/[.+?^${}()|[\]\\]/g,"\\$&")}).join(".*")+"$","i")}
function match(p){if(p==="<all_urls>")return true;var m=/^(\*|https?|file):\/\/([^\/]*)(\/.*)$/.exec(p);if(!m)return false;
 if(m[1]==="*"?!/^https?:$/.test(u.protocol):m[1]+":"!==u.protocol)return false;
 var h=m[2].toLowerCase(),host=u.hostname.toLowerCase();if(h.indexOf(":")>=0)host=u.host.toLowerCase();
 if(h!=="*"){if(h.indexOf("*.")===0){var d=h.slice(2);if(host!==d&&!host.endsWith("."+d))return false}else if(host!==h)return false}
 return glob(m[3]).test(u.pathname+u.search)}
function include(p){if(p.length>2&&p[0]==="/"&&p[p.length-1]==="/"){try{return new RegExp(p.slice(1,-1),"i").test(href)}catch(e){return false}}return glob(p).test(u.href.split("#")[0])}
var yes=(meta.match||[]).some(match)||(meta.include||[]).some(include);
if(!yes||(meta.exclude||[]).some(include)||(meta.excludeMatch||[]).some(match))return;
var mem={},pre="__atus:"+meta.name+":";
function get(k,d){try{var v=localStorage.getItem(pre+k);if(v!==null)return JSON.parse(v)}catch(e){}return k in mem?mem[k]:d}
function set(k,v){mem[k]=v;try{localStorage.setItem(pre+k,JSON.stringify(v))}catch(e){}}
function del(k){delete mem[k];try{localStorage.removeItem(pre+k)}catch(e){}}
function list(){var o=Object.keys(mem);try{for(var i=0;i<localStorage.length;i++){var k=localStorage.key(i);if(k.indexOf(pre)===0&&o.indexOf(k.slice(pre.length))<0)o.push(k.slice(pre.length))}}catch(e){}return o}
function addStyle(css){var s=document.createElement("style");s.textContent=css;(document.head||document.documentElement).appendChild(s);return s}
function log(){console.log.apply(console,["["+meta.name+"]"].concat([].slice.call(arguments)))}
function xhr(o){var c=new AbortController(),t=o.timeout?setTimeout(function(){c.abort();o.ontimeout&&o.ontimeout({})},o.timeout):0;
 fetch(new URL(o.url,href).href,{method:o.method||"GET",headers:o.headers,body:o.data,credentials:o.anonymous?"omit":"include",signal:c.signal}).then(function(r){
  var want=o.responseType,p=want==="blob"?r.blob():want==="arraybuffer"?r.arrayBuffer():r.text();
  return p.then(function(x){clearTimeout(t);var res={status:r.status,statusText:r.statusText,finalUrl:r.url,readyState:4,response:x,responseText:typeof x==="string"?x:"",responseHeaders:Array.from(r.headers).map(function(h){return h[0]+": "+h[1]}).join("\r\n")};
   if(want==="json"){try{res.response=JSON.parse(x)}catch(e){res.response=null}}
   o.onload&&o.onload(res);o.onloadend&&o.onloadend(res)})}).catch(function(e){clearTimeout(t);o.onerror&&o.onerror({error:String(e)})});
 return {abort:function(){c.abort()}}}
var st=window.__atUS||(window.__atUS={ran:[],downloads:[]});
// in a backup, a file the script asks to download is saved into the copy
function download(o,name){var x=typeof o==="string"?o:o&&o.url;if(!x)return;try{st.downloads.push(new URL(x,href).href)}catch(e){return}if(o&&o.onload)setTimeout(o.onload,0)}
var info={script:{name:meta.name,version:meta.version,matches:meta.match||[],includes:meta.include||[]},scriptHandler:"Action Tunnel",version:"1"};
function open(x){return window.open(x,"_blank")}
function clip(t){try{navigator.clipboard.writeText(t)}catch(e){}}
function none(){}
var P=function(f){return function(){var a=arguments;return new Promise(function(ok){ok(f.apply(null,a))})}};
var GM={info:info,addStyle:P(addStyle),getValue:P(get),setValue:P(set),deleteValue:P(del),listValues:P(list),log:log,download:P(download),openInTab:P(open),setClipboard:P(clip),notification:none,registerMenuCommand:none,
 xmlHttpRequest:function(o){return new Promise(function(ok,bad){xhr(Object.assign({},o,{onload:function(r){o.onload&&o.onload(r);ok(r)},onerror:function(e){o.onerror&&o.onerror(e);bad(e)}}))})}};
var done=false;
function run(){if(done)return;done=true;if(st.ran.indexOf(meta.name)<0)st.ran.push(meta.name);
 try{body.call(window,GM,info,addStyle,get,set,del,list,log,xhr,download,open,clip,none,none,window)}catch(e){console.error("["+meta.name+"]",e)}}
if(meta.runAt==="document-start")run();
else if(meta.runAt==="document-end"){if(document.readyState==="loading")document.addEventListener("DOMContentLoaded",run);else run()}
else if(document.readyState==="complete")setTimeout(run,0);
else window.addEventListener("load",function(){setTimeout(run,0)})}`

// injectUserScripts puts the scripts meant for saved copies at the end of a served page.
func injectUserScripts(body []byte, scripts []userScript) []byte {
	var add bytes.Buffer
	for _, s := range scripts {
		if s.Off || !s.Viewer {
			continue
		}
		js := userScriptJS(s, true)
		js = scriptEndRe.ReplaceAllString(strings.ReplaceAll(js, "<!--", `<\!--`), `<\/$1`)
		add.WriteString("<script id=\"at-userscript\">" + js + "</script>")
	}
	i := bytes.LastIndex(body, []byte("</body>"))
	if add.Len() == 0 || i < 0 {
		return body
	}
	return append(append(append([]byte{}, body[:i]...), add.Bytes()...), body[i:]...)
}

var scriptEndRe = regexp.MustCompile(`(?i)</(script)`)

// fetchRequires downloads the files a script's @require lines name.
func fetchRequires(ctx context.Context, cl *http.Client, urls []string) (string, error) {
	var all strings.Builder
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", fmt.Errorf("@require %s: not a web address", raw)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if err != nil {
			return "", err
		}
		resp, err := cl.Do(req)
		if err != nil {
			return "", fmt.Errorf("@require %s: %v", raw, err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, userScriptRequireMax+1))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			return "", fmt.Errorf("@require %s: could not be downloaded (%d)", raw, resp.StatusCode)
		}
		all.Write(b)
		all.WriteString("\n;\n")
		if all.Len() > userScriptRequireMax {
			return "", errors.New("the @require files are more than 512 KB together")
		}
	}
	return all.String(), nil
}

func (a *App) hUserScripts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	edit := canSome(c.U, "scripts.edit")
	out := []map[string]any{}
	for _, s := range a.userScripts() {
		x := map[string]any{"id": s.ID, "name": s.Meta.Name, "version": s.Meta.Version, "match": append(append([]string{}, s.Meta.Match...), s.Meta.Include...), "on": !s.Off, "viewer": s.Viewer}
		if edit {
			x["code"] = s.Code
		}
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"scripts": out})
}

func (a *App) hUserScriptsSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Action, ID, Code string
		Viewer           bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	list := a.userScripts()
	var old *userScript
	for i := range list {
		if list[i].ID == in.ID {
			old = &list[i]
		}
	}
	if in.ID != "" && old == nil {
		fail(w, 404, "no such script")
		return
	}
	put := func(id string, v any, del bool) {
		a.mu.Lock()
		err := a.sput(c, userScriptKind, id, v, del)
		a.mu.Unlock()
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": id})
	}
	switch {
	case in.Action == "save":
		if old == nil && len(list) >= userScriptsMax {
			fail(w, 400, fmt.Sprintf("there is room for %d userscripts; remove one first", userScriptsMax))
			return
		}
		if len(in.Code) > userScriptMax {
			fail(w, 400, "a userscript is 256 KB at most")
			return
		}
		m, err := parseUserScript(in.Code)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		req, err := fetchRequires(ctx, listClient, m.Requires)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		rec, id := UserScriptRec{Code: in.Code, Requires: req, Viewer: in.Viewer, Added: time.Now().Unix()}, "us-"+randHex(6)
		if old != nil {
			id, rec.Added, rec.Off = old.ID, old.Added, old.Off
		}
		put(id, rec, false)
	case old != nil && (in.Action == "on" || in.Action == "off"):
		rec := old.UserScriptRec
		rec.Off = in.Action == "off"
		put(old.ID, rec, false)
	case old != nil && in.Action == "remove":
		put(old.ID, struct{}{}, true)
	default:
		fail(w, 400, "unknown action")
	}
}
