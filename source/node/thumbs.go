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
	"encoding/binary"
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
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var thumbCache = struct {
	sync.Mutex
	m        map[string][]byte
	order    []string
	bad      map[string]string // items that could not be previewed lately
	badAt    map[string]time.Time
	inflight map[string]chan struct{}
}{
	m:        map[string][]byte{},
	bad:      map[string]string{},
	badAt:    map[string]time.Time{},
	inflight: map[string]chan struct{}{},
}

var (
	videoThumbSem = make(chan struct{}, max(2, min(4, runtime.NumCPU()/2)))
	imageThumbSem = make(chan struct{}, max(2, min(6, runtime.NumCPU())))
)

func thumbCachePut(key string, b []byte) {
	thumbCache.Lock()
	defer thumbCache.Unlock()
	if _, ok := thumbCache.m[key]; !ok {
		thumbCache.order = append(thumbCache.order, key)
	}
	thumbCache.m[key] = b
	for len(thumbCache.order) > 300 {
		delete(thumbCache.m, thumbCache.order[0])
		thumbCache.order = thumbCache.order[1:]
	}
}

func isVideoThumb(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".m4v", ".webm", ".ts", ".mpg", ".mpeg", ".flv", ".3gp":
		return true
	}
	return false
}

// saveThumbDisk keeps a thumbnail on disk; past 10000 the oldest go.
func saveThumbDisk(file string, b []byte) {
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(file, b, 0o600) != nil {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) <= 10000 {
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
	for _, x := range fs[:len(fs)-8000] {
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
	video := isVideoThumb(l.Path)
	disk := ""
	if a.dir != "" {
		// Keep generated thumbnails (images and videos) on disk in the node's private
		// directory so future visitors never re-decode or re-run ffmpeg, without adding
		// extra files to user folders.
		sum := sha256.Sum256([]byte(key + "|" + strconv.FormatInt(e.Size, 10)))
		disk = filepath.Join(a.dir, "thumbs", hex.EncodeToString(sum[:12])+".jpg")
	}

	var b []byte
	for {
		thumbCache.Lock()
		b = thumbCache.m[key]
		bad, badAt := thumbCache.bad[key], thumbCache.badAt[key]
		wait := thumbCache.inflight[key]
		if b == nil && (bad == "" || time.Since(badAt) >= 10*time.Minute) && wait == nil {
			wait = make(chan struct{})
			thumbCache.inflight[key] = wait
			thumbCache.Unlock()
			break
		}
		thumbCache.Unlock()

		if b != nil {
			break
		}
		if bad != "" && time.Since(badAt) < 10*time.Minute {
			fail(w, 415, bad)
			return
		}
		select {
		case <-wait:
		case <-r.Context().Done():
			return
		}
	}

	if b == nil {
		finished := false
		defer func() {
			if !finished {
				thumbCache.Lock()
				if ch := thumbCache.inflight[key]; ch != nil {
					delete(thumbCache.inflight, key)
					close(ch)
				}
				thumbCache.Unlock()
			}
		}()

		if disk != "" {
			if raw, err := os.ReadFile(disk); err == nil && len(raw) > 0 {
				b = raw
				thumbCachePut(key, b)
			}
		}
		if b == nil {
			ff := a.ffmpegPath()
			if video && ff != "" {
				select { // cap concurrent ffmpeg runs on a device
				case videoThumbSem <- struct{}{}:
					defer func() { <-videoThumbSem }()
				case <-r.Context().Done():
					return
				}
			} else if !video {
				select { // cap concurrent image decodes on a device
				case imageThumbSem <- struct{}{}:
					defer func() { <-imageThumbSem }()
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
				saveThumbDisk(disk, b)
			}
			thumbCachePut(key, b)
		}

		thumbCache.Lock()
		if ch := thumbCache.inflight[key]; ch != nil {
			delete(thumbCache.inflight, key)
			close(ch)
		}
		thumbCache.Unlock()
		finished = true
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

const exifHeaderLimit = 64 << 10

// extractJPEGExifThumb returns an embedded EXIF JPEG thumbnail from the first 64 KB
// of a JPEG file when it is large enough for a preview (>= 96px), avoiding a full-file decode.
func extractJPEGExifThumb(head []byte) []byte {
	if len(head) < 4 || head[0] != 0xFF || head[1] != 0xD8 {
		return nil
	}
	i := 2
	for i+4 <= len(head) {
		if head[i] != 0xFF {
			return nil
		}
		for i < len(head) && head[i] == 0xFF {
			i++
		}
		if i >= len(head) {
			return nil
		}
		marker := head[i]
		i++
		if marker == 0xD9 || marker == 0xDA { // EOI or SOS
			return nil
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(head) {
			return nil
		}
		segLen := int(binary.BigEndian.Uint16(head[i : i+2]))
		if segLen < 2 || i+segLen > len(head) {
			return nil
		}
		if marker == 0xE1 && segLen >= 8 && string(head[i+2:i+8]) == "Exif\x00\x00" {
			return parseExifIFD1Thumb(head[i+8 : i+segLen])
		}
		i += segLen
	}
	return nil
}

func parseExifIFD1Thumb(tiff []byte) []byte {
	if len(tiff) < 8 {
		return nil
	}
	var bo binary.ByteOrder
	switch string(tiff[:4]) {
	case "II\x2a\x00":
		bo = binary.LittleEndian
	case "MM\x00\x2a":
		bo = binary.BigEndian
	default:
		return nil
	}
	ifd0 := int(bo.Uint32(tiff[4:8]))
	if ifd0 < 8 || ifd0+2 > len(tiff) {
		return nil
	}
	n0 := int(bo.Uint16(tiff[ifd0 : ifd0+2]))
	nextOff := ifd0 + 2 + n0*12
	if nextOff+4 > len(tiff) {
		return nil
	}
	ifd1 := int(bo.Uint32(tiff[nextOff : nextOff+4]))
	if ifd1 < 8 || ifd1+2 > len(tiff) {
		return nil
	}
	n1 := int(bo.Uint16(tiff[ifd1 : ifd1+2]))
	if ifd1+2+n1*12 > len(tiff) {
		return nil
	}
	var comp, thumbOff, thumbLen uint32
	for j := 0; j < n1; j++ {
		ent := tiff[ifd1+2+j*12:]
		tag := bo.Uint16(ent[0:2])
		typ := bo.Uint16(ent[2:4])
		cnt := bo.Uint32(ent[4:8])
		if cnt != 1 {
			continue
		}
		var val uint32
		switch typ {
		case 3: // SHORT
			val = uint32(bo.Uint16(ent[8:10]))
		case 4: // LONG
			val = bo.Uint32(ent[8:12])
		default:
			continue
		}
		switch tag {
		case 0x0103:
			comp = val
		case 0x0201:
			thumbOff = val
		case 0x0202:
			thumbLen = val
		}
	}
	if comp != 6 || thumbOff == 0 || thumbLen == 0 {
		return nil
	}
	end := uint64(thumbOff) + uint64(thumbLen)
	if end > uint64(len(tiff)) {
		return nil
	}
	thumb := tiff[thumbOff:end]
	if len(thumb) < 4 || thumb[0] != 0xFF || thumb[1] != 0xD8 {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || max(cfg.Width, cfg.Height) < 96 {
		return nil
	}
	if max(cfg.Width, cfg.Height) > thumbMax {
		img, _, err := image.Decode(bytes.NewReader(thumb))
		if err != nil {
			return nil
		}
		scaled, err := encodeThumb(img)
		if err != nil {
			return nil
		}
		return scaled
	}
	out := make([]byte, len(thumb))
	copy(out, thumb)
	return out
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

		var prefix []byte
		if ext == ".jpg" || ext == ".jpeg" {
			prefix, err = io.ReadAll(io.LimitReader(rd, exifHeaderLimit))
			if err != nil {
				return nil, errors.New("this picture cannot be previewed")
			}
			if thumb := extractJPEGExifThumb(prefix); thumb != nil {
				return thumb, nil
			}
		}

		rest, err := io.ReadAll(io.LimitReader(rd, int64(60<<20+1-len(prefix))))
		if err != nil {
			return nil, errors.New("this picture cannot be previewed")
		}
		raw := rest
		if len(prefix) > 0 {
			raw = make([]byte, len(prefix)+len(rest))
			copy(raw, prefix)
			copy(raw[len(prefix):], rest)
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

	ycbcr, _ := src.(*image.YCbCr)
	rgba, _ := src.(*image.RGBA)
	nrgba, _ := src.(*image.NRGBA)

	for y := 0; y < dh; y++ {
		y0, y1 := b.Min.Y+y*sh/dh, b.Min.Y+(y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		sy := max(1, (y1-y0)/4)
		dstRow := dst.Pix[y*dst.Stride:]
		for x := 0; x < dw; x++ {
			x0, x1 := b.Min.X+x*sw/dw, b.Min.X+(x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			// average a few samples of the area (at most 4x4), enough for a small preview
			var r, g, bl, n uint32
			sx := max(1, (x1-x0)/4)
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					switch {
					case ycbcr != nil:
						yi := ycbcr.YOffset(xx, yy)
						ci := ycbcr.COffset(xx, yy)
						cr, cg, cb := color.YCbCrToRGB(ycbcr.Y[yi], ycbcr.Cb[ci], ycbcr.Cr[ci])
						r, g, bl, n = r+uint32(cr), g+uint32(cg), bl+uint32(cb), n+1
					case rgba != nil:
						off := rgba.PixOffset(xx, yy)
						r, g, bl, n = r+uint32(rgba.Pix[off]), g+uint32(rgba.Pix[off+1]), bl+uint32(rgba.Pix[off+2]), n+1
					case nrgba != nil:
						off := nrgba.PixOffset(xx, yy)
						r, g, bl, n = r+uint32(nrgba.Pix[off]), g+uint32(nrgba.Pix[off+1]), bl+uint32(nrgba.Pix[off+2]), n+1
					default:
						cr, cg, cb, _ := src.At(xx, yy).RGBA()
						r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
					}
				}
			}
			off := x * 4
			dstRow[off] = uint8(r / n)
			dstRow[off+1] = uint8(g / n)
			dstRow[off+2] = uint8(bl / n)
			dstRow[off+3] = 255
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
	cmd := exec.Command(ff, "-v", "error", "-ss", ss, "-i", p, "-an", "-sn", "-dn", "-frames:v", "1", "-vf", "scale='min(320,iw)':-2", "-f", "image2", "-c:v", "mjpeg", "-")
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
