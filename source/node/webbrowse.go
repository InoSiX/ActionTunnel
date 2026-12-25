package main

// ---------- Browse and download (1.0.7) ----------
//
// The person browses in a window of a browser installed on this computer (Edge, Chrome, Brave or
// Chromium, with a profile of Action Tunnel's own). Every page has a Download button and a
// panel with the transfers. Pressing it saves the page as it is on screen, with what the ad
// filters and userscripts left of it, as a website backup job of its own, so the person can
// browse on and download more. The window is an ordinary one: web security stays on, and what a
// page is made of is read through the browser's own developer channel.

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed webbrowse_overlay.js
var browseOverlayJS string

const browseWorld = "atbrowse" // the overlay's own script world: pages cannot reach into it

type browseSession struct {
	a       *App
	b       *cdpBrowser
	ctx     context.Context
	cancel  context.CancelFunc
	browser string // its id
	ab      *mirror

	mu   sync.Mutex
	c    *Ctx // who opened the window: downloads are theirs
	dst  string
	tabs map[string]*browseTab // by session
	jobs []string
	// noSignIn: the person unticked "use my sign-in for videos"
	noSignIn bool
	// retry: pages saved without the sign-in, by job, in case a video turns out to need it
	retry map[string]*browseCapture
}

type browseTab struct {
	s *browseSession
	*cdpTab
	world int64      // the overlay's execution context
	media []*url.URL // videos and streams this page has asked for
}

// browseCapture is one page as it was when Download was pressed.
type browseCapture struct {
	s     *browseSession
	tab   *browseTab
	owner string
	page  *url.URL
	dom   []byte
	media []*url.URL
	links []*url.URL // other pages the person chose to save with it
	cooks []*browseCookie
	// signIn: yt-dlp may have this site's cookies, for a video that needs the sign-in
	signIn bool
	at     time.Time
}

type browseCookie struct {
	Name, Value, Domain, Path string
	Secure                    bool
}

var browseState struct {
	sync.Mutex
	open     *browseSession
	captures map[string]*browseCapture // by id, until its job takes it
}

// browserList: the browsers installed here that the window can be.
func browserList() []map[string]string {
	out, seen := []map[string]string{}, map[string]bool{}
	for _, p := range installedBrowsers() {
		id, name := browserName(p)
		if !seen[id] {
			seen[id] = true
			out = append(out, map[string]string{"id": id, "name": name, "path": p})
		}
	}
	return out
}

func browserName(p string) (id, name string) {
	s := strings.ToLower(p)
	switch {
	case strings.Contains(s, "msedge") || strings.Contains(s, "microsoft-edge"):
		return "edge", "Microsoft Edge"
	case strings.Contains(s, "brave"):
		return "brave", "Brave"
	case strings.Contains(s, "chromium"):
		return "chromium", "Chromium"
	}
	return "chrome", "Google Chrome"
}

// canBrowse: why there can be no window here, or "".
var browseHeadlessOK = false // tests

func canBrowse() string {
	switch {
	case len(browserList()) == 0:
		return "no Edge, Chrome, Brave or Chromium on this computer"
	case browseHeadlessOK:
		return ""
	case !canShowBrowserWindow():
		return "no one is signed in to a desktop to show a window to"
	case runtime.GOOS != "windows" && os.Geteuid() == 0:
		return "Action Tunnel runs as root here, and a browser for the open web should not"
	}
	return ""
}

func (a *App) hBrowseInfo(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !isLoopback(r) {
		writeJSON(w, 200, map[string]any{"available": false, "reason": "open Action Tunnel on the computer you are sitting at", "browsers": []any{}})
		return
	}
	why := canBrowse()
	writeJSON(w, 200, map[string]any{"available": why == "", "reason": why, "browsers": browserList()})
}

