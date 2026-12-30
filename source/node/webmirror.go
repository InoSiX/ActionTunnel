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
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	// 0.9.3: videos the page's scripts and JSON point at are saved too, unless NoVideos;
	// streams keep only their best quality unless AllQualities
	NoVideos     bool `json:"noVideos,omitempty"`
	AllQualities bool `json:"allQualities,omitempty"`
	AllComments  bool `json:"allComments,omitempty"`
	// 0.9.4: download directly instead of through a hidden browser
	Direct bool `json:"direct,omitempty"`
	// ads and trackers on EasyList are left out, unless NoAdblock (adblock.go)
	NoAdblock bool   `json:"noAdblock,omitempty"`
	Owner     string `json:"owner"`
	Created   int64  `json:"created"`
}

// deviceMirrorUA builds the direct-download User-Agent using the downloading device's
// actual OS and CPU architecture instead of a hardcoded platform.
func deviceMirrorUA() string {
	var plat string
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "386" {
			plat = "Windows NT 10.0; WOW64"
		} else {
			plat = "Windows NT 10.0; Win64; x64"
		}
	case "darwin":
		plat = "Macintosh; Intel Mac OS X 10_15_7"
	default:
		switch runtime.GOARCH {
		case "arm64":
			plat = "X11; Linux aarch64"
		case "arm":
			plat = "X11; Linux armv7l"
		case "386":
			plat = "X11; Linux i686"
		default:
			plat = "X11; Linux x86_64"
		}
	}
	return "Mozilla/5.0 (" + plat + ") AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 ActionTunnel-Backup"
}

