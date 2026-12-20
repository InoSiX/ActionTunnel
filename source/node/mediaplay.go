package main

// ---------- 0.8.7: AVI, MKV and other files a browser cannot open ----------
//
// The Windows app's player (WebView2, like Chrome and Edge) opens MP4 and WebM only. When it
// cannot open a file, the page asks GET /api/fs/play?loc=…&probe=1 what the file holds, then
// GET /api/fs/play?loc=…&t=…&v=c|x&a=c|x for the file as fragmented MP4 from second t, which
// it feeds to its player through Media Source Extensions. ffmpeg copies the picture and the
// sound where the player can take them as they are (H.264 in an MKV: no work at all) and
// converts only what it cannot take (DivX/Xvid pictures in an AVI, AC-3 or DTS sound).
// Timestamps stay the file's own (-copyts), so the player's clock is the file's clock and
// Watch Together keeps everyone on the same second, as with a file the player opens itself.
//
// ffmpeg runs on the device that was asked (the viewer's own Action Tunnel: a PC does the
// work, not the NAS), reading the file through the cluster as the player would. A device
// without ffmpeg answers needFfmpeg, and the page offers POST /api/ffmpeg/install, which
// downloads ffmpeg for this device, as rclone is installed.

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ulikunitz/xz"
)

// ownFfmpeg is where Action Tunnel puts the ffmpeg it downloads (in its data folder).
func (a *App) ownFfmpeg() string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	return filepath.Join(a.dir, "bin", name)
}