func (a *App) hBrowseOpen(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Browser, Dst, URL string
		SignIn            *bool // nil: yes
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !isLoopback(r) {
		fail(w, 400, "the window opens on the computer you are sitting at: open Action Tunnel there")
		return
	}
	if why := canBrowse(); why != "" {
		fail(w, 400, why)
		return
	}
	l, err := parseLoc(in.Dst)
	if err == nil {
		err = a.fsAuth(c, l, true)
	}
	if err != nil {
		fail(w, 400, "choose where to save: "+err.Error())
		return
	}
	if err := a.browseOpen(c, in.Browser, in.Dst, strings.TrimSpace(in.URL), in.SignIn == nil || *in.SignIn); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "website.browse", in.URL, true)
	okJSON(w)
}

// browseOpen shows the window (a new tab when it is already open).
func (a *App) browseOpen(c *Ctx, browser, dst, addr string, signIn bool) error {
	if addr != "" && addr != "https://" {
		if !strings.Contains(addr, "://") {
			addr = "https://" + addr
		}
		if u, err := url.Parse(addr); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("enter a web address, or leave it empty")
		}
	} else {
		addr = ""
	}
	path := ""
	for _, x := range browserList() {
		if x["id"] == browser || (browser == "" && path == "") {
			path, browser = x["path"], x["id"]
		}
	}
	if path == "" {
		return errors.New("that browser is not on this computer")
	}
	browseState.Lock()
	defer browseState.Unlock()
	if s := browseState.open; s != nil {
		select {
		case <-s.b.closed:
		default:
			if s.browser == browser {
				s.mu.Lock()
				s.c, s.dst, s.noSignIn = c, dst, !signIn
				s.mu.Unlock()
				ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
				defer cancel()
				return s.b.call(ctx, "", "Target.createTarget", map[string]any{"url": firstNonEmpty(addr, "about:blank")}, nil)
			}
			go s.close()
		}
		browseState.open = nil
	}
	b, err := startBrowserFor(path, browser, filepath.Join(a.dir, "browse-"+browser+".port"))
	if err != nil {
		return fmt.Errorf("%v. An Action Tunnel browser window from before is probably still open: close all of its windows, then press Browse and download again", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &browseSession{a: a, b: b, ctx: ctx, cancel: cancel, browser: browser, c: c, dst: dst, noSignIn: !signIn, tabs: map[string]*browseTab{}}
	s.ab = &mirror{q: a.jobs, j: &Job{}}
	s.ab.openAdblock(a)
	first := make(chan *browseTab, 1)
	b.mu.Lock()
	b.subs[""] = func(method string, p json.RawMessage) { s.browserEvent(method, p, first) }
	b.mu.Unlock()
	cctx, ccancel := context.WithTimeout(ctx, 30*time.Second)
	defer ccancel()
	err = b.call(cctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil)
	if err == nil {
		err = b.call(cctx, "", "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}, nil)
	}
	if err != nil {
		s.close()
		return err
	}
	select {
	case t := <-first:
		if b.proc == nil && addr != "" { // a window taken over: its pages stay, the address gets its own tab
			err = b.call(cctx, "", "Target.createTarget", map[string]any{"url": addr}, nil)
			if err != nil {
				s.close()
				return err
			}
		} else if addr != "" {
			b.call(cctx, t.session, "Page.navigate", map[string]any{"url": addr}, nil)
		}
		b.call(cctx, t.session, "Page.bringToFront", nil, nil)
	case <-cctx.Done():
		s.close()
		return errors.New("the browser opened no page")
	}
	browseState.open = s
	go s.watch()
	return nil
}

func (s *browseSession) close() {
	s.cancel()
	s.b.Close()
}

func (s *browseSession) browserEvent(method string, p json.RawMessage, first chan *browseTab) {
	var e struct {
		SessionID  string `json:"sessionId"`
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
		} `json:"targetInfo"`
		Waiting bool `json:"waitingForDebugger"`
	}
	if json.Unmarshal(p, &e) != nil {
		return
	}
	switch method {
	case "Target.attachedToTarget":
		t := &browseTab{s: s, cdpTab: &cdpTab{b: s.b, session: e.SessionID, reqs: map[string]*netReq{}, target: e.TargetInfo.TargetID, frame: e.TargetInfo.TargetID}}
		if e.TargetInfo.Type == "page" {
			s.mu.Lock()
			s.tabs[e.SessionID] = t
			s.mu.Unlock()
			s.b.mu.Lock()
			s.b.subs[e.SessionID] = t.event
			s.b.mu.Unlock()
			t.hook = t.watch
			if s.ab.ab != nil {
				t.block = s.ab.adBlocked
			}
		}
		go func() { // calls must not hold up the reader of their answers
			if e.TargetInfo.Type == "page" {
				t.setup()
			}
			if e.Waiting {
				s.b.call(s.ctx, e.SessionID, "Runtime.runIfWaitingForDebugger", nil, nil)
			}
			if e.TargetInfo.Type == "page" {
				select {
				case first <- t:
				default:
				}
			} else {
				s.b.call(s.ctx, "", "Target.detachFromTarget", map[string]any{"sessionId": e.SessionID}, nil)
			}
		}()
	case "Target.detachedFromTarget":
		s.mu.Lock()
		_, was := s.tabs[e.SessionID]
		delete(s.tabs, e.SessionID)
		left := len(s.tabs)
		s.mu.Unlock()
		if was && left == 0 {
			go func() { // the last tab: some browsers stay running without a window
				time.Sleep(3 * time.Second)
				s.mu.Lock()
				n := len(s.tabs)
				s.mu.Unlock()
				if n == 0 {
					s.close()
				}
			}()
		}
	}
}

func (t *browseTab) setup() {
	ctx, cancel := context.WithTimeout(t.s.ctx, 20*time.Second)
	defer cancel()
	call := func(m string, p any) { t.s.b.call(ctx, t.session, m, p, nil) }
	call("Page.enable", nil)
	call("Network.enable", map[string]any{"maxTotalBufferSize": 64 << 20, "maxResourceBufferSize": 32 << 20})
	call("Runtime.enable", nil)
	call("Runtime.addBinding", map[string]any{"name": "atBrowse", "executionContextName": browseWorld})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": browseOverlayJS, "worldName": browseWorld, "runImmediately": true})
	for _, u := range t.s.a.userScripts() {
		if !u.Off {
			call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": userScriptJS(u, false)})
		}
	}
	if t.block != nil {
		call("Fetch.enable", map[string]any{"patterns": []map[string]any{{"urlPattern": "http*"}}})
	}
}

// watch sees a tab's events after cdpTab recorded them.
func (t *browseTab) watch(method string, p json.RawMessage) {
	var e struct {
		RequestID string `json:"requestId"`
		LoaderID  string `json:"loaderId"`
		FrameID   string `json:"frameId"`
		Type      string `json:"type"`
		Name      string `json:"name"`
		Payload   string `json:"payload"`
		ContextID int64  `json:"executionContextId"`
		Request   struct {
			URL string `json:"url"`
		} `json:"request"`
		Response struct {
			URL    string `json:"url"`
			Mime   string `json:"mimeType"`
			Status int    `json:"status"`
		} `json:"response"`
		Context struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			AuxData struct {
				FrameID string `json:"frameId"`
			} `json:"auxData"`
		} `json:"context"`
	}
	if json.Unmarshal(p, &e) != nil {
		return
	}
	switch method {
	case "Network.requestWillBeSent":
		if e.Type == "Document" && e.FrameID == t.target && e.RequestID == e.LoaderID { // a new page
			u, _ := url.Parse(e.Request.URL)
			t.mu.Lock()
			t.media, t.pageURL = nil, u
			t.reqs, t.order, t.inflight = map[string]*netReq{}, nil, 0
			t.mu.Unlock()
		}
	case "Network.responseReceived":
		u, err := url.Parse(e.Response.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || e.Response.Status >= 400 {
			return
		}
		mime, kind := strings.ToLower(e.Response.Mime), videoKind(u)
		manifest := strings.Contains(mime, "mpegurl") || strings.Contains(mime, "dash+xml") || kind == "hls" || kind == "dash"
		media := (e.Type == "Media" || e.Type == "Fetch" || e.Type == "XHR") && (strings.HasPrefix(mime, "video/") || kind == "file")
		if manifest || media {
			t.mu.Lock()
			have := false
			for _, m := range t.media {
				have = have || keyOf(m) == keyOf(u)
			}
			if !have && len(t.media) < 100 {
				t.media = append(t.media, u)
			}
			t.mu.Unlock()
		}
	case "Runtime.executionContextCreated":
		if e.Context.Name == browseWorld && e.Context.AuxData.FrameID == t.target {
			t.mu.Lock()
			t.world = e.Context.ID
			t.mu.Unlock()
		}
	case "Runtime.bindingCalled":
		t.mu.Lock()
		ours := e.Name == "atBrowse" && e.ContextID == t.world
		t.mu.Unlock()
		var in struct {
			A, ID string
			Links []string
		}
		if ours && json.Unmarshal([]byte(e.Payload), &in) == nil {
			go t.pressed(in.A, in.ID, in.Links)
		}
	}
}

func (t *browseTab) pressed(what, id string, links []string) {
	s := t.s
	switch what {
	case "signin": // the person allows the sign-in for this one download
		s.mu.Lock()
		c := s.retry[id]
		s.mu.Unlock()
		j := s.a.jobs.get(id)
		if c == nil || j == nil {
			break
		}
		s.a.jobs.mu.Lock()
		capture, again := j.Capture, j.Finished != 0 && j.NeedSignIn
		s.a.jobs.mu.Unlock()
		if !again {
			break
		}
		browseState.Lock()
		c.signIn, c.at = true, time.Now()
		if browseState.captures == nil {
			browseState.captures = map[string]*browseCapture{}
		}
		browseState.captures[capture] = c
		browseState.Unlock()
		s.mu.Lock()
		delete(s.retry, id)
		s.mu.Unlock()
		s.a.jobs.rerun(j)
	case "skip", "install":
		s.mu.Lock()
		mine := false
		for _, j := range s.jobs {
			mine = mine || j == id
		}
		who := s.c
		s.mu.Unlock()
		j := s.a.jobs.get(id)
		if !mine || j == nil {
			break
		}
		s.a.jobs.mu.Lock()
		need := j.Status == "attention" && j.Attention != nil && j.Attention.Kind == "install"
		ans := j.answer
		s.a.jobs.mu.Unlock()
		if !need {
			break
		}
		if what == "skip" {
			select {
			case ans <- [2]string{"skip", ""}:
			default:
			}
			break
		}
		s.a.mu.Lock()
		self := s.a.node.NodeID
		s.a.mu.Unlock()
		if who.U == nil || !who.U.can("devices.config", self) {
			t.say("Your account may not install programs on this computer. Ask an administrator, or press Skip.")
			break
		}
		t.say("Installing yt-dlp…")
		_, err := s.a.installYtdlp()
		s.a.auditLog(who, "deps.install", "ytdlp", err == nil)
		if err != nil {
			t.say("yt-dlp was not installed: " + err.Error())
		}
	case "download":
		if err := t.download(links); err != nil {
			t.say(err.Error())
		}
	case "cancel":
		s.mu.Lock()
		mine := false
		for _, j := range s.jobs {
			mine = mine || j == id
		}
		s.mu.Unlock()
		if j := s.a.jobs.get(id); mine && j != nil {
			s.a.jobs.set(j, func() {
				j.cancel = true
				if j.Status == "queued" {
					j.Status, j.Finished = "canceled", time.Now().Unix()
				}
			})
		}
	}
	s.show()
}

func (t *browseTab) overlay(js string) {
	t.mu.Lock()
	world := t.world
	t.mu.Unlock()
	if world == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(t.s.ctx, 5*time.Second)
	defer cancel()
	t.s.b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": js, "contextId": world}, nil)
}

func (t *browseTab) say(msg string) { t.overlay("window.atSay&&atSay(" + jsStr(msg) + ")") }

// download captures the page on this tab and starts its job.
func (t *browseTab) download(links []string) error {
	s := t.s
	ctx, cancel := context.WithTimeout(s.ctx, time.Minute)
	defer cancel()
	// styles a script added by rule are not in the markup: written into it first
	t.eval(ctx, `for(const s of document.querySelectorAll("style")){try{if(!s.textContent.trim()&&s.sheet&&s.sheet.cssRules.length)s.textContent=[...s.sheet.cssRules].map(r=>r.cssText).join("\n")}catch(e){}}`, nil)
	var pg struct {
		URL  string   `json:"url"`
		DOM  string   `json:"dom"`
		Vids []string `json:"vids"`
	}
	if err := t.eval(ctx, `({url:location.href,dom:(document.doctype?new XMLSerializer().serializeToString(document.doctype):"")+document.documentElement.outerHTML,
vids:[...document.querySelectorAll("video")].filter(v=>!v.closest("a[href]")).map(v=>v.currentSrc||v.src)})`, &pg); err != nil {
		return errors.New("the page could not be read; try again when it has loaded")
	}
	u, err := url.Parse(pg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("only web pages can be downloaded")
	}
	c := &browseCapture{s: s, tab: t, page: u, dom: staticPage([]byte(pg.DOM)), at: time.Now()}
	t.mu.Lock()
	c.media = append(c.media, t.media...)
	t.mu.Unlock()
	for _, v := range pg.Vids {
		if vu, err := url.Parse(v); err == nil && (vu.Scheme == "http" || vu.Scheme == "https") {
			c.media = append(c.media, vu)
		}
	}
	for _, l := range links[:min(len(links), 100)] {
		if lu, err := url.Parse(l); err == nil && (lu.Scheme == "http" || lu.Scheme == "https") && (!onThisComputer(lu) || onThisComputer(u)) {
			c.links = append(c.links, lu)
		}
	}
	var ck struct {
		Cookies []*browseCookie `json:"cookies"`
	}
	s.b.call(ctx, t.session, "Network.getAllCookies", nil, &ck)
	c.cooks = ck.Cookies

	s.mu.Lock()
	who, dst := s.c, s.dst
	c.signIn = !s.noSignIn
	s.mu.Unlock()
	c.owner = who.Name
	a, depth := s.a, 0
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	id := "cap-" + randHex(8)
	spec := JobSpec{Mode: "website", Src: []string{u.String()}, Dst: dst, Depth: &depth, MaxPages: 200, MaxMB: 16384, Exec: self, Capture: id, Name: "Website " + u.Host}
	if err := validSpec(&spec); err != nil {
		return err
	}
	grant, err := a.makeGrant(who, spec, 30, "job")
	if err != nil {
		return errors.New("sign in to Action Tunnel again, then open the window from there")
	}
	browseState.Lock()
	if browseState.captures == nil {
		browseState.captures = map[string]*browseCapture{}
	}
	for k, old := range browseState.captures {
		if time.Since(old.at) > 12*time.Hour {
			delete(browseState.captures, k)
		}
	}
	browseState.captures[id] = c
	browseState.Unlock()
	j, err := a.startJob(spec, who.Name, grant, "user")
	a.auditLog(who, "transfer.start", u.String()+" → "+dst, err == nil)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.jobs = append(s.jobs, j.ID)
	if !c.signIn {
		if s.retry == nil {
			s.retry = map[string]*browseCapture{}
		}
		s.retry[j.ID] = c
	}
	s.mu.Unlock()
	return nil
}

// watch keeps every tab's transfer panel current until the window is gone.
func (s *browseSession) watch() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	defer s.cancel()
	for {
		select {
		case <-s.b.closed:
			go s.b.Close()
			return
		case <-s.ctx.Done():
			return
		case <-tick.C:
			s.show()
		}
	}
}

