package main

// ---------- YouTube videos in a website backup ----------
//
// A YouTube watch page is an application: its player asks YouTube for the video in pieces while
// it plays, so a saved copy of the page has nothing to play without the internet. For a YouTube
// video, a backup instead fetches the video with yt-dlp (with Deno, which it needs for
// YouTube) and writes a plain page of its own around it. Nothing is signed in and no cookies go
// with it: private, members-only, age-restricted and paid videos stay unavailable, and yt-dlp
// does not take apart DRM. Both programs are installed only when an administrator presses
// Install.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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

func youtubeArgs(t youtubeTools, dir, id string, maxBytes int64) []string {
	a := []string{"--ignore-config", "--no-plugin-dirs", "--no-playlist", "--no-cache-dir", "--no-colors",
		"--newline", "--progress", "--progress-template", "download:at-progress %(progress.downloaded_bytes)s %(progress.total_bytes,progress.total_bytes_estimate)s %(progress.speed)s",
		"--match-filters", "!is_live", "--max-filesize", strconv.FormatInt(maxBytes, 10),
		"--write-info-json", "--write-thumbnail", "-o", filepath.Join(dir, "%(id)s.%(ext)s")}
	if t.deno != "" {
		a = append(a, "--no-js-runtimes", "--js-runtimes", "deno:"+t.deno)
	}
	if t.ffmpeg != "" { // H.264 and AAC play everywhere the copy is opened
		a = append(a, "--ffmpeg-location", t.ffmpeg, "-S", "vcodec:h264,res,acodec:m4a", "--merge-output-format", "mp4", "--convert-thumbnails", "jpg")
	} else { // without ffmpeg only a file that already has picture and sound together
		a = append(a, "-f", "b[ext=mp4]/b")
	}
	return append(a, "--", "https://www.youtube.com/watch?v="+id)
}

// youtubeWhy turns yt-dlp's error into words.
func youtubeWhy(last string) string {
	l := strings.ToLower(last)
	switch {
	case strings.Contains(l, "not a bot"):
		return "YouTube wants a sign-in from this connection before it gives out the video (its bot check). Action Tunnel does not sign in for this; try again later or from another connection"
	case strings.Contains(l, "private video") || strings.Contains(l, "members-only") || strings.Contains(l, "sign in to confirm your age") || strings.Contains(l, "join this channel") || strings.Contains(l, "requires payment"):
		return "this video needs a sign-in, a membership or payment, which Action Tunnel does not use"
	case strings.Contains(l, "drm"):
		return "this video is protected (DRM) and cannot be saved"
	case last == "":
		return "yt-dlp gave no video (live streams and videos over the size limit are left out)"
	}
	return strings.TrimSpace(strings.TrimPrefix(last, "ERROR:"))
}

// youtubeFetch downloads one video into dir.
func (m *mirror) youtubeFetch(ctx context.Context, t youtubeTools, dir, id string, done int64) (video string, info youtubeInfo, err error) {
	cmd := exec.CommandContext(ctx, t.ytdlp, youtubeArgs(t, dir, id, m.maxBytes-done)...)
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
	if b, err := os.ReadFile(filepath.Join(dir, id+".info.json")); err == nil {
		json.Unmarshal(b, &info)
	}
	for _, ext := range []string{"mp4", "webm", "mkv"} {
		if p := filepath.Join(dir, id+"."+ext); fileExists(p) && werr == nil {
			return p, info, nil
		}
	}
	return "", info, errors.New(youtubeWhy(last))
}

// youtube saves the videos and a page for each. Returns the copy's first page and how many
// videos it holds.
func (m *mirror) youtube(t youtubeTools, tmpBase string, ids []string) (start string, n int, err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
		dir, derr := os.MkdirTemp(tmpBase, "at-youtube-")
		if derr != nil {
			return "", 0, derr
		}
		m.q.set(m.j, func() { m.j.Current = watch })
		video, info, ferr := m.youtubeFetch(ctx, t, dir, id, done)
		if ferr != nil {
			os.RemoveAll(dir)
			if m.q.isCanceled(m.j) {
				break
			}
			err = ferr
			m.skip(watch, ferr.Error())
			continue
		}
		title := firstNonEmpty(info.Title, id)
		name := strings.TrimSpace(unsafeName.ReplaceAllString(title, "_"))
		if r := []rune(name); len(r) > 80 {
			name = string(r[:80])
		}
		local := "Videos/" + name + " [" + id + "]" + filepath.Ext(video)
		m.q.set(m.j, func() { m.j.Current, m.j.Speed = path.Base(local), 0 })
		saved := m.copyIn(video, local)
		poster := ""
		if saved && m.copyIn(filepath.Join(dir, id+".jpg"), "Videos/"+id+".jpg") {
			poster = "Videos/" + id + ".jpg"
		}
		if fi, e := os.Stat(video); e == nil {
			done += fi.Size()
		}
		os.RemoveAll(dir)
		if !saved {
			err = errors.New(firstNonEmpty(m.lastErr, "the video could not be written to the destination"))
			continue
		}
		file := id + ".html"
		if len(ids) == 1 {
			file = "index.html"
		}
		if !m.writeText(file, youtubePage(title, watch, local, poster, info)) {
			continue
		}
		pages = append(pages, page{file, title})
		m.mu.Lock()
		if len(pages) == 1 {
			m.title = title
		}
		m.videos = append(m.videos, &foundVideo{URL: watch, Page: watch, Kind: "file", Local: local})
		if m.mains == nil {
			m.mains = map[string]string{}
		}
		m.mains[watch] = watch
		m.pages++
		m.mu.Unlock()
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
	fmt.Fprintf(&b, `<a href="%s">On YouTube</a></small><pre>%s</pre>`, html.EscapeString(watch), html.EscapeString(info.Description))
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
