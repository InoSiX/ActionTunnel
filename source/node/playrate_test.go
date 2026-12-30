package main

import (
	"testing"
	"time"
)

func TestPlayRate(t *testing.T) {
	now := time.Now()
	var r playRate
	run := func(n int, loss int64, ping int) {
		for range n {
			now = now.Add(time.Second)
			r.second(loss, ping, now)
		}
	}
	run(10, 0, 40)
	run(2, 8, 40) // a few missed frames
	run(4, 0, 40)
	if r.pct() != 100 {
		t.Fatalf("a short burst changed the quality: %d%%", r.pct())
	}
	run(4, 5, 40) // a pattern
	if r.pct() != 80 {
		t.Fatalf("lasting loss: %d%%, want 80", r.pct())
	}
	run(playRateSettle+4, 0, 200) // queueing shows as a longer round trip
	if r.pct() != 60 {
		t.Fatalf("lasting delay: %d%%, want 60", r.pct())
	}
	run(playRateSettle+playRateClean, 0, 40)
	if r.pct() != 80 {
		t.Fatalf("a clean stretch: %d%%, want 80", r.pct())
	}
	run(playRateSettle+4, 20, 40) // taken back at once: the next try waits longer
	if r.pct() != 40 || r.wait != 2*playRateClean {
		t.Fatalf("after a failed raise: %d%%, wait %d", r.pct(), r.wait)
	}
}