func (s *browseSession) show() {
	s.mu.Lock()
	ids, dst := append([]string{}, s.jobs...), s.dst
	tabs := []*browseTab{}
	for _, t := range s.tabs {
		tabs = append(tabs, t)
	}
	s.mu.Unlock()
	jobs := []map[string]any{}
	for i := len(ids) - 1; i >= 0 && len(jobs) < 20; i-- {
		p := s.a.jobs.get(ids[i])
		if p == nil {
			continue
		}
		j := s.a.jobs.snapshot(p)
		jobs = append(jobs, map[string]any{"id": j.ID, "url": j.Src[0], "status": j.Status, "done": j.Done, "total": j.Total, "est": j.TotalEst,
			"note": j.Note, "needSignIn": j.NeedSignIn, "need": j.Attention != nil && j.Attention.Kind == "install", "files": j.Files, "filesDone": j.FilesDone, "skipped": j.Skipped, "speed": j.Speed, "error": j.Error, "phase": j.Phase, "finished": j.Finished > 0})
	}
	b, _ := json.Marshal(map[string]any{"dst": s.a.browseDstName(dst), "jobs": jobs})
	for _, t := range tabs {
		t.overlay("window.atShow&&atShow(" + string(b) + ")")
	}
}

// browseDstName: the destination as a person reads it (device or storage name, then folder).
func (a *App) browseDstName(dst string) string {
	p := strings.Split(dst, "/")
	if len(p) < 2 {
		return dst
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case p[0] == "n" && p[1] == a.node.NodeID:
		p[1] = a.node.Name
	case p[0] == "n":
		if n := decode[NodeRec](a.recGet("node", p[1])); n != nil {
			p[1] = n.Name
		}
	case p[0] == "s":
		if x := decode[StorageRec](a.recGet("storage", p[1])); x != nil {
			p[1] = x.Name
		}
	}
	return strings.Join(p[1:], " / ")
}

