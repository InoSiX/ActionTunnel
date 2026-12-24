package main

// Cut off: what a device does while the other devices of its cluster refuse it (removed, or
// revoked by a Master Recovery, without having learnt of it), and what the cluster keeps of
// such a device while it goes on knocking.
//
// A cut-off device stops acting for the cluster: it never counts as the holder of a shared
// service (VPN, voice, chat, File Drop, router port mappings, ...). Nothing is erased, and
// one accepted sync puts everything back.

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	// no shared service is held back while a device has accepted this one this recently: one
	// stale device that refuses must not switch services off and on
	holdAfterOK    = 2 * time.Minute
	lastSyncEvery  = 10 * time.Minute // how often the time of the last good sync is written
	knockMax       = 32
	knockShow      = 3 // knocks, over at least strandAfter, before it is listed
	knockKeep      = 30 * 24 * time.Hour
	versionHeader  = "X-AT-Ver"
	knockAlertName = "removed_knocking"
)

// cutOffMark survives a restart, so a device that woke only briefly starts held back.
type cutOffMark struct {
	Since int64  `json:"since"`
	Why   string `json:"why"`
	Clock bool   `json:"clock,omitempty"`
}

func (s *strandState) holding() bool {
	s.Lock()
	defer s.Unlock()
	return !s.since.IsZero() && (s.okAt.IsZero() || time.Since(s.okAt) > holdAfterOK)
}

func (s *strandState) restore(m *cutOffMark) {
	if m == nil {
		return
	}
	s.Lock()
	defer s.Unlock()
	s.since, s.why, s.clock, s.sticky = time.Unix(m.Since, 0), m.Why, m.Clock, true
}

// answers: who refuses this device now, what each said and when.
func (s *strandState) answers() map[string]struct {
	Why string
	At  time.Time
} {
	s.Lock()
	defer s.Unlock()
	out := map[string]struct {
		Why string
		At  time.Time
	}{}
	for id, t := range s.refused {
		out[id] = struct {
			Why string
			At  time.Time
		}{s.whyBy[id], t}
	}
	return out
}

// ownRole filters the holder of a shared service: a cut-off device is never it. Caller holds a.mu.
func (a *App) ownRole(id string) string {
	if id == a.node.NodeID && a.strand.holding() {
		return ""
	}
	return id
}

// noteCutOff keeps node.dat in step with what the last sync answer showed. Caller does not hold a.mu.
func (a *App) noteCutOff(accepted bool) {
	since, why, clock, cut := a.strand.stranded()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.inSite() {
		return
	}
	save := false
	switch m := a.node.CutOff; {
	case cut && (m == nil || m.Why != why || m.Clock != clock):
		if m == nil {
			logf("cut off: the other devices of the cluster refuse this one (%s); shared services are paused", why)
		}
		a.node.CutOff, save = &cutOffMark{Since: since.Unix(), Why: why, Clock: clock}, true
	case accepted && m != nil:
		logf("cut off: a device of the cluster accepts this one again")
		a.node.CutOff, save = nil, true
	}
	if accepted && time.Now().Unix()-a.node.LastSync >= int64(lastSyncEvery/time.Second) {
		a.node.LastSync, save = time.Now().Unix(), true
	}
	if save && a.vault != nil {
		a.saveNode()
	}
}

// strandedJSONLocked: the page a cut-off device shows.
func (a *App) strandedJSONLocked(since time.Time, why string, clock bool) map[string]any {
	ans := a.strand.answers()
	peers := []map[string]any{}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil || rr.ID == a.node.NodeID {
			continue
		}
		p := map[string]any{"id": rr.ID, "name": n.Name, "answer": "none"}
		if x, ok := ans[rr.ID]; ok {
			p["answer"], p["at"] = x.Why, x.At.Unix()
		}
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i]["name"].(string) < peers[j]["name"].(string) })
	return map[string]any{"since": since.Unix(), "why": why, "clock": clock, "rejoin": a.rejoin.view(),
		"lastSync": a.node.LastSync, "peers": peers, "paused": a.strand.holding()}
}

// ---------- the cluster's side: removed devices that still try ----------

type knock struct {
	name, ip, ver string
	first, last   time.Time
	count         int
	revoked       bool
	alerted       bool
}

func (k *knock) listed() bool { return k.count >= knockShow && k.last.Sub(k.first) >= strandAfter }

