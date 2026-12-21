package main

// ---------- a sleep that did not happen (0.10.0) ----------
//
// Windows (and Linux) may take a sleep request and stay awake: an app or a driver holds a
// power request, someone is connected by Remote Desktop, or the PC only has Modern Standby.
// After a sleep request the device keeps an eye on its own clock: if it never stopped
// (no jump in wall-clock time) within sleepGrace, the sleep was ignored. Then it lists
// what holds the PC awake, says so in a notification, and remembers it, so that the next
// person who presses Sleep is told why it may not work. An admin may close the apps on
// the list and sleep at once.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SleepHolder: one thing that keeps the device awake.
type SleepHolder struct {
	Kind     string `json:"kind"`             // app, service, driver, remote, viewer, copies, system
	Name     string `json:"name"`             // what people see: "chrome.exe", "Remote Desktop (anthony)"
	Path     string `json:"path,omitempty"`   // full program path, when known
	Reason   string `json:"reason,omitempty"` // what it said, e.g. "Playing audio"
	What     string `json:"what,omitempty"`   // the kind of request: display, system, awaymode, execution, sleep
	PIDs     []int  `json:"pids,omitempty"`
	Closable bool   `json:"closable,omitempty"` // an app an admin may close from here
	// Blocks: it stops a sleep that someone asks for, not only the idle timer
	Blocks bool `json:"blocks,omitempty"`
}

// SleepIgnored: the last sleep request this device did not follow.
type SleepIgnored struct {
	T       int64         `json:"t"`
	Action  string        `json:"action"`
	By      string        `json:"by"`
	Holders []SleepHolder `json:"holders"`
	Why     string        `json:"why"`
}

const sleepGrace = 75 * time.Second

// sleepIgnoredFor: how long an ignored sleep is mentioned to the next person who tries.
const sleepIgnoredFor = 12 * time.Hour

// watchSleep runs beside the sleep call (which, on Windows, only returns after waking).
// A gap in wall-clock time means the device slept; none within sleepGrace means it didn't.
func (a *App) watchSleep(out *PowerOutcome) {
	start := time.Now().Round(0)
	last := start
	for {
		time.Sleep(2 * time.Second)
		now := time.Now().Round(0)
		if now.Sub(last) > 12*time.Second {
			a.power.mu.Lock()
			a.power.ignored = nil // it slept: forget the last refusal
			a.power.mu.Unlock()
			return
		}
		last = now
		a.power.mu.Lock()
		failed, newer := out.State == "failed", a.power.last != out
		a.power.mu.Unlock()
		if failed || newer {
			return
		}
		if now.Sub(start) > sleepGrace {
			break
		}
	}
	hs := a.sleepHolders()
	why := sleepWhy(hs)
	ig := &SleepIgnored{T: time.Now().Unix(), Action: out.Action, By: out.By, Holders: hs, Why: why}
	a.power.mu.Lock()
	out.State, out.Msg, out.Holders = "ignored", why, hs
	a.power.ignored = ig
	a.power.mu.Unlock()
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	logf("%s request by %s was ignored: %s", out.Action, out.By, why)
	a.logPower(PowerLogEntry{Action: out.Action, Result: "ignored", By: out.By, Msg: why, Holders: hs})
	a.raise("sleep_ignored", "", name+" did not go to sleep", fmt.Sprintf("%s asked %s to %s, but it is still awake after %d seconds. %s", out.By, name, out.Action, int(sleepGrace.Seconds()), why), "warning")
}

// sleepHolders: everything found now that keeps this device awake.
func (a *App) sleepHolders() []SleepHolder {
	hs := osSleepHolders()
	if n := a.jobs.active(); n > 0 {
		a.mu.Lock()
		off := a.node.KeepAwakeOff
		a.mu.Unlock()
		if !off {
			hs = append(hs, SleepHolder{Kind: "copies", Name: "Action Tunnel copies", Reason: fmt.Sprintf("%d copy job(s) running; the PC is kept awake until they finish", n), What: "system"})
		}
	}
	users := []string{}
	rtcSessions.Range(func(_, v any) bool {
		if s, ok := v.(*rtcSession); ok {
			s.mu.Lock()
			if !s.closed {
				users = append(users, s.user)
			}
			s.mu.Unlock()
		}
		return true
	})
	if len(users) > 0 {
		sort.Strings(users)
		hs = append(hs, SleepHolder{Kind: "viewer", Name: "Action Tunnel screen viewer", Reason: "watched by " + strings.Join(users, ", "), What: "display"})
	}
	return markClosable(a, hs)
}

