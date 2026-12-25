package main

// ---------- Videos on saved websites (0.9.3) ----------
//
// Website backup already saved what <video>, <source> and HLS playlists point at. Many sites
// do not put the video there: a player script reads its address from JSON in the page, a
// data- attribute, an og:video tag or a schema.org VideoObject, and the file sits on a CDN.
// These are found by looking through the whole page text (scripts and JSON included) for
// video and stream addresses, also the escaped forms JSON uses (https:\/\/cdn…, /).
// They are fetched the way the site's own player would: with the page as Referer and, for
// another server, an Origin header, which many CDNs check.
//
// Streams: HLS (.m3u8) and DASH (.mpd) manifests are saved with their pieces, so the copy
// still plays. By default only the best quality is kept (a master playlist's other
// renditions are dropped). When ffmpeg is on the downloading device and the copy is on its
// own disk, each stream is also joined into one .mp4 in the copy's Videos folder.
// Every video found is listed on "Videos.html" in the copy, next to the "Open" page.
//
// Not possible this way: video that only exists as blob: (built by the page's script from
// pieces it decrypts), DRM-protected streams, and sites that sign each address in script
// at play time.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// video and stream file endings
var videoExts = map[string]string{".mp4": "file", ".m4v": "file", ".webm": "file", ".mov": "file", ".mkv": "file", ".ogv": "file", ".flv": "file", ".avi": "file", ".3gp": "file", ".wmv": "file",
	".m3u8": "hls", ".mpd": "dash"}

// videoKind: "file", "hls", "dash", or "" when the address does not look like a video.
func videoKind(u *url.URL) string {
	return videoExts[strings.ToLower(path.Ext(u.Path))]
}

const videoExtRe = `(?:mp4|m4v|webm|mov|mkv|ogv|flv|avi|3gp|wmv|m3u8|mpd)`

var (
	// absolute or protocol-relative addresses ending in a video ending (a query may follow)
	vidAbsRe = regexp.MustCompile(`(?i)(?:https?:)?//[a-z0-9.\-]+(?::\d+)?/[^\s"'<>\\(){}]*?\.` + videoExtRe + `(?:\?[^\s"'<>\\(){}]*)?(?:["'\s<>\\]|$)`)
	// quoted site-relative ones: "/media/clip.mp4"
	vidRelRe = regexp.MustCompile(`(?i)["'](/[^\s"'<>\\(){}]+?\.` + videoExtRe + `(?:\?[^\s"'<>\\(){}]*)?)["']`)
	// JSON keys players use for addresses without a video ending
	vidKeyRe = regexp.MustCompile(`(?i)["'](?:contentUrl|embedUrl_?mp4|videoUrl|video_url|videoSrc|video_src|hlsUrl|hls_url|hlsManifestUrl|dashUrl|dash_url|dashManifestUrl|manifestUrl|manifest_url|playbackUrl|playback_url|streamUrl|stream_url|mp4Url|mp4_url|file|src)["']\s*:\s*["']((?:https?:)?//[^"'\s]+)["']`)
	// meta tags: og:video, og:video:url, og:video:secure_url, twitter:player:stream
	vidMetaRe = regexp.MustCompile(`(?is)<meta\s[^>]*(?:property|name)\s*=\s*["'](?:og:video(?::url|:secure_url)?|twitter:player:stream)["'][^>]*>`)
	contentRe = regexp.MustCompile(`(?is)content\s*=\s*["']([^"']+)["']`)
	// player setups that keep the address in base64: {'src':'aHR0cHM6Ly9jZG4…'}
	vidB64Re = regexp.MustCompile(`(?i)["'](?:src|file|url|source|video|videoUrl|mp4|hls|dash|stream)["']\s*:\s*["']([A-Za-z0-9+/_\-]{24,}={0,2})["']`)
	// URL-encoded addresses: https%3A%2F%2Fcdn.example%2Fclip.mp4
	vidEncRe = regexp.MustCompile(`(?i)https?%3A%2F%2F[^\s"'<>&]+`)
	// the quality in a name or folder: clip_1080p.mp4, /720p/
	resRe     = regexp.MustCompile(`(?i)(^|[^0-9])([0-9]{3,4})p([^a-z0-9]|$)`)
	previewRe = regexp.MustCompile(`(?i)(preview|trailer|teaser|sample|thumb|/tmb/|rollover|mouseover|hover|_prev\b|/prev/)`)
)

// unescapeJS turns the escaped forms scripts and JSON use back into plain text.
var jsUnesc = strings.NewReplacer(`\/`, `/`, `/`, `/`, `/`, `/`, `&`, `&`, `=`, `=`, `=`, `=`, `?`, `?`, `?`, `?`, `\x2F`, `/`, `\x2f`, `/`, `&amp;`, `&`, `&#x2F;`, `/`, `&#47;`, `/`)

