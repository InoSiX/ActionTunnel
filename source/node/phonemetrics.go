package main

// ---------- what the phone app reports about the phone (0.6.5) ----------
//
// The Android app sends a small report about the phone once a minute while it is
// open: battery, storage, memory, network, the VPN and how it reaches the site. The
// device that receives it shares it with the other online devices, so every app
// shows it wherever it is connected. Reports live in memory only.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

var phoneMetrics sync.Map // device ID -> phoneReport

type phoneReport struct {
	At   int64          `json:"at"`
	Data map[string]any `json:"data"`
}

func (a *App) hPhoneMetrics(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.Dev == "" {
		fail(w, 400, "only the phone app reports phone metrics")
		return
	}
	var in map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&in) != nil {
		fail(w, 400, "bad report")
		return
	}
	rep := phoneReport{At: time.Now().Unix(), Data: in}
	phoneNow.Delete(c.Dev)
	phoneMetrics.Store(c.Dev, rep)
	b, _ := json.Marshal(map[string]any{"dev": c.Dev, "report": rep})
	go func() {
		for _, id := range a.onlinePeers() {
			if resp, err := a.peerDo(id, "POST", "/api/peer/phonemetrics", bytes.NewReader(b), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}
	}()
	okJSON(w)
}

func (a *App) hPeerPhoneMetrics(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dev    string      `json:"dev"`
		Report phoneReport `json:"report"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || in.Dev == "" {
		fail(w, 400, "bad report")
		return
	}
	a.mu.Lock()
	known := a.recGet("device", in.Dev) != nil
	a.mu.Unlock()
	if !known {
		fail(w, 404, "unknown phone")
		return
	}
	if old, ok := phoneMetrics.Load(in.Dev); !ok || old.(phoneReport).At <= in.Report.At {
		phoneMetrics.Store(in.Dev, in.Report)
		if loadI64(&phoneNow, in.Dev) <= in.Report.At {
			phoneNow.Delete(in.Dev)
		}
	}
	okJSON(w)
}

// ---------- reports only while someone looks (0.6.9) ----------
//
// A phone no longer reports every minute. It reports when somebody looks at it on Monitor:
// the page says so once a minute (POST /api/phone/watch), and the phone is asked for a
// report at most every 10 minutes while that lasts, or at once with "Update now". The
// phone learns it through the site's push channel (a held connection it already has for
// alerts), or, while its app is open, from GET /api/phone/want once a minute. Nobody
// looking: no reports, no battery spent.

const phoneEvery = 600 // seconds between reports while someone looks

var (
	phoneWatch  sync.Map // device ID -> unix time of the last "someone looks"
	phoneNow    sync.Map // device ID -> unix time "Update now" was pressed
	phonePushed sync.Map // device ID -> unix time the phone was last asked by push
)

func loadI64(m *sync.Map, k string) int64 {
	if v, ok := m.Load(k); ok {
		return v.(int64)
	}
	return 0
}

func phoneReportAt(dev string) int64 {
	if v, ok := phoneMetrics.Load(dev); ok {
		return v.(phoneReport).At
	}
	return 0
}

// phoneVisible: the phone's numbers are shown to the master, its owner and pairing admins.
func (a *App) phoneVisible(c *Ctx, dev string) (*DeviceRec, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := decode[DeviceRec](a.recGet("device", dev))
	if d == nil || d.Revoked {
		return nil, false
	}
	return d, c.U.Master || d.Owner == c.Name || c.U.can("devices.pair", a.node.NodeID)
}

// POST /api/phone/watch {dev, now}: somebody looks at this phone (now: "Update now").
func (a *App) hPhoneWatch(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Dev string `json:"dev"`
		Now bool   `json:"now"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.phoneVisible(c, in.Dev)
	if !ok {
		fail(w, 404, "no such phone")
		return
	}
	t := time.Now().Unix()
	phoneWatch.Store(in.Dev, t)
	if in.Now {
		phoneNow.Store(in.Dev, t)
	}
	b, _ := json.Marshal(map[string]any{"dev": in.Dev, "now": in.Now, "t": t})
	go func() {
		for _, id := range a.onlinePeers() {
			if resp, err := a.peerDo(id, "POST", "/api/peer/phonewatch", bytes.NewReader(b), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}
	}()
	// ask the phone through the push channel: at once for "Update now", else when the last
	// report is 10 minutes old (and it was not asked in the last 10 minutes)
	at := phoneReportAt(in.Dev)
	if in.Now || (t-at >= phoneEvery && t-loadI64(&phonePushed, in.Dev) >= phoneEvery) {
		phonePushed.Store(in.Dev, t)
		go a.deliverPushKind([]string{d.Owner}, "metrics")
	}
	writeJSON(w, 200, a.phoneState(in.Dev))
}

func (a *App) hPeerPhoneWatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dev string `json:"dev"`
		Now bool   `json:"now"`
		T   int64  `json:"t"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil || in.Dev == "" {
		fail(w, 400, "bad request")
		return
	}
	if loadI64(&phoneWatch, in.Dev) < in.T {
		phoneWatch.Store(in.Dev, in.T)
	}
	if in.Now && loadI64(&phoneNow, in.Dev) < in.T {
		phoneNow.Store(in.Dev, in.T)
	}
	okJSON(w)
}

// phoneState: when the phone last reported and when the next report is due.
func (a *App) phoneState(dev string) map[string]any {
	at, now, watch := phoneReportAt(dev), loadI64(&phoneNow, dev), loadI64(&phoneWatch, dev)
	next := at + phoneEvery
	if at == 0 {
		next = 0
	}
	out := map[string]any{"at": at, "next": next, "every": phoneEvery, "waiting": now > at, "watched": watch}
	if v, ok := phoneMetrics.Load(dev); ok {
		out["metrics"] = v.(phoneReport).Data
	}
	return out
}

// GET /api/phone/report?dev=: the last report and the timer, for Monitor.
func (a *App) hPhoneReport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	dev := r.URL.Query().Get("dev")
	if _, ok := a.phoneVisible(c, dev); !ok {
		fail(w, 404, "no such phone")
		return
	}
	writeJSON(w, 200, a.phoneState(dev))
}

// GET /api/phone/want: the phone asks whether a report is wanted now.
func (a *App) hPhoneWant(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.Dev == "" {
		fail(w, 400, "only the phone app asks this")
		return
	}
	// wait=1 (0.7.0): the app, while open, waits here up to 15 s for a screen request, so the
	// question shows on the phone at once instead of up to a minute later
	if r.URL.Query().Get("wait") == "1" {
		end := time.Now().Add(15 * time.Second)
		for time.Now().Before(end) && pendingScreen(c.Dev) == nil && !phoneFsPending(c.Dev) {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			if loadI64(&phoneNow, c.Dev) > phoneReportAt(c.Dev) { // "Update now" on Monitor
				break
			}
		}
	}
	t := time.Now().Unix()
	at, now, watch := phoneReportAt(c.Dev), loadI64(&phoneNow, c.Dev), loadI64(&phoneWatch, c.Dev)
	send := now > at || (t-watch < 2*phoneEvery && t-at >= phoneEvery-15)
	out := map[string]any{"send": send, "every": phoneEvery}
	if q := pendingScreen(c.Dev); q != nil { // someone asks for the screen (0.6.9)
		out["screen"] = q
	}
	if fs := phoneFsTake(c.Dev); len(fs) > 0 { // someone browses the phone's files (0.7.4)
		out["fs"] = fs
	}
	writeJSON(w, 200, out)
}
