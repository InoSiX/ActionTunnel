package main

// ---------- Website backup through a real browser (0.9.4) ----------
//
// Sites that check who is asking (Cloudflare and the like, and video CDNs that refuse anything
// but their own player) answered the direct download with 403. In browser mode a hidden Edge or
// Chrome on the downloading device does the work, so every request is the browser's own: its
// TLS handshake, headers, cookies, client hints and the page's scripts (challenges included).
//
//   - Each page is opened in a tab and given time to run its scripts and load lazy content.
//     What the page asked the network for is recorded (Chrome DevTools Protocol, Network
//     domain), so video addresses that only exist at play time are seen, redirects included.
//   - The video seek trick (from the user's grabber script): each <video> is started muted,
//     sent to its middle and then near its end, so the player asks the CDN for byte ranges of
//     the signed file address, which the network record catches.
//   - Files are downloaded by the browser too (fetch in a tab on the site, in 4 MB byte ranges,
//     with the page that used them as referrer) and handed to Action Tunnel piece by piece.
//
// The browser runs headless with its own throwaway profile and is closed when the job ends.
// A device without Edge, Chrome, Chromium or Brave (a NAS) is not given browser jobs: the
// Cluster Master passes them to an awake device that has one ("browser" capability), and when
// there is none the download is made directly as before.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/websocket"
)

// findBrowser: a Chromium-based browser on this device, or "".
// ACTIONTUNNEL_BROWSER names one explicitly (tests, unusual installs).
func findBrowser() string {
	if l := installedBrowsers(); len(l) > 0 {
		return l[0]
	}
	return ""
}

// installedBrowsers: every browser of the Chromium family found here, the preferred first.
func installedBrowsers() []string {
	if p := os.Getenv("ACTIONTUNNEL_BROWSER"); p != "" {
		if fileExists(p) {
			return []string{p}
		}
		return nil
	}
	cands := []string{}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA"), `C:\Program Files (x86)`, `C:\Program Files`} {
			if base == "" {
				continue
			}
			cands = append(cands, filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
				filepath.Join(base, `BraveSoftware\Brave-Browser\Application\brave.exe`), filepath.Join(base, `Chromium\Application\chrome.exe`))
		}
	} else {
		for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser"} {
			if p, err := exec.LookPath(n); err == nil {
				cands = append(cands, p)
			}
		}
		cands = append(cands, "/usr/bin/chromium", "/usr/bin/chromium-browser", "/snap/bin/chromium", "/opt/google/chrome/chrome", "/opt/microsoft/msedge/msedge")
	}
	found := []string{}
	for _, p := range cands {
		if fileExists(p) {
			found = append(found, p)
		}
	}
	return found
}

var browserCache struct {
	sync.Mutex
	path string
	at   time.Time
}

// haveBrowser: findBrowser, looked up at most every 10 minutes (caps are sent often).
func haveBrowser() bool {
	browserCache.Lock()
	defer browserCache.Unlock()
	if time.Since(browserCache.at) > 10*time.Minute {
		browserCache.path, browserCache.at = findBrowser(), time.Now()
	}
	return browserCache.path != ""
}

// ---------- a tiny DevTools Protocol client ----------

type cdpMsg struct {
	ID        int64                     `json:"id,omitempty"`
	Method    string                    `json:"method,omitempty"`
	Params    json.RawMessage           `json:"params,omitempty"`
	Result    json.RawMessage           `json:"result,omitempty"`
	Error     *struct{ Message string } `json:"error,omitempty"`
	SessionID string                    `json:"sessionId,omitempty"`
}

type cdpBrand struct {
	Brand   string `json:"brand"`
	Version string `json:"version"`
}

type cdpUAMetadata struct {
	Brands          []cdpBrand `json:"brands"`
	FullVersionList []cdpBrand `json:"fullVersionList"`
	FullVersion     string     `json:"fullVersion"`
	Platform        string     `json:"platform"`
	PlatformVersion string     `json:"platformVersion"`
	Architecture    string     `json:"architecture"`
	Model           string     `json:"model"`
	Mobile          bool       `json:"mobile"`
	Bitness         string     `json:"bitness"`
	Wow64           bool       `json:"wow64"`
}

// deviceHW captures the downloading device's real OS and hardware details so browser
// client hints, navigator properties, and direct-download headers match the host machine.
type deviceHW struct {
	Platform        string
	PlatformVersion string
	Architecture    string
	Bitness         string
	Cores           int
	MemoryGB        float64
}

func deviceHWInfo() deviceHW {
	hw := deviceHW{
		PlatformVersion: devicePlatformVersion(),
		Cores:           runtime.NumCPU(),
	}
	if hw.Cores < 1 {
		hw.Cores = 1
	}
	switch runtime.GOOS {
	case "windows":
		hw.Platform = "Windows"
	case "darwin":
		hw.Platform = "macOS"
	default:
		hw.Platform = "Linux"
	}
	switch runtime.GOARCH {
	case "arm64":
		hw.Architecture, hw.Bitness = "arm", "64"
	case "arm":
		hw.Architecture, hw.Bitness = "arm", "32"
	case "386":
		hw.Architecture, hw.Bitness = "x86", "32"
	default:
		hw.Architecture, hw.Bitness = "x86", "64"
	}
	if total, _ := memInfo(); total > 0 {
		gb := float64(total) / float64(1<<30)
		// Chromium's navigator.deviceMemory uses power-of-two buckets capped at 8 GB.
		switch {
		case gb >= 6:
			hw.MemoryGB = 8
		case gb >= 3:
			hw.MemoryGB = 4
		case gb >= 1.5:
			hw.MemoryGB = 2
		case gb >= 0.75:
			hw.MemoryGB = 1
		case gb >= 0.375:
			hw.MemoryGB = 0.5
		default:
			hw.MemoryGB = 0.25
		}
	}
	return hw
}

var (
	uaChromeVerRe = regexp.MustCompile(`Chrome/(\d+(?:\.\d+)*)`)
	uaEdgeVerRe   = regexp.MustCompile(`Edg/(\d+(?:\.\d+)*)`)
)

func majorVer(v string) string {
	if i := strings.IndexByte(v, '.'); i > 0 {
		return v[:i]
	}
	return v
}

// buildUAMetadata constructs CDP UserAgentMetadata matching the real browser binary and
// downloading device hardware so navigator.userAgentData and Sec-CH-UA* headers stay populated.
func buildUAMetadata(browserPath, ua string, hw deviceHW) *cdpUAMetadata {
	chromeFull := "131.0.0.0"
	if sm := uaChromeVerRe.FindStringSubmatch(ua); sm != nil {
		chromeFull = sm[1]
	}
	chromeMajor := majorVer(chromeFull)
	edgeFull := ""
	if sm := uaEdgeVerRe.FindStringSubmatch(ua); sm != nil {
		edgeFull = sm[1]
	}
	brands := []cdpBrand{
		{Brand: "Not_A Brand", Version: "24"},
		{Brand: "Chromium", Version: chromeMajor},
	}
	fullList := []cdpBrand{
		{Brand: "Not_A Brand", Version: "24.0.0.0"},
		{Brand: "Chromium", Version: chromeFull},
	}
	base := strings.ToLower(filepath.Base(browserPath))
	switch {
	case edgeFull != "" || strings.Contains(base, "msedge") || strings.Contains(base, "edge"):
		ef := edgeFull
		if ef == "" {
			ef = chromeFull
		}
		brands = append(brands, cdpBrand{Brand: "Microsoft Edge", Version: majorVer(ef)})
		fullList = append(fullList, cdpBrand{Brand: "Microsoft Edge", Version: ef})
	case strings.Contains(base, "brave"):
		brands = append(brands, cdpBrand{Brand: "Brave", Version: chromeMajor})
		fullList = append(fullList, cdpBrand{Brand: "Brave", Version: chromeFull})
	case strings.Contains(base, "chrome") && !strings.Contains(base, "chromium"):
		brands = append(brands, cdpBrand{Brand: "Google Chrome", Version: chromeMajor})
		fullList = append(fullList, cdpBrand{Brand: "Google Chrome", Version: chromeFull})
	}
	return &cdpUAMetadata{
		Brands:          brands,
		FullVersionList: fullList,
		FullVersion:     chromeFull,
		Platform:        hw.Platform,
		PlatformVersion: hw.PlatformVersion,
		Architecture:    hw.Architecture,
		Model:           "",
		Mobile:          false,
		Bitness:         hw.Bitness,
		Wow64:           false,
	}
}

