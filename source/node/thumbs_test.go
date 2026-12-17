package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestFsThumbDiskCacheForImages(t *testing.T) {
	a := newTestApp(t)
	mediaDir := t.TempDir()
	a.node.Folders = []Folder{{Name: "photos", Path: mediaDir}}
	imgPath := filepath.Join(mediaDir, "photo.jpg")
	if err := os.WriteFile(imgPath, makeTestJPEG(t, 640, 480), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := &Ctx{U: &UserRec{Status: "active", Master: true, Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*"}}}
	req := httptest.NewRequest("GET", "/api/fs/thumb?loc=n/n1/photos/photo.jpg", nil)
	rec := httptest.NewRecorder()
	a.hFsThumb(rec, req, ctx)
	if rec.Code != 200 {
		t.Fatalf("first hFsThumb status = %d: %s", rec.Code, rec.Body.String())
	}

	// Verify thumbnail was persisted on disk under <a.dir>/thumbs/ (and NOT in mediaDir).
	thumbs, err := os.ReadDir(filepath.Join(a.dir, "thumbs"))
	if err != nil || len(thumbs) != 1 {
		t.Fatalf("expected 1 cached thumb in a.dir/thumbs, got %d (err=%v)", len(thumbs), err)
	}
	mediaEnts, err := os.ReadDir(mediaDir)
	if err != nil || len(mediaEnts) != 1 {
		t.Fatalf("expected mediaDir to remain untouched (1 file), got %d", len(mediaEnts))
	}

	// Clear in-memory cache and overwrite source with invalid bytes (same size? no, just clear
	// memory cache so the next request must hit the disk cache).
	thumbCache.Lock()
	thumbCache.m = map[string][]byte{}
	thumbCache.order = nil
	thumbCache.Unlock()

	rec2 := httptest.NewRecorder()
	a.hFsThumb(rec2, httptest.NewRequest("GET", "/api/fs/thumb?loc=n/n1/photos/photo.jpg", nil), ctx)
	if rec2.Code != 200 || !bytes.Equal(rec2.Body.Bytes(), rec.Body.Bytes()) {
		t.Fatalf("second hFsThumb (disk cache hit) status=%d len=%d want=%d", rec2.Code, rec2.Body.Len(), rec.Body.Len())
	}
}
