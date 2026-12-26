package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- signed updates from the Action Tunnel GitHub project ----------
//
// Each release commits its packages, unzipped, to the project and a manifest at
// updates/<channel>/manifest.json, signed with the Action Tunnel release key. A
// device only installs files whose SHA-256 is in a valid manifest, so the files may
// come from anywhere. The repository can be private: a read-only token then goes in
// Settings > Updates.

const defaultUpdateSource = "https://github.com/InoSiX/ActionTunnel"

type manifest struct {
	Version string                       `json:"version"`
	Channel string                       `json:"channel"`
	Expires int64                        `json:"expires"`
	Notes   string                       `json:"notes"`
	Files   map[string]map[string]string `json:"files"` // key -> url (or path in the project), sha256, file, label
	Sig     string                       `json:"sig"`
}

// payload is what the release key signs: the channel and an expiry are inside the
// signature, so an old or other-channel manifest cannot be replayed.
func (m *manifest) payload() []byte {
	b, _ := json.Marshal(map[string]any{"version": m.Version, "channel": m.Channel, "expires": m.Expires, "notes": m.Notes, "files": m.Files})
	return b
}

var ghRepoRe = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?(?:/tree/([A-Za-z0-9_./-]+))?/?$`)

type updSource struct {
	base, token string
	owner, repo string
	ref         string
}

func (a *App) updateSource() updSource {
	a.mu.Lock()
	st := a.settings()
	u, tok := strings.TrimSpace(st.UpdateURL), st.UpdateToken
	a.mu.Unlock()
	if u == "" {
		u = defaultUpdateSource
	}
	s := updSource{base: strings.TrimRight(u, "/"), token: cleanToken(tok)}
	if m := ghRepoRe.FindStringSubmatch(u); m != nil {
		s.owner, s.repo, s.ref = m[1], m[2], m[3]
		if s.ref == "" {
			s.ref = "main"
		}
	}
	return s
}

// open fetches a file of the release: a path inside the project, or a full URL.
func (s updSource) open(p string, timeout time.Duration) (*http.Response, error) {
	var (
		req *http.Request
		err error
	)
	switch {
	case strings.HasPrefix(p, "https://"):
		req, err = http.NewRequest("GET", p, nil)
		if err != nil {
			return nil, err
		}
		if s.token != "" && (strings.HasPrefix(p, "https://api.github.com/") || strings.HasPrefix(p, "https://github.com/")) {
			req.Header.Set("Authorization", "Bearer "+s.token)
		}
	case s.owner != "":
		// the contents API serves private repositories with a token, and public ones without
		u := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s?ref=%s", s.owner, s.repo, escapePath(p), url.QueryEscape(s.ref))
		req, err = http.NewRequest("GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github.raw")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if s.token != "" {
			req.Header.Set("Authorization", "Bearer "+s.token)
		}
	default:
		req, err = http.NewRequest("GET", s.base+"/"+escapePath(p), nil)
		if err != nil {
			return nil, err
		}
	}
	req.Header.Set("User-Agent", "ActionTunnel/"+version)
	req.Header.Set("Cache-Control", "no-cache") // 0.7.4: Refresh in the update dialog sees a new release at once
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		switch {
		case s.owner != "" && (resp.StatusCode == 404 || resp.StatusCode == 401 || resp.StatusCode == 403) && s.token == "":
			return nil, fmt.Errorf("GitHub answered %d for %s/%s. If the repository is private, add a read-only token in Settings > Updates", resp.StatusCode, s.owner, s.repo)
		case s.owner != "" && !tokenShaped(s.token):
			return nil, fmt.Errorf("the saved update token is not a GitHub personal access token (they start with github_pat_ or ghp_). Create a fine-grained token with read-only Contents access to %s/%s and paste only the token", s.owner, s.repo)
		case s.owner != "" && (resp.StatusCode == 401 || resp.StatusCode == 403):
			return nil, fmt.Errorf("GitHub refused the update token (%d). Check that it is valid and may read %s/%s", resp.StatusCode, s.owner, s.repo)
		case s.owner != "" && resp.StatusCode == 404 && p == "updates/stable/manifest.json":
			// GitHub answers 404, not 403, when a valid token may not see a private repository
			return nil, fmt.Errorf("GitHub found no %s in %s/%s with this token. Usually the token cannot see the repository: in GitHub's token settings, under Repository access, choose %s/%s and give Contents read-only access", p, s.owner, s.repo, s.owner, s.repo)
		case resp.StatusCode == 404:
			return nil, fmt.Errorf("%s was not found at the update source", p)
		}
		return nil, fmt.Errorf("the update source answered %d for %s", resp.StatusCode, p)
	}
	return resp, nil
}

func escapePath(p string) string {
	parts := strings.Split(strings.TrimLeft(p, "/"), "/")
	for i, x := range parts {
		parts[i] = url.PathEscape(x)
	}
	return strings.Join(parts, "/")
}

func (a *App) fetchManifest() (*manifest, updSource, error) {
	src := a.updateSource()
	a.mu.Lock()
	ch := a.node.UpdateChan
	a.mu.Unlock()
	if ch == "" {
		ch = "stable"
	}
	resp, err := src.open("updates/"+ch+"/manifest.json", 20*time.Second)
	if err != nil {
		return nil, src, err
	}
	defer resp.Body.Close()
	var m manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, src, errors.New("the update manifest cannot be read")
	}
	pk, _ := base64.StdEncoding.DecodeString(releasePublicKey)
	sig, _ := base64.StdEncoding.DecodeString(m.Sig)
	if len(pk) != ed25519.PublicKeySize || !ed25519.Verify(pk, m.payload(), sig) {
		return nil, src, errors.New("the update manifest is not signed by the Action Tunnel release key")
	}
	if m.Channel != ch {
		return nil, src, errors.New("the update manifest is for another channel")
	}
	if m.Expires < time.Now().Unix() {
		return nil, src, errors.New("the update manifest has expired; no newer release has been published")
	}
	latestKnown.Store(m.Version)
	return &m, src, nil
}

// latestKnown: the newest release seen in the signed manifest, for the apps' update
// button in the title bar (0.6.3). Checked every hour.
var latestKnown atomic.Value

func latestVersion() string { v, _ := latestKnown.Load().(string); return v }

func (a *App) latestLoop() {
	time.Sleep(time.Minute)
	for {
		// hourly: at six hours a new release stayed unnoticed most of the day unless someone checked by hand
		wait := time.Hour
		if a.inSite() {
			// 0.8.0: a failed check is tried again in 10 minutes, not at the next round (the update button
			// stayed away all day when the first check, a minute after start, found no network)
			if _, _, err := a.fetchManifest(); err != nil {
				wait = 10 * time.Minute
			}
		} else {
			wait = 5 * time.Minute
		}
		time.Sleep(wait)
	}
}

// platformKey names this device's files in the manifest.
func platformKey() string { return runtime.GOOS + "-" + runtime.GOARCH }

// packageKey names the installable package for this device: what a person downloads
// to install by hand.
func packageKey() string {
	switch {
	case isDSM():
		return "pkg-synology-" + runtime.GOARCH
	case runtime.GOOS == "windows":
		return "pkg-windows"
	case runtime.GOOS == "linux":
		return "pkg-deb-" + runtime.GOARCH
	}
	return ""
}

// updateFiles: every file this device replaces itself with, e.g. the service and,
// on Windows, the app and the sensor helper next to it.
func (m *manifest) updateFiles() []string {
	pk := platformKey()
	out := []string{}
	for k := range m.Files {
		if k == pk || strings.HasPrefix(k, pk+"+") {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) hUpdateCheck(w http.ResponseWriter, r *http.Request, c *Ctx) {
	m, src, err := a.fetchManifest()
	out := map[string]any{"current": version, "platform": platformKey(), "source": src.base}
	if st := a.loadUpdState(); st != nil {
		out["last"] = st
	}
	if pv := dsmPackageVersion(); pv != "" {
		out["dsmPackage"] = pv
	}
	if v, t := updatingNow(); v != "" {
		out["installing"], out["installingSince"] = v, t
	}
	if why, t := updWaitingNow(); why != "" {
		out["waiting"], out["waitingSince"] = why, t
	}
	if src.owner != "" {
		out["github"] = src.owner + "/" + src.repo
	}
	if err != nil {
		out["error"] = err.Error()
		writeJSON(w, 200, out)
		return
	}
	out["latest"], out["notes"] = m.Version, m.Notes
	out["available"] = newerVersion(m.Version, version)
	if newerVersion(m.Version, version) {
		a.mu.Lock()
		if note := a.pairNoteLocked(m.Version); note != "" { // pairupdate.go
			out["pairNote"] = note
		}
		a.mu.Unlock()
	}
	out["canApply"] = len(m.updateFiles()) > 0 || m.setupFile() != ""
	pkgs := []map[string]string{}
	want := r.URL.Query().Get("for") // "android" from the phone app
	for k, f := range m.Files {
		if !strings.HasPrefix(k, "pkg-") {
			continue
		}
		e := map[string]string{"key": k, "label": f["label"], "sha256": f["sha256"], "file": path.Base(f["url"]), "size": f["size"], "link": f["link"]}
		if f["link"] != "" {
			e["file"] = ""
		}
		if k == packageKey() || k == "pkg-"+want {
			e["mine"] = "1"
		}
		pkgs = append(pkgs, e)
	}
	sort.Slice(pkgs, func(i, j int) bool {
		return pkgs[i]["mine"] > pkgs[j]["mine"] || (pkgs[i]["mine"] == pkgs[j]["mine"] && pkgs[i]["label"] < pkgs[j]["label"])
	})
	out["packages"] = pkgs
	out["signed"] = m.signedField()
	writeJSON(w, 200, out)
}

func (m *manifest) signedField() map[string]string {
	return map[string]string{
		"payload": base64.StdEncoding.EncodeToString(m.payload()),
		"sig":     m.Sig,
	}
}

// hUpdateDownload passes a package through to the browser or the phone, so a
// private repository's token never leaves the device. The caller checks the
// SHA-256 given by hUpdateCheck.
func (a *App) hUpdateDownload(w http.ResponseWriter, r *http.Request, c *Ctx) {
	m, src, err := a.fetchManifest()
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	k := r.URL.Query().Get("key")
	f := m.Files[k]
	if f == nil || !strings.HasPrefix(k, "pkg-") || f["url"] == "" {
		fail(w, 404, "no such package in this release")
		return
	}
	resp, err := src.open(f["url"], 30*time.Minute)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName(path.Base(f["url"]))))
	w.Header().Set("X-AT-SHA256", f["sha256"])
	if resp.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	io.Copy(w, io.LimitReader(resp.Body, 400<<20))
}

func newerVersion(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, y := 0, 0
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func (a *App) hUpdateApply(w http.ResponseWriter, r *http.Request, c *Ctx) {
	// sleepAfter (0.10.0): go back to sleep by itself once the new version runs. Before,
	// the app that asked had to stay open for the whole install to send the sleep.
	var in struct {
		SleepAfter bool `json:"sleepAfter"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	json.NewDecoder(r.Body).Decode(&in) // an empty body is fine
	// updstagger.go: the other Cluster Master is installing; this device installs after it
	if why := a.stagBeginOrWait(in.SleepAfter, false); why != "" {
		a.auditLog(c, "update.apply", "waiting", true)
		writeJSON(w, 200, map[string]any{"ok": true, "waiting": why, "version": latestVersion(), "sleepAfter": in.SleepAfter, "message": why})
		return
	}
	m, err := a.applyUpdate(in.SleepAfter)
	if err != nil {
		if v, _ := updatingNow(); v == "" {
			a.stagRelease()
		}
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "update.apply", m.Version, true)
	if m.setupFile() != "" { // the installer stops and restarts the service itself
		writeJSON(w, 200, map[string]any{"ok": true, "version": m.Version, "sleepAfter": in.SleepAfter, "message": "Installing " + m.Version + ". " + a.node.Name + " is back in about a minute; you stay signed in."})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": m.Version, "sleepAfter": in.SleepAfter, "message": "Installed " + m.Version + ". The service restarts in a few seconds." + dsmNote()})
	go func() {
		time.Sleep(2 * time.Second)
		a.restartKeep()
	}()
}

