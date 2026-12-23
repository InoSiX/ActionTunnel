package main

// 0.5.0: transfer activity, cloud sign-in and space, rclone install, backup sources,
// deployment downloads and share links, VNC packages.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- activity: what the Transfers button in the title bar shows ----------

// hActivity lists running and queued transfers on every device, and transfers
// scheduled in the next seven days. Apps show the Transfers button only while
// this is not empty.
func (a *App) hActivity(w http.ResponseWriter, r *http.Request, c *Ctx) {
	all := a.allJobs(c, 5*time.Second)
	active := []*Job{}
	for _, j := range all {
		if j.Finished == 0 {
			active = append(active, j)
		}
	}
	sort.Slice(active, func(i, k int) bool { return active[i].Order < active[k].Order })
	// 0.9.8: File Drop sends and receives show as transfers too (dock, window, button)
	active = append(active, a.dropActivityFor(c)...)
	a.mu.Lock()
	sched := []map[string]any{}
	horizon := time.Now().Add(7 * 24 * time.Hour)
	for _, rr := range a.recList("schedule") {
		s := decode[SchedRec](rr)
		if s == nil || !s.Enabled {
			continue
		}
		jobs := []string{}
		for _, st := range s.Steps {
			if st.Type == "job" {
				if sj := decode[SavedJobRec](a.recGet("savedjob", st.SavedJob)); sj != nil {
					jobs = append(jobs, sj.Name)
				}
			}
		}
		if len(jobs) == 0 {
			continue
		}
		base := time.Now()
		if last := schedLast(rr.ID); s.When.Type == "interval" && last > 0 {
			base = time.Unix(last, 0)
		}
		nx := nextRun(s.When, base)
		if nx.IsZero() || nx.After(horizon) {
			continue
		}
		sched = append(sched, map[string]any{"id": rr.ID, "name": s.Name, "next": nx.Unix(), "jobs": jobs, "backup": strings.HasPrefix(s.Name, "Backup: ")})
	}
	a.mu.Unlock()
	sort.Slice(sched, func(i, k int) bool { return sched[i]["next"].(int64) < sched[k]["next"].(int64) })
	writeJSON(w, 200, map[string]any{"active": active, "scheduled": sched, "count": len(active) + len(sched)})
}

// ---------- cloud: rclone, sign-in, space ----------

var rcloneInstall struct {
	sync.Mutex
	busy bool
	err  string
}

// hRcloneInstall downloads rclone (MIT licence) from rclone.org for this device,
// into the data folder, so cloud storage works without installing anything by hand.
func (a *App) hRcloneInstall(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master && !c.U.can("nas.edit", "*") {
		fail(w, 403, "only the master or a user who may add storage can install rclone")
		return
	}
	rcloneInstall.Lock()
	if rcloneInstall.busy {
		rcloneInstall.Unlock()
		fail(w, 409, "rclone is already being installed")
		return
	}
	rcloneInstall.busy = true
	rcloneInstall.Unlock()
	defer func() { rcloneInstall.Lock(); rcloneInstall.busy = false; rcloneInstall.Unlock() }()
	line, dst, code, err := a.installRclone()
	if err != nil {
		a.auditLog(c, "rclone.install", err.Error(), false)
		fail(w, code, err.Error())
		return
	}
	a.auditLog(c, "rclone.install", line, true)
	writeJSON(w, 200, map[string]any{"ok": true, "version": line, "path": dst})
}

// parseSHA256Sums finds the expected lowercase hex SHA-256 for filename in a SHA256SUMS file.
func parseSHA256Sums(sums []byte, filename string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		h := strings.ToLower(fields[0])
		if len(h) != 64 {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./")
		if name == filename {
			return h, true
		}
	}
	return "", false
}

