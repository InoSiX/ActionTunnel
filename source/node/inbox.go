package main

// ---------- sending files to a phone ----------
//
// A phone cannot be reached by the other devices (it has no address of its own on
// the internet, and Android stops apps in the background), so a transfer to a phone
// is a delivery note: the files stay where they are, and the phone app downloads
// them the next time it is open, into Downloads/Action Tunnel. The note is a site
// record, so the phone finds it on whichever device it connects to.

import (
	"net/http"
	"strings"
	"time"
)

type InboxRec struct {
	Device  string   `json:"device"` // the phone's device ID
	Owner   string   `json:"owner"`  // the account signed in on the phone
	By      string   `json:"by"`
	Items   []string `json:"items"` // locations of files or folders
	Created int64    `json:"created"`
}

// phonesFor lists the phones a user may send files to: their own, or every phone for
// the master. Caller holds a.mu.
func (a *App) phonesFor(c *Ctx) []map[string]any {
	out := []map[string]any{}
	stale := a.staleDevicesLocked()
	for _, rr := range a.recList("device") {
		d := decode[DeviceRec](rr)
		if d == nil || d.Revoked || d.Kind != "android" || (d.Owner != c.Name && !c.U.Master) || stale[rr.ID] != "" {
			continue
		}
		out = append(out, map[string]any{"id": rr.ID, "name": d.Name, "owner": d.Owner})
	}
	return out
}

func (a *App) hInboxAdd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Device string
		Items  []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 500 {
		fail(w, 400, "choose files to send")
		return
	}
	for _, x := range in.Items {
		l, err := parseLoc(x)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if err := a.fsAuth(c, l, false); err != nil {
			fail(w, 403, err.Error())
			return
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	d := decode[DeviceRec](a.recGet("device", in.Device))
	if d == nil || d.Revoked || d.Kind != "android" {
		fail(w, 404, "phone not found")
		return
	}
	if d.Owner != c.Name && !c.U.Master {
		fail(w, 403, "you can send files only to your own phones")
		return
	}
	id := "ib-" + randHex(6)
	if err := a.sput(c, "inbox", id, InboxRec{Device: in.Device, Owner: d.Owner, By: c.Name, Items: in.Items, Created: time.Now().Unix()}, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "phone": d.Name})
}

// hInbox: files waiting for this phone (or, from a browser, for all of the user's phones).
func (a *App) hInbox(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	dev := strings.TrimSpace(r.URL.Query().Get("device"))
	out := []map[string]any{}
	for _, rr := range a.recList("inbox") {
		x := decode[InboxRec](rr)
		if x == nil || len(x.Items) == 0 || (x.Owner != c.Name && !c.U.Master) || (dev != "" && x.Device != dev) {
			continue
		}
		out = append(out, map[string]any{"id": rr.ID, "device": x.Device, "by": x.By, "items": x.Items, "created": x.Created})
	}
	writeJSON(w, 200, map[string]any{"items": out, "phones": a.phonesFor(c)})
}

func (a *App) hInboxDone(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	x := decode[InboxRec](a.recGet("inbox", in.ID))
	a.mu.Unlock()
	if x == nil {
		okJSON(w)
		return
	}
	if x.Owner != c.Name && x.By != c.Name && !c.U.Master {
		fail(w, 403, "not yours")
		return
	}
	a.delSigned(w, c, "inbox", in.ID)
}
