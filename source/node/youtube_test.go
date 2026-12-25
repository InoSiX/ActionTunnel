package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestYouTubeAddresses(t *testing.T) {
	for addr, want := range map[string]string{
		"https://www.youtube.com/watch?v=jNQXAC9IVRw&t=3":     "jNQXAC9IVRw",
		"https://youtu.be/jNQXAC9IVRw?si=x":                   "jNQXAC9IVRw",
		"https://m.youtube.com/shorts/jNQXAC9IVRw":            "jNQXAC9IVRw",
		"https://www.youtube-nocookie.com/embed/jNQXAC9IVRw":  "jNQXAC9IVRw",
		"https://www.youtube.com/":                            "",
		"https://www.youtube.com/watch?v=--exec":              "",
		"https://notyoutube.com/watch?v=jNQXAC9IVRw":          "",
		"https://youtube.com.example.net/watch?v=jNQXAC9IVRw": "",
	} {
		if got := youtubeID(mustParseURL(t, addr)); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
	ids := youtubeIDs(mustParseURL(t, "https://www.youtube.com/"), nil)
	if len(ids) != 0 {
		t.Errorf("the home page alone: %v", ids)
	}
}

// a stand-in for yt-dlp that writes what the real one would
const fakeYtdlp = `#!/bin/sh
for a; do case "$prev" in -o) out="$a";; esac; prev="$a"; url="$a"; done
[ "$1" = --version ] && { echo 2026.01.01; exit 0; }
id="${url##*=}"
[ "$id" = privatevide ] && { echo "ERROR: [youtube] x: Private video"; exit 1; }
dir="$(dirname "$out")"
echo "at-progress 5 10 100"
printf 'the video' > "$dir/$id.mp4"
printf 'jpg' > "$dir/$id.jpg"
printf '{"title":"A <b> title","uploader":"Someone","upload_date":"20260102","description":"<script>x</script>","duration_string":"0:19"}' > "$dir/$id.info.json"
`

func TestYouTubeBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as yt-dlp")
	}
	a, _, _ := loginTestApp(t)
	out := t.TempDir()
	a.node.Folders = []Folder{{Name: "Saves", Path: out}}
	a.jobs = newJobQueue(a)
	os.MkdirAll(filepath.Join(a.dir, "bin"), 0o755)
	for _, n := range []string{"yt-dlp", "deno"} {
		os.WriteFile(filepath.Join(a.dir, "bin", n), []byte(fakeYtdlp), 0o755)
	}
	run := func(src string) (*Job, string) {
		dir := t.TempDir()
		st := &localStore{base: dir}
		j := &Job{ID: "y" + randHex(4), JobSpec: JobSpec{Mode: "website", Src: []string{src}, MaxMB: 100, MaxPages: 10}}
		var status, why string
		a.jobs.execWebsite(j, st, Loc{}, func(s, w string) { status, why = s, w })
		j.Status, j.Error = status, why
		return j, dir
	}
	j, dir := run("https://www.youtube.com/watch?v=jNQXAC9IVRw")
	if j.Status != "done" {
		t.Fatalf("%s: %s", j.Status, j.Error)
	}
	files := map[string]string{}
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			files[filepath.Base(p)] = string(b)
		}
		return nil
	})
	page := files["index.html"]
	if files["A _b_ title [jNQXAC9IVRw].mp4"] != "the video" && !strings.Contains(page, "<video controls") {
		t.Fatalf("files: %v", files)
	}
	if !strings.Contains(page, "A &lt;b&gt; title") || strings.Contains(page, "<script>") || !strings.Contains(page, `poster="Videos/jNQXAC9IVRw.jpg"`) {
		t.Errorf("page: %s", page)
	}
	if files["Videos.html"] == "" || files["Open www.youtube.com.html"] == "" {
		t.Errorf("no video list or opener: %v", files)
	}
	if j, _ := run("https://youtu.be/privatevide"); j.Status != "failed" || !strings.Contains(j.Error, "sign-in") {
		t.Errorf("a private video: %s %s", j.Status, j.Error)
	}
	os.Remove(filepath.Join(a.dir, "bin", "deno"))
	t.Setenv("PATH", t.TempDir())
	if j, _ := run("https://youtu.be/jNQXAC9IVRw"); j.Status != "failed" || !strings.Contains(j.Error, "Install") {
		t.Errorf("without the programs: %s %s", j.Status, j.Error)
	}
}

// The programs are put in place only when they match the release's checksums.
func TestYouTubeInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the download")
	}
	yt, deno, err := ytAssets(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	f, _ := zw.Create("deno")
	f.Write([]byte(fakeYtdlp))
	zw.Close()
	sum := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	bad := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA2-256SUMS":
			h := sum([]byte(fakeYtdlp))
			if bad {
				h = sum([]byte("other"))
			}
			w.Write([]byte(h + "  " + yt + "\n"))
		case "/" + yt:
			w.Write([]byte(fakeYtdlp))
		case "/" + deno + ".sha256sum":
			w.Write([]byte("Hash      : " + strings.ToUpper(sum(z.Bytes())) + "\n"))
		case "/" + deno:
			w.Write(z.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	defer func(a, b string) { ytdlpRelease, denoRelease = a, b }(ytdlpRelease, denoRelease)
	ytdlpRelease, denoRelease = s.URL+"/", s.URL+"/"
	a, _, _ := loginTestApp(t)
	bad = true
	if _, err := a.installYtdlp(); err == nil || fileExists(filepath.Join(a.dir, "bin", "yt-dlp")) {
		t.Fatalf("a download with the wrong checksum: %v", err)
	}
	bad = false
	if _, err := a.installYtdlp(); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(a.dir, "bin", "yt-dlp")) || !fileExists(filepath.Join(a.dir, "bin", "deno")) {
		t.Fatal("not installed")
	}
}