// findVideoURLs looks through a page's text, scripts and JSON included, for video and stream
// addresses. keyed: found by a player's JSON key (no video ending to go by).
func findVideoURLs(body []byte, base *url.URL) (out []*url.URL) {
	text := jsUnesc.Replace(string(body))
	seen := map[string]bool{}
	addRef := func(ref string, needKind bool) {
		ref = strings.TrimSpace(html.UnescapeString(ref))
		ref = strings.TrimRight(ref, `"'<>\ `)
		if ref == "" || strings.HasPrefix(ref, "blob:") || strings.HasPrefix(ref, "data:") {
			return
		}
		u, err := base.Parse(ref)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return
		}
		if needKind && videoKind(u) == "" {
			return
		}
		u.Fragment = ""
		k := u.String()
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, u)
	}
	for _, s := range vidAbsRe.FindAllString(text, -1) {
		addRef(s, true)
	}
	for _, sm := range vidRelRe.FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(sm[1], "//") {
			addRef(sm[1], true)
		}
	}
	for _, sm := range vidKeyRe.FindAllStringSubmatch(text, -1) {
		u, err := base.Parse(sm[1])
		if err != nil {
			continue
		}
		key := strings.ToLower(sm[0])
		// "src"/"file" are too common: only with a video ending; the others say "video" themselves
		generic := strings.HasPrefix(key, `"src"`) || strings.HasPrefix(key, `'src'`) || strings.HasPrefix(key, `"file"`) || strings.HasPrefix(key, `'file'`)
		if generic && videoKind(u) == "" {
			continue
		}
		if !generic && looksLikePicture(u) {
			continue
		}
		addRef(sm[1], false)
	}
	for _, mt := range vidMetaRe.FindAllString(text, -1) {
		if c := contentRe.FindStringSubmatch(mt); c != nil {
			addRef(c[1], false)
		}
	}
	for _, sm := range vidB64Re.FindAllStringSubmatch(string(body), -1) {
		if d := unb64(sm[1]); strings.Contains(d, "/") && !strings.ContainsAny(d, " \n\r\t\x00") {
			addRef(jsUnesc.Replace(d), true)
		}
	}
	for _, e := range vidEncRe.FindAllString(text, -1) {
		if d, err := url.QueryUnescape(e); err == nil {
			addRef(d, true)
		}
	}
	return out
}

func unb64(s string) string {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && utf8.Valid(b) {
			return string(b)
		}
	}
	return ""
}

// videoRes: the quality a video's name or folder gives (1080 for clip_1080p.mp4), or 0.
func videoRes(u *url.URL) int {
	if sm := resRe.FindAllStringSubmatch(u.Path, -1); sm != nil {
		n, _ := strconv.Atoi(sm[len(sm)-1][2])
		return n
	}
	return 0
}

// pickVideos: from one page, the same video in several qualities (clip_480p.mp4,
// clip_1080p.mp4…) keeps only the best unless all is set, and previews or trailers are left
// out when the page has a real video.
func pickVideos(in []*url.URL, all bool) []*url.URL {
	if all {
		return in
	}
	full := false
	for _, u := range in {
		if !previewRe.MatchString(u.Path) {
			full = true
		}
	}
	best := map[string]int{} // same video, quality left out -> index in out
	out := []*url.URL{}
	for _, u := range in {
		if full && previewRe.MatchString(u.Path) {
			continue
		}
		r := videoRes(u)
		if r == 0 || videoKind(u) != "file" {
			out = append(out, u)
			continue
		}
		key := strings.ToLower(resRe.ReplaceAllString(u.Path, "${1}#p${3}"))
		if i, ok := best[key]; ok {
			if r > videoRes(out[i]) {
				out[i] = u
			}
			continue
		}
		best[key] = len(out)
		out = append(out, u)
	}
	return out
}

func looksLikePicture(u *url.URL) bool {
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg", ".html", ".htm", ".php", ".js", ".css":
		return true
	}
	return false
}

// foundVideo: a video on the site, where it was seen, and what it became in the copy.
type foundVideo struct {
	URL   string
	Page  string
	Kind  string // file, hls, dash; "" = not known until it is fetched
	Local string // saved file (relative to the copy's folder)
	Mp4   string // the joined .mp4, for a stream
	Main  bool   // what its page's own player plays (1.0.3)
}

// noteVideo records a video address seen on a page (once).
func (m *mirror) noteVideo(u *url.URL, page *url.URL, kind string) {
	if m.adBlocked(u, page, abMedia) {
		return
	}
	k := keyOf(u)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.videoIdx == nil {
		m.videoIdx = map[string]int{}
	}
	if _, ok := m.videoIdx[k]; ok {
		return
	}
	if len(m.videos) >= 500 {
		return
	}
	m.videoIdx[k] = len(m.videos)
	m.videos = append(m.videos, &foundVideo{URL: k, Page: page.String(), Kind: kind})
}