// ffmpegPath finds ffmpeg: one installed by Action Tunnel, one next to it, the system's,
// and on a Synology the copies its packages bring.
func (a *App) ffmpegPath() string {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	cands := []string{}
	if a != nil && a.dir != "" {
		cands = append(cands, filepath.Join(a.dir, "bin", name))
	}
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), name))
	}
	for _, p := range cands {
		if fileExists(p) {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if runtime.GOOS == "linux" {
		for _, p := range []string{"/var/packages/ffmpeg7/target/bin/ffmpeg", "/var/packages/ffmpeg6/target/bin/ffmpeg", "/var/packages/ffmpeg/target/bin/ffmpeg",
			"/usr/local/bin/ffmpeg", "/usr/bin/ffmpeg", "/bin/ffmpeg", "/var/packages/CodecPack/target/bin/ffmpeg41"} {
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

// mediaStream is one stream of a file, as ffmpeg describes it.
type mediaStream struct {
	Index int    `json:"-"`
	Codec string `json:"codec"`
	Desc  string `json:"-"`
	Copy  string `json:"copy,omitempty"` // the MSE codec string when it can go into MP4 as it is
}

type audioCodecOpt struct {
	ID    string `json:"id"`    // query param value: aac, opus, mp3, flac
	Codec string `json:"codec"` // MSE codec string: mp4a.40.2, opus, mp4a.6B, flac
}

type mediaProbe struct {
	Dur    float64         `json:"dur"`
	Video  *mediaStream    `json:"video,omitempty"`
	Audio  *mediaStream    `json:"audio,omitempty"`
	VX     string          `json:"vx"`               // the codec string of a converted picture
	VXEnc  string          `json:"vxEnc,omitempty"`  // ffmpeg encoder used when converting video
	VXHW   bool            `json:"vxHw,omitempty"`   // true when VXEnc is a hardware encoder
	AX     string          `json:"ax"`               // and of default converted sound
	AXOpts []audioCodecOpt `json:"axOpts,omitempty"` // browser-selectable audio codecs this ffmpeg can encode
}

var (
	reDur    = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)
	reStream = regexp.MustCompile(`Stream #0:(\d+)[^:]*: (Video|Audio): ([A-Za-z0-9_]+)(.*)`)
)

// parseProbe reads what "ffmpeg -i" says about a file: its length, its first picture
// (not a cover picture) and its first sound.
func parseProbe(out string) mediaProbe {
	var p mediaProbe
	if m := reDur.FindStringSubmatch(out); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		s, _ := strconv.ParseFloat(m[3], 64)
		p.Dur = float64(h*3600+mi*60) + s
	}
	for _, line := range strings.Split(out, "\n") {
		m := reStream.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		idx, _ := strconv.Atoi(m[1])
		st := &mediaStream{Index: idx, Codec: m[3], Desc: m[4]}
		if m[2] == "Video" {
			if p.Video != nil || strings.Contains(st.Desc, "attached pic") {
				continue
			}
			st.Copy = videoCopyCodec(st)
			p.Video = st
		} else if p.Audio == nil {
			st.Copy = audioCopyCodec(st)
			p.Audio = st
		}
	}
	p.VX, p.AX = "avc1.640028", "mp4a.40.2"
	p.AXOpts = []audioCodecOpt{{ID: "aac", Codec: "mp4a.40.2"}}
	return p
}

// videoCopyCodec is the codec string of a picture that MP4 can carry as it is; the page asks
// its player whether it can play it, and asks for a converted picture when not.
func videoCopyCodec(s *mediaStream) string {
	d := s.Desc
	tenBit := strings.Contains(d, "10le") || strings.Contains(d, "12le") || strings.Contains(d, "422") || strings.Contains(d, "444")
	switch s.Codec {
	case "h264":
		if tenBit {
			return "" // browsers play 8-bit 4:2:0 H.264 only
		}
		switch {
		case strings.Contains(d, "(Constrained Baseline"), strings.Contains(d, "(Baseline"):
			return "avc1.42E01E"
		case strings.Contains(d, "(Main"):
			return "avc1.4D401F"
		}
		return "avc1.640028"
	case "hevc":
		if strings.Contains(d, "Main 10") || tenBit {
			return "hvc1.2.4.L120.90"
		}
		return "hvc1.1.6.L120.90"
	case "vp9":
		return "vp09.00.40.08"
	case "av1":
		return "av01.0.08M.08"
	}
	return ""
}

func audioCopyCodec(s *mediaStream) string {
	switch s.Codec {
	case "aac":
		if strings.Contains(s.Desc, "HE-AAC") {
			return "mp4a.40.5"
		}
		return "mp4a.40.2"
	case "mp3":
		return "mp4a.6B"
	case "opus":
		return "opus"
	case "flac":
		return "flac"
	}
	// AC-3, E-AC-3, DTS, TrueHD...: converted to AAC. Edge can say yes to "ac-3" and "ec-3" and
	// then play no sound in the app's browser, and Chrome, Firefox and WebKitGTK cannot play them.
	return ""
}

var ffEncoders = struct {
	sync.Mutex
	bin, list string
}{}

func ffEncoderList(ff string) string {
	ffEncoders.Lock()
	defer ffEncoders.Unlock()
	if ffEncoders.bin != ff || ffEncoders.list == "" {
		cmd := exec.Command(ff, "-hide_banner", "-encoders")
		hideWindow(cmd)
		out, err := cmd.Output()
		if err != nil || len(out) == 0 {
			return ""
		}
		ffEncoders.bin, ffEncoders.list = ff, string(out)
	}
	return ffEncoders.list
}

type ffEncSpec struct {
	name string
	pix  string // nv12 for hardware encoders, yuv420p for software
	hw   bool
	args []string
}

// h264Candidates lists H.264 encoders in preference order: hardware first (real-probed so a
// missing GPU/driver falls through cleanly), then software fallback.
var h264Candidates = []ffEncSpec{
	{name: "h264_nvenc", pix: "nv12", hw: true, args: []string{"-c:v", "h264_nvenc", "-preset", "p4", "-b:v", "6M"}},
	{name: "h264_qsv", pix: "nv12", hw: true, args: []string{"-c:v", "h264_qsv", "-b:v", "6M"}},
	{name: "h264_amf", pix: "nv12", hw: true, args: []string{"-c:v", "h264_amf", "-b:v", "6M"}},
	{name: "h264_videotoolbox", pix: "nv12", hw: true, args: []string{"-c:v", "h264_videotoolbox", "-b:v", "6M"}},
	{name: "h264_vaapi", pix: "nv12", hw: true, args: []string{"-c:v", "h264_vaapi", "-b:v", "6M"}},
	{name: "h264_v4l2m2m", pix: "yuv420p", hw: true, args: []string{"-c:v", "h264_v4l2m2m", "-b:v", "6M"}},
	{name: "libx264", pix: "yuv420p", hw: false, args: []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-profile:v", "high", "-level", "4.0"}},
	{name: "libopenh264", pix: "yuv420p", hw: false, args: []string{"-c:v", "libopenh264", "-b:v", "6M"}},
	{name: "h264_mf", pix: "nv12", hw: false, args: []string{"-c:v", "h264_mf", "-b:v", "6M", "-rate_control", "quality"}},
}

var h264ProbeCache = struct {
	sync.Mutex
	bin  string
	at   time.Time
	spec *ffEncSpec
}{}

// probeSingleH264 tests one encoder on a short synthetic clip so hardware encoders that ffmpeg
// merely lists (without a usable GPU/driver) are skipped cleanly.
func probeSingleH264(ff string, c ffEncSpec) bool {
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=15:duration=0.4",
		"-pix_fmt", c.pix}
	args = append(args, c.args...)
	args = append(args, "-f", "null", "-")
	cmd := exec.Command(ff, args...)
	hideWindow(cmd)
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(8 * time.Second):
		cmd.Process.Kill()
		return false
	}
}

// pickH264Encoder returns the best working H.264 encoder for ff, probing hardware encoders first
// and caching the result for 6 hours.
func pickH264Encoder(ff string) (ffEncSpec, bool) {
	h264ProbeCache.Lock()
	if h264ProbeCache.bin == ff && h264ProbeCache.spec != nil && time.Since(h264ProbeCache.at) < 6*time.Hour {
		sp := *h264ProbeCache.spec
		h264ProbeCache.Unlock()
		return sp, true
	}
	h264ProbeCache.Unlock()

	list := ffEncoderList(ff)
	has := func(n string) bool { return strings.Contains(list, " "+n+" ") }
	for _, c := range h264Candidates {
		if !has(c.name) {
			continue
		}
		if probeSingleH264(ff, c) {
			sp := c
			h264ProbeCache.Lock()
			h264ProbeCache.bin, h264ProbeCache.at, h264ProbeCache.spec = ff, time.Now(), &sp
			h264ProbeCache.Unlock()
			logf("watch together: H.264 encoder %s (hardware=%v)", c.name, c.hw)
			return c, true
		}
	}
	return ffEncSpec{}, false
}

// h264Encoder picks the ffmpeg arguments of the best working H.264 encoder.
func h264Encoder(ff string) []string {
	sp, ok := pickH264Encoder(ff)
	if !ok {
		return nil
	}
	return sp.args
}

// audioEncOptions returns browser-compatible audio transcode options supported by this ffmpeg.
func audioEncOptions(ff string) []audioCodecOpt {
	list := ffEncoderList(ff)
	has := func(n string) bool { return strings.Contains(list, " "+n+" ") }
	var out []audioCodecOpt
	if has("libfdk_aac") || has("aac") || list == "" {
		out = append(out, audioCodecOpt{ID: "aac", Codec: "mp4a.40.2"})
	}
	if has("libopus") {
		out = append(out, audioCodecOpt{ID: "opus", Codec: "opus"})
	}
	if has("libmp3lame") {
		out = append(out, audioCodecOpt{ID: "mp3", Codec: "mp4a.6B"})
	}
	if has("flac") {
		out = append(out, audioCodecOpt{ID: "flac", Codec: "flac"})
	}
	if len(out) == 0 {
		out = append(out, audioCodecOpt{ID: "aac", Codec: "mp4a.40.2"})
	}
	return out
}

func audioEncoderArgs(ff, want string) []string {
	list := ffEncoderList(ff)
	has := func(n string) bool { return strings.Contains(list, " "+n+" ") }
	switch strings.ToLower(strings.TrimSpace(want)) {
	case "opus":
		if has("libopus") {
			return []string{"-c:a", "libopus", "-b:a", "128k", "-ac", "2", "-ar", "48000", "-strict", "-2"}
		}
	case "mp3":
		if has("libmp3lame") {
			return []string{"-c:a", "libmp3lame", "-b:a", "192k", "-ac", "2"}
		}
	case "flac":
		if has("flac") {
			return []string{"-c:a", "flac", "-ac", "2"}
		}
	case "aac", "":
		if has("libfdk_aac") {
			return []string{"-c:a", "libfdk_aac", "-b:a", "192k", "-ac", "2"}
		}
		if has("aac") || list == "" {
			return []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2"}
		}
	}
	// fallback to first available encoder
	for _, opt := range audioEncOptions(ff) {
		if opt.ID != strings.ToLower(strings.TrimSpace(want)) {
			switch opt.ID {
			case "aac":
				return []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2"}
			case "opus":
				return []string{"-c:a", "libopus", "-b:a", "128k", "-ac", "2", "-ar", "48000", "-strict", "-2"}
			case "mp3":
				return []string{"-c:a", "libmp3lame", "-b:a", "192k", "-ac", "2"}
			case "flac":
				return []string{"-c:a", "flac", "-ac", "2"}
			}
		}
	}
	return []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2"}
}

// playArgs is the ffmpeg command line for the file from second t, the picture and the
// sound copied (c) or converted (x). ac selects the target audio codec when converting.
func playArgs(ff, in string, p mediaProbe, t float64, vm, am string, ac ...string) ([]string, ffEncSpec, error) {
	var usedEnc ffEncSpec
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if strings.HasPrefix(in, "http://") {
		args = append(args, "-reconnect", "1", "-reconnect_on_network_error", "1")
	}
	if t > 0 {
		args = append(args, "-ss", strconv.FormatFloat(t, 'f', 3, 64))
	}
	args = append(args, "-i", in, "-copyts", "-start_at_zero", "-sn", "-dn")
	if p.Video != nil {
		args = append(args, "-map", "0:"+strconv.Itoa(p.Video.Index))
		if vm == "c" && p.Video.Copy != "" {
			args = append(args, "-c:v", "copy")
			if p.Video.Codec == "hevc" {
				args = append(args, "-tag:v", "hvc1")
			}
		} else {
			sp, ok := pickH264Encoder(ff)
			if !ok {
				return nil, ffEncSpec{}, errors.New("this ffmpeg has no H.264 encoder to convert the picture with")
			}
			usedEnc = sp
			args = append(args, sp.args...)
			// 8-bit 4:2:0 at most 1080p, a key frame every 2 seconds so the player can start
			// quickly and fragments stay small
			args = append(args, "-pix_fmt", sp.pix, "-vf", "scale='min(1920,iw)':-2", "-force_key_frames", "expr:gte(t,n_forced*2)")
		}
	}
	if p.Audio != nil {
		args = append(args, "-map", "0:"+strconv.Itoa(p.Audio.Index))
		if am == "c" && p.Audio.Copy != "" {
			args = append(args, "-c:a", "copy")
		} else {
			want := ""
			if len(ac) > 0 {
				want = ac[0]
			}
			args = append(args, audioEncoderArgs(ff, want)...)
		}
	}
	// the MP4 muxer starts every output at 0 unless told not to (frag_discont, no edit list,
	// negative times only shifted at the very start): the player must see the file's own times
	args = append(args, "-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof+frag_discont", "-use_editlist", "0",
		"-avoid_negative_ts", "make_non_negative", "-frag_duration", "2000000", "pipe:1")
	return args, usedEnc, nil
}

// storeURL serves one file of any store (another device, a NAS share, cloud storage) to
// ffmpeg on this device, at a random address on 127.0.0.1, with byte ranges so ffmpeg can
// seek (AVI and MKV keep their index at the end). It stops with ctx.
func storeURL(ctx context.Context, st Store, p string, size int64) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	b := make([]byte, 16)
	rand.Read(b)
	tok := "/" + hex.EncodeToString(b)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tok {
			http.NotFound(w, r)
			return
		}
		from, to := int64(0), size-1
		ranged := false
		if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") {
			a, z, _ := strings.Cut(strings.TrimPrefix(rg, "bytes="), "-")
			if v, err := strconv.ParseInt(a, 10, 64); err == nil {
				from, ranged = v, true
			}
			if v, err := strconv.ParseInt(z, 10, 64); err == nil && v < size {
				to = v
			}
		}
		if from >= size || from > to {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			w.WriteHeader(416)
			return
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(to-from+1, 10))
		if ranged {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, size))
			w.WriteHeader(206)
		}
		if r.Method == http.MethodHead {
			return
		}
		rd, err := st.Open(p, from)
		if err != nil {
			return
		}
		defer rd.Close()
		io.CopyBuffer(w, io.LimitReader(rd, to-from+1), make([]byte, 256<<10))
	})}
	go srv.Serve(ln)
	go func() { <-ctx.Done(); srv.Close() }()
	return "http://" + ln.Addr().String() + tok, nil
}

