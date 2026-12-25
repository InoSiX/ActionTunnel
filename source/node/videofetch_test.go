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
	"time"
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
for a; do case "$a" in */video.*) out="$a";; esac; url="$a"; done
[ "$1" = --version ] && { echo 2026.01.01; exit 0; }
case "$url" in *unsupported*) echo "ERROR: Unsupported URL: $url"; exit 1;; esac
[ "${url##*=}" = privatevide ] && { echo "ERROR: [youtube] x: Private video"; exit 1; }
dir="$(dirname "$out")"
echo "at-progress 5 10 100"
printf 'the video' > "$dir/video.mp4"
printf 'jpg' > "$dir/video.jpg"
printf '{"title":"A <b> title","uploader":"Someone","upload_date":"20260102","description":"<script>x</script>","duration_string":"0:19"}' > "$dir/video.info.json"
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
	if j, _ := run("https://youtu.be/privatevide"); j.Status != "failed" || !strings.Contains(j.Error, "sign-in") || !j.NeedSignIn {
		t.Errorf("a private video: %s %s", j.Status, j.Error)
	}
	os.Remove(filepath.Join(a.dir, "bin", "deno"))
	t.Setenv("PATH", t.TempDir())
	installWait = time.Second
	defer func() { installWait = 15 * time.Minute }()
	if j, _ := run("https://youtu.be/jNQXAC9IVRw"); j.Status != "failed" || !strings.Contains(j.Error, "install") {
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

// On any site: a plain MP4 is saved as it is, anything else goes to yt-dlp.
func TestVideoFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as yt-dlp")
	}
	allowLoopbackDial(t)
	a, _, _ := loginTestApp(t)
	a.jobs = newJobQueue(a)
	os.MkdirAll(filepath.Join(a.dir, "bin"), 0o755)
	tools := func() {
		for _, n := range []string{"yt-dlp", "deno"} {
			os.WriteFile(filepath.Join(a.dir, "bin", n), []byte(fakeYtdlp), 0o755)
		}
	}
	pages := map[string]string{
		"/plain":       `<video src="/v.mp4"></video>`,
		"/blob":        `<video src="blob:http://x/1"></video>`,
		"/unsupported": `<video></video>`,
		"/text":        `<p>no video here</p>`,
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v.mp4" {
			w.Header().Set("Content-Type", "video/mp4")
			w.Write(bytes.Repeat([]byte("v"), 2000))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<!doctype html><title>T</title><body>" + pages[r.URL.Path] + "<p>" + longText + "</p>"))
	}))
	defer s.Close()
	run := func(p string, during func(*Job)) (*Job, string) {
		dir := t.TempDir()
		j := &Job{ID: "f" + randHex(4), answer: make(chan [2]string, 1), JobSpec: JobSpec{Mode: "website", Direct: true, Src: []string{s.URL + p}, MaxMB: 100, MaxPages: 10}}
		var status, why string
		done := make(chan struct{})
		go func() {
			a.jobs.execWebsite(j, &localStore{base: dir}, Loc{}, func(st, w string) { status, why = st, w })
			close(done)
		}()
		if during != nil {
			during(j)
		}
		<-done
		j.Status, j.Error = status, why
		out := ""
		filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				out += fi.Name() + "\n"
			}
			return nil
		})
		return j, out
	}
	tools()
	for _, c := range []struct {
		page, note string
		player     bool
	}{{"/plain", "", false}, {"/blob", "", true}, {"/unsupported", "does not know how", false}, {"/text", "", false}} {
		j, files := run(c.page, nil)
		if j.Status != "done" || (c.note == "") != (j.Note == "") || !strings.Contains(j.Note, c.note) || strings.Contains(files, "Video.html\n") != c.player {
			t.Errorf("%s: %s %q %q\n%s", c.page, j.Status, j.Error, j.Note, files)
		}
	}
	// without yt-dlp the job waits, and carries on once it is installed
	waiting := func(j *Job) bool {
		for i := 0; i < 100; i++ {
			a.jobs.mu.Lock()
			w := j.Status == "attention" && j.Attention != nil && j.Attention.Kind == "install"
			a.jobs.mu.Unlock()
			if w {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Error("no install offer")
		return false
	}
	t.Setenv("PATH", "/bin:/usr/bin")
	os.RemoveAll(filepath.Join(a.dir, "bin"))
	os.MkdirAll(filepath.Join(a.dir, "bin"), 0o755)
	if j, files := run("/blob", func(j *Job) {
		if waiting(j) {
			tools()
		}
	}); j.Note != "" || !strings.Contains(files, "Video.html") {
		t.Errorf("after install: %q\n%s", j.Note, files)
	}
	os.RemoveAll(filepath.Join(a.dir, "bin"))
	if j, _ := run("/blob", func(j *Job) {
		if waiting(j) {
			j.answer <- [2]string{"skip", ""}
		}
	}); j.Status != "done" || !strings.Contains(j.Note, "not installed") {
		t.Errorf("skipped: %s %q", j.Status, j.Note)
	}
}

// yt-dlp's proxy refuses this computer's own services.
func TestGuardProxy(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer s.Close()
	p := httptest.NewServer(guardHandler("Basic x"))
	defer p.Close()
	get := func(auth string) int {
		u := mustParseURL(t, p.URL)
		req, _ := http.NewRequest("GET", s.URL, nil)
		req.Header.Set("Proxy-Authorization", auth)
		resp, err := (&http.Transport{Proxy: http.ProxyURL(u)}).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := get("Basic y"); c != 407 {
		t.Errorf("without the password: %d", c)
	}
	if c := get("Basic x"); c != 502 {
		t.Errorf("this computer: %d", c)
	}
}

// yt-dlp gets the cookies of the page's site and no other.
func TestSiteCookies(t *testing.T) {
	all := []*browseCookie{
		{Name: "a", Value: "1", Domain: ".example.co.uk", Path: "/", Secure: true},
		{Name: "b", Value: "2", Domain: "cdn.example.co.uk", Path: "/"},
		{Name: "c", Value: "3", Domain: ".other.co.uk", Path: "/"},
		{Name: "d", Value: "4\nevil", Domain: ".example.co.uk", Path: "/"},
	}
	got := siteCookies("https://www.example.co.uk/v", all)
	if !strings.Contains(got, ".example.co.uk\tTRUE\t/\tTRUE\t0\ta\t1\n") || !strings.Contains(got, "\tb\t2\n") || strings.Contains(got, "other") || strings.Contains(got, "evil") {
		t.Errorf("%q", got)
	}
	if siteCookies("https://nothing.example.net/", all) != "" {
		t.Error("cookies of another site")
	}
}

// "Use my sign-in and try again" puts the saved page back with the sign-in and runs the job again.
func TestSignInRetry(t *testing.T) {
	a, _, _ := loginTestApp(t)
	a.jobs = newJobQueue(a)
	j := &Job{ID: "s1", Finished: 1, Status: "failed", NeedSignIn: true, JobSpec: JobSpec{Mode: "website", Src: []string{"https://example.com/v"}, Capture: "cap-x"}}
	a.jobs.jobs = append(a.jobs.jobs, j)
	c := &browseCapture{}
	s := &browseSession{a: a, tabs: map[string]*browseTab{}, retry: map[string]*browseCapture{j.ID: c}, jobs: []string{j.ID}}
	(&browseTab{s: s}).pressed("signin", j.ID, nil)
	defer delete(browseState.captures, "cap-x")
	if j.Status != "queued" || j.NeedSignIn || browseState.captures["cap-x"] != c || !c.signIn {
		t.Errorf("%s %v %v", j.Status, j.NeedSignIn, c.signIn)
	}
}