// verifySHA256Sums verifies data against filename's hash in sums.
func verifySHA256Sums(sums []byte, filename string, data []byte) error {
	want, ok := parseSHA256Sums(sums, filename)
	if !ok {
		return fmt.Errorf("rclone SHA256SUMS has no entry for %s", filename)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != want {
		return fmt.Errorf("rclone download checksum mismatch for %s", filename)
	}
	return nil
}

var rcloneVerRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// installRclone downloads rclone into the data folder and points this device at it. It
// answers rclone's version line, the path and, on failure, the HTTP status to report
// (0.8.8: shared with Install missing programs on a device's page).
func (a *App) installRclone() (line, dst string, code int, err error) {
	osn := map[string]string{"windows": "windows", "linux": "linux"}[runtime.GOOS]
	arch := map[string]string{"amd64": "amd64", "arm64": "arm64", "arm": "arm-v7", "386": "386"}[runtime.GOARCH]
	if osn == "" || arch == "" {
		return "", "", 400, errors.New("no rclone download for this system")
	}
	// the versioned file: SHA256SUMS lives next to it (the rclone-current-* files have none)
	vresp, err := httpsGet("https://downloads.rclone.org/version.txt", 30*time.Second)
	if err != nil {
		return "", "", 502, errors.New("cannot reach rclone.org: " + err.Error())
	}
	vb, _ := io.ReadAll(io.LimitReader(vresp.Body, 256))
	vresp.Body.Close()
	ver := strings.TrimPrefix(strings.TrimSpace(string(vb)), "rclone ")
	if vresp.StatusCode != 200 || !rcloneVerRe.MatchString(ver) {
		return "", "", 502, errors.New("rclone.org did not say which version is current")
	}
	u := fmt.Sprintf("https://downloads.rclone.org/%s/rclone-%s-%s-%s.zip", ver, ver, osn, arch)
	resp, err := httpsGet(u, 10*time.Minute)
	if err != nil {
		return "", "", 502, errors.New("cannot download rclone: " + err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", 502, fmt.Errorf("rclone.org answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 200<<20))
	if err != nil {
		return "", "", 502, err
	}
	finalURL := resp.Request.URL
	sumsURL := finalURL.ResolveReference(&url.URL{Path: "SHA256SUMS"}).String()
	sresp, err := httpsGet(sumsURL, 30*time.Second)
	if err != nil {
		return "", "", 502, errors.New("cannot fetch rclone SHA256SUMS: " + err.Error())
	}
	sumsBody, serr := io.ReadAll(io.LimitReader(sresp.Body, 4<<20))
	sresp.Body.Close()
	if serr != nil {
		return "", "", 502, errors.New("cannot read rclone SHA256SUMS: " + serr.Error())
	}
	if sresp.StatusCode != 200 {
		return "", "", 502, fmt.Errorf("rclone SHA256SUMS answered %d", sresp.StatusCode)
	}
	if err := verifySHA256Sums(sumsBody, path.Base(finalURL.Path), body); err != nil {
		return "", "", 502, err
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", "", 502, errors.New("the rclone download is not a zip file")
	}
	name := "rclone"
	if runtime.GOOS == "windows" {
		name = "rclone.exe"
	}
	dir := filepath.Join(a.dir, "bin")
	os.MkdirAll(dir, 0o755)
	dst = filepath.Join(dir, name)
	for _, f := range zr.File {
		if path.Base(f.Name) != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			break
		}
		out, err := os.CreateTemp(dir, name+"-*.tmp")
		var tmp string
		if err == nil {
			tmp = out.Name()
			_, err = io.Copy(out, io.LimitReader(rc, 200<<20))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err == nil {
				_ = os.Chmod(tmp, 0o755)
			}
		}
		rc.Close()
		if err == nil {
			os.Remove(dst)
			err = os.Rename(tmp, dst)
		}
		if err != nil {
			if tmp != "" {
				os.Remove(tmp)
			}
			return "", "", 500, err
		}
		a.mu.Lock()
		a.node.RclonePath = dst
		a.saveNode()
		a.mu.Unlock()
		cmd := exec.Command(dst, "version")
		hideWindow(cmd)
		ver, _ := cmd.Output()
		line, _, _ = strings.Cut(string(ver), "\n")
		return strings.TrimSpace(line), dst, 200, nil
	}
	return "", "", 502, errors.New("rclone was not found in the download")
}

func (a *App) rcloneReady() (string, bool) {
	a.mu.Lock()
	bin := a.rclonePath()
	a.mu.Unlock()
	if fileExists(bin) {
		return bin, true
	}
	if p, err := exec.LookPath(bin); err == nil {
		return p, true
	}
	return bin, false
}

// cloudLogin is one browser sign-in run by "rclone authorize" on this device.
type cloudLogin struct {
	mu       sync.Mutex
	Provider string
	Name     string
	AuthURL  string // where the browser goes: the provider's sign-in page
	local    string // rclone's own address for the answer, 127.0.0.1:53682
	State    string // starting, waiting, saving, done, error
	Err      string
	Storage  string
	cmd      *exec.Cmd
	started  time.Time
}

var cloudLogins sync.Map
var cloudLoginMu sync.Mutex // rclone listens on one fixed port: one sign-in at a time

var authProviders = map[string]bool{"drive": true, "onedrive": true, "dropbox": true, "box": true, "pcloud": true, "yandex": true, "gcs": true, "zoho": true, "hidrive": true, "putio": true}

var rcloneURLRe = regexp.MustCompile(`http://127\.0\.0\.1:53682/auth\?state=[A-Za-z0-9_-]+`)

