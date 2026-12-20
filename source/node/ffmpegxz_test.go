package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// after 1.0.1: ffmpeg's .tar.xz is unpacked in Go (a Synology has no xz for tar -J).
func TestUntarXzFile(t *testing.T) {
	if _, err := exec.LookPath("xz"); err != nil {
		t.Skip("no xz to build the test archive")
	}
	d := t.TempDir()
	src := filepath.Join(d, "ffmpeg-master-latest-linux64-gpl", "bin")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "ffprobe"), []byte("no"), 0o755)
	os.WriteFile(filepath.Join(src, "ffmpeg"), []byte("yes"), 0o755)
	arc := filepath.Join(d, "a.tar.xz")
	if out, err := exec.Command("tar", "-cJf", arc, "-C", d, "ffmpeg-master-latest-linux64-gpl").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	dst := filepath.Join(d, "out")
	if err := untarXzFile(arc, "bin/ffmpeg", dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "yes" {
		t.Fatalf("got %q", b)
	}
	if err := untarXzFile(arc, "bin/nothing", dst); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

// after 1.0.1: DSM's stripped ffmpeg gave tiles only "cannot be previewed".
func TestFfmpegWhy(t *testing.T) {
	for in, want := range map[string]string{
		"[NULL @ 0x1] Requested output format 'image2' is not a suitable output format\npipe:: Invalid argument": "cannot make pictures",
		"Decoder (codec h264) not found for input stream #0:0": "cannot read this video's format",
		"x.mkv: Permission denied": "may not read this file",
		"": "cannot be previewed",
	} {
		if got := ffmpegWhy(in); !strings.Contains(got, want) {
			t.Errorf("%q: got %q", in, got)
		}
	}
}
