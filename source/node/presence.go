package main

import (
	"maps"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// ---------- relay holder changes ----------

type relayChange struct {
	From, To string
	FromName string
	ToName   string
	Why      string
	T        time.Time
}

// relayChangeJSON is shown by clients as a banner for ten minutes. Caller holds a.mu.
func (a *App) relayChangeJSON() any {
	c := a.relayChg
	if c.To == "" || time.Since(c.T) > 10*time.Minute {
		return nil
	}
	return map[string]any{"from": c.From, "to": c.To, "fromName": c.FromName, "toName": c.ToName, "why": c.Why, "time": c.T.Unix()}
}

// pruneRelayOrderLocked drops a removed device from the relay order, so the order
// the user sees matches the devices that can hold the relay. Caller holds a.mu.
func (a *App) pruneRelayOrderLocked(c *Ctx, id string) {
	st := a.settings()
	if !contains(st.RelayOrder, id) {
		return
	}
	keep := []string{}
	for _, x := range st.RelayOrder {
		if x != id {
			keep = append(keep, x)
		}
	}
	st.RelayOrder = keep
	if err := a.sput(c, "settings", "site", st, false); err != nil {
		logf("relay order not updated after removing %s: %v", id, err)
	}
}

// holderWatch notices when the relay holder moves to another device: because the
// holder went offline, was removed, left, or the relay order was changed. Every
// signed-in user is warned, because phones outside the home network reach the site
// through the holder: they reconnect by themselves, but a port forwarded by hand on
// the router still points at the old device.
func (a *App) holderWatch() {
	time.Sleep(20 * time.Second) // let presence settle after start
	for {
		a.mu.Lock()
		if !a.inSite() {
			a.lastHolder = ""
			a.mu.Unlock()
			time.Sleep(5 * time.Second)
			continue
		}
		h := a.relayHolder()
		if h == "" {
			if a.strand.holding() { // cut off (cutoff.go): no holder to speak of, and nothing to warn about
				a.lastHolder, a.candHolder = "", ""
				a.mu.Unlock()
				time.Sleep(5 * time.Second)
				continue
			}
			// No defined Cluster Master is currently reachable; keep direct LAN connections
			// active and ask other local peers whether they can still see a master.
			a.lastHolder, a.candHolder = "", ""
			a.mu.Unlock()
			go a.askPeersForMasters()
			time.Sleep(5 * time.Second)
			continue
		}
		prev := a.lastHolder
		// A new holder must hold for 20 seconds before it counts, so a missed sync or a
		// brief network hiccup does not send warnings back and forth.
		if h != a.candHolder {
			a.candHolder, a.candSince = h, time.Now()
		}
		// (relayHolder already waits a minute before handing the relay back to a device
		// that recovered.)
		stable := time.Since(a.candSince) >= 20*time.Second
		// heartbeat: three missed heartbeats in a row were the confirmation (heartbeat.go)
		if prev != "" && h != prev && a.beatDownRecentLocked(prev) {
			stable = true
		}
		switch {
		case prev == "" && !stable:
			a.mu.Unlock() // the first reading also waits until presence has settled
			time.Sleep(5 * time.Second)
			continue
		case stable || a.recGet("node", prev) == nil:
			a.lastHolder = h
		default:
			h = prev
		}
		changed := prev != "" && prev != h
		a.logHoldBackLocked(h) // 0.8.7: why the chosen primary is not the Cluster Master
		// each device publishes which device it sees as the relay holder, so a split
		// (two devices each thinking another holds it) shows up on every device (0.6.5)
		if me := decode[NodeRec](a.recGet("node", a.node.NodeID)); me != nil && a.lastHolder != "" && me.Holder != a.lastHolder {
			a.publishSelfLocked()
		}
		var why, fromName, toName, toIP string
		if changed {
			nameOf := func(id string) string {
				if n := decode[NodeRec](a.recGet("node", id)); n != nil {
					return n.Name
				}
				return "a removed device"
			}
			fromName, toName = nameOf(prev), nameOf(h)
			switch {
			case a.recGet("node", prev) != nil && a.isOnline(prev) && a.relayRank(h) < a.relayRank(prev):
				why = toName + " is back online and comes first in the relay order, so " + fromName + " handed the relay back"
			case a.recGet("node", prev) == nil:
				why = fromName + " was removed from the cluster"
			case !a.masterEligible(prev) && a.masterEligible(h):
				// 0.8.7: said "the relay order was changed" before
				if n := decode[NodeRec](a.recGet("node", prev)); prev != a.node.NodeID && n != nil && n.Epoch < a.node.Epoch {
					why = fromName + " has not applied the latest Master Recovery"
				} else {
					why = fromName + " counts as a laptop, and " + toName + " is not one"
				}
			case a.stag.peerID == prev && !a.stag.peerAt.IsZero() && time.Since(a.stag.peerAt) < stagClaimFor && !a.isOnline(prev):
				v := a.stag.peerVer
				if v == "" {
					v = "an update"
				}
				why = fromName + " is installing " + v + " (" + toName + " leaves the router as it is unless the update takes long)"
			case a.beatDownRecentLocked(prev) && !a.isOnline(prev):
				why = fmt.Sprintf("%s missed %d heartbeats in a row", fromName, beatMisses)
			case a.isSeen(prev) && a.notAnswering(prev):
				why = fromName + " stopped answering"
			case !a.isOnline(prev):
				why = fromName + " went offline"
			default:
				why = "the relay order was changed"
			}
			if n := decode[NodeRec](a.recGet("node", h)); n != nil {
				toIP = firstLANIP(n)
			}
			a.relayChg = relayChange{From: prev, To: h, FromName: fromName, ToName: toName, Why: why, T: time.Now()}
		}
		self := h == a.node.NodeID
		users := []string{}
		if changed && self {
			for _, r := range a.recList("user") {
				if u := decode[UserRec](r); u != nil && u.Status == "active" {
					users = append(users, r.ID)
				}
			}
		}
		mode, upnp := a.node.Mode, a.node.UPnP
		a.mu.Unlock()
		if changed {
			logf("Cluster Master changed: %s -> %s (%s)", fromName, toName, why)
			select { // the new holder maps the router port now, not in ten minutes
			case a.netKick <- false:
			default:
			}
		}
		// Only the new holder announces it, so each user is warned once.
		if changed && self {
			body := fmt.Sprintf("%s now relays connections for the cluster, because %s. Phones and PCs outside the home network reconnect through it by themselves and may lose the connection for a moment.", toName, why)
			if mode == "relay" && !upnp {
				body += fmt.Sprintf(" If your router forwards port %d by hand, point that rule at %s", a.node.Port, toName)
				if toIP != "" {
					body += " (" + toIP + ")"
				}
				body += "."
			}
			a.raiseFor(users, "relay_changed", "", "Cluster Master changed", body, "warning")
		}
		time.Sleep(5 * time.Second)
	}
}

// resumeWatch notices a sleep or hibernation: the clock jumps. After a wake the
// network adapters come back with new state, so cached peer addresses, port
// mappings and the public address are refreshed at once.
func (a *App) resumeWatch() {
	// Wall-clock readings: Go's monotonic clock stops while the machine sleeps (on
	// Windows and Linux), so a monotonic difference never showed the gap and the
	// refresh after a wake never ran.
	last := time.Now().Round(0)
	var lastResume time.Time
	for {
		select {
		case <-time.After(5 * time.Second):
		case <-resumeSignal:
		}
		now := time.Now().Round(0)
		gap := now.Sub(last)
		last = now
		if gap < 45*time.Second && !resumed.Swap(false) {
			continue
		}
		// OS power events (e.g. PBT_APMRESUMEAUTOMATIC + PBT_APMRESUMESUSPEND) often
		// fire multiple times within a few seconds; debounce so we refresh once.
		if !lastResume.IsZero() && now.Sub(lastResume) < 15*time.Second {
			continue
		}
		lastResume = now
		a.onResume(gap)
	}
}

// resumeSignal is raised by the operating system's power notification (the Windows
// service gets PBT_APMRESUMEAUTOMATIC); the clock check above catches the rest.
var resumeSignal = make(chan struct{}, 1)
var resumed atomic.Bool

func signalResume() {
	resumed.Store(true)
	select {
	case resumeSignal <- struct{}{}:
	default:
	}
}

// onResume refreshes everything that a sleep or hibernation leaves stale: peers'
// addresses and presence (their timestamps were taken before the sleep and still
// look fresh to a monotonic clock), the discovery socket, port mappings, the
// public address and the tray's power countdown.
func (a *App) onResume(gap time.Duration) {
	{
		logf("woke up after %s; refreshing addresses and connections", gap.Round(time.Second))
		a.mu.Lock()
		a.resumedAt = time.Now()
		a.addrs = map[string]string{}
		a.unreach = map[string]time.Time{}
		// Drop hold-back timing/resets from before sleep so waking does not
		// immediately alert on a stale hold-back while the primary settles.
		a.hb.pair, a.hb.since, a.hb.alerted = "", time.Time{}, ""
		a.hb.failWhy, a.hb.resets, a.hb.resetAt = nil, nil, nil
		for id := range a.online {
			// keep when it was seen, but no longer count it as online until it answers again
			a.online[id] = a.online[id].Add(-2 * time.Minute)
		}
		a.mu.Unlock()
		select {
		case discoveryRestart <- struct{}{}:
		default:
		}
		if a.helper != nil {
			a.helper.cancelWarnings()
		}
		go a.noteWake(gap)
		go func() {
			// adapters may need a few seconds for an address after resume
			for i := 0; i < 6; i++ {
				time.Sleep(5 * time.Second)
				select {
				case a.syncNow <- struct{}{}:
				default:
				}
			}
			select {
			case a.netKick <- false:
			default:
			}
		}()
	}
}

// notAnsweringHint explains why a device is seen but cannot be reached.
func (a *App) notAnsweringHint(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.isSeen(id) {
		return ""
	}
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		return ""
	}
	hint := fmt.Sprintf(". %s is sending signs of life but does not accept connections on port %d", n.Name, n.Port)
	if !a.atHomeLocked(n) {
		return fmt.Sprintf(". %s is away from home and has not opened its link to the Cluster Master yet. It does that by itself, unless it runs an older version or Settings > Connection on it is not Direct or Through the Cluster Master", n.Name)
	}
	if w := n.NetWarn; w != "" {
		return hint + ". " + w
	}
	return hint + ". Check that no other firewall or antivirus on it blocks Action Tunnel"
}

