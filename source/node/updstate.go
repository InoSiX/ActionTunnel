package main

// ---------- did the update work? (0.6.5) ----------
//
// Before an update restarts the service, the device writes update-state.json: the
// version it ran and the one it installs. At the next start it compares that with the
// version it runs now and records the outcome, so every app can say "updated to 0.6.5"
// or "the update to 0.6.5 did not take: still 0.6.4", instead of leaving people to
// guess. A failure is a critical event: the administrators get a popup.
//
// On a Synology NAS the package runs as its own unprivileged user and replaces its own
// program file. DSM's Package Center keeps showing the version of the .spk that was
// installed by hand (its record is root's), so the apps show both and say which is which.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type updateState struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Started int64  `json:"started"`
	Done    int64  `json:"done,omitempty"`
	OK      bool   `json:"ok"`
	Result  string `json:"result,omitempty"` // "", "ok", "failed"
	Message string `json:"message,omitempty"`
}

func (a *App) updStatePath() string { return filepath.Join(a.dir, "update-state.json") }

func (a *App) loadUpdState() *updateState {
	b, err := os.ReadFile(a.updStatePath())
	if err != nil {
		return nil
	}
	var s updateState
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

func (a *App) saveUpdState(s *updateState) {
	b, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(a.updStatePath(), b, 0o600)
}

// markUpdating: called once the new files are in place, right before the restart.
func (a *App) markUpdating(to string) {
	a.saveUpdState(&updateState{From: version, To: to, Started: time.Now().Unix()})
	logf("update: installing %s over %s; restarting", to, version)
}

// checkUpdateResult runs at start: was an update waiting for this restart?
func (a *App) checkUpdateResult() {
	s := a.loadUpdState()
	if s == nil {
		return
	}
	if s.Result == "ok" {
		return
	}
	if s.Result == "failed" {
		// 0.6.8: a failure stayed on the Updates page (and as a critical event) even after
		// a later update, or a package installed by hand, brought the version in.
		if version == s.To || newerVersion(version, s.To) {
			s.OK, s.Result, s.Done = true, "ok", time.Now().Unix()
			s.Message = fmt.Sprintf("Updated to %s (an earlier attempt had failed).", version)
			a.saveUpdState(s)
			a.dropNotes("update_failed")
		}
		return
	}
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	s.Done = time.Now().Unix()
	if version == s.To || newerVersion(version, s.To) {
		s.OK, s.Result = true, "ok"
		s.Message = fmt.Sprintf("Updated from %s to %s.", s.From, version)
		a.saveUpdState(s)
		a.dropNotes("update_failed") // an earlier failure is over
		logf("update: %s", s.Message)
		go func() {
			time.Sleep(20 * time.Second) // let the site settle so the note reaches everyone
			a.raise("update_done", "", "Updated "+name+" to "+version, s.Message+dsmNote(), "info")
		}()
		return
	}
	s.Result = "failed"
	s.Message = fmt.Sprintf("The update to %s did not take: %s still runs %s.", s.To, name, version)
	a.saveUpdState(s)
	logf("update: %s", s.Message)
	go func() {
		time.Sleep(20 * time.Second)
		a.raise("update_failed", "", "Update failed on "+name, s.Message+" Open Settings › Updates on it, or install the package by hand. Settings › General › Diagnostics on it has its logs.", "critical")
	}()
}

// dsmPackageVersion: the version Package Center shows for this package, or "".
func dsmPackageVersion() string {
	if !isDSM() {
		return ""
	}
	b, err := os.ReadFile("/var/packages/ActionTunnel/INFO")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "version="); ok {
			v = strings.Trim(v, `"`)
			if i := strings.IndexByte(v, '-'); i > 0 {
				v = v[:i] // "0.6.4-0001" -> "0.6.4"
			}
			return v
		}
	}
	return ""
}

func dsmNote() string {
	if pv := dsmPackageVersion(); pv != "" && pv != version {
		return " DSM's Package Center still lists " + pv + ": that is the package installed by hand; Action Tunnel itself runs " + version + ". Install the .spk from Package Center to change what it lists."
	}
	return ""
}

// installedExe: the program's own path, as installed. After an update has renamed the
// running file to "….old", os.Executable on Linux names that old file; restarting
// it ran the old version again, and the next update stacked another ".old"
// (actiontunnel.old.old.old…, until the name was too long). Fixed in 0.6.6.
func installedExe() string {
	exe, _ := os.Executable()
	for {
		s, ok := cutSuffixAny(exe)
		if !ok {
			return exe
		}
		exe = s
	}
}

func cutSuffixAny(p string) (string, bool) {
	for _, x := range []string{".old", ".new"} {
		if s, ok := strings.CutSuffix(p, x); ok {
			return s, true
		}
	}
	return p, false
}

// cleanOldExes removes the stacked copies older versions left behind, keeping one
// "….old" as the way back.
func cleanOldExes() {
	exe := installedExe()
	m, _ := filepath.Glob(exe + ".old.old*")
	for _, f := range m {
		if os.Remove(f) == nil {
			logf("update: removed a stale copy %s", filepath.Base(f)[:min(len(filepath.Base(f)), 40)]+"…")
		}
	}
	if n, _ := filepath.Glob(exe + ".new"); len(n) > 0 {
		os.Remove(exe + ".new")
	}
}

// dropNotes removes this device's own events of the given types (0.6.8): once an update
// worked, the "update failed" event of an earlier attempt no longer pops up.
func (a *App) dropNotes(types ...string) {
	notesMu.Lock()
	kept := a.notes[:0]
	for _, n := range a.notes {
		if !contains(types, n.Type) {
			kept = append(kept, n)
		}
	}
	a.notes = kept
	cp := append([]Note{}, a.notes...)
	notesMu.Unlock()
	a.vault.Save("notes.dat", cp)
}

// recordUpdateFailure keeps an update that failed before the restart (download, checksum,
// installer) on the Updates page until a later one works (0.6.8).
func (a *App) recordUpdateFailure(to string, err error) {
	a.saveUpdState(&updateState{From: version, To: to, Started: time.Now().Unix(), Done: time.Now().Unix(), Result: "failed",
		Message: fmt.Sprintf("Installing %s failed: %v", to, err)})
}