// videoSaved: the video at u was saved at lp; ct tells a stream from a file when the
// address did not.
func (m *mirror) videoSaved(u *url.URL, lp, ct string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.videoIdx[keyOf(u)]
	if !ok {
		return
	}
	v := m.videos[i]
	v.Local = lp
	switch {
	case strings.Contains(ct, "mpegurl"):
		v.Kind = "hls"
	case strings.Contains(ct, "dash+xml"):
		v.Kind = "dash"
	case v.Kind == "":
		v.Kind = "file"
	}
}

// withRef: what add queues from a page is fetched with that page as its Referer.
func (m *mirror) withRef(add func(*url.URL, int, bool), base *url.URL) func(*url.URL, int, bool) {
	return func(u *url.URL, d int, page bool) {
		k := keyOf(u)
		m.mu.Lock()
		if m.refs == nil {
			m.refs = map[string]string{}
		}
		if _, ok := m.refs[k]; !ok {
			m.refs[k] = base.String()
		}
		m.mu.Unlock()
		add(u, d, page)
	}
}

// asPiece: what add queues is a piece of a stream (fetched as a player's XHR would be).
func (m *mirror) asPiece(add func(*url.URL, int, bool)) func(*url.URL, int, bool) {
	return func(u *url.URL, d int, page bool) {
		m.mu.Lock()
		if m.pieces == nil {
			m.pieces = map[string]bool{}
		}
		m.pieces[keyOf(u)] = true
		m.mu.Unlock()
		add(u, d, page)
	}
}

func (m *mirror) isVideoPiece(u *url.URL) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pieces[keyOf(u)]
}

func (m *mirror) refOf(u *url.URL) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.refs[keyOf(u)]; r != "" {
		return r
	}
	return m.root.String()
}

// scanVideos queues the videos a page's text points at (scripts, JSON, meta tags).
func (m *mirror) scanVideos(body []byte, base *url.URL, depth int, add func(*url.URL, int, bool)) {
	m.noteVideos(findVideoURLs(body, base), base, depth, add)
}

// noteVideos queues videos found on a page (the best quality of each, no previews).
func (m *mirror) noteVideos(found []*url.URL, base *url.URL, depth int, add func(*url.URL, int, bool)) {
	if isYouTube(base) {
		return // its links are pieces of a stream; yt-dlp gets the video
	}
	for _, u := range pickVideos(found, m.allQualities) {
		if m.adBlocked(u, base, abMedia) { // a video advert
			continue
		}
		m.noteVideo(u, base, videoKind(u))
		add(u, depth, false)
	}
}

// ---------- HLS: the best quality only ----------

var bwRe = regexp.MustCompile(`(?i)(?:^|[,:])\s*BANDWIDTH=(\d+)`)

// bestHLSVariant keeps, in a master playlist, only the variant with the most bandwidth
// (and drops I-frame playlists, which are for scrubbing). Media playlists are left as they are.
func bestHLSVariant(body string) string {
	lines := strings.Split(body, "\n")
	best, bestBW := -1, int64(-1)
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#EXT-X-STREAM-INF") {
			bw := int64(0)
			if sm := bwRe.FindStringSubmatch(t); sm != nil {
				bw, _ = strconv.ParseInt(sm[1], 10, 64)
			}
			if bw > bestBW {
				best, bestBW = i, bw
			}
		}
	}
	if best < 0 {
		return body
	}
	out := []string{}
	skipURI := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "#EXT-X-I-FRAME-STREAM-INF"):
			continue
		case strings.HasPrefix(t, "#EXT-X-STREAM-INF"):
			skipURI = i != best
			if skipURI {
				continue
			}
		case t != "" && !strings.HasPrefix(t, "#") && skipURI:
			skipURI = false
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// ---------- DASH ----------

// mpdDur reads an ISO 8601 duration as DASH writes it (PT1H2M3.5S, P1DT2H).
func mpdDur(s string) float64 {
	s = strings.TrimSpace(strings.ToUpper(s))
	if !strings.HasPrefix(s, "P") {
		return 0
	}
	var total, num float64
	inTime := false
	cur := ""
	for _, c := range s[1:] {
		switch {
		case c == 'T':
			inTime = true
		case (c >= '0' && c <= '9') || c == '.':
			cur += string(c)
		default:
			num, _ = strconv.ParseFloat(cur, 64)
			cur = ""
			switch {
			case c == 'D':
				total += num * 86400
			case c == 'H' && inTime:
				total += num * 3600
			case c == 'M' && inTime:
				total += num * 60
			case c == 'S':
				total += num
			}
		}
	}
	return total
}