// hCloudLogin starts a sign-in. The answer holds the provider's sign-in address. The
// person signs in there; the provider sends the browser back to 127.0.0.1:53682.
// When the browser runs on this device (the Windows app), rclone gets the answer
// itself. The phone app catches the answer and passes it on; in another browser,
// the person pastes the address the sign-in ended on.
func (a *App) hCloudLogin(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Provider, Name, Folder string
		// the owner's own app registration with the provider (optional): its name, e.g.
		// "Action Tunnel", is then what the provider's consent page shows instead of rclone
		ClientID, ClientSecret string
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.ClientID, in.ClientSecret = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
	if strings.ContainsAny(in.ClientID+in.ClientSecret, "\r\n \t") || len(in.ClientID) > 300 || len(in.ClientSecret) > 300 {
		fail(w, 400, "the app ID or secret has spaces or line breaks in it")
		return
	}
	if !authProviders[in.Provider] {
		fail(w, 400, "that service signs in with a user name and password or keys instead")
		return
	}
	if !c.U.can("nas.edit", a.node.NodeID) && !c.U.Master {
		fail(w, 403, "your account may not add storage")
		return
	}
	bin, ok := a.rcloneReady()
	if !ok {
		writeJSON(w, 409, map[string]any{"error": "cloud storage needs rclone on this device", "needRclone": true})
		return
	}
	if !cloudLoginMu.TryLock() {
		// a sign-in that was left open: end it, then start over
		cloudLogins.Range(func(k, v any) bool {
			l := v.(*cloudLogin)
			l.mu.Lock()
			if l.cmd != nil && l.cmd.Process != nil {
				l.cmd.Process.Kill()
			}
			l.mu.Unlock()
			return true
		})
		time.Sleep(time.Second)
		if !cloudLoginMu.TryLock() {
			fail(w, 409, "another sign-in is running on this device; try again in a minute")
			return
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		for _, p := range cloudProviders {
			if p["id"] == in.Provider {
				name = p["name"]
			}
		}
	}
	l := &cloudLogin{Provider: in.Provider, Name: name, State: "starting", started: time.Now()}
	id := randHex(8)
	cloudLogins.Store(id, l)
	args := []string{"authorize", in.Provider}
	if in.ClientID != "" {
		args = append(args, in.ClientID, in.ClientSecret)
	}
	args = append(args, "--auth-no-open-browser")
	if t := rcloneAuthTemplate(bin); t != "" {
		args = append(args, "--template", t) // the page after signing in says Action Tunnel, not rclone
	}
	cmd := exec.Command(bin, args...)
	hideWindow(cmd)
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		cloudLoginMu.Unlock()
		fail(w, 500, err.Error())
		return
	}
	l.cmd = cmd
	found := make(chan struct{})
	go func() {
		defer cloudLoginMu.Unlock()
		defer time.AfterFunc(15*time.Minute, func() { cloudLogins.Delete(id) })
		var out strings.Builder
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		once := sync.Once{}
		for sc.Scan() {
			ln := sc.Text()
			out.WriteString(ln + "\n")
			if m := rcloneURLRe.FindString(ln); m != "" {
				once.Do(func() {
					// rclone's /auth page sends the browser on to the provider: take that address
					l.mu.Lock()
					l.local = m
					l.mu.Unlock()
					cl := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
					if resp, err := cl.Get(m); err == nil {
						loc := resp.Header.Get("Location")
						resp.Body.Close()
						l.mu.Lock()
						l.AuthURL, l.State = loc, "waiting"
						if loc == "" {
							l.AuthURL = m
						}
						l.mu.Unlock()
					}
					close(found)
				})
			}
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(10 * time.Minute):
			cmd.Process.Kill()
		}
		txt := out.String()
		tok := ""
		if i := strings.Index(txt, "--->"); i >= 0 {
			rest := txt[i+4:]
			if j := strings.Index(rest, "<---"); j >= 0 {
				tok = strings.TrimSpace(rest[:j])
			}
		}
		if tok == "" {
			if k := strings.Index(txt, "{\"access_token\""); k >= 0 {
				if e := strings.Index(txt[k:], "}"); e > 0 {
					tok = txt[k : k+e+1]
				}
			}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if tok == "" || !json.Valid([]byte(tok)) {
			l.State, l.Err = "error", "the sign-in was not completed"
			if strings.Contains(txt, "access_denied") {
				l.Err = "the sign-in was cancelled or refused"
			}
			return
		}
		l.State = "saving"
		sid := "st-" + randHex(6)
		rec := StorageRec{Name: l.Name, Type: "cloud", Share: strings.Trim(in.Folder, "/"), Opts: map[string]string{"provider": l.Provider, "token": tok}}
		if in.ClientID != "" { // the token can only be renewed with the app that issued it
			rec.Opts["client_id"], rec.Opts["client_secret"] = in.ClientID, in.ClientSecret
		}
		a.mu.Lock()
		err := a.sput(c, "storage", sid, rec, false)
		a.mu.Unlock()
		if err != nil {
			l.State, l.Err = "error", err.Error()
			return
		}
		storageAboutCache.Delete(sid)
		l.State, l.Storage = "done", sid
		a.auditLog(c, "storage.add", l.Name+" (signed in)", true)
	}()
	select {
	case <-found:
	case <-time.After(15 * time.Second):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.AuthURL == "" {
		writeJSON(w, 502, map[string]any{"error": "rclone did not start the sign-in; is it a recent version?", "id": id})
		return
	}
	// "node": the sign-in runs on this device; the app asks this device for its progress
	writeJSON(w, 200, map[string]any{"id": id, "url": l.AuthURL, "state": l.State, "callback": "http://127.0.0.1:53682/", "node": a.node.NodeID})
}

func (a *App) hCloudLoginStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	v, ok := cloudLogins.Load(r.URL.Query().Get("id"))
	if !ok {
		writeJSON(w, 404, map[string]any{"error": "this sign-in has ended", "ended": true})
		return
	}
	l := v.(*cloudLogin)
	l.mu.Lock()
	defer l.mu.Unlock()
	writeJSON(w, 200, map[string]any{"state": l.State, "error": l.Err, "storage": l.Storage, "name": l.Name})
}

// hCloudLoginAnswer passes the provider's answer (the address the browser was sent
// back to) to rclone on this device.
func (a *App) hCloudLoginAnswer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, URL string }
	if !readJSON(w, r, &in) {
		return
	}
	v, ok := cloudLogins.Load(in.ID)
	if !ok {
		fail(w, 404, "this sign-in has ended; start again")
		return
	}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || (u.Query().Get("code") == "" && u.Query().Get("error") == "") {
		fail(w, 400, "paste the whole address from the browser's address bar after signing in (it starts with http://127.0.0.1:53682/)")
		return
	}
	l := v.(*cloudLogin)
	_ = l
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Get("http://127.0.0.1:53682" + u.EscapedPath() + "?" + u.RawQuery)
	if err != nil {
		fail(w, 502, "the sign-in on this device has ended; start again")
		return
	}
	resp.Body.Close()
	okJSON(w)
}

