package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ---------- Primary/Secondary heartbeat (after 0.9.9) ----------
//
// The Primary Cluster Master (first in the relay order) and the Secondary (second) send each
// other a heartbeat every 5 seconds. Each beat carries a 16-bit counter that rises by one per
// beat and wraps from 65535 back to 0; the answer echoes the counter, so a reply is proof the
// other side saw this very beat. A beat that fails, times out or comes back with the wrong
// number is a miss. Three misses in a row hand over: the other device counts as offline at
// once (relayHolder moves the relay, or the services on the Secondary come back to the
// Primary), without holderWatch's usual 20-second confirmation, and the other devices of the cluster
// are told so they check for themselves. Between the pair, one failed call of any other kind
// no longer counts the partner as offline while its heartbeat answers: the heartbeat decides.
// When beats answer again the partner is online at once; the Primary takes the relay back
// after its usual full minute (relayHolder).

const (
	beatEvery   = 5 * time.Second
	beatMisses  = 3
	beatTimeout = 3 * time.Second
)

// beatState lives with the other holder fields. Guarded by a.mu.
type beatState struct {
	peer      string               // the other device of the pair; "" when this device is in no pair
	role      string               // this device: "primary" or "secondary"
	seq       uint16               // the last counter sent
	sent      int                  // beats sent to this peer
	misses    int                  // misses in a row
	down      bool                 // three misses in a row: the peer counts as offline
	downAt    time.Time            // when it was declared down
	lastOK    time.Time            // last answered beat
	lastErr   string               // why the last beat missed
	inSeq     uint16               // last counter received from the peer
	inAt      time.Time            // when it was received
	inGaps    int                  // beats from the peer that never arrived (gaps in its counter)
	handovers int                  // times the peer was declared down since this device started
	downIDs   map[string]time.Time // node ID -> declared down by a heartbeat (here or by the partner)
	peerVer   string               // the version the partner runs, from its last answer (after 1.0.2)
	peerUpd   string               // what the partner said it installs right now ("" when nothing)
	peerAt    time.Time            // when that answer came
}

// beatPairLocked: who this device beats with, and as what. Caller holds a.mu.
func (a *App) beatPairLocked() (peer, role string) {
	p, s := a.primaryLocked(), a.secondaryLocked()
	if p == "" || s == "" || p == s {
		return "", ""
	}
	switch a.node.NodeID {
	case p:
		return s, "primary"
	case s:
		return p, "secondary"
	}
	return "", ""
}

// beatGuardsLocked: a failed call to id is left to the heartbeat to judge: id is this device's
// partner, it is not declared down and it answered a beat within the last three intervals.
// Caller holds a.mu.
func (a *App) beatGuardsLocked(id string) bool {
	b := &a.beat
	return id != "" && id == b.peer && !b.down && !b.lastOK.IsZero() && time.Since(b.lastOK) < beatMisses*beatEvery+beatTimeout
}

// beatDownRecentLocked: id was declared down by a heartbeat within the last 2 minutes.
// Caller holds a.mu.
func (a *App) beatDownRecentLocked(id string) bool {
	t, ok := a.beat.downIDs[id]
	return ok && time.Since(t) < 2*time.Minute
}

func (a *App) heartbeatLoop() {
	t := time.NewTicker(beatEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.stopCh:
			return
		}
		a.beatOnce()
	}
}

