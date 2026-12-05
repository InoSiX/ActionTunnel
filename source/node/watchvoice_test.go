package main

import (
	"encoding/json"
	"testing"
	"time"
)

// Mumla opened from a media room on the phone lands in the room's voice channel.
func TestWatchVoiceForPhone(t *testing.T) {
	a, _ := mcpTestApp(t)
	b, _ := json.Marshal(DeviceRec{Name: "SM-S948U (Android)", Kind: "android", Owner: "six"})
	a.db.Recs[rkey("device", "ph1")] = &Record{Kind: "device", ID: "ph1", Ver: 1, Data: b}
	if dev := mumlaDev(mumlaTicket([]byte("k"), "six", "ph1", time.Now().Add(time.Hour).Unix())); dev != "ph1" {
		t.Fatalf("mumlaDev at3: %q", dev)
	}
	if dev := mumlaDev(mumlaTicketV2([]byte("k"), "six", "ph1", 123)); dev != "ph1" {
		t.Fatalf("mumlaDev at2: %q", dev)
	}
	if v := a.watchVoiceFor("six", "ph1"); v != "" {
		t.Fatalf("no room yet, got %q", v)
	}
	rm := &watchRoom{ID: "r1", Voice: "Watch: Movie", members: map[string]*watchMember{}, banned: map[string]bool{}}
	rm.members["six@SiX-PC"] = &watchMember{nick: "six@SiX-PC", user: "six", seen: time.Now()}
	rm.members["six@SM-S948U"] = &watchMember{nick: "six@SM-S948U", user: "six", seen: time.Now()}
	watchHub.Lock()
	watchHub.rooms["r1"] = rm
	watchHub.Unlock()
	defer func() { watchHub.Lock(); delete(watchHub.rooms, "r1"); watchHub.Unlock() }()
	if v := a.watchVoiceFor("six", "ph1"); v != "Watch: Movie" {
		t.Fatalf("phone in the room: got %q", v)
	}
	if v := a.watchVoiceFor("six", "nope"); v != "" {
		t.Fatalf("unknown phone: got %q", v)
	}
}