// storage space, from "rclone about", cached for five minutes
type aboutEntry struct {
	at                time.Time
	Total, Used, Free int64
	Err               string
}

var storageAboutCache sync.Map

func (a *App) storageAbout(id string) *aboutEntry {
	if v, ok := storageAboutCache.Load(id); ok {
		e := v.(*aboutEntry)
		if time.Since(e.at) < 5*time.Minute {
			return e
		}
	}
	e := &aboutEntry{at: time.Now()}
	storageAboutCache.Store(id, e) // one lookup at a time
	st, err := a.openStore(Loc{Kind: "s", ID: id}, nil)
	if err != nil {
		e.Err = err.Error()
		return e
	}
	defer st.Close()
	rs, ok := st.(*rcloneStore)
	if !ok {
		e.Err = "not reported"
		return e
	}
	out, err := rs.run("about", "--json", rs.remote(""))
	if err != nil {
		e.Err = err.Error()
		return e
	}
	var ab struct{ Total, Used, Free *int64 }
	json.Unmarshal(out, &ab)
	if ab.Total != nil {
		e.Total = *ab.Total
	}
	if ab.Used != nil {
		e.Used = *ab.Used
	}
	if ab.Free != nil {
		e.Free = *ab.Free
	} else if e.Total > 0 {
		e.Free = e.Total - e.Used
	}
	return e
}

func (a *App) hStorageAbout(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if !c.U.storageOK(id, false) && !c.U.Master {
		fail(w, 403, "your account may not use this storage")
		return
	}
	if r.URL.Query().Get("fresh") == "1" {
		storageAboutCache.Delete(id)
	}
	e := a.storageAbout(id)
	writeJSON(w, 200, map[string]any{"total": e.Total, "used": e.Used, "free": e.Free, "error": e.Err, "at": e.at.Unix()})
}

// ---------- backup sources ----------

