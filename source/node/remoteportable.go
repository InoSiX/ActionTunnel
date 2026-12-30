package main

// ---------- the portable Remote Desktop tool (ActionTunnelRemote.exe) ----------
//
// A small Windows program, run from anywhere without installing, that opens this cluster's
// sign-in page in a window of its own. Its sign-in (Kind "portable") is refused for an
// account without two-factor sign-in, asks for the code every time, never stays signed in,
// and reaches the remote screen (WebRTC) and the built-in VNC viewer only.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const portableKind = "portable"

// portableLife is the longest a sign-in from the portable tool lasts.
const portableLife = 12 * time.Hour

const portableName = "ActionTunnelRemote.exe"

// portableAllowed is every call a sign-in from the portable tool may make. Anything not
// listed is refused, so a borrowed computer cannot manage the cluster or read files.
func portableAllowed(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == http.MethodGet {
		switch p {
		case "/api/status", "/api/me", "/api/site", "/api/events", "/api/vnc/ws", "/api/vnc/builtin", "/api/me/shortcuts", "/api/tunnels/status":
			return true
		}
		if strings.HasPrefix(p, "/api/avatar") {
			return true
		}
	}
	// the remote screen itself, and the files dragged in and out of it
	return p == "/api/rtc/config" || p == "/api/rtc/offer" || p == "/api/rtc/close" || p == "/api/rtc/identify" ||
		p == "/api/rtc/drop" || strings.HasPrefix(p, "/api/rtc/drop/")
}

// GET /portable/ActionTunnelRemote.exe: the program itself, from this device. It holds
// nothing of the cluster's, and is of no use without an account.
func (a *App) hPortableExe(w http.ResponseWriter, r *http.Request) {
	if a.locked() {
		fail(w, 423, "not available right now")
		return
	}
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, d, filepath.Join(d, "windows"))
	}
	for _, dir := range append(dirs, "windows") {
		p := filepath.Join(dir, portableName)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="`+portableName+`"`)
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, p)
			return
		}
	}
	fail(w, 404, "The portable Remote Desktop tool is not on this device. Download it from a Windows PC or the Synology of this cluster.")
}