// applyUpdate downloads every file for this platform, checks each against the
// signed manifest, and only then swaps them in. The old files stay as .old.
// updating: the update this device is installing right now (0.6.2). Apps show it and
// refuse a second "Update now" while it runs.
var updating struct {
	sync.Mutex
	ver   string
	since time.Time
}

func updatingNow() (string, int64) {
	updating.Lock()
	defer updating.Unlock()
	if updating.ver != "" && time.Since(updating.since) > 15*time.Minute {
		updating.ver = "" // the service would have restarted long ago
	}
	if updating.ver == "" {
		return "", 0
	}
	return updating.ver, updating.since.Unix()
}

func (a *App) applyUpdate(sleepAfter bool) (m *manifest, err error) {
	updating.Lock()
	if updating.ver != "" && time.Since(updating.since) < 15*time.Minute {
		v := updating.ver
		updating.Unlock()
		return nil, errors.New("already installing " + v + "; wait for it to finish")
	}
	updating.ver, updating.since = "a new version", time.Now()
	updating.Unlock()
	a.holdFor(10 * time.Minute) // a PC woken for this would doze off again after two minutes
	defer func() {
		updating.Lock()
		if err != nil {
			updating.ver = ""
		} else if m != nil {
			updating.ver = m.Version // stays set until the service restarts
			a.markUpdating(m.Version, sleepAfter)
		}
		updating.Unlock()
		a.mu.Lock()
		a.publishSelfLocked()
		a.mu.Unlock()
	}()
	a.mu.Lock()
	a.publishSelfLocked()
	a.mu.Unlock()
	return a.applyUpdate1()
}

