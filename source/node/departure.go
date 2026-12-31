package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Departures (0.7.4). A device that is about to shut down, sleep, restart or stop its
// service says so to the others first, so they show "Shut down" or "Asleep" at once
// instead of guessing "asleep" a minute later. A device that goes quiet without a word
// is shown as "Status unknown".
//
// Sources: Action Tunnel's own power buttons; on Windows the service's Shutdown and
// Stop controls and the suspend power event (PBT_APMSUSPEND); on Linux SIGTERM while
// systemd is stopping the system, and SIGUSR1 from the system-sleep hook the .deb
// installs (/usr/lib/systemd/system-sleep/actiontunnel).

type departure struct {
	State string
	T     time.Time
}

const (
	// Keep the current Cluster Master reserved briefly after a planned restart/update
	// notice so a fast binary swap does not trigger a full failover.
	restartGraceFor      = 45 * time.Second
	restartFastReturnFor = 2 * time.Minute
)

var departs = struct {
	sync.Mutex
	m         map[string]departure
	restarted map[string]time.Time
}{m: map[string]departure{}, restarted: map[string]time.Time{}}

// stopWhy is what the service stop means: "shutdown", "restart" or "stopped" (default).
var stopWhy atomic.Value

func setStopWhy(s string) { stopWhy.Store(s) }
func getStopWhy() string {
	if v, _ := stopWhy.Load().(string); v != "" {
		return v
	}
	if v, _ := updatingNow(); v != "" {
		return "restart"
	}
	return "stopped"
}

// departSignal carries an operating-system notice (sleep) to the running App.
var departSignal = make(chan string, 4)

func signalDepart(state string) {
	select {
	case departSignal <- state:
	default:
	}
}

func (a *App) departLoop() {
	for s := range departSignal {
		a.announceDeparture(s, 1500*time.Millisecond)
	}
}

var lastDepartSent struct {
	sync.Mutex
	state string
	at    time.Time
}

// announceDeparture tells every online peer, in parallel, and waits at most `wait`.
func (a *App) announceDeparture(state string, wait time.Duration) {
	if !a.inSite() {
		return
	}
	lastDepartSent.Lock()
	if state == lastDepartSent.state && time.Since(lastDepartSent.at) < 5*time.Second {
		lastDepartSent.Unlock()
		return
	}
	lastDepartSent.state, lastDepartSent.at = state, time.Now()
	lastDepartSent.Unlock()
	peers := a.onlinePeers()
	if len(peers) == 0 {
		return
	}
	logf("telling %d device(s): %s", len(peers), state)
	b, _ := json.Marshal(map[string]string{"state": state})
	var wg sync.WaitGroup
	for _, p := range peers {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if resp, err := a.peerDo(p, "POST", "/api/peer/bye", bytes.NewReader(b), "", wait); err == nil {
				resp.Body.Close()
			}
		}(p)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait + 200*time.Millisecond):
	}
}

func (a *App) hPeerBye(w http.ResponseWriter, r *http.Request) {
	var in struct{ State string }
	if !readJSON(w, r, &in) {
		return
	}
	switch in.State {
	case "shutdown", "sleep", "restart", "stopped":
	default:
		fail(w, 400, "unknown state")
		return
	}
	from := r.Header.Get("X-AT-From")
	departs.Lock()
	prev, had := departs.m[from]
	dup := had && prev.State == in.State && time.Since(prev.T) < 5*time.Second
	departs.m[from] = departure{State: in.State, T: time.Now()}
	if in.State == "restart" {
		if departs.restarted == nil {
			departs.restarted = map[string]time.Time{}
		}
		departs.restarted[from] = time.Now()
	}
	departs.Unlock()
	if !dup {
		logf("%s says: %s", from, in.State)
	}
	okJSON(w)
}

// departedLocked: the device said it was leaving and has not been heard from since.
// Caller holds a.mu.
func (a *App) departedLocked(id string) (string, bool) {
	departs.Lock()
	d, ok := departs.m[id]
	departs.Unlock()
	if !ok {
		return "", false
	}
	// the bye itself counts as a sign of life; anything later than it means it is back
	if t, seen := a.online[id]; seen && t.After(d.T.Add(3*time.Second)) {
		departs.Lock()
		delete(departs.m, id)
		departs.Unlock()
		return "", false
	}
	return d.State, true
}

// restartingGraceLocked: the device announced a planned restart within restartGraceFor.
// Caller holds a.mu.
func (a *App) restartingGraceLocked(id string) bool {
	departs.Lock()
	d, ok := departs.m[id]
	departs.Unlock()
	return ok && d.State == "restart" && time.Since(d.T) < restartGraceFor
}

// restartedRecentlyLocked: the device announced a planned restart within restartFastReturnFor.
// Caller holds a.mu.
func (a *App) restartedRecentlyLocked(id string) bool {
	departs.Lock()
	t, ok := departs.restarted[id]
	departs.Unlock()
	return ok && time.Since(t) < restartFastReturnFor
}

// offState names why a device is offline for the apps: shutdown, sleep, restart,
// stopped, or "unknown" when it went quiet without saying. Caller holds a.mu.
func (a *App) offStateLocked(id string) string {
	if s, ok := a.departedLocked(id); ok {
		return s
	}
	return "unknown"
}

// offStateIf: "" while online. Caller holds a.mu.
func (a *App) offStateIf(id string) string {
	if a.isOnline(id) {
		return ""
	}
	return a.offStateLocked(id)
}

// systemStopping: on Linux, whether systemd is shutting the machine down.
func systemStopping() bool {
	out, _ := exec.Command("systemctl", "is-system-running").Output()
	return strings.TrimSpace(string(out)) == "stopping"
}
