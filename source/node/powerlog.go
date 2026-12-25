package main

// ---------- power history ----------
//
// Each device keeps, in a replicated "powerlog" record of its own, the last times it did
// not do what a power button asked (and why), and the times it woke up without Action
// Tunnel asking. It can be read while the device is asleep.

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type PowerLogEntry struct {
	T       int64         `json:"t"`
	Action  string        `json:"action"` // sleep, hibernate, shutdown, restart, signout, wake
	Result  string        `json:"result"` // blocked, ignored, cancelled, failed, woke
	By      string        `json:"by,omitempty"`
	Msg     string        `json:"msg,omitempty"`
	Holders []SleepHolder `json:"holders,omitempty"`
	Win     string        `json:"win,omitempty"` // what "powercfg /lastwake" said about a wake-up
}

type powerLogRec struct {
	Entries []PowerLogEntry `json:"entries"` // newest first
	// Last: the latest wake from sleep, asked for or not (Wake on LAN page)
	Last *PowerLogEntry `json:"last,omitempty"`
}

const (
	powerLogKeep = 30
	powerLogMax  = 24 << 10
)

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// logPower adds one entry to this device's history. The caller does not hold a.mu.
func (a *App) logPower(e PowerLogEntry) {
	if e.T == 0 {
		e.T = time.Now().Unix()
	}
	e.Msg, e.By, e.Win = cut(e.Msg, 400), cut(e.By, 80), cut(e.Win, 500)
	hs := []SleepHolder{}
	for _, h := range e.Holders {
		if len(hs) < 6 {
			hs = append(hs, SleepHolder{Kind: h.Kind, Name: cut(h.Name, 80), Reason: cut(h.Reason, 120), What: h.What})
		}
	}
	e.Holders = hs
	a.mu.Lock()
	defer a.mu.Unlock()
	id := a.node.NodeID
	if !a.inSite() || a.vault == nil {
		return
	}
	rec := decode[powerLogRec](a.recGet("powerlog", id))
	if rec == nil {
		rec = &powerLogRec{}
	}
	// pressing Sleep again and again is one story
	if len(rec.Entries) > 0 {
		if p := rec.Entries[0]; p.Action == e.Action && p.Result == e.Result && p.Msg == e.Msg && e.T-p.T < 120 {
			return
		}
	}
	rec.Entries = append([]PowerLogEntry{e}, rec.Entries...)
	if len(rec.Entries) > powerLogKeep {
		rec.Entries = rec.Entries[:powerLogKeep]
	}
	for len(rec.Entries) > 1 && jsonLen(rec) > powerLogMax {
		rec.Entries = rec.Entries[:len(rec.Entries)-1]
	}
	if err := a.recPut("powerlog", id, rec, false, "", nil); err != nil {
		logf("power history not saved: %v", err)
	}
}

// setLastWake keeps what ended this device's latest sleep. The caller does not hold a.mu.
func (a *App) setLastWake(e PowerLogEntry) {
	e.Action, e.Msg, e.Win = "wake", cut(e.Msg, 400), cut(e.Win, 500)
	a.mu.Lock()
	defer a.mu.Unlock()
	id := a.node.NodeID
	if !a.inSite() || a.vault == nil {
		return
	}
	rec := decode[powerLogRec](a.recGet("powerlog", id))
	if rec == nil {
		rec = &powerLogRec{Entries: []PowerLogEntry{}}
	}
	rec.Last = &e
	for len(rec.Entries) > 1 && jsonLen(rec) > powerLogMax {
		rec.Entries = rec.Entries[:len(rec.Entries)-1]
	}
	if err := a.recPut("powerlog", id, rec, false, "", nil); err != nil {
		logf("last wake not saved: %v", err)
	}
}

// lastWakeLocked: the latest wake of a device; before it kept one, the latest wake-up
// nobody asked for. Caller holds a.mu.
func (a *App) lastWakeLocked(id string) *PowerLogEntry {
	rec := decode[powerLogRec](a.recGet("powerlog", id))
	if rec == nil {
		return nil
	}
	if rec.Last != nil {
		return rec.Last
	}
	for _, e := range rec.Entries {
		if e.Result == "woke" {
			return &e
		}
	}
	return nil
}

// validPowerLog: a device writes its own history only, and it stays small.
func (a *App) validPowerLog(r, prev *Record) error {
	if r.ID != r.Origin || (a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID) {
		return errors.New("not that device's history")
	}
	if r.Del {
		return nil
	}
	rec := decode[powerLogRec](r)
	if rec == nil || len(r.Data) > powerLogMax+1024 || len(rec.Entries) > powerLogKeep {
		return errors.New("bad power history record")
	}
	return nil
}

// lastWokeLocked: the latest wake-up nobody asked Action Tunnel for, within a week.
// Caller holds a.mu.
func (a *App) lastWokeLocked(id string) *PowerLogEntry {
	rec := decode[powerLogRec](a.recGet("powerlog", id))
	if rec == nil {
		return nil
	}
	for _, e := range rec.Entries {
		if e.Result == "woke" && time.Now().Unix()-e.T < 7*86400 {
			return &e
		}
	}
	return nil
}

func canSeePower(c *Ctx, id string) bool {
	return c.U.can("power.sleep", id) || c.U.can("power.restart", id) || c.U.can("power.wake", id)
}

// hPowerHistory (GET /api/power/history?node=id): answered from the replicated record,
// so it works while that device is asleep.
func (a *App) hPowerHistory(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := r.URL.Query().Get("node")
	if id == "" {
		id = a.node.NodeID
	}
	if !canSeePower(c, id) {
		fail(w, 403, "your account has no power buttons for this device")
		return
	}
	rec := decode[powerLogRec](a.recGet("powerlog", id))
	if rec == nil {
		rec = &powerLogRec{}
	}
	writeJSON(w, 200, map[string]any{"entries": append([]PowerLogEntry{}, rec.Entries...)})
}

// watchShutdown: a shutdown or restart Windows accepted but did not carry out.
func (a *App) watchShutdown(out *PowerOutcome) {
	time.Sleep(shutdownGrace)
	a.power.mu.Lock()
	same := a.power.last == out && out.State == "done"
	if same {
		out.State = "ignored"
		out.Msg = "The request was accepted, but the PC was still running 2 minutes later. A program with unsaved work is the usual reason; “Skip the countdown” also closes programs."
	}
	msg := out.Msg
	a.power.mu.Unlock()
	if !same {
		return
	}
	setStopWhy("")
	a.logPower(PowerLogEntry{Action: out.Action, Result: "ignored", By: out.By, Msg: msg})
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	verb := map[string]string{"shutdown": "shut down", "restart": "restart"}[out.Action]
	a.raise("sleep_ignored", "", name+" did not "+verb, msg, "warning")
}

const shutdownGrace = 2 * time.Minute

func jsonLen(v any) int {
	b, _ := json.Marshal(v)
	return len(b)
}