func (a *App) applyUpdate1() (*manifest, error) {
	m, src, err := a.fetchManifest()
	if err != nil {
		return nil, err
	}
	if !newerVersion(m.Version, version) {
		return nil, errors.New("the offered version is not newer than this one; downgrades are refused")
	}
	if k := m.setupFile(); k != "" {
		return m, a.applySetup(m, src, k)
	}
	keys := m.updateFiles()
	if len(keys) == 0 {
		return nil, fmt.Errorf("this release has no update for %s; download the package instead", platformKey())
	}
	exe := installedExe() // not the renamed old file a previous update left running
	dir := filepath.Dir(exe)
	type staged struct {
		tmp, dst string
		existed  bool
	}
	done := []staged{}
	cleanup := func() {
		for _, s := range done {
			os.Remove(s.tmp)
		}
	}
	for _, k := range keys {
		f := m.Files[k]
		dst := exe
		existed := true
		mode := os.FileMode(0o755)
		if name := f["file"]; name != "" && k != platformKey() {
			if name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) {
				cleanup()
				return nil, errors.New("the manifest names a file outside the program folder")
			}
			dst = filepath.Join(dir, name)
			if _, err := os.Stat(dst); err != nil {
				if name == "ActionTunnelApplet.exe" && errors.Is(err, os.ErrNotExist) {
					// Always deliver the optional Windows guest applet to Linux/Pi/Synology
					// masters too, so they can serve /guest/applet/ActionTunnelApplet.exe.
					existed = false
					mode = 0o644
				} else {
					continue // not installed here (e.g. no desktop app on this PC)
				}
			} else if name == "ActionTunnelApplet.exe" {
				mode = 0o644
			}
		}
		resp, err := src.open(f["url"], 15*time.Minute)
		if err != nil {
			cleanup()
			return nil, err
		}
		tmp := dst + ".new"
		out, err := os.Create(tmp)
		if err != nil {
			resp.Body.Close()
			cleanup()
			return nil, err
		}
		h := sha256.New()
		_, cerr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, 300<<20))
		resp.Body.Close()
		out.Close()
		done = append(done, staged{tmp, dst, existed})
		if cerr != nil || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f["sha256"]) {
			cleanup()
			return nil, fmt.Errorf("the download of %s does not match the signed manifest", filepath.Base(dst))
		}
		os.Chmod(tmp, mode)
	}
	rollback := func(swapped int) {
		for j := swapped - 1; j >= 0; j-- {
			p := done[j]
			os.Remove(p.dst)
			if p.existed {
				os.Rename(p.dst+".old", p.dst)
			}
		}
	}
	for i, s := range done {
		old := s.dst + ".old"
		if s.existed {
			os.Remove(old)
			if err := os.Rename(s.dst, old); err != nil {
				rollback(i)
				cleanup()
				return nil, err
			}
		}
		if err := os.Rename(s.tmp, s.dst); err != nil {
			if s.existed {
				os.Rename(old, s.dst)
			}
			rollback(i)
			cleanup()
			return nil, err
		}
	}
	return m, nil
}

