//go:build linux

package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"
)

// osSleepHolders: systemd-logind inhibitors that block sleep.
func osSleepHolders() []SleepHolder {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "busctl", "call", "--json=short", "org.freedesktop.login1", "/org/freedesktop/login1",
		"org.freedesktop.login1.Manager", "ListInhibitors").Output()
	if err != nil {
		return nil
	}
	return parseInhibitors(out)
}

// parseInhibitors reads busctl's JSON: {"type":"a(ssssuu)","data":[[[what,who,why,mode,uid,pid],...]]}
func parseInhibitors(b []byte) []SleepHolder {
	var v struct{ Data [][][]any }
	if json.Unmarshal(b, &v) != nil || len(v.Data) == 0 {
		return nil
	}
	var hs []SleepHolder
	for _, e := range v.Data[0] {
		if len(e) < 6 {
			continue
		}
		what, _ := e[0].(string)
		who, _ := e[1].(string)
		why, _ := e[2].(string)
		mode, _ := e[3].(string)
		pid, _ := e[5].(float64)
		if !strings.Contains(what, "sleep") || mode != "block" {
			continue
		}
		h := SleepHolder{Kind: "app", Name: who, Reason: why, What: "sleep", Blocks: true}
		if pid > 1 {
			h.PIDs = []int{int(pid)}
		} else {
			h.Kind = "system"
		}
		hs = append(hs, h)
	}
	return hs
}

// osWakeCause: Linux does not record what woke it.
func osWakeCause() *LastWake { return nil }