func ffProbe(ctx context.Context, ff, in string) (mediaProbe, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-nostdin", "-i", in)
	hideWindow(cmd)
	out, _ := cmd.CombinedOutput() // "-i" alone ends with "At least one output file must be specified"
	p := parseProbe(string(out))
	if p.Video == nil && p.Audio == nil {
		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		if ctx.Err() != nil {
			msg = "it took too long to read"
		}
		return p, errors.New("ffmpeg could not read this file: " + msg)
	}
	return p, nil
}

func (a *App) hFsPlay(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	ff := a.ffmpegPath()
	a.mu.Lock()
	self, name := a.node.NodeID, a.node.Name
	remote := l.Kind == "n" && l.ID != self
	if l.Kind == "s" {
		if s := decode[StorageRec](a.recGet("storage", l.ID)); s != nil {
			if v := a.storageViaLocked(s); v != "" && v != self && a.isOnline(v) {
				remote = true
			}
		}
	}
	a.mu.Unlock()
	if ff == "" {
		// this device installs it (the page offers to). Passing the call on to the device that
		// holds the file was tried and dropped: a NAS on an older version answered "not found",
		// and the page told the user to update instead of offering ffmpeg.
		writeJSON(w, 424, map[string]any{"error": "Playing this kind of file needs ffmpeg on " + name + ".", "needFfmpeg": true, "node": self, "nodeName": name})
		return
	}
	if remote && c.Proxied {
		fail(w, 400, "that location is not on this device")
		return
	}
	var auth func(target, method, p string) string
	if remote {
		auth = func(target, method, p string) string {
			as, _ := a.userAssert(c, target, method, p)
			return as
		}
	}
	st, err := a.openStore(l, auth)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	in := ""
	if ls, ok := st.(*localStore); ok {
		if in, err = ls.abs(l.Path); err != nil {
			fail(w, 404, err.Error())
			return
		}
	} else {
		e, err := st.Stat(l.Path)
		if err != nil || e.Dir {
			fail(w, 404, "not a file")
			return
		}
		if in, err = storeURL(ctx, st, l.Path, e.Size); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	a.servePlay(ctx, cancel, w, r, ff, in)
}

// servePlay answers a probe, or streams the file as fragmented MP4, from ffmpeg reading in.
func (a *App) servePlay(ctx context.Context, cancel func(), w http.ResponseWriter, r *http.Request, ff, in string) {
	p, err := ffProbe(ctx, ff, in)
	if err != nil {
		fail(w, 415, err.Error())
		return
	}
	q := r.URL.Query()
	if q.Get("probe") == "1" {
		if sp, ok := pickH264Encoder(ff); ok {
			p.VXEnc, p.VXHW = sp.name, sp.hw
		}
		p.AXOpts = audioEncOptions(ff)
		if len(p.AXOpts) > 0 {
			p.AX = p.AXOpts[0].Codec
		}
		writeJSON(w, 200, p)
		return
	}
	t, _ := strconv.ParseFloat(q.Get("t"), 64)
	if t < 0 || (p.Dur > 0 && t > p.Dur) {
		t = 0
	}
	vm, am := q.Get("v"), q.Get("a")
	args, usedEnc, err := playArgs(ff, in, p, t, vm, am, q.Get("ac"))
	if err != nil {
		fail(w, 415, err.Error())
		return
	}
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindow(cmd)
	var stderr strings.Builder
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4096}
	out, err := cmd.StdoutPipe()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		fail(w, 500, "cannot start ffmpeg: "+err.Error())
		return
	}
	defer cmd.Wait()
	// nothing is sent until ffmpeg has written its first bytes, so a failure is an answer
	first := make([]byte, 64<<10)
	n, rerr := io.ReadAtLeast(out, first, 1)
	if n == 0 {
		cancel()
		cmd.Wait()
		msg := strings.TrimSpace(stderr.String())
		if msg == "" && rerr != nil {
			msg = rerr.Error()
		}
		fail(w, 500, "ffmpeg could not convert this file: "+msg)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	if p.Video != nil {
		if usedEnc.name != "" {
			w.Header().Set("X-AT-Video-Mode", "transcode")
			w.Header().Set("X-AT-Video-Encoder", usedEnc.name)
			if usedEnc.hw {
				w.Header().Set("X-AT-Video-HW", "1")
			}
		} else if vm == "c" && p.Video.Copy != "" {
			w.Header().Set("X-AT-Video-Mode", "copy")
		}
	}
	w.WriteHeader(200)
	w.Write(first[:n])
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 256<<10)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(b []byte) (int, error) {
	if l.n > 0 {
		k := len(b)
		if k > l.n {
			k = l.n
		}
		l.w.Write(b[:k])
		l.n -= k
	}
	return len(b), nil
}

