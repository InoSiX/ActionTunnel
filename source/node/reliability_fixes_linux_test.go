//go:build linux

package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseProcStat(t *testing.T) {
	// Fields after "(comm)": state(3) ppid(4) ... starttime(22) vsize(23) rss(24)
	line := "1234 (my (weird) proc) S 1 1234 1234 0 -1 4194304 100 0 0 0 10 5 0 0 20 0 1 0 987654 10000 50\n"
	start, state, ok := parseProcStat(line)
	if !ok {
		t.Fatal("parseProcStat returned ok=false")
	}
	if start != "987654" {
		t.Fatalf("start = %q, want 987654", start)
	}
	if state != "S" {
		t.Fatalf("state = %q, want S", state)
	}
	if _, _, ok := parseProcStat("1234 (short) S 1 2"); ok {
		t.Fatal("expected ok=false for short stat line")
	}
	if _, _, ok := parseProcStat("malformed"); ok {
		t.Fatal("expected ok=false for malformed stat line")
	}
}

func TestRunScriptKillsProcessGroup(t *testing.T) {
	t0 := time.Now()
	_, err := runScript("sh", "sleep 30 & wait", nil, 200*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if elapsed := time.Since(t0); elapsed > 5*time.Second {
		t.Fatalf("runScript took %v after timeout; grandchild likely survived", elapsed)
	}
}
