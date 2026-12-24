package main

// A controller the Windows app sends as a virtual Xbox 360 controller (views-usb.js padForward)
// does not travel over USB/IP, so nothing here would know it is in use. The app says so while it
// sends, and it is listed as an "export" session like any other: every device list shows it as
// plugged in and can unplug it. When the app stops saying so, the entry goes.

import (
	"net"
	"net/http"
	"time"
)

var usbPadFwdQuiet = 15 * time.Second

// usbPadFwdAdd lists one forwarded controller; it ends when not kept for usbPadFwdQuiet.
func usbPadFwdAdd(s *usbSess) {
	c, other := net.Pipe() // carries nothing; closing the session closes its stream
	other.Close()
	s.ID, s.Role, s.Pad, s.Since, s.st = randHex(6), "export", true, time.Now().Unix(), newUsbStream(c, nil)
	s.seen = time.Now()
	usbSessAdd(s)
	go func(quiet time.Duration) {
		t := time.NewTicker(quiet / 5)
		defer t.Stop()
		for {
			select {
			case <-s.st.done:
				return
			case <-t.C:
				usbSessions.Lock()
				idle := time.Since(s.seen)
				usbSessions.Unlock()
				if idle > quiet {
					usbSessEnd(s.ID)
					return
				}
			}
		}
	}(usbPadFwdQuiet)
}

// usbPadFwdKeep: false once the entry is gone (unplugged from somewhere, or it went quiet).
func usbPadFwdKeep(id string) bool {
	usbSessions.Lock()
	defer usbSessions.Unlock()
	s := usbSessions.m[id]
	if s == nil || !s.Pad {
		return false
	}
	s.seen = time.Now()
	return true
}

// POST /api/usb/padfwd {busid, target}: the controller plugged in here is being sent to target;
// {id}: still is. DELETE /api/usb/share?id= ends it, as for any shared device.
func (a *App) hUsbPadFwd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, BusID, Target string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.ID != "" {
		writeJSON(w, 200, map[string]any{"ok": usbPadFwdKeep(in.ID), "id": in.ID})
		return
	}
	a.mu.Lock()
	ok := in.Target != "" && in.Target != a.node.NodeID && c.U.can("remote.desktop", in.Target)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account may not control that device (remote.desktop)")
		return
	}
	devs, _ := usbEnumerate()
	for _, d := range devs {
		if d.BusID != in.BusID {
			continue
		}
		if p := usbSessBusy(d.BusID); p != "" {
			fail(w, 409, d.Name+" is already in use on "+p)
			return
		}
		s := &usbSess{BusID: d.BusID, Name: d.Name, Category: d.Category, Mode: usbModeLowLag,
			Peer: in.Target, PeerName: a.nodeNameOf(in.Target), By: c.Name}
		usbPadFwdAdd(s)
		writeJSON(w, 200, map[string]any{"ok": true, "id": s.ID})
		return
	}
	fail(w, 404, "that device is no longer plugged in")
}
