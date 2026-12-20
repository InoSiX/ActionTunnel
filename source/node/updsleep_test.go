package main

import (
	"testing"
	"time"
)

// Wake › Install › Sleep (0.10.0): the device remembers to sleep after the restart, once.
func TestUpdateSleepAfterRemembered(t *testing.T) {
	a := newTestApp(t)
	a.markUpdating("999.0.0", true)
	s := a.loadUpdState()
	if s == nil || !s.SleepAfter {
		t.Fatalf("sleepAfter not saved: %+v", s)
	}
	if !s.takeSleepAfter(time.Now()) || s.SleepAfter {
		t.Fatal("want one sleep, then the flag cleared")
	}
	if s.takeSleepAfter(time.Now()) {
		t.Fatal("slept twice")
	}
	a.markUpdating("999.0.0", true)
	if a.loadUpdState().takeSleepAfter(time.Now().Add(time.Hour)) {
		t.Fatal("a stale request put it to sleep")
	}
	a.markUpdating("999.0.0", false)
	if a.loadUpdState().SleepAfter {
		t.Fatal("sleepAfter set without being asked")
	}
}
