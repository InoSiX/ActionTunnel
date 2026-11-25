package main

// ---------- Website backup (0.7.0) ----------
//
// A whole website saved so it opens and works from the saved copy: its pages, and
// everything they need — style sheets, scripts, pictures, fonts, videos and sound,
// including streamed video (HLS .m3u8 playlists and their pieces) and files on other
// servers such as CDNs. Links between the saved pages are changed to point at the saved
// files, so the copy works offline.
//
// It is a transfer job (mode "website"): the device that runs it (the Cluster Master
// unless chosen otherwise) downloads, and writes into the chosen folder on any device or
// storage connection. When the Cluster Master cannot reach the site, the app offers to run
// it again from the device the person is at.
//
// Saved websites are records of kind "website", so every device and app lists them.

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

type WebsiteRec struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Dst      string `json:"dst"`      // folder location
	Exec     string `json:"exec"`     // device that downloads; "" = the Cluster Master
	Depth    int    `json:"depth"`    // links followed from the first page
	MaxPages int    `json:"maxPages"` // pages at most
	MaxMB    int    `json:"maxMb"`    // everything at most
	Subs     bool   `json:"subs"`     // pages on subdomains count as the site
	Owner    string `json:"owner"`
	Created  int64  `json:"created"`
}

const mirrorUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 ActionTunnel-Backup"

type mirror struct {
	q        *JobQueue
	j        *Job
	root     *url.URL
	subs     bool
	depth    int
	maxPages int
	maxBytes int64
	dst      Store
	base     string // folder in dst
	cl       *http.Client
	mu       sync.Mutex
	local    map[string]string // url -> local path
	queued   map[string]bool
	pages    int
	bytes    int64
	failed   int
	lastErr  string
}

type mirrorItem struct {
	u     *url.URL
	depth int
	page  bool
}

// keyOf: a URL without its fragment, the way it is fetched.
func keyOf(u *url.URL) string {
	c := *u
	c.Fragment = ""
	return c.String()
}

var unsafeName = regexp.MustCompile(`[<>:"\\|?*\x00-\x1f]`)

// localPath: where a URL is saved, relative to the backup's folder: host/path, with
// index.html for folders and a short hash for query strings.
func (m *mirror) localPath(u *url.URL, ctype string) string {
	k := keyOf(u)
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.local[k]; ok {
		return p
	}
	p := u.EscapedPath()
	if dp, err := url.PathUnescape(p); err == nil {
		p = dp
	}
	if p == "" || strings.HasSuffix(p, "/") {
		p += "index.html"
	}
	ext := path.Ext(p)
	if ext == "" && strings.Contains(ctype, "html") {
		p += "/index.html"
		ext = ".html"
	}
	if u.RawQuery != "" {
		h := sha1.Sum([]byte(u.RawQuery))
		q := hex.EncodeToString(h[:])[:8]
		p = strings.TrimSuffix(p, ext) + "_" + q + ext
	}
	if ext == "" && ctype != "" {
		if exts, _ := mime.ExtensionsByType(strings.Split(ctype, ";")[0]); len(exts) > 0 {
			p += exts[0]
		}
	}
	host := u.Hostname()
	if u.Port() != "" {
		host += "_" + u.Port()
	}
	parts := []string{unsafeName.ReplaceAllString(host, "_")}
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
	lp := strings.Join(parts, "/")
	m.local[k] = lp
	return lp
}

// rel: the link from one saved file to another.
func rel(from, to string) string {
	f := strings.Split(path.Dir(from), "/")
	t := strings.Split(to, "/")
	i := 0
	for i < len(f) && i < len(t)-1 && f[i] == t[i] {
		i++
	}
	out := strings.Repeat("../", len(f)-i) + strings.Join(t[i:], "/")
	return (&url.URL{Path: out}).EscapedPath()
}

