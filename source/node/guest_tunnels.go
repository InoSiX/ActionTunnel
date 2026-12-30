package main

// ---------- Zero-account tunnels shared by Watch Together, Chat and Voice ----------
//
// Reuses dropTunnelState / runDropTunnel from drop_tunnel.go so Watch Together and Chat guest
// links can each optionally expose a temporary loopback server through a Cloudflare Quick Tunnel
// or localhost.run (off by default!). Also aggregates active tunnel status across all four
// services (File Drop, Voice, Watch Together, Chat) for the navigation toolbar indicator.

import (
	"context"
	"encoding/json"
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

type guestTunnelSlot struct {
	sync.Mutex
	service string
	st      *dropTunnelState
	srv     *http.Server
	port    int
	host    string
}

var guestTunnels = map[string]*guestTunnelSlot{
	"watch": {service: "watch"},
	"chat":  {service: "chat"},
	"usb":   {service: "usb"},  // after 1.0.2: USB over IP guest links
	"play":  {service: "play"}, // after 1.0.2: Play Together
	"desk":  {service: "desk"}, // remote desktop links (guestdesk.go)
}

func (a *App) guestTunnelHandler(service string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /assets/{name}", hAsset)
	switch service {
	case "watch":
		m.HandleFunc("GET /guest/watch", a.hWatchGuestPage)
		m.HandleFunc("GET /guest", a.hGuestPage)
		m.HandleFunc("GET /voice", a.hGuestPage)
		m.HandleFunc("GET /guest/applet/ActionTunnelApplet.exe", a.hGuestApplet)
		m.HandleFunc("GET /api/guest/watch/{op}", a.hGuestWatch)
		m.HandleFunc("POST /api/guest/watch/{op}", a.hGuestWatch)
		m.HandleFunc("GET /api/guest/voice", a.hGuestVoice)
		m.HandleFunc("GET /api/guest/voice/meta", a.hGuestVoiceMeta)
		m.HandleFunc("POST /api/guest/voice/claim", a.hGuestVoiceClaim)
		m.HandleFunc("POST /api/guest/voice/login", a.hGuestVoiceLogin)
	case "usb":
		m.HandleFunc("GET /guest/usb", a.hUsbGuestPage)
		m.HandleFunc("GET /api/guest/usb/{op}", a.hGuestUsb)
		m.HandleFunc("POST /api/guest/usb/{op}", a.hGuestUsb)
	case "desk":
		m.HandleFunc("GET /guest/desk", a.hDeskGuestPage)
		m.HandleFunc("POST /api/guest/desk/{op}", a.hGuestDesk)
	case "play":
		m.HandleFunc("GET /guest/play", a.hPlayGuestPage)
		m.HandleFunc("GET /guest/play/ActionTunnelPlay.exe", a.hGuestApplet)
		m.HandleFunc("GET /guest/applet/ActionTunnelApplet.exe", a.hGuestApplet)
		m.HandleFunc("POST /api/guest/play/{op}", a.hGuestPlay)
		m.HandleFunc("GET /guest", a.hGuestPage) // the game's voice, in a frame
		m.HandleFunc("GET /api/guest/voice", a.hGuestVoice)
	case "chat":
		m.HandleFunc("GET /guest/chat", a.hChatGuestPage)
		m.HandleFunc("GET /chat", a.hChatGuestPage)
		m.HandleFunc("GET /api/guest/chat/{op}", a.hGuestChat)
		m.HandleFunc("POST /api/guest/chat/{op}", a.hGuestChat)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; font-src 'self' data:")
		ip := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))
		if ip == "" {
			ip = strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
		}
		if net.ParseIP(ip) != nil {
			r.RemoteAddr = net.JoinHostPort(ip, "0")
		}
		slot := guestTunnels[service]
		if slot != nil {
			slot.Lock()
			host := slot.host
			slot.Unlock()
			if o := r.Header.Get("Origin"); o != "" && host != "" {
				if u, err := url.Parse(o); err == nil && strings.EqualFold(u.Host, host) {
					r.Host = u.Host
				}
			}
		}
		m.ServeHTTP(w, r)
	})
}

