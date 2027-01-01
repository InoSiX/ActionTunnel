package main

// ---------- thumbnails (0.7.0, sidecar + streaming) ----------
//
// GET /api/fs/thumb?loc=…: a small JPEG of a picture or a video, for a single preview.
// GET /api/fs/thumbs?loc=…: streams thumbnails (SSE) for a folder as they are read or made.
//
// Generated thumbnails are saved next to the original files as hidden sidecar files
// (".<name>.at-thumb.jpg", marked hidden on Windows and via user.DOSATTRIB on Linux/SMB),
// never in a private cache on another device. Nothing is kept in RAM once the response is sent.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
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
	"strconv"
	"strings"
	"sync"
	"time"
)

// thumbState coordinates concurrent thumbnail generation and remembers recent failures briefly.
// Generated thumbnail bytes are NOT retained in RAM after a request finishes.
var thumbState = struct {
	sync.Mutex
	bad      map[string]string
	badAt    map[string]time.Time
	inflight map[string]chan struct{}
}{
	bad:      map[string]string{},
	badAt:    map[string]time.Time{},
	inflight: map[string]chan struct{}{},
}

var (
	videoThumbSem = make(chan struct{}, max(2, min(4, runtime.NumCPU()/2)))
	imageThumbSem = make(chan struct{}, max(2, min(6, runtime.NumCPU())))
)

const (
	thumbMax           = 320
	thumbSidecarSuffix = ".at-thumb.jpg"
	thumbMarkerPrefix  = "ATTHUMB:"
	thumbDurPrefix     = "ATDUR:"
	thumbBadMax        = 200
)

func isThumbFile(name string) bool {
	return strings.HasPrefix(name, ".") && strings.HasSuffix(name, thumbSidecarSuffix)
}

func thumbSidecarName(name string) string {
	cand := "." + name + thumbSidecarSuffix
	if len(cand) <= 255 {
		return cand
	}
	sum := sha256.Sum256([]byte(name))
	return ".at-" + hex.EncodeToString(sum[:12]) + thumbSidecarSuffix
}

func thumbSidecarPath(srcAbs string) string {
	return filepath.Join(filepath.Dir(srcAbs), thumbSidecarName(filepath.Base(srcAbs)))
}

func isImageThumb(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".jpg", ".jpeg", ".png", ".gif":
		return true
	}
	return false
}

func isVideoThumb(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".m4v", ".webm", ".ts", ".mpg", ".mpeg", ".flv", ".3gp":
		return true
	}
	return false
}

func thumbKey(l Loc, size, mod int64) string {
	return l.String() + "|" + strconv.FormatInt(size, 10) + "|" + strconv.FormatInt(mod, 10)
}

func thumbTag(size, mod int64) []byte {
	return []byte(thumbMarkerPrefix + strconv.FormatInt(size, 10) + ":" + strconv.FormatInt(mod, 10))
}

// hasThumbTag checks for our JPEG COM segment right after SOI matching the source file's size and mtime.
func hasThumbTag(head, tag []byte) bool {
	if len(head) < 6 || head[0] != 0xFF || head[1] != 0xD8 || head[2] != 0xFF || head[3] != 0xFE {
		return false
	}
	segLen := int(binary.BigEndian.Uint16(head[4:6]))
	if segLen < 2 || 4+segLen > len(head) {
		return false
	}
	return bytes.Equal(head[6:4+segLen], tag)
}

// stampThumbJPEG embeds a JPEG COM segment right after SOI recording the source file's size and mtime.
func stampThumbJPEG(b []byte, size, mod int64) []byte {
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		return b
	}
	tag := thumbTag(size, mod)
	if len(tag)+2 > 0xFFFF || hasThumbTag(b, tag) {
		return b
	}
	out := make([]byte, 0, len(b)+4+len(tag))
	out = append(out, 0xFF, 0xD8, 0xFF, 0xFE)
	var lb [2]byte
	binary.BigEndian.PutUint16(lb[:], uint16(len(tag)+2))
	out = append(out, lb[:]...)
	out = append(out, tag...)
	out = append(out, b[2:]...)
	return out
}