type mirror struct {
	asked      map[string][]*url.URL // by page: files its userscripts asked for
	ranScripts map[string]bool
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
	title    string // the first page's <title>
	// the browsing window's cookies, when yt-dlp may use this site's for a video
	signIn []*browseCookie
	// noSignIn: this download may not use a sign-in, so one that is needed can be offered.
	// A download that did not come from the browsing window has none either.
	noSignIn bool
	// pageLocal: where each page was saved; allComments: yt-dlp gets every comment
	pageLocal   map[string]string
	allComments bool
	// pages whose markup shows a video (videofetch.go)
	videoSigns map[string]bool
	// 0.9.3: videos found on pages, and the page each address was found on (its Referer)
	noVideos     bool
	allQualities bool
	videos       []*foundVideo
	videoIdx     map[string]int
	refs         map[string]string
	pieces       map[string]bool
	claims    map[string]*videoClaim // videos by length and start: one address downloads each
	same      map[string]*videoClaim // the local path another address would have had
	pageFiles []string               // saved pages, as local paths
	// 0.9.4: browser mode
	br       *mirrorBrowser
	brName   string
	captured map[string][]*url.URL // page -> videos its players asked for
	picked   map[string]bool       // pages chosen in the browsing window: saved and linked
	pickList []*url.URL
	moved    map[string]string     // redirected URL -> final signed URL seen by the browser
	mains    map[string]string     // page -> the video its own player plays (1.0.3)
	xfer     xferStats
	doms     map[string][]byte // page -> the page after its scripts ran
	// EasyList (nil: not blocking), what it blocked, and the copy's shared hiding rules
	ab       *adblock
	ads      map[string]bool
	cssOnce  sync.Once
	cssSaved bool
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// skip counts an item that was not saved, by reason, and keeps the last few for the page.
func (m *mirror) skip(u, reason string) {
	m.q.set(m.j, func() {
		j := m.j
		j.Skipped++
		if j.Reasons == nil {
			j.Reasons = map[string]int{}
		}
		j.Reasons[reason]++
		if u != "" {
			j.SkipLog = append(j.SkipLog, reason+" · "+u)
			if len(j.SkipLog) > 40 {
				j.SkipLog = j.SkipLog[len(j.SkipLog)-40:]
			}
		}
	})
}

// netReason: a short reason for a failed download.
func netReason(err error) string {
	e := strings.ToLower(err.Error())
	switch {
	case strings.Contains(e, "certificate") || strings.Contains(e, "x509"):
		return "certificate not trusted"
	case strings.Contains(e, "no such host"):
		return "server name not found"
	case strings.Contains(e, "timeout") || strings.Contains(e, "deadline"):
		return "timed out"
	case strings.Contains(e, "refused"):
		return "connection refused"
	case strings.Contains(e, "redirect"):
		return "too many redirects"
	}
	return "network error"
}

// linkRels: <link> tags whose files a page needs. Others (next, prev, amphtml, alternate,
// search...) point at other pages and are not downloaded: before 0.7.1 they were, which with
// "links to follow: 0" still went from page to page and counted thousands of files.
var linkRels = regexp.MustCompile(`stylesheet|icon|preload|modulepreload|manifest|image_src|mask-icon`)

type mirrorItem struct {
	u     *url.URL
	depth int
	page  bool
	class string // what it counts as in the progress (webprogress.go)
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
	// a saved file's type comes from its name: a style sheet at load.php or /css2 is refused
	// by the browser unless the name says .css
	if ctype == "text/css" && !strings.EqualFold(ext, ".css") {
		p += ".css"
		ext = ".css"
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

func derefInt(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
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
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", deviceMirrorUA())
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	// 0.9.3: the page that uses it, as a browser sends; a CDN often refuses video without it,
	// and players fetch streams from another server with an Origin header
	ref := m.refOf(u)
	req.Header.Set("Referer", ref)
	if r, err := url.Parse(ref); err == nil && r.Host != "" && !strings.EqualFold(r.Host, u.Host) && (videoKind(u) != "" || m.isVideoPiece(u)) {
		req.Header.Set("Origin", r.Scheme+"://"+r.Host)
	}
	return m.cl.Do(req)
}

var cssURL = regexp.MustCompile(`url\(\s*(['"]?)([^'")]+)(['"]?)\s*\)|@import\s+(['"])([^'"]+)(['"])`)

// rewriteCSS: url(...) and @import inside a style sheet point at saved files.
func (m *mirror) rewriteCSS(css string, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) string {
	add = m.withRef(add, base)
	idxs := cssURL.FindAllStringSubmatchIndex(css, -1)
	if len(idxs) == 0 {
		return css
	}
	var out strings.Builder
	out.Grow(len(css))
	pos := 0
	for _, sm := range idxs {
		out.WriteString(css[pos:sm[0]])
		s := css[sm[0]:sm[1]]
		ref, imp := "", false
		if sm[4] >= 0 && sm[5] > sm[4] {
			ref = css[sm[4]:sm[5]]
		} else if sm[10] >= 0 && sm[11] > sm[10] {
			ref, imp = css[sm[10]:sm[11]], true
		}
		if ref == "" || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "#") {
			out.WriteString(s)
			pos = sm[1]
			continue
		}
		u, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			out.WriteString(s)
			pos = sm[1]
			continue
		}
		typ := abImage // url(…) is a picture or a font
		if imp {
			typ = abStylesheet
		} else if p := strings.ToLower(u.Path); strings.Contains(p, ".woff") || strings.HasSuffix(p, ".ttf") || strings.HasSuffix(p, ".otf") {
			typ = abFont
		}
		if m.adBlocked(u, base, typ) {
			if imp {
				out.WriteString(`@import "data:text/css,"`)
			} else {
				out.WriteString(`url("data:,")`)
			}
			pos = sm[1]
			continue
		}
		add(u, depth, false)
		l := rel(self, m.localPath(u, map[bool]string{true: "text/css"}[imp]))
		if imp {
			out.WriteString(`@import "` + l + `"`)
		} else {
			out.WriteString(`url("` + l + `")`)
		}
		pos = sm[1]
	}
	out.WriteString(css[pos:])
	return out.String()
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
	add = m.withRef(add, base)
	link := func(ref string, page bool, typ int) (string, bool) {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "javascript:") || strings.HasPrefix(ref, "mailto:") || strings.HasPrefix(ref, "tel:") {
			return "", false
		}
		u, err := base.Parse(ref)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return "", false
		}
		if !page {
			// Follow redirects captured by the browser (e.g. /vfile/42.mp4 -> signed CDN URL)
			// so saved <video>/<source> tags point at the file that was actually downloaded.
			m.mu.Lock()
			for hops := 0; hops < 8 && m.moved != nil; hops++ {
				nxt := m.moved[keyOf(u)]
				if nxt == "" {
					nxt = m.moved[u.String()]
				}
				if nxt == "" {
					break
				}
				nu, nerr := url.Parse(nxt)
				if nerr != nil || (nu.Scheme != "http" && nu.Scheme != "https") || keyOf(nu) == keyOf(u) {
					break
				}
				u = nu
			}
			m.mu.Unlock()
		}
		vk := videoKind(u)
		if page && vk != "" && !m.noVideos { // a link straight to a video: saved, wherever it is
			page = false
			m.noteVideo(u, base, vk)
		}
		// an ad is neither saved nor left pointing at the ad server (a link a person would
		// click stays as it is)
		if !page && m.adBlocked(u, base, typ) {
			return "data:,", true
		}
		if page {
			if (!m.inScope(u) || depth >= m.depth) && !m.picked[keyOf(u)] {
				// outside what is saved: keep a full link to the live site
				return u.String(), true
			}
			add(u, depth+1, true)
		} else {
			add(u, depth, false)
		}
		ctype := ""
		if page {
			ctype = "text/html"
		} else if typ == abStylesheet { // a sheet read from disk needs .css on its name
			ctype = "text/css"
		}
		l := rel(self, m.localPath(u, ctype))
		if u.Fragment != "" {
			l += "#" + u.Fragment
		}
		return l, true
	}
	srcset := func(v string, typ int) string {
		parts := strings.Split(v, ",")
		kept := parts[:0]
		for _, p := range parts {
			f := strings.Fields(strings.TrimSpace(p))
			if len(f) == 0 {
				continue
			}
			if l, ok := link(f[0], false, typ); ok {
				if l == "data:," { // an ad: left out of the list
					continue
				}
				f[0] = l
			}
			kept = append(kept, strings.Join(f, " "))
		}
		return strings.Join(kept, ", ")
	}
	placed := map[*html.Node]*url.URL{}
	m.mu.Lock()
	capVids, mainVid := append([]*url.URL(nil), m.captured[keyOf(base)]...), m.mains[keyOf(base)]
	m.mu.Unlock()
	if !m.noVideos {
		if !isYouTube(base) && videoSign(doc) { // before the page is rewritten
			m.mu.Lock()
			if m.videoSigns == nil {
				m.videoSigns = map[string]bool{}
			}
			m.videoSigns[keyOf(base)] = true
			m.mu.Unlock()
		}
		if isYouTube(base) {
			capVids = nil // pieces of its stream: yt-dlp gets the video
		}
		placed = placeVideos(doc, capVids)
	}
	// 1.0.3: the original addresses, for Copy link in the saved copy
	orig := func(n *html.Node, key, ref string) {
		if u, err := base.Parse(strings.TrimSpace(ref)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			setAttr(n, key, u.String())
		}
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			tag := n.Data
			if tag == "html" {
				setAttr(n, "data-at-page", base.String())
			}
			promoteLazy(n)
			for i, at := range n.Attr {
				k := strings.ToLower(at.Key)
				switch {
				case k == "style":
					n.Attr[i].Val = m.rewriteCSS(at.Val, base, self, depth, add)
				case k == "integrity": // the saved copy may differ (links changed), so the check would fail
					n.Attr[i].Val = ""
				case k == "crossorigin": // the copy's files are its own: no cross-site rules apply
					n.Attr[i].Val = "anonymous"
				case tag == "a" && k == "href", tag == "area" && k == "href", (tag == "iframe" || tag == "frame") && k == "src":
					frame := tag == "iframe" || tag == "frame"
					if u, err := base.Parse(strings.TrimSpace(at.Val)); frame && err == nil && m.adBlocked(u, base, abSubdocument) {
						n.Attr[i].Val = "about:blank"
					} else if l, ok := link(at.Val, true, abSubdocument); ok {
						n.Attr[i].Val = l
						if tag != "iframe" && tag != "frame" {
							orig(n, "data-at-orig", at.Val)
						}
					}
				case tag == "link" && k == "href":
					relv := ""
					for _, a := range n.Attr {
						if strings.ToLower(a.Key) == "rel" {
							relv = strings.ToLower(a.Val)
						}
					}
					if !linkRels.MatchString(relv) || strings.Contains(relv, "alternate") {
						continue // another page (next, prev, amphtml, canonical...): left as a live link
					}
					if l, ok := link(at.Val, false, assetType(n, k)); ok {
						n.Attr[i].Val = l
					}
				case tag == "meta" && k == "content":
					// og:image and similar point at pictures; keep them as they are
				default:
					for _, want := range assetAttrs[tag] {
						if k == want {
							if (tag == "video" || tag == "source") && k != "poster" && !strings.Contains(k, "srcset") {
								if u, err := base.Parse(strings.TrimSpace(at.Val)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
									m.noteVideo(u, base, videoKind(u))
								}
							}
							if strings.Contains(k, "srcset") {
								n.Attr[i].Val = srcset(at.Val, assetType(n, k))
							} else if l, ok := link(at.Val, false, assetType(n, k)); ok {
								n.Attr[i].Val = l
								if k == "src" && l != "data:," && (tag == "img" || tag == "video" || tag == "source") {
									orig(n, "data-at-src", at.Val)
								}
							}
						}
					}
				}
			}
			if tag == "video" {
				// If a JS player left <video> empty or pointing at blob:, attach the captured local
				// video file: the page's own video to its player. A thumbnail's preview is left alone.
				if isBlob(getAttr(n, "src")) {
					setAttr(n, "src", "")
				}
				if cu := placed[n]; cu != nil {
					setAttr(n, "src", rel(self, m.localPath(cu, "")))
					setAttr(n, "data-at-src", cu.String())
					if keyOf(cu) == mainVid {
						setAttr(n, "data-at-main", "1")
					}
					if !hasAttr(n, "controls") {
						setAttr(n, "controls", "")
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
	m.hideAds(doc, base, self)
	var out bytes.Buffer
	html.Render(&out, doc)
	return out.Bytes()
}

var pictureExtRe = regexp.MustCompile(`(?i)\.(jpe?g|png|webp|gif|avif)(\?|#|$)`)

// promoteLazy: pictures a page's script loads later (lazy loading) get their address where
// the browser reads it, so a saved copy shows them without that script.
func promoteLazy(n *html.Node) {
	first := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(getAttr(n, k)); pictureExtRe.MatchString(v) {
				return v
			}
		}
		return ""
	}
	switch n.Data {
	case "video":
		if getAttr(n, "poster") == "" {
			if v := first("data-poster", "data-thumb", "data-thumbnail", "data-image", "data-original"); v != "" {
				setAttr(n, "poster", v)
			}
		}
	case "img":
		if s := strings.TrimSpace(getAttr(n, "src")); s == "" || strings.HasPrefix(s, "data:") {
			if v := first("data-src", "data-original", "data-lazy-src", "data-lazy", "data-thumb", "data-thumbnail", "data-thumb_url"); v != "" {
				setAttr(n, "src", v)
			}
		}
	default:
		if v := first("data-bg", "data-background", "data-background-image"); v != "" && !strings.ContainsAny(v, "\"'()\\ ") {
			st := strings.TrimRight(strings.TrimSpace(getAttr(n, "style")), ";")
			if !strings.Contains(st, "background") {
				setAttr(n, "style", strings.TrimPrefix(st+";background-image:url('"+v+"')", ";"))
			}
		}
	}
}

// rewriteM3U8: an HLS playlist's pieces and sub-playlists are saved as well.
func (m *mirror) rewriteM3U8(body string, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) string {
	add = m.asPiece(m.withRef(add, m.pageRef(base)))
	if !m.allQualities {
		body = bestHLSVariant(body)
	}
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

// dialAddrAllowed refuses loopback, unspecified, link-local (incl. 169.254.169.254)
// and multicast addresses; RFC1918 LAN and public addresses stay allowed.
// dialLoopbackForTests lets tests reach their own 127.0.0.1 servers; never set otherwise.
var dialLoopbackForTests atomic.Bool // atomic: a test's clean-up may run while its last fetch still dials

func dialAddrAllowed(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if dialLoopbackForTests.Load() && addr.IsLoopback() {
		return true
	}
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return false
	}
	return true
}

func safeDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("address not allowed")
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !dialAddrAllowed(addr) {
		return fmt.Errorf("address %s is not allowed", host)
	}
	return nil
}