func (a *App) ensureGuestTunnel(service, provider string) (string, error) {
	if service == "voice" {
		return a.ensureVoiceTunnel(provider)
	}
	slot := guestTunnels[service]
	if slot == nil {
		return "", fmt.Errorf("unknown tunnel service %q", service)
	}
	provider = normalizeDropTunnelProvider(provider)
	if provider == dropTunnelNone || provider == "" {
		provider = dropTunnelCloudflare
	}
	slot.Lock()
	st := slot.st
	slot.Unlock()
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
		a.stopGuestTunnel(service)
	}
	a.fetchTunnelTool(provider)
	slot.Lock()
	srv := slot.srv
	port := slot.port
	slot.Unlock()
	if srv == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		srv = &http.Server{Handler: a.guestTunnelHandler(service), ReadHeaderTimeout: 15 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
		port = ln.Addr().(*net.TCPAddr).Port
		slot.Lock()
		slot.srv, slot.port = srv, port
		slot.Unlock()
		go srv.Serve(ln)
	}
	ctx, cancel := context.WithCancel(context.Background())
	st = &dropTunnelState{provider: provider, running: true, startedAt: time.Now().Unix(), cancel: cancel, ready: make(chan struct{})}
	slot.Lock()
	slot.st = st
	slot.Unlock()
	logf("%s: starting a %s tunnel for guest links", service, dropTunnelDisplayName(provider))
	go a.runDropTunnel(ctx, st, provider, port)
	select {
	case <-st.ready:
	case <-time.After(25 * time.Second):
	}
	st.mu.Lock()
	u, e := st.url, st.err
	st.mu.Unlock()
	if u == "" {
		a.stopGuestTunnel(service)
		if e == "" {
			e = fmt.Sprintf("the %s tunnel gave no address in time", dropTunnelDisplayName(provider))
		}
		return "", errors.New(e)
	}
	if pu, err := url.Parse(u); err == nil {
		slot.Lock()
		slot.host = pu.Host
		slot.Unlock()
	}
	logf("%s: guest link tunnel at %s", service, u)
	return u, nil
}

// fetchTunnelTool downloads cloudflared before the 25 s wait for the tunnel's address starts:
// on a slow line the first download used it up, and stopping the tunnel cancelled it. A failed
// download is reported by the tunnel's own start.
func (a *App) fetchTunnelTool(provider string) {
	if provider == dropTunnelCloudflare {
		if _, err := a.installDropTool("cloudflared"); err != nil {
			logf("tunnel: cloudflared: %v", err)
		}
	}
}

func (a *App) stopGuestTunnel(service string) {
	if service == "voice" {
		a.stopVoiceTunnel()
		return
	}
	slot := guestTunnels[service]
	if slot == nil {
		return
	}
	slot.Lock()
	st, srv := slot.st, slot.srv
	slot.st, slot.srv, slot.port, slot.host = nil, nil, 0, ""
	slot.Unlock()
	if st != nil {
		st.mu.Lock()
		c := st.cancel
		st.running = false
		st.mu.Unlock()
		if c != nil {
			c()
		}
		st.markReady()
		logf("%s: guest link tunnel closed", service)
	}
	if srv != nil {
		srv.Close()
	}
}

func (a *App) guestTunnelNeeded(service string) bool {
	now := time.Now().Unix()
	switch service {
	case "watch":
		watchHub.Lock()
		defer watchHub.Unlock()
		for _, rm := range watchHub.rooms {
			for _, l := range rm.links {
				if l.Tunnel && l.Exp > now {
					return true
				}
			}
		}
		return false
	case "chat":
		chatGuestMu.Lock()
		defer chatGuestMu.Unlock()
		for _, l := range a.chatGuestLinksLocked() {
			if l.Tunnel && (l.Unlimited || l.Exp > now) {
				return true
			}
		}
		return false
	case "usb":
		usbGuests.Lock()
		defer usbGuests.Unlock()
		for _, l := range usbGuests.links {
			if l.Tunnel && l.Exp > now {
				return true
			}
		}
		return false
	case "play":
		return playTunnelNeeded()
	case "desk":
		return deskTunnelNeeded()
	}
	return false
}

func (a *App) guestTunnelLoop() {
	for {
		time.Sleep(time.Minute)
		for svc, slot := range guestTunnels {
			slot.Lock()
			running := slot.st != nil
			slot.Unlock()
			if running && !a.guestTunnelNeeded(svc) {
				a.stopGuestTunnel(svc)
			}
		}
	}
}