// hBackupPaths lists the usual folders to back up on this device: each user's
// Documents, Desktop, Pictures and so on, plus the drives.
func (a *App) hBackupPaths(w http.ResponseWriter, r *http.Request, c *Ctx) {
	out := []map[string]string{}
	add := func(label, p string) {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, map[string]string{"label": label, "path": p})
		}
	}
	if runtime.GOOS == "windows" {
		base := filepath.Join(os.Getenv("SystemDrive")+`\`, "Users")
		ents, _ := os.ReadDir(base)
		for _, e := range ents {
			n := e.Name()
			if !e.IsDir() || strings.EqualFold(n, "Public") || strings.EqualFold(n, "Default") || strings.EqualFold(n, "Default User") || strings.EqualFold(n, "All Users") {
				continue
			}
			for _, k := range []string{"Documents", "Desktop", "Pictures", "Videos", "Music", "Downloads"} {
				add(n+" › "+k, filepath.Join(base, n, k))
			}
			add(n+" › whole profile", filepath.Join(base, n))
		}
		for d := 'C'; d <= 'Z'; d++ {
			add(string(d)+": drive", string(d)+`:\`)
		}
	} else {
		ents, _ := os.ReadDir("/home")
		for _, e := range ents {
			if e.IsDir() {
				add(e.Name()+" › home folder", filepath.Join("/home", e.Name()))
			}
		}
		add("/etc (settings)", "/etc")
		for _, v := range []string{"/volume1", "/volume2", "/srv", "/mnt", "/media"} {
			add(v, v)
		}
	}
	a.mu.Lock()
	pub := []map[string]string{}
	for _, f := range a.node.Folders {
		pub = append(pub, map[string]string{"name": f.Name, "path": f.Path})
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"paths": out, "published": pub, "name": a.node.Name})
}

// ---------- deployment: packages from the update repository ----------

type ghEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"` // file, dir
	Size int64  `json:"size"`
}

// ghList lists a folder of the update repository through the GitHub API.
func (s updSource) ghList(p string) ([]ghEntry, error) {
	if s.owner == "" {
		return nil, errors.New("downloads need the update source to be a GitHub repository")
	}
	u := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s?ref=%s", s.owner, s.repo, escapePath(strings.Trim(p, "/")), url.QueryEscape(s.ref))
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ActionTunnel/"+version)
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if resp.StatusCode == 404 || resp.StatusCode == 401 || resp.StatusCode == 403 {
			if s.token == "" {
				return nil, fmt.Errorf("GitHub answered %d. If the repository is private, add a read-only token in Settings > Updates", resp.StatusCode)
			}
			return nil, fmt.Errorf("GitHub answered %d: the token may not read %s/%s, or %q does not exist", resp.StatusCode, s.owner, s.repo, p)
		}
		return nil, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var l []ghEntry
	if json.Unmarshal(b, &l) != nil {
		var one ghEntry
		if json.Unmarshal(b, &one) == nil && one.Type == "file" {
			return []ghEntry{one}, nil
		}
		return nil, errors.New("unexpected answer from GitHub")
	}
	return l, nil
}

// ghWalk lists every file below a folder.
func (s updSource) ghWalk(p string, depth int, out *[]ghEntry) error {
	if depth > 6 || len(*out) > 2000 {
		return errors.New("that folder is too large to download as a zip")
	}
	l, err := s.ghList(p)
	if err != nil {
		return err
	}
	for _, e := range l {
		switch e.Type {
		case "file":
			*out = append(*out, e)
		case "dir":
			if err := s.ghWalk(e.Path, depth+1, out); err != nil {
				return err
			}
		}
	}
	return nil
}

var deploySkip = map[string]bool{"source": true, "mockups": true, "updates": true, ".github": true}

var deployLabels = map[string][2]string{
	"windows":            {"Windows (PC service and app)", "windows"},
	"android":            {"Android app", "android"},
	"linux-x64":          {"Linux x64 (Debian, Ubuntu)", "linux"},
	"raspberry-pi-arm64": {"Raspberry Pi (64-bit)", "pi"},
	"synology":           {"Synology NAS (DSM 7)", "nas"},
}

// hDeploy lists what can be downloaded: each top folder of the repository with its
// files. A folder with one file downloads that file; a folder with several downloads
// as a zip.
func (a *App) hDeploy(w http.ResponseWriter, r *http.Request, c *Ctx) {
	src := a.updateSource()
	sub := strings.Trim(r.URL.Query().Get("path"), "/")
	l, err := src.ghList(sub)
	if err != nil {
		writeJSON(w, 200, map[string]any{"error": err.Error(), "items": []any{}})
		return
	}
	items := []map[string]any{}
	for _, e := range l {
		if sub == "" && (deploySkip[e.Name] || strings.HasPrefix(e.Name, ".")) {
			continue
		}
		if sub == "" && e.Type == "file" && !deployFile(e.Name) {
			continue
		}
		it := map[string]any{"name": e.Name, "path": e.Path, "type": e.Type, "size": e.Size}
		if lb, ok := deployLabels[e.Name]; ok {
			it["label"], it["icon"] = lb[0], lb[1]
		}
		if e.Type == "dir" {
			if kids, err := src.ghList(e.Path); err == nil {
				files := []map[string]any{}
				var total int64
				for _, k := range kids {
					files = append(files, map[string]any{"name": k.Name, "path": k.Path, "type": k.Type, "size": k.Size})
					total += k.Size
				}
				it["files"] = files
				it["single"] = len(kids) == 1 && kids[0].Type == "file"
				if len(kids) == 1 && kids[0].Type == "file" {
					it["file"] = kids[0].Path
				}
				// the installable package, when the folder also holds a bare binary. 0.8.2: the
				// newest one: the folders keep every release, and the first by name was 0.6.8
				best := ""
				for _, k := range kids {
					if k.Type == "file" && regexp.MustCompile(`\.(apk|deb|spk|msi|exe)$`).MatchString(k.Name) && (best == "" || deployNewer(k.Name, path.Base(best))) {
						best = k.Path
					}
				}
				if best != "" {
					it["package"] = best
				}
				it["size"] = total
			}
		}
		items = append(items, it)
	}
	st := a.settingsSafe()
	// the same files straight from GitHub (0.6.9), for a device that should not download
	// through the relay holder: github.com/<owner>/<repo>/raw/<ref>/<path>
	gh := ""
	if src.owner != "" {
		gh = "https://github.com/" + src.owner + "/" + src.repo + "/raw/" + src.ref + "/"
	}
	// 0.7.4: the newest signed release, so the page can warn when GitHub is ahead of the cluster
	latest := ""
	if m, _, err := a.fetchManifest(); err == nil {
		latest = m.Version
	}
	writeJSON(w, 200, map[string]any{"items": items, "source": src.base, "extra": st.Deploy, "ref": src.ref, "github": gh, "latest": latest, "running": version})
}

func deployFile(n string) bool {
	return regexp.MustCompile(`(?i)\.(apk|deb|spk|msi|exe|zip|cmd|ps1|sh|tar\.gz|tgz)$`).MatchString(n)
}

func (a *App) settingsSafe() SiteSettings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return *a.settings()
}

