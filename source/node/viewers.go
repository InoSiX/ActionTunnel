package main

// Who is looking at this device's screen now, for the tray app's quiet tab at the screen's
// edge (it replaces the loud "someone is viewing" notification): WebRTC screens and Action
// Tunnel VNC, with a few figures each. Loopback only.

import (
	"net"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

type viewerInfo struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // "webrtc" or "vnc"
	Who     string `json:"who"`
	Seconds int    `json:"seconds"`
	Codec   string `json:"codec,omitempty"`
	Screen  int    `json:"screen"`
	Window  bool   `json:"window,omitempty"`
	Held    bool   `json:"held,omitempty"` // a hidden tab
	Play    bool   `json:"play,omitempty"`
	Relay   bool   `json:"relay,omitempty"`
	Frames  int64  `json:"frames"`
	Bytes   int64  `json:"bytes"`
}

type vncViewer struct {
	net.Conn
	who     string
	started time.Time
	sent    atomic.Int64
}

func (v *vncViewer) Write(p []byte) (int, error) {
	n, err := v.Conn.Write(p)
	v.sent.Add(int64(n))
	return n, err
}

var vncViewers sync.Map // id -> *vncViewer

// vncWatch lists a VNC viewer while it is served; call the returned function when it left.
func vncWatch(c net.Conn, who string) (net.Conn, func()) {
	v := &vncViewer{Conn: c, who: who, started: time.Now()}
	id := randHex(8)
	vncViewers.Store(id, v)
	return v, func() { vncViewers.Delete(id) }
}

func clientHost(c net.Conn) string {
	h, _, err := net.SplitHostPort(c.RemoteAddr().String())
	if err != nil {
		return c.RemoteAddr().String()
	}
	return h
}

func viewersNow() []viewerInfo {
	out := []viewerInfo{}
	rtcSessions.Range(func(_, x any) bool {
		s := x.(*rtcSession)
		if s.pc == nil || s.soundOnly { // a controller helper, or the sound beside a VNC screen
			return true
		}
		s.mu.Lock()
		codec := s.codec // it can change while connected (rtc_switch.go)
		s.mu.Unlock()
		out = append(out, viewerInfo{ID: s.id, Kind: "webrtc", Who: s.user, Seconds: int(time.Since(s.started).Seconds()),
			Codec: codec, Screen: s.monitor, Window: s.window != 0, Held: s.held.Load(), Play: s.play != "",
			Relay: rtcRelayed(s.pc), Frames: s.frames.Load(), Bytes: s.bytes.Load()})
		return true
	})
	vncViewers.Range(func(id, x any) bool {
		v := x.(*vncViewer)
		out = append(out, viewerInfo{ID: id.(string), Kind: "vnc", Who: v.who, Seconds: int(time.Since(v.started).Seconds()), Bytes: v.sent.Load()})
		return true
	})
	// the longest connected first, so rows do not jump about
	sort.Slice(out, func(i, j int) bool {
		if out[i].Seconds != out[j].Seconds {
			return out[i].Seconds > out[j].Seconds
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// rtcRelayed: whether the pictures go through the Cluster Master's relay.
func rtcRelayed(pc *webrtc.PeerConnection) bool {
	sctp := pc.SCTP()
	if sctp == nil || sctp.Transport() == nil || sctp.Transport().ICETransport() == nil {
		return false
	}
	p, err := sctp.Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || p == nil {
		return false
	}
	return p.Local.Typ == webrtc.ICECandidateTypeRelay || p.Remote.Typ == webrtc.ICECandidateTypeRelay
}

// GET /api/local/viewers
func (a *App) hViewers(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return
	}
	writeJSON(w, 200, map[string]any{"viewers": viewersNow()})
}

// POST /api/local/viewers/stop: the person at the PC ends all screen viewing. The header keeps
// a web page open on this PC from doing it (a browser asks first before sending it).
func (a *App) hViewersStop(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) || r.Header.Get("X-AT-Tray") == "" {
		fail(w, 403, "local only")
		return
	}
	rtcSessions.Range(func(_, x any) bool {
		if s := x.(*rtcSession); s.pc != nil {
			go s.close("stopped on the PC")
		}
		return true
	})
	vncViewers.Range(func(_, x any) bool {
		x.(*vncViewer).Close()
		return true
	})
	writeJSON(w, 200, map[string]any{"ok": true})
}