func (q *JobQueue) execWebsite(j *Job, dstStore Store, dst Loc, finish func(string, string)) {
	root, err := url.Parse(strings.TrimSpace(j.Src[0]))
	if err != nil || (root.Scheme != "http" && root.Scheme != "https") || root.Host == "" {
		finish("failed", "not a web address (it starts with http:// or https://)")
		return
	}
	jar, _ := cookiejar.New(nil)
	m := &mirror{q: q, j: j, root: root, subs: j.Subs, noVideos: j.NoVideos, allQualities: j.AllQualities, allComments: j.AllComments, depth: max(0, min(20, derefInt(j.Depth, 0))), maxPages: max(1, min(20000, j.MaxPages)), maxBytes: int64(max(10, min(200000, j.MaxMB))) << 20,
		dst: dstStore, base: strings.Trim(dst.Path, "/"),
		cl: &http.Client{Jar: jar, Timeout: 10 * time.Minute, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, Control: safeDialControl}).DialContext, TLSHandshakeTimeout: 15 * time.Second,
			ResponseHeaderTimeout: 45 * time.Second, MaxIdleConnsPerHost: 8, IdleConnTimeout: 60 * time.Second, ForceAttemptHTTP2: true},
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				if len(via) > 10 {
					return errors.New("too many redirects")
				}
				if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
					return errors.New("redirect scheme not allowed")
				}
				return nil
			}},
		local: map[string]string{}, queued: map[string]bool{}, noSignIn: true}
	if !j.NoAdblock && q.a != nil {
		m.openAdblock(q.a)
	}
	folder := unsafeName.ReplaceAllString(root.Hostname(), "_") + " " + time.Now().Format("2006-01-02 1504")
	if m.base != "" {
		m.base += "/"
	}
	m.base += folder
	// 0.7.2: a destination that cannot be written fails at once with the reason, instead of
	// every page failing later with "no such file or directory" (the folder was never made)
	if err := dstStore.Mkdir(m.base); err != nil {
		finish("failed", "could not create the backup folder at the destination: "+writeHint(err))
		return
	}
	if w, err := dstStore.Create(m.base+"/.at-write-test", 0); err != nil {
		finish("failed", "could not write to the destination: "+writeHint(err))
		return
	} else {
		w.Close()
		dstStore.Remove(m.base + "/.at-write-test")
	}
	// the first page answers first: a site that cannot be reached from here fails at once,
	// so the app can offer to try from another device
	// 0.9.4: through a hidden browser unless asked not to (or the device has none)
	var captured *browseCapture
	if j.Capture != "" { // 1.0.7: a page sent from the browsing window
		if captured = takeCapture(j.Capture, j.Owner); captured == nil {
			finish("failed", "the page is no longer held (Action Tunnel restarted); press Download on it again")
			return
		}
		m.noSignIn = !captured.signIn
		if captured.signIn {
			m.signIn = captured.cooks
		}
	}
	if captured != nil {
		captured.attach(m)
		defer m.closeBrowser()
	} else if !j.Direct {
		if name, err := m.openBrowser(); err != nil {
			if j.Assist {
				finish("failed", "there is no window to open the page in on "+j.NodeName+": "+err.Error()+". Choose a Windows or Linux PC with Edge or Chrome in Download with")
				return
			}
			q.set(j, func() { j.logf("downloading directly: %v", err) })
		} else {
			defer m.closeBrowser()
			m.brName = name
			how := "an off-screen window"
			if !m.br.b.window {
				how = "headless: no one is signed in to show a window to"
			}
			q.set(j, func() { j.logf("downloading through %s (%s)", name, how) })
		}
	}
	if m.br == nil && q.a != nil {
		for _, s := range q.a.userScripts() {
			if !s.Off {
				q.set(j, func() { j.logf("userscripts run only in a download through a browser, not in this direct one") })
				break
			}
		}
	}
	resp, err := m.rootCheck(root)
	if err != nil {
		finish("failed", "could not reach "+root.Host+" from "+j.NodeName+": "+explainNetErr(err, root.Host).Error())
		return
	}
	// 1.0.3: a direct download that got a check instead of the page says so, and the app
	// offers the browser (which shows the check to the person)
	if m.br == nil {
		if g := pageCheck(resp); g != nil && g.Hard {
			resp.Body.Close()
			m.noteGate(g, root)
			finish("failed", g.why(root.Host)+". Open it in a visible browser to answer it and save the page.")
			return
		} else if g != nil {
			m.noteGate(g, root)
		}
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 && (youtubeID(root) == "" || m.noVideos) { // a refused YouTube page still gets its video
		if m.br == nil && (resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 429 || resp.StatusCode == 503) {
			m.noteGate(&pageGate{Kind: "refused", Hard: true}, root)
		}
		why := "the site may refuse automatic downloads, or need a sign-in"
		switch {
		case resp.StatusCode == 403 && m.br == nil:
			why = "try running this backup on a Windows or Linux machine with Edge or Chrome (choose one in Download with)"
		case resp.StatusCode == 403 && !m.br.b.window:
			why = "opened headless in " + m.brName + "; try running this backup on a Windows or Linux machine with a desktop browser"
		case resp.StatusCode == 403:
			why = "opened in " + m.brName + "; try running this backup on a Windows or Linux machine with a desktop browser, or check if a sign-in is required"
		case m.br != nil:
			why = "the first page, opened in " + m.brName + "; it may need a sign-in"
		case !j.Direct:
			why = "downloading directly, because this device has no Edge or Chrome to use; choose a Windows or Linux machine in Download with"
		}
		finish("failed", fmt.Sprintf("%s answered %d to %s (%s)", root.Host, resp.StatusCode, j.NodeName, why))
		return
	}
	// where it ended after redirects; YouTube sending a refused visitor to Google's "sorry" or
	// consent page leaves the address as asked, so its video is still tried and reported
	if resp.Request != nil && resp.Request.URL != nil && !(isYouTube(m.root) && !isYouTube(resp.Request.URL)) {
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
		class := m.classOf(u)
		m.xfer.of(class).waiting++
		work = append(work, mirrorItem{u: u, depth: d, page: page, class: class})
		q.set(j, func() { j.Files++ }) // found; FilesDone counts the saved ones
	}
	// what is done, the total and the speed, every second (0.7.1; as the bytes arrive since 1.0.3)
	rateStop := make(chan struct{})
	var rateOnce sync.Once
	stopRate := func() { rateOnce.Do(func() { close(rateStop) }) }
	go m.watchProgress(rateStop)
	defer stopRate()
	add(m.root, 0, true)
	for _, u := range m.pickList {
		add(u, 1, true)
	}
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
		if q.isCanceled(j) {
			break
		}
		for q.isPaused(j) && !q.isCanceled(j) {
			q.set(j, func() { j.Status, j.Speed = "paused", 0 })
			time.Sleep(time.Second)
		}
		m.mu.Lock()
		var it *mirrorItem
		if len(work) > 0 && m.bytes >= m.maxBytes { // the size limit: what is left is not saved
			left := len(work)
			work = nil
			for _, c := range m.xfer.class {
				c.waiting = 0
			}
			m.mu.Unlock()
			for k := 0; k < left; k++ {
				m.skip("", "size limit reached")
			}
			m.mu.Lock()
		}
		if len(work) > 0 {
			x := work[0]
			work = work[1:]
			it = &x
			m.xfer.of(x.class).waiting--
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
				m.skip(it.u.String(), "page limit reached")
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
	m.closeBrowser() // every page is captured: its tabs and the window go now, not after joining videos
	m.linkSameVideos()
	// 0.9.3: the videos found, on a page of their own, and streams joined into .mp4 files
	nVideos := 0
	if !q.isCanceled(j) {
		ff := ""
		if !m.noVideos {
			ff = q.a.ffmpegPath()
		}
		nVideos = m.finishVideos(ff)
	}
	stopRate()
	start := m.localPath(m.root, "text/html")
	// a page with a video that was not offered as a plain file: yt-dlp is asked
	if !q.isCanceled(j) && !m.noVideos && q.a != nil {
		player, n, note := m.fallbackVideos(q.a.dir, start)
		if player != "" {
			start = player
		}
		if n > 0 {
			nVideos = m.finishVideos("")
		}
		q.set(j, func() {
			j.Note, j.Current, j.Speed, j.TotalEst = note, "", 0, false
			if n > 0 {
				m.mu.Lock()
				j.Total, j.Done = m.bytes, m.bytes
				m.mu.Unlock()
				j.logf("%d videos saved with yt-dlp", n)
			}
		})
	}
	indexDirty.Store(true)
	if q.isCanceled(j) {
		finish("canceled", "")
		return
	}
	m.mu.Lock()
	pages, failed, lastErr, total, nAds := m.pages, m.failed, m.lastErr, m.bytes, len(m.ads)
	m.mu.Unlock()
	q.set(j, func() {
		j.Total, j.Done, j.TotalEst, j.Speed, j.Phase = total, total, false, 0, ""
		j.logf("%d pages, %s", pages, humanBytes(total))
		if nAds > 0 {
			j.logf("%d ad and tracker addresses blocked", nAds)
		}
		if nVideos > 0 {
			j.logf("%d videos (listed on Videos.html in the copy)", nVideos)
		}
	})
	if total == 0 && failed > 0 {
		why := lastErr
		q.mu.Lock()
		top, n := "", 0
		for r, c := range j.Reasons {
			if c > n {
				top, n = r, c
			}
		}
		q.mu.Unlock()
		if top != "" {
			why = fmt.Sprintf("%s (%d items); last: %s", top, n, lastErr)
		}
		finish("failed", "nothing could be saved: "+why)
		return
	}
	if failed > 0 {
		q.set(j, func() { j.logf("%d files could not be saved; last: %s", failed, lastErr) })
	}
	m.listCopy(dstStore, dst, start, nVideos)
	finish("done", "")
}

// listCopy writes the page at the top that opens the copy and lists it for the offline viewer.
func (m *mirror) listCopy(dstStore Store, dst Loc, start string, nVideos int) {
	q, j, root := m.q, m.j, m.root
	// a page at the top that opens the saved site
	redirect := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><title>%s (saved)</title><meta http-equiv="refresh" content="0; url=%s"><p>Saved by Action Tunnel on %s. <a href="%s">Open the saved %s</a>.</p>`,
		html.EscapeString(root.Host), rel(m.base+"/x", m.base+"/"+start), time.Now().Format("2 January 2006 15:04"), rel(m.base+"/x", m.base+"/"+start), html.EscapeString(root.Host))
	if w, err := dstStore.Create(m.base+"/Open "+unsafeName.ReplaceAllString(root.Hostname(), "_")+".html", 0); err == nil {
		w.Write([]byte(redirect))
		w.Close()
	}
	// the saved copy, for the offline viewer on every device (0.7.1)
	if a := q.a; a != nil {
		m.mu.Lock()
		total := m.bytes
		title := m.title
		m.mu.Unlock()
		if title == "" {
			title = root.Host
		}
		files, _ := func() (int, int) { q.mu.Lock(); defer q.mu.Unlock(); return j.FilesDone, 0 }()
		wc := WebCopy{Website: j.Website, Title: title, URL: root.String(), Loc: dst.Root() + "/" + m.base, Start: start, Saved: time.Now().Unix(), Files: files, Bytes: total, Node: j.Node, Videos: nVideos}
		a.mu.Lock()
		if err := a.recPut("webcopy", j.ID, wc, false, "", nil); err != nil {
			q.set(j, func() { j.logf("the saved copy could not be listed: %v", err) })
		}
		a.mu.Unlock()
	}
}

// videoClaim: a video file being downloaded, or saved, that other addresses may turn out to be.
type videoClaim struct {
	done    chan struct{} // closed when the download ended
	ok      bool          // it was saved (read after done)
	url, lp string
}

// videoFingerprint: the length and the start of a video file, or "" when the answer is not one
// that can be told apart so. The bytes read are put back.
func (m *mirror) videoFingerprint(it mirrorItem, resp *http.Response) string {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if it.page || resp.ContentLength < 1<<20 || (videoKind(it.u) != "file" && !strings.HasPrefix(ct, "video/")) || m.isVideoPiece(it.u) {
		return ""
	}
	head := make([]byte, 256<<10)
	n, err := io.ReadFull(resp.Body, head)
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head[:n]), resp.Body), resp.Body}
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %x", resp.ContentLength, sha1.Sum(head))
}

func (m *mirror) claimVideo(key string) (*videoClaim, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.claims[key]; c != nil {
		return c, false
	}
	if m.claims == nil {
		m.claims = map[string]*videoClaim{}
	}
	c := &videoClaim{done: make(chan struct{})}
	m.claims[key] = c
	return c, true
}

func (m *mirror) releaseVideo(key string, c *videoClaim) {
	m.mu.Lock()
	if !c.ok {
		delete(m.claims, key)
	}
	m.mu.Unlock()
	close(c.done)
}

// sameVideo notes that u is the video already saved.
func (m *mirror) sameVideo(u *url.URL, c *videoClaim) {
	alias := m.localPath(u, "")
	m.mu.Lock()
	if m.same == nil {
		m.same = map[string]*videoClaim{}
	}
	m.same[alias] = c
	for page, main := range m.mains {
		if main == keyOf(u) {
			m.mains[page] = c.url
		}
	}
	m.mu.Unlock()
	m.q.set(m.j, func() {
		m.j.Files--
		m.j.logf("%s is the same video as %s: downloaded once", path.Base(alias), path.Base(c.lp))
	})
}

// linkSameVideos points the saved pages' links to a second address of a video at the one file.
func (m *mirror) linkSameVideos() {
	if len(m.same) == 0 {
		return
	}
	for _, lp := range m.pageFiles {
		r, err := m.dst.Open(m.base+"/"+lp, 0)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			continue
		}
		out := string(b)
		for alias, c := range m.same {
			from, to := rel(lp, alias), rel(lp, c.lp)
			for _, end := range []string{`"`, `#`} {
				out = strings.ReplaceAll(out, `"`+html.EscapeString(from)+end, `"`+html.EscapeString(to)+end)
			}
		}
		if out != string(b) {
			if w, err := m.dst.Create(m.base+"/"+lp, 0); err == nil {
				io.WriteString(w, out)
				w.Close()
			}
		}
	}
}

