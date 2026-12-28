package main

import (
	"testing"
	"time"
)

func TestLimitsFor(t *testing.T) {
	ids := func(s limitState) (out string) {
		for _, w := range limitsFor(s, "cmd") {
			out += w.ID + " "
		}
		return
	}
	for _, c := range []struct {
		s    limitState
		want string
	}{
		{limitState{}, ""},
		{limitState{udp: true, rmem: 212992}, "udp_buffers "}, // any Linux, not only DSM
		{limitState{udp: true, dsm: true, had: true, rmem: 212992}, "udp_buffers "},
		{limitState{dsm: true, had: true}, "dsm_helper "},
		{limitState{dsm: true}, ""},
		{limitState{watch: true, files: true}, "inotify open_files "},
	} {
		if got := ids(c.s); got != c.want {
			t.Errorf("%+v: got %q want %q", c.s, got, c.want)
		}
	}
	if w := limitsFor(limitState{udp: true, dsm: true}, "cmd"); w[0].Command != "cmd" {
		t.Error("DSM fix lacks the task command")
	}
}

func TestLimitsDue(t *testing.T) {
	seen, w := map[string]int64{}, []LimitWarn{{ID: "x"}}
	t0 := time.Unix(1_000_000, 0)
	for i, c := range []struct {
		now  []LimitWarn
		at   time.Duration
		want int
	}{{w, 0, 1}, {w, time.Hour, 0}, {nil, 2 * time.Hour, 0}, {w, 3 * time.Hour, 0}, {nil, 4 * time.Hour, 0}, {w, 25 * time.Hour, 1}} {
		if due, _ := limitsDue(seen, c.now, t0.Add(c.at)); len(due) != c.want {
			t.Errorf("step %d: %d due, want %d", i, len(due), c.want)
		}
	}
}
