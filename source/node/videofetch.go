package main

// ---------- videos that are not offered as a plain file ----------
//
// A backup saves a page's video directly when the page offers a plain MP4 (or WebM). When it
// does not (a player that asks for the video in pieces, a stream that could not be joined, a
// YouTube-like site), the backup asks yt-dlp (with Deno, which some sites need) and writes a
// plain player page of its own. A download from the browsing window brings that site's cookies
// along (unless the person unticks it), so a video their sign-in can play is saved too; other
// downloads have no sign-in. yt-dlp does not take apart DRM. Both programs are installed only
// when someone presses Install.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

var youtubeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func isYouTube(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	for _, d := range []string{"youtube.com", "youtu.be", "youtube-nocookie.com"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// youtubeID is the video a YouTube address shows, or "".
func youtubeID(u *url.URL) string {
	if !isYouTube(u) {
		return ""
	}
	id, parts := "", strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case strings.HasSuffix(strings.ToLower(u.Hostname()), "youtu.be"):
		id = parts[0]
	case parts[0] == "watch":
		id = u.Query().Get("v")
	case len(parts) > 1 && (parts[0] == "shorts" || parts[0] == "live" || parts[0] == "embed"):
		id = parts[1]
	}
	if !youtubeIDRe.MatchString(id) {
		return ""
	}
	return id
}

// youtubeIDs: the videos among these addresses, each once, when the first one is YouTube's.
func youtubeIDs(root *url.URL, picked []*url.URL) []string {
	if !isYouTube(root) {
		return nil
	}
	out, seen := []string{}, map[string]bool{}
	for _, u := range append([]*url.URL{root}, picked...) {
		if id := youtubeID(u); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// toolPath finds yt-dlp or deno: the one Action Tunnel installed, else one on the system path.
func (a *App) toolPath(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if a != nil && a.dir != "" {
		if p := filepath.Join(a.dir, "bin", name); fileExists(p) {
			return p
		}
	}
	p, _ := exec.LookPath(name)
	return p
}

type youtubeTools struct{ ytdlp, deno, ffmpeg string }

func (a *App) youtubeTools() youtubeTools {
	return youtubeTools{a.toolPath("yt-dlp"), a.toolPath("deno"), a.ffmpegPath()}
}

type youtubeInfo struct {
	Title       string `json:"title"`
	Uploader    string `json:"uploader"`
	UploadDate  string `json:"upload_date"`
	Description string `json:"description"`
	Duration    string `json:"duration_string"`
}

func ytdlpArgs(t youtubeTools, dir, page, proxy, cookies string, maxBytes int64) []string {
	a := []string{"--ignore-config", "--no-plugin-dirs", "--no-playlist", "--playlist-items", "1", "--no-cache-dir", "--no-colors",
		"--newline", "--progress", "--progress-template", "download:at-progress %(progress.downloaded_bytes)s %(progress.total_bytes,progress.total_bytes_estimate)s %(progress.speed)s",
		"--match-filters", "!is_live", "--max-filesize", strconv.FormatInt(maxBytes, 10),
		"--write-info-json", "--write-thumbnail", "-o", filepath.Join(dir, "video.%(ext)s"), "-o", "pl_infojson:" + filepath.Join(dir, "list")}
	if cookies != "" {
		a = append(a, "--cookies", cookies)
	}
	if proxy != "" {
		a = append(a, "--proxy", proxy)
	}
	if t.deno != "" {
		a = append(a, "--no-js-runtimes", "--js-runtimes", "deno:"+t.deno)
	}
	if t.ffmpeg != "" { // H.264 and AAC play everywhere the copy is opened
		a = append(a, "--ffmpeg-location", t.ffmpeg, "-S", "vcodec:h264,res,acodec:m4a", "--merge-output-format", "mp4", "--remux-video", "webm>webm/mp4", "--convert-thumbnails", "jpg")
	} else { // without ffmpeg only a file that already has picture and sound together
		a = append(a, "-f", "b[ext=mp4]/b")
	}
	return append(a, "--", page)
}

// ytdlpWhy turns yt-dlp's error into words.
func ytdlpWhy(last string) string {
	l := strings.ToLower(last)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("not a bot"):
		return "the site wants a sign-in from this connection before it gives out the video (a bot check). Sign in to the site in Browse and download, or try again later or from another connection"
	case has("drm"):
		return "the video is copy-protected (DRM) and cannot be saved"
	case has("private video", "members-only", "members only", "confirm your age", "age-restricted", "join this channel", "payment", "premium", "subscri", "purchase", "login", "log in", "sign in", "registered users", "cookies"):
		return "the video needs a sign-in, a membership or payment that this download did not have (open it in Browse and download, sign in there, then press Download)"
	case has("unsupported url", "no video formats", "no video could be found"):
		return "the site does not offer the video as a file, and yt-dlp does not know how to get it from this site"
	case has("not available in your country", "geo restrict", "geo-restrict"):
		return "the site does not offer this video where this device is"
	case has("http error 403", "http error 429"):
		return "the site refused the download"
	case last == "":
		return "there was no video to save (live streams and videos over the size limit are left out)"
	}
	return "yt-dlp could not get the video: " + strings.TrimSpace(strings.TrimPrefix(last, "ERROR:"))
}

// ytdlpFetch downloads the video of one page into dir. done is what the job already holds.
func (m *mirror) ytdlpFetch(ctx context.Context, t youtubeTools, dir, page string, done int64) (video string, info youtubeInfo, err error) {
	proxy, stop, err := guardProxy()
	if err != nil {
		return "", info, err
	}
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	cookies := ""
	if body := siteCookies(page, m.signIn); body != "" {
		cookies = filepath.Join(dir, "cookies.txt") // goes with dir when the video is saved
		if err := os.WriteFile(cookies, []byte(body), 0o600); err != nil {
			return "", info, err
		}
	}
	cmd := exec.CommandContext(ctx, t.ytdlp, ytdlpArgs(t, dir, page, proxy, cookies, m.maxBytes-done)...)
	cmd.Dir = dir
	hideWindow(cmd)
	killTree(cmd)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", info, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return "", info, fmt.Errorf("yt-dlp did not start: %v", err)
	}
	last := ""
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "ERROR:") {
			last = line
		}
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != "at-progress" {
			continue
		}
		got, _ := strconv.ParseFloat(f[1], 64)
		total, _ := strconv.ParseFloat(f[2], 64)
		speed, _ := strconv.ParseFloat(f[3], 64)
		m.q.set(m.j, func() {
			m.j.Done, m.j.Total, m.j.TotalEst, m.j.Speed = done+int64(got), done+int64(total), true, speed
		})
	}
	werr := cmd.Wait()
	if b, err := os.ReadFile(filepath.Join(dir, "video.info.json")); err == nil {
		json.Unmarshal(b, &info)
	}
	for _, ext := range []string{"mp4", "webm", "mkv", "m4v", "mov"} {
		p := filepath.Join(dir, "video."+ext)
		if fi, e := os.Stat(p); e == nil && werr == nil {
			if fi.Size() > m.maxBytes-done {
				return "", info, errors.New("the video is bigger than this backup's size limit")
			}
			return p, info, nil
		}
	}
	return "", info, errors.New(ytdlpWhy(last))
}