// inScope: a page of the site (followed), not only something a page uses.
func (m *mirror) inScope(u *url.URL) bool {
	h, r := strings.ToLower(u.Hostname()), strings.ToLower(m.root.Hostname())
	r = strings.TrimPrefix(r, "www.")
	h2 := strings.TrimPrefix(h, "www.")
	if h2 == r {
		return true
	}
	return m.subs && strings.HasSuffix(h, "."+r)
}

func (m *mirror) fetch(u *url.URL) (*http.Response, error) {
	req, _ := http.NewRequest("GET", u.String(), nil)
	req.Header.Set("User-Agent", mirrorUA)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en,*;q=0.5")
	req.Header.Set("Referer", m.root.String())
	return m.cl.Do(req)
}

var cssURL = regexp.MustCompile(`url\(\s*(['"]?)([^'")]+)(['"]?)\s*\)|@import\s+(['"])([^'"]+)(['"])`)

// rewriteCSS: url(...) and @import inside a style sheet point at saved files.
func (m *mirror) rewriteCSS(css string, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) string {
	return cssURL.ReplaceAllStringFunc(css, func(s string) string {
		sm := cssURL.FindStringSubmatch(s)
		ref, imp := sm[2], false
		if ref == "" {
			ref, imp = sm[5], true
		}
		if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "#") {
			return s
		}
		u, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return s
		}
		add(u, depth, false)
		l := rel(self, m.localPath(u, ""))
		if imp {
			return `@import "` + l + `"`
		}
		return `url("` + l + `")`
	})
}

// links in HTML that point at what the page needs (not followed as pages)
var assetAttrs = map[string][]string{
	"img": {"src", "srcset", "data-src", "data-srcset"}, "script": {"src"}, "source": {"src", "srcset", "data-src"}, "video": {"src", "poster", "data-src"},
	"audio": {"src"}, "track": {"src"}, "embed": {"src"}, "object": {"data"}, "input": {"src"}, "image": {"href", "xlink:href"}, "use": {"href", "xlink:href"},
}

