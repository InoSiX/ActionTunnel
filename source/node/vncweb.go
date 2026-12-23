package main

// after 1.0.5: the VNC screen inside the web page (noVNC, web/views-vnc.js). The browser
// speaks RFB over a WebSocket to the device that served the page, which carries it to the
// chosen device the same way a VNC viewer's connection goes (tunnel.go).

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	"golang.org/x/net/websocket"
)

// hVNCWeb: GET /api/vnc/ws?to=<node>&mode=<smooth|eco>
func (a *App) hVNCWeb(w http.ResponseWriter, r *http.Request, c *Ctx) {
	target, mode := r.URL.Query().Get("to"), r.URL.Query().Get("mode")
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", target))
	ok := n != nil && c.U.can("remote.desktop", target)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account does not have permission for this (remote.desktop)")
		return
	}
	var up io.ReadWriteCloser
	var err error
	if target == a.node.NodeID {
		up, err = a.vncOwnScreen(c, mode)
	} else {
		up, err = a.openTunnel(c, target, 5900, mode)
	}
	if err != nil {
		fail(w, 502, err.Error()) // the page asks again without the upgrade to read this
		return
	}
	defer up.Close()
	if r.Header.Get("Upgrade") == "" { // only asking whether it can be reached
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	websocket.Server{Handshake: func(cfg *websocket.Config, req *http.Request) error {
		// only this page, never another website the person has open
		o, err := url.Parse(req.Header.Get("Origin"))
		if err != nil || o.Host != req.Host {
			return errors.New("origin not allowed")
		}
		cfg.Protocol = nil
		return nil
	}, Handler: func(ws *websocket.Conn) {
		ws.PayloadType = websocket.BinaryFrame
		ws.MaxPayloadBytes = 1 << 20
		t := track(ws) // a Lockdown closes it
		defer tunnels.Delete(t)
		done := make(chan struct{}, 2)
		go func() { io.Copy(up, t); done <- struct{}{} }()
		go func() { io.Copy(t, up); done <- struct{}{} }()
		<-done
		ws.Close()
		up.Close()
	}}.ServeHTTP(w, r)
}

// vncOwnScreen: the screen of the device that served the page.
func (a *App) vncOwnScreen(c *Ctx, mode string) (io.ReadWriteCloser, error) {
	if !vncBuiltinUsable() {
		d, err := dialDesktopPort(5900)
		if err != nil {
			return nil, errors.New("VNC is not accepting connections on " + a.node.Name + ". Turn it on from Tools › Remote desktop.")
		}
		return d, nil
	}
	if mode != "eco" && mode != "smooth" {
		mode = vncConf().Mode
	}
	in, err := vncSharedInput()
	if err != nil {
		logf("VNC: %v (view only)", err)
		in = nil
	}
	near, far := net.Pipe()
	go a.auditLog(c, "remote.desktop", "Action Tunnel VNC ("+mode+") in the browser from "+c.IP, true)
	go func() {
		cl := newVNCClient(bufConn{far, bufio.NewReader(far)}, vncEngine(), in, mode, "Action Tunnel · "+vncHostName(), true)
		if err := cl.serve(""); err != nil {
			logf("VNC: browser viewer from %s: %v", c.IP, err)
		}
		far.Close()
	}()
	return near, nil
}
