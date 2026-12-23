package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// ---------- One Cluster Master updates at a time (after 1.0.2) ----------
//
// Updating one of the Primary and the Secondary Cluster Master updates both: when one says
// it installs a newer version, the other puts its own update in line behind it.
//
// The Primary and the Secondary Cluster Master never install an update at the same time.
// Before either installs, it asks the other (POST /api/peer/updclaim). While one of them is
// installing and restarting, the other waits; it installs once its partner answers the
// heartbeat again on a new version and, when the Secondary is the one waiting, once the
// Primary has taken the Cluster Master role back (relayHolder's usual minute). When both ask
// in the same moment the Primary goes first. A partner that cannot be reached (asleep,
// switched off, or a version without this) does not hold an update back.
//
// While the Primary installs an update it announced, the Secondary takes the Cluster Master
// role (relay, VPN, voice, chat) at once as before, but leaves the router alone: it does not
// take the front door's port, map its own port, fetch the router's certificate or take over
// the network name announcements. A short update then needs no hand-off scripts on the
// router, and none to give the port back a minute later. The same hold lasts 2 minutes after
// an unplanned handover, so a Primary that only blinks costs no router changes either.

const (
	stagClaimFor      = 20 * time.Minute // a partner's announced update counts this long without news
	stagWaitMax       = 40 * time.Minute // how long a waiting update waits for its partner
	stagHandBack      = 3 * time.Minute  // after the Primary is back: how long the Secondary waits for it to take the role back
	stagHoldFor       = 15 * time.Minute // router hand-off hold while the Primary installs an announced update
	stagUnplannedHold = 2 * time.Minute  // router hand-off hold after an unplanned handover
	stagRetry         = 10 * time.Second
)

// staggerState lives with the other holder fields. Guarded by a.mu.
type staggerState struct {
	peerID   string    // the partner that announced an update
	peerVer  string    // what it installs
	peerFrom string    // the version it ran when it announced it
	peerAt   time.Time // when it announced it
	backAt   time.Time // when it answered again on another version
	claiming bool      // this device is asking its partner right now
	held     bool      // the router hand-off hold was on at the last look (stagLoop)
}

// updWait: an update on this device that waits for its partner. Apps show it; a second
// "Update now" is refused while it waits.
var updWait struct {
	sync.Mutex
	why   string
	since time.Time
}

func updWaitingNow() (string, int64) {
	updWait.Lock()
	defer updWait.Unlock()
	if updWait.why == "" {
		return "", 0
	}
	return updWait.why, updWait.since.Unix()
}

// stagPeerBusyLocked: the partner announced an update and is not back from it yet (or is
// back but has not taken the Cluster Master role back from this device). Caller holds a.mu.
func (a *App) stagPeerBusyLocked() string {
	peer, role := a.beatPairLocked()
	s, b := &a.stag, &a.beat
	if peer == "" {
		return ""
	}
	pn := a.nodeNameLocked(peer)
	if s.peerID == peer && !s.peerAt.IsZero() {
		if time.Since(s.peerAt) > stagClaimFor {
			s.peerID = "" // no news for too long: it does not hold anything back any more
		} else {
			back := b.lastOK.After(s.peerAt) && b.peerAt.After(s.peerAt) && b.peerUpd == "" && b.peerVer != "" && b.peerVer != s.peerFrom
			if !back {
				v := s.peerVer
				if v == "" {
					v = "an update"
				}
				return pn + " is installing " + v
			}
			if s.backAt.IsZero() {
				s.backAt = time.Now()
				logf("update: %s is back on %s", pn, b.peerVer)
			}
			if role == "secondary" && a.relayHolder() == a.node.NodeID && time.Since(s.backAt) < stagHandBack {
				return pn + " is back on " + b.peerVer + " and takes the Cluster Master role back first"
			}
			s.peerID = ""
		}
	}
	// it says so in its heartbeat answers (it installs without having asked, e.g. by hand on the device)
	if b.peerUpd != "" && time.Since(b.peerAt) < 3*beatEvery {
		return pn + " is installing " + b.peerUpd
	}
	return ""
}

