package main

// ---------- following a wake-up (0.6.2) ----------
//
// Whoever sends the magic packet (an app through a device, a schedule, a transfer
// that needs a sleeping destination), the relay holder follows it: it watches for the
// device to come online for up to two minutes and then tells everyone how it went,
// as a notification ("SiX-PC is awake, woken by SiX-NAS" / "did not wake up"). The
// site list carries the attempt, so apps show "Waking…" next to the device, with no
// timer of their own that a phone in the background could run out.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type wakeTrack struct {
	By    string `json:"by"`    // who asked: a device, or "user on device"
	At    int64  `json:"at"`    // when the packet was sent
	State string `json:"state"` // waking, awake, failed
	Done  int64  `json:"done,omitempty"`
	// 0.10.0: how long this device usually takes to come online (seconds, 0 = not known yet)
	Avg int `json:"avg,omitempty"`
}

// ---------- how long a device takes to wake (0.10.0) ----------
//
// The relay holder times each wake-up it follows, from the packet to the device being
// online, and keeps the last wakeStatKeep times in a replicated "wakestat" record, so that
// every app can say "usually takes 25 seconds" and count down while it wakes.

type wakeStatRec struct {
	Secs []int `json:"secs"` // newest last
}

const wakeStatKeep = 10

// wakeAvgLocked: the average wake time of a device in seconds, 0 when never timed. Caller holds a.mu.
func (a *App) wakeAvgLocked(id string) int {
	st := decode[wakeStatRec](a.recGet("wakestat", id))
	if st == nil || len(st.Secs) == 0 {
		return 0
	}
	sum := 0
	for _, x := range st.Secs {
		sum += x
	}
	return (sum + len(st.Secs)/2) / len(st.Secs)
}

// wakeTimesLocked: the number of timed wake-ups. Caller holds a.mu.
func (a *App) wakeTimesLocked(id string) int {
	if st := decode[wakeStatRec](a.recGet("wakestat", id)); st != nil {
		return len(st.Secs)
	}
	return 0
}

// recordWake adds one timed wake-up.
func (a *App) recordWake(id string, secs int) {
	if secs < 1 || secs > int(wakeWait.Seconds()) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := decode[wakeStatRec](a.recGet("wakestat", id))
	if st == nil {
		st = &wakeStatRec{}
	}
	st.Secs = append(st.Secs, secs)
	if len(st.Secs) > wakeStatKeep {
		st.Secs = st.Secs[len(st.Secs)-wakeStatKeep:]
	}
	if err := a.recPut("wakestat", id, st, false, "", nil); err != nil {
		logf("wake time of %s not saved: %v", id, err)
	}
}

// validWakeStat: written by a device of the cluster, small, with sane times.
func (a *App) validWakeStat(r, prev *Record) error {
	if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
		return errors.New("unknown device")
	}
	if r.Del {
		return nil
	}
	st := decode[wakeStatRec](r)
	if st == nil || len(r.Data) > 512 || len(st.Secs) > wakeStatKeep {
		return errors.New("bad wake time record")
	}
	for _, x := range st.Secs {
		if x < 1 || x > int(wakeWait.Seconds()) {
			return errors.New("bad wake time")
		}
	}
	return nil
}

// wakeTypical: the sentence apps show when a wake-up is sent.
func wakeTypical(name string, avg, n int) string {
	if avg <= 0 {
		return name + " has not been timed yet; this wake-up will be."
	}
	w := "wake-ups"
	if n == 1 {
		w = "wake-up"
	}
	return fmt.Sprintf("%s typically takes about %s to respond (last %d %s).", name, secsText(avg), n, w)
}

