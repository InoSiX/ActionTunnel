package main

import (
	"os"
	"os/exec"
	"path/filepath"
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
