package main

import (
	"fmt"
	"strings"
	"time"
)

// ---------- 0.8.7: why the chosen Cluster Master does not hold the role ----------
//
// Each device works out the Cluster Master by itself (relayHolder). When the device the
// master chose first (Settings › Connection › The whole cluster) is not the one holding the
// role, the log says why, from this device's point of view: it is behind on a recovery, it
// counts as a laptop, it is offline, a call to it failed (and which call), or it is back but
// still inside the minute before it takes over. The line is written when the reason changes
// and repeated every ten minutes while it lasts.

// holdBack is the state behind the log lines; it lives with the other holder fields.
type holdBack struct {
	key     string               // the reason without numbers, to notice a change
	logged  time.Time            // when the reason was last written
	failWhy map[string]string    // node ID -> the last call that failed, and its error
	resets  map[string]int       // node ID -> times its online minute started over
	resetAt map[string]time.Time // node ID -> when it last started over
	// 0.8.7: shown in the apps (site JSON "holdBack") and raised as an alert
	pair    string    // primary|holder of the current hold-back
	since   time.Time // when the primary stopped holding the relay
	kind    string    // the reason's key
	text    string    // the reason, as logged
	alerted string    // the key last raised as an alert
}

// noteFail records which call to a device failed, for the reason line. Caller does not hold a.mu.
func (a *App) noteFail(id, method, path string, err error) {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	a.mu.Lock()
	if a.hb.failWhy == nil {
		a.hb.failWhy = map[string]string{}
	}
	a.hb.failWhy[id] = method + " " + path + ": " + err.Error()
	a.mu.Unlock()
}

// noteUpReset counts a device dropping out of "online" while it was waiting to take the
// relay back, so a device that never gets its minute shows up in the log. Caller holds a.mu.
func (a *App) noteUpReset(id string) {
	if a.hb.resets == nil {
		a.hb.resets, a.hb.resetAt = map[string]int{}, map[string]time.Time{}
	}
	a.hb.resets[id]++
	a.hb.resetAt[id] = time.Now()
}

// chosenPrimaryLocked: the first device in the order the master chose that still exists.
// Caller holds a.mu.
func (a *App) chosenPrimaryLocked() string {
	for _, id := range a.settings().RelayOrder {
		if a.recGet("node", id) != nil {
			return id
		}
	}
	return ""
}

// holdBackReasonLocked: why p, the chosen primary, does not hold the relay while h does.
// The key leaves out counters and times, so the line is not repeated for them. Caller holds a.mu.
func (a *App) holdBackReasonLocked(p, h string) (key, text string) {
	name := func(id string) string {
		if n := decode[NodeRec](a.recGet("node", id)); n != nil && n.Name != "" {
			return n.Name
		}
		return id
	}
	pn, hn := name(p), name(h)
	n := decode[NodeRec](a.recGet("node", p))
	ago := func(t time.Time) string { return time.Since(t).Round(time.Second).String() }
	switch {
	case n == nil:
		return "removed", pn + " is not in the cluster any more"
	case p != a.node.NodeID && n.Epoch < a.node.Epoch:
		return "epoch", fmt.Sprintf("%s has not applied Master Recovery %d (it reports %d), so it goes after every other device until it does", pn, a.node.Epoch, n.Epoch)
	case !a.settings().LaptopMaster && a.laptopNode(p):
		how := "detected from its firmware; set its device type in Settings › Connection if that is wrong"
		if p == a.node.NodeID && a.node.DeviceType == "laptop" || p != a.node.NodeID && n.TypeSet {
			how = "its device type is set to Laptop in Settings › Connection"
		} else if p == a.node.NodeID && a.node.Laptop || p != a.node.NodeID && n.Laptop {
			how = "it is marked as often away from home in Settings › Connection"
		}
		return "laptop", pn + " counts as a laptop (" + how + "), and laptops hold the role only when no other device is on"
	}
	if st, gone := a.departedLocked(p); gone {
		return "departed:" + st, pn + " said it was going away (" + st + ") and has not been heard from since"
	}
	t, seen := a.online[p]
	if !seen {
		return "never", pn + " has not been heard from since this device started"
	}
	if time.Since(t) >= 65*time.Second {
		return "quiet", pn + " was last heard from " + ago(t) + " ago"
	}
	if a.notAnswering(p) && a.beatDownRecentLocked(p) {
		return "heartbeat", fmt.Sprintf("%s missed %d heartbeats in a row (one every %s); it counts as offline until a beat or a call to it answers again", pn, beatMisses, beatEvery)
	}
	if a.notAnswering(p) {
		s := pn + " sends signs of life but the last call to it failed " + ago(a.unreach[p]) + " ago"
		if w := a.hb.failWhy[p]; w != "" {
			s += " (" + w + ")"
		}
		s += "; it counts as offline for 45 seconds after a failed call"
		return "failing", s
	}
	if up, ok := a.upSince[p]; ok && time.Since(up) < time.Minute {
		s := fmt.Sprintf("%s is back (online for %s) and takes over from %s after a full minute without a failed call", pn, ago(up), hn)
		if c := a.hb.resets[p]; c > 0 {
			s += fmt.Sprintf("; that minute has started over %d times, last %s ago", c, ago(a.hb.resetAt[p]))
		}
		return "settling", s
	}
	if a.candHolder == p {
		return "confirming", pn + " is ready and takes over once this device has seen it ready for 20 seconds"
	}
	return "other", pn + " is online but " + hn + " still holds the relay in this device's view (unexpected: please send this log)"
}

