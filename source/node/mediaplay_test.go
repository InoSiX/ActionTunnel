package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestParseProbe(t *testing.T) {
	avi := `Input #0, avi, from 'Jade.avi':
  Duration: 01:32:10.04, start: 0.000000, bitrate: 1239 kb/s
  Stream #0:0: Video: mpeg4 (Advanced Simple Profile) (XVID / 0x44495658), yuv420p, 640x272 [SAR 1:1 DAR 40:17], 1100 kb/s, 23.98 fps
  Stream #0:1: Audio: mp3 (U[0][0][0] / 0x0055), 48000 Hz, stereo, fltp, 128 kb/s`
	p := parseProbe(avi)
	if p.Dur < 5530 || p.Dur > 5531 || p.Video == nil || p.Video.Codec != "mpeg4" || p.Video.Copy != "" || p.Audio == nil || p.Audio.Index != 1 || p.Audio.Copy != "mp4a.6B" {
		t.Fatalf("avi: %+v %+v %+v", p, p.Video, p.Audio)
	}
	mkv := `  Duration: 00:42:00.00, start: -0.005000, bitrate: 3062 kb/s
  Stream #0:0(eng): Video: h264 (High), yuv420p(progressive), 1920x1080, 23.98 fps (default)
  Stream #0:1(jpn): Audio: ac3, 48000 Hz, 5.1(side), fltp, 448 kb/s (default)
  Stream #0:2(eng): Audio: aac (LC), 48000 Hz, stereo, fltp
  Stream #0:3(eng): Subtitle: subrip
  Stream #0:4: Video: mjpeg (Baseline), yuvj420p, 600x882, 90k tbr (attached pic)`
	p = parseProbe(mkv)
	if p.Video.Copy != "avc1.640028" || p.Audio.Codec != "ac3" || p.Audio.Index != 1 || p.Video.Index != 0 {
		t.Fatalf("mkv: %+v %+v", p.Video, p.Audio)
	}
	p = parseProbe("  Stream #0:0: Video: h264 (High 10), yuv420p10le, 1920x1080")
	if p.Video.Copy != "" {
		t.Fatal("10-bit H.264 must be converted")
	}
}

func TestPlayArgs(t *testing.T) {
	p := parseProbe(`  Stream #0:0: Video: h264 (Main), yuv420p
  Stream #0:1: Audio: dts (DTS), 48000 Hz, 5.1`)
	a, used, err := playArgs("ffmpeg", "/x.mkv", p, 12.5, "c", "x")
	if err != nil {
		t.Fatal(err)
	}
	if used.name != "" {
		t.Fatalf("expected no encoder for stream copy, got %+v", used)
	}
	s := strings.Join(a, " ")
	for _, want := range []string{"-ss 12.500 -i /x.mkv", "-copyts", "-map 0:0 -c:v copy", "-map 0:1 -c:a aac", "frag_discont", "-use_editlist 0", "pipe:1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %s", want, s)
		}
	}
}

func TestH264CandidatesOrderAndPixFmt(t *testing.T) {
	firstSW := -1
	for i, c := range h264Candidates {
		if !c.hw && firstSW == -1 {
			firstSW = i
		}
		if c.hw && firstSW != -1 {
			t.Fatalf("hardware encoder %s appears after software encoder", c.name)
		}
		if (c.name == "h264_nvenc" || c.name == "h264_qsv" || c.name == "h264_amf") && c.pix != "nv12" {
			t.Fatalf("%s must use nv12, got %s", c.name, c.pix)
		}
	}
	if firstSW <= 0 {
		t.Fatalf("expected hardware encoders before software encoders (firstSW=%d)", firstSW)
	}
}

func TestPickH264EncoderAndPlayArgsTranscode(t *testing.T) {
	ff := `C:\ProgramData\ActionTunnel\bin\ffmpeg.exe`
	if _, err := os.Stat(ff); err != nil {
		t.Skip("local ffmpeg not installed")
	}
	sp, ok := pickH264Encoder(ff)
	if !ok || sp.name == "" {
		t.Fatal("expected working H.264 encoder")
	}
	t.Logf("picked H.264 encoder: %s (hw=%v, pix=%s)", sp.name, sp.hw, sp.pix)
	p := parseProbe(`  Stream #0:0: Video: mpeg4 (XVID), yuv420p, 1280x720
  Stream #0:1: Audio: ac3, 48000 Hz, 5.1`)
	a, used, err := playArgs(ff, "/x.avi", p, 0, "x", "x")
	if err != nil {
		t.Fatal(err)
	}
	if used.name != sp.name {
		t.Fatalf("used=%s want=%s", used.name, sp.name)
	}
	s := strings.Join(a, " ")
	for _, want := range []string{"-c:v " + sp.name, "-pix_fmt " + sp.pix, "-force_key_frames"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %s", want, s)
		}
	}
}

func TestFfmpegDownloadProgress(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("ffmpeg-master-latest-win64-gpl/bin/ffmpeg.exe")
	f.Write(bytes.Repeat([]byte("x"), 3<<20))
	zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		w.Write(buf.Bytes())
	}))
	defer srv.Close()
	dir := t.TempDir()
	ffmpegSet(func(s *ffmpegState) { *s = ffmpegState{State: "downloading"} })
	if err := downloadFfmpeg(srv.URL+"/x.zip", dir, filepath.Join(dir, "ffmpeg.exe"), "ffmpeg.exe"); err != nil {
		t.Fatal(err)
	}
	ffmpegInstall.Lock()
	st := ffmpegInstall.st
	ffmpegInstall.Unlock()
	if st.State != "unpacking" || st.Total != int64(buf.Len()) || st.Got != st.Total {
		t.Fatalf("%+v", st)
	}
	if fi, err := os.Stat(filepath.Join(dir, "ffmpeg.exe")); err != nil || fi.Size() != 3<<20 {
		t.Fatal("not unpacked", err)
	}
}
