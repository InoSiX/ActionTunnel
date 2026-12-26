package main

// ---------- 1.0: voice guest links through a zero-account tunnel ----------
//
// Off by default (Settings › Cluster › Local Network › Voice chat). When on, a new guest link
// (its voice and its text chat) points at a Cloudflare Quick Tunnel (or localhost.run) instead of
// the cluster's internet name, so it works without any router port forward. The tunnel runs on
// the voice server's device only while a guest link is in force, and reaches a loopback-only
// server that offers nothing but the guest page, its files and its voice connection.
//
// A quick tunnel's address is new each time it starts: links made before the voice server's
// device restarted stop working, and new links are needed (the Invite dialog says so).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var voiceTun = struct {
	sync.Mutex
	st   *dropTunnelState
	srv  *http.Server
	port int
	host string // the tunnel's public host name, once known
}{}

// voiceTunnelProvider: the tunnel chosen in the settings ("" off).
func (a *App) voiceTunnelProvider() string {
	a.mu.Lock()
	p := a.settings().VoiceTunnel
	a.mu.Unlock()
	if p == "" {
		return ""
	}
	p = normalizeDropTunnelProvider(p)
	if p == dropTunnelNone {
		return ""
	}
	return p
}

// guestTunnelChoice: the tunnel for a new voice, Watch Together or chat guest link: what the
// Invite dialog asked for, or the cluster setting when the request says nothing ("" none).
func (a *App) guestTunnelChoice(asked *bool, provider string) string {
	if asked == nil {
		return a.voiceTunnelProvider()
	}
	if !*asked {
		return ""
	}
	if p := normalizeDropTunnelProvider(provider); p != "" && p != dropTunnelNone {
		return p
	}
	return dropTunnelCloudflare
}

// voiceGuestHandler: all a guest reaches through the tunnel.
func (a *App) voiceGuestHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /assets/{name}", hAsset)
	m.HandleFunc("GET /voice", a.hGuestPage)
	m.HandleFunc("GET /guest", a.hGuestPage)
	m.HandleFunc("GET /guest/applet/ActionTunnelApplet.exe", a.hGuestApplet)
	m.HandleFunc("GET /api/guest/voice", a.hGuestVoice)
	m.HandleFunc("GET /api/guest/voice/meta", a.hGuestVoiceMeta)
	m.HandleFunc("POST /api/guest/voice/claim", a.hGuestVoiceClaim)
	m.HandleFunc("POST /api/guest/voice/login", a.hGuestVoiceLogin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; font-src 'self' data:")
		voiceTunFixRequest(r)
		m.ServeHTTP(w, r)
	})
}

// voiceTunFixRequest: the guest's own address (for the wrong-link limit) and the public host
// name (for the voice connection's same-page check), as the tunnel passed them on.
func voiceTunFixRequest(r *http.Request) {
	ip := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))
	if ip == "" {
		ip = strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
	}
	if net.ParseIP(ip) != nil {
		r.RemoteAddr = net.JoinHostPort(ip, "0")
	}
	voiceTun.Lock()
	host := voiceTun.host
	voiceTun.Unlock()
	if o := r.Header.Get("Origin"); o != "" && host != "" {
		if u, err := url.Parse(o); err == nil && strings.EqualFold(u.Host, host) {
			r.Host = u.Host
		}
	}
}

