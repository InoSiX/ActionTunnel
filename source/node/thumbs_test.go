package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildExifJPEG(t *testing.T, bo binary.ByteOrder, thumb []byte) []byte {
	t.Helper()
	// Build minimal TIFF with IFD0 (0 entries, next=IFD1) and IFD1 (Compression=6, Offset, Length).
	var tiff bytes.Buffer
	if bo == binary.LittleEndian {
		tiff.WriteString("II\x2a\x00")
	} else {
		tiff.WriteString("MM\x00\x2a")
	}
	writeU16 := func(v uint16) {
		var b [2]byte
		bo.PutUint16(b[:], v)
		tiff.Write(b[:])
	}
	writeU32 := func(v uint32) {
		var b [4]byte
		bo.PutUint32(b[:], v)
		tiff.Write(b[:])
	}
	writeEnt := func(tag, typ uint16, cnt, val uint32) {
		writeU16(tag)
		writeU16(typ)
		writeU32(cnt)
		if typ == 3 {
			writeU16(uint16(val))
			writeU16(0)
		} else {
			writeU32(val)
		}
	}

	ifd0Off := uint32(8)
	ifd1Off := uint32(8 + 2 + 4)               // 14
	thumbOff := ifd1Off + 2 + 3*12 + 4         // 56
	writeU32(ifd0Off)                          // offset to IFD0
	writeU16(0)                                // IFD0 count = 0
	writeU32(ifd1Off)                          // next IFD = IFD1
	writeU16(3)                                // IFD1 count = 3
	writeEnt(0x0103, 3, 1, 6)                  // Compression = JPEG (6)
	writeEnt(0x0201, 4, 1, thumbOff)           // JPEGInterchangeFormat
	writeEnt(0x0202, 4, 1, uint32(len(thumb))) // JPEGInterchangeFormatLength
	writeU32(0)                                // next IFD = 0
	tiff.Write(thumb)

	// Wrap TIFF in JPEG SOI + APP1 ("Exif\x00\x00" + tiff) + EOI.
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	segLen := uint16(2 + 6 + tiff.Len())
	var lb [2]byte
	binary.BigEndian.PutUint16(lb[:], segLen)
	out.Write(lb[:])
	out.WriteString("Exif\x00\x00")
	out.Write(tiff.Bytes())
	out.Write([]byte{0xFF, 0xD9})
	return out.Bytes()
}

func TestExtractJPEGExifThumb(t *testing.T) {
	goodThumb := makeTestJPEG(t, 160, 120)
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		data := buildExifJPEG(t, bo, goodThumb)
		got := extractJPEGExifThumb(data)
		if !bytes.Equal(got, goodThumb) {
			t.Fatalf("byteOrder=%v: extracted thumb mismatch (got %d bytes, want %d)", bo, len(got), len(goodThumb))
		}
	}

	// Tiny embedded thumbnails (<96px) should be ignored so full-image decode is used instead.
	tiny := makeTestJPEG(t, 32, 32)
	if got := extractJPEGExifThumb(buildExifJPEG(t, binary.LittleEndian, tiny)); got != nil {
		t.Fatalf("expected nil for tiny 32x32 EXIF thumb, got %d bytes", len(got))
	}
}