// updateLoop checks once a day. With automatic updates on, a newer release is
// installed; otherwise the administrators are told once per version.
func (a *App) updateLoop() {
	time.Sleep(3 * time.Minute)
	told := ""
	for {
		a.mu.Lock()
		auto, in := a.node.AutoUpdate, a.inSite()
		a.mu.Unlock()
		if in {
			if m, _, err := a.fetchManifest(); err == nil && newerVersion(m.Version, version) {
				if auto && a.loadUpdState().holdsBack(m.Version, time.Now()) {
					logf("automatic update: %s did not take last time; trying again tomorrow (or use Update now)", m.Version)
				} else if auto && (len(m.updateFiles()) > 0 || m.setupFile() != "") {
					if !a.installRelease(m) {
						time.Sleep(time.Hour) // look again in an hour, not tomorrow
						continue
					}
				} else if told != m.Version {
					told = m.Version
					a.raise("update_available", "", "Update available", fmt.Sprintf("Action Tunnel %s is available for %s (this device runs %s). Open Settings > Updates on it.", m.Version, a.node.Name, version), "info")
				}
			}
		}
		time.Sleep(24 * time.Hour)
	}
}

// installRelease installs m on this device and restarts it, one Cluster Master at a time.
// False: the update was left to updateAfterPartner, which waited for the other one.
func (a *App) installRelease(m *manifest) bool {
	// updstagger.go: when the other Cluster Master is installing, this waits for it
	// and installs afterwards itself (or gives up with an alert)
	if why := a.stagBeginOrWait(false, true); why != "" {
		return false
	}
	if _, err := a.applyUpdate(false); err == nil && m.setupFile() != "" {
		logf("installing %s; the installer restarts the service", m.Version)
	} else if err == nil {
		logf("updated to %s; restarting", m.Version)
		a.restartKeep()
	} else {
		if v, _ := updatingNow(); v == "" {
			a.stagRelease()
		}
		logf("automatic update failed: %v", err)
		a.recordUpdateFailure(m.Version, err)
		a.raise("update_failed", "", "Automatic update failed on "+a.node.Name, "Installing "+m.Version+" failed: "+err.Error(), "critical")
	}
	return true
}

