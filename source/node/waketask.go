package main

// ---------- wake, then do something (after 1.0.7) ----------
//
// "Wake › Install" and "Wake › Index" used to run in the app that was pressed: it waited for
// the device, then sent the next command. An app that closed or restarted in that wait (the
// PC it ran on installing its own update) dropped the rest, and the woken device just sat
// there. Now a device runs the steps: the Cluster Master, or the device the app is connected
// to when the Cluster Master cannot take it. The steps are saved, so they go on after a
// restart of that device, the woken device is held awake meanwhile, and whoever asked hears
// about a step that fails.
//
// The person's authority travels as ordinary signed requests made in advance, one for each
// call the steps need, each for that one device and path and good for wakeTaskLife. A device
// that still runs the older version (the one being updated) accepts them as it is.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wakeTaskLife  = 90 * time.Minute // a task older than this is given up
	keepWokenFor  = 150              // seconds one keep-awake request lasts
	keepWokenBeat = 45 * time.Second
)

type wakeTask struct {
	ID    string `json:"id"`
	Node  string `json:"node"`
	Name  string `json:"name"`
	Kind  string `json:"kind"` // install, index
	Sleep bool   `json:"sleep"`
	User  string `json:"user"`
	By    string `json:"by"` // "user through device", for the wake notification
	IP    string `json:"ip,omitempty"`
	At    int64  `json:"at"`
	// Target: the version being installed, once the device took the command. A restart of
	// this device then only waits for it instead of sending the command again.
	Target    string            `json:"target,omitempty"`
	SelfSleep bool              `json:"selfSleep,omitempty"` // the device puts itself to sleep after the restart
	Waits     bool              `json:"waits,omitempty"`     // it waits for the other Cluster Master first
	Asserts   map[string]string `json:"asserts"`             // "METHOD /path" -> signed request
}

var wakeTasks = struct {
	sync.Mutex
	m map[string]*wakeTask // by device
}{m: map[string]*wakeTask{}}

// wakeTaskCalls: what each kind of task asks the woken device.
func wakeTaskCalls(kind string, sleep bool) []string {
	var c []string
	switch kind {
	case "install":
		c = []string{"GET /api/update/check", "POST /api/update/apply"}
	case "index":
		c = []string{"POST /api/index/refresh"}
	}
	if sleep {
		c = append(c, "POST /api/power")
	}
	return c
}

// hWakeTask: an app asks to wake a sleeping device and then install or index, and
// optionally put it back to sleep. The app may close as soon as this answers.
func (a *App) hWakeTask(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID, Kind string
		Sleep    bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	perm := map[string]string{"install": "devices.config", "index": "files.read"}[in.Kind]
	if perm == "" {
		fail(w, 400, "unknown task")
		return
	}
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", in.ID))
	ok := c.U.can("power.wake", in.ID) && c.U.can(perm, in.ID) && (!in.Sleep || c.U.can("power.sleep", in.ID)) &&
		(len(c.Scope) == 0 || scopeHas(c.Scope, "power:"+in.ID))
	holder, me, myName := a.relayHolder(), a.node.NodeID, a.node.Name
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account does not have permission to do this on that device")
		return
	}
	if n == nil || in.ID == me {
		fail(w, 400, "that device cannot be woken for this")
		return
	}
	t := &wakeTask{ID: randHex(6), Node: in.ID, Name: n.Name, Kind: in.Kind, Sleep: in.Sleep,
		User: c.Name, By: c.Name + " through " + myName, IP: c.IP, At: time.Now().Unix(), Asserts: map[string]string{}}
	for _, call := range wakeTaskCalls(in.Kind, in.Sleep) {
		m, p, _ := strings.Cut(call, " ")
		as, err := a.userAssertFor(c, in.ID, m, p, wakeTaskLife)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		t.Asserts[call] = as
	}
	a.auditLog(c, "power.waketask", n.Name+" ("+in.Kind+")", true)
	runner := myName
	handed := false
	if holder != "" && holder != me && holder != in.ID {
		b, _ := json.Marshal(t)
		if resp, err := a.peerDo(holder, "POST", "/api/peer/waketask", bytes.NewReader(b), "", 6*time.Second); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 { // an older Cluster Master has no such call: run it here
				handed = true
				a.mu.Lock()
				runner = a.nameOf(holder)
				a.mu.Unlock()
			}
		}
	}
	if !handed {
		if err := a.startWakeTask(t); err != nil {
			fail(w, 409, err.Error())
			return
		}
	}
	what := "install the update on " + n.Name
	if in.Kind == "index" {
		what = "update the index of " + n.Name
	}
	msg := runner + " will wake and " + what
	if in.Sleep {
		msg += ", then put it back to sleep"
	}
	writeJSON(w, 200, map[string]any{"ok": true, "runner": runner, "message": msg + ". You can close the app."})
}