// sleepBlockers returns the holders that stop a sleep someone asks for. Windows ends the
// other power requests (a program that only wants the PC not to doze off, such as an RGB
// controller) when the sleep is commanded, so those never refuse it: only a Windows "away
// mode" request and, on Linux, a blocking inhibitor do.
func sleepBlockers(hs []SleepHolder) []SleepHolder {
	var out []SleepHolder
	for _, h := range hs {
		if h.Blocks {
			out = append(out, h)
		}
	}
	return out
}

func (a *App) recordSleepBlocked(action, by, client string, hs []SleepHolder, notify bool) *PowerOutcome {
	why := sleepWhy(hs)
	now := time.Now().Unix()
	ig := &SleepIgnored{T: now, Action: action, By: by, Holders: hs, Why: why}
	out := &PowerOutcome{ID: randHex(4), Action: action, State: "ignored", Msg: why, By: by, Client: client, T: now, Holders: hs}
	a.power.mu.Lock()
	a.power.ignored = ig
	a.power.last = out
	a.power.mu.Unlock()
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	logf("%s request by %s was blocked: %s", action, by, why)
	a.logPower(PowerLogEntry{Action: action, Result: "blocked", By: by, Msg: why, Holders: hs})
	if notify {
		a.raise("sleep_ignored", "", name+" did not go to sleep", fmt.Sprintf("%s asked %s to %s, but it is being kept awake. %s", by, name, action, why), "warning")
	}
	return out
}