// firstLANIP is used in messages. Caller holds a.mu.
func firstLANIP(n *NodeRec) string {
	for _, x := range n.Nets {
		if ip := net.ParseIP(x.IP); ip != nil && ip.IsPrivate() {
			return x.IP
		}
	}
	return ""
}

// netWarning: a Public network matters only when the firewall rule is limited to
// Private networks (Settings > Connection). Caller may hold a.mu.
func (a *App) netWarning() string {
	if !a.node.FwPrivateOnly {
		return ""
	}
	return netProfileWarning()
}

// ---------- last seen, kept across restarts ----------

// loadSeen restores when each device was last heard from, so a device the others
// have not heard from since this one restarted shows "last seen 2 h ago", not
// "never". Wall-clock times: they count as online only if recent.
func (a *App) loadSeen() {
	var m map[string]int64
	if b, err := os.ReadFile(filepath.Join(a.dir, "seen.json")); err == nil && json.Unmarshal(b, &m) == nil {
		a.mu.Lock()
		for id, t := range m {
			if _, ok := a.online[id]; !ok && t > 0 {
				a.online[id] = time.Unix(t, 0).Add(-2 * time.Minute)
			}
		}
		a.mu.Unlock()
	}
}

// Last seen times are only shown after a restart, so they are written when a device is new
// or has stopped answering, and otherwise every quarter hour: a disk is not woken each
// minute for the clock moving on.
const seenEvery = 15 * time.Minute