// ---------- the job of a captured page ----------

func takeCapture(id, owner string) *browseCapture {
	browseState.Lock()
	defer browseState.Unlock()
	c := browseState.captures[id]
	if c == nil || c.owner != owner {
		return nil
	}
	delete(browseState.captures, id)
	return c
}

// attach makes the capture the job's browser: its first page is what was on screen, and what
// that page is made of is read through the window it came from.
func (c *browseCapture) attach(m *mirror) {
	ctx, cancel := context.WithCancel(context.Background())
	mb := &mirrorBrowser{ctx: ctx, cancel: cancel, live: c, cache: map[string]*browserPage{}}
	mb.cache[keyOf(c.page)] = &browserPage{status: 200, final: c.page, body: c.dom, ctype: "text/html; charset=utf-8", moved: map[string]string{}}
	m.br, m.root, m.brName = mb, c.page, c.s.browser
	m.captured = map[string][]*url.URL{keyOf(c.page): c.media}
	if len(c.links) > 0 {
		m.picked, m.pickList = map[string]bool{keyOf(c.page): true}, c.links
		for _, l := range c.links {
			m.picked[keyOf(l)] = true
		}
	}
	if jar, ok := m.cl.Jar.(*cookiejar.Jar); ok {
		for _, k := range c.cooks {
			host := strings.TrimPrefix(k.Domain, ".")
			ck := &http.Cookie{Name: k.Name, Value: k.Value, Path: k.Path, Secure: k.Secure}
			if strings.HasPrefix(k.Domain, ".") {
				ck.Domain = host
			}
			jar.SetCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, []*http.Cookie{ck})
		}
	}
	if !m.noVideos || len(c.links) > 0 {
		c.backgroundVideos(m)
	}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if m.q.isCanceled(m.j) {
					cancel()
					return
				}
			}
		}
	}()
}