var mpdTmplRe = regexp.MustCompile(`\$(RepresentationID|Number|Time|Bandwidth)(%0\d+d)?\$`)

func mpdFill(t, rep string, bw int64, num, tm int64) string {
	t = strings.ReplaceAll(t, "$$", "\x00")
	t = mpdTmplRe.ReplaceAllStringFunc(t, func(s string) string {
		sm := mpdTmplRe.FindStringSubmatch(s)
		var v int64
		switch sm[1] {
		case "RepresentationID":
			return rep
		case "Number":
			v = num
		case "Time":
			v = tm
		case "Bandwidth":
			v = bw
		}
		if sm[2] != "" {
			return fmt.Sprintf(sm[2], v)
		}
		return strconv.FormatInt(v, 10)
	})
	return strings.ReplaceAll(t, "\x00", "$")
}

type mpdTmpl struct {
	init, media           string
	start, dur, timescale int64
	timeline              [][3]int64 // t, d, r
	hasTimeline           bool
}

// mpdScope: what an element and its children inherit.
type mpdScope struct {
	base    *url.URL
	baseOff [2]int64 // where this level's BaseURL text is, to rewrite it
	tmpl    mpdTmpl
	segList []string
	segInit string
}

// mpdPlan: what to fetch for a DASH manifest, and how to change the saved copy.
type mpdPlan struct {
	urls  []*url.URL
	edits []mpdEdit // byte ranges, in order
	live  bool
}

// repInfo: one representation of an adaptation set, to keep the best.
type repInfo struct {
	start, end int64
	bw         int64
	urls       []*url.URL
}

type mpdEdit struct {
	from, to int64
	text     string
}

