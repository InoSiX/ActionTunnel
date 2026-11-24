package main

// ---------- why are there no metrics? (0.6.6) ----------
//
// GET /api/diag/metrics (node-scoped) runs each source of the device's metrics on its own
// and says which one works, how long it took, and what to do when one does not: the
// sampling loop, processor, memory, disks, network adapters, sensors (on Windows the
// sensor helper and the PawnIO driver), the history, and whether the answer the apps
// read can be encoded at all.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

type metricCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"` // ok, warn, bad
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
	Ms     int64  `json:"ms"`
}

func (a *App) hDiagMetrics(w http.ResponseWriter, r *http.Request, c *Ctx) {
	out := []metricCheck{}
	run := func(name string, f func() (string, string, string)) {
		t := time.Now()
		var st, det, fix string
		func() {
			defer func() {
				if e := recover(); e != nil {
					st, det, fix = "bad", fmt.Sprint("crashed: ", e), "Send the logs (Settings › General › Diagnostics)."
				}
			}()
			st, det, fix = f()
		}()
		ms := time.Since(t).Milliseconds()
		if st == "ok" && ms > 3000 {
			st, det = "warn", det+fmt.Sprintf(" (slow: %d ms)", ms)
		}
		out = append(out, metricCheck{Name: name, State: st, Detail: det, Fix: fix, Ms: ms})
	}
	m := a.met
	run("Sampling", func() (string, string, string) {
		m.mu.Lock()
		at := m.prevAt
		m.mu.Unlock()
		switch {
		case at.IsZero():
			return "bad", "No reading has been taken since the service started.", "Restart the Action Tunnel service on this device. If it stays, send the logs."
		case time.Since(at) > 60*time.Second:
			return "bad", "The last reading is " + agoText(at) + " old: the sampling loop is stuck.", "Restart the Action Tunnel service on this device and send the logs."
		}
		return "ok", "Last reading " + agoText(at) + ".", ""
	})
	run("Processor", func() (string, string, string) {
		_, tot, err := cpuTimes()
		if err != nil || tot == 0 {
			return "bad", fmt.Sprint("Cannot read processor times: ", err), ""
		}
		return "ok", fmt.Sprintf("%s, %d threads, %d cores read", orDefault(cpuName(), "unknown processor"), runtime.NumCPU(), len(perCoreTimes())), ""
	})
	run("Memory", func() (string, string, string) {
		t, u := memInfo()
		if t == 0 {
			return "bad", "Total memory reads as 0.", ""
		}
		return "ok", fmt.Sprintf("%d of %d MB in use", u>>20, t>>20), ""
	})
	run("Disks", func() (string, string, string) {
		d := diskList()
		if len(d) == 0 {
			return "warn", "No disks found.", ""
		}
		return "ok", fmt.Sprintf("%d volumes", len(d)), ""
	})
	run("Network adapters", func() (string, string, string) {
		n := netAdapters()
		if len(n) == 0 {
			return "warn", "No adapters found.", ""
		}
		return "ok", fmt.Sprintf("%d adapters", len(n)), ""
	})
	run("Sensors", func() (string, string, string) {
		if runtime.GOOS != "windows" {
			s := sensors()
			if len(s) == 0 {
				return "warn", "No temperature or fan sensors are exposed on this device.", ""
			}
			return "ok", fmt.Sprintf("%d sensors", len(s)), ""
		}
		exe := filepath.Join(a.exeDir, "ActionTunnel.Sensors.exe")
		if _, err := os.Stat(exe); err != nil {
			return "bad", "The sensor helper ActionTunnel.Sensors.exe is missing next to the service.", "Reinstall Action Tunnel on this PC (Settings › Updates, or run the installer)."
		}
		m.mu.Lock()
		t, n := m.helperT, len(m.helperS)
		m.mu.Unlock()
		switch {
		case t.IsZero():
			return "bad", "The sensor helper has not sent anything since the service started.", "Install the .NET Framework 4.7.2 or newer, then restart the service. The logs show why the helper stops."
		case time.Since(t) > 30*time.Second:
			return "bad", "The sensor helper stopped answering " + agoText(t) + ".", "Restart the Action Tunnel service; send the logs if it happens again."
		case n == 0:
			return "warn", "The sensor helper runs but reports no sensors (PawnIO " + pawnIOState() + ").", "Install PawnIO (Monitor › the (i) next to the warning)."
		}
		return "ok", fmt.Sprintf("%d sensors from the helper, PawnIO %s", n, pawnIOState()), ""
	})
	run("History", func() (string, string, string) {
		m.mu.Lock()
		n := len(m.hist)
		m.mu.Unlock()
		if n == 0 {
			return "warn", "No history yet (one point per minute).", ""
		}
		return "ok", fmt.Sprintf("%d minutes kept", n), ""
	})
	run("Answer to the apps", func() (string, string, string) {
		snap := m.snapshot()
		if _, err := json.Marshal(snap); err != nil {
			return "bad", "The metrics cannot be encoded: " + err.Error(), "Update Action Tunnel on this device: 0.6.6 drops such readings."
		}
		return "ok", "Encodes fine.", ""
	})
	worst := "ok"
	for _, x := range out {
		worst = map[bool]string{true: x.State, false: worst}[map[string]int{"ok": 0, "warn": 1, "bad": 2}[x.State] > map[string]int{"ok": 0, "warn": 1, "bad": 2}[worst]]
	}
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"device": name, "version": version, "os": osName(), "state": worst, "checks": out})
}

// finite: a reading JSON can carry.
func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