// hPeerWakeTask: another device hands the Cluster Master a task.
func (a *App) hPeerWakeTask(w http.ResponseWriter, r *http.Request) {
	var t wakeTask
	if !readJSON(w, r, &t) {
		return
	}
	a.mu.Lock()
	n, u := decode[NodeRec](a.recGet("node", t.Node)), a.userRec(t.User)
	me := a.node.NodeID
	a.mu.Unlock()
	if n == nil || t.Node == me || u == nil || u.Status != "active" || len(wakeTaskCalls(t.Kind, false)) == 0 {
		fail(w, 400, "bad task")
		return
	}
	t.Name, t.Target = n.Name, ""
	if err := a.startWakeTask(&t); err != nil {
		fail(w, 409, err.Error())
		return
	}
	okJSON(w)
}

func (a *App) startWakeTask(t *wakeTask) error {
	wakeTasks.Lock()
	defer wakeTasks.Unlock()
	if old := wakeTasks.m[t.Node]; old != nil {
		return fmt.Errorf("%s is already being woken to %s; wait for that to finish", old.Name, old.Kind)
	}
	wakeTasks.m[t.Node] = t
	a.saveWakeTasksLocked()
	go a.runWakeTask(t)
	return nil
}

func (a *App) saveWakeTasksLocked() {
	out := []*wakeTask{}
	for _, t := range wakeTasks.m {
		out = append(out, t)
	}
	a.vault.Save("waketasks.dat", out)
}

// resumeWakeTasks picks up, after a restart, what was still going on.
func (a *App) resumeWakeTasks() {
	var saved []*wakeTask
	if a.vault.Load("waketasks.dat", &saved) != nil || len(saved) == 0 {
		return
	}
	time.Sleep(30 * time.Second) // the network and the other devices come first
	for _, t := range saved {
		if time.Since(time.Unix(t.At, 0)) > wakeTaskLife {
			a.tellWakeTask(t, "warning", t.Name+": not finished", "Waking "+t.Name+" to "+t.Kind+" was interrupted and is too old to go on with.")
			continue
		}
		logf("wake task: going on with %s for %s after a restart", t.Kind, t.Name)
		if err := a.startWakeTask(t); err != nil {
			logf("wake task: %v", err)
		}
	}
}

func (a *App) tellWakeTask(t *wakeTask, level, title, body string) {
	logf("wake task: %s", body)
	a.raiseFor([]string{t.User}, "wake", t.Name, title, body, level)
}

// wakeDev: what running a task needs from the outside, so the steps can be tested.
type wakeDev interface {
	wake() error
	version() (string, bool) // the version it runs, false while it does not answer
	call(method, path string, body []byte, timeout time.Duration) (map[string]any, error)
	pause(time.Duration) bool // false when this device is stopping
}

func (a *App) runWakeTask(t *wakeTask) {
	stop := make(chan struct{})
	go a.keepWoken(t.Node, stop)
	var once sync.Once
	release := func() { once.Do(func() { close(stop) }) }
	level, title, body, done := runWakeSteps(a.peerWakeDev(t), t, release, func() {
		wakeTasks.Lock()
		a.saveWakeTasksLocked()
		wakeTasks.Unlock()
	}, a.wakeLimit(t.Node))
	release()
	if !done {
		return // this device is stopping: the task stays saved
	}
	wakeTasks.Lock()
	delete(wakeTasks.m, t.Node)
	a.saveWakeTasksLocked()
	wakeTasks.Unlock()
	if title != "" {
		a.tellWakeTask(t, level, title, body)
	}
}

// wakeLimit: how long to wait for this device to answer, from its own wake times.
func (a *App) wakeLimit(id string) time.Duration {
	a.mu.Lock()
	avg := a.wakeAvgLocked(id)
	a.mu.Unlock()
	return max(5*time.Minute, time.Duration(2*avg+60)*time.Second)
}