// pageCheck reads a direct answer's page and says whether it is a check instead (the body
// can still be read afterwards).
func pageCheck(resp *http.Response) *pageGate {
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); !strings.Contains(ct, "html") && ct != "" {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	rest := resp.Body
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b), rest), rest}
	if err != nil {
		return nil
	}
	return findGate(htmlFacts(b, resp.StatusCode, resp.Header))
}

// one downloads one URL, rewrites it when it is a page, a style sheet or a playlist, and saves it.
func (m *mirror) one(it mirrorItem, add func(*url.URL, int, bool)) {
	q, j := m.q, m.j
	if q.isCanceled(j) {
		return
	}
	xi := m.beginItem(it.u)
	defer func() { m.endItem(xi, 0) }()
	resp, err := m.get(it.u, it.page)
	if err != nil {
		m.mu.Lock()
		m.failed++
		m.lastErr = it.u.String() + ": " + err.Error()
		m.mu.Unlock()
		m.skip(it.u.String(), netReason(err))
		return
	}
	defer resp.Body.Close()
	if (resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 410) && !m.noVideos && (m.isNotedVideo(it.u) || videoKind(it.u) != "") {
		// 0.9.3: a signed video link that ran out while waiting its turn: the page gives a new one
		// (in browser mode, reloading the page runs the play+seek CDN script again)
		if f := m.freshLink(it.u); f != nil {
			if r2, err := m.get(f, false); err == nil {
				if r2.StatusCode < 400 {
					resp = r2
					defer r2.Body.Close()
				} else {
					r2.Body.Close()
				}
			}
		}
	}
	if it.page && m.br == nil {
		if g := pageCheck(resp); g != nil {
			m.noteGate(g, it.u)
			if g.Hard { // the check is not the page: not saved as if it were
				m.mu.Lock()
				m.failed++
				m.lastErr = it.u.String() + ": " + g.why(it.u.Host)
				m.mu.Unlock()
				m.skip(it.u.String(), "a verification page instead of the page (open it in a visible browser)")
				return
			}
		}
	}
	if resp.StatusCode >= 400 {
		m.mu.Lock()
		m.failed++
		m.lastErr = fmt.Sprintf("%s: %d", it.u, resp.StatusCode)
		m.mu.Unlock()
		why := fmt.Sprintf("server answered %d", resp.StatusCode)
		switch resp.StatusCode {
		case 401:
			why += " (refused: sign-in needed)"
		case 403:
			if m.br == nil {
				why += " (blocked: try running this backup on a Windows or Linux machine with Edge or Chrome)"
			} else {
				why += " (blocked: try running this backup on a Windows or Linux machine with a desktop browser, or check if sign-in is needed)"
			}
		case 404, 410:
			why += " (not found)"
		case 429:
			why += " (too many requests)"
		}
		m.skip(it.u.String(), why)
		return
	}
	// one video often has several addresses (two signed links and a plain one): it is downloaded once
	var claim *videoClaim
	if key := m.videoFingerprint(it, resp); key != "" {
		c, mine := m.claimVideo(key)
		if !mine {
			resp.Body.Close()
			m.endItem(xi, 0)
			<-c.done
			if !c.ok { // the other download failed: this address gets its own try
				m.one(it, add)
				return
			}
			m.sameVideo(it.u, c)
			return
		}
		claim = c
		defer m.releaseVideo(key, c)
	}
	if resp.ContentLength > 0 {
		m.mu.Lock()
		xi.total = resp.ContentLength
		m.mu.Unlock()
	}
	in := &itemReader{m: m, it: xi, r: resp.Body}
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
	isMPD := strings.Contains(ct, "dash+xml") || strings.HasSuffix(strings.ToLower(it.u.Path), ".mpd")
	q.set(j, func() { j.Current = it.u.String() })
	depth := it.depth
	if isHTML && !it.page {
		// a web page reached as a file (a frame, a link tag): it counts as a page, and the
		// pages it links to are not followed from it
		m.mu.Lock()
		over := m.pages >= m.maxPages
		if !over {
			m.pages++
		}
		m.mu.Unlock()
		if over {
			m.skip(it.u.String(), "page limit reached")
			return
		}
		depth = m.depth
	}
	if isHTML || isCSS || isM3U || isMPD {
		body, err := io.ReadAll(io.LimitReader(in, 64<<20))
		m.endItem(xi, int64(len(body)))
		if err != nil {
			m.skip(it.u.String(), netReason(err))
			return
		}
		if isHTML && keyOf(it.u) == keyOf(m.root) {
			if t := titleRe.FindSubmatch(body); t != nil {
				m.mu.Lock()
				m.title = strings.Join(strings.Fields(html.UnescapeString(string(t[1]))), " ")
				m.mu.Unlock()
			}
		}
		switch {
		case isHTML:
			if !m.noVideos {
				m.scanVideos(body, base, depth, m.withRef(add, base))
				if m.br != nil { // what the browser saw the page and its players use
					m.noteVideos(m.browserVideos(base), base, depth, m.withRef(add, base))
				}
			}
			m.mu.Lock()
			asked := m.asked[keyOf(base)]
			m.mu.Unlock()
			for _, u := range asked {
				if k := videoKind(u); k != "" {
					m.noteVideo(u, base, k)
				}
				m.withRef(add, base)(u, depth, false)
			}
			if it.page {
				m.mu.Lock()
				if m.pageLocal == nil {
					m.pageLocal = map[string]string{}
				}
				m.pageLocal[keyOf(it.u)] = lp
				m.mu.Unlock()
			}
			body = m.rewriteHTML(body, base, lp, depth, add)
		case isCSS:
			body = []byte(m.rewriteCSS(string(body), base, lp, depth, add))
		case isM3U:
			body = []byte(m.rewriteM3U8(string(body), base, lp, depth, add))
		case isMPD:
			body = m.rewriteMPD(body, base, lp, depth, add)
		}
		if m.save(self, bytes.NewReader(body)) {
			m.videoSaved(it.u, lp, ct)
			if isHTML {
				m.mu.Lock()
				m.pageFiles = append(m.pageFiles, lp)
				m.mu.Unlock()
			}
		}
		return
	}
	var resume func(int64) (io.ReadCloser, error)
	if m.br == nil && !m.noVideos && (strings.HasPrefix(ct, "video/") || m.isNotedVideo(it.u)) && resp.ContentLength > 0 {
		// 0.9.3: a long video whose connection breaks carries on from where it stopped
		final, size := base, resp.ContentLength
		resume = func(off int64) (io.ReadCloser, error) {
			rc, err := m.fetchRange(final, it.u, off, size)
			if err != nil {
				return nil, err
			}
			return &itemReadCloser{itemReader{m: m, it: xi, r: rc}, rc}, nil
		}
	}
	if m.saveResume(self, in, resume) {
		m.videoSaved(it.u, lp, ct)
		if claim != nil {
			claim.url, claim.lp, claim.ok = keyOf(it.u), lp, true
		}
	}
}

