//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runSys(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", name), args...)
	hideWindow(c)
	out, _ := c.CombinedOutput()
	return decodeConsole(out)
}

// osSleepHolders: power requests (powercfg /requests), Remote Desktop sessions (qwinsta)
// and a PC that only has Modern Standby.
func osSleepHolders() []SleepHolder {
	hs := parsePowercfgRequests(runSys("powercfg.exe", "/requests"))
	for i := range hs {
		hs[i].Blocks = strings.Contains(hs[i].What, "awaymode")
		// the request Action Tunnel itself holds during copies is listed as copies
		if strings.HasPrefix(strings.ToLower(hs[i].Name), "actiontunnel") {
			hs[i].Kind, hs[i].Name = "copies", "Action Tunnel"
		}
	}
	hs = append(hs, parseQwinsta(runSys("qwinsta.exe"))...)
	if ms := modernStandbyOnly(runSys("powercfg.exe", "/a")); ms {
		hs = append(hs, SleepHolder{Kind: "system", Name: "Modern Standby", What: "sleep",
			Reason: "this PC has no classic sleep (S3), so Windows only turns the screen off and keeps running while anything is active"})
	}
	return hs
}

// osWakeCause: what woke the PC last (powercfg, else the system event log).
func osWakeCause() *LastWake {
	out := runSys("powercfg.exe", "/lastwake")
	lw := parseLastWake(out, nil)
	lw.Raw = out
	if lw.Kind == "unknown" {
		ev := runSys("wevtutil.exe", "qe", "System",
			"/q:*[System[Provider[@Name='Microsoft-Windows-Power-Troubleshooter'] and (EventID=1)]]", "/c:1", "/rd:true", "/f:xml")
		if e := parseWakeEvent(ev, time.Now()); e != nil {
			e.Raw = out
			return e
		}
	}
	return lw
}