// deploySig signs a download link that works without signing in, for 24 hours: the
// link given to a new PC or phone that has no account yet.
func (a *App) deploySig(p string, exp int64) string {
	a.mu.Lock()
	key := append([]byte("deploy-link|"), a.node.SiteKey...)
	a.mu.Unlock()
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "%s|%d", p, exp)
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (a *App) hDeployLink(w http.ResponseWriter, r *http.Request, c *Ctx) {
	p := strings.Trim(r.URL.Query().Get("path"), "/")
	if p == "" || strings.Contains(p, "..") {
		fail(w, 400, "choose a package")
		return
	}
	exp := time.Now().Add(24 * time.Hour).Unix()
	q := url.Values{"path": {p}, "exp": {strconv.FormatInt(exp, 10)}, "sig": {a.deploySig(p, exp)}}
	a.mu.Lock()
	port := a.node.Port
	addrs := []string{}
	for _, n := range localNets() {
		addrs = append(addrs, "https://"+net.JoinHostPort(n.IP, strconv.Itoa(port)))
	}
	for _, x := range a.publicAddrs() {
		addrs = append(addrs, "https://"+x)
	}
	a.mu.Unlock()
	// 0.7.2: "download and sign in as" a chosen account, for the master and user managers.
	// The link opens Action Tunnel's page on the new device, signs that browser in once,
	// and starts the download. It works once, for 24 hours.
	as := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("as")))
	inv := ""
	if as != "" {
		a.mu.Lock()
		ok := c.U.Master || c.U.can("users.manage", "*")
		u := a.userRec(as)
		a.mu.Unlock()
		if !ok {
			fail(w, 403, "only the master or a user manager can make links that sign in")
			return
		}
		if u == nil || u.Status != "active" {
			fail(w, 400, "that account does not exist or is not active")
			return
		}
		iv := &invite{User: u.Name, Exp: time.Unix(exp, 0), By: c.Name}
		if strings.EqualFold(u.Name, c.Name) && c.Sess != nil {
			iv.Priv = c.Sess.Priv // your own account: the new session can act on every device
		} else if c.Sess != nil && c.Sess.Priv != nil {
			// 0.7.4: another account: a key of its own, vouched for by you, so the session
			// works on every device too (open question 34)
			iv.DPriv, iv.DCert = newDelegation(u.Name, c.Name, c.Sess.Priv, time.Now().AddDate(0, 0, 30), "")
		}
		inv = randHex(24)
		invites.Lock()
		for k, x := range invites.m {
			if time.Now().After(x.Exp) {
				delete(invites.m, k)
			}
		}
		invites.m[inv] = iv
		invites.Unlock()
		go a.auditLog(c, "deploy.invite", "sign-in link for "+u.Name, true)
	}
	trusted := a.trustedSelfLink()
	addrs = firstAddr(trusted, addrs)
	links := []string{}
	for _, b := range addrs {
		if inv != "" {
			links = append(links, b+"/#/invite/"+inv+"?dl="+url.QueryEscape("/api/deploy/dl?"+q.Encode()))
		} else {
			links = append(links, b+"/api/deploy/dl?"+q.Encode())
		}
	}
	out := map[string]any{"links": links, "expires": exp, "query": "/api/deploy/dl?" + q.Encode(), "signin": as, "trusted": trusted}
	if len(links) > 0 {
		out["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(qrPNG(links[0], 300))
	}
	writeJSON(w, 200, out)
}