// planMPD reads a DASH manifest: every piece of every representation it keeps (only the best
// one of each adaptation set unless all is set), the BaseURL texts to point at the copy, and
// the representations to leave out.
func planMPD(body []byte, mpdURL *url.URL, all bool, localDir, localFile func(*url.URL) string) (*mpdPlan, error) {
	p := &mpdPlan{}
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	type frame struct {
		name  string
		scope mpdScope
		start int64
		attrs map[string]string
	}
	stack := []*frame{{name: "", scope: mpdScope{base: mpdURL}}}
	totalDur := 0.0
	periodDur := 0.0
	seen := map[string]bool{}
	addURL := func(u *url.URL) {
		if u == nil {
			return
		}
		k := keyOf(u)
		if !seen[k] {
			seen[k] = true
			p.urls = append(p.urls, u)
		}
	}
	var reps []repInfo
	var cur *repInfo
	var baseText *[2]int64
	for {
		off := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			at := map[string]string{}
			for _, a := range t.Attr {
				at[a.Name.Local] = a.Value
			}
			f := &frame{name: t.Name.Local, scope: top.scope, start: off, attrs: at}
			f.scope.segList = nil
			switch t.Name.Local {
			case "MPD":
				if strings.EqualFold(at["type"], "dynamic") {
					p.live = true
				}
				totalDur = mpdDur(at["mediaPresentationDuration"])
			case "Period":
				periodDur = mpdDur(at["duration"])
			case "AdaptationSet":
				reps = nil
			case "Representation":
				bw, _ := strconv.ParseInt(at["bandwidth"], 10, 64)
				reps = append(reps, repInfo{start: off, bw: bw})
				cur = &reps[len(reps)-1]
			case "BaseURL":
				baseText = &[2]int64{-1, -1}
			case "SegmentTemplate":
				tp := f.scope.tmpl
				if v, ok := at["media"]; ok {
					tp.media = v
				}
				if v, ok := at["initialization"]; ok {
					tp.init = v
				}
				if v, ok := at["startNumber"]; ok {
					tp.start, _ = strconv.ParseInt(v, 10, 64)
				} else if tp.start == 0 {
					tp.start = 1
				}
				if v, ok := at["duration"]; ok {
					tp.dur, _ = strconv.ParseInt(v, 10, 64)
				}
				if v, ok := at["timescale"]; ok {
					tp.timescale, _ = strconv.ParseInt(v, 10, 64)
				}
				f.scope.tmpl = tp
			case "SegmentTimeline": // its own timeline, not one inherited
				top.scope.tmpl.timeline, top.scope.tmpl.hasTimeline = nil, false
				f.scope.tmpl = top.scope.tmpl
			case "S":
				// SegmentTimeline entries belong to the enclosing SegmentTemplate
				if len(stack) >= 2 {
					st := stack[len(stack)-2] // SegmentTemplate (top is SegmentTimeline)
					var tt, d, r int64 = -1, 0, 0
					if v, ok := at["t"]; ok {
						tt, _ = strconv.ParseInt(v, 10, 64)
					}
					d, _ = strconv.ParseInt(at["d"], 10, 64)
					r, _ = strconv.ParseInt(at["r"], 10, 64)
					st.scope.tmpl.timeline = append(st.scope.tmpl.timeline, [3]int64{tt, d, r})
					st.scope.tmpl.hasTimeline = true
				}
			case "Initialization":
				if v := at["sourceURL"]; v != "" {
					if u, err := top.scope.base.Parse(v); err == nil {
						if cur != nil {
							cur.urls = append(cur.urls, u)
						} else {
							addURL(u)
						}
					}
				}
			case "SegmentURL":
				if v := at["media"]; v != "" {
					if u, err := top.scope.base.Parse(v); err == nil {
						if cur != nil {
							cur.urls = append(cur.urls, u)
						} else {
							addURL(u)
						}
					}
				}
			}
			stack = append(stack, f)
		case xml.CharData:
			if top.name == "BaseURL" && baseText != nil {
				end := dec.InputOffset()
				baseText[0], baseText[1] = off, end
				ref := strings.TrimSpace(string(t))
				if u, err := stack[len(stack)-2].scope.base.Parse(ref); err == nil {
					// the parent level gets this base
					par := stack[len(stack)-2]
					oldBase := par.scope.base
					par.scope.base = u
					// rewrite: from where the parent's own base is saved to where this one is
					txt := relDir(localDir(oldBase), localDir(u))
					if !strings.HasSuffix(u.Path, "/") { // one file (SegmentBase)
						txt = rel(localDir(oldBase)+"/x", localFile(u))
					}
					p.edits = append(p.edits, mpdEdit{from: off, to: end, text: txt})
				}
			}
		case xml.EndElement:
			f := top
			stack = stack[:len(stack)-1]
			par := stack[len(stack)-1]
			switch t.Name.Local {
			case "BaseURL":
				baseText = nil
			case "SegmentTemplate":
				// the template (with its timeline) applies to the enclosing element
				par.scope.tmpl = f.scope.tmpl
			case "Representation":
				if cur != nil {
					rid := f.attrs["id"]
					bw := cur.bw
					tp := f.scope.tmpl
					b := f.scope.base
					if tp.media != "" || tp.init != "" {
						if tp.init != "" {
							if u, err := b.Parse(mpdFill(tp.init, rid, bw, 0, 0)); err == nil {
								cur.urls = append(cur.urls, u)
							}
						}
						dur := periodDur
						if dur == 0 {
							dur = totalDur
						}
						for _, s := range mpdSegs(tp, dur) {
							if u, err := b.Parse(mpdFill(tp.media, rid, bw, s[0], s[1])); err == nil {
								cur.urls = append(cur.urls, u)
							}
						}
					} else if len(cur.urls) == 0 && b != nil && keyOf(b) != keyOf(mpdURL) {
						// SegmentBase: the representation is one file, its BaseURL
						cur.urls = append(cur.urls, b)
					}
					cur.end = dec.InputOffset()
					cur = nil
				}
			case "AdaptationSet":
				keep := len(reps) - 1
				if !all {
					for i := range reps {
						if reps[i].bw > reps[keep].bw {
							keep = i
						}
					}
				}
				for i, r := range reps {
					if all || i == keep {
						for _, u := range r.urls {
							addURL(u)
						}
					} else {
						p.edits = append(p.edits, mpdEdit{from: r.start, to: r.end, text: ""})
					}
				}
				reps = nil
			}
		}
	}
	sort.SliceStable(p.edits, func(i, j int) bool { return p.edits[i].from < p.edits[j].from })
	return p, nil
}

// mpdSegs: the number and time of every piece of a SegmentTemplate.
func mpdSegs(tp mpdTmpl, dur float64) [][2]int64 {
	out := [][2]int64{}
	num := tp.start
	if tp.media == "" {
		return out
	}
	if tp.hasTimeline {
		var t int64
		for _, s := range tp.timeline {
			if s[0] >= 0 {
				t = s[0]
			}
			r := s[2]
			if r < 0 { // repeat until the end: worked out from the duration
				ts := tp.timescale
				if ts == 0 {
					ts = 1
				}
				if s[1] > 0 && dur > 0 {
					r = int64(math.Ceil((dur*float64(ts)-float64(t))/float64(s[1]))) - 1
				} else {
					r = 0
				}
			}
			for k := int64(0); k <= r && len(out) < 100000; k++ {
				out = append(out, [2]int64{num, t})
				num++
				t += s[1]
			}
		}
		return out
	}
	if tp.dur > 0 && dur > 0 {
		ts := tp.timescale
		if ts == 0 {
			ts = 1
		}
		n := int64(math.Ceil(dur * float64(ts) / float64(tp.dur)))
		for k := int64(0); k < n && k < 100000; k++ {
			out = append(out, [2]int64{num + k, k * tp.dur})
		}
	}
	return out
}