// ffmpegInstall is the one download this device runs at a time, as GET /api/ffmpeg/install
// reports it to the page (0.8.7b: the page shows the download's size, speed and time left,
// then the unpacking, instead of a toast and a long wait).
var ffmpegInstall struct {
	sync.Mutex
	st ffmpegState
}

type ffmpegState struct {
	State   string  `json:"state"` // "", downloading, unpacking, done, error
	Got     int64   `json:"got"`
	Total   int64   `json:"total"`
	Rate    float64 `json:"rate"` // bytes a second, over the last few seconds
	Version string  `json:"version,omitempty"`
	Error   string  `json:"error,omitempty"`
	Started int64   `json:"started,omitempty"`
}

func ffmpegSet(f func(s *ffmpegState)) {
	ffmpegInstall.Lock()
	f(&ffmpegInstall.st)
	ffmpegInstall.Unlock()
}

func (a *App) hFfmpegStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	ffmpegInstall.Lock()
	st := ffmpegInstall.st
	ffmpegInstall.Unlock()
	if st.State == "" && a.ffmpegPath() != "" {
		st.State = "done"
	}
	writeJSON(w, 200, st)
}

// ffmpegDownload is where a static ffmpeg build for this system comes from (BtbN's builds
// on GitHub, GPL, with x264).
func ffmpegDownload() (string, error) {
	base := "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-"
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return base + "win64-gpl.zip", nil
	case "windows/arm64":
		return base + "winarm64-gpl.zip", nil
	case "linux/amd64":
		return base + "linux64-gpl.tar.xz", nil
	case "linux/arm64":
		return base + "linuxarm64-gpl.tar.xz", nil
	}
	return "", errors.New("there is no ffmpeg download for this system; install ffmpeg on it by hand")
}