// backgroundVideos also looks for the page's videos the way a background download does: the
// page is opened in the hidden browser, which starts its players and also sees into frames from
// other sites. What was on screen stays the page that is saved. So a video is found also when
// it would not play in the window. Without a hidden browser, what the window saw has to do.
func (c *browseCapture) backgroundVideos(m *mirror) {
	live := m.br
	name, err := m.openBrowser()
	if err != nil {
		m.q.set(m.j, func() { m.j.logf("videos are only those the window loaded: %v", err) })
		return
	}
	alt := m.br
	m.br, live.alt = live, alt
	alt.page.onHuman, alt.page.onGate = nil, nil // nobody is asked a second time
	ck := []map[string]any{}
	for _, k := range c.cooks { // the window's sign-in goes with it
		ck = append(ck, map[string]any{"name": k.Name, "value": k.Value, "domain": k.Domain, "path": k.Path, "secure": k.Secure})
	}
	ctx, cancel := context.WithTimeout(alt.ctx, 3*time.Minute)
	defer cancel()
	alt.b.call(ctx, alt.page.session, "Network.setCookies", map[string]any{"cookies": ck}, nil)
	p, err := alt.page.load(ctx, c.page, "", true)
	if err != nil {
		m.q.set(m.j, func() { m.j.logf("videos are only those the window loaded: %s in %s: %v", c.page.Host, name, err) })
		return
	}
	k := keyOf(c.page)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.captured[k] = append(append([]*url.URL(nil), c.media...), p.media...)
	if p.main != nil {
		m.mains = map[string]string{k: keyOf(p.main)}
	}
	m.asked, m.ranScripts, m.moved = map[string][]*url.URL{k: p.asked}, map[string]bool{}, p.moved
	live.cache[k].dom = p.dom
}

