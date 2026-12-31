package main

import (
	"math/bits"
	"time"
)

// ---------- Play Together: automatic picture quality ----------
//
// Each guest has an encoder of their own, so each gets their own amount of data. Once a second
// their connection is judged by the loss their browser reports and by how far their controller's
// round trip has risen (data queueing on the way). Only a pattern lowers the quality: 4 bad
// seconds out of the last 6. A long clean stretch raises it a step, to find out whether there is
// room; a step that has to be taken back makes the next try wait longer.

var playSteps = []int{25, 40, 60, 80, 100, 130, 170} // percent of the usual data

const (
	playRateUsual  = 4 // index of 100 %
	playRateSettle = 5 // seconds ignored after a change: the picture starts afresh
	playRateClean  = 30
	playRateLong   = 300
)

type playRate struct {
	off                 int   // steps from the usual
	seen                uint8 // the last 6 seconds, 1 = bad
	clean, settle, wait int
	base                int // the lowest round trip seen
	raised              time.Time
}

func (r *playRate) pct() int { return playSteps[playRateUsual+r.off] }

// second judges one second; true when the quality changed.
func (r *playRate) second(loss int64, ping int, now time.Time) bool {
	if ping > 0 && (r.base == 0 || ping < r.base) {
		r.base = ping
	}
	if r.settle > 0 {
		r.settle--
		return false
	}
	bad := loss >= 3 || ping > 0 && ping > r.base+80
	r.seen = r.seen << 1 & 0x3f
	if bad {
		r.seen |= 1
		r.clean = 0
	} else {
		r.clean++
	}
	if r.wait == 0 {
		r.wait = playRateClean
	}
	switch {
	case bits.OnesCount8(r.seen) >= 4 && playRateUsual+r.off > 0:
		if now.Sub(r.raised) < time.Minute {
			r.wait = min(r.wait*2, playRateLong)
		}
		r.off--
		if loss >= 10 && playRateUsual+r.off > 0 {
			r.off--
		}
	case r.clean >= r.wait && playRateUsual+r.off < len(playSteps)-1:
		r.off++
		r.raised = now
	default:
		return false
	}
	r.seen, r.clean, r.settle = 0, 0, playRateSettle
	return true
}

// playPct: the data a guest gets now.
func playPct(l *playLink, g *playGuest) int {
	if l.Pct > 0 {
		return l.Pct
	}
	return g.rate.pct()
}

// playRateLocked looks at each connected guest of an automatic room, once a second, and
// adjusts the shared room encoder(s) to the minimum rate needed by their subscribers.
func playRateLocked(l *playLink, now time.Time) {
	if l.Pct > 0 {
		return
	}
	for _, g := range playPlayersLocked(l.ID) {
		v, ok := rtcSessions.Load(g.rtc)
		if !ok || g.rtc == "" {
			continue
		}
		s := v.(*rtcSession)
		at := s.lossAt.Load()
		if at == 0 {
			continue // no picture there yet
		}
		var loss int64
		if now.Sub(time.Unix(0, at)) < 3*time.Second {
			loss = s.lossNow.Load()
		}
		if g.rate.second(loss, g.ping, now) {
			logf("play together: %s's picture now gets %d%% of the usual data (loss %d%%, round trip %d ms)", g.name, g.rate.pct(), loss, g.ping)
			l.ver++
		}
	}
	playEncoderMinPctLocked(l)
}
