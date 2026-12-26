package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- power actions ----------

type PendingPower struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	At     int64  `json:"at,omitempty"`
	When   string `json:"when,omitempty"` // "", transfers
	By     string `json:"by"`
	Force  bool   `json:"force"`
	// 0.7.0: where it stands, for the app that asked: "delay" (until At), "transfers"
	// (waiting for copies), "countdown" (shown on the PC until Until), "message" (the person
	// at the PC is writing an answer), "running"
	Stage  string `json:"stage,omitempty"`
	Until  int64  `json:"until,omitempty"`
	Client string `json:"client,omitempty"` // the app window that asked (its popups)
}

// PowerOutcome: how the last power action ended (0.7.0), so the app that asked can say so.
type PowerOutcome struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	State  string `json:"state"` // done, cancelled, failed, ignored
	Msg    string `json:"msg,omitempty"`
	By     string `json:"by,omitempty"`
	Client string `json:"client,omitempty"`
	T      int64  `json:"t"`
	// 0.10.0: a sleep the device did not follow (state "ignored"): what kept it awake
	Holders []SleepHolder `json:"holders,omitempty"`
}

type PowerState struct {
	mu      sync.Mutex
	pending *PendingPower
	last    *PowerOutcome
	cancel  chan struct{}
	holds   int
	// held awake for someone who woke this device (waketask.go)
	awakeUntil int64
	awakeKick  chan struct{}
	ignored    *SleepIgnored // the last sleep request that was not followed (sleepblock.go)
	// the person at the PC started writing a message (pause) or closed the window after it (go)
	pause, goNow chan struct{}
}

func powerPerm(action string) string {
	switch action {
	case "sleep", "hibernate":
		return "power.sleep"
	case "shutdown", "restart":
		return "power.restart"
	case "lock", "signout", "displayoff":
		return "power.lock"
	}
	return ""
}

func (a *App) hPower(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Action string
		Delay  int
		When   string
		Force  bool
		Client string
		Close  []string // 0.10.0: apps an admin closes first, so the sleep is not held off
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	allowed := false
	if in.Action == "cancel" {
		allowed = c.U.can("power.sleep", a.node.NodeID) || c.U.can("power.restart", a.node.NodeID)
	} else if p := powerPerm(in.Action); p != "" {
		allowed = c.U.can(p, a.node.NodeID) && (len(c.Scope) == 0 || scopeHas(c.Scope, "power:"+a.node.NodeID))
	}
	kind := a.node.Kind
	a.mu.Unlock()
	if !allowed {
		fail(w, 403, "your account may not do this")
		return
	}
	if kind == "agent" && in.Action != "cancel" && !hasCap("power") {
		fail(w, 400, "the always-on agent has no power controls")
		return
	}
	if in.Action == "cancel" {
		a.power.mu.Lock()
		if a.power.cancel != nil {
			close(a.power.cancel)
			a.power.cancel = nil
		}
		if pp := a.power.pending; pp != nil {
			a.power.last = &PowerOutcome{ID: pp.ID, Action: pp.Action, State: "cancelled", Msg: "cancelled by " + c.Name, By: pp.By, Client: pp.Client, T: time.Now().Unix()}
		}
		a.power.pending = nil
		a.power.mu.Unlock()
		a.sharePrompt()
		cancelPower()
		a.helper.add(HelperCmd{Type: "warn-cancel"})
		a.auditLog(c, "power.cancel", "", true)
		okJSON(w)
		return
	}
	if in.Action == "sleep" || in.Action == "hibernate" || in.Action == "shutdown" {
		a.dropHold()
	}
	if len(in.Close) > 0 && (in.Action == "sleep" || in.Action == "hibernate") {
		closed, err := a.closeSleepHolders(c, in.Close)
		if err != nil {
			fail(w, 403, err.Error())
			return
		}
		if len(closed) > 0 {
			in.Force = true // asked to sleep now: no countdown on the PC
		}
	}
	if len(in.Client) > 40 {
		in.Client = in.Client[:40]
	}
	if (in.Action == "sleep" || in.Action == "hibernate") && in.Delay <= 0 && in.When == "" {
		if hs := sleepBlockers(a.sleepHolders()); len(hs) > 0 {
			out := a.recordSleepBlocked(in.Action, c.Name, in.Client, hs, false)
			a.auditLog(c, "power."+in.Action, "blocked: "+out.Msg, false)
			writeJSON(w, 409, map[string]any{"error": out.Msg, "holders": hs, "why": out.Msg})
			return
		}
	}
	pp := &PendingPower{ID: randHex(4), Action: in.Action, When: in.When, By: c.Name, Force: in.Force, Client: in.Client, Stage: "delay"}
	if in.Delay > 0 {
		pp.At = time.Now().Add(time.Duration(in.Delay) * time.Second).Unix()
	}
	if in.When == "transfers" {
		pp.Stage = "transfers"
	}
	a.power.mu.Lock()
	if a.power.cancel != nil {
		close(a.power.cancel)
	}
	ch := make(chan struct{})
	a.power.cancel, a.power.pending = ch, pp
	a.power.mu.Unlock()
	a.auditLog(c, "power."+in.Action, fmt.Sprintf("delay=%ds when=%s force=%v", in.Delay, in.When, in.Force), true)
	writeJSON(w, 200, map[string]any{"ok": true, "pending": pp})
	go a.runPower(pp, ch, time.Duration(in.Delay)*time.Second)
}