func (m *mirror) rewriteHTML(body []byte, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) []byte {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return body
	}
	link := func(ref string, page bool) (string, bool) {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "javascript:") || strings.HasPrefix(ref, "mailto:") || strings.HasPrefix(ref, "tel:") {
			return "", false
		}
		u, err := base.Parse(ref)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return "", false
		}
		if page {
			if !m.inScope(u) || depth >= m.depth {
				// outside what is saved: keep a full link to the live site
				return u.String(), true
			}
			add(u, depth+1, true)
		} else {
			add(u, depth, false)
		}
		l := rel(self, m.localPath(u, map[bool]string{true: "text/html", false: ""}[page]))
		if u.Fragment != "" {
			l += "#" + u.Fragment
		}
		return l, true
	}
	srcset := func(v string) string {
		parts := strings.Split(v, ",")
		for i, p := range parts {
			f := strings.Fields(strings.TrimSpace(p))
			if len(f) == 0 {
				continue
			}
			if l, ok := link(f[0], false); ok {
				f[0] = l
			}
			parts[i] = strings.Join(f, " ")
		}
		return strings.Join(parts, ", ")
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			tag := n.Data
			for i, at := range n.Attr {
				k := strings.ToLower(at.Key)
				switch {
				case k == "style":
					n.Attr[i].Val = m.rewriteCSS(at.Val, base, self, depth, add)
				case k == "integrity": // the saved copy may differ (links changed), so the check would fail
					n.Attr[i].Val = ""
				case tag == "a" && k == "href", tag == "area" && k == "href", (tag == "iframe" || tag == "frame") && k == "src":
					if l, ok := link(at.Val, true); ok {
						n.Attr[i].Val = l
					}
				case tag == "link" && k == "href":
					relv := ""
					for _, a := range n.Attr {
						if strings.ToLower(a.Key) == "rel" {
							relv = strings.ToLower(a.Val)
						}
					}
					if strings.Contains(relv, "canonical") || strings.Contains(relv, "alternate") || strings.Contains(relv, "dns-prefetch") || strings.Contains(relv, "preconnect") {
						continue
					}
					if l, ok := link(at.Val, false); ok {
						n.Attr[i].Val = l
					}
				case tag == "meta" && k == "content":
					// og:image and similar point at pictures; keep them as they are
				default:
					for _, want := range assetAttrs[tag] {
						if k == want {
							if strings.Contains(k, "srcset") {
								n.Attr[i].Val = srcset(at.Val)
							} else if l, ok := link(at.Val, false); ok {
								n.Attr[i].Val = l
							}
						}
					}
				}
			}
			if tag == "style" && n.FirstChild != nil && n.FirstChild.Type == html.TextNode {
				n.FirstChild.Data = m.rewriteCSS(n.FirstChild.Data, base, self, depth, add)
			}
			if tag == "base" { // the saved copy has no base address
				for i := range n.Attr {
					if strings.ToLower(n.Attr[i].Key) == "href" {
						n.Attr[i].Val = "./"
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	var out bytes.Buffer
	html.Render(&out, doc)
	return out.Bytes()
}

// rewriteM3U8: an HLS playlist's pieces and sub-playlists are saved as well.
func (m *mirror) rewriteM3U8(body string, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) string {
	uriAttr := regexp.MustCompile(`URI="([^"]+)"`)
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			lines[i] = uriAttr.ReplaceAllStringFunc(l, func(s string) string {
				ref := uriAttr.FindStringSubmatch(s)[1]
				if u, err := base.Parse(ref); err == nil {
					add(u, depth, false)
					return `URI="` + rel(self, m.localPath(u, "")) + `"`
				}
				return s
			})
			continue
		}
		if u, err := base.Parse(t); err == nil {
			add(u, depth, false)
			lines[i] = rel(self, m.localPath(u, ""))
		}
	}
	return strings.Join(lines, "\n")
}

func (q *JobQueue) execWebsite(j *Job, dstStore Store, dst Loc, finish func(string, string)) {
	root, err := url.Parse(strings.TrimSpace(j.Src[0]))
	if err != nil || (root.Scheme != "http" && root.Scheme != "https") || root.Host == "" {
		finish("failed", "not a web address (it starts with http:// or https://)")
		return
	}
	jar, _ := cookiejar.New(nil)
	m := &mirror{q: q, j: j, root: root, subs: j.Subs, depth: max(0, min(20, j.Depth)), maxPages: max(1, min(20000, j.MaxPages)), maxBytes: int64(max(10, min(200000, j.MaxMB))) << 20,
		dst: dstStore, base: strings.Trim(dst.Path, "/"),
		cl: &http.Client{Jar: jar, Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 10 {
				return errors.New("too many redirects")
			}
			return nil
		}},
		local: map[string]string{}, queued: map[string]bool{}}
	folder := unsafeName.ReplaceAllString(root.Hostname(), "_") + " " + time.Now().Format("2006-01-02 1504")
	if m.base != "" {
		m.base += "/"
	}
	m.base += folder
	dstStore.Mkdir(m.base)
	// the first page answers first: a site that cannot be reached from here fails at once,
	// so the app can offer to try from another device
	resp, err := m.fetch(root)
	if err != nil {
		finish("failed", "could not reach "+root.Host+" from "+j.NodeName+": "+explainNetErr(err, root.Host).Error())
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		finish("failed", fmt.Sprintf("%s answered %d to %s (the site may refuse automatic downloads, or need a sign-in)", root.Host, resp.StatusCode, j.NodeName))
		return
	}
	if resp.Request != nil && resp.Request.URL != nil { // where it ended after redirects
		m.root = resp.Request.URL
	}
	work := []mirrorItem{}
	add := func(u *url.URL, d int, page bool) {
		k := keyOf(u)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.queued[k] {
			return
		}
		m.queued[k] = true
		work = append(work, mirrorItem{u: u, depth: d, page: page})
		q.set(j, func() { j.Files++ })
	}
	add(m.root, 0, true)
	q.set(j, func() {
		j.Status, j.Current = "running", m.root.String()
		j.logf("saving %s into %s", m.root, folder)
	})
	// pages and what they use, a few at a time
	const workers = 4
	var wg sync.WaitGroup
	next := make(chan mirrorItem)
	done := make(chan struct{})
	pending := 0
	var pmu sync.Mutex
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range next {
				m.one(it, add)
				pmu.Lock()
				pending--
				pmu.Unlock()
				select {
				case done <- struct{}{}:
				default:
				}
			}
		}()
	}
	for {
		if j.cancel {
			break
		}
		for j.pause && !j.cancel {
			q.set(j, func() { j.Status, j.Speed = "paused", 0 })
			time.Sleep(time.Second)
		}
		m.mu.Lock()
		var it *mirrorItem
		if len(work) > 0 && m.bytes < m.maxBytes {
			x := work[0]
			work = work[1:]
			it = &x
		}
		m.mu.Unlock()
		pmu.Lock()
		busy := pending
		pmu.Unlock()
		if it == nil {
			if busy == 0 {
				break
			}
			select {
			case <-done:
			case <-time.After(time.Second):
			}
			continue
		}
		if it.page {
			m.mu.Lock()
			over := m.pages >= m.maxPages
			if !over {
				m.pages++
			}
			m.mu.Unlock()
			if over {
				q.set(j, func() { j.Skipped++ })
				continue
			}
		}
		pmu.Lock()
		pending++
		pmu.Unlock()
		next <- *it
	}
	close(next)
	wg.Wait()
	// a page at the top that opens the saved site
	start := m.localPath(m.root, "text/html")
	redirect := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>%s (saved)</title><meta http-equiv="refresh" content="0; url=%s"><p>Saved by Action Tunnel on %s. <a href="%s">Open the saved %s</a>.</p>`,
		html.EscapeString(root.Host), rel(m.base+"/x", m.base+"/"+start), time.Now().Format("2 January 2006 15:04"), rel(m.base+"/x", m.base+"/"+start), html.EscapeString(root.Host))
	if w, err := dstStore.Create(m.base+"/Open "+unsafeName.ReplaceAllString(root.Hostname(), "_")+".html", 0); err == nil {
		w.Write([]byte(redirect))
		w.Close()
	}
	indexDirty.Store(true)
	if j.cancel {
		finish("canceled", "")
		return
	}
	m.mu.Lock()
	pages, failed, lastErr, total := m.pages, m.failed, m.lastErr, m.bytes
	m.mu.Unlock()
	q.set(j, func() { j.Total, j.Done = total, total; j.logf("%d pages, %s", pages, humanBytes(total)) })
	if pages <= 1 && failed > 0 && total == 0 {
		finish("failed", "nothing could be saved: "+lastErr)
		return
	}
	if failed > 0 {
		q.set(j, func() { j.logf("%d files could not be saved; last: %s", failed, lastErr) })
	}
	finish("done", "")
}

// one downloads one URL, rewrites it when it is a page, a style sheet or a playlist, and saves it.
func (m *mirror) one(it mirrorItem, add func(*url.URL, int, bool)) {
	q, j := m.q, m.j
	resp, err := m.fetch(it.u)
	if err != nil {
		m.mu.Lock()
		m.failed++
		m.lastErr = it.u.String() + ": " + err.Error()
		m.mu.Unlock()
		q.set(j, func() { j.Skipped++ })
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		m.mu.Lock()
		m.failed++
		m.lastErr = fmt.Sprintf("%s: %d", it.u, resp.StatusCode)
		m.mu.Unlock()
		q.set(j, func() { j.Skipped++ })
		return
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	// after a redirect, the page's own address is what its links are relative to
	base := it.u
	if resp.Request != nil && resp.Request.URL != nil {
		base = resp.Request.URL
	}
	lp := m.localPath(it.u, ct)
	self := m.base + "/" + lp
	isHTML := strings.Contains(ct, "text/html") || strings.Contains(ct, "xhtml")
	isCSS := strings.Contains(ct, "text/css") || strings.HasSuffix(strings.ToLower(it.u.Path), ".css")
	isM3U := strings.Contains(ct, "mpegurl") || strings.HasSuffix(strings.ToLower(it.u.Path), ".m3u8")
	q.set(j, func() { j.Current = it.u.String() })
	if isHTML || isCSS || isM3U {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		if err != nil {
			return
		}
		switch {
		case isHTML:
			body = m.rewriteHTML(body, base, lp, it.depth, add)
		case isCSS:
			body = []byte(m.rewriteCSS(string(body), base, lp, it.depth, add))
		case isM3U:
			body = []byte(m.rewriteM3U8(string(body), base, lp, it.depth, add))
		}
		m.save(self, bytes.NewReader(body))
		return
	}
	m.save(self, resp.Body)
}

func (m *mirror) save(p string, r io.Reader) {
	q, j := m.q, m.j
	m.dst.Mkdir(path.Dir(p))
	w, err := m.dst.Create(p, 0)
	if err != nil {
		m.mu.Lock()
		m.failed++
		m.lastErr = p + ": " + err.Error()
		m.mu.Unlock()
		return
	}
	n, err := io.CopyBuffer(w, io.LimitReader(r, m.maxBytes), make([]byte, 256<<10))
	cerr := w.Close()
	m.mu.Lock()
	m.bytes += n
	total := m.bytes
	if err == nil {
		err = cerr
	}
	if err != nil {
		m.failed++
		m.lastErr = p + ": " + err.Error()
	}
	m.mu.Unlock()
	q.set(j, func() { j.Done, j.Total = total, total; j.FilesDone++ })
}

// runWebsite checks the destination against the owner's rights and runs the download.
func (q *JobQueue) runWebsite(j *Job, gc *Ctx, auth func(target, method, p string) string, finish func(string, string)) {
	a := q.a
	dst, err := parseLoc(j.Dst)
	if err != nil {
		finish("failed", "bad destination")
		return
	}
	if err := a.fsAuth(gc, dst, true); err != nil {
		finish("failed", err.Error())
		return
	}
	if dst.Kind == "n" && dst.ID != a.node.NodeID {
		a.mu.Lock()
		on := a.isOnline(dst.ID)
		a.mu.Unlock()
		if !on && j.WakeDst {
			q.set(j, func() { j.Current = "Waking the destination" })
			if _, err := a.wakeNode(dst.ID); err == nil {
				a.waitOnline(dst.ID, 3*time.Minute)
			}
		}
	}
	a.hold(true)
	defer a.hold(false)
	st, err := a.openStore(dst, auth)
	if err != nil {
		finish("failed", "destination: "+err.Error())
		return
	}
	defer st.Close()
	q.set(j, func() { j.Status, j.Current = "running", "Opening "+j.Src[0] })
	q.execWebsite(j, st, dst, finish)
}

// ---------- saved websites ----------

func (a *App) hWebsites(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("website") {
		if x := decode[WebsiteRec](rr); x != nil && x.URL != "" {
			out = append(out, map[string]any{"id": rr.ID, "site": x})
		}
	}
	writeJSON(w, 200, map[string]any{"websites": out, "master": a.relayHolder()})
}

func (a *App) hWebsiteSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		WebsiteRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	spec := JobSpec{Mode: "website", Src: []string{in.URL}, Dst: in.Dst}
	if err := validSpec(&spec); err != nil {
		fail(w, 400, err.Error())
		return
	}
	in.URL = strings.TrimSpace(in.URL)
	if in.Name == "" {
		u, _ := url.Parse(in.URL)
		in.Name = u.Host
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.ID == "" {
		in.ID = "ws-" + randHex(6)
		in.Created = time.Now().Unix()
	}
	in.Owner = c.Name
	if err := a.sput(c, "website", in.ID, in.WebsiteRec, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hWebsiteDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.delSigned(w, c, "website", r.URL.Query().Get("id"))
}