// hDeployDownload: with a session, or with a signed link (no sign-in).
func (a *App) hDeployDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := strings.Trim(q.Get("path"), "/")
	exp, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
	signed := exp > time.Now().Unix() && hmac.Equal([]byte(q.Get("sig")), []byte(a.deploySig(p, exp)))
	if !signed {
		if c, _, _ := a.authenticate(r); c == nil {
			fail(w, 401, "this download link has expired; ask for a new one in Deployment")
			return
		}
	}
	if p == "" || strings.Contains(p, "..") {
		fail(w, 400, "bad path")
		return
	}
	src := a.updateSource()
	l, err := src.ghList(p)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	files := []ghEntry{}
	if len(l) == 1 && l[0].Type == "file" && l[0].Path == p {
		files = l // a file
	} else if err := src.ghWalk(p, 0, &files); err != nil {
		fail(w, 502, err.Error())
		return
	}
	if len(files) == 1 {
		resp, err := src.open(files[0].Path, 30*time.Minute)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName(path.Base(files[0].Path))))
		if files[0].Size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(files[0].Size, 10))
		}
		io.Copy(w, io.LimitReader(resp.Body, 1<<30))
		return
	}
	// several files: the folder as a zip, built while it downloads
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, safeName("ActionTunnel-"+version+"-"+path.Base(p))))
	zw := zip.NewWriter(w)
	for _, f := range files {
		rel := strings.TrimPrefix(f.Path, path.Dir(p)+"/")
		if path.Dir(p) == "." {
			rel = f.Path
		}
		resp, err := src.open(f.Path, 30*time.Minute)
		if err != nil {
			continue
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: rel, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			io.Copy(fw, io.LimitReader(resp.Body, 1<<30))
		}
		resp.Body.Close()
	}
	zw.Close()
}

// ---------- VNC: an installer for the device, downloaded at once ----------

// vncPackages are free VNC servers and viewers. Windows gets TightVNC's installer
// (GPL, free); Linux installs a server from its own package manager; Android opens
// the store page of a free viewer.
var vncPackages = map[string][]map[string]string{
	"windows": {
		{"label": "TightVNC for Windows (64-bit installer)", "url": "https://www.tightvnc.com/download/2.8.85/tightvnc-2.8.85-gpl-setup-64bit.msi", "kind": "download"},
		{"label": "TightVNC download page", "url": "https://www.tightvnc.com/download.php", "kind": "page"},
	},
	"linux": {
		{"label": "x11vnc (Debian, Ubuntu, Raspberry Pi OS)", "cmd": "sudo apt install -y x11vnc && x11vnc -storepasswd", "kind": "command"},
		{"label": "Raspberry Pi OS: turn on its own VNC server (wayvnc)", "cmd": "sudo raspi-config nonint do_vnc 0", "kind": "command"},
		{"label": "Raspberry Pi Connect (screen and shell in a browser)", "cmd": "sudo apt install -y rpi-connect && rpi-connect on && rpi-connect signin", "kind": "command"},
		{"label": "Remmina, to connect from Linux (VNC and Remote Desktop)", "cmd": "sudo apt install -y remmina remmina-plugin-vnc remmina-plugin-rdp", "kind": "command"},
	},
	"android": {
		{"label": "AVNC (free VNC viewer, Google Play)", "url": "https://play.google.com/store/apps/details?id=com.gaurav.avnc", "kind": "store"},
		{"label": "AVNC on F-Droid", "url": "https://f-droid.org/packages/com.gaurav.avnc/", "kind": "store"},
	},
}

func (a *App) hVNCPackages(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"packages": vncPackages})
}