// stagClaim asks the partner whether this device may install now. "" means go ahead.
// Caller does not hold a.mu.
func (a *App) stagClaim() string {
	a.mu.Lock()
	peer, _ := a.beatPairLocked()
	if peer == "" || !a.inSite() {
		a.mu.Unlock()
		return ""
	}
	if why := a.stagPeerBusyLocked(); why != "" {
		a.mu.Unlock()
		return why
	}
	a.stag.claiming = true
	pn := a.nodeNameLocked(peer)
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.stag.claiming = false
		a.mu.Unlock()
	}()
	body, _ := json.Marshal(map[string]any{"phase": "claim", "ver": latestVersion(), "from": version})
	resp, err := a.peerDo(peer, "POST", "/api/peer/updclaim", bytes.NewReader(body), "", 5*time.Second)
	if err != nil {
		logf("update: %s does not answer (%v); installing without waiting for it", pn, err)
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return "" // an older version: it does not stagger
	}
	var out struct {
		OK   bool   `json:"ok"`
		Busy string `json:"busy"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out) != nil || resp.StatusCode != 200 {
		return ""
	}
	if !out.OK {
		return pn + " " + out.Busy
	}
	return ""
}

// stagRelease tells the partner this device's update did not go ahead after all.
func (a *App) stagRelease() {
	a.mu.Lock()
	peer, _ := a.beatPairLocked()
	a.mu.Unlock()
	if peer == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{"phase": "release"})
	if resp, err := a.peerDo(peer, "POST", "/api/peer/updclaim", bytes.NewReader(body), "", 5*time.Second); err == nil {
		resp.Body.Close()
	}
}

// hPeerUpdClaim: the partner wants to install an update (phase "claim") or gives up on it
// ("release").
func (a *App) hPeerUpdClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phase, Ver, From string
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	defer a.mu.Unlock()
	peer, role := a.beatPairLocked()
	s := &a.stag
	if from == "" || from != peer {
		writeJSON(w, 200, map[string]any{"ok": true}) // not this device's partner: nothing to stagger
		return
	}
	pn := a.nodeNameLocked(from)
	if in.Phase == "release" {
		if s.peerID == from {
			s.peerID = ""
			logf("update: %s did not install after all", pn)
		}
		okJSON(w)
		return
	}
	if v, _ := updatingNow(); v != "" {
		writeJSON(w, 200, map[string]any{"ok": false, "busy": "waits: " + a.node.Name + " is installing " + v})
		return
	}
	if s.claiming && role == "primary" {
		writeJSON(w, 200, map[string]any{"ok": false, "busy": "waits: " + a.node.Name + " (the Primary) is starting its own update"})
		return
	}
	s.peerID, s.peerVer, s.peerFrom, s.peerAt, s.backAt = from, in.Ver, in.From, time.Now(), time.Time{}
	logf("update: %s installs %s now; this device waits with any update of its own until it is back", pn, in.Ver)
	writeJSON(w, 200, map[string]any{"ok": true})
	if followsPartner(in.Ver, in.From, version) {
		logf("update: %s updates to %s, so this device installs it after", pn, in.Ver)
		go a.stagBeginOrWait(false, false) // waits for the partner, then installs
	}
}

// followsPartner: the partner goes from version "from" to "ver": does this device, running
// "mine", install it too? Only for a real step up on both sides, so that a repeated or
// empty announcement starts nothing.
func followsPartner(ver, from, mine string) bool {
	return ver != "" && newerVersion(ver, from) && newerVersion(ver, mine)
}

// stagBeginOrWait: before an update. "" means install now; otherwise the update waits for the
// partner (started here in the background unless block is set, as in the daily loop) and the
// text says why. Caller does not hold a.mu.
func (a *App) stagBeginOrWait(sleepAfter, block bool) string {
	if why, _ := updWaitingNow(); why != "" {
		return why
	}
	why := a.stagClaim()
	if why == "" {
		return ""
	}
	why = "Waiting: " + why + ". " + a.node.Name + " installs right after."
	updWait.Lock()
	updWait.why, updWait.since = why, time.Now()
	updWait.Unlock()
	a.mu.Lock()
	a.publishSelfLocked()
	a.mu.Unlock()
	logf("update: %s", why)
	if block {
		a.updateAfterPartner(sleepAfter)
	} else {
		go a.updateAfterPartner(sleepAfter)
	}
	return why
}

// updateAfterPartner waits until the partner is done, then installs and restarts.
func (a *App) updateAfterPartner(sleepAfter bool) {
	defer func() {
		updWait.Lock()
		updWait.why = ""
		updWait.Unlock()
		a.mu.Lock()
		a.publishSelfLocked()
		a.mu.Unlock()
	}()
	t0 := time.Now()
	last := ""
	for time.Since(t0) < stagWaitMax {
		select {
		case <-time.After(stagRetry):
		case <-a.stopCh:
			return
		}
		why := a.stagClaim()
		if why != "" {
			if why != last {
				last = why
				updWait.Lock()
				updWait.why = "Waiting: " + why + ". " + a.node.Name + " installs right after."
				updWait.Unlock()
				a.mu.Lock()
				a.publishSelfLocked()
				a.mu.Unlock()
			}
			continue
		}
		updWait.Lock()
		updWait.why = ""
		updWait.Unlock()
		logf("update: the partner is done after %s; installing now", time.Since(t0).Round(time.Second))
		m, err := a.applyUpdate(sleepAfter)
		if err != nil {
			a.stagRelease()
			logf("update after waiting failed: %v", err)
			a.recordUpdateFailure(latestVersion(), err)
			a.raise("update_failed", "", "Update failed on "+a.node.Name, "Installing after the other Cluster Master's update failed: "+err.Error(), "critical")
			return
		}
		if m.setupFile() != "" {
			logf("installing %s; the installer restarts the service", m.Version)
			return
		}
		logf("updated to %s; restarting", m.Version)
		time.Sleep(2 * time.Second)
		a.restartKeep()
		return
	}
	a.stagRelease()
	logf("update: gave up waiting after %s (%s)", stagWaitMax, last)
	a.raise("update_waiting", "", "Update not installed on "+a.node.Name,
		fmt.Sprintf("%s waited %d minutes for the other Cluster Master (%s) and did not install. Try Update now again once both are up.", a.node.Name, int(stagWaitMax/time.Minute), last), "warning")
}

// routerHoldLocked: this device (the Secondary) holds the Cluster Master role in the
// Primary's place but leaves the router as it is for now: the Primary is installing an
// update it announced, or the handover is less than 2 minutes old. Caller holds a.mu.
func (a *App) routerHoldLocked() (bool, string) {
	peer, role := a.beatPairLocked()
	if role != "secondary" || peer == "" {
		return false, ""
	}
	s := &a.stag
	pn := a.nodeNameLocked(peer)
	if s.peerID == peer && !s.peerAt.IsZero() && s.backAt.IsZero() && time.Since(s.peerAt) < stagHoldFor {
		return true, pn + " is installing an update"
	}
	if c := a.relayChg; c.From == peer && c.To == a.node.NodeID && time.Since(c.T) < stagUnplannedHold {
		return true, "the handover from " + pn + " is less than " + stagUnplannedHold.String() + " old"
	}
	if b := &a.beat; b.down && time.Since(b.downAt) < stagUnplannedHold {
		return true, pn + " stopped answering less than " + stagUnplannedHold.String() + " ago"
	}
	return false, ""
}

// routerDutyLocked: this device holds the relay and does the router's part of it now.
// Caller holds a.mu.
func (a *App) routerDutyLocked() bool {
	if a.relayHolder() != a.node.NodeID {
		return false
	}
	held, _ := a.routerHoldLocked()
	_, _, _, cutOff := a.strand.stranded() // refused by the others: the router is not this device's to set
	return !held && !cutOff
}

// stagLoop: when the router hold ends with this device still holding the role, it does the
// router's part at once instead of at the next round.
func (a *App) stagLoop() {
	for {
		select {
		case <-time.After(5 * time.Second):
		case <-a.stopCh:
			return
		}
		a.mu.Lock()
		held, why := a.routerHoldLocked()
		was := a.stag.held
		a.stag.held = held
		holder := a.relayHolder() == a.node.NodeID
		a.mu.Unlock()
		switch {
		case held && !was && holder:
			logf("Cluster Master: holding the role without changing the router for now (%s)", why)
		case !held && was && holder:
			logf("Cluster Master: the Primary is not back; taking the router over too")
			select { // the front door's own round takes the port at its next look
			case a.netKick <- false:
			default:
			}
		}
	}
}