// siteCookies writes, in the cookies.txt form yt-dlp reads, the cookies of the site the page is
// on. Cookies of every other site stay where they are.
func siteCookies(page string, all []*browseCookie) string {
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	site := func(h string) string {
		h = strings.ToLower(strings.TrimPrefix(h, "."))
		if s, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil && net.ParseIP(h) == nil {
			return s
		}
		return h
	}
	want := site(u.Hostname())
	var b strings.Builder
	for _, c := range all {
		if site(c.Domain) != want || strings.ContainsAny(c.Name+c.Value+c.Domain+c.Path, "\t\r\n") {
			continue
		}
		sub, secure := "FALSE", "FALSE"
		if strings.HasPrefix(c.Domain, ".") {
			sub = "TRUE"
		}
		if c.Secure {
			secure = "TRUE"
		}
		if b.Len() == 0 {
			b.WriteString("# Netscape HTTP Cookie File\n")
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t0\t%s\t%s\n", c.Domain, sub, c.Path, secure, c.Name, c.Value)
	}
	return b.String()
}

// noteSignIn marks the job when a video failed only for want of a sign-in.
func (m *mirror) noteSignIn(err error) {
	if m.noSignIn && strings.Contains(err.Error(), "a sign-in") {
		m.q.set(m.j, func() { m.j.NeedSignIn = true })
	}
}

// cancelContext ends when the job is canceled.
func (m *mirror) cancelContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if m.q.isCanceled(m.j) {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

var installWait = 15 * time.Minute // tests shorten it

// videoTools returns yt-dlp and Deno. Where they are missing, the job waits and offers to
// install them; ok is false when the person skips or nobody answers.
func (m *mirror) videoTools() (t youtubeTools, ok bool) {
	a := m.q.a
	if a == nil {
		return t, false
	}
	ready := func() bool { t = a.youtubeTools(); return t.ytdlp != "" && t.deno != "" }
	if ready() {
		return t, true
	}
	if _, _, err := ytAssets(runtime.GOOS, runtime.GOARCH); err != nil {
		return t, false
	}
	j := m.j
	m.q.set(j, func() {
		j.Status, j.Speed, j.Current = "attention", 0, ""
		j.Attention = &Attn{Kind: "install", Msg: "This video is not a plain MP4. Saving it needs yt-dlp on " + j.NodeName + ": install it?", Options: []string{"skip"}, Node: j.Node}
		j.logf("waiting: yt-dlp is not installed")
	})
	a.raiseFor([]string{j.Owner}, "transfer_attention", "", "Website backup needs yt-dlp", j.Name+": install yt-dlp to save the video, or skip it.", "warning")
	defer m.q.set(j, func() {
		j.Attention = nil
		if j.Status == "attention" {
			j.Status = "running"
		}
	})
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	end := time.After(installWait)
	for {
		select {
		case <-j.answer: // skip or cancel
			return t, false
		case <-end:
			return t, false
		case <-tick.C:
			if m.q.isCanceled(j) {
				return t, false
			}
			// the installer holds the lock until both programs are in place
			if ytInstallMu.TryLock() {
				found := ready()
				ytInstallMu.Unlock()
				if found {
					return t, true
				}
			}
		}
	}
}

// savedByYtdlp is one video yt-dlp put into the copy.
type savedByYtdlp struct {
	local, poster string
	size          int64
	info          youtubeInfo
}

// ytdlpSave fetches the video of a page into the copy's Videos folder.
func (m *mirror) ytdlpSave(ctx context.Context, t youtubeTools, tmpBase, page, id string, done int64) (out savedByYtdlp, err error) {
	dir, err := os.MkdirTemp(tmpBase, "at-video-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(dir)
	m.q.set(m.j, func() { m.j.Current = page })
	video, info, err := m.ytdlpFetch(ctx, t, dir, page, done)
	if err != nil {
		return out, err
	}
	out.info = info
	title := firstNonEmpty(info.Title, id)
	name := strings.TrimSpace(unsafeName.ReplaceAllString(title, "_"))
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	out.local = "Videos/" + name + " [" + id + "]" + filepath.Ext(video)
	m.q.set(m.j, func() { m.j.Current, m.j.Speed = path.Base(out.local), 0 })
	if fi, e := os.Stat(video); e == nil {
		out.size = fi.Size()
	}
	if !m.copyIn(video, out.local) {
		return out, errors.New(firstNonEmpty(m.lastErr, "the video could not be written to the destination"))
	}
	if m.copyIn(filepath.Join(dir, "video.jpg"), "Videos/"+id+".jpg") {
		out.poster = "Videos/" + id + ".jpg"
	}
	return out, nil
}

// noteFetched lists a video yt-dlp saved as its page's own.
func (m *mirror) noteFetched(page string, v savedByYtdlp) {
	m.mu.Lock()
	defer m.mu.Unlock()
	addr := page + "#yt-dlp"
	m.videos = append(m.videos, &foundVideo{URL: addr, Page: page, Kind: "file", Local: v.local})
	if m.mains == nil {
		m.mains = map[string]string{}
	}
	if u, err := url.Parse(page); err == nil {
		m.mains[keyOf(u)] = addr
	}
}

// ---------- the fallback for any site ----------

var playerFrameRe = regexp.MustCompile(`(?i)(youtube(-nocookie)?\.com/embed|player\.|/embed/|/player/|dailymotion\.com|vimeo\.com)`)

// videoSign: whether a page's markup shows that it has a video.
func videoSign(n *xhtml.Node) bool {
	if n.Type == xhtml.ElementNode {
		switch n.Data {
		case "video":
			if own, _ := ownVideo(n); own {
				return true
			}
		case "meta":
			p := strings.ToLower(getAttr(n, "property") + getAttr(n, "name"))
			if strings.HasPrefix(p, "og:video") || p == "og:type" && strings.HasPrefix(strings.ToLower(getAttr(n, "content")), "video") {
				return true
			}
		case "iframe":
			if playerFrameRe.MatchString(getAttr(n, "src") + " " + getAttr(n, "data-src")) {
				return true
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if videoSign(c) {
			return true
		}
	}
	return false
}

// wantsFallback: the pages the person asked for that have a video, but none saved as a file
// that plays.
func (m *mirror) wantsFallback() []*url.URL {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := append([]*url.URL{m.root}, m.pickList...)
	alone := len(entries) == 1 && m.depth == 0
	out, seen := []*url.URL{}, map[string]bool{}
	for _, p := range entries {
		k := keyOf(p)
		if seen[k] {
			continue
		}
		seen[k] = true
		sign, have := m.videoSigns[k] || len(m.captured[k]) > 0, false
		for _, v := range m.videos {
			vp, err := url.Parse(v.Page)
			mine := alone || err == nil && keyOf(vp) == k || m.mains[k] == v.URL
			if !mine {
				continue
			}
			sign = true
			if main := m.mains[k]; main != "" && main != v.URL {
				continue
			}
			ext := strings.ToLower(path.Ext(v.Local))
			plain := v.Kind == "file" && (ext == ".mp4" || ext == ".webm" || ext == ".m4v" || ext == ".mov")
			if v.Local != "" && (v.Mp4 != "" || plain) && !previewRe.MatchString(v.URL) {
				have = true
			}
		}
		if sign && !have {
			out = append(out, p)
		}
	}
	return out
}

// fallbackVideos runs yt-dlp for the pages that need it. It returns the player page to open
// the copy at ("" to keep the saved page), how many videos it added, and why any is missing.
func (m *mirror) fallbackVideos(tmpBase, savedStart string) (start string, n int, note string) {
	pages := m.wantsFallback()
	if len(pages) == 0 {
		return "", 0, ""
	}
	t, ok := m.videoTools()
	if m.q.isCanceled(m.j) {
		return "", 0, ""
	}
	if !ok {
		for _, p := range pages {
			m.skip(p.String(), "video not saved: it needs yt-dlp")
		}
		return "", 0, "The video was not saved: it is not a plain MP4, and yt-dlp is not installed on " + m.j.NodeName + "."
	}
	m.q.set(m.j, func() { m.j.Status, m.j.Current = "running", "Getting yt-dlp ready" })
	m.q.a.refreshYtdlp()
	t.ytdlp = m.q.a.toolPath("yt-dlp")
	ctx, cancel := m.cancelContext()
	defer cancel()
	m.mu.Lock()
	done := m.bytes
	m.mu.Unlock()
	for i, p := range pages {
		if m.q.isCanceled(m.j) {
			break
		}
		if done >= m.maxBytes {
			note = "A video was not saved: the backup reached its size limit."
			break
		}
		v, err := m.ytdlpSave(ctx, t, tmpBase, p.String(), "video-"+strconv.Itoa(i+1), done)
		if err != nil {
			if !m.q.isCanceled(m.j) {
				note = "The video was not saved: " + err.Error() + "."
				m.skip(p.String(), "video not saved: "+err.Error())
				m.noteSignIn(err)
			}
			continue
		}
		done += v.size
		m.noteFetched(p.String(), v)
		n++
		if keyOf(p) == keyOf(m.root) {
			title := firstNonEmpty(v.info.Title, m.title, p.Hostname())
			link := fmt.Sprintf(`<p><a href="%s">The saved page</a></p>`, html.EscapeString(escPath(savedStart)))
			if m.writeText("Video.html", youtubePage(title, p.String(), v.local, v.poster, v.info)+link) {
				start = "Video.html"
			}
		}
	}
	return start, n, note
}

// youtube saves the videos and a page for each. Returns the copy's first page and how many
// videos it holds.
func (m *mirror) youtube(t youtubeTools, tmpBase string, ids []string) (start string, n int, err error) {
	ctx, cancel := m.cancelContext()
	defer cancel()
	m.q.set(m.j, func() { m.j.Status, m.j.Current = "running", "Getting yt-dlp ready" })
	if m.q.a != nil {
		m.q.a.refreshYtdlp()
		t.ytdlp = m.q.a.toolPath("yt-dlp")
	}
	m.q.set(m.j, func() {
		m.j.Files = len(ids)
		m.j.logf("YouTube: saving %d video(s) with yt-dlp", len(ids))
	})
	if t.ffmpeg == "" {
		m.q.set(m.j, func() {
			m.j.logf("ffmpeg is not on this device: the video is saved in the lower quality that needs no joining")
		})
	}
	type page struct{ file, title string }
	pages := []page{}
	var done int64
	for _, id := range ids {
		if m.q.isCanceled(m.j) {
			break
		}
		watch := "https://www.youtube.com/watch?v=" + id
		if done >= m.maxBytes {
			m.skip(watch, "size limit reached")
			continue
		}
		v, ferr := m.ytdlpSave(ctx, t, tmpBase, watch, id, done)
		if ferr != nil {
			if m.q.isCanceled(m.j) {
				break
			}
			err = ferr
			m.skip(watch, ferr.Error())
			m.noteSignIn(ferr)
			continue
		}
		done += v.size
		title := firstNonEmpty(v.info.Title, id)
		file := id + ".html"
		if len(ids) == 1 {
			file = "index.html"
		}
		if !m.writeText(file, youtubePage(title, watch, v.local, v.poster, v.info)) {
			continue
		}
		pages = append(pages, page{file, title})
		m.mu.Lock()
		if len(pages) == 1 {
			m.title = title
		}
		m.pages++
		m.mu.Unlock()
		m.noteFetched(watch, v)
		m.q.set(m.j, func() { m.j.Done, m.j.Total = done, done })
	}
	if len(pages) == 0 {
		if err == nil {
			err = errors.New("no video was saved")
		}
		return "", 0, err
	}
	start = pages[0].file
	if len(pages) > 1 {
		start = "index.html"
		var b strings.Builder
		fmt.Fprintf(&b, youtubeHead+`<h1>Saved videos</h1><ul>`, "Saved videos")
		for _, p := range pages {
			fmt.Fprintf(&b, `<li><a href="%s">%s</a></li>`, html.EscapeString(escPath(p.file)), html.EscapeString(p.title))
		}
		b.WriteString("</ul>")
		m.writeText(start, b.String())
	}
	return start, len(pages), nil
}

const youtubeHead = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>body{font:15px system-ui,sans-serif;margin:0 auto;padding:16px;max-width:1100px;background:#0f0f0f;color:#f1f1f1}video{width:100%%;max-height:80vh;background:#000}a{color:#8ab4ff}h1{font-size:20px}small{color:#aaa}pre{white-space:pre-wrap;word-break:break-word;font:14px system-ui,sans-serif}li{margin:8px 0}</style>`

func youtubePage(title, watch, video, poster string, info youtubeInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, youtubeHead, html.EscapeString(title))
	p := ""
	if poster != "" {
		p = ` poster="` + html.EscapeString(escPath(poster)) + `"`
	}
	fmt.Fprintf(&b, `<video controls preload="metadata" src="%s"%s></video><h1>%s</h1><small>`, html.EscapeString(escPath(video)), p, html.EscapeString(title))
	if info.Uploader != "" {
		b.WriteString(html.EscapeString(info.Uploader) + " · ")
	}
	if d, err := time.Parse("20060102", info.UploadDate); err == nil {
		b.WriteString(d.Format("2 January 2006") + " · ")
	}
	if info.Duration != "" {
		b.WriteString(html.EscapeString(info.Duration) + " · ")
	}
	fmt.Fprintf(&b, `<a href="%s">Original page</a></small><pre>%s</pre>`, html.EscapeString(watch), html.EscapeString(info.Description))
	return b.String()
}

// copyIn copies a file of this computer into the copy's folder.
func (m *mirror) copyIn(from, to string) bool {
	f, err := os.Open(from)
	if err != nil {
		return false
	}
	defer f.Close()
	return m.save(m.base+"/"+to, f)
}

func (m *mirror) writeText(to, body string) bool {
	return m.save(m.base+"/"+to, strings.NewReader(body))
}