// relDir: the relative path from one saved folder to another, ending in "/".
func relDir(from, to string) string {
	r := rel(from+"/x", to+"/x")
	r = strings.TrimSuffix(r, "x")
	if r == "" {
		return "./"
	}
	return r
}

func applyEdits(body []byte, edits []mpdEdit) []byte {
	var out bytes.Buffer
	pos := int64(0)
	for _, e := range edits {
		if e.from < pos || e.to > int64(len(body)) {
			continue // overlapping (a BaseURL inside a dropped representation)
		}
		out.Write(body[pos:e.from])
		out.WriteString(html.EscapeString(e.text))
		pos = e.to
	}
	out.Write(body[pos:])
	return out.Bytes()
}

// rewriteMPD: a DASH manifest's pieces are saved too, and the copy points at them.
func (m *mirror) rewriteMPD(body []byte, base *url.URL, self string, depth int, add func(*url.URL, int, bool)) []byte {
	add = m.asPiece(m.withRef(add, m.pageRef(base)))
	dir := func(u *url.URL) string {
		lp := m.localPath(&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path + "x"}, "")
		if strings.HasSuffix(u.Path, "/") {
			return path.Dir(lp)
		}
		return path.Dir(m.localPath(u, ""))
	}
	selfDir := path.Dir(self)
	pl, err := planMPD(body, base, m.allQualities, func(u *url.URL) string {
		if keyOf(u) == keyOf(base) {
			return selfDir
		}
		return dir(u)
	}, func(u *url.URL) string { return m.localPath(u, "") })
	if err != nil {
		m.skip(base.String(), "DASH manifest could not be read")
		return body
	}
	if pl.live {
		m.skip(base.String(), "live stream (not saved)")
		return body
	}
	for _, u := range pl.urls {
		add(u, depth, false)
	}
	return applyEdits(body, pl.edits)
}

// pageRef: a piece of a stream is fetched with the page that showed the stream as Referer,
// as the player would.
func (m *mirror) pageRef(manifest *url.URL) *url.URL {
	if r, err := url.Parse(m.refOf(manifest)); err == nil {
		return r
	}
	return manifest
}

// ---------- after the download: Videos.html and joined .mp4 files ----------

// finishVideos lists the videos found and, with ffmpeg on this device and the copy on its
// disk, joins every stream into one .mp4. Returns how many videos were saved.
func (m *mirror) finishVideos(ff string) int {
	m.mu.Lock()
	vids := append([]*foundVideo(nil), m.videos...)
	mains := m.mains
	m.mu.Unlock()
	saved := []*foundVideo{}
	for _, v := range vids {
		if v.Local != "" {
			if pu, err := url.Parse(v.Page); err == nil {
				v.Main = mains[keyOf(pu)] == v.URL
			}
			saved = append(saved, v)
		}
	}
	if len(saved) == 0 {
		return 0
	}
	// streams that are part of another stream (an HLS variant) are not listed on their own
	ls, local := m.dst.(*localStore)
	n := 0
	for _, v := range saved {
		if v.Kind != "hls" && v.Kind != "dash" || ff == "" || !local || m.q.isCanceled(m.j) {
			continue
		}
		n++
		in, err := ls.abs(m.base + "/" + v.Local)
		if err != nil {
			continue
		}
		name := fmt.Sprintf("Videos/%s %d.mp4", unsafeName.ReplaceAllString(strings.TrimSpace(firstNonEmpty(m.title, m.root.Hostname())), "_"), n)
		out, err := ls.abs(m.base + "/" + name)
		if err != nil {
			continue
		}
		os.MkdirAll(filepath.Dir(out), 0o755)
		m.q.set(m.j, func() { m.j.Phase, m.j.Current = "joining", path.Base(v.Local) })
		if err := joinStream(ff, in, out, v.Kind); err != nil {
			os.Remove(out)
			m.skip(v.URL, "stream saved, but ffmpeg could not join it into one video")
			continue
		}
		v.Mp4 = name
	}
	var b strings.Builder
	title := firstNonEmpty(m.title, m.root.Host)
	fmt.Fprintf(&b, `<!doctype html><meta charset="utf-8"><title>Videos · %s</title><style>body{font:15px system-ui,sans-serif;margin:24px;max-width:1000px}li{margin:0 0 14px}small{color:#666;word-break:break-all}video{max-width:100%%;max-height:360px;display:block;margin:6px 0;background:#000}</style><h1>Videos on %s</h1><p>Saved by Action Tunnel on %s. %d videos.</p><ol>`,
		html.EscapeString(title), html.EscapeString(title), time.Now().Format("2 January 2006 15:04"), len(saved))
	for _, v := range saved {
		kind := map[string]string{"file": "video file", "hls": "HLS stream", "dash": "DASH stream"}[v.Kind]
		if v.Main { // read back by the viewer
			b.WriteString(`<li data-main="1">`)
		} else {
			b.WriteString("<li>")
		}
		if v.Mp4 != "" {
			fmt.Fprintf(&b, `<video controls preload="metadata" src="%s"></video><a href="%s">%s</a> (joined from the %s) · `, html.EscapeString(escPath(v.Mp4)), html.EscapeString(escPath(v.Mp4)), html.EscapeString(path.Base(v.Mp4)), kind)
		} else if v.Kind == "file" {
			fmt.Fprintf(&b, `<video controls preload="metadata" src="%s"></video>`, html.EscapeString(escPath(v.Local)))
		}
		fmt.Fprintf(&b, `<a href="%s">%s</a> (%s)<br><small>From <a href="%s">%s</a><br>Address: %s</small></li>`,
			html.EscapeString(escPath(v.Local)), html.EscapeString(path.Base(v.Local)), kind, html.EscapeString(v.Page), html.EscapeString(v.Page), html.EscapeString(v.URL))
	}
	b.WriteString("</ol>")
	if w, err := m.dst.Create(m.base+"/Videos.html", 0); err == nil {
		w.Write([]byte(b.String()))
		w.Close()
	}
	return len(saved)
}

func escPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// joinStream: ffmpeg copies a saved HLS or DASH stream into one .mp4, without re-encoding.
// Only files in the saved copy are read (no network).
func joinStream(ff, in, out, kind string) error {
	try := func(extra ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-y", "-protocol_whitelist", "file,crypto,data"}
		args = append(args, extra...)
		args = append(args, "-i", in, "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy", "-movflags", "+faststart", out)
		cmd := exec.CommandContext(ctx, ff, args...)
		hideWindow(cmd)
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
		}
		return nil
	}
	if kind != "hls" {
		return try()
	}
	err := try("-allowed_extensions", "ALL")
	if err != nil { // ffmpeg 7.1 and later also check what the pieces look like
		err = try("-allowed_extensions", "ALL", "-extension_picky", "0")
	}
	return err
}

// readTrack remembers a failed read (the connection broke), as opposed to a failed write.
type readTrack struct {
	r   io.Reader
	err error
}

func (t *readTrack) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	if err != nil && err != io.EOF {
		t.err = err
	}
	return n, err
}

// fetchRange asks for the rest of a video from byte off (after a broken connection).
func (m *mirror) fetchRange(u, orig *url.URL, off, size int64) (io.ReadCloser, error) {
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", deviceMirrorUA())
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Referer", m.refOf(orig))
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", off))
	resp, err := m.cl.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusPartialContent || !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", off)) {
		resp.Body.Close()
		return nil, fmt.Errorf("the server does not resume (answered %d)", resp.StatusCode)
	}
	return resp.Body, nil
}

func (m *mirror) isNotedVideo(u *url.URL) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.videoIdx[keyOf(u)]
	return ok
}

// freshLink: sites sign video links (?t=…&exp=…) that last minutes; a video that waited its
// turn too long is refused. The page it came from is read again for a new link to the same file.
func (m *mirror) freshLink(u *url.URL) *url.URL {
	page, err := url.Parse(m.refOf(u))
	if err != nil || keyOf(page) == keyOf(u) {
		return nil
	}
	resp, err := m.get(page, true)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil
	}
	want := path.Base(u.Path)
	found := findVideoURLs(body, page)
	var captured []*url.URL
	if m.br != nil { // the page was opened again: its players asked for the file anew
		captured = m.browserVideos(page)
		found = append(append([]*url.URL(nil), captured...), found...)
	}
	remember := func(f *url.URL) *url.URL {
		m.mu.Lock()
		if m.refs == nil {
			m.refs = map[string]string{}
		}
		m.refs[keyOf(f)] = page.String()
		m.mu.Unlock()
		return f
	}
	for _, f := range found {
		if path.Base(f.Path) == want && keyOf(f) != keyOf(u) {
			return remember(f)
		}
	}
	// If the CDN signed URL changed its path or filename, fall back to a newly captured browser video URL.
	for _, f := range captured {
		if keyOf(f) != keyOf(u) {
			return remember(f)
		}
	}
	return nil
}

// ---------- which video is the page's own (1.0.3) ----------

// videoRoles: what the page's own player plays, and what only previews another page.
type videoRoles struct {
	Main     string   `json:"main"`
	Previews []string `json:"previews"`
}

