package main

import (
	"testing"
	"time"
)

func TestUpdateThatDidNotTakeIsHeldBack(t *testing.T) {
	now := time.Now()
	s := &updateState{To: "9.9.9", Result: "failed", Stuck: true, Done: now.Add(-time.Hour).Unix()}
	if !s.holdsBack("9.9.9", now) {
		t.Fatal("a fresh failed install is retried at once")
	}
	if s.holdsBack("9.9.10", now) || s.holdsBack("9.9.9", now.Add(24*time.Hour)) {
		t.Fatal("held back for another version, or for too long")
	}
	var none *updateState
	if none.holdsBack("9.9.9", now) {
		t.Fatal("no state holds back")
	}
}