// onThisComputer: an address that only this computer (or its own network link) answers.
func onThisComputer(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && !dialAddrAllowed(ip)
}

// fetch reads one file of the captured page: by the browser (with its cache, cookies and the
// way it connects), or directly with its cookies when the browser cannot.
func (c *browseCapture) fetch(m *mirror, u *url.URL) (*http.Response, error) {
	ru, _ := url.Parse(m.refOf(u))
	if onThisComputer(u) && (ru == nil || !onThisComputer(ru)) {
		return nil, errors.New("an address of this computer itself, asked for by a web page")
	}
	ctx, cancel := context.WithTimeout(m.br.ctx, 90*time.Second)
	defer cancel()
	var res struct {
		Resource struct {
			Success bool           `json:"success"`
			Status  float64        `json:"httpStatusCode"`
			Stream  string         `json:"stream"`
			Headers map[string]any `json:"headers"`
		} `json:"resource"`
	}
	err := c.s.b.call(ctx, c.tab.session, "Network.loadNetworkResource", map[string]any{"frameId": c.tab.target, "url": u.String(),
		"options": map[string]any{"disableCache": false, "includeCredentials": true}}, &res)
	r := res.Resource
	if err != nil || !r.Success || r.Stream == "" || r.Status >= 400 {
		if r.Stream != "" {
			c.s.b.call(ctx, c.tab.session, "IO.close", map[string]any{"handle": r.Stream}, nil)
		}
		return m.fetch(u)
	}
	h, size := http.Header{}, int64(-1)
	for k, v := range r.Headers {
		s, _ := v.(string)
		switch {
		case strings.EqualFold(k, "content-type"):
			h.Set("Content-Type", s)
		case strings.EqualFold(k, "content-length"):
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				size = n
			}
		case strings.EqualFold(k, "content-encoding"):
			size = -1
			h.Set("X-Encoded", s)
		}
	}
	if h.Get("X-Encoded") != "" {
		size = -1
	}
	status := int(r.Status)
	if status == 0 {
		status = 200
	}
	return &http.Response{StatusCode: status, Header: h, ContentLength: size, Body: &cdpStream{c: c, ctx: m.br.ctx, handle: r.Stream},
		Request: &http.Request{URL: u}}, nil
}

type cdpStream struct {
	c      *browseCapture
	ctx    context.Context
	handle string
	buf    []byte
	eof    bool
}

func (s *cdpStream) Read(p []byte) (int, error) {
	for len(s.buf) == 0 {
		if s.eof {
			return 0, io.EOF
		}
		var r struct {
			Data    string `json:"data"`
			Encoded bool   `json:"base64Encoded"`
			EOF     bool   `json:"eof"`
		}
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
		err := s.c.s.b.call(ctx, s.c.tab.session, "IO.read", map[string]any{"handle": s.handle, "size": 1 << 20}, &r)
		cancel()
		if err != nil {
			return 0, err
		}
		if r.Encoded {
			if s.buf, err = base64.StdEncoding.DecodeString(r.Data); err != nil {
				return 0, err
			}
		} else {
			s.buf = []byte(r.Data)
		}
		s.eof = r.EOF
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

func (s *cdpStream) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.c.s.b.call(ctx, s.c.tab.session, "IO.close", map[string]any{"handle": s.handle}, nil)
	return nil
}