// hFfmpegInstall starts downloading ffmpeg for this device into the data folder (bin/ffmpeg)
// and answers at once; GET /api/ffmpeg/install follows it.
func (a *App) hFfmpegInstall(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master && !c.U.can("nas.edit", "*") {
		fail(w, 403, "only the master or a user who may add storage can install ffmpeg")
		return
	}
	already, err := a.startFfmpegInstall(c)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "already": already})
}

// startFfmpegInstall starts the download in the background (0.8.8: shared with Install
// missing programs on a device's page); already is true when one is running.
func (a *App) startFfmpegInstall(c *Ctx) (already bool, err error) {
	u, err := ffmpegDownload()
	if err != nil {
		return false, err
	}
	ffmpegInstall.Lock()
	if s := ffmpegInstall.st.State; s == "downloading" || s == "unpacking" {
		ffmpegInstall.Unlock()
		return true, nil
	}
	ffmpegInstall.st = ffmpegState{State: "downloading", Started: time.Now().Unix()}
	ffmpegInstall.Unlock()
	dir := filepath.Join(a.dir, "bin")
	os.MkdirAll(dir, 0o755)
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	dst := filepath.Join(dir, name)
	go func() {
		if err := downloadFfmpeg(u, dir, dst, name); err != nil {
			ffmpegSet(func(s *ffmpegState) { s.State, s.Error = "error", "cannot install ffmpeg: "+err.Error() })
			a.auditLog(c, "ffmpeg.install", err.Error(), false)
			return
		}
		cmd := exec.Command(dst, "-hide_banner", "-version")
		hideWindow(cmd)
		ver, err := cmd.Output()
		if err != nil || !strings.HasPrefix(string(ver), "ffmpeg version") {
			// a download that does not run is not an install
			os.Remove(dst)
			msg := "the downloaded ffmpeg does not run on this device"
			if err != nil {
				msg += ": " + err.Error()
			}
			ffmpegSet(func(s *ffmpegState) { s.State, s.Error = "error", msg })
			a.auditLog(c, "ffmpeg.install", msg, false)
			return
		}
		line, _, _ := strings.Cut(string(ver), "\n")
		line = strings.TrimSpace(line)
		ffmpegSet(func(s *ffmpegState) { s.State, s.Version = "done", line })
		a.auditLog(c, "ffmpeg.install", line, true)
	}()
	return false, nil
}

