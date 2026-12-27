package main

import (
	"fmt"
	"time"
)

// A voice page's ping also says how its audio has been doing since the ping before. When that
// is bad, a line goes to the log, so a choppy spell can be looked into afterwards.
type voiceHealth struct {
	logged      time.Time
	late, drops int // not yet written to the log
}

const (
	voiceSlowRTT  = 400 // ms from the page to this device
	voiceManyLate = 3   // late pieces of audio since the last line
	voiceLogEvery = 30 * time.Second
)

// note takes one ping's figures and returns the line to log, or "" for nothing to say.
func (h *voiceHealth) note(now time.Time, rtt, server int64, late, drops, hold int, via string) string {
	h.late += min(max(late, 0), 10000)
	h.drops += min(max(drops, 0), 10000)
	if (rtt < voiceSlowRTT && h.late < voiceManyLate && h.drops == 0) || now.Sub(h.logged) < voiceLogEvery {
		return ""
	}
	if via != "webrtc" && via != "udp" && via != "tcp" {
		via = "?"
	}
	s := fmt.Sprintf("ping %d ms (server %d ms), %d late, %d dropped, %d ms held, audio over %s",
		rtt, server, h.late, h.drops, min(max(hold, 0), 10000), via)
	h.logged, h.late, h.drops = now, 0, 0
	return s
}