func (m *mirror) save(p string, r io.Reader) bool { return m.saveResume(p, r, nil) }

// saveResume saves like save; when the download breaks off part way and resume is given
// (a video), it asks the server for the rest (a byte range) and carries on, up to 5 times (0.9.3).
func (m *mirror) saveResume(p string, r io.Reader, resume func(off int64) (io.ReadCloser, error)) bool {
	q, j := m.q, m.j
	merr := m.dst.Mkdir(path.Dir(p))
	w, err := m.dst.Create(p, 0)
	if err != nil && merr != nil {
		err = merr // the folder could not be made: that is the real reason
	}
	if err != nil {
		err = errors.New(writeHint(err))
		m.mu.Lock()
		m.failed++
		m.lastErr = p + ": " + err.Error()
		m.mu.Unlock()
		m.skip(p, "could not write to the destination: "+err.Error())
		return false
	}
	buf := make([]byte, 256<<10)
	tr := &readTrack{r: r}
	n, err := io.CopyBuffer(w, io.LimitReader(tr, m.maxBytes), buf)
	cerr := w.Close()
	for try := 0; err != nil && cerr == nil && resume != nil && try < 5 && !q.isCanceled(j) && tr.err != nil; try++ {
		time.Sleep(time.Duration(try+1) * time.Second)
		rc, rerr := resume(n)
		if rerr != nil {
			continue
		}
		w2, werr := m.dst.Create(p, n)
		if werr != nil {
			rc.Close()
			break
		}
		var n2 int64
		tr = &readTrack{r: rc}
		n2, err = io.CopyBuffer(w2, io.LimitReader(tr, m.maxBytes-n), buf)
		cerr = w2.Close()
		rc.Close()
		n += n2
		if err == nil {
			q.set(j, func() { j.logf("resumed %s after the connection broke", p) })
		}
	}
	m.mu.Lock()
	m.bytes += n
	if in, ok := r.(*itemReader); ok {
		m.endItemLocked(in.it, n)
	}
	if err == nil {
		err = cerr
	}
	if err != nil {
		m.failed++
		m.lastErr = p + ": " + err.Error()
	}
	m.mu.Unlock()
	if err != nil {
		m.skip(p, "could not write to the destination: "+err.Error())
		return false
	}
	q.set(j, func() { j.FilesDone++ })
	return true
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
			stop := make(chan struct{})
			defer close(stop)
			go a.keepWoken(dst.ID, stop)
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
		if x := decode[WebsiteRec](rr); x != nil && x.URL != "" && ownWebsite(c, x) {
			out = append(out, map[string]any{"id": rr.ID, "site": x})
		}
	}
	writeJSON(w, 200, map[string]any{"websites": out, "master": a.roleHolder("websites")})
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
	if old := decode[WebsiteRec](a.recGet("website", in.ID)); old != nil {
		if !ownWebsite(c, old) {
			fail(w, 403, errOthersBackup.Error())
			return
		}
		in.Owner = old.Owner
	}
	if err := a.sput(c, "website", in.ID, in.WebsiteRec, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hWebsiteDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	mine := ownWebsite(c, decode[WebsiteRec](a.recGet("website", r.URL.Query().Get("id"))))
	a.mu.Unlock()
	if !mine {
		fail(w, 403, errOthersBackup.Error())
		return
	}
	a.delSigned(w, c, "website", r.URL.Query().Get("id"))
}