func (a *App) voiceTunLoopback() (int, error) {
	voiceTun.Lock()
	defer voiceTun.Unlock()
	if voiceTun.srv != nil {
		return voiceTun.port, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	srv := &http.Server{Handler: a.voiceGuestHandler(), ReadHeaderTimeout: 15 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	voiceTun.srv, voiceTun.port = srv, ln.Addr().(*net.TCPAddr).Port
	go srv.Serve(ln)
	return voiceTun.port, nil
}

// ensureVoiceTunnel starts the tunnel (or reuses it) and returns its public address.
func (a *App) ensureVoiceTunnel(provider string) (string, error) {
	voiceTun.Lock()
	st := voiceTun.st
	voiceTun.Unlock()
	if st != nil {
		st.mu.Lock()
		run, u, p := st.running, st.url, st.provider
		st.mu.Unlock()
		if run && p == provider {
			if u != "" {
				return u, nil
			}
			select {
			case <-st.ready:
			case <-time.After(25 * time.Second):
			}
			st.mu.Lock()
			u, e := st.url, st.err
			st.mu.Unlock()
			if u != "" {
				return u, nil
			}
			if e == "" {
				e = "the tunnel gave no address in time"
			}
			return "", errors.New(e)
		}
		a.stopVoiceTunnel()
	}
	a.fetchTunnelTool(provider)
	port, err := a.voiceTunLoopback()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	st = &dropTunnelState{provider: provider, running: true, startedAt: time.Now().Unix(), cancel: cancel, ready: make(chan struct{})}
	voiceTun.Lock()
	voiceTun.st = st
	voiceTun.Unlock()
	logf("voice: starting a %s tunnel for guest links", dropTunnelDisplayName(provider))
	go a.runDropTunnel(ctx, st, provider, port)
	select {
	case <-st.ready:
	case <-time.After(25 * time.Second):
	}
	st.mu.Lock()
	u, e := st.url, st.err
	st.mu.Unlock()
	if u == "" {
		a.stopVoiceTunnel()
		if e == "" {
			e = fmt.Sprintf("the %s tunnel gave no address in time", dropTunnelDisplayName(provider))
		}
		return "", errors.New(e)
	}
	if pu, err := url.Parse(u); err == nil {
		voiceTun.Lock()
		voiceTun.host = pu.Host
		voiceTun.Unlock()
	}
	logf("voice: guest link tunnel at %s", u)
	return u, nil
}

func (a *App) stopVoiceTunnel() {
	voiceTun.Lock()
	st, srv := voiceTun.st, voiceTun.srv
	voiceTun.st, voiceTun.srv, voiceTun.port, voiceTun.host = nil, nil, 0, ""
	voiceTun.Unlock()
	if st != nil {
		st.mu.Lock()
		c := st.cancel
		st.running = false
		st.mu.Unlock()
		if c != nil {
			c()
		}
		st.markReady()
		logf("voice: guest link tunnel closed")
	}
	if srv != nil {
		srv.Close()
	}
}

// voiceTunnelURL: the running tunnel's address ("" when none).
func voiceTunnelURL() string {
	voiceTun.Lock()
	st := voiceTun.st
	voiceTun.Unlock()
	if st == nil {
		return ""
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.running {
		return ""
	}
	return st.url
}

// voiceTunnelNeeded: this device runs the voice server, and a guest link made through the
// tunnel is still in force. The setting only picks what new links start with: a link whose
// tunnel was chosen in the Invite dialog keeps it while the setting is off.
func (a *App) voiceTunnelNeeded() bool {
	a.mu.Lock()
	self := a.roleHolder("voice") == a.node.NodeID
	off := a.settings().MumbleOff
	a.mu.Unlock()
	if !self || off {
		return false
	}
	now := time.Now().Unix()
	guestMu.Lock()
	defer guestMu.Unlock()
	for _, g := range a.guestsLocked() {
		if g.Tunnel && (g.Unlimited || g.Exp > now) {
			return true
		}
	}
	return false
}

// voiceTunnelLoop closes the tunnel once no link needs it (or voice was switched off, or the voice
// server moved to another device). It never opens one: a link opens it when it is made.
func (a *App) voiceTunnelLoop() {
	for {
		time.Sleep(time.Minute)
		voiceTun.Lock()
		running := voiceTun.st != nil
		voiceTun.Unlock()
		if running && !a.voiceTunnelNeeded() {
			a.stopVoiceTunnel()
		}
	}
}
