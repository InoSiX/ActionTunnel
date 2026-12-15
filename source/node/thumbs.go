package main

// ---------- thumbnails (0.7.0) ----------
//
// GET /api/fs/thumb?loc=…: a small JPEG of a picture or a video, for the preview shown
// when the mouse rests on a file in Files. The device that holds the file makes it:
// pictures (JPEG, PNG, GIF) with Go's own decoders, videos with ffmpeg where the device
// has it. Recent ones are kept in memory.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var thumbCache = struct {
	sync.Mutex
	m     map[string][]byte
	order []string
	bad   map[string]string // videos ffmpeg could not read lately
	badAt map[string]time.Time
}{m: map[string][]byte{}, bad: map[string]string{}, badAt: map[string]time.Time{}}

var videoThumbSem = make(chan struct{}, 2)

func isVideoThumb(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".m4v", ".webm", ".ts", ".mpg", ".mpeg", ".flv", ".3gp":
		return true
	}
	return false
}

// saveVideoThumb keeps a video thumbnail on disk; past 5000 the oldest go.
func saveVideoThumb(file string, b []byte) {
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(file, b, 0o600) != nil {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) <= 5000 {
		return
	}
	type f struct {
		n string
		t time.Time
	}
	fs := make([]f, 0, len(ents))
	for _, e := range ents {
		if i, err := e.Info(); err == nil {
			fs = append(fs, f{e.Name(), i.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.Before(fs[j].t) })
	for _, x := range fs[:len(fs)-4000] {
		os.Remove(filepath.Join(dir, x.n))
	}
}

const thumbMax = 320

func (a *App) hFsThumb(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	e, err := st.Stat(l.Path)
	if err != nil || e.Dir {
		fail(w, 404, "not a file")
		return
	}
	key := l.String() + "|" + time.Unix(e.Mod, 0).String()
	thumbCache.Lock()
	b := thumbCache.m[key]
	bad, badAt := thumbCache.bad[key], thumbCache.badAt[key]
	thumbCache.Unlock()
	if b == nil && bad != "" && time.Since(badAt) < 10*time.Minute {
		fail(w, 415, bad) // a video that failed just now is not handed to ffmpeg again
		return
	}
	video := isVideoThumb(l.Path)
	disk := ""
	if b == nil && video && a.dir != "" {
		// 0.9.3: video thumbnails (tiles in the file transfer screen) are kept on disk too,
		// so a folder of films is read by ffmpeg once, not every time it is opened
		sum := sha256.Sum256([]byte(key + "|" + strconv.FormatInt(e.Size, 10)))
		disk = filepath.Join(a.dir, "thumbs", hex.EncodeToString(sum[:12])+".jpg")
		if raw, err := os.ReadFile(disk); err == nil && len(raw) > 0 {
			b = raw
		}
	}
	if b == nil {
		ff := a.ffmpegPath()
		if video && ff != "" {
			select { // at most two ffmpeg runs at once on a device
			case videoThumbSem <- struct{}{}:
				defer func() { <-videoThumbSem }()
			case <-r.Context().Done():
				return
			}
		}
		b, err = makeThumb(ff, st, l, e.Size)
		if err != nil {
			if video && ff != "" {
				thumbCache.Lock()
				thumbCache.bad[key], thumbCache.badAt[key] = err.Error(), time.Now()
				thumbCache.Unlock()
			}
			fail(w, 415, err.Error())
			return
		}
		if disk != "" {
			saveVideoThumb(disk, b)
		}
		thumbCache.Lock()
		thumbCache.m[key] = b
		thumbCache.order = append(thumbCache.order, key)
		for len(thumbCache.order) > 300 {
			delete(thumbCache.m, thumbCache.order[0])
			thumbCache.order = thumbCache.order[1:]
		}
		thumbCache.Unlock()
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(b)
}

const thumbMaxPixels int64 = 100_000_000

func checkImageSize(r io.Reader) error {
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return errors.New("this picture cannot be previewed")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > thumbMaxPixels || int64(cfg.Height) > thumbMaxPixels || int64(cfg.Width) > thumbMaxPixels/int64(cfg.Height) {
		return errors.New("the picture is too large for a preview")
	}
	return nil
}

func makeThumb(ff string, st Store, l Loc, size int64) ([]byte, error) {
	ext := strings.ToLower(path.Ext(l.Path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
		if size > 60<<20 {
			return nil, errors.New("the picture is too large for a preview")
		}
		rd, err := st.Open(l.Path, 0)
		if err != nil {
			return nil, err
		}
		defer rd.Close()
		raw, err := io.ReadAll(io.LimitReader(rd, 60<<20+1))
		if err != nil {
			return nil, errors.New("this picture cannot be previewed")
		}
		if len(raw) > 60<<20 {
			return nil, errors.New("the picture is too large for a preview")
		}
		if err := checkImageSize(bytes.NewReader(raw)); err != nil {
			return nil, err
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("this picture cannot be previewed")
		}
		return encodeThumb(img)
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".m4v", ".webm", ".ts", ".mpg", ".mpeg", ".flv", ".3gp":
		ls, ok := st.(*localStore)
		if !ok {
			return nil, errors.New("no preview for videos here")
		}
		// 0.8.7: ff also finds one Action Tunnel installed, and a Synology package's
		if ff == "" {
			return nil, errors.New("video previews need ffmpeg on the device that holds the file")
		}
		p, err := ls.abs(l.Path)
		if err != nil {
			return nil, err
		}
		// 8 s in skips black openings; a clip shorter than that gives nothing there, so its
		// first frame is taken instead (0.9.3)
		b, err := ffmpegFrame(ff, p, "8")
		if err == nil && len(b) == 0 {
			b, err = ffmpegFrame(ff, p, "0")
		}
		if err != nil {
			return nil, err
		}
		if len(b) == 0 {
			return nil, errors.New("this video cannot be previewed")
		}
		return b, nil
	}
	return nil, errors.New("no preview for this kind of file")
}

// encodeThumb scales a picture to fit thumbMax (averaging the pixels it covers) and makes a JPEG.
func encodeThumb(src image.Image) ([]byte, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw == 0 || sh == 0 {
		return nil, errors.New("empty picture")
	}
	k := float64(thumbMax) / float64(max(sw, sh))
	if k > 1 {
		k = 1
	}
	dw, dh := max(1, int(float64(sw)*k)), max(1, int(float64(sh)*k))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0, y1 := b.Min.Y+y*sh/dh, b.Min.Y+(y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0, x1 := b.Min.X+x*sw/dw, b.Min.X+(x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			// average a few samples of the area (at most 4x4), enough for a small preview
			var r, g, bl, n uint32
			sy, sx := max(1, (y1-y0)/4), max(1, (x1-x0)/4)
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					cr, cg, cb, _ := src.At(xx, yy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			dst.Set(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 78}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ffmpegFrame takes one frame at ss seconds as a JPEG (empty when the video is shorter).
func ffmpegFrame(ff, p, ss string) ([]byte, error) {
	var out bytes.Buffer
	cmd := exec.Command(ff, "-v", "error", "-ss", ss, "-i", p, "-frames:v", "1", "-vf", "scale='min(320,iw)':-2", "-f", "image2", "-c:v", "mjpeg", "-")
	hideWindow(cmd)
	cmd.Stdout = &out
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil && out.Len() == 0 {
			return nil, errors.New("this video cannot be previewed")
		}
	case <-time.After(15 * time.Second):
		cmd.Process.Kill()
		return nil, errors.New("the video preview took too long")
	}
	return out.Bytes(), nil
}