func secsText(s int) string {
	if s < 90 {
		return fmt.Sprintf("%d seconds", s)
	}
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

var wakes = struct {
	sync.Mutex
	m map[string]*wakeTrack
}{m: map[string]*wakeTrack{}}

const wakeWait = 2 * time.Minute

// wakeState: the current or last attempt for a device (kept ten minutes).
func wakeState(id string) *wakeTrack {
	wakes.Lock()
	defer wakes.Unlock()
	t := wakes.m[id]
	if t == nil || (t.Done > 0 && time.Since(time.Unix(t.Done, 0)) > 10*time.Minute) {
		return nil
	}
	cp := *t
	return &cp
}

// trackWake records a wake-up sent by this device and makes the relay holder follow it.
func (a *App) trackWake(id, by string) {
	a.mu.Lock()
	if a.recGet("node", id) == nil {
		a.mu.Unlock()
		return // a wake-only device has no Action Tunnel to say it is up
	}
	holder, me := a.relayHolder(), a.node.NodeID
	a.mu.Unlock()
	a.followWake(id, by, time.Now().Unix())
	if holder != "" && holder != me {
		b, _ := json.Marshal(map[string]any{"id": id, "by": by})
		go func() {
			if resp, err := a.peerDo(holder, "POST", "/api/peer/waketrack", bytes.NewReader(b), "", 6*time.Second); err == nil {
				resp.Body.Close()
			}
		}()
	}
}

func (a *App) hPeerWakeTrack(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, By string }
	if !readJSON(w, r, &in) {
		return
	}
	a.followWake(in.ID, in.By, time.Now().Unix())
	okJSON(w)
}

// followWake watches one attempt here. Only the relay holder announces the result,
// so it is said once.
func (a *App) followWake(id, by string, at int64) {
	wakes.Lock()
	if t := wakes.m[id]; t != nil && t.State == "waking" {
		t.By, t.At = by, at // a repeated press: keep one watcher, restart its clock
		wakes.Unlock()
		return
	}
	t := &wakeTrack{By: by, At: at, State: "waking"}
	wakes.m[id] = t
	wakes.Unlock()
	a.mu.Lock()
	was := a.isOnline(id)
	t.Avg = a.wakeAvgLocked(id)
	a.mu.Unlock()
	sawOff := !was // only a device seen offline gives a wake time
	go func() {
		for {
			time.Sleep(3 * time.Second)
			a.mu.Lock()
			on, name, holder := a.isOnline(id) && !a.notAnswering(id), a.nameOf(id), a.relayHolder() == a.node.NodeID
			a.mu.Unlock()
			wakes.Lock()
			start, by := t.At, t.By
			wakes.Unlock()
			if on && !was || (on && time.Since(time.Unix(start, 0)) > 20*time.Second) {
				wakes.Lock()
				t.State, t.Done = "awake", time.Now().Unix()
				avg := t.Avg
				wakes.Unlock()
				took := int(time.Since(time.Unix(start, 0)).Round(time.Second).Seconds())
				if holder {
					usual := ""
					if sawOff && avg > 0 {
						usual = ", usually " + secsText(avg)
					}
					if sawOff {
						a.recordWake(id, took)
					}
					a.raiseFor(a.wakeUsers(id), "wake", name, name+" is awake", name+" woke up ("+wakeWho(by)+", after "+secsText(took)+usual+").", "info")
				}
				return
			}
			if !on {
				was, sawOff = false, true
			}
			if time.Since(time.Unix(start, 0)) > wakeWait {
				wakes.Lock()
				t.State, t.Done = "failed", time.Now().Unix()
				wakes.Unlock()
				if holder {
					a.raiseFor(a.wakeUsers(id), "wake", name, name+" did not wake up", name+" did not come online within 2 minutes of the wake-up ("+wakeWho(by)+
						"). Once it is on, open Monitor for it and press Check again beside Wake-on-LAN.", "warning")
				}
				return
			}
		}
	}()
}

func wakeWho(by string) string {
	if by == "" {
		return "wake-up sent"
	}
	return "sent by " + by
}

// nameOf: a device's or wake-only device's name. Caller holds a.mu.
func (a *App) nameOf(id string) string {
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		return n.Name
	}
	if t := a.wakeTargetOf(id); t != nil {
		return t.Name
	}
	return id
}

// wakeUsers: accounts that may wake the device hear how the wake-up went.
func (a *App) wakeUsers(id string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []string{}
	for _, r := range a.recList("user") {
		if u := decode[UserRec](r); u != nil && u.Status == "active" && (u.Master || u.can("power.wake", id)) {
			out = append(out, r.ID)
		}
	}
	return out
}