// runWakeSteps wakes the device, installs or indexes, and puts it back to sleep if asked.
// It returns what to tell the person ("" title: nothing, the device's own notes say it),
// and done=false when it was interrupted and should be taken up again.
func runWakeSteps(d wakeDev, t *wakeTask, release func(), save func(), limit time.Duration) (level, title, body string, done bool) {
	const poll = 5 * time.Second
	// waitFor tries f until it succeeds or the time is up; ok=false, stopped=true when stopping.
	waitFor := func(total, every time.Duration, f func() bool) (ok, stopped bool) {
		for spent := time.Duration(0); ; spent += every {
			if f() {
				return true, false
			}
			if spent >= total {
				return false, false
			}
			if !d.pause(every) {
				return false, true
			}
		}
	}
	sleep := func() error {
		release() // no more holding it awake
		_, err := d.call("POST", "/api/power", []byte(`{"action":"sleep"}`), 30*time.Second)
		return err
	}
	// failed: say why, and put it back to sleep if that was asked for.
	failed := func(why string) (string, string, string, bool) {
		if t.Sleep {
			if err := sleep(); err != nil {
				why += " It could not be put back to sleep: " + err.Error() + "."
			} else {
				why += " It was put back to sleep."
			}
		}
		return "warning", t.Name + ": " + map[string]string{"install": "update not installed", "index": "index not updated"}[t.Kind], why, true
	}

	if t.Target == "" {
		if _, up := d.version(); !up {
			if err := d.wake(); err != nil {
				return "warning", t.Name + " did not wake up", "The wake-up for " + t.Name + " could not be sent: " + err.Error(), true
			}
		}
	}
	ok, stopped := waitFor(limit, poll, func() bool { _, up := d.version(); return up })
	if stopped {
		return "", "", "", false
	}
	if !ok {
		return "warning", t.Name + " did not wake up", fmt.Sprintf("%s did not answer within %d minutes, so nothing was done.", t.Name, int(limit/time.Minute)), true
	}

	if t.Kind == "index" {
		var res map[string]any
		var err error
		ok, stopped = waitFor(time.Minute, 10*time.Second, func() bool {
			res, err = d.call("POST", "/api/index/refresh", []byte("{}"), 20*time.Minute)
			return err == nil
		})
		if stopped {
			return "", "", "", false
		}
		if !ok {
			return failed("Updating the index of " + t.Name + " failed: " + err.Error() + ".")
		}
		n, _ := res["entries"].(float64)
		msg := fmt.Sprintf("%s indexed: %d items.", t.Name, int(n))
		if t.Sleep {
			if err := sleep(); err != nil {
				return "warning", t.Name + " is still awake", msg + " It could not be put back to sleep: " + err.Error(), true
			}
			msg += " It is going back to sleep."
		}
		return "info", t.Name + " indexed", msg, true
	}

	if t.Target == "" {
		// ask until the update server answers: a PC that just woke may have no internet yet
		var chk map[string]any
		lastErr := ""
		ok, stopped = waitFor(3*time.Minute, 10*time.Second, func() bool {
			c, err := d.call("GET", "/api/update/check", nil, 40*time.Second)
			if err != nil {
				lastErr = err.Error()
				return false
			}
			avail, _ := c["available"].(bool)
			if e, _ := c["error"].(string); e != "" && !avail {
				lastErr = e
				return false
			}
			chk = c
			return true
		})
		if stopped {
			return "", "", "", false
		}
		if !ok {
			return failed(t.Name + " is awake but could not check for the update: " + lastErr + ".")
		}
		if avail, _ := chk["available"].(bool); !avail {
			cur, _ := chk["current"].(string)
			msg := t.Name + " already runs " + cur + ", the newest version."
			if t.Sleep {
				if err := sleep(); err != nil {
					return "warning", t.Name + " is still awake", msg + " It could not be put back to sleep: " + err.Error(), true
				}
				msg += " It is going back to sleep."
			}
			return "info", t.Name + " is up to date", msg, true
		}
		body, _ := json.Marshal(map[string]any{"sleepAfter": t.Sleep})
		var res map[string]any
		var err error
		ok, stopped = waitFor(30*time.Second, 10*time.Second, func() bool {
			res, err = d.call("POST", "/api/update/apply", body, 16*time.Minute)
			return err == nil || strings.Contains(err.Error(), "already installing")
		})
		if stopped {
			return "", "", "", false
		}
		if !ok {
			return failed("Installing on " + t.Name + " failed: " + err.Error() + ".")
		}
		t.Target, _ = res["version"].(string)
		if t.Target == "" {
			t.Target, _ = chk["latest"].(string)
		}
		sa, _ := res["sleepAfter"].(bool)
		t.SelfSleep = sa && t.Sleep && err == nil
		w, _ := res["waiting"].(string)
		t.Waits = w != ""
		save()
	}

	wait := 10 * time.Minute
	if t.Waits {
		wait = stagWaitMax + 10*time.Minute
	}
	ok, stopped = waitFor(wait, poll, func() bool {
		v, up := d.version()
		return up && (v == t.Target || newerVersion(v, t.Target))
	})
	if stopped {
		return "", "", "", false
	}
	if !ok {
		// it may still be installing: leave it awake
		return "warning", t.Name + ": update not confirmed",
			fmt.Sprintf("%s did not come back on %s within %d minutes, so it was left as it is.", t.Name, t.Target, int(wait/time.Minute)), true
	}
	if t.Sleep && !t.SelfSleep {
		if !d.pause(5 * time.Second) {
			return "", "", "", false
		}
		if err := sleep(); err != nil {
			return "warning", t.Name + " is still awake", t.Name + " runs " + t.Target + " but could not be put back to sleep: " + err.Error(), true
		}
	}
	return "", "", "", true // the device's own "Updated to …" note says it
}