// stage records where a pending action stands (for GET /api/power).
func (a *App) stage(pp *PendingPower, st string, until int64) {
	a.power.mu.Lock()
	pp.Stage, pp.Until = st, until
	a.power.mu.Unlock()
	a.sharePrompt()
}

// hPowerState: the pending power action on this device and how the last one ended (0.7.0).
func (a *App) hPowerState(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.power.mu.Lock()
	var p *PendingPower
	if a.power.pending != nil {
		cp := *a.power.pending
		p = &cp
	}
	var l *PowerOutcome
	if a.power.last != nil {
		cp := *a.power.last
		l = &cp
	}
	a.power.mu.Unlock()
	writeJSON(w, 200, map[string]any{"pending": p, "last": l, "now": time.Now().Unix()})
}

func (a *App) runPower(pp *PendingPower, cancel chan struct{}, delay time.Duration) {
	if pp.When == "transfers" {
		a.stage(pp, "transfers", 0)
		for a.jobs.active() > 0 {
			select {
			case <-cancel:
				return
			case <-time.After(10 * time.Second):
			}
		}
	}
	a.stage(pp, "delay", time.Now().Add(delay).Unix())
	select {
	case <-cancel:
		return
	case <-time.After(delay + 700*time.Millisecond):
	}
	a.mu.Lock()
	warn := a.node.WarnSec
	a.mu.Unlock()
	if pp.Force {
		warn = 0
	}
	// a signed-in user sees a countdown they can cancel
	// every power action (0.6.3: restart and shut down too); the person at the PC can cancel, with a message back
	if warn > 0 && (pp.Action == "sleep" || pp.Action == "hibernate" || pp.Action == "signout" || pp.Action == "restart" || pp.Action == "shutdown") && a.helper.connected() {
		a.power.mu.Lock()
		pause, goNow := make(chan struct{}, 1), make(chan struct{}, 1)
		a.power.pause, a.power.goNow = pause, goNow
		a.power.mu.Unlock()
		a.helper.add(HelperCmd{Type: "warn", Action: pp.Action, Seconds: warn, Text: pp.By + " asked this PC to " + pp.Action})
		a.stage(pp, "countdown", time.Now().Add(time.Duration(warn)*time.Second).Unix())
		deadline := time.NewTimer(time.Duration(warn) * time.Second)
	wait:
		for {
			select {
			case <-cancel:
				deadline.Stop()
				return
			case <-pause:
				// someone is writing a message at the PC: wait for it, up to five minutes
				deadline.Reset(5 * time.Minute)
				a.stage(pp, "message", time.Now().Add(5*time.Minute).Unix())
			case <-goNow:
				deadline.Stop()
				break wait
			case <-deadline.C:
				break wait
			}
		}
		warn = 0
	}
	a.power.mu.Lock()
	if a.power.pending != pp {
		a.power.mu.Unlock()
		return
	}
	a.power.pending, a.power.cancel = nil, nil
	out := &PowerOutcome{ID: pp.ID, Action: pp.Action, State: "done", By: pp.By, Client: pp.Client, T: time.Now().Unix()}
	a.power.last = out
	a.power.mu.Unlock()
	a.sharePrompt()
	var err error
	switch pp.Action {
	case "lock", "displayoff":
		if runtime.GOOS == "windows" {
			if !a.helper.connected() {
				err = errors.New("nobody is signed in to the desktop, or the tray app is not running")
			} else {
				a.helper.add(HelperCmd{Type: pp.Action})
			}
		} else {
			err = powerAction(pp.Action, 0, pp.Force)
		}
	default:
		if pp.Action == "shutdown" || pp.Action == "restart" {
			a.jobs.saveNow()
			a.met.saveHistory()
		}
		switch pp.Action { // tell the others what is coming (0.7.4)
		case "shutdown", "restart":
			setStopWhy(pp.Action)
			a.announceDeparture(pp.Action, 1500*time.Millisecond)
		case "sleep", "hibernate":
			if hs := sleepBlockers(a.sleepHolders()); len(hs) > 0 {
				blocked := a.recordSleepBlocked(pp.Action, pp.By, pp.Client, hs, true)
				a.power.mu.Lock()
				blocked.ID = out.ID
				a.power.last = blocked
				a.power.mu.Unlock()
				return
			}
			a.announceDeparture("sleep", 1500*time.Millisecond)
			go a.watchSleep(out)
		}
		err = powerAction(pp.Action, warn, pp.Force)
		if err == nil && runtime.GOOS == "windows" && (pp.Action == "shutdown" || pp.Action == "restart") {
			go a.watchShutdown(out)
		}
	}
	if err != nil {
		a.power.mu.Lock()
		out.State, out.Msg = "failed", err.Error()
		a.power.mu.Unlock()
		logf("power action %s failed: %v", pp.Action, err)
		a.logPower(PowerLogEntry{Action: pp.Action, Result: "failed", By: pp.By, Msg: err.Error()})
		a.raise("power_failed", "", "Power action failed", fmt.Sprintf("%s on %s: %v", pp.Action, a.node.Name, err), "warning")
	}
}