// ---------- saved copies and the offline viewer (0.7.1) ----------

// WebCopy is one finished website backup: where its files are and the page that opens it.
type WebCopy struct {
	Website        string              `json:"website"`
	Title          string              `json:"title"`
	URL            string              `json:"url"`
	Loc            string              `json:"loc"`   // the copy's folder (a location)
	Start          string              `json:"start"` // the first page, relative to Loc
	Saved          int64               `json:"saved"`
	Files          int                 `json:"files"`
	Bytes          int64               `json:"bytes"`
	Node           string              `json:"node"`                     // the device that downloaded it
	Videos         int                 `json:"videos,omitempty"`         // videos found and saved (0.9.3), listed on Videos.html
	Hidden         map[string][]string `json:"hidden,omitempty"`         // saved CSS selectors removed by the user, keyed by page path
	BlockedScripts []string            `json:"blockedScripts,omitempty"` // script IDs ("src:...", "inline:...", "host:...") disabled in viewer
	AllowPopups    bool                `json:"allowPopups,omitempty"`    // allow popups/modals in the viewer sandbox (false by default)
}

func (a *App) hWebCopies(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("webcopy") {
		x := decode[WebCopy](rr)
		if x == nil || x.Loc == "" || !a.ownCopyLocked(c, x) {
			continue
		}
		if l, err := parseLoc(x.Loc); err != nil || a.fsAuthLocked(c, l) != nil {
			continue
		}
		out = append(out, map[string]any{"id": rr.ID, "copy": x})
	}
	writeJSON(w, 200, map[string]any{"copies": out})
}

func (a *App) hWebCopyDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	x := decode[WebCopy](a.recGet("webcopy", id))
	if x != nil && x.Loc != "" {
		if l, err := parseLoc(x.Loc); err == nil && a.fsAuthLocked(c, l) != nil {
			a.mu.Unlock()
			fail(w, 403, "no permission for that folder")
			return
		}
	}
	var err error
	if x != nil {
		err = a.sput(c, "webcopy", id, struct{}{}, true)
	}
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// The viewer reads a copy through /webcopy/<ticket>/<path>. The page is a stranger's website,
// so it is served sandboxed (no access to Action Tunnel's cookies or storage) and the ticket,
// not the session cookie, opens it: read-only, this one folder, for 12 hours. Any device in the
// cluster can check a ticket (the cluster key signs it) and passes the request on to the device
// that holds the files.
type webTicket struct {
	ID string `json:"id,omitempty"` // webcopy record ID (for persisted hidden elements)
	L  string `json:"l"`            // the copy's folder
	U  string `json:"u"`
	E  int64  `json:"e"`
}

func (a *App) webTicketMAC(b []byte) string {
	a.mu.Lock()
	k := a.node.SiteKey
	a.mu.Unlock()
	h := hmac.New(sha256.New, append([]byte("webcopy|"), k...))
	h.Write(b)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (a *App) hWebCopyOpen(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	x := decode[WebCopy](a.recGet("webcopy", in.ID))
	var err error
	if x == nil {
		err = errors.New("this saved copy is no longer listed")
	} else if l, e := parseLoc(x.Loc); e != nil {
		err = e
	} else {
		err = a.fsAuthLocked(c, l)
	}
	a.mu.Unlock()
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	b, _ := json.Marshal(webTicket{ID: in.ID, L: x.Loc, U: c.Name, E: time.Now().Add(12 * time.Hour).Unix()})
	t := base64.RawURLEncoding.EncodeToString(b) + "." + a.webTicketMAC(b)
	p := []string{}
	for _, s := range strings.Split(x.Start, "/") {
		p = append(p, url.PathEscape(s))
	}
	a.webViewHere(c, t, x.Loc)
	writeJSON(w, 200, map[string]any{
		"url":            "/webcopy/" + t + "/" + strings.Join(p, "/"),
		"title":          x.Title,
		"hidden":         x.Hidden,
		"blockedScripts": x.BlockedScripts,
		"allowPopups":    x.AllowPopups,
	})
}

// POST /api/webcopies/scripts updates persisted script-blocking rules and popup policy for a
// saved website copy (non-destructive: saved JS files stay intact on disk).
func (a *App) hWebCopyScripts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID             string   `json:"id"`
		Action         string   `json:"action"` // toggle, set, popups
		ScriptID       string   `json:"scriptId"`
		Blocked        bool     `json:"blocked"`
		BlockedScripts []string `json:"blockedScripts"`
		AllowPopups    bool     `json:"allowPopups"`
	}
	if !readJSON(w, r, &in) || in.ID == "" {
		fail(w, 400, "missing copy id")
		return
	}
	a.mu.Lock()
	x := decode[WebCopy](a.recGet("webcopy", in.ID))
	if x == nil {
		a.mu.Unlock()
		fail(w, 404, "saved copy not found")
		return
	}
	if l, err := parseLoc(x.Loc); err != nil || a.fsAuthLocked(c, l) != nil {
		a.mu.Unlock()
		fail(w, 403, "no permission for that folder")
		return
	}
	switch in.Action {
	case "toggle":
		id := strings.TrimSpace(in.ScriptID)
		if !validScriptBlockID(id) {
			a.mu.Unlock()
			fail(w, 400, "invalid script id")
			return
		}
		out := make([]string, 0, len(x.BlockedScripts)+1)
		seen := false
		for _, v := range x.BlockedScripts {
			if v == id {
				if in.Blocked && !seen {
					out = append(out, v)
					seen = true
				}
				continue
			}
			out = append(out, v)
		}
		if in.Blocked && !seen {
			if len(out) >= 500 {
				a.mu.Unlock()
				fail(w, 400, "too many blocked scripts")
				return
			}
			out = append(out, id)
		}
		x.BlockedScripts = out
	case "set":
		out := make([]string, 0, len(in.BlockedScripts))
		seen := map[string]bool{}
		for _, raw := range in.BlockedScripts {
			id := strings.TrimSpace(raw)
			if !validScriptBlockID(id) || seen[id] {
				continue
			}
			if len(out) >= 500 {
				break
			}
			seen[id] = true
			out = append(out, id)
		}
		x.BlockedScripts = out
	case "popups":
		x.AllowPopups = in.AllowPopups
	default:
		a.mu.Unlock()
		fail(w, 400, "unknown action")
		return
	}
	err := a.sput(c, "webcopy", in.ID, *x, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"blockedScripts": x.BlockedScripts,
		"allowPopups":    x.AllowPopups,
	})
}

// copyTreeNode represents a folder or file inside a saved website copy with rolled-up size.
type copyTreeNode struct {
	Name  string          `json:"name"`
	Path  string          `json:"path"`
	Dir   bool            `json:"dir,omitempty"`
	Size  int64           `json:"size"`
	Files int             `json:"files"`
	Kids  []*copyTreeNode `json:"kids,omitempty"`
}