// ---------- packages on the sign-in page (0.7.1) ----------
// Someone on the home network who opens the web interface of a Cluster Node can download
// Action Tunnel for their device without an account: the installable package of each
// platform, through signed links that last a day. Not offered from the internet.
var pubPkgs = struct {
	sync.Mutex
	at  time.Time
	out []map[string]any
}{}

func (a *App) hPublicPackages(w http.ResponseWriter, r *http.Request) {
	if !privateIP(clientIP(r)) {
		fail(w, 403, "only on the home network")
		return
	}
	pubPkgs.Lock()
	defer pubPkgs.Unlock()
	if pubPkgs.out == nil || time.Since(pubPkgs.at) > 10*time.Minute {
		src := a.updateSource()
		l, err := src.ghList("")
		if err != nil {
			writeJSON(w, 200, map[string]any{"packages": []any{}, "error": err.Error()})
			return
		}
		out := []map[string]any{}
		pkg := regexp.MustCompile(`\.(apk|deb|spk|msi|exe)$`)
		for _, e := range l {
			lb, ok := deployLabels[e.Name]
			if !ok || e.Type != "dir" {
				continue
			}
			kids, err := src.ghList(e.Path)
			if err != nil {
				continue
			}
			var best *ghEntry
			for i := range kids {
				k := &kids[i]
				if k.Type == "file" && pkg.MatchString(k.Name) && (best == nil || deployNewer(k.Name, best.Name)) {
					best = k
				}
			}
			if best != nil {
				out = append(out, map[string]any{"label": lb[0], "icon": lb[1], "platform": e.Name, "name": best.Name, "path": best.Path, "size": best.Size})
			}
		}
		pubPkgs.out, pubPkgs.at = out, time.Now()
	}
	exp := time.Now().Add(24 * time.Hour).Unix()
	res := []map[string]any{}
	for _, p := range pubPkgs.out {
		x := map[string]any{}
		for k, v := range p {
			x[k] = v
		}
		ps := p["path"].(string)
		q := url.Values{"path": {ps}, "exp": {strconv.FormatInt(exp, 10)}, "sig": {a.deploySig(ps, exp)}}
		x["url"] = "/api/deploy/dl?" + q.Encode()
		res = append(res, x)
	}
	writeJSON(w, 200, map[string]any{"packages": res, "version": version})
}

// ---------- sign-in links (0.7.2) ----------

type invite struct {
	User string
	By   string
	Exp  time.Time
	Priv ed25519.PrivateKey
	// 0.7.4: for another account, a delegated key and its certificate
	DPriv ed25519.PrivateKey
	DCert string
}

var invites = struct {
	sync.Mutex
	m map[string]*invite
}{m: map[string]*invite{}}

// POST /api/login/invite {token}: a link from Deployment signs this browser in, once.
func (a *App) hLoginInvite(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !readJSON(w, r, &in) {
		return
	}
	ip := clientIP(r)
	invites.Lock()
	iv := invites.m[in.Token]
	if iv != nil {
		delete(invites.m, in.Token) // once
	}
	invites.Unlock()
	if iv == nil || time.Now().After(iv.Exp) {
		time.Sleep(500 * time.Millisecond)
		fail(w, 401, "this sign-in link was already used or has expired; ask for a new one, or sign in with your password")
		return
	}
	a.mu.Lock()
	st := a.settings()
	if !privateIP(ip) && !st.WebInternet {
		a.mu.Unlock()
		fail(w, 403, "sign-in from the internet is off for this cluster (Settings › Security); the download still works")
		return
	}
	u := a.userRec(iv.User)
	if u == nil || u.Status != "active" {
		a.mu.Unlock()
		fail(w, 403, "this account is not active")
		return
	}
	s := a.newSession(u, "web", "", iv.Priv, r)
	if iv.Priv == nil && iv.DPriv != nil {
		s.DPriv, s.DCert = iv.DPriv, iv.DCert
	}
	a.mu.Unlock()
	setCookie(w, s)
	go a.auditLog(&Ctx{Name: strings.ToLower(u.Name), IP: ip}, "login", "sign-in link from "+iv.By, true)
	writeJSON(w, 200, map[string]any{"ok": true, "user": u.Name, "full": iv.Priv != nil || iv.DPriv != nil})
}

var deployVerRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// deployNewer (0.8.2): whether package a carries a later version than b ("ActionTunnel-0.8.1-x86_64.spk"
// over "...-0.6.8-..."; 0.10 after 0.9). Names without a version compare as text.
func deployNewer(a, b string) bool {
	va, vb := deployVerRe.FindStringSubmatch(a), deployVerRe.FindStringSubmatch(b)
	if va == nil || vb == nil {
		return a > b
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(va[i])
		y, _ := strconv.Atoi(vb[i])
		if x != y {
			return x > y
		}
	}
	return a > b
}