// tabInitJS runs before any page script in a new tab: ensures navigator.webdriver is false
// and aligns hardware properties with the downloading device.
func tabInitJS(hw deviceHW) string {
	var b strings.Builder
	b.WriteString(`(()=>{try{Object.defineProperty(Navigator.prototype,"webdriver",{get:()=>false,configurable:true})}catch(e){}`)
	if hw.Cores > 0 {
		fmt.Fprintf(&b, `try{Object.defineProperty(Navigator.prototype,"hardwareConcurrency",{get:()=>%d,configurable:true})}catch(e){}`, hw.Cores)
	}
	if hw.MemoryGB > 0 {
		fmt.Fprintf(&b, `try{Object.defineProperty(Navigator.prototype,"deviceMemory",{get:()=>%g,configurable:true})}catch(e){}`, hw.MemoryGB)
	}
	b.WriteString(`})();`)
	return b.String()
}

type cdpBrowser struct {
	proc    *os.Process
	dir     string
	tempDir bool // a throwaway profile, removed when the browser closes
	unlock  func()
	window  bool // a real window (not headless): can be shown to the person
	ws      *websocket.Conn
	wmu     sync.Mutex
	mu      sync.Mutex
	next    int64
	pending map[int64]chan cdpMsg
	subs    map[string]func(method string, params json.RawMessage) // by session
	closed  chan struct{}
	ua      string
	uaMeta  *cdpUAMetadata
	hw      deviceHW
}

// browserProfileMu: the kept profile is used by one backup at a time; another one at the same
// time gets a throwaway profile.
var browserProfileMu sync.Mutex

// freeLocalPort is a port nothing listens on just now ("0", any, if none can be found).
func freeLocalPort() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "0"
	}
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// devtoolsAt asks the browser listening on a port for its own address.
func devtoolsAt(port string) (string, string) {
	cl := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := cl.Get("http://127.0.0.1:" + port + "/json/version")
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	var v struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v) != nil {
		return "", ""
	}
	u, err := url.Parse(v.WS)
	if err != nil || u.Port() != port {
		return "", ""
	}
	return port, u.Path
}

// startBrowser runs the browser and connects to it. 0.9.9: where it can, as an ordinary
// browser window (on Windows in the signed-in person's desktop session, placed off screen),
// with a kept profile, so sites see the same browser come back with its cookies (and any "you
// are human" pass the person gave it). Where no window can be shown (a service with nobody
// signed in, a Linux device without a display) it runs headless as before.
func startBrowser(path string) (*cdpBrowser, error) { return startBrowserFor(path, "", "") }