func walkCopyTree(st Store, base, relPath string, depth int, count *int, truncated *bool) *copyTreeNode {
	node := &copyTreeNode{Name: path.Base(relPath), Path: relPath, Dir: true}
	if relPath == "" {
		node.Name = path.Base(base)
		if node.Name == "" || node.Name == "." || node.Name == "/" {
			node.Name = "Saved copy"
		}
	}
	if depth > 20 || *count >= 10000 {
		*truncated = true
		return node
	}
	full := cleanRel(base)
	if relPath != "" {
		full = cleanRel(base + "/" + relPath)
	}
	ents, err := st.List(full)
	if err != nil {
		return node
	}
	for _, e := range ents {
		if e.Name == "" || e.Name == "." || e.Name == ".." {
			continue
		}
		if *count >= 10000 {
			*truncated = true
			break
		}
		*count++
		childRel := e.Name
		if relPath != "" {
			childRel = relPath + "/" + e.Name
		}
		if e.Dir {
			ch := walkCopyTree(st, base, childRel, depth+1, count, truncated)
			node.Size += ch.Size
			node.Files += ch.Files
			node.Kids = append(node.Kids, ch)
		} else {
			node.Size += e.Size
			node.Files++
			node.Kids = append(node.Kids, &copyTreeNode{
				Name:  e.Name,
				Path:  childRel,
				Size:  e.Size,
				Files: 1,
			})
		}
	}
	sort.Slice(node.Kids, func(i, j int) bool {
		if node.Kids[i].Size != node.Kids[j].Size {
			return node.Kids[i].Size > node.Kids[j].Size
		}
		return node.Kids[i].Name < node.Kids[j].Name
	})
	return node
}

// webViews: by viewer ticket, the right to read a copy kept on another device. In memory
// only: after a restart the other device serves the page, until the copy is opened again.
var webViews sync.Map // [2]any{*App, ticket} -> webView

type webView struct {
	grant string
	until time.Time
}

func (a *App) webViewHere(c *Ctx, ticket, loc string) {
	l, err := parseLoc(loc)
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if err != nil || (l.Kind == "n" && l.ID == self) {
		return
	}
	grant, err := a.makeGrant(c, JobSpec{Src: []string{loc}, Dst: loc}, 1, "job")
	if err != nil {
		return
	}
	webViews.Range(func(k, v any) bool {
		if time.Now().After(v.(webView).until) {
			webViews.Delete(k)
		}
		return true
	})
	webViews.Store([2]any{a, ticket}, webView{grant, time.Now().Add(12 * time.Hour)})
}

func (a *App) webViewGrant(ticket string) string {
	if v, ok := webViews.Load([2]any{a, ticket}); ok && time.Now().Before(v.(webView).until) {
		return v.(webView).grant
	}
	return ""
}

// GET /api/webcopies/tree?id=<copyID> returns a size-sorted tree of files in a saved copy.
func (a *App) hWebCopyTree(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if id == "" {
		fail(w, 400, "missing copy id")
		return
	}
	a.mu.Lock()
	x := decode[WebCopy](a.recGet("webcopy", id))
	if x == nil || x.Loc == "" {
		a.mu.Unlock()
		fail(w, 404, "saved copy not found")
		return
	}
	l, err := parseLoc(x.Loc)
	if err != nil || a.fsAuthLocked(c, l) != nil {
		a.mu.Unlock()
		fail(w, 403, "no permission for that folder")
		return
	}
	self := a.node.NodeID
	via := ""
	if l.Kind == "s" {
		if rec := decode[StorageRec](a.recGet("storage", l.ID)); rec != nil {
			via = a.storageViaLocked(rec)
		}
	}
	a.mu.Unlock()
	target := ""
	if l.Kind == "n" && l.ID != self {
		target = l.ID
	} else if via != "" && via != self {
		target = via
	}
	if target != "" {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		a.proxy(w, r, c, target)
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	count, truncated := 0, false
	root := walkCopyTree(st, l.Path, "", 0, &count, &truncated)
	writeJSON(w, 200, map[string]any{
		"tree":      root,
		"entries":   count,
		"truncated": truncated,
		"loc":       x.Loc,
	})
}

// POST /api/webcopies/hide saves, removes, or clears hidden element CSS selectors for a saved
// website page so removals persist across future visits and sync across the cluster.
func (a *App) hWebCopyHide(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID       string `json:"id"`
		Page     string `json:"page"`
		Selector string `json:"selector"`
		Action   string `json:"action"` // add (default), remove, clear
	}
	if !readJSON(w, r, &in) || in.ID == "" {
		fail(w, 400, "missing copy id")
		return
	}
	page, ok := safeWebCopyRel(in.Page)
	if !ok {
		fail(w, 400, "bad page path")
		return
	}
	act := in.Action
	if act == "" {
		act = "add"
	}
	var sel string
	if act == "add" || act == "remove" {
		sel, ok = cleanHideSelector(in.Selector)
		if !ok {
			fail(w, 400, "invalid selector")
			return
		}
	}
	a.mu.Lock()
	x := decode[WebCopy](a.recGet("webcopy", in.ID))
	if x == nil {
		a.mu.Unlock()
		fail(w, 404, "saved copy not found")
		return
	}
	if l, err := parseLoc(x.Loc); err != nil || a.fsAuthLocked(c, l) != nil {
		a.mu.Unlock()
		fail(w, 403, "no permission for that folder")
		return
	}
	if x.Hidden == nil {
		x.Hidden = map[string][]string{}
	}
	list := x.Hidden[page]
	switch act {
	case "add":
		exists := false
		for _, v := range list {
			if v == sel {
				exists = true
				break
			}
		}
		if !exists {
			if len(list) >= 200 {
				a.mu.Unlock()
				fail(w, 400, "too many hidden elements on this page")
				return
			}
			list = append(list, sel)
		}
		x.Hidden[page] = list
	case "remove":
		out := make([]string, 0, len(list))
		for _, v := range list {
			if v != sel {
				out = append(out, v)
			}
		}
		if len(out) == 0 {
			delete(x.Hidden, page)
		} else {
			x.Hidden[page] = out
		}
	case "clear":
		delete(x.Hidden, page)
	default:
		a.mu.Unlock()
		fail(w, 400, "unknown action")
		return
	}
	err := a.sput(c, "webcopy", in.ID, *x, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "page": page, "list": x.Hidden[page], "hidden": x.Hidden})
}

// parseHTTPRange parses a single HTTP byte range (bytes=start-, bytes=start-end, bytes=-suffix).
func parseHTTPRange(hdr string, size int64) (from, to int64, ranged, ok bool) {
	if hdr == "" {
		return 0, size - 1, false, true
	}
	if !strings.HasPrefix(hdr, "bytes=") || size <= 0 {
		return 0, 0, true, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(hdr, "bytes="))
	if strings.Contains(spec, ",") {
		spec, _, _ = strings.Cut(spec, ",")
	}
	a, z, hasDash := strings.Cut(strings.TrimSpace(spec), "-")
	if !hasDash {
		return 0, 0, true, false
	}
	if a == "" {
		n, err := strconv.ParseInt(z, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, true, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true, true
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, true, false
	}
	end := size - 1
	if z != "" {
		e, err := strconv.ParseInt(z, 10, 64)
		if err != nil || e < start {
			return 0, 0, true, false
		}
		if e < end {
			end = e
		}
	}
	return start, end, true, true
}

// safeWebCopyRel normalises a relative webcopy path, rejecting any ".." traversal
// (including encoded backslashes) before joining it to the saved site folder.
func safeWebCopyRel(rel string) (string, bool) {
	if rel == "" || strings.HasSuffix(rel, "/") || strings.HasSuffix(rel, "\\") {
		rel += "index.html"
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", false
		}
	}
	crel := cleanRel(norm)
	if crel == "" {
		return "", false
	}
	return crel, true
}

func joinWebCopyPath(basePath, crel string) (string, bool) {
	base := cleanRel(basePath)
	if base == "" {
		return crel, true
	}
	p := cleanRel(base + "/" + crel)
	if !strings.HasPrefix(p, base+"/") {
		return "", false
	}
	return p, true
}