// localActiveTunnels returns active zero-account tunnels running on THIS device.
func (a *App) localActiveTunnels() []map[string]any {
	out := []map[string]any{}
	// 1. File Drop tunnels
	dropTunnelMu.Lock()
	for p, st := range dropTunnels {
		st.mu.Lock()
		if st.running && st.url != "" {
			out = append(out, map[string]any{
				"service": "drop", "serviceName": "File Drop",
				"provider": p, "providerName": dropTunnelDisplayName(p),
				"url": st.url, "startedAt": st.startedAt, "node": a.node.NodeID, "nodeName": a.node.Name,
			})
		}
		st.mu.Unlock()
	}
	dropTunnelMu.Unlock()
	// 2. Voice tunnel
	voiceTun.Lock()
	vst := voiceTun.st
	voiceTun.Unlock()
	if vst != nil {
		vst.mu.Lock()
		if vst.running && vst.url != "" {
			out = append(out, map[string]any{
				"service": "voice", "serviceName": "Voice",
				"provider": vst.provider, "providerName": dropTunnelDisplayName(vst.provider),
				"url": vst.url, "startedAt": vst.startedAt, "node": a.node.NodeID, "nodeName": a.node.Name,
			})
		}
		vst.mu.Unlock()
	}
	// 3. Watch Together & Chat tunnels
	names := map[string]string{"watch": "Watch Together", "chat": "Chat", "play": "Play Together", "usb": "USB over IP", "desk": "Remote desktop link"}
	for svc, slot := range guestTunnels {
		slot.Lock()
		st := slot.st
		slot.Unlock()
		if st != nil {
			st.mu.Lock()
			if st.running && st.url != "" {
				out = append(out, map[string]any{
					"service": svc, "serviceName": names[svc],
					"provider": st.provider, "providerName": dropTunnelDisplayName(st.provider),
					"url": st.url, "startedAt": st.startedAt, "node": a.node.NodeID, "nodeName": a.node.Name,
				})
			}
			st.mu.Unlock()
		}
	}
	return out
}

// allTunnelsStatus aggregates active tunnels across the cluster (this node + role holders).
func (a *App) allTunnelsStatus() []map[string]any {
	out := a.localActiveTunnels()
	seen := map[string]bool{a.node.NodeID: true}
	a.mu.Lock()
	holders := []string{a.relayHolder(), a.roleHolder("voice"), a.roleHolder("chat")}
	a.mu.Unlock()
	for _, h := range holders {
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		resp, err := a.peerDo(h, "GET", "/api/peer/tunnels", nil, "", 3*time.Second)
		if err != nil {
			continue
		}
		var j struct {
			Tunnels []map[string]any `json:"tunnels"`
		}
		json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&j)
		resp.Body.Close()
		out = append(out, j.Tunnels...)
	}
	return out
}

// GET /api/peer/tunnels: active tunnels on this node.
func (a *App) hPeerTunnels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"tunnels": a.localActiveTunnels()})
}

// GET /api/tunnels/status: active zero-account tunnels across all services.
func (a *App) hTunnelsStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"tunnels": a.allTunnelsStatus()})
}

// POST /api/tunnels/stop {service, provider, node}: stops an active zero-account tunnel.
func (a *App) hTunnelsStop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.Master && !c.U.can("users.manage", "*") && !c.U.can("devices.config", "*") && !c.U.can("files.transfer", "*") {
		fail(w, 403, "not permitted to stop tunnels")
		return
	}
	var in struct{ Service, Provider, Node string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Node != "" && in.Node != a.node.NodeID {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return
		}
		a.proxy(w, r, c, in.Node)
		return
	}
	switch in.Service {
	case "drop":
		if in.Provider != "" {
			a.stopDropTunnel(in.Provider)
		} else {
			a.stopAllDropTunnels()
		}
	case "voice", "watch", "chat", "play", "usb", "desk":
		a.stopGuestTunnel(in.Service)
	default:
		fail(w, 400, "unknown service")
		return
	}
	a.auditLog(c, "tunnel.stop", in.Service+":"+in.Provider, true)
	okJSON(w)
}