// videoRolesJS: a video inside a link is a thumbnail's preview. Of the others the page's own is
// the one in a player, then the longest, then the largest on the page.
const videoRolesJS = `(()=>{const abs=s=>{try{const u=new URL(s,document.baseURI);return /^https?:$/.test(u.protocol)?u.href:""}catch(e){return ""}};
const previews=[],own=[];
for(const v of document.querySelectorAll("video")){
 const l=[v.currentSrc,v.getAttribute("src"),v.dataset.src,...[...v.querySelectorAll("source")].map(s=>s.getAttribute("src")||s.dataset.src)].filter(Boolean).map(abs).filter(Boolean);
 if(v.closest("a[href]"))previews.push(...l);
 else{const r=v.getBoundingClientRect(),pl=!!v.closest(".video-js,.plyr,.jwplayer,.flowplayer,.mejs__container,.shaka-video-container,.dplayer,.artplayer-app,[id*=player i],[class*=player i]");
  own.push({src:l[0]||"",pl:pl?1:0,d:isFinite(v.duration)?v.duration:0,a:r.width*r.height})}}
for(const e of document.querySelectorAll("a[href] [data-preview],a[href][data-preview],a[href] [data-video],a[href] [data-mediabook]")){for(const a of e.attributes)if(/\.(mp4|webm|m3u8)/i.test(a.value))previews.push(abs(a.value))}
own.sort((x,y)=>(y.pl-x.pl)||(y.d-x.d)||(y.a-x.a));
return {main:own.length?own[0].src:"",previews:[...new Set(previews.filter(Boolean))]}})()`

// order puts the page's own video first and leaves out previews of other pages (unless there
// is nothing else). media is in the order the browser asked for it, and thumbnails often ask first.
func (r videoRoles) order(media []*url.URL, moved map[string]string) ([]*url.URL, *url.URL) {
	final := func(s string) string {
		for i := 0; i < 8 && moved[s] != ""; i++ {
			s = moved[s]
		}
		if u, err := url.Parse(s); err == nil {
			return keyOf(u)
		}
		return s
	}
	prev := map[string]bool{}
	for _, p := range r.Previews {
		prev[final(p)] = true
	}
	mainKey := ""
	if r.Main != "" {
		mainKey = final(r.Main)
	}
	delete(prev, mainKey)
	var first *url.URL
	rest, previews := []*url.URL{}, []*url.URL{}
	for _, u := range media {
		switch k := keyOf(u); {
		case k == mainKey:
			first = u
		case prev[k] || previewRe.MatchString(u.Path):
			previews = append(previews, u)
		default:
			rest = append(rest, u)
		}
	}
	if first == nil && len(rest) > 0 { // the player has a blob: address: its stream or file is in rest
		first, rest = rest[0], rest[1:]
	}
	if first == nil {
		return previews, nil
	}
	return append([]*url.URL{first}, rest...), first
}

var playerishRe = regexp.MustCompile(`(?i)(^|[\s_-])(video-js|vjs|plyr|jwplayer|flowplayer|player|vplayer|mejs)`)

// ownVideo: whether a <video> of a page is the page's own (not a preview inside a link), and
// whether it sits in a player.
func ownVideo(n *xhtml.Node) (own, player bool) {
	own = true
	for p, up := n, 0; p != nil; p, up = p.Parent, up+1 {
		if p.Type != xhtml.ElementNode {
			continue
		}
		if p.Data == "a" && getAttr(p, "href") != "" {
			return false, false
		}
		if up < 5 && p.Data != "body" && playerishRe.MatchString(getAttr(p, "class")+" "+getAttr(p, "id")) {
			player = true
		}
	}
	return own, player
}

func isBlob(s string) bool { return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "blob:") }

// emptyVideo: a <video> with nothing of its own to play (or a blob: made by a script).
func emptyVideo(n *xhtml.Node) bool {
	if s := strings.TrimSpace(getAttr(n, "src")); s != "" && !isBlob(s) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && c.Data == "source" {
			if s := strings.TrimSpace(getAttr(c, "src")); s != "" && !isBlob(s) {
				return false
			}
		}
	}
	return true
}

// placeVideos decides which empty <video> of a page gets which of the videos the browser saw:
// the page's own video goes to its player, the others in order; thumbnails get none.
func placeVideos(doc *xhtml.Node, vids []*url.URL) map[*xhtml.Node]*url.URL {
	out := map[*xhtml.Node]*url.URL{}
	var first, rest []*xhtml.Node
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "video" && emptyVideo(n) {
			if own, player := ownVideo(n); own && player {
				first = append(first, n)
			} else if own {
				rest = append(rest, n)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	for i, n := range append(first, rest...) {
		if i < len(vids) {
			out[n] = vids[i]
		}
	}
	return out
}
