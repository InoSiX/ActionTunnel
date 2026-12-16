package main

import (
	"strings"
	"testing"
)

func TestComputeGoMemoryLimit(t *testing.T) {
	if got := computeGoMemoryLimit(0); got != 0 {
		t.Fatalf("0 RAM: got %d, want 0", got)
	}
	if got := computeGoMemoryLimit(256 << 20); got != 256<<20 {
		t.Fatalf("256 MiB RAM: got %d, want floor 256 MiB", got)
	}
	// ~8 GiB NAS -> 45% = ~3.6 GiB
	ram8 := uint64(8) << 30
	want8 := ram8 * 45 / 100
	if got := computeGoMemoryLimit(ram8); got != want8 {
		t.Fatalf("8 GiB RAM: got %d, want %d", got, want8)
	}
	// 2.5 GiB -> 45% = 1.125 GiB, leaves >1 GiB headroom
	ram25 := uint64(2560) << 20
	if got := computeGoMemoryLimit(ram25); got != ram25*45/100 {
		t.Fatalf("2.5 GiB RAM: got %d, want %d", got, ram25*45/100)
	}
}

func TestParseOOMEvents(t *testing.T) {
	lines := []string{
		"[Wed Dec 16 10:00:42 2026] synoscgi invoked oom-killer: gfp_mask=0x24201ca, order=0, oom_score_adj=-999",
		"[Wed Dec 16 10:00:44 2026] Out of memory: Kill process 16637 (actiontunnel) score 657 or sacrifice child",
		"[Wed Dec 16 10:00:44 2026] Killed process 16637 (actiontunnel) total-vm:19272536kB, anon-rss:4882936kB, file-rss:0kB",
	}
	evs := parseOOMEvents(lines)
	if len(evs) != 1 {
		t.Fatalf("got %d events, want 1", len(evs))
	}
	ev := evs[0]
	if ev.PID != 16637 || ev.Process != "actiontunnel" {
		t.Fatalf("unexpected process: %+v", ev)
	}
	if ev.TotalVM != 19272536*1024 || ev.AnonRSS != 4882936*1024 || ev.FileRSS != 0 {
		t.Fatalf("unexpected sizes: %+v", ev)
	}
}

func TestParseTopHeapSites(t *testing.T) {
	sample := `heap profile: 1: 1048576 [10: 10485760] @ heap/1048576
1: 52428800 [1: 52428800] @ 0x401000 0x402000
#	0x401000	main.(*App).fetchIndex+0x120	/src/files.go:863
#	0x402000	main.(*App).indexLoop+0x80	/src/files.go:825

1: 1048576 [1: 1048576] @ 0x403000
#	0x403000	main.smallHelper+0x10	/src/other.go:10
`
	sites := parseTopHeapSites([]byte(sample), 2)
	if len(sites) != 2 {
		t.Fatalf("got %d sites, want 2: %v", len(sites), sites)
	}
	if !strings.Contains(sites[0], "fetchIndex") {
		t.Fatalf("expected largest site first (fetchIndex), got %q", sites[0])
	}
}

func TestFormatProcMem(t *testing.T) {
	s := formatProcMem(procMemInfo{
		PID:  16637,
		Name: "actiontunnel",
		User: "ActionTunnel",
		RSS:  4 << 30,
		Swap: 4 << 30,
		Virt: 18 << 30,
	})
	for _, want := range []string{"actiontunnel (ActionTunnel)", "PID 16637", "RSS ", "Swap ", "Requested/Virt "} {
		if !strings.Contains(s, want) {
			t.Fatalf("formatProcMem %q missing %q", s, want)
		}
	}
}