// ---------- the real device behind a task ----------

type peerWake struct {
	a *App
	t *wakeTask
}

func (a *App) peerWakeDev(t *wakeTask) wakeDev { return &peerWake{a, t} }

func (p *peerWake) wake() error {
	_, err := p.a.wakeNode(p.t.Node)
	if err == nil {
		p.a.trackWake(p.t.Node, p.t.By)
	}
	return err
}

func (p *peerWake) version() (string, bool) {
	resp, err := p.a.peerDo(p.t.Node, "GET", "/api/status", nil, "", 4*time.Second)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var st struct{ Version, Node string }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&st) != nil || st.Node != p.t.Node {
		return "", false // another device at a stale address does not count
	}
	return st.Version, true
}

func (p *peerWake) call(method, path string, body []byte, timeout time.Duration) (map[string]any, error) {
	cl, addr, err := p.a.peerClient(p.t.Node, timeout)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, "https://"+addr+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	p.a.signPeer(req)
	req.Header.Set("X-AT-Assert", p.t.Asserts[method+" "+path])
	req.Header.Set("X-AT-Client", p.t.IP)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("X-AT-Responder"); got != "" && got != p.t.Node {
		return nil, errors.New("another cluster device answered at its address")
	}
	out := map[string]any{}
	derr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != 200 {
		if e, _ := out["error"].(string); e != "" {
			return nil, errors.New(e)
		}
		return nil, fmt.Errorf("the device answered %s", resp.Status)
	}
	return out, derr
}

func (p *peerWake) pause(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-p.a.stopCh:
		return false
	}
}

// ---------- holding a woken device awake ----------
//
// Windows goes back to sleep about two minutes after a wake-up over the network unless a
// program asks it to stay up. Whoever woke a device to use it keeps asking it to.

// keepWoken asks a device to stay awake until stop is closed. A device that is still asleep
// does not answer and a version without this answers 404; both are tried again.
func (a *App) keepWoken(id string, stop <-chan struct{}) {
	body := fmt.Sprintf(`{"sec":%d}`, keepWokenFor)
	every := 5 * time.Second // until it first takes it
	for {
		if resp, err := a.peerDo(id, "POST", "/api/peer/keepawake", strings.NewReader(body), "", 4*time.Second); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				every = keepWokenBeat
			}
		}
		select {
		case <-time.After(every):
		case <-stop:
			return
		case <-a.stopCh:
			return
		}
	}
}

func (a *App) hPeerKeepAwake(w http.ResponseWriter, r *http.Request) {
	var in struct{ Sec int }
	if !readJSON(w, r, &in) {
		return
	}
	a.holdFor(time.Duration(min(max(in.Sec, 0), 300)) * time.Second)
	okJSON(w)
}

// holdFor keeps this device awake for a while. Wall-clock time, so that time spent asleep
// counts: a hold does not outlive a sleep.
func (a *App) holdFor(d time.Duration) {
	until := time.Now().Add(d).Unix()
	a.power.mu.Lock()
	first := a.power.awakeUntil < time.Now().Unix()
	if until > a.power.awakeUntil {
		a.power.awakeUntil = until
	}
	a.power.mu.Unlock()
	if first {
		select {
		case a.power.awakeKick <- struct{}{}:
		default:
		}
	}
}

// dropHold ends such a hold: the device was told to sleep.
func (a *App) dropHold() {
	a.power.mu.Lock()
	a.power.awakeUntil = 0
	a.power.mu.Unlock()
}