func (a *App) hWebCopyServe(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		http.Error(w, lockMsg, 423)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/webcopy/")
	tok, rel, _ := strings.Cut(rest, "/")
	pb, mac, ok := strings.Cut(tok, ".")
	b, err := base64.RawURLEncoding.DecodeString(pb)
	var t webTicket
	if !ok || err != nil || !hmac.Equal([]byte(mac), []byte(a.webTicketMAC(b))) || json.Unmarshal(b, &t) != nil || time.Now().Unix() > t.E {
		http.Error(w, "This viewer link has expired. Open the website again from Backups › Websites.", 403)
		return
	}
	a.mu.Lock()
	u := a.userRec(t.U)
	a.mu.Unlock()
	if u == nil || u.Status != "active" {
		http.Error(w, "unknown or disabled account", 403)
		return
	}
	l, err := parseLoc(t.L)
	if err != nil {
		http.Error(w, "bad location", 400)
		return
	}
	crel, ok := safeWebCopyRel(rel)
	if !ok {
		http.Error(w, "bad path", 400)
		return
	}
	p, ok := joinWebCopyPath(l.Path, crel)
	if !ok {
		http.Error(w, "bad path", 400)
		return
	}
	// the files are on another device: it checks the ticket itself
	a.mu.Lock()
	self := a.node.NodeID
	via := ""
	if l.Kind == "s" {
		if rec := decode[StorageRec](a.recGet("storage", l.ID)); rec != nil {
			via = a.storageViaLocked(rec)
		}
	}
	a.mu.Unlock()
	target := ""
	if l.Kind == "n" && l.ID != self {
		target = l.ID
	} else if via != "" && via != self {
		target = via
	}
	// 1.0.7: the device being looked at prepares the page itself, reading the files from
	// where they are, so what it shows and plays does not depend on that device's version
	var auth func(string, string, string) string
	if target != "" && r.Header.Get("X-AT-Hop") == "" {
		if grant := a.webViewGrant(tok); grant != "" {
			target, auth = "", func(string, string, string) string { return grant }
		}
	}
	if target != "" {
		if r.Header.Get("X-AT-Hop") != "" {
			http.Error(w, "already forwarded", 400)
			return
		}
		cl, addr, err := a.peerClient(target, 0)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "GET", "https://"+addr+r.URL.EscapedPath(), nil)
		if err != nil {
			http.Error(w, "cannot build forward request: "+err.Error(), 502)
			return
		}
		req.Header.Set("X-AT-Hop", "1")
		for _, h := range []string{"Range", "Sec-Fetch-Dest"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		resp, err := cl.Do(req)
		if err != nil {
			http.Error(w, "the device with this copy did not answer: "+err.Error(), 502)
			return
		}
		defer resp.Body.Close()
		for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Content-Security-Policy", "X-Frame-Options", "Cache-Control", "Access-Control-Allow-Origin"} {
			if v := resp.Header.Get(h); v != "" {
				w.Header().Set(h, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
		return
	}
	st, err := a.openStore(l, auth)
	if err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	defer st.Close()
	e, err := st.Stat(p)
	if err != nil || e.Dir {
		http.Error(w, "This part of the website was not saved.", 404)
		return
	}
	ct := mime.TypeByExtension(path.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	var hidden, blockedScripts []string
	var siteHost string
	allowPopups := false
	if t.ID != "" {
		a.mu.Lock()
		if wc := decode[WebCopy](a.recGet("webcopy", t.ID)); wc != nil {
			hidden = wc.Hidden[crel]
			blockedScripts = wc.BlockedScripts
			allowPopups = wc.AllowPopups
			if su, err := url.Parse(wc.URL); err == nil {
				siteHost = strings.ToLower(su.Hostname())
			}
		}
		a.mu.Unlock()
	}
	// a style sheet saved without .css on its name (copies made before 1.0.12) still applies
	if r.Header.Get("Sec-Fetch-Dest") == "style" {
		ct = "text/css; charset=utf-8"
	}
	// The sandbox gives the page no origin of its own, so the browser asks permission for its
	// web fonts and crossorigin style sheets. The ticket in the address is what lets a reader in.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	// scripts run, but in a sandbox of their own: no cookies, storage or calls as the user.
	// Popups and modals are blocked by default unless explicitly enabled for this saved copy.
	sb := "sandbox allow-scripts allow-forms allow-downloads"
	if allowPopups {
		sb += " allow-popups allow-modals"
	}
	w.Header().Set("Content-Security-Policy", sb+"; frame-ancestors 'self'")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", ct)
	// 0.7.3: links to pages that are not in the copy get a red ✕, plus saved hidden elements,
	// popup guard, script inventory/blocking, and picker bridge
	if strings.HasPrefix(ct, "text/html") && e.Size < 16<<20 && r.Header.Get("Range") == "" {
		rd, err := st.Open(p, 0)
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		defer rd.Close()
		raw, err := io.ReadAll(rd)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		readJS := func(rel string) []byte {
			cr, ok := safeWebCopyRel(rel)
			if !ok {
				return nil
			}
			jp, ok := joinWebCopyPath(l.Path, cr)
			if !ok {
				return nil
			}
			if fe, err := st.Stat(jp); err != nil || fe.Dir || fe.Size > 512<<10 {
				return nil
			}
			fr, err := st.Open(jp, 0)
			if err != nil {
				return nil
			}
			defer fr.Close()
			b, _ := io.ReadAll(io.LimitReader(fr, 512<<10))
			return b
		}
		var pageURL string
		if t.ID != "" {
			a.mu.Lock()
			if wc := decode[WebCopy](a.recGet("webcopy", t.ID)); wc != nil && (wc.Start == "" || wc.Start == crel) {
				pageURL = wc.URL
			}
			a.mu.Unlock()
		}
		var fallbackVideos savedVideos
		if !strings.EqualFold(path.Base(crel), "Videos.html") {
			if vhtml := readJS("Videos.html"); len(vhtml) > 0 {
				fallbackVideos = rankVideos(savedVideoEntries(vhtml, crel, pageURL), func(rel string) int64 {
					if jp, ok := joinWebCopyPath(l.Path, rel); ok {
						if fe, err := st.Stat(jp); err == nil && !fe.Dir {
							return fe.Size
						}
					}
					return 0
				}, crel)
				fallbackVideos.Page = pageURL
			}
		}
		body := enhanceSavedHTMLFull(raw, crel, siteHost, dirLister(st, cleanRel(l.Path)), readJS, hidden, blockedScripts, allowPopups, fallbackVideos)
		body = injectUserScripts(body, a.userScripts())
		if strings.EqualFold(crel, "Videos.html") {
			body = sortableVideos(body, func(rel string) int64 {
				if jp, ok := joinWebCopyPath(l.Path, rel); ok {
					if fe, err := st.Stat(jp); err == nil && !fe.Dir {
						return fe.Size
					}
				}
				return 0
			})
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Length", strconv.FormatInt(int64(len(body)), 10))
		if r.Method != http.MethodHead {
			w.Write(body)
		}
		return
	}
	// Byte-range serving so HTML5 video/audio players can seek inside saved files.
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Accept-Ranges", "bytes")
	size := e.Size
	from, to, ranged, ok := parseHTTPRange(r.Header.Get("Range"), size)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	length := to - from + 1
	if size == 0 {
		length = 0
	}
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if ranged {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	if r.Method == http.MethodHead || length == 0 {
		return
	}
	rd, err := st.Open(p, from)
	if err != nil {
		return
	}
	defer rd.Close()
	io.CopyBuffer(w, io.LimitReader(rd, length), make([]byte, 256<<10))
}

// writeHint explains a write failure in words, with the usual fix for a NAS package.
func writeHint(err error) string {
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "permission denied") {
		if strings.Contains(msg, "/volume") {
			return msg + ". On Synology, Action Tunnel runs as the DSM user \"ActionTunnel\": in Control Panel › Shared Folder, edit this shared folder › Permissions › System internal user, and give ActionTunnel Read/Write."
		}
		return msg + ". The Action Tunnel service has no write permission in that folder."
	}
	return msg
}