// progressReader counts what was read, for the install's progress.
type progressReader struct {
	r      io.Reader
	got    int64
	mark   time.Time
	markAt int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.got += int64(n)
	if now := time.Now(); now.Sub(p.mark) >= 500*time.Millisecond {
		rate := float64(p.got-p.markAt) / now.Sub(p.mark).Seconds()
		p.mark, p.markAt = now, p.got
		got := p.got
		ffmpegSet(func(s *ffmpegState) {
			s.Got = got
			if s.Rate == 0 {
				s.Rate = rate
			} else {
				s.Rate = s.Rate*0.7 + rate*0.3
			}
		})
	}
	return n, err
}

func downloadFfmpeg(u, dir, dst, name string) error {
	resp, err := (&http.Client{Timeout: 20 * time.Minute}).Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download answered %d", resp.StatusCode)
	}
	arc := filepath.Join(dir, "ffmpeg-download.tmp")
	f, err := os.Create(arc)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	ffmpegSet(func(s *ffmpegState) { s.Total = total })
	pr := &progressReader{r: resp.Body, mark: time.Now()}
	_, err = io.Copy(f, io.LimitReader(pr, 600<<20))
	f.Close()
	got := pr.got
	ffmpegSet(func(s *ffmpegState) { s.Got, s.State = got, "unpacking" })
	defer os.Remove(arc)
	if err != nil {
		return err
	}
	tmp := dst + ".new"
	os.Remove(tmp)
	if strings.HasSuffix(u, ".zip") {
		zr, err := zip.OpenReader(arc)
		if err != nil {
			return errors.New("the download is not a zip file")
		}
		defer zr.Close()
		found := false
		for _, zf := range zr.File {
			if path.Base(zf.Name) != name || path.Base(path.Dir(zf.Name)) != "bin" {
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
			if err == nil {
				_, err = io.Copy(out, io.LimitReader(rc, 600<<20))
				out.Close()
			}
			rc.Close()
			if err != nil {
				return err
			}
			found = true
			break
		}
		if !found {
			return errors.New("ffmpeg was not found in the download")
		}
	} else {
		// .tar.xz, unpacked here (after 1.0.1): a Synology has no xz, so "tar -xJf" failed
		// there and the NAS never got ffmpeg for video thumbnails
		if err := untarXzFile(arc, "bin/"+name, tmp); err != nil {
			return err
		}
		os.Chmod(tmp, 0o755)
	}
	os.Remove(dst)
	return os.Rename(tmp, dst)
}

// untarXzFile copies the one file of a .tar.xz whose path ends in suffix to dst.
func untarXzFile(arc, suffix, dst string) error {
	f, err := os.Open(arc)
	if err != nil {
		return err
	}
	defer f.Close()
	// BtbN packs with a 256 MB dictionary (xz -9e); the decoder needs that much room
	xr, err := xz.ReaderConfig{DictCap: 1 << 28}.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return errors.New("cannot unpack the download: " + err.Error())
	}
	tr := tar.NewReader(xr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return errors.New("ffmpeg was not found in the download")
		}
		if err != nil {
			return errors.New("cannot unpack the download: " + err.Error())
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(h.Name, "/"+suffix) {
			continue
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(tr, 600<<20))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	}
}