func (a *App) powerView() any {
	a.power.mu.Lock()
	defer a.power.mu.Unlock()
	return a.power.pending
}

func scopeHas(sc []string, s string) bool {
	for _, x := range sc {
		if x == s {
			return true
		}
	}
	return false
}

func hasCap(c string) bool {
	for _, x := range caps(app.node.Kind) {
		if x == c {
			return true
		}
	}
	return false
}

// keepAwakeLoop holds the system awake while transfers or scheduled jobs run.
func (a *App) keepAwakeLoop() {
	held := false
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.power.awakeKick:
		case <-a.stopCh:
			if held {
				keepAwake(false)
			}
			return
		}
		a.mu.Lock()
		want := !a.node.KeepAwakeOff
		a.mu.Unlock()
		a.power.mu.Lock()
		h := a.power.holds
		woken := a.power.awakeUntil >= time.Now().Unix()
		a.power.mu.Unlock()
		need := woken || want && (a.jobs.active() > 0 || h > 0)
		if need != held {
			keepAwake(need)
			held = need
		}
	}
}

func (a *App) hold(on bool) {
	a.power.mu.Lock()
	if on {
		a.power.holds++
	} else if a.power.holds > 0 {
		a.power.holds--
	}
	a.power.mu.Unlock()
}

// ---------- Wake-on-LAN ----------

func magicPacket(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 {
		return nil, errors.New("invalid MAC address")
	}
	pkt := bytes.Repeat([]byte{0xFF}, 6)
	for i := 0; i < 16; i++ {
		pkt = append(pkt, hw...)
	}
	return pkt, nil
}

