package main

import (
	"strings"
	"testing"
	"time"
)

func TestVoiceHealthLog(t *testing.T) {
	var h voiceHealth
	now := time.Now()
	if s := h.note(now, 200, 1, 1, 0, 50, "udp"); s != "" {
		t.Fatalf("a good spell was logged: %q", s)
	}
	s := h.note(now.Add(5*time.Second), 520, 1, 2, 0, 170, "tcp")
	for _, want := range []string{"ping 520 ms", "3 late", "170 ms held", "over tcp"} {
		if !strings.Contains(s, want) {
			t.Fatalf("%q lacks %q", s, want)
		}
	}
	if s := h.note(now.Add(10*time.Second), 600, 1, 4, 1, 200, "x\n"); s != "" {
		t.Fatalf("logged again too soon: %q", s)
	}
	s = h.note(now.Add(40*time.Second), 200, 1, 0, 0, 90, "x\n")
	if !strings.Contains(s, "4 late, 1 dropped") || !strings.Contains(s, "over ?") {
		t.Fatalf("what came in between was lost: %q", s)
	}
}