type seenSaved struct {
	m  map[string]int64
	at time.Time
}

// seenDue: whether m differs enough from what the file holds to be written now.
func seenDue(last seenSaved, m map[string]int64, now time.Time) bool {
	if last.m == nil || now.Sub(last.at) >= seenEvery {
		return !maps.Equal(last.m, m)
	}
	for id, t := range m {
		was, ok := last.m[id]
		// new, or gone quiet since the file was written: its final time is kept
		if !ok || (t != was && now.Unix()-t > 90) {
			return true
		}
	}
	return len(m) != len(last.m)
}

func (a *App) saveSeen(last *seenSaved, force bool) {
	a.mu.Lock()
	m := map[string]int64{}
	for id, t := range a.online {
		if a.recGet("node", id) != nil {
			m[id] = t.Unix()
		}
	}
	a.mu.Unlock()
	now := time.Now()
	if !force && !seenDue(*last, m, now) {
		return
	}
	b, _ := json.Marshal(m)
	if os.WriteFile(filepath.Join(a.dir, "seen.json"), b, 0o600) == nil {
		*last = seenSaved{m, now}
	}
}

func (a *App) seenLoop() {
	a.loadSeen()
	var last seenSaved
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			a.saveSeen(&last, false)
		case <-a.stopCh:
			a.saveSeen(&last, true)
			return
		}
	}
}