// stampThumbDur embeds a JPEG COM segment recording a video's duration in seconds right after
// the ATTHUMB segment (or SOI).
func stampThumbDur(b []byte, dur float64) []byte {
	if dur <= 0 || len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		return b
	}
	if readThumbDur(b) > 0 {
		return b
	}
	tag := []byte(thumbDurPrefix + strconv.FormatFloat(dur, 'f', 1, 64))
	if len(tag)+2 > 0xFFFF {
		return b
	}
	ins := 2
	if len(b) >= 6 && b[2] == 0xFF && b[3] == 0xFE {
		segLen := int(binary.BigEndian.Uint16(b[4:6]))
		if segLen >= 2 && 4+segLen <= len(b) && bytes.HasPrefix(b[6:4+segLen], []byte(thumbMarkerPrefix)) {
			ins = 4 + segLen
		}
	}
	out := make([]byte, 0, len(b)+4+len(tag))
	out = append(out, b[:ins]...)
	out = append(out, 0xFF, 0xFE)
	var lb [2]byte
	binary.BigEndian.PutUint16(lb[:], uint16(len(tag)+2))
	out = append(out, lb[:]...)
	out = append(out, tag...)
	out = append(out, b[ins:]...)
	return out
}

// readThumbDur reads the video duration in seconds from an ATDUR JPEG COM segment near the start.
func readThumbDur(b []byte) float64 {
	pos := 2
	if len(b) < 6 || b[0] != 0xFF || b[1] != 0xD8 {
		return 0
	}
	for i := 0; i < 3 && pos+4 <= len(b); i++ {
		if b[pos] != 0xFF || b[pos+1] != 0xFE {
			break
		}
		segLen := int(binary.BigEndian.Uint16(b[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(b) {
			break
		}
		payload := b[pos+4 : pos+2+segLen]
		if bytes.HasPrefix(payload, []byte(thumbDurPrefix)) {
			if d, err := strconv.ParseFloat(string(payload[len(thumbDurPrefix):]), 64); err == nil && d > 0 {
				return d
			}
			return 0
		}
		pos += 2 + segLen
	}
	return 0
}

// openFreshSidecarThumb opens the hidden sidecar thumbnail if it exists and matches the source size and mtime.
func openFreshSidecarThumb(sidecar string, size, mod int64) (*os.File, bool) {
	if sidecar == "" {
		return nil, false
	}
	f, err := os.Open(sidecar)
	if err != nil {
		return nil, false
	}
	tag := thumbTag(size, mod)
	var head [128]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		f.Close()
		return nil, false
	}
	if !hasThumbTag(head[:n], tag) {
		f.Close()
		return nil, false
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, false
	}
	hideFile(sidecar)
	return f, true
}

func readSidecarThumb(sidecar string, size, mod int64) ([]byte, bool) {
	f, ok := openFreshSidecarThumb(sidecar, size, mod)
	if !ok {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

// saveSidecarThumb writes a hidden thumbnail sidecar next to the source file atomically.
func saveSidecarThumb(sidecar string, b []byte, size, mod int64) {
	if sidecar == "" || len(b) == 0 {
		return
	}
	b = stampThumbJPEG(b, size, mod)
	dir := filepath.Dir(sidecar)
	var rnd [6]byte
	rand.Read(rnd[:])
	tmp := filepath.Join(dir, ".at-thumb-tmp-"+hex.EncodeToString(rnd[:]))
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	hideFile(tmp)
	if err := os.Rename(tmp, sidecar); err != nil {
		os.Remove(tmp)
		return
	}
	hideFile(sidecar)
}

func thumbBadGet(key string) string {
	thumbState.Lock()
	defer thumbState.Unlock()
	bad, at := thumbState.bad[key], thumbState.badAt[key]
	if bad == "" {
		return ""
	}
	if time.Since(at) >= 10*time.Minute {
		delete(thumbState.bad, key)
		delete(thumbState.badAt, key)
		return ""
	}
	return bad
}

func thumbBadPut(key, msg string) {
	thumbState.Lock()
	defer thumbState.Unlock()
	if len(thumbState.bad) >= thumbBadMax {
		for k, at := range thumbState.badAt {
			if time.Since(at) >= 10*time.Minute {
				delete(thumbState.bad, k)
				delete(thumbState.badAt, k)
			}
		}
		for len(thumbState.bad) >= thumbBadMax {
			var oldestK string
			var oldestT time.Time
			for k, at := range thumbState.badAt {
				if oldestK == "" || at.Before(oldestT) {
					oldestK, oldestT = k, at
				}
			}
			delete(thumbState.bad, oldestK)
			delete(thumbState.badAt, oldestK)
		}
	}
	thumbState.bad[key] = msg
	thumbState.badAt[key] = time.Now()
}

// buildOrReadThumb returns a thumbnail JPEG for l (preferring the hidden sidecar next to the file)
// without retaining the bytes in RAM.
func (a *App) buildOrReadThumb(r *http.Request, st Store, l Loc, size, mod int64, sidecar string) ([]byte, error) {
	key := thumbKey(l, size, mod)
	video := isVideoThumb(l.Path)

	for {
		if sidecar != "" {
			if b, ok := readSidecarThumb(sidecar, size, mod); ok {
				return b, nil
			}
		}
		if bad := thumbBadGet(key); bad != "" {
			return nil, errors.New(bad)
		}
		thumbState.Lock()
		wait := thumbState.inflight[key]
		if wait == nil {
			wait = make(chan struct{})
			thumbState.inflight[key] = wait
			thumbState.Unlock()
			break
		}
		thumbState.Unlock()
		select {
		case <-wait:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		// If the other goroutine finished and wrote a sidecar, loop back and read it.
		if sidecar == "" {
			break
		}
	}

	defer func() {
		thumbState.Lock()
		if ch := thumbState.inflight[key]; ch != nil {
			delete(thumbState.inflight, key)
			close(ch)
		}
		thumbState.Unlock()
	}()

	if sidecar != "" {
		if b, ok := readSidecarThumb(sidecar, size, mod); ok {
			return b, nil
		}
	}
	ff := a.ffmpegPath()
	if video && ff != "" {
		select { // cap concurrent ffmpeg runs on a device
		case videoThumbSem <- struct{}{}:
			defer func() { <-videoThumbSem }()
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	} else if !video {
		select { // cap concurrent image decodes on a device
		case imageThumbSem <- struct{}{}:
			defer func() { <-imageThumbSem }()
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	b, err := makeThumb(ff, st, l, size)
	if errors.Is(err, errThumbNoRead) {
		// after 1.0.1: on a Synology, give the app's own user access to the share the way
		// Files does (root helper or the Synology NAS addon), then the next look works
		if ls, ok := st.(*localStore); ok {
			if p, perr := ls.abs(l.Path); perr == nil {
				if msg := a.dsmAutoGrant(p); msg != "" {
					return nil, errors.New(msg)
				}
			}
		}
		return nil, errors.New(noReadMsg())
	}
	if err != nil {
		if video && ff != "" {
			// after 1.0.1: a Synology's own ffmpeg (DSM 7.2 /usr/bin/ffmpeg) cannot read HEVC
			// and others. Fetch a full one into the data folder once; until it is there the
			// tile says so, and the failure is not kept, so the next look makes the thumbnail.
			if own := a.ownFfmpeg(); runtime.GOOS == "linux" && ff != own && !fileExists(own) {
				if a.fetchOwnFfmpeg() {
					return nil, errors.New(err.Error() + " with this device's ffmpeg; downloading a full ffmpeg, so look again in a few minutes")
				}
			}
			thumbBadPut(key, err.Error())
			logf("thumbs: no preview for %s (ffmpeg %s): %v", l.Path, ff, err)
		}
		return nil, err
	}
	b = stampThumbJPEG(b, size, mod)
	if video {
		b = a.addThumbDur(st, l, b)
	}
	if sidecar != "" {
		saveSidecarThumb(sidecar, b, size, mod)
	}
	return b, nil
}

// addThumbDur records a local video's length in its thumbnail; b comes back unchanged when it
// cannot be read.
func (a *App) addThumbDur(st Store, l Loc, b []byte) []byte {
	ff := a.ffmpegPath()
	ls, ok := st.(*localStore)
	if !ok || ff == "" {
		return b
	}
	p, err := ls.abs(l.Path)
	if err != nil {
		return b
	}
	return stampThumbDur(b, ffmpegDuration(ff, p))
}

// fetchOwnFfmpeg starts downloading Action Tunnel's own ffmpeg (at most every 15 minutes) and
// says whether a download is running.
func (a *App) fetchOwnFfmpeg() bool {
	if depJobGet("ffmpeg").State == "working" {
		return true
	}
	if _, err := ffmpegDownload(); err != nil {
		return false
	}
	depCache.Lock()
	if t, ok := depCache.failAt["ffmpeg-own"]; ok && time.Since(t) < 15*time.Minute {
		depCache.Unlock()
		return false
	}
	if depCache.failAt == nil {
		depCache.failAt = map[string]time.Time{}
	}
	depCache.failAt["ffmpeg-own"] = time.Now()
	depCache.Unlock()
	_, err := a.startFfmpegInstall(nil)
	return err == nil
}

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
	sidecar := ""
	if ls, ok := st.(*localStore); ok {
		if p, err := ls.abs(l.Path); err == nil {
			sidecar = thumbSidecarPath(p)
		}
	}
	// Fast path: stream directly from the hidden sidecar file next to the original.
	if f, ok := openFreshSidecarThumb(sidecar, e.Size, e.Mod); ok {
		defer f.Close()
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		io.Copy(w, f)
		return
	}
	b, err := a.buildOrReadThumb(r, st, l, e.Size, e.Mod, sidecar)
	if err != nil {
		if errors.Is(err, r.Context().Err()) {
			return
		}
		fail(w, 415, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// GET /api/fs/thumbs?loc=<folder>[&video=1][&only=a,b]: streams each file's thumbnail as SSE
// events (cached sidecars first, then generated one by one), dropping each from RAM immediately
// after flushing it to the client.
func (a *App) hFsThumbs(w http.ResponseWriter, r *http.Request, c *Ctx) {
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
	ents, err := st.List(l.Path)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sortEntries(ents)

	wantVideo := r.URL.Query().Get("video") == "1" && a.ffmpegPath() != ""
	var only map[string]bool
	if rawOnly := r.URL.Query().Get("only"); rawOnly != "" {
		only = map[string]bool{}
		for _, nm := range strings.Split(rawOnly, ",") {
			if nm = strings.TrimSpace(nm); nm != "" {
				only[nm] = true
			}
		}
	}
	ls, isLocal := st.(*localStore)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)

	type thumbEvent struct {
		Name string  `json:"name"`
		OK   bool    `json:"ok"`
		Data string  `json:"data,omitempty"`
		Dur  float64 `json:"dur,omitempty"`
		Err  string  `json:"err,omitempty"`
	}
	emit := func(ev thumbEvent) bool {
		raw, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		if _, err := w.Write([]byte("data: ")); err != nil {
			return false
		}
		if _, err := w.Write(raw); err != nil {
			return false
		}
		if _, err := w.Write([]byte("\n\n")); err != nil {
			return false
		}
		if fl != nil {
			fl.Flush()
		}
		return true
	}

	type pendingItem struct {
		e       Entry
		floc    Loc
		sidecar string
	}
	var pending, noDur []pendingItem

	// Pass 1: stream every existing fresh hidden sidecar immediately.
	for _, e := range ents {
		if r.Context().Err() != nil {
			return
		}
		if e.Dir {
			continue
		}
		if only != nil && !only[e.Name] {
			continue
		}
		if !isImageThumb(e.Name) && !(wantVideo && isVideoThumb(e.Name)) {
			continue
		}
		floc := l
		if floc.Path == "" {
			floc.Path = e.Name
		} else {
			floc.Path = floc.Path + "/" + e.Name
		}
		sidecar := ""
		if isLocal {
			if p, err := ls.abs(floc.Path); err == nil {
				sidecar = thumbSidecarPath(p)
			}
		}
		if sidecar != "" {
			if b, ok := readSidecarThumb(sidecar, e.Size, e.Mod); ok {
				dur := readThumbDur(b)
				if !emit(thumbEvent{Name: e.Name, OK: true, Data: base64.StdEncoding.EncodeToString(b), Dur: dur}) {
					return
				}
				if dur == 0 && isVideoThumb(e.Name) {
					noDur = append(noDur, pendingItem{e: e, floc: floc, sidecar: sidecar})
				}
				continue
			}
		}
		pending = append(pending, pendingItem{e: e, floc: floc, sidecar: sidecar})
	}

	// Pass 2: generate missing or stale thumbnails one at a time, save hidden sidecar, stream & drop.
	for _, it := range pending {
		if r.Context().Err() != nil {
			return
		}
		b, err := a.buildOrReadThumb(r, st, it.floc, it.e.Size, it.e.Mod, it.sidecar)
		if err != nil {
			if errors.Is(err, r.Context().Err()) {
				return
			}
			if !emit(thumbEvent{Name: it.e.Name, OK: false, Err: err.Error()}) {
				return
			}
			continue
		}
		if !emit(thumbEvent{Name: it.e.Name, OK: true, Data: base64.StdEncoding.EncodeToString(b), Dur: readThumbDur(b)}) {
			return
		}
	}

	// Pass 3: thumbnails saved before lengths were recorded get theirs added, once.
	for _, it := range noDur {
		if r.Context().Err() != nil {
			return
		}
		b, ok := readSidecarThumb(it.sidecar, it.e.Size, it.e.Mod)
		if !ok {
			continue
		}
		if b = a.addThumbDur(st, it.floc, b); readThumbDur(b) == 0 {
			continue
		}
		saveSidecarThumb(it.sidecar, b, it.e.Size, it.e.Mod)
		if !emit(thumbEvent{Name: it.e.Name, OK: true, Data: base64.StdEncoding.EncodeToString(b), Dur: readThumbDur(b)}) {
			return
		}
	}

	if _, err := w.Write([]byte("event: done\ndata: {}\n\n")); err == nil && fl != nil {
		fl.Flush()
	}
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
			if errors.Is(err, os.ErrPermission) {
				return nil, errThumbNoRead
			}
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
		// after 1.0.1: on a Synology the app runs as its own user, which a share's permissions
		// often leave out; ffmpeg then only said "cannot be previewed"
		if f, err := os.Open(p); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return nil, errThumbNoRead
			}
			return nil, errors.New("this video cannot be opened: " + err.Error())
		} else {
			f.Close()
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

// ffmpegDuration reads a video's duration in seconds from `ffmpeg -i` stderr (no decoding).
func ffmpegDuration(ff, p string) float64 {
	var errb bytes.Buffer
	cmd := exec.Command(ff, "-hide_banner", "-i", p)
	hideWindow(cmd)
	cmd.Stderr = &limitedBuf{b: &errb, max: 16 << 10}
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return 0
	}
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		return 0
	}
	s := errb.String()
	idx := strings.Index(s, "Duration: ")
	if idx < 0 {
		return 0
	}
	rest := s[idx+len("Duration: "):]
	if comma := strings.IndexAny(rest, ", \r\n"); comma >= 0 {
		rest = rest[:comma]
	}
	parts := strings.Split(rest, ":")
	if len(parts) != 3 {
		return 0
	}
	hh, err1 := strconv.ParseFloat(parts[0], 64)
	mm, err2 := strconv.ParseFloat(parts[1], 64)
	ss, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0
	}
	return hh*3600 + mm*60 + ss
}

// ffmpegFrame takes one frame at ss seconds as a JPEG (empty when the video is shorter).
func ffmpegFrame(ff, p, ss string) ([]byte, error) {
	var out, errb bytes.Buffer
	// -f mjpeg (after 1.0.1): builds without the image2 muxer (DSM's) refused -f image2
	// The JPEG encoder refuses limited-range YUV ("Non full-range YUV is non-standard") with
	// some ffmpeg builds and videos, so convert to full range and allow it.
	cmd := exec.Command(ff, "-v", "error", "-ss", ss, "-i", p, "-an", "-sn", "-dn", "-frames:v", "1", "-vf", "scale='min(320,iw)':-2:out_range=pc,format=yuvj420p", "-strict", "unofficial", "-f", "mjpeg", "-c:v", "mjpeg", "-")
	hideWindow(cmd)
	cmd.Stdout = &out
	cmd.Stderr = &limitedBuf{b: &errb, max: 4 << 10}
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil && out.Len() == 0 {
			return nil, errors.New(ffmpegWhy(errb.String()))
		}
	case <-time.After(15 * time.Second):
		cmd.Process.Kill()
		return nil, errors.New("the video preview took too long")
	}
	return out.Bytes(), nil
}

// limitedBuf keeps the first max bytes written to it (ffmpeg's error text).
type limitedBuf struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedBuf) Write(p []byte) (int, error) {
	if n := l.max - l.b.Len(); n > 0 {
		if len(p) < n {
			n = len(p)
		}
		l.b.Write(p[:n])
	}
	return len(p), nil
}

// ffmpegWhy turns ffmpeg's error text into the reason a tile shows (after 1.0.1).
func ffmpegWhy(stderr string) string {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "permission denied"):
		return noReadMsg()
	case strings.Contains(low, "decoder") && strings.Contains(low, "not found"):
		return "this device's ffmpeg cannot read this video's format"
	case strings.Contains(low, "not a suitable output format"), strings.Contains(low, "unknown encoder"):
		return "this device's ffmpeg cannot make pictures"
	}
	for _, ln := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			if len(ln) > 160 {
				ln = ln[:160]
			}
			return "this video cannot be previewed (" + ln + ")"
		}
	}
	return "this video cannot be previewed"
}

// errThumbNoRead: the app's own account may not open the file.
var errThumbNoRead = errors.New("no permission to read the file")

// noReadMsg: the app's own account may not read the file (a Synology share's permissions).
func noReadMsg() string {
	if isDSM() {
		return "Action Tunnel may not read this file. Set up the DSM permission helper or link the Synology NAS addon (Settings > Shared folders) and it gives itself access, or in DSM: Control Panel > Shared Folder > this folder > Edit > Permissions > System internal user > ActionTunnel"
	}
	return "Action Tunnel may not read this file (no permission)"
}