var ghTokenRe = regexp.MustCompile(`(github_pat_[A-Za-z0-9_]{20,}|gh[pousr]_[A-Za-z0-9]{20,})`)

// cleanToken takes the token out of whatever was pasted: a whole line from GitHub,
// "Bearer ...", quotes or spaces around it.
func cleanToken(t string) string {
	t = strings.TrimSpace(t)
	if m := ghTokenRe.FindString(t); m != "" {
		return m
	}
	return strings.Trim(strings.TrimPrefix(strings.TrimPrefix(t, "Bearer "), "token "), "\"' ")
}

func tokenShaped(t string) bool { return t == "" || ghTokenRe.MatchString(t) }

// tokenInfo describes the saved token for Settings > Updates without showing it.
func tokenInfo(t string) map[string]any {
	c := cleanToken(t)
	out := map[string]any{"set": c != ""}
	if c == "" {
		return out
	}
	out["shape"] = map[bool]string{true: "ok", false: "not-a-token"}[tokenShaped(c)]
	out["kind"] = map[bool]string{true: "fine-grained", false: "classic"}[strings.HasPrefix(c, "github_pat_")]
	out["hint"] = c[:min(len(c), 11)] + "…" + c[max(0, len(c)-4):]
	out["trimmed"] = c != strings.TrimSpace(t)
	return out
}

// setupFile names the Windows installer in the release ("setup-windows-amd64"), or "".
// From 0.6.0 a Windows device updates by running it silently.
func (m *manifest) setupFile() string {
	k := "setup-" + platformKey()
	if runtime.GOOS == "windows" && m.Files[k] != nil && m.Files[k]["url"] != "" {
		return k
	}
	return ""
}

// applySetup downloads the installer, checks it against the signed manifest and
// starts it. It stops this service, replaces the files and starts the new version.
func (a *App) applySetup(m *manifest, src updSource, k string) error {
	f := m.Files[k]
	dir := filepath.Join(a.dir, "update")
	os.MkdirAll(dir, 0o700)
	dst := filepath.Join(dir, "ActionTunnel-Setup.exe")
	resp, err := src.open(f["url"], 15*time.Minute)
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		resp.Body.Close()
		return err
	}
	h := sha256.New()
	_, cerr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, 300<<20))
	resp.Body.Close()
	out.Close()
	if cerr != nil || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f["sha256"]) {
		os.Remove(dst)
		return errors.New("the downloaded installer does not match the signed manifest")
	}
	logf("starting the installer for %s", m.Version)
	return a.runInstaller(dst)
}
