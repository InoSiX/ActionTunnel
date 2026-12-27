package main

// ---------- who may watch this computer's screen directly (Voice) ----------
//
// A viewer's WebRTC offer makes this computer capture its own screen, so it is answered only
// while this computer's own page is sharing that screen: the page is on this computer (not
// a browser elsewhere, a guest or a phone whose voice runs through it), and it has said it
// shares with the Windows app's capture. Everyone else's share goes through the voice server.

import (
	"net"
	"net/http"
	"sync"
)

type vshareCfg struct {
	Mon, Mon2 int
	Win       int64
	Width     int
	FPS       int
	Sound     int64
}

type vshareGate struct {
	mu      sync.Mutex
	local   bool // the page is this computer's own, signed in
	cfg     vshareCfg
	haveCfg bool              // the Windows app said what it captures, for the share now starting or on
	on      bool              // that share is on
	gen     int               // moves on whenever what is shared stops or changes
	viewers map[uint32]string // viewer session id -> rtcSession id
}

// localVoicePage: a signed-in page on this computer itself. A tunnel or the front door also
// connects over loopback, but names another host or says whom it forwards for.
func localVoicePage(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	if r.URL.Path != "/api/mumble" || ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Host", "Forwarded", "Cf-Connecting-Ip", "X-AT-Voice-Hop"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (g *vshareGate) takeLocked() map[uint32]string {
	old := g.viewers
	g.viewers = nil
	return old
}

// config records what the Windows app captures. When that changes during a share, the
// viewers' sessions (still on the old screen or window) are returned to be ended.
func (g *vshareGate) config(c vshareCfg) (ended map[uint32]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	o := g.cfg
	if g.on && (o.Mon != c.Mon || o.Win != c.Win || o.Sound != c.Sound) {
		g.gen++
		ended = g.takeLocked()
	}
	g.cfg, g.haveCfg = c, true
	return ended
}

// share follows the page's "share" message; the sessions of a share that stopped are returned.
func (g *vshareGate) share(name string, cam bool) (ended map[uint32]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if name != "" && !cam && g.haveCfg {
		g.on = true
		return nil
	}
	g.on, g.haveCfg = false, false
	g.gen++
	return g.takeLocked()
}

// reset forgets everything (the voice connection ends or starts again).
func (g *vshareGate) reset() map[uint32]string { return g.share("", false) }

// offer says whether a viewer's offer may be answered now, and with what capture.
func (g *vshareGate) offer() (cfg vshareCfg, gen int, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg, g.gen, g.local && g.on
}

// add keeps a viewer's new session, unless the share stopped or changed while it was made.
func (g *vshareGate) add(viewer uint32, id string, gen int) (old string, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.on || gen != g.gen {
		return "", false
	}
	if g.viewers == nil {
		g.viewers = map[uint32]string{}
	}
	old = g.viewers[viewer]
	g.viewers[viewer] = id
	return old, true
}

// drop forgets the viewers that stay says are gone, and returns their sessions.
func (g *vshareGate) drop(stays func(viewer uint32) bool) (ended []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for v, id := range g.viewers {
		if !stays(v) {
			ended = append(ended, id)
			delete(g.viewers, v)
		}
	}
	return ended
}

func closeRtcSession(id, why string) {
	if v, ok := rtcSessions.Load(id); ok && id != "" {
		go v.(*rtcSession).close(why)
	}
}