// noteKnockLocked records a sync attempt by a removed or revoked device. Caller holds a.mu.
func (a *App) noteKnockLocked(from string, r *http.Request) {
	if a.knocks == nil {
		a.knocks = map[string]*knock{}
	}
	now := time.Now()
	k := a.knocks[from]
	if k == nil {
		if len(a.knocks) >= knockMax {
			return
		}
		k = &knock{first: now}
		a.knocks[from] = k
	}
	// a device tries sync2 and then sync: that is one knock
	if now.Sub(k.last) < 5*time.Second {
		return
	}
	k.last, k.count, k.ip, k.revoked = now, k.count+1, clientIP(r), a.nodeRevoked(from)
	if v := r.Header.Get(versionHeader); v != "" && len(v) <= 20 {
		k.ver = v
	}
	if n := a.goneNamesLocked()[from]; n != "" {
		k.name = n
	}
	if k.listed() && !k.alerted && a.relayHolder() == a.node.NodeID {
		k.alerted = true
		name := k.name
		if name == "" {
			name = "A removed device"
		}
		go a.raiseKnock(name, k.revoked, k.ip)
	}
}

func (a *App) raiseKnock(name string, revoked bool, ip string) {
	a.mu.Lock()
	users := []string{}
	for _, r := range a.recList("user") {
		if u := decode[UserRec](r); u != nil && u.Status == "active" && (u.Master || canSome(u, "devices.pair")) {
			users = append(users, r.ID)
		}
	}
	a.mu.Unlock()
	what := "removed from the cluster"
	if revoked {
		what = "revoked by a Master Recovery"
	}
	a.raiseFor(users, knockAlertName, "", name+" is still trying to connect",
		name+" was "+what+" and keeps trying, from "+ip+". It gets nothing. If you still have it, open it and ask to rejoin, or update it first if it shows no warning.", "warning")
}

// knocksJSONLocked: for Admin › Devices.
func (a *App) knocksJSONLocked() []map[string]any {
	out := []map[string]any{}
	for id, k := range a.knocks {
		if time.Since(k.last) > knockKeep || a.recGet("node", id) != nil {
			delete(a.knocks, id)
			continue
		}
		if !k.listed() {
			continue
		}
		out = append(out, map[string]any{"id": id, "name": k.name, "ip": k.ip, "version": k.ver,
			"revoked": k.revoked, "count": k.count, "last": k.last.Unix(), "first": k.first.Unix()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["last"].(int64) > out[j]["last"].(int64) })
	return out
}

// hSetupLogs: the same logs as Admin › Devices, for a device that dropped its old copy and
// has no account to sign in with. This device itself only.
func (a *App) hSetupLogs(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	in := a.inSite()
	a.mu.Unlock()
	if in || !trustedLocal(r) {
		fail(w, 403, "open Action Tunnel on the device itself")
		return
	}
	a.hDiagLogs(w, r, &Ctx{Name: "setup screen"})
}

// hDeviceCheck (GET /api/device/check, no sign-in): a paired phone asks, with its device
// secret, whether it is still paired, so it can say so instead of showing old data.
func (a *App) hDeviceCheck(w http.ResponseWriter, r *http.Request) {
	id, sec, ok := strings.Cut(r.Header.Get("X-AT-Device"), ":")
	if !ok || id == "" || sec == "" || len(id) > 64 || len(sec) > 256 {
		fail(w, 400, "bad request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]any{"paired": false, "why": "unknown", "device": a.node.Name, "site": a.node.SiteName, "cutOff": false}
	if _, _, _, cut := a.strand.stranded(); cut {
		out["cutOff"] = true // what this device says about phones may be out of date
	}
	if !a.inSite() {
		out["why"] = "setup"
		writeJSON(w, 200, out)
		return
	}
	t := a.db.Recs[rkey("device", id)]
	d := decode[DeviceRec](a.recGet("device", id))
	switch {
	case a.recov().revDevs[id] || d != nil && d.Revoked:
		out["why"] = "revoked"
	case t != nil && t.Del:
		out["why"] = "removed"
	case d != nil && d.Expires > 0 && time.Now().Unix() > d.Expires:
		out["why"] = "expired"
	default:
		if _, ok := a.deviceOK(id + ":" + sec); d != nil && ok {
			out["paired"], out["why"] = true, ""
		}
	}
	writeJSON(w, 200, out)
}
