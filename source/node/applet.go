package main

// ---------- ActionTunnelApplet standalone Windows launcher ----------
//
// Serves the optional portable Windows WebView2 applet (Voice, Watch Together, Play Together)
// directly from Action Tunnel so it works over direct links, the cluster's front door, and
// zero-account guest tunnels (Cloudflare Quick Tunnel / localhost.run) with no external host.
// Keeps /guest/play/ActionTunnelPlay.exe as a compatibility alias pointing to the same binary.

import (
	"net/http"
	"os"
	"path/filepath"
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