func sendWake(mac, bcast string, port, repeat int) error {
	pkt, err := magicPacket(mac)
	if err != nil {
		return err
	}
	targets := map[string]bool{"255.255.255.255": true}
	if net.ParseIP(bcast) != nil {
		targets[bcast] = true
	}
	for _, i := range localNets() {
		targets[i.Bcast] = true
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return err
	}
	defer c.Close()
	noteWakeSent(mac)
	sent := 0
	if repeat < 1 {
		repeat = 1
	}
	ports := []int{9, 7}
	if port != 0 && port != 9 && port != 7 {
		ports = append(ports, port)
	}
	for k := 0; k < repeat; k++ {
		for t := range targets {
			for _, p := range ports {
				if _, err := c.WriteToUDP(pkt, &net.UDPAddr{IP: net.ParseIP(t), Port: p}); err == nil {
					sent++
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sent == 0 {
		return errors.New("could not send the wake packet on any network")
	}
	return nil
}

func sendWakeTo(mac, hostport string) error {
	pkt, err := magicPacket(mac)
	if err != nil {
		return err
	}
	c, err := net.Dial("udp", hostport)
	if err != nil {
		return err
	}
	defer c.Close()
	noteWakeSent(mac)
	for i := 0; i < 3; i++ {
		c.Write(pkt)
	}
	return nil
}

type wakeTarget struct {
	Name   string
	MACs   []string
	Bcasts []string
}

// wakeTargetOf resolves a node or manual device. Caller holds a.mu.
func (a *App) wakeTargetOf(id string) *wakeTarget {
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		t := &wakeTarget{Name: n.Name}
		for _, x := range n.WakeMACs {
			t.MACs = append(t.MACs, x.MAC)
			t.Bcasts = append(t.Bcasts, x.Bcast)
		}
		if len(t.MACs) > 0 {
			return t
		}
		for _, x := range n.Nets {
			t.MACs = append(t.MACs, x.MAC)
			t.Bcasts = append(t.Bcasts, x.Bcast)
		}
		return t
	}
	if d := decode[WakeDevRec](a.recGet("wakedev", id)); d != nil {
		return &wakeTarget{Name: d.Name, MACs: []string{d.MAC}, Bcasts: []string{d.Broadcast}}
	}
	return nil
}

// wakeNode sends wake packets from this node, from every awake peer, and through the router forward.
func (a *App) wakeNode(id string) ([]string, error) {
	a.mu.Lock()
	t := a.wakeTargetOf(id)
	st := a.settings()
	port, rep, self := a.node.WakePort, a.node.WakeRepeat, a.node.Name
	a.mu.Unlock()
	if t == nil || len(t.MACs) == 0 {
		return nil, errors.New("no MAC address is known for that device")
	}
	senders := []string{}
	for i, m := range t.MACs {
		if sendWake(m, t.Bcasts[i], port, rep) == nil && (len(senders) == 0 || senders[0] != self) {
			senders = append([]string{self}, senders...)
		}
	}
	body, _ := json.Marshal(map[string]any{"macs": t.MACs, "bcasts": t.Bcasts})
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, p := range a.onlinePeers() {
		if p == id {
			continue
		}
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			resp, err := a.peerDo(p, "POST", "/api/peer/wake", bytes.NewReader(body), "", 6*time.Second)
			if err == nil {
				var out struct{ Name string }
				json.NewDecoder(resp.Body).Decode(&out)
				resp.Body.Close()
				if resp.StatusCode == 200 {
					mu.Lock()
					senders = append(senders, out.Name)
					mu.Unlock()
				}
			}
		}(p)
	}
	wg.Wait()
	if st.RouterWake != "" {
		for _, m := range t.MACs {
			if sendWakeTo(m, st.RouterWake) == nil {
				senders = append(senders, "router forward ("+st.RouterWake+")")
				break
			}
		}
	}
	return senders, nil
}

func (a *App) hWake(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	ok := c.U.can("power.wake", in.ID) && (len(c.Scope) == 0 || scopeHas(c.Scope, "power:"+in.ID))
	t := a.wakeTargetOf(in.ID)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account may not wake this device")
		return
	}
	if t == nil {
		fail(w, 404, "device not found")
		return
	}
	a.mu.Lock()
	off := false
	if n := decode[NodeRec](a.recGet("node", in.ID)); n != nil {
		off = n.NoWake
	}
	a.mu.Unlock()
	if off {
		fail(w, 409, t.Name+" has wake-on-LAN turned off (Settings > Power and wake on that device)")
		return
	}
	senders, err := a.wakeNode(in.ID)
	a.auditLog(c, "power.wake", t.Name, err == nil)
	if err == nil {
		a.mu.Lock()
		me := a.node.Name
		a.mu.Unlock()
		a.trackWake(in.ID, c.Name+" through "+me)
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.mu.Lock()
	avg, n := a.wakeAvgLocked(in.ID), a.wakeTimesLocked(in.ID)
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "senders": senders, "avg": avg, "times": n, "typical": wakeTypical(t.Name, avg, n)})
}

func (a *App) hPeerWake(w http.ResponseWriter, r *http.Request) {
	var in struct{ MACs, Bcasts []string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	port, rep, name := a.node.WakePort, a.node.WakeRepeat, a.node.Name
	a.mu.Unlock()
	sent := false
	for i, m := range in.MACs {
		b := ""
		if i < len(in.Bcasts) {
			b = in.Bcasts[i]
		}
		if sendWake(m, b, port, rep) == nil {
			sent = true
		}
	}
	if !sent {
		fail(w, 500, "could not send")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "name": name})
}

// waitOnline waits for a node to answer after a wake.
func (a *App) waitOnline(id string, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		a.mu.Lock()
		on := a.isOnline(id)
		a.mu.Unlock()
		if on {
			return true
		}
		if resp, err := a.peerDo(id, "GET", "/api/status", nil, "", 3*time.Second); err == nil {
			resp.Body.Close()
			return true
		}
		time.Sleep(5 * time.Second)
	}
	return false
}

// ---------- Wake-on-LAN readiness ----------

type WolAdapter struct {
	Name     string `json:"name"`
	MAC      string `json:"mac"`
	Wired    bool   `json:"wired"`
	Magic    string `json:"magic"`     // on, off, unknown
	AllowWak string `json:"allowWake"` // on, off, unknown
	Up       bool   `json:"up"`
}

