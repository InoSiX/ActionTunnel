package main

// ---------- ActionTunnelApplet standalone Windows launcher ----------
//
// Serves the optional portable Windows WebView2 applet (Voice, Watch Together, Play Together)
// directly from Action Tunnel so it works over direct links, the cluster's front door, and
// zero-account guest tunnels (Cloudflare Quick Tunnel / localhost.run) with no external host.
// Keeps /guest/play/ActionTunnelPlay.exe as a compatibility alias pointing to the same binary.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// GET /guest/applet/ActionTunnelApplet.exe and GET /guest/play/ActionTunnelPlay.exe.
// Optional ?n=<nodeID> forwards from a node that lacks the binary (e.g. a Linux front door).
func (a *App) hGuestApplet(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	target := r.URL.Query().Get("n")
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if target != "" && target != self {
		a.wgForward(w, r, target, "/api/peer/applet", clientIP(r))
		return
	}
	a.serveGuestApplet(w, r)
}

// GET /api/peer/applet: the same, forwarded from another cluster node.
func (a *App) hPeerGuestApplet(w http.ResponseWriter, r *http.Request) {
	a.serveGuestApplet(w, r)
}

func guestAppletPath() string {
	names := []string{"ActionTunnelApplet.exe", "ActionTunnelPlay.exe"}
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, d, filepath.Join(d, "windows"))
	}
	dirs = append(dirs, "windows")
	for _, name := range names {
		for _, dir := range dirs {
			p := filepath.Join(dir, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p
			}
		}
	}
	return ""
}

func (a *App) serveGuestApplet(w http.ResponseWriter, r *http.Request) {
	p := guestAppletPath()
	if p == "" {
		fail(w, 404, "The optional Windows desktop applet is not included on this device yet.")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="ActionTunnelApplet.exe"`)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.ServeFile(w, r, p)
}

const appletName = "ActionTunnelApplet.exe"

// appletFillLoop fetches the applet on a Linux, Pi or Synology master that lacks
// it. An update from 1.0.12 or earlier runs the old updater, which skips files
// that are not installed yet.
func (a *App) appletFillLoop() {
	if runtime.GOOS != "linux" {
		return
	}
	for wait := 2 * time.Minute; ; wait = time.Hour {
		time.Sleep(wait)
		if guestAppletPath() != "" || a.fetchApplet(filepath.Dir(installedExe())) == nil {
			return
		}
	}
}

// fetchApplet downloads the applet of the running version into dir, checked
// against the signed manifest. A release without one is not an error.
func (a *App) fetchApplet(dir string) error {
	m, src, err := a.fetchManifest()
	if err != nil {
		return err
	}
	if m.Version != version {
		return errors.New("the release offered is not the running version")
	}
	f := m.Files[platformKey()+"+applet"]
	if f == nil {
		return nil
	}
	if f["file"] != appletName {
		return errors.New("unexpected applet file name in the manifest")
	}
	resp, err := src.open(f["url"], 15*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, err := os.CreateTemp(dir, appletName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) // gone already after the rename
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, 300<<20))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f["sha256"]) {
		return errors.New("the applet download does not match the signed manifest")
	}
	if err := os.Chmod(out.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(out.Name(), filepath.Join(dir, appletName))
}