func TestEncodeThumbFastPaths(t *testing.T) {
	rgba := image.NewRGBA(image.Rect(0, 0, 800, 400))
	nrgba := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	ycbcr := image.NewYCbCr(image.Rect(0, 0, 800, 400), image.YCbCrSubsampleRatio420)
	pal := image.NewPaletted(image.Rect(0, 0, 800, 400), color.Palette{color.Black, color.White})

	for name, img := range map[string]image.Image{
		"RGBA":     rgba,
		"NRGBA":    nrgba,
		"YCbCr":    ycbcr,
		"Paletted": pal,
	} {
		b, err := encodeThumb(img)
		if err != nil {
			t.Fatalf("%s: encodeThumb failed: %v", name, err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: invalid JPEG output: %v", name, err)
		}
		if cfg.Width != 320 || cfg.Height != 160 {
			t.Fatalf("%s: got %dx%d, want 320x160", name, cfg.Width, cfg.Height)
		}
	}
}

func TestFsThumbSidecarAndStreaming(t *testing.T) {
	a := newTestApp(t)
	mediaDir := t.TempDir()
	a.node.Folders = []Folder{{Name: "photos", Path: mediaDir}}
	imgPath := filepath.Join(mediaDir, "photo.jpg")
	if err := os.WriteFile(imgPath, makeTestJPEG(t, 640, 480), 0o600); err != nil {
		t.Fatal(err)
	}
	imgPath2 := filepath.Join(mediaDir, "second.jpg")
	if err := os.WriteFile(imgPath2, makeTestJPEG(t, 500, 300), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := &Ctx{U: &UserRec{Status: "active", Master: true, Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*"}}}
	req := httptest.NewRequest("GET", "/api/fs/thumb?loc=n/n1/photos/photo.jpg", nil)
	rec := httptest.NewRecorder()
	a.hFsThumb(rec, req, ctx)
	if rec.Code != 200 {
		t.Fatalf("first hFsThumb status = %d: %s", rec.Code, rec.Body.String())
	}

	// Verify thumbnail was persisted as a hidden sidecar next to the original (and NOT in a.dir/thumbs).
	if _, err := os.Stat(filepath.Join(a.dir, "thumbs")); !os.IsNotExist(err) {
		t.Fatalf("expected no central a.dir/thumbs cache, stat err=%v", err)
	}
	sidecar := thumbSidecarPath(imgPath)
	rawSidecar, err := os.ReadFile(sidecar)
	if err != nil || len(rawSidecar) == 0 {
		t.Fatalf("expected sidecar thumb at %s, err=%v", sidecar, err)
	}
	if !bytes.Equal(rawSidecar, rec.Body.Bytes()) {
		t.Fatalf("sidecar bytes mismatch response bytes (%d vs %d)", len(rawSidecar), rec.Body.Len())
	}
	if !isThumbFile(filepath.Base(sidecar)) {
		t.Fatalf("isThumbFile(%q) should be true", filepath.Base(sidecar))
	}

	// Verify sidecar is hidden from localStore.List.
	st := &localStore{base: mediaDir}
	ents, err := st.List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if isThumbFile(e.Name) {
			t.Fatalf("sidecar %q leaked into localStore.List", e.Name)
		}
	}

	// Verify second request streams the fresh sidecar directly.
	rec2 := httptest.NewRecorder()
	a.hFsThumb(rec2, httptest.NewRequest("GET", "/api/fs/thumb?loc=n/n1/photos/photo.jpg", nil), ctx)
	if rec2.Code != 200 || !bytes.Equal(rec2.Body.Bytes(), rec.Body.Bytes()) {
		t.Fatalf("second hFsThumb (sidecar hit) status=%d len=%d want=%d", rec2.Code, rec2.Body.Len(), rec.Body.Len())
	}

	// Verify streaming folder endpoint emits both thumbnails (photo.jpg from sidecar, second.jpg generated).
	srec := httptest.NewRecorder()
	a.hFsThumbs(srec, httptest.NewRequest("GET", "/api/fs/thumbs?loc=n/n1/photos", nil), ctx)
	if srec.Code != 200 {
		t.Fatalf("hFsThumbs status = %d: %s", srec.Code, srec.Body.String())
	}
	if ct := srec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("hFsThumbs Content-Type = %q, want text/event-stream", ct)
	}
	got := map[string][]byte{}
	var order []string
	for _, line := range strings.Split(srec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		var ev struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
			Data string `json:"data"`
			Err  string `json:"err"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil || ev.Name == "" {
			continue
		}
		if !ev.OK {
			t.Fatalf("hFsThumbs failed for %s: %s", ev.Name, ev.Err)
		}
		dec, err := base64.StdEncoding.DecodeString(ev.Data)
		if err != nil {
			t.Fatalf("invalid base64 for %s: %v", ev.Name, err)
		}
		got[ev.Name] = dec
		order = append(order, ev.Name)
	}
	if len(got) != 2 || got["photo.jpg"] == nil || got["second.jpg"] == nil {
		t.Fatalf("expected 2 streamed thumbs, got %v", order)
	}
	// Cached sidecar (photo.jpg) should stream before newly generated (second.jpg).
	if order[0] != "photo.jpg" {
		t.Fatalf("expected cached sidecar photo.jpg to stream first, got order %v", order)
	}
	if _, err := os.Stat(thumbSidecarPath(imgPath2)); err != nil {
		t.Fatalf("expected generated sidecar for second.jpg, err=%v", err)
	}

	// Verify Rename moves sidecar and Remove deletes sidecar.
	if err := st.Rename("photo.jpg", "renamed.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
		t.Fatalf("old sidecar should be moved after Rename")
	}
	renamedSidecar := thumbSidecarPath(filepath.Join(mediaDir, "renamed.jpg"))
	if _, err := os.Stat(renamedSidecar); err != nil {
		t.Fatalf("expected renamed sidecar at %s, err=%v", renamedSidecar, err)
	}
	if err := st.Remove("renamed.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(renamedSidecar); !os.IsNotExist(err) {
		t.Fatalf("sidecar should be removed when source file is removed")
	}
}

// A video thumbnail saved without a length gets it added the next time the folder is shown.
func TestFsThumbsAddsMissingDuration(t *testing.T) {
	a := newTestApp(t)
	ff := a.ffmpegPath()
	if ff == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	a.node.Folders = []Folder{{Name: "v", Path: dir}}
	vid := filepath.Join(dir, "clip.mp4")
	if out, err := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=10", "-pix_fmt", "yuv420p", vid).CombinedOutput(); err != nil {
		t.Skipf("cannot make a test video: %v %s", err, out)
	}
	fi, err := os.Stat(vid)
	if err != nil {
		t.Fatal(err)
	}
	st := &localStore{base: dir}
	ents, err := st.List("")
	if err != nil || len(ents) != 1 {
		t.Fatalf("list: %v %v", ents, err)
	}
	saveSidecarThumb(thumbSidecarPath(vid), makeTestJPEG(t, 320, 240), fi.Size(), ents[0].Mod)
	ctx := &Ctx{U: &UserRec{Status: "active", Master: true, Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*"}}}
	rec := httptest.NewRecorder()
	a.hFsThumbs(rec, httptest.NewRequest("GET", "/api/fs/thumbs?loc=n/n1/v&video=1", nil), ctx)
	if !strings.Contains(rec.Body.String(), `"dur":3`) {
		t.Fatalf("no duration sent: %.200s", rec.Body.String())
	}
	b, err := os.ReadFile(thumbSidecarPath(vid))
	if err != nil || readThumbDur(b) != 3 {
		t.Fatalf("duration not saved: %v %v", readThumbDur(b), err)
	}
}