type LastWake struct {
	Kind   string `json:"kind,omitempty"`   // wol, timer, button, device, unknown
	Source string `json:"source,omitempty"` // human-readable action that triggered the wake
	Detail string `json:"detail,omitempty"` // adapter name, timer reason/owner, or device description
	Raw    string `json:"raw,omitempty"`    // what "powercfg /lastwake" printed
}

type WolReport struct {
	Summary       string       `json:"summary"` // ready, sleep-only, not-ready, unknown
	Why           string       `json:"why"`
	Adapters      []WolAdapter `json:"adapters"`
	FastStartup   string       `json:"fastStartup"`   // on, off, unknown
	ModernStandby bool         `json:"modernStandby"` // S0 low power idle
	Hibernate     bool         `json:"hibernate"`
	Firmware      string       `json:"firmware"`
	WakeTimers    string       `json:"wakeTimers,omitempty"` // on, off, important, n/a, unknown
	LastWake      *LastWake    `json:"lastWake,omitempty"`
	Checks        []WolCheck   `json:"checks"`
}

type WolCheck struct {
	Name  string `json:"name"`
	State string `json:"state"` // done, on, blocks, manual, warn
	Text  string `json:"text"`
	Fix   string `json:"fix,omitempty"`
}

type WolFlag struct {
	Name    string `json:"name"`
	Keyword string `json:"keyword,omitempty"`
	Value   string `json:"value"`
}

type WolNicHw struct {
	Name         string    `json:"name"`
	Desc         string    `json:"desc,omitempty"`
	MAC          string    `json:"mac,omitempty"`
	Status       string    `json:"status,omitempty"`
	LinkSpeed    string    `json:"linkSpeed,omitempty"`
	Wired        bool      `json:"wired"`
	AllowWake    string    `json:"allowWake"` // on, off, unknown
	MagicPacket  string    `json:"magicPacket,omitempty"`
	PatternMatch string    `json:"patternMatch,omitempty"`
	SleepOnDisc  string    `json:"sleepOnDisconnect,omitempty"`
	Flags        []WolFlag `json:"flags,omitempty"`
}

type WolBiosInfo struct {
	Manufacturer string   `json:"manufacturer,omitempty"`
	Version      string   `json:"version,omitempty"`
	ReleaseDate  string   `json:"releaseDate,omitempty"`
	Board        string   `json:"board,omitempty"`
	FastStartup  string   `json:"fastStartup,omitempty"`
	SleepStates  []string `json:"sleepStates,omitempty"`
	Unavailable  []string `json:"unavailable,omitempty"`
	Note         string   `json:"note,omitempty"`
}