// markClosable fills in the running processes of each app and whether it may be closed.
func markClosable(a *App, hs []SleepHolder) []SleepHolder {
	var list []Proc
	for i := range hs {
		h := &hs[i]
		if h.Kind != "app" {
			continue
		}
		if list == nil {
			list = procList()
		}
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(h.Path, `\`, "/")))
		if base == "" || base == "." {
			base = strings.ToLower(h.Name)
		}
		prot := false
		for _, p := range list {
			if (h.Path == "" && len(h.PIDs) > 0 && containsInt(h.PIDs, p.PID)) || (h.Path != "" && strings.ToLower(p.Name) == base) {
				if a.isProtected(p) {
					prot = true
				}
				if !containsInt(h.PIDs, p.PID) {
					h.PIDs = append(h.PIDs, p.PID)
				}
			}
		}
		h.Closable = !prot && len(h.PIDs) > 0 && !sleepNeverClose[base]
	}
	return hs
}

// programs that hold power requests for the whole system: closing them would do harm
var sleepNeverClose = map[string]bool{"svchost.exe": true, "audiodg.exe": true, "explorer.exe": true, "dwm.exe": true, "system": true,
	"csrss.exe": true, "wininit.exe": true, "winlogon.exe": true, "services.exe": true, "lsass.exe": true, "smss.exe": true,
	"systemd": true, "systemd-logind": true, "gdm": true, "gnome-shell": true, "lightdm": true, "upowerd": true, "networkmanager": true}

func containsInt(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// sleepWhy: one sentence a novice understands.
func sleepWhy(hs []SleepHolder) string {
	if len(hs) == 0 {
		return "Nothing was found holding it awake; the PC may only support Modern Standby or a driver refused the sleep. Check Wake-on-LAN readiness on that device for its sleep states."
	}
	parts := []string{}
	for _, h := range hs {
		s := h.Name
		switch h.Kind {
		case "remote":
			s = h.Name + " is connected"
		case "driver":
			s = "the " + h.Name + " driver"
		case "service":
			s = "the " + h.Name + " service"
		}
		if h.Reason != "" {
			s += " (" + h.Reason + ")"
		}
		parts = append(parts, s)
	}
	if len(parts) > 4 {
		parts = append(parts[:4], fmt.Sprintf("%d more", len(parts)-4))
	}
	return "Keeping it awake: " + strings.Join(parts, "; ") + "."
}

// parsePowercfgRequests reads "powercfg /requests". Each section (DISPLAY:, SYSTEM: ...)
// lists entries like "[PROCESS] \Device\HarddiskVolume3\...\chrome.exe" with the reason on
// the next line, or "None.".
func parsePowercfgRequests(out string) []SleepHolder {
	var hs []SleepHolder
	sec := ""
	var cur *SleepHolder
	seen := map[string]int{}
	flush := func() {
		if cur == nil {
			return
		}
		k := cur.Kind + "|" + strings.ToLower(cur.Name)
		if i, ok := seen[k]; ok {
			if !strings.Contains(hs[i].What, cur.What) {
				hs[i].What += "," + cur.What
			}
			if hs[i].Reason == "" {
				hs[i].Reason = cur.Reason
			}
		} else {
			seen[k] = len(hs)
			hs = append(hs, *cur)
		}
		cur = nil
	}
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "[") && strings.HasSuffix(line, ":") && !strings.Contains(line, " ") {
			flush()
			sec = strings.ToLower(strings.TrimSuffix(line, ":"))
			continue
		}
		if sec == "perfboost" || sec == "activelockscreen" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			i := strings.Index(line, "]")
			if i < 0 {
				continue
			}
			tag, rest := strings.ToUpper(line[1:i]), strings.TrimSpace(line[i+1:])
			h := &SleepHolder{What: sec, Name: rest}
			switch tag {
			case "PROCESS":
				h.Kind, h.Path = "app", rest
				h.Name = filepath.Base(strings.ReplaceAll(rest, `\`, "/"))
			case "SERVICE":
				h.Kind = "service"
				// "\Device\...\svchost.exe (Name)" or just a name
				if j := strings.LastIndex(rest, "("); j >= 0 && strings.HasSuffix(rest, ")") {
					h.Name = rest[j+1 : len(rest)-1]
				}
			case "DRIVER":
				h.Kind = "driver"
				if j := strings.Index(rest, "("); j > 0 {
					h.Name = strings.TrimSpace(rest[:j])
				}
			default:
				h.Kind = "system"
			}
			cur = h
			continue
		}
		if cur != nil && cur.Reason == "" && !strings.EqualFold(line, "None.") {
			cur.Reason = line
		}
	}
	flush()
	return hs
}

// ---------- the API ----------

// hSleepCheck (GET /api/power/sleepcheck): the last ignored sleep and, when asked
// (?live=1) or when one was ignored, what holds the device awake now.
func (a *App) hSleepCheck(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	ok := c.U.can("power.sleep", a.node.NodeID)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account may not put this device to sleep")
		return
	}
	a.power.mu.Lock()
	var ig *SleepIgnored
	if a.power.ignored != nil && time.Since(time.Unix(a.power.ignored.T, 0)) < sleepIgnoredFor {
		cp := *a.power.ignored
		ig = &cp
	}
	a.power.mu.Unlock()
	res := map[string]any{"ignored": ig, "admin": a.sleepAdmin(c)}
	if ig != nil || r.URL.Query().Get("live") == "1" {
		hs := a.sleepHolders()
		res["holders"], res["why"] = hs, sleepWhy(hs)
		// the apps do not send a sleep that would be refused, so the refusal is noted here
		if bs := sleepBlockers(hs); len(bs) > 0 && r.URL.Query().Get("live") == "1" {
			a.logPower(PowerLogEntry{Action: "sleep", Result: "blocked", By: c.Name, Msg: sleepWhy(bs), Holders: bs})
		}
	}
	writeJSON(w, 200, res)
}

// sleepAdmin: an admin who may also end processes on this device.
func (a *App) sleepAdmin(c *Ctx) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return c.U.Master || (c.U.can("devices.config", "*") && c.U.can("procs.control", a.node.NodeID))
}

// closeSleepHolders ends the apps an admin chose (by name, among those holding the
// device awake right now) before a sleep.
func (a *App) closeSleepHolders(c *Ctx, names []string) ([]string, error) {
	if !a.sleepAdmin(c) {
		return nil, fmt.Errorf("only an admin may close apps before sleeping")
	}
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(n)] = true
	}
	closed := []string{}
	for _, h := range a.sleepHolders() {
		if !want[strings.ToLower(h.Name)] {
			continue
		}
		if !h.Closable {
			return closed, fmt.Errorf("%s cannot be closed from here", h.Name)
		}
		for _, pid := range h.PIDs {
			if err := killProc(pid); err == nil {
				a.auditLog(c, "proc.kill", fmt.Sprintf("%s (PID %d) to sleep", h.Name, pid), true)
			}
		}
		closed = append(closed, h.Name)
	}
	if len(closed) > 0 {
		time.Sleep(1500 * time.Millisecond) // let the power requests go with them
	}
	return closed, nil
}

// parseQwinsta: Remote Desktop sessions that are connected ("rdp-tcp#N  user  2  Active").
func parseQwinsta(out string) []SleepHolder {
	var hs []SleepHolder
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Fields(strings.TrimLeft(line, " >"))
		if len(f) < 3 || !strings.HasPrefix(strings.ToLower(f[0]), "rdp-tcp#") {
			continue
		}
		user := f[1]
		if _, err := fmt.Sscan(user, new(int)); err == nil { // no user name: the ID came second
			user = "someone"
		}
		hs = append(hs, SleepHolder{Kind: "remote", Name: "Remote Desktop (" + user + ")", Reason: "Windows does not sleep while a Remote Desktop session is connected", What: "sleep"})
	}
	return hs
}

// modernStandbyOnly reads "powercfg /a": S0 Low Power Idle available and no Standby (S3).
func modernStandbyOnly(out string) bool {
	low := strings.ToLower(out)
	if i := strings.Index(low, "not available"); i >= 0 {
		low = low[:i]
	}
	return strings.Contains(low, "s0 low power idle") && !strings.Contains(low, "(s3)")
}
