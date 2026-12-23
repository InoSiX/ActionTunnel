package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeWake struct {
	vers     []string // what each version() call answers; "" = no answer; the last repeats
	check    map[string]any
	apply    map[string]any
	applyErr error
	calls    []string
	woken    bool
}

func (f *fakeWake) wake() error { f.woken = true; return nil }
func (f *fakeWake) version() (string, bool) {
	v := f.vers[0]
	if len(f.vers) > 1 {
		f.vers = f.vers[1:]
	}
	return v, v != ""
}
func (f *fakeWake) call(m, p string, body []byte, _ time.Duration) (map[string]any, error) {
	f.calls = append(f.calls, strings.TrimPrefix(p, "/api/"))
	switch p {
	case "/api/update/check":
		return f.check, nil
	case "/api/update/apply":
		return f.apply, f.applyErr
	case "/api/index/refresh":
		return map[string]any{"entries": float64(7)}, nil
	}
	return map[string]any{}, nil
}
func (f *fakeWake) pause(time.Duration) bool { return true }

func TestWakeSteps(t *testing.T) {
	avail := map[string]any{"available": true, "latest": "2.0.0"}
	run := func(f *fakeWake, task *wakeTask) (string, string, string) {
		level, title, _, done := runWakeSteps(f, task, func() {}, func() {}, time.Minute)
		if !done {
			t.Fatal("not done")
		}
		return level, title, strings.Join(f.calls, " ")
	}
	// installs and the device sleeps by itself
	f := &fakeWake{vers: []string{"", "", "1.0.0", "1.0.0", "2.0.0"}, check: avail, apply: map[string]any{"version": "2.0.0", "sleepAfter": true}}
	_, title, calls := run(f, &wakeTask{Kind: "install", Sleep: true})
	if !f.woken || title != "" || calls != "update/check update/apply" {
		t.Fatalf("self sleep: %v %q %q", f.woken, title, calls)
	}
	// an older version that does not sleep by itself is told to
	f = &fakeWake{vers: []string{"1.0.0", "2.0.0"}, check: avail, apply: map[string]any{"version": "2.0.0"}}
	if _, _, calls = run(f, &wakeTask{Kind: "install", Sleep: true}); calls != "update/check update/apply power" {
		t.Fatalf("old version: %q", calls)
	}
	// a failed install is said, and the device goes back to sleep
	f = &fakeWake{vers: []string{"1.0.0"}, check: avail, applyErr: errors.New("disk full")}
	level, _, calls := run(f, &wakeTask{Kind: "install", Sleep: true})
	if level != "warning" || !strings.HasSuffix(calls, "apply power") {
		t.Fatalf("failed install: %s %q", level, calls)
	}
	// never comes back on the new version: left as it is
	f = &fakeWake{vers: []string{"1.0.0"}, check: avail, apply: map[string]any{"version": "2.0.0"}}
	if level, _, calls = run(f, &wakeTask{Kind: "install", Sleep: true}); level != "warning" || strings.Contains(calls, "power") {
		t.Fatalf("unconfirmed: %s %q", level, calls)
	}
	// taken up again after a restart: only waits, does not install twice
	f = &fakeWake{vers: []string{"2.0.0"}}
	if _, _, calls = run(f, &wakeTask{Kind: "install", Sleep: true, Target: "2.0.0"}); calls != "power" || f.woken {
		t.Fatalf("resumed: %q", calls)
	}
	// index, then sleep
	f = &fakeWake{vers: []string{"", "1.0.0"}}
	if _, _, calls = run(f, &wakeTask{Kind: "index", Sleep: true}); calls != "index/refresh power" {
		t.Fatalf("index: %q", calls)
	}
}

func TestHoldFor(t *testing.T) {
	a := &App{power: &PowerState{}}
	a.holdFor(time.Minute)
	if a.power.awakeUntil < time.Now().Unix()+50 {
		t.Fatal("not held")
	}
	a.dropHold()
	if a.power.awakeUntil != 0 {
		t.Fatal("still held")
	}
}

func TestFollowsPartner(t *testing.T) {
	for _, c := range []struct {
		ver, from, mine string
		want            bool
	}{
		{"2.0.0", "1.0.0", "1.0.0", true},  // both behind
		{"2.0.0", "1.0.0", "2.0.0", false}, // this one has it already
		{"2.0.0", "2.0.0", "1.0.0", false}, // the partner installs nothing
		{"", "1.0.0", "1.0.0", false},
	} {
		if got := followsPartner(c.ver, c.from, c.mine); got != c.want {
			t.Fatalf("%+v: %v", c, got)
		}
	}
}