// staleTwins finds old entries of a device that was set up again: another entry
// with the same name, or a network adapter in common, that is not online and was
// seen less recently. Caller holds a.mu.
func (a *App) staleTwins() map[string]string {
	type ent struct {
		id   string
		n    *NodeRec
		seen time.Time
	}
	all := []ent{}
	for _, r := range a.recList("node") {
		if n := decode[NodeRec](r); n != nil {
			all = append(all, ent{r.ID, n, a.online[r.ID]})
		}
	}
	macs := func(n *NodeRec) map[string]bool {
		m := map[string]bool{}
		for _, w := range n.WakeMACs {
			m[strings.ToLower(w.MAC)] = true
		}
		for _, x := range n.Nets {
			if x.MAC != "" {
				m[strings.ToLower(x.MAC)] = true
			}
		}
		return m
	}
	out := map[string]string{} // stale ID -> the entry that replaced it
	for _, x := range all {
		if x.id == a.node.NodeID || a.isOnline(x.id) {
			continue
		}
		mx := macs(x.n)
		for _, y := range all {
			if y.id == x.id || !(a.isOnline(y.id) || y.seen.After(x.seen) || y.id == a.node.NodeID) {
				continue
			}
			same := strings.EqualFold(strings.TrimSpace(x.n.Name), strings.TrimSpace(y.n.Name))
			for m := range macs(y.n) {
				if mx[m] {
					same = true
				}
			}
			if same {
				out[x.id] = y.id
				break
			}
		}
	}
	return out
}

// removeStaleTwinsLocked removes old entries of a device that was just added again.
// Caller holds a.mu.
func (a *App) removeStaleTwinsLocked(c *Ctx, newID string) {
	for old, by := range a.staleTwins() {
		if by != newID {
			continue
		}
		if err := a.sput(c, "node", old, a.nodeTombLocked(old), true); err == nil {
			logf("removed the old entry %s of a device that was set up again", old)
			a.pruneRelayOrderLocked(c, old)
			a.rotateSiteKeyLocked()
		}
	}
}
