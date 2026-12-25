package main

// ---------- logs for support, and crashes (0.6.5) ----------
//
// GET /api/diag/logs (node-scoped) returns a zip of one device's logs, ready to send:
// its service log, the last crash, the Synology console log, the last update's
// outcome and a summary of its configuration. Setup codes, tokens and keys are never
// written to the log, and the summary leaves secrets out; setup codes that older
// versions did log are masked on the way out.
//
// A crash (a Go panic or fatal error) is written to crash.log by the runtime itself.
// At the next start the device finds it, keeps it as crash-last.log and tells the
// administrators with a critical alert, which every app shows as a popup.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

var startTime = time.Now()

var setupCodeRe = regexp.MustCompile(`(?i)(setup code[^0-9]{0,12})[0-9]{6,10}`)

func redactLog(b []byte) []byte { return setupCodeRe.ReplaceAll(b, []byte("${1}########")) }

// captureCrashes: from now on the runtime writes a crash to crash.log; a crash of the
// previous run is moved aside and returned.
func captureCrashes(dir string) (prev string) {
	p := filepath.Join(dir, "crash.log")
	if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 0 {
		os.WriteFile(filepath.Join(dir, "crash-last.log"), b, 0o600)
		prev = string(b)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err == nil {
		debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close() // SetCrashOutput keeps its own copy of the descriptor
	}
	return prev
}

// reportCrash raises the critical alert for a crash found at start.
func (a *App) reportCrash(txt string) {
	if txt == "" {
		return
	}
	lines := strings.Split(strings.TrimSpace(txt), "\n")
	head := lines[0]
	for _, l := range lines {
		if strings.HasPrefix(l, "panic:") || strings.HasPrefix(l, "fatal error:") {
			head = l
			break
		}
	}
	if len(head) > 300 {
		head = head[:300] + "…"
	}
	time.Sleep(20 * time.Second)
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	a.raise("crash", "", "Action Tunnel crashed on "+name, "It restarted by itself. The error was: "+head+" — Settings › General › Diagnostics on "+name+" › Download logs has the details to send.", "critical")
}

func (a *App) hDiagLogs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, b []byte) {
		if f, err := z.Create(name); err == nil {
			f.Write(b)
		}
	}
	tail := func(p string, max int64) []byte { return redactLog(logTailBytes(p, max)) }
	// the days of the service log, newest first, up to 8 MB in all
	for room, days := int64(8<<20), dayLogs(a.dir); room > 0 && len(days) > 0; days = days[1:] {
		b := logTailBytes(days[0], min(room, 4<<20))
		room -= int64(len(b))
		if len(b) > 0 {
			add("logs/"+filepath.Base(days[0]), redactLog(b))
		}
	}
	for _, f := range []string{"actiontunnel.log", "console.log", "crash.log", "crash-last.log", "update-state.json"} {
		if b := tail(filepath.Join(a.dir, f), 4<<20); len(b) > 0 {
			add(f, b)
		}
	}
	a.mu.Lock()
	n := a.node
	sum := map[string]any{
		"generated": time.Now().Format(time.RFC3339), "by": c.Name, "version": version, "os": osName(), "arch": runtime.GOARCH, "go": runtime.Version(),
		"device": n.Name, "id": n.NodeID, "kind": n.Kind, "site": n.SiteName, "mode": n.Mode, "port": n.Port, "outsidePort": n.PublicPort,
		"listenIps": n.ListenIPs, "upnp": n.UPnP, "laptop": n.Laptop, "pending": a.pendingList(), "relayHolder": a.relayHolder(),
		"nets": localNets(), "conflicts": a.conflictsLocked(), "dsmPackage": dsmPackageVersion(), "uptime": time.Since(startTime).Round(time.Second).String(),
	}
	devs := []map[string]any{}
	for _, rr := range a.recList("node") {
		if d := decode[NodeRec](rr); d != nil {
			devs = append(devs, map[string]any{"name": d.Name, "version": d.Version, "os": d.OS, "mode": d.Mode, "port": d.Port, "online": a.isOnline(rr.ID),
				"notAnswering": a.notAnswering(rr.ID), "holderView": d.Holder, "upnp": d.UPnP, "doubleNat": d.DoubleNAT})
		}
	}
	sum["devices"] = devs
	a.mu.Unlock()
	vpnSrv.mu.Lock()
	sum["vpn"] = map[string]any{"running": vpnSrv.dev != nil, "error": vpnSrv.err}
	vpnSrv.mu.Unlock()
	logMu.Lock()
	recent := strings.Join(a.logBuf, "\n")
	logMu.Unlock()
	b, _ := json.MarshalIndent(sum, "", "  ")
	add("summary.json", b)
	add("recent.log", redactLog([]byte(recent)))
	add("README.txt", []byte("Action Tunnel diagnostics for "+n.Name+" ("+version+").\nSend this file to whoever helps you. It holds logs and settings, but no passwords, keys or tokens.\n"))
	z.Close()
	a.auditLog(c, "diag.logs", n.Name, true)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ActionTunnel-logs-%s-%s.zip"`, safeName(n.Name), time.Now().Format("2006-01-02-1504")))
	w.Write(buf.Bytes())
}

// logTailBytes: the last max bytes of a file (nil when it cannot be read).
func logTailBytes(p string, max int64) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, _ := f.Stat(); st != nil && st.Size() > max {
		f.Seek(-max, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	return b
}