// logHoldBackLocked writes the reason line when it changes, and again every ten minutes.
// Caller holds a.mu.
func (a *App) logHoldBackLocked(h string) {
	p := a.chosenPrimaryLocked()
	if p == "" || h == "" || p == h {
		if a.hb.key != "" {
			a.hb.key = ""
			logf("Cluster Master: the chosen primary holds the role again")
		}
		a.hb.pair, a.hb.kind, a.hb.text = "", "", ""
		return
	}
	kind, text := a.holdBackReasonLocked(p, h)
	if pair := p + "|" + h; pair != a.hb.pair {
		a.hb.pair, a.hb.since = pair, time.Now()
	}
	a.hb.kind, a.hb.text = kind, text
	a.alertHoldBackLocked(p, h)
	key := a.hb.pair + "|" + kind
	repeatEvery := 10 * time.Minute
	if kind == "departed:shutdown" {
		repeatEvery = 30 * time.Minute
	}
	if key == a.hb.key && time.Since(a.hb.logged) < repeatEvery {
		return
	}
	a.hb.key, a.hb.logged = key, time.Now()
	logf("Cluster Master is not the chosen primary: %s", text)
}

// holdBackJSON: for the apps, why the preferred Cluster Master does not hold the role, as this
// device sees it; nil when it does. Caller holds a.mu.
func (a *App) holdBackJSON() any {
	if a.hb.pair == "" || a.hb.text == "" {
		return nil
	}
	p, h, _ := strings.Cut(a.hb.pair, "|")
	nm := func(id string) string {
		if n := decode[NodeRec](a.recGet("node", id)); n != nil {
			return n.Name
		}
		return id
	}
	return map[string]any{"primary": p, "primaryName": nm(p), "holder": h, "holderName": nm(h), "kind": a.hb.kind,
		"why": a.hb.text, "since": a.hb.since.Unix(), "fix": holdBackFix[a.hb.kind], "by": a.node.Name}
}

// holdBackFix: what the user can do about each reason.
var holdBackFix = map[string]string{
	"laptop":   "If it is not a laptop, set its device type (NAS, server or desktop) on that device in Settings › Connection. Or let laptops be the Cluster Master in Settings › Cluster › Cluster Mastersuster.",
	"epoch":    "Update it, or open it once so it applies the Master Recovery; it takes the role back by itself after that.",
	"failing":  "Check the network map: calls to it fail from this device. Its address, a firewall or a busy disk are the usual causes.",
	"settling": "Nothing to do unless this lasts: it takes over after a minute without a failed call.",
	"other":    "Send the logs from Diagnostics.",
}

// alertHoldBackLocked: the device holding the relay in place of the preferred one raises an
// alert once the preferred one has been kept out for three minutes for a reason that is not
// simply "it is off", once per reason. Caller holds a.mu.
func (a *App) alertHoldBackLocked(p, h string) {
	switch a.hb.kind {
	case "removed", "never", "quiet", "confirming", "departed:shutdown", "departed:sleep", "departed:restart", "departed:stopped":
		return
	}
	if strings.HasPrefix(a.hb.kind, "departed") || h != a.node.NodeID || time.Since(a.hb.since) < 3*time.Minute {
		return
	}
	key := a.hb.pair + "|" + a.hb.kind
	if a.hb.alerted == key {
		return
	}
	a.hb.alerted = key
	hj, _ := a.holdBackJSON().(map[string]any)
	if hj == nil {
		return
	}
	body := fmt.Sprintf("%s is the preferred Cluster Master, but %s still holds the role: %s.", hj["primaryName"], hj["holderName"], a.hb.text)
	if f := holdBackFix[a.hb.kind]; f != "" {
		body += " " + f
	}
	go a.raise("relay_held", "", "Cluster Master not handed back", body, "warning")
}
