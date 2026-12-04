package main

import (
	"strings"
	"testing"
	"time"
)

// 0.7.9: the room's chat channel comes from the file's name; the host's seat passes on when
// they leave, and an empty room closes.
func TestWatchChanAndHost(t *testing.T) {
	c := watchChan("My Holiday Video (2024).mkv", func(string) bool { return false })
	if c != "#watch-my-holiday-video-2024" || !chatNameRe.MatchString(c) {
		t.Fatalf("channel %q", c)
	}
	taken := map[string]bool{c: true}
	if c2 := watchChan("My Holiday Video (2024).mkv", func(s string) bool { return taken[s] }); c2 != c+"-2" {
		t.Fatalf("second channel %q", c2)
	}
	long := watchChan(strings.Repeat("ä", 80)+".mp4", func(string) bool { return false })
	if !chatNameRe.MatchString(long) {
		t.Fatalf("long name gives a bad channel %q", long)
	}
	r := &watchRoom{ID: "r1", Host: "a@pc", HostUser: "a", members: map[string]*watchMember{}}
	r.joinLocked("a@pc", "a")
	r.joinLocked("b@phone", "b")
	r.joinLocked("c@pc", "c")
	watchLeaveLocked(r, "a@pc")
	if r.Host != "b@phone" || r.HostUser != "b" {
		t.Fatalf("host after leaving: %s", r.Host)
	}
	watchHub.Lock()
	watchHub.rooms["r1"] = r
	for _, m := range r.members {
		m.seen = time.Now().Add(-time.Minute)
	}
	watchPruneLocked()
	_, still := watchHub.rooms["r1"]
	watchHub.Unlock()
	if still {
		t.Fatal("a room nobody is in stays open")
	}
}