// startBrowserFor with a browse id starts the window a person browses in (webbrowse.go): an
// ordinary one, on screen, with web security on and a kept profile of its own per browser.
// keep is a file that remembers where that window listens, so that a window that stayed open
// while Action Tunnel restarted (an update) is taken over again instead of started twice.
func startBrowserFor(path, browse, keep string) (*cdpBrowser, error) {
	window := canShowBrowserWindow()
	b := &cdpBrowser{pending: map[int64]chan cdpMsg{}, subs: map[string]func(string, json.RawMessage){}, closed: make(chan struct{}), window: window, hw: deviceHWInfo()}
	fixed := ""
	if browse != "" {
		fixed = freeLocalPort()
	}
	args := func(profileBase string) []string {
		if browse != "" {
			b.dir = filepath.Join(profileBase, "ActionTunnel", "Browse", browse)
			os.MkdirAll(b.dir, 0o700)
			os.Remove(filepath.Join(b.dir, "DevToolsActivePort"))
			// a port picked here, not 0: with 0 the browser tells every site it is automated
			// (navigator.webdriver), and a person browsing by hand then gets checks where the
			// videos should be
			a := []string{"--remote-debugging-port=" + fixed, "--remote-allow-origins=http://127.0.0.1", "--user-data-dir=" + b.dir,
				"--no-first-run", "--no-default-browser-check", "--disable-background-mode"}
			if browseHeadlessOK {
				a = append(a, "--headless=new")
				if os.Geteuid() == 0 {
					a = append(a, "--no-sandbox")
				}
			}
			return append(a, "about:blank")
		}
		if profileBase != "" && browserProfileMu.TryLock() {
			b.dir, b.unlock = filepath.Join(profileBase, "ActionTunnel", "Website browser"), browserProfileMu.Unlock
			os.MkdirAll(b.dir, 0o700)
			os.Remove(filepath.Join(b.dir, "DevToolsActivePort")) // from the last run
		} else {
			b.dir, _ = os.MkdirTemp("", "at-browser-")
			b.tempDir = true
		}
		a := []string{"--remote-debugging-port=0", "--remote-allow-origins=*", "--user-data-dir=" + b.dir,
			// no sync, so a profile made for one run does not ask the person to sign in to it
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-features=Translate,MediaRouter,OptimizationHints",
			"--disable-blink-features=AutomationControlled",
			"--mute-audio", "--autoplay-policy=no-user-gesture-required", "--lang=en-US",
			// off screen or behind other windows, its pages and players keep running
			"--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding", "--disable-background-timer-throttling",
			// lets the download tab read files from the site's CDNs (the browser still sends what
			// it always sends: Origin, Referer, cookies, Sec-Fetch headers)
			"--disable-web-security", "--disable-site-isolation-trials"}
		if window {
			a = append(a, "--window-position=-32000,-32000", "--window-size=1280,900")
		} else {
			a = append(a, "--headless=new", "--window-size=1366,768")
		}
		if runtime.GOOS != "windows" && os.Geteuid() == 0 {
			a = append(a, "--no-sandbox")
		}
		return append(a, "about:blank")
	}
	if browse != "" && keep != "" {
		if port, wpath := keptBrowser(keep); wpath != "" {
			if err := b.connect(port, wpath); err == nil {
				return b, nil
			}
			b.closed = make(chan struct{}) // the failed try may have used it
		}
	}
	proc, err := launchBrowser(path, args)
	if err != nil {
		b.release()
		return nil, err
	}
	b.proc = proc
	// the browser writes its port and address into the profile once it listens
	var port, wpath string
	for t := 0; t < 300; t++ {
		if raw, err := os.ReadFile(filepath.Join(b.dir, "DevToolsActivePort")); err == nil {
			if l := strings.Split(strings.TrimSpace(string(raw)), "\n"); len(l) >= 2 {
				port, wpath = strings.TrimSpace(l[0]), strings.TrimSpace(l[1])
				break
			}
		}
		if fixed != "" && fixed != "0" { // a port we picked is not written there
			if p, w := devtoolsAt(fixed); w != "" {
				port, wpath = p, w
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if port == "" {
		b.Close()
		return nil, errors.New("the browser did not start (no DevTools port)")
	}
	if err := b.connect(port, wpath); err != nil {
		b.Close()
		return nil, err
	}
	if browse != "" && keep != "" {
		os.WriteFile(keep, []byte(port+"\n"+wpath+"\n"), 0o600)
	}
	var ver struct{ UserAgent string }
	if browse == "" {
		if err := b.call(context.Background(), "", "Browser.getVersion", nil, &ver); err != nil {
			b.Close()
			return nil, err
		}
	}
	if browse == "" && (!window || strings.Contains(ver.UserAgent, "Headless")) {
		// headless says so in its user agent; replace it and populate full userAgentMetadata
		// so navigator.userAgentData and Sec-CH-UA* headers remain intact and consistent
		ua := strings.Replace(ver.UserAgent, "HeadlessChrome", "Chrome", 1)
		ua = strings.Replace(ua, "HeadlessEdg", "Edg", 1)
		b.ua = ua
		b.uaMeta = buildUAMetadata(path, ua, b.hw)
	}
	return b, nil
}

// keptBrowser: the port and address a browsing window was left listening on, when the browser
// there is still that one (its address has a random part of its own each time it starts).
func keptBrowser(keep string) (port, wpath string) {
	raw, err := os.ReadFile(keep)
	if err != nil {
		return "", ""
	}
	l := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(l) < 2 {
		return "", ""
	}
	if _, err := strconv.ParseUint(l[0], 10, 16); err != nil {
		return "", ""
	}
	if p, w := devtoolsAt(l[0]); w != "" && w == l[1] {
		return p, w
	}
	return "", ""
}

// connect opens the developer channel of a running browser and checks that it answers.
func (b *cdpBrowser) connect(port, wpath string) error {
	cfg, err := websocket.NewConfig("ws://127.0.0.1:"+port+wpath, "http://127.0.0.1")
	if err != nil {
		return err
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		return err
	}
	ws.MaxPayloadBytes = 128 << 20
	b.ws = ws
	go b.read()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := b.call(ctx, "", "Browser.getVersion", nil, nil); err != nil {
		ws.Close()
		<-b.closed
		b.ws = nil
		return err
	}
	return nil
}

func (b *cdpBrowser) release() {
	if b.tempDir {
		for i := 0; i < 20; i++ { // Windows holds the profile's files a moment after exit
			if os.RemoveAll(b.dir) == nil {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	if b.unlock != nil {
		b.unlock()
		b.unlock = nil
	}
}

func (b *cdpBrowser) read() {
	defer close(b.closed)
	for {
		var raw []byte
		if err := websocket.Message.Receive(b.ws, &raw); err != nil {
			b.mu.Lock()
			for id, ch := range b.pending {
				close(ch)
				delete(b.pending, id)
			}
			b.mu.Unlock()
			return
		}
		var m cdpMsg
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		b.mu.Lock()
		if m.ID != 0 {
			if ch := b.pending[m.ID]; ch != nil {
				delete(b.pending, m.ID)
				ch <- m
			}
			b.mu.Unlock()
			continue
		}
		f := b.subs[m.SessionID]
		b.mu.Unlock()
		if f != nil && m.Method != "" {
			f(m.Method, m.Params)
		}
	}
}

// call sends one command (to a tab when session is set) and waits for its answer.
func (b *cdpBrowser) call(ctx context.Context, session, method string, params any, out any) error {
	b.mu.Lock()
	b.next++
	id := b.next
	ch := make(chan cdpMsg, 1)
	b.pending[id] = ch
	b.mu.Unlock()
	var p json.RawMessage
	if params != nil {
		p, _ = json.Marshal(params)
	}
	msg, _ := json.Marshal(cdpMsg{ID: id, Method: method, Params: p, SessionID: session})
	b.wmu.Lock()
	err := websocket.Message.Send(b.ws, string(msg))
	b.wmu.Unlock()
	if err != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return errors.New("the browser closed")
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return ctx.Err()
	}
}

func (b *cdpBrowser) Close() {
	if b.ws != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		b.closeTabs(ctx) // so the browser does not bring them back the next time it opens
		b.call(ctx, "", "Browser.close", nil, nil)
		cancel()
		b.ws.Close()
	}
	if b.proc != nil {
		done := make(chan struct{})
		go func() { b.proc.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			b.proc.Kill()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		}
	}
	b.release()
}

// closeTabs closes every tab, one by one, before the browser itself is closed.
func (b *cdpBrowser) closeTabs(ctx context.Context) {
	var t struct {
		TargetInfos []struct{ TargetID, Type string }
	}
	if b.call(ctx, "", "Target.getTargets", nil, &t) != nil {
		return
	}
	for _, x := range t.TargetInfos {
		if x.Type == "page" && b.call(ctx, "", "Target.closeTarget", map[string]any{"targetId": x.TargetID}, nil) != nil {
			return // the last tab took the browser with it
		}
	}
}

// ---------- tabs ----------

type cdpTab struct {
	hook    func(method string, p json.RawMessage) // told of events after they are recorded
	b       *cdpBrowser
	session string
	mu      sync.Mutex
	// network record of the page being loaded
	reqs     map[string]*netReq // by request id
	order    []string
	loaded   chan struct{}
	inflight int
	lastNet  time.Time
	docID    string
	frame    string // the page's own frame (not the frames inside it)
	target   string
	// onHuman is called when a page is a "prove you are human" check that does not clear by
	// itself (0.9.9); it shows the browser to the person and waits for them
	onHuman func(ctx context.Context, u *url.URL, g *pageGate) error
	onGate  func(g *pageGate, u *url.URL) // the page is there, with a question over it (1.0.3)
	assist  bool                          // the person asked to see the first page before it is saved (1.0.3)
	rootKey string                        // the backup's first page
	anyGate bool                          // waiting on a question over the page, which counts too
	jobCtx  context.Context               // job-level context (survives the per-page load timeout)
	// ad blocking: asked about every request of the page at pageURL
	block   func(u, page *url.URL, typ int) bool
	pageURL *url.URL
}

type netReq struct {
	url, typ, mime string
	from           []string // addresses it was redirected from
	status         int
	frame          string
	mitigated      bool // Cloudflare's cf-mitigated: the answer is a bot check
}

func (b *cdpBrowser) newTab(ctx context.Context) (*cdpTab, error) {
	var t struct{ TargetID string }
	if err := b.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &t); err != nil {
		return nil, err
	}
	var s struct{ SessionID string }
	if err := b.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": t.TargetID, "flatten": true}, &s); err != nil {
		return nil, err
	}
	tab := &cdpTab{b: b, session: s.SessionID, reqs: map[string]*netReq{}, target: t.TargetID}
	b.mu.Lock()
	b.subs[s.SessionID] = tab.event
	b.mu.Unlock()
	type step struct {
		m string
		p any
	}
	steps := []step{
		{"Page.enable", nil},
		{"Network.enable", map[string]any{"maxTotalBufferSize": 64 << 20, "maxResourceBufferSize": 32 << 20}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": tabInitJS(b.hw)}},
		{"Emulation.setHardwareConcurrencyOverride", map[string]any{"hardwareConcurrency": b.hw.Cores}},
	}
	if b.ua != "" {
		uaParams := map[string]any{
			"userAgent":      b.ua,
			"acceptLanguage": "en-US,en",
		}
		if b.uaMeta != nil {
			uaParams["userAgentMetadata"] = b.uaMeta
		}
		steps = append(steps, step{"Network.setUserAgentOverride", uaParams})
	}
	for _, c := range steps {
		if err := b.call(ctx, s.SessionID, c.m, c.p, nil); err != nil {
			return nil, err
		}
	}
	return tab, nil
}

func (t *cdpTab) event(method string, p json.RawMessage) {
	if method == "Fetch.requestPaused" { // the answer is a call, which the reader must not wait for
		go t.paused(p)
		return
	}
	if t.hook != nil {
		defer t.hook(method, p) // runs once the lock below is let go
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch method {
	case "Network.requestWillBeSent":
		var e struct {
			RequestID        string `json:"requestId"`
			Type             string `json:"type"`
			FrameID          string `json:"frameId"`
			Request          struct{ URL string }
			RedirectResponse *struct{ Status int } `json:"redirectResponse"`
		}
		if json.Unmarshal(p, &e) != nil {
			return
		}
		t.lastNet = time.Now()
		if r := t.reqs[e.RequestID]; r != nil && e.RedirectResponse != nil {
			r.from = append(r.from, r.url)
			r.url = e.Request.URL
			return
		}
		if t.reqs[e.RequestID] == nil {
			t.order = append(t.order, e.RequestID)
			t.inflight++
		}
		t.reqs[e.RequestID] = &netReq{url: e.Request.URL, typ: e.Type, frame: e.FrameID}
		// the page itself: its first document, and any later one in the same frame (a bot
		// check that reloads the page once it is satisfied)
		if e.Type == "Document" && (t.docID == "" || e.FrameID == t.frame) {
			t.docID, t.frame = e.RequestID, e.FrameID
		}
	case "Network.responseReceived":
		var e struct {
			RequestID string `json:"requestId"`
			Response  struct {
				Status   int
				MimeType string         `json:"mimeType"`
				Headers  map[string]any `json:"headers"`
			}
		}
		if json.Unmarshal(p, &e) == nil {
			if r := t.reqs[e.RequestID]; r != nil {
				r.status, r.mime = e.Response.Status, strings.ToLower(e.Response.MimeType)
				for k := range e.Response.Headers {
					if strings.EqualFold(k, "cf-mitigated") || strings.EqualFold(k, "x-amzn-waf-action") {
						r.mitigated = true
					}
				}
			}
		}
	case "Network.loadingFinished", "Network.loadingFailed":
		t.lastNet = time.Now()
		if t.inflight > 0 {
			t.inflight--
		}
	case "Page.loadEventFired":
		if t.loaded != nil {
			close(t.loaded)
			t.loaded = nil
		}
	}
}

// eval runs a script in the tab (awaiting a promise) and decodes its value.
func (t *cdpTab) eval(ctx context.Context, js string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string
			Exception *struct{ Description string }
		} `json:"exceptionDetails"`
	}
	if err := t.b.call(ctx, t.session, "Runtime.evaluate", map[string]any{"expression": js, "awaitPromise": true, "returnByValue": true}, &r); err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		msg := r.ExceptionDetails.Text
		if r.ExceptionDetails.Exception != nil {
			msg = r.ExceptionDetails.Exception.Description
		}
		return errors.New("script: " + msg)
	}
	if out != nil && len(r.Result.Value) > 0 {
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

// browserPage: what loading a page in the browser gave.
type browserPage struct {
	scripts []string   // userscripts that ran on it
	asked   []*url.URL // files they asked to download
	status  int
	final   *url.URL
	body    []byte            // the page as the server sent it (saved, like a direct download)
	dom     []byte            // the page after its scripts ran (searched for videos)
	media   []*url.URL        // the main video first, no previews (1.0.3)
	main    *url.URL          // what the page's own player plays
	moved   map[string]string // address -> where it redirected (the signed link)
	ctype   string
}

// load opens a page like a person would: navigate with the referring page, wait for it to load
// and settle, scroll through it, and (videos) play and seek every player so it asks for the file.
func (t *cdpTab) load(ctx context.Context, u *url.URL, referrer string, seek bool) (*browserPage, error) {
	t.mu.Lock()
	t.reqs, t.order, t.inflight, t.docID, t.frame = map[string]*netReq{}, nil, 0, "", ""
	t.pageURL = u
	loaded := make(chan struct{})
	t.loaded = loaded
	t.mu.Unlock()
	// a tab in the background does not start its players: this one is in front, and focused
	t.b.call(ctx, t.session, "Page.bringToFront", nil, nil)
	t.b.call(ctx, t.session, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, nil)
	params := map[string]any{"url": u.String()}
	if referrer != "" && referrer != u.String() {
		params["referrer"] = referrer
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := t.b.call(ctx, t.session, "Page.navigate", params, &nav); err != nil {
		return nil, err
	}
	if nav.ErrorText != "" {
		return nil, errors.New(nav.ErrorText)
	}
	select {
	case <-loaded:
	case <-time.After(45 * time.Second): // a page that never finishes loading: take what is there
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	t.settle(ctx, 1500*time.Millisecond, 15*time.Second)
	// 0.9.9: a "prove you are human" page (Cloudflare and others). A real browser usually
	// passes on its own within seconds; when the check wants a click, the person is asked.
	// Nothing here clicks it or tries to get around it.
	// 1.0.3: also a site's own verification script, an age question, a consent wall (webgate.go),
	// and any page when the person asked to see it first.
	gateDoc := ""
	g := t.gate(ctx)
	// 1.0.7: a question over the page is asked of the person too, and so is a first page that
	// turned into a sign-in page
	if g == nil && keyOf(u) == t.rootKey && t.signIn(ctx, u) {
		g = &pageGate{Kind: "signin", Hard: true}
	}
	if g != nil && !g.Hard && t.onHuman != nil {
		t.anyGate = true
		defer func() { t.anyGate = false }()
	}
	if (g != nil && (g.Hard || t.anyGate)) || t.assist {
		t.mu.Lock()
		gateDoc = t.docID
		t.mu.Unlock()
		if t.assist {
			t.assist, g = false, &pageGate{Kind: "assist", Hard: true}
		}
		if g.Kind == "assist" || g.Kind == "signin" || !t.waitClear(ctx, gateGrace(g)) {
			if t.onHuman == nil {
				return nil, errors.New(g.why(u.Host))
			}
			hctx := ctx
			if t.jobCtx != nil {
				hctx = t.jobCtx
			}
			if err := t.onHuman(hctx, u, g); err != nil {
				return nil, err
			}
			// The person may take up to 15 minutes, longer than the page's own timeout: the
			// settle/scroll/seek phase after the check always gets a fresh timeout.
			if t.jobCtx != nil && t.jobCtx.Err() == nil {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(t.jobCtx, 3*time.Minute)
				defer cancel()
			}
		}
		t.settle(ctx, 1500*time.Millisecond, 15*time.Second)
	} else if g != nil && t.onGate != nil {
		t.onGate(g, u)
	}
	// lazy pictures and players appear as the page scrolls
	t.eval(ctx, `(async()=>{const h=()=>Math.max(document.body?document.body.scrollHeight:0,document.documentElement.scrollHeight);for(let y=0,i=0;y<h()&&i<40;y+=innerHeight*0.8,i++){scrollTo(0,y);await new Promise(r=>setTimeout(r,150))}scrollTo(0,0)})()`, nil)
	t.settle(ctx, 1000*time.Millisecond, 8*time.Second)
	var seekSrcs []string
	var roles videoRoles
	if seek {
		t.eval(ctx, seekJS, &seekSrcs)
		t.settle(ctx, 1000*time.Millisecond, 6*time.Second)
		t.eval(ctx, videoRolesJS, &roles)
	}
	p := &browserPage{moved: map[string]string{}}
	// userscripts get a moment to finish, and say what they asked to download
	var us struct {
		Ran       []string `json:"ran"`
		Downloads []string `json:"downloads"`
	}
	t.eval(ctx, `window.__atUS||null`, &us)
	if len(us.Ran) > 0 {
		t.settle(ctx, 1500*time.Millisecond, 8*time.Second)
		t.eval(ctx, `window.__atUS||null`, &us)
		p.scripts = us.Ran
		for _, d := range us.Downloads[:min(len(us.Downloads), 500)] {
			if du, err := url.Parse(d); err == nil && (du.Scheme == "http" || du.Scheme == "https") {
				p.asked = append(p.asked, du)
			}
		}
	}
	var dom string
	// styles a script added by rule are not in the markup: written into it first
	t.eval(ctx, pageStylesJS, nil)
	t.eval(ctx, `(document.doctype?new XMLSerializer().serializeToString(document.doctype):"")+document.documentElement.outerHTML`, &dom)
	p.dom = []byte(dom)
	t.mu.Lock()
	doc := t.reqs[t.docID]
	seen := map[string]bool{}
	for _, id := range t.order {
		r := t.reqs[id]
		ru, err := url.Parse(r.url)
		if err != nil || (ru.Scheme != "http" && ru.Scheme != "https") {
			continue
		}
		for _, f := range r.from {
			p.moved[f] = r.url
		}
		manifest := strings.Contains(r.mime, "mpegurl") || strings.Contains(r.mime, "dash+xml") || videoKind(ru) == "hls" || videoKind(ru) == "dash"
		media := (r.typ == "Media" && (strings.HasPrefix(r.mime, "video/") || strings.HasPrefix(r.mime, "application/octet-stream") || videoKind(ru) == "file" || r.mime == "")) ||
			((r.typ == "Fetch" || r.typ == "XHR" || r.typ == "Other") && r.status < 400 && (strings.HasPrefix(r.mime, "video/") || videoKind(ru) == "file"))
		if (manifest || media) && !seen[keyOf(ru)] {
			seen[keyOf(ru)] = true
			p.media = append(p.media, ru)
		}
	}
	t.mu.Unlock()
	for _, s := range seekSrcs {
		if ru, err := url.Parse(s); err == nil && (ru.Scheme == "http" || ru.Scheme == "https") && !seen[keyOf(ru)] {
			seen[keyOf(ru)] = true
			p.media = append(p.media, ru)
		}
	}
	p.media, p.main = roles.order(p.media, p.moved)
	if doc == nil {
		return nil, errors.New("the page did not load")
	}
	p.status, p.ctype = doc.status, doc.mime
	if p.status == 0 { // from the browser's cache
		p.status = 200
	}
	p.final, _ = url.Parse(doc.url)
	if p.final == nil {
		p.final = u
	}
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := t.b.call(ctx, t.session, "Network.getResponseBody", map[string]any{"requestId": t.docID}, &body); err == nil {
		if body.Base64Encoded {
			p.body, _ = base64.StdEncoding.DecodeString(body.Body)
		} else {
			p.body = []byte(body.Body)
		}
	} else {
		p.body = staticPage(p.dom)
	}
	// 1.0.3: a check that puts the page in place without loading it again: what the server sent
	// is the check, the page is what the browser shows now
	if len(p.dom) > 0 && !bytes.Equal(p.body, p.dom) {
		same := gateDoc != "" && gateDoc == t.docID && !t.hardGate(ctx)
		if !same {
			if rg := findGate(htmlFacts(p.body, p.status, nil)); rg != nil && rg.Hard && rg.Kind != "age" && rg.Kind != "consent" {
				same = !t.hardGate(ctx)
			}
		}
		if same {
			p.body = staticPage(p.dom)
			if p.status >= 400 {
				p.status = 200
			}
		}
	}
	// what a userscript changed is in the page as drawn, not in what the server sent
	if len(p.scripts) > 0 && len(p.dom) > 0 {
		p.body = staticPage(p.dom)
	}
	return p, nil
}

// streamsOnly: the page's player asked for a stream and for no plain video file.
func streamsOnly(p *browserPage) bool {
	stream, file := false, false
	for _, u := range p.media {
		switch videoKind(u) {
		case "hls", "dash":
			stream = true
		case "file":
			file = true
		}
	}
	return !file && (stream || bytes.Contains(p.dom, []byte(`src="blob:`)))
}

var signInRe = regexp.MustCompile(`(?i)(log|sign)[-_]?in|/auth\b|/sso\b`)

// signIn: asked for one page, the browser ended on a sign-in form instead.
func (t *cdpTab) signIn(ctx context.Context, u *url.URL) bool {
	var r struct {
		URL      string `json:"url"`
		Password bool   `json:"password"`
	}
	if t.eval(ctx, `({url:location.pathname,password:!!document.querySelector("input[type=password]")})`, &r) != nil {
		return false
	}
	return r.Password && signInRe.MatchString(r.URL) && !signInRe.MatchString(u.Path)
}

// staticPage turns a page's scripts off. It is for a page saved as the browser drew it: run
// again, its scripts would draw everything a second time below what is there.
// declareUTF8 says so in a page written as UTF-8: opened from disk there is no server to.
func declareUTF8(doc *html.Node) {
	head := findNode(doc, func(n *html.Node) bool { return n.Data == "head" })
	if head == nil {
		return
	}
	for c := head.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Data == "meta" && (getAttr(c, "charset") != "" || strings.EqualFold(getAttr(c, "http-equiv"), "content-type")) {
			head.RemoveChild(c)
		}
		c = next
	}
	head.InsertBefore(&html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "charset", Val: "utf-8"}}}, head.FirstChild)
}

func staticPage(dom []byte) []byte {
	doc, err := html.Parse(bytes.NewReader(dom))
	if err != nil {
		return dom
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for c := n.FirstChild; c != nil; {
				next := c.NextSibling
				if c.Type == html.ElementNode && getAttr(c, "id") == "at-browse-ui" {
					n.RemoveChild(c)
				}
				c = next
			}
			switch {
			case n.Data == "html":
				setAttr(n, "data-at-static", "1")
			case n.Data == "script" && isExecutableScriptType(n):
				setAttr(n, "type", "text/at-static")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if utf8.Valid(dom) {
		declareUTF8(doc)
	}
	var out bytes.Buffer
	if html.Render(&out, doc) != nil {
		return dom
	}
	return out.Bytes()
}

// settle waits until the page has had no network activity for quiet (at most max).
func (t *cdpTab) settle(ctx context.Context, quiet, max time.Duration) {
	end := time.Now().Add(max)
	for time.Now().Before(end) && ctx.Err() == nil {
		t.mu.Lock()
		idle := time.Since(t.lastNet)
		t.mu.Unlock()
		if idle >= quiet {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// seekJS: the seek trick. A player streaming one long byte range never shows the file's real
// (signed, redirected) address until it asks for another range, and a short clip loads in one
// request. Each video is started muted; once its length is known it is sent to its middle and
// then near its end, so the player makes new range requests straight to the file. Players that
// only appear after a click get their play button pressed.
const seekJS = `(async()=>{
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const wait=(v,ev,ms)=>new Promise(r=>{let d=false;const f=()=>{if(!d){d=true;v.removeEventListener(ev,f);r(true)}};v.addEventListener(ev,f);setTimeout(()=>{if(!d){d=true;r(false)}},ms)});
const collect=(root,sel,out=[])=>{
 try{for(const el of root.querySelectorAll(sel))out.push(el)}catch(e){}
 try{for(const el of root.querySelectorAll("*")){if(el.shadowRoot)collect(el.shadowRoot,sel,out)}}catch(e){}
 try{for(const fr of root.querySelectorAll("iframe")){try{if(fr.contentDocument)collect(fr.contentDocument,sel,out)}catch(e){}}}catch(e){}
 return out};
// 1.0.3: a video inside a link is a thumbnail's preview of another page
const own=l=>{const o=l.filter(v=>!(v.closest&&v.closest("a[href]")));return o.length?o:l};
let vids=own(collect(document,"video"));
if(!vids.some(v=>v.currentSrc||v.src||v.querySelector("source"))){
 for(const s of [".vjs-big-play-button",".jw-display-icon-container",".plyr__control--overlaid",".ytp-large-play-button",".play-button",".btn-play","[class*=play-button]","[aria-label*=Play i]","[title*=Play i]"]){
  const bs=collect(document,s);
  if(bs.length){for(const b of bs.slice(0,3)){try{b.click()}catch(e){}}await sleep(1500);break}}
 vids=own(collect(document,"video"))}
const srcs=[];
for(const v of vids.slice(0,6)){try{
 v.muted=true;if(v.preload==="none")v.preload="auto";
 const p=v.play();if(p&&p.catch)p.catch(()=>{});
 if(!(v.readyState>=1))await wait(v,"loadedmetadata",10000);
 const d=v.duration;
 if(isFinite(d)&&d>0){v.currentTime=d*0.5;await wait(v,"seeked",4000);await sleep(800);v.currentTime=Math.max(0,d*0.9);await wait(v,"seeked",4000);await sleep(800)}
 const u=v.currentSrc||v.src;if(u&&/^https?:/i.test(u)&&!srcs.includes(u))srcs.push(u);
 v.pause()}catch(e){}}
return srcs})()`

// ---------- downloads through the browser ----------

// fetchJS reads one byte range (or the whole file) with the browser's fetch and returns it as
// base64, with the answer's status and headers.
const fetchJS = `(async(u,ref,a,b)=>{const h={};if(a>=0)h.Range="bytes="+a+"-"+b;
let safeRef=undefined;if(ref){try{if(new URL(ref,location.href).origin===location.origin)safeRef=ref}catch(e){}}
const r=await fetch(u,{referrer:safeRef,referrerPolicy:"strict-origin-when-cross-origin",credentials:"include",headers:h,cache:"no-store",redirect:"follow"});
const blob=await r.blob();const d=await new Promise((ok,bad)=>{const f=new FileReader();f.onload=()=>ok(f.result);f.onerror=()=>bad(f.error);f.readAsDataURL(blob)});
return {status:r.status,url:r.url,ct:r.headers.get("content-type")||"",cr:r.headers.get("content-range")||"",b64:d.slice(d.indexOf(",")+1)}})`

type fetchPart struct {
	Status int    `json:"status"`
	URL    string `json:"url"`
	CT     string `json:"ct"`
	CR     string `json:"cr"`
	B64    string `json:"b64"`
}

var crTotal = regexp.MustCompile(`/(\d+)\s*$`)

// parts start small and grow or shrink so that one takes about a second or two: the
// progress and the speed then follow a slow line as well as a fast one (1.0.3)
const (
	browserChunk    = 1 << 20
	browserChunkMin = 256 << 10
	browserChunkMax = 8 << 20
)

func (t *cdpTab) fetchPart(ctx context.Context, u, ref string, a, b int64) (*fetchPart, []byte, error) {
	js := fmt.Sprintf("%s(%s,%s,%d,%d)", fetchJS, jsStr(u), jsStr(ref), a, b)
	var r fetchPart
	var err error
	for try := 0; try < 4; try++ { // a range that breaks off is asked for again
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		err = t.eval(cctx, js, &r)
		cancel()
		if err == nil || ctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(try+1) * time.Second)
	}
	if err != nil {
		return nil, nil, err
	}
	data, err := base64.StdEncoding.DecodeString(r.B64)
	return &r, data, err
}

func jsStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// browserBody: an io.ReadCloser that gives a file read by the browser in byte ranges (or whole,
// when the server does not do ranges).
type browserBody struct {
	t        *cdpTab
	ctx      context.Context
	u, ref   string
	off      int64
	total    int64 // -1: unknown (whole answer already in buf)
	buf      []byte
	chunk    int64 // size of the next part
	done     bool
	maxBytes int64
}

// browserGet starts a download through the browser: status, content type, final address and
// a reader for the body.
func (t *cdpTab) browserGet(ctx context.Context, u, ref string, maxBytes int64) (int, string, string, io.ReadCloser, error) {
	r, data, err := t.fetchPart(ctx, u, ref, 0, browserChunk-1)
	if err != nil {
		return 0, "", "", nil, err
	}
	if r.Status == 416 {
		// Some servers/CDNs reject Range on small files or manifests; retry without Range.
		r, data, err = t.fetchPart(ctx, u, ref, -1, -1)
		if err != nil {
			return 0, "", "", nil, err
		}
	}
	ct := strings.ToLower(r.CT)
	if r.Status >= 400 {
		return r.Status, ct, r.URL, io.NopCloser(strings.NewReader("")), nil
	}
	body := &browserBody{t: t, ctx: ctx, u: r.URL, ref: ref, buf: data, chunk: browserChunk, maxBytes: maxBytes, total: -1, off: int64(len(data))}
	if r.Status == 206 {
		if sm := crTotal.FindStringSubmatch(r.CR); sm != nil {
			body.total, _ = strconv.ParseInt(sm[1], 10, 64)
		}
	}
	if body.total < 0 || body.off >= body.total {
		body.done = true
	}
	if r.URL == "" {
		body.u = u
	}
	return 200, ct, body.u, body, nil
}

func (b *browserBody) Read(p []byte) (int, error) {
	for len(b.buf) == 0 {
		if b.done || b.off >= b.maxBytes {
			return 0, io.EOF
		}
		end := min(b.off+b.chunk, b.total) - 1
		t0 := time.Now()
		r, data, err := b.t.fetchPart(b.ctx, b.u, b.ref, b.off, end)
		if err != nil {
			return 0, err
		}
		if r.Status != 206 || len(data) == 0 {
			return 0, fmt.Errorf("the server stopped giving the file in parts (answered %d)", r.Status)
		}
		switch d := time.Since(t0); {
		case d < 700*time.Millisecond:
			b.chunk = min(b.chunk*2, browserChunkMax)
		case d > 2500*time.Millisecond:
			b.chunk = max(b.chunk/2, browserChunkMin)
		}
		b.buf = data
		b.off += int64(len(data))
		if b.off >= b.total {
			b.done = true
		}
	}
	n := copy(p, b.buf)
	b.buf = b.buf[n:]
	return n, nil
}

func (b *browserBody) Close() error { return nil }

// ---------- the website backup's side ----------

// mirrorBrowser: the browser a website backup runs through.
type mirrorBrowser struct {
	live     *browseCapture // the job saves a page captured from the browsing window
	alt      *mirrorBrowser // with live: the hidden browser a background download uses
	close    sync.Once
	b        *cdpBrowser
	page     *cdpTab // pages are opened here, one at a time
	pageMu   sync.Mutex
	dl       *cdpTab // files are downloaded from here (a tab on the site, for its cookies)
	dlMu     sync.Mutex
	dlOrigin string
	ctx      context.Context
	cancel   func()
	cache    map[string]*browserPage // the first page, loaded once for the reachability check
	cmu      sync.Mutex
}

// ensureDownloadOrigin navigates the download tab when the referring page is on a different
// origin (e.g. a subdomain or embedded player), so fetch() can send the exact Referer/Origin.
func (mb *mirrorBrowser) ensureDownloadOrigin(ref string) {
	ru, err := url.Parse(ref)
	if err != nil || (ru.Scheme != "http" && ru.Scheme != "https") || ru.Host == "" {
		return
	}
	origin := strings.ToLower(ru.Scheme + "://" + ru.Host)
	mb.dlMu.Lock()
	defer mb.dlMu.Unlock()
	if mb.live != nil || mb.dlOrigin == origin {
		return
	}
	ctx, cancel := context.WithTimeout(mb.ctx, 45*time.Second)
	defer cancel()
	if mb.dl.navigate(ctx, ru) == nil {
		mb.dlOrigin = origin
	}
}

// openBrowser starts the browser for a backup; nil (and why) when this device has none.
func (m *mirror) openBrowser() (string, error) {
	p := findBrowser()
	if p == "" {
		return "", errors.New("no Edge, Chrome, Chromium or Brave on this device")
	}
	b, err := startBrowser(p)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	mb := &mirrorBrowser{b: b, ctx: ctx, cancel: cancel, cache: map[string]*browserPage{}}
	if mb.page, err = b.newTab(ctx); err == nil {
		mb.dl, err = b.newTab(ctx)
	}
	if err == nil {
		mb.page.onHuman = m.askHuman
		mb.page.onGate = m.noteGate
		mb.page.assist = m.j.Assist
		mb.page.rootKey = keyOf(m.root)
		mb.page.jobCtx = ctx
		if q := m.q; q.a != nil { // the person's userscripts, on the pages they name
			for _, s := range q.a.userScripts() {
				if !s.Off && err == nil {
					err = b.call(ctx, mb.page.session, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": userScriptJS(s, false)}, nil)
				}
			}
		}
		if err == nil && m.ab != nil { // ads are not loaded at all
			mb.page.block = m.adBlocked
			err = b.call(ctx, mb.page.session, "Fetch.enable", map[string]any{"patterns": []map[string]any{{"urlPattern": "http*"}}}, nil)
		}
	}
	if err != nil {
		cancel()
		b.Close()
		return "", err
	}
	go func() { // a canceled job stops what the browser is doing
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
	m.br = mb
	return filepath.Base(p), nil
}

func (m *mirror) closeBrowser() {
	if m.br != nil {
		m.br.close.Do(func() {
			m.br.cancel()
			if m.br.b != nil {
				m.br.b.Close()
			}
			if alt := m.br.alt; alt != nil {
				alt.cancel()
				alt.b.Close()
			}
		})
	}
}

// browserLoad opens a page in the browser (the first page only once).
func (m *mirror) browserLoad(u *url.URL) (*browserPage, error) {
	mb := m.br
	mb.cmu.Lock()
	if p := mb.cache[keyOf(u)]; p != nil {
		delete(mb.cache, keyOf(u))
		mb.cmu.Unlock()
		return p, nil
	}
	mb.cmu.Unlock()
	picked := mb.live != nil
	if picked {
		// besides the page on screen, the pages chosen there, opened by the hidden browser
		if !m.picked[keyOf(u)] {
			return nil, errors.New("only the page that was on screen is saved")
		}
		if mb.alt == nil {
			return nil, errors.New("there is no hidden browser to open the chosen pages with")
		}
		mb = mb.alt
	}
	mb.pageMu.Lock()
	defer mb.pageMu.Unlock()
	ctx, cancel := context.WithTimeout(mb.ctx, 3*time.Minute)
	defer cancel()
	ref := m.refOf(u)
	if keyOf(u) == keyOf(m.root) {
		ref = ""
	}
	p, err := mb.page.load(ctx, u, ref, !m.noVideos)
	if err != nil {
		return nil, err
	}
	if picked && len(p.dom) > 0 { // saved as seen, like the page it was chosen on
		p.body = staticPage(p.dom)
	}
	// a page whose video only streams is kept as it looked: the video goes into it later
	if !m.noVideos && len(p.dom) > 0 && keyOf(u) == keyOf(m.root) && (youtubeID(u) != "" || streamsOnly(p)) {
		p.body = staticPage(p.dom)
	}
	if len(p.scripts) > 0 {
		m.mu.Lock()
		if m.asked == nil {
			m.asked, m.ranScripts = map[string][]*url.URL{}, map[string]bool{}
		}
		m.asked[keyOf(p.final)] = p.asked
		var first []string
		for _, n := range p.scripts {
			if !m.ranScripts[n] {
				m.ranScripts[n] = true
				first = append(first, n)
			}
		}
		m.mu.Unlock()
		for _, n := range first {
			m.q.set(m.j, func() { m.j.logf("userscript %q ran on %s", n, u.Host) })
		}
	}
	// what the page's players asked for: their videos, by the address they really used
	if !m.noVideos && len(p.media) > 0 && !isYouTube(u) {
		m.mu.Lock()
		if m.captured == nil {
			m.captured = map[string][]*url.URL{}
		}
		m.captured[keyOf(p.final)] = p.media
		if p.main != nil {
			if m.mains == nil {
				m.mains = map[string]string{}
			}
			m.mains[keyOf(p.final)] = keyOf(p.main)
		}
		for from, to := range p.moved {
			if m.moved == nil {
				m.moved = map[string]string{}
			}
			m.moved[from] = to
			if m.queued != nil {
				m.queued[from] = true // the unsigned address leads to the same file
			}
		}
		m.mu.Unlock()
	}
	return p, nil
}

// get fetches an address: directly, or in browser mode through the browser (a page is opened
// in its tab; anything else is downloaded by it). The answer looks like a direct one.
func (m *mirror) get(u *url.URL, page bool) (*http.Response, error) {
	if m.br == nil {
		return m.fetch(u)
	}
	if page {
		p, err := m.browserLoad(u)
		if err != nil {
			return nil, err
		}
		h := http.Header{}
		h.Set("Content-Type", firstNonEmpty(p.ctype, "text/html"))
		body := p.body
		if !m.noVideos {
			m.mu.Lock()
			if m.doms == nil {
				m.doms = map[string][]byte{}
			}
			m.doms[keyOf(p.final)] = p.dom
			m.mu.Unlock()
		}
		return &http.Response{StatusCode: p.status, Header: h, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: &http.Request{URL: p.final}}, nil
	}
	if m.br.live != nil {
		resp, err := m.br.live.fetch(m, u)
		// a file the window cannot read is asked for as a background download asks
		if m.br.alt == nil || (err == nil && resp.StatusCode < 400) {
			return resp, err
		}
		if resp != nil {
			resp.Body.Close()
		}
		return m.browserFile(m.br.alt, u)
	}
	return m.browserFile(m.br, u)
}

// browserFile downloads one file by a hidden browser.
func (m *mirror) browserFile(mb *mirrorBrowser, u *url.URL) (*http.Response, error) {
	ref := m.refOf(u)
	mb.ensureDownloadOrigin(ref)
	st, ct, final, body, err := mb.dl.browserGet(mb.ctx, u.String(), ref, m.maxBytes)
	if err != nil {
		return nil, err
	}
	fu, _ := url.Parse(final)
	if fu == nil {
		fu = u
	}
	h := http.Header{}
	h.Set("Content-Type", ct)
	size := int64(-1)
	if bb, ok := body.(*browserBody); ok {
		if size = bb.total; size < 0 && bb.done {
			size = int64(len(bb.buf))
		}
	}
	return &http.Response{StatusCode: st, Header: h, Body: body, ContentLength: size, Request: &http.Request{URL: fu}}, nil
}

// browserVideos: for a page opened in the browser, the videos its players used and the ones
// its finished page (after scripts) points at.
func (m *mirror) browserVideos(page *url.URL) []*url.URL {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]*url.URL(nil), m.captured[keyOf(page)]...)
	if d := m.doms[keyOf(page)]; d != nil {
		out = append(out, findVideoURLs(d, page)...)
		delete(m.doms, keyOf(page))
	}
	return out
}

// rootCheck: the first page answers first (directly, or opened in the browser and kept for
// the copy so it is not opened twice).
func (m *mirror) rootCheck(root *url.URL) (*http.Response, error) {
	resp, err := m.get(root, true)
	if err != nil || m.br == nil {
		return resp, err
	}
	// keep it: the copy's first page is this load (with its videos)
	if resp.StatusCode < 400 {
		b, _ := io.ReadAll(resp.Body)
		m.br.cmu.Lock()
		m.br.cache[keyOf(resp.Request.URL)] = &browserPage{status: resp.StatusCode, final: resp.Request.URL, body: b, ctype: resp.Header.Get("Content-Type"), moved: map[string]string{}}
		m.br.cmu.Unlock()
		resp.Body = io.NopCloser(bytes.NewReader(b))
		// the download tab sits on the site, so its requests carry the site's cookies and
		// a same-site referrer
		m.br.ensureDownloadOrigin(resp.Request.URL.String())
	}
	return resp, nil
}

// navigate opens an address in the tab and waits for it to load (no scrolling or seeking).
func (t *cdpTab) navigate(ctx context.Context, u *url.URL) error {
	t.mu.Lock()
	loaded := make(chan struct{})
	t.loaded = loaded
	t.mu.Unlock()
	if err := t.b.call(ctx, t.session, "Page.navigate", map[string]any{"url": u.String()}, nil); err != nil {
		return err
	}
	select {
	case <-loaded:
	case <-time.After(45 * time.Second):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// gate: what the page in the tab stopped at (webgate.go); nil when it is the page.
func (t *cdpTab) gate(ctx context.Context) *pageGate {
	var f gateFacts
	err := t.eval(ctx, gateFactsJS, &f)
	t.mu.Lock()
	if doc := t.reqs[t.docID]; doc != nil {
		f.Status, f.Mitigated = doc.status, doc.mitigated
	}
	t.mu.Unlock()
	if err != nil && !f.Mitigated {
		return nil // between two pages
	}
	return findGate(f)
}

func (t *cdpTab) hardGate(ctx context.Context) bool {
	g := t.gate(ctx)
	return g != nil && (g.Hard || t.anyGate)
}

// gateGrace: how long a check gets to let the browser through by itself. An age question or
// a consent wall never does.
func gateGrace(g *pageGate) time.Duration {
	if g.Kind == "age" || g.Kind == "consent" {
		return 2 * time.Second
	}
	return 30 * time.Second
}

// waitClear waits up to d for a check to let the browser through.
func (t *cdpTab) waitClear(ctx context.Context, d time.Duration) bool {
	end := time.Now().Add(d)
	clear := 0
	for time.Now().Before(end) && ctx.Err() == nil {
		time.Sleep(time.Second)
		if t.hardGate(ctx) {
			clear = 0
		} else if clear++; clear == 2 { // twice: not just the moment between two pages
			return true
		}
	}
	return false
}

// showWindow brings the browser on screen (for the person), or sends it off screen again.
func (t *cdpTab) showWindow(ctx context.Context, show bool) {
	var w struct {
		WindowID int `json:"windowId"`
	}
	if t.b.call(ctx, "", "Browser.getWindowForTarget", map[string]any{"targetId": t.target}, &w) != nil {
		return
	}
	t.b.call(ctx, "", "Browser.setWindowBounds", map[string]any{"windowId": w.WindowID, "bounds": map[string]any{"windowState": "normal"}}, nil)
	b := map[string]any{"left": -32000, "top": -32000}
	if show {
		b = map[string]any{"left": 80, "top": 60, "width": 1280, "height": 900}
	}
	t.b.call(ctx, "", "Browser.setWindowBounds", map[string]any{"windowId": w.WindowID, "bounds": b}, nil)
	if show {
		t.b.call(ctx, t.session, "Page.bringToFront", nil, nil)
	}
}

// testHumanHook stands in for the person in tests.
var testHumanHook func(t *cdpTab)

// askHuman: a page wants the person to prove they are human (a box to tick). It presents
// the challenged tab directly to the user who requested the backup inside Action Tunnel
// (live view + click/scroll/type forwarding, works even remotely or in headless mode), and
// when a local desktop window is available it brings that window on screen too. It waits up
// to 15 minutes for the person to pass the check. The kept profile remembers the pass, so
// the next backup of the site usually needs nothing.
func (m *mirror) askHuman(ctx context.Context, u *url.URL, g *pageGate) error {
	q, j := m.q, m.j
	baseCtx := ctx
	if m.br != nil && m.br.ctx != nil {
		baseCtx = m.br.ctx
	}
	hctx, hcancel := context.WithTimeout(baseCtx, 15*time.Minute)
	defer hcancel()
	msg := g.ask(u.Host)
	if g.Kind != "assist" && g.Kind != "signin" {
		msg += " Open it in Action Tunnel, answer it, and the backup carries on."
	}
	if m.br.b.window {
		msg = strings.Replace(msg, "in Action Tunnel,", "in Action Tunnel (or in the browser window on "+j.NodeName+"),", 1)
		m.br.page.showWindow(hctx, true)
	}
	registerHumanCheck(j.ID, j.Owner, m.br.page, u, j.NodeName)
	q.set(j, func() {
		j.Status, j.Current = "attention", msg
		j.Attention = &Attn{
			Msg:  msg,
			Kind: "human",
			URL:  u.String(),
			Node: j.Node,
			Gate: g.Kind,
		}
		if m.br.b.window {
			j.logf("%s needs a person (%s); waiting for you in Action Tunnel or in the browser window on %s", u.Host, g.Kind, j.NodeName)
		} else {
			j.logf("%s needs a person (%s); waiting for you in Action Tunnel", u.Host, g.Kind)
		}
	})
	if a := q.a; a != nil && j.Owner != "" {
		go a.raiseForClient([]string{j.Owner}, j.Client, "website_human", j.NodeName, "Website backup needs you", msg, "warn")
	}
	if testHumanHook != nil {
		go testHumanHook(m.br.page)
	}
	ok := false
	for hctx.Err() == nil && !ok { // cleared, or the person pressed Save this page
		if ok = humanContinued(j.ID); ok {
			break
		}
		if g.Kind == "assist" || g.Kind == "signin" { // only the person knows when it is done
			time.Sleep(300 * time.Millisecond)
			continue
		}
		ok = m.br.page.waitClear(hctx, 3*time.Second)
	}
	finishHumanCheck(j.ID, ok)
	if m.br.b.window {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		m.br.page.showWindow(sctx, false)
		scancel()
	}
	q.set(j, func() {
		j.Status, j.Attention = "running", nil
		if ok {
			j.logf("the page was let through; carrying on")
		}
	})
	if !ok {
		if baseCtx.Err() != nil {
			return baseCtx.Err()
		}
		return fmt.Errorf("%s was not answered within 15 minutes (%s)", u.Host, g.why(u.Host))
	}
	return nil
}