type WolWakeSource struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // task, service, timer, global
	Name        string `json:"name"`
	Path        string `json:"path,omitempty"`
	State       string `json:"state,omitempty"`
	CanWake     bool   `json:"canWake"`
	CanDisable  bool   `json:"canDisable"`
	Author      string `json:"author,omitempty"`
	Description string `json:"description,omitempty"`
	Action      string `json:"action,omitempty"`
	NextRun     string `json:"nextRun,omitempty"`
	LastRun     string `json:"lastRun,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type WolDiagReport struct {
	Readiness   WolReport       `json:"readiness"`
	Hardware    []WolNicHw      `json:"hardware"`
	Bios        WolBiosInfo     `json:"bios"`
	WakeSources []WolWakeSource `json:"wakeSources"`
}

func parseLastWake(out string, adapters []WolAdapter) *LastWake {
	lines := strings.Split(out, "\n")
	kv := map[string]string{}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if idx := strings.Index(line, ":"); idx > 0 {
			k := strings.ToLower(strings.TrimSpace(line[:idx]))
			v := strings.TrimSpace(line[idx+1:])
			if _, exists := kv[k]; !exists && v != "" {
				kv[k] = v
			}
		}
	}
	typ := strings.ToLower(kv["type"])
	if typ == "" {
		return &LastWake{Kind: "unknown", Source: "Unknown (no wake source recorded)"}
	}
	switch {
	case strings.Contains(typ, "wake timer"):
		detail := kv["owner supplied reason"]
		if detail == "" {
			detail = kv["owner"]
		}
		return &LastWake{Kind: "timer", Source: "Wake timer", Detail: detail}
	case strings.Contains(typ, "fixed feature"):
		src := "Power button"
		if strings.Contains(strings.ToLower(out), "sleep") {
			src = "Sleep button"
		}
		return &LastWake{Kind: "button", Source: src}
	case strings.Contains(typ, "device"):
		name := kv["friendly name"]
		if name == "" {
			name = kv["description"]
		}
		desc := kv["description"]
		if desc == name {
			desc = ""
		}
		low := strings.ToLower(name + " " + kv["description"] + " " + kv["instance path"])
		isNet := strings.Contains(low, "ethernet") || strings.Contains(low, "network") ||
			strings.Contains(low, "realtek") || strings.Contains(low, "gigabit") ||
			strings.Contains(low, "lan") || strings.Contains(low, "wi-fi") ||
			strings.Contains(low, "wireless") || strings.Contains(low, "nic")
		if !isNet {
			for _, ad := range adapters {
				if ad.Name != "" && strings.Contains(low, strings.ToLower(ad.Name)) {
					isNet = true
					break
				}
			}
		}
		if isNet {
			return &LastWake{Kind: "wol", Source: "Wake-on-LAN packet", Detail: name}
		}
		if name == "" {
			name = "Hardware device"
		}
		return &LastWake{Kind: "device", Source: name, Detail: desc}
	default:
		return &LastWake{Kind: "unknown", Source: kv["type"]}
	}
}

func parseWakeTimers(out string) string {
	for _, line := range strings.Split(out, "\n") {
		low := strings.ToLower(strings.TrimSpace(line))
		if strings.Contains(low, "current ac power setting index:") {
			switch {
			case strings.HasSuffix(low, "0x00000000"):
				return "off"
			case strings.HasSuffix(low, "0x00000001"):
				return "on"
			case strings.HasSuffix(low, "0x00000002"):
				return "important"
			}
		}
	}
	return "unknown"
}

func finishWolReport(r *WolReport) {
	if len(r.Checks) > 0 {
		return
	}
	wired := false
	magic := false
	for _, ad := range r.Adapters {
		if ad.Wired {
			wired = true
			if ad.Magic != "off" && ad.AllowWak != "off" {
				magic = true
			}
		}
	}
	r.Checks = append(r.Checks, WolCheck{Name: "MAC address shared with cluster", State: "done", Text: "Every adapter's address is published to the cluster."})
	if !wired {
		r.Checks = append(r.Checks, WolCheck{Name: "Wired adapter", State: "warn", Text: "No wired adapter found. Wake-on-LAN over Wi-Fi rarely works."})
	} else if magic {
		r.Checks = append(r.Checks, WolCheck{Name: "Adapter wakes on magic packet", State: "on", Text: "On"})
	} else {
		r.Checks = append(r.Checks, WolCheck{Name: "Adapter wakes on magic packet", State: "blocks", Text: "Off in the adapter's power settings", Fix: "adapter"})
	}
	switch r.FastStartup {
	case "on":
		r.Checks = append(r.Checks, WolCheck{Name: "Fast Startup", State: "blocks", Text: "Blocks wake from off", Fix: "faststartup"})
	case "off":
		r.Checks = append(r.Checks, WolCheck{Name: "Fast Startup", State: "on", Text: "Off"})
	}
	if r.ModernStandby {
		r.Checks = append(r.Checks, WolCheck{Name: "Modern Standby", State: "warn", Text: "This PC uses Modern Standby (S0). Wake from sleep may not work; wake from hibernate or off usually does."})
	}
	r.Checks = append(r.Checks, WolCheck{Name: "Firmware wake setting", State: "manual", Text: "Check manually: in the BIOS/UEFI, enable Wake on LAN, \"Power on by PCI-E\" or similar, and disable ErP / deep sleep."})
	switch {
	case !wired || !magic:
		r.Summary, r.Why = "not-ready", "The network adapter is not set to wake the PC."
	case r.FastStartup == "on":
		r.Summary, r.Why = "sleep-only", "Ready from sleep. Turn off Fast Startup to wake from shutdown as well."
	case r.ModernStandby:
		r.Summary, r.Why = "sleep-only", "Modern Standby may block wake from sleep; hibernate or shut down instead."
	default:
		r.Summary, r.Why = "ready", "Ready from sleep and shutdown (if the firmware allows it)."
	}
}

func (a *App) hWolReadiness(w http.ResponseWriter, r *http.Request, c *Ctx) {
	rep := wolReadiness()
	a.met.setWake(rep.Summary, rep.Why)
	writeJSON(w, 200, rep)
}

func (a *App) hWolFix(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Fix string }
	if !readJSON(w, r, &in) {
		return
	}
	err := wolFix(in.Fix)
	a.auditLog(c, "wol.fix", in.Fix, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	rep := wolReadiness()
	a.met.setWake(rep.Summary, rep.Why)
	a.mu.Lock()
	a.publishSelfLocked()
	a.mu.Unlock()
	writeJSON(w, 200, rep)
}

func (a *App) hWolDiag(w http.ResponseWriter, r *http.Request, c *Ctx) {
	rep := wolDiag()
	a.met.setWake(rep.Readiness.Summary, rep.Readiness.Why)
	writeJSON(w, 200, rep)
}

func (a *App) hWolWakeDisable(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Mode string `json:"mode"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.ID) == "" {
		fail(w, 400, "missing id")
		return
	}
	err := disableWakeSource(in.ID, in.Kind, in.Mode)
	a.auditLog(c, "wol.wake.disable", in.ID+" ("+in.Mode+")", err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- session helper (tray app) queue ----------

type HelperCmd struct {
	ID      string            `json:"id"`
	Type    string            `json:"type"` // toast, warn, warn-cancel, lock, displayoff, identify, launch, script
	Text    string            `json:"text,omitempty"`
	Action  string            `json:"action,omitempty"`
	Seconds int               `json:"seconds,omitempty"`
	Exe     string            `json:"exe,omitempty"`
	Cmd     string            `json:"cmd,omitempty"`
	Session int               `json:"session,omitempty"`
	Shell   string            `json:"shell,omitempty"`
	Body    string            `json:"body,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type issuedCmd struct {
	sess int
	at   time.Time
}

type HelperQueue struct {
	mu      sync.Mutex
	cmds    []HelperCmd
	seen    map[int]time.Time
	results map[string]chan string
	issued  map[string]issuedCmd // command ID -> session it was delivered to, and when
	wake    chan struct{}
}

func newHelperQueue() *HelperQueue {
	return &HelperQueue{seen: map[int]time.Time{}, results: map[string]chan string{}, issued: map[string]issuedCmd{}, wake: make(chan struct{}, 1)}
}

func (h *HelperQueue) pruneLocked(now time.Time) {
	for id, it := range h.issued {
		if now.Sub(it.at) > 15*time.Minute {
			delete(h.issued, id)
		}
	}
	for s, t := range h.seen {
		if now.Sub(t) > time.Hour {
			delete(h.seen, s)
		}
	}
}

func (h *HelperQueue) prune() {
	h.mu.Lock()
	h.pruneLocked(time.Now())
	h.mu.Unlock()
}

func (h *HelperQueue) add(c HelperCmd) string {
	h.mu.Lock()
	if c.ID == "" {
		c.ID = randHex(6)
	}
	if c.Session == 0 {
		c.Session = activeSession() // the person at the screen, not whichever session asks first
	}
	h.cmds = append(h.cmds, c)
	if len(h.cmds) > 50 {
		h.cmds = h.cmds[len(h.cmds)-50:]
	}
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
	return c.ID
}

func (h *HelperQueue) connected() bool {
	if h == nil { // no tray helper queue (Linux, tests)
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.seen {
		if time.Since(t) < 60*time.Second {
			return true
		}
	}
	return false
}

// call sends a command and waits for the helper's answer.
func (h *HelperQueue) call(c HelperCmd, d time.Duration) (string, error) {
	if !h.connected() {
		return "", errors.New("nobody is signed in to the desktop, or the tray app is not running")
	}
	c.ID = randHex(6)
	ch := make(chan string, 1)
	h.mu.Lock()
	h.results[c.ID] = ch
	h.mu.Unlock()
	h.add(c)
	defer func() {
		h.mu.Lock()
		delete(h.results, c.ID)
		h.mu.Unlock()
	}()
	select {
	case s := <-ch:
		return s, nil
	case <-time.After(d):
		return "", errors.New("the tray app did not answer in time")
	}
}

func (a *App) hHelperPoll(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return
	}
	sess, _ := strconv.Atoi(r.URL.Query().Get("session"))
	if s, err := helperSession(r); err == nil && runtime.GOOS == "windows" {
		sess = s // the session comes from the connection's owner, not the caller's claim
	} else if runtime.GOOS == "windows" {
		fail(w, 403, "cannot identify the caller")
		return
	}
	// the tray app at the screen names how many monitors there are (the service cannot see them)
	if n, err := strconv.Atoi(r.URL.Query().Get("monitors")); err == nil && sess == activeSession() {
		a.setMonitors(n)
	}
	h := a.helper
	end := time.Now().Add(25 * time.Second)
	for {
		h.mu.Lock()
		now := time.Now()
		h.seen[sess] = now
		if len(h.issued) > 256 {
			h.pruneLocked(now)
		}
		var mine, rest []HelperCmd
		for _, c := range h.cmds {
			if c.Session == 0 || c.Session == sess {
				h.issued[c.ID] = issuedCmd{sess: sess, at: now}
				mine = append(mine, c)
			} else {
				rest = append(rest, c)
			}
		}
		if len(mine) > 0 {
			h.cmds = rest
		}
		h.mu.Unlock()
		if len(mine) > 0 || time.Now().After(end) {
			a.mu.Lock()
			info := map[string]any{"name": a.node.Name, "port": a.node.Port, "fp": a.certFP, "setup": !a.inSite(), "site": a.node.SiteName,
				"clipUser": a.node.ClipUser, "clipAuto": a.node.ClipUser != "" && a.node.ClipAuto}
			a.mu.Unlock()
			writeJSON(w, 200, map[string]any{"cmds": mine, "node": info})
			return
		}
		select {
		case <-h.wake:
		case <-time.After(time.Until(end)):
		case <-r.Context().Done():
			return
		}
	}
}

func (a *App) hHelperResult(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return
	}
	var in struct{ ID, Result string }
	if !readJSON(w, r, &in) {
		return
	}
	// "Stop screen sharing" in the tray for a session the agent serves (0.7.0)
	if in.Result == "rtc-stop" {
		if v, ok := rtcSessions.Load(in.ID); ok {
			s := v.(*rtcSession)
			if sess, err := helperSession(r); err == nil && (runtime.GOOS != "windows" || sess == s.sessionID()) {
				go s.close("stopped at the PC")
			}
		}
		okJSON(w)
		return
	}
	// a result counts only from the session the command was delivered to
	a.helper.mu.Lock()
	ent, known := a.helper.issued[in.ID]
	want := ent.sess
	if in.Result != "paused" { // a pause is followed by the final answer
		delete(a.helper.issued, in.ID)
	}
	a.helper.mu.Unlock()
	sess, serr := helperSession(r)
	if !known || (runtime.GOOS == "windows" && (serr != nil || sess != want)) {
		fail(w, 403, "unknown command")
		return
	}
	if in.Result == "paused" || in.Result == "go" {
		a.power.mu.Lock()
		ch := a.power.pause
		if in.Result == "go" {
			ch = a.power.goNow
		}
		a.power.mu.Unlock()
		if ch != nil {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		okJSON(w)
		return
	}
	if in.Result == "cancelled" || strings.HasPrefix(in.Result, "cancelled:") {
		msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(in.Result, "cancelled"), ":"))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		a.power.mu.Lock()
		var pp *PendingPower
		if a.power.cancel != nil {
			close(a.power.cancel)
			a.power.cancel = nil
			pp = a.power.pending
			a.power.pending = nil
			if pp != nil {
				logf("the signed-in user cancelled the pending %v", pp.Action)
				a.power.last = &PowerOutcome{ID: pp.ID, Action: pp.Action, State: "cancelled", Msg: msg, By: pp.By, Client: pp.Client, T: time.Now().Unix()}
			}
		}
		a.power.mu.Unlock()
		a.sharePrompt()
		// the person who asked hears it, with what was typed at the PC (0.6.3)
		if pp != nil {
			why := "Cancelled by the person at the PC."
			if msg != "" {
				why = "Cancelled by the person at the PC, who wrote: \"" + msg + "\""
			}
			a.logPower(PowerLogEntry{Action: pp.Action, Result: "cancelled", By: pp.By, Msg: why})
			a.mu.Lock()
			name := a.node.Name
			a.mu.Unlock()
			body := "Someone at " + name + " cancelled it."
			if msg != "" {
				body = "Someone at " + name + " cancelled it and wrote: \"" + msg + "\""
			}
			go a.raiseForClient([]string{pp.By}, pp.Client, "power_cancelled", name, name+": "+pp.Action+" cancelled", body, "warning")
		}
	}
	a.helper.mu.Lock()
	if ch, ok := a.helper.results[in.ID]; ok {
		ch <- in.Result
	}
	a.helper.mu.Unlock()
	okJSON(w)
}

func joinNonEmpty(sep string, xs ...string) string {
	out := []string{}
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return strings.Join(out, sep)
}

// cancelWarnings closes a power countdown left on the screen by a sleep: after the
// wake it would otherwise stay open (or fire a second time).
func (h *HelperQueue) cancelWarnings() {
	if runtime.GOOS != "windows" {
		return
	}
	h.mu.Lock()
	keep := h.cmds[:0]
	for _, c := range h.cmds {
		if c.Type != "warn" {
			keep = append(keep, c)
		}
	}
	h.cmds = keep
	h.mu.Unlock()
	h.add(HelperCmd{Type: "warn-close"})
}