// beatOnce sends one heartbeat to the partner and counts the result. Caller does not hold a.mu.
func (a *App) beatOnce() {
	a.mu.Lock()
	peer, role := "", ""
	if a.inSite() {
		peer, role = a.beatPairLocked()
	}
	b := &a.beat
	if peer != b.peer {
		// a new partner (or none): start counting again; the counter keeps rising
		*b = beatState{seq: b.seq, handovers: b.handovers, downIDs: b.downIDs}
		b.peer = peer
		if peer != "" {
			logf("heartbeat: beating every %s with %s as the %s Cluster Master; %d misses in a row hand over", beatEvery, a.nodeNameLocked(peer), role, beatMisses)
		}
	}
	b.role = role
	if peer == "" {
		a.mu.Unlock()
		return
	}
	b.seq++ // uint16: 65535 + 1 wraps to 0
	seq := b.seq
	b.sent++
	a.mu.Unlock()

	err := a.sendBeat(peer, seq)

	a.mu.Lock()
	b = &a.beat
	if b.peer != peer { // the pair changed while the beat was out
		a.mu.Unlock()
		return
	}
	if err == nil {
		was := b.down
		b.misses, b.down, b.lastOK, b.lastErr = 0, false, time.Now(), ""
		delete(a.unreach, peer)
		a.online[peer] = time.Now()
		delete(b.downIDs, peer)
		name := a.nodeNameLocked(peer)
		a.mu.Unlock()
		if was {
			logf("heartbeat: %s answers again (beat %d); it is online again", name, seq)
		}
		return
	}
	b.misses++
	b.lastErr = err.Error()
	name := a.nodeNameLocked(peer)
	declare := b.misses == beatMisses
	if b.misses >= beatMisses {
		// keep it offline while beats miss; markReach clears this once anything answers
		a.unreach[peer] = time.Now()
		delete(a.addrs, peer)
	}
	if declare {
		b.down, b.downAt = true, time.Now()
		b.handovers++
		if b.downIDs == nil {
			b.downIDs = map[string]time.Time{}
		}
		b.downIDs[peer] = time.Now()
	}
	misses := b.misses
	a.mu.Unlock()
	if !declare {
		if misses < beatMisses {
			logf("heartbeat: %s missed beat %d (%d of %d): %v", name, seq, misses, beatMisses, err)
		}
		return
	}
	what := "the Cluster Master role moves to this device"
	if role == "primary" {
		what = "services set to run on the Secondary come back to this device"
	}
	logf("heartbeat: %s missed %d beats in a row (last: %v); it counts as offline and %s", name, beatMisses, err, what)
	a.noteFail(peer, "POST", "/api/peer/heartbeat", fmt.Errorf("missed %d heartbeats in a row", beatMisses))
	// tell the others, so they move too; each checks the device for itself first
	body, _ := json.Marshal(map[string]any{"id": peer})
	for _, id := range a.onlinePeers() {
		if id == peer {
			continue
		}
		go func(id string) {
			if resp, err := a.peerDo(id, "POST", "/api/peer/beatdown", bytes.NewReader(body), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}(id)
	}
}

// sendBeat posts one beat and checks the echo. It does not mark the peer unreachable on its
// own: the misses in a row do. Caller does not hold a.mu.
func (a *App) sendBeat(peer string, seq uint16) error {
	cl, addr, err := a.peerClient(peer, beatTimeout)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]any{"seq": seq})
	req, err := http.NewRequest("POST", "https://"+addr+"/api/peer/heartbeat", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	a.signPeer(req)
	resp, err := cl.Do(req)
	if err != nil {
		a.mu.Lock()
		delete(a.addrs, peer) // look for it again next beat (its address may have changed)
		a.mu.Unlock()
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("answered %d %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Echo *uint16 `json:"echo"`
		Ver  string  `json:"ver"`
		Upd  string  `json:"upd"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out) != nil || out.Echo == nil {
		return fmt.Errorf("answered without a heartbeat")
	}
	if *out.Echo != seq {
		return fmt.Errorf("answered beat %d instead of %d", *out.Echo, seq)
	}
	a.mu.Lock()
	if peer == a.beat.peer { // updstagger.go: is it installing, and on which version is it back
		a.beat.peerVer, a.beat.peerUpd, a.beat.peerAt = out.Ver, out.Upd, time.Now()
	}
	a.mu.Unlock()
	return nil
}

// hPeerHeartbeat answers a beat: it echoes the counter and notes gaps in it.
func (a *App) hPeerHeartbeat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seq *uint16 `json:"seq"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || in.Seq == nil {
		fail(w, 400, "bad request")
		return
	}
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	b := &a.beat
	if from == b.peer && !b.inAt.IsZero() && time.Since(b.inAt) < time.Minute {
		if gap := *in.Seq - b.inSeq - 1; gap > 0 && gap < 1000 { // uint16 arithmetic: wraps like the counter
			b.inGaps += int(gap)
		}
	}
	if from == b.peer {
		b.inSeq, b.inAt = *in.Seq, time.Now()
	}
	mine := b.seq
	a.mu.Unlock()
	upd, _ := updatingNow()
	writeJSON(w, 200, map[string]any{"echo": *in.Seq, "seq": mine, "ver": version, "upd": upd})
}

// hPeerBeatDown: the partner of a pair says the other one missed three heartbeats. This
// device checks it once itself, so a link broken only between the two does not move the
// whole cluster.
func (a *App) hPeerBeatDown(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil || in.ID == "" {
		fail(w, 400, "bad request")
		return
	}
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	known := a.recGet("node", in.ID) != nil && in.ID != a.node.NodeID
	a.mu.Unlock()
	if !known {
		writeJSON(w, 200, map[string]any{"ok": false})
		return
	}
	go func() {
		if err := a.sendBeat(in.ID, 0); err == nil {
			return // it answers this device: keep it
		}
		a.mu.Lock()
		if a.beat.downIDs == nil {
			a.beat.downIDs = map[string]time.Time{}
		}
		a.beat.downIDs[in.ID] = time.Now()
		fn, dn := a.nodeNameLocked(from), a.nodeNameLocked(in.ID)
		a.mu.Unlock()
		a.noteFail(in.ID, "POST", "/api/peer/heartbeat", fmt.Errorf("missed %d heartbeats from %s", beatMisses, fn))
		a.markReach(in.ID, false)
		logf("heartbeat: %s says %s missed %d heartbeats, and it does not answer here either; it counts as offline", fn, dn, beatMisses)
	}()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// beatJSONLocked: the heartbeat as this device sees it, for the apps; nil outside a pair.
// Caller holds a.mu.
func (a *App) beatJSONLocked() map[string]any {
	b := &a.beat
	if b.peer == "" {
		return nil
	}
	return map[string]any{"peer": b.peer, "peerName": a.nodeNameLocked(b.peer), "role": b.role, "seq": b.seq, "sent": b.sent,
		"misses": b.misses, "max": beatMisses, "every": int(beatEvery / time.Second), "down": b.down, "downAt": unixOr0(b.downAt),
		"lastOk": unixOr0(b.lastOK), "lastErr": b.lastErr, "inSeq": b.inSeq, "inAt": unixOr0(b.inAt), "inGaps": b.inGaps, "handovers": b.handovers}
}

// beatCheckLocked: the heartbeat line for the Secondary readiness list, when this device is in
// the pair. Caller holds a.mu.
func (a *App) beatCheckLocked() (level, text string) {
	b := &a.beat
	if b.peer == "" || b.sent == 0 {
		return "", ""
	}
	pn := a.nodeNameLocked(b.peer)
	ago := func(t time.Time) string { return time.Since(t).Round(time.Second).String() }
	switch {
	case b.down:
		return "bad", fmt.Sprintf("Heartbeat: %s missed %d beats in a row %s ago and counts as offline (%s)", pn, beatMisses, ago(b.downAt), b.lastErr)
	case b.misses > 0:
		return "warn", fmt.Sprintf("Heartbeat: %s missed %d of %d beats in a row (%s); at %d this device hands over", pn, b.misses, beatMisses, b.lastErr, beatMisses)
	case b.lastOK.IsZero():
		return "warn", "Heartbeat: waiting for the first answer from " + pn
	default:
		return "ok", fmt.Sprintf("Heartbeat: %s answers every %s (beat %d, last %s ago); %d misses in a row hand over", pn, beatEvery, b.seq, ago(b.lastOK), beatMisses)
	}
}

// nodeNameLocked: a device's name, or its ID. Caller holds a.mu.
func (a *App) nodeNameLocked(id string) string {
	if n := decode[NodeRec](a.recGet("node", id)); n != nil && n.Name != "" {
		return n.Name
	}
	return id
}
