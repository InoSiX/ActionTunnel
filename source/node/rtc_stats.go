package main

// ---------- what happened to a connection ----------
//
// Every WebRTC activity (Play Together, voice, screen share, remote screen, controllers) writes
// the same few facts to the service log when its connection drops or fails: the router port it
// had, the path it took or could not find, and what the other side reported. Settings › General ›
// Diagnostics › Download logs carries them.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/pion/webrtc/v4"
)

// rtcTrouble logs a connection that dropped or failed; the other states are left alone.
// extra (may be nil) adds what the activity knows itself.
func rtcTrouble(what string, pc *webrtc.PeerConnection, port *rtcUPNPMapping, st webrtc.PeerConnectionState, extra ...func() string) {
	if st != webrtc.PeerConnectionStateDisconnected && st != webrtc.PeerConnectionStateFailed {
		return
	}
	line := what + ": connection " + st.String() + "; " + rtcPath(pc, port)
	for _, f := range extra {
		if f != nil {
			line += "; " + f()
		}
	}
	logf("webrtc: %s", line)
}

// rtcNominatedPath returns the active nominated ICE candidate pair summary, or "".
func rtcNominatedPath(pc *webrtc.PeerConnection) string {
	if pc == nil {
		return ""
	}
	stats := pc.GetStats()
	kind := func(id string) string {
		if c, ok := stats[id].(webrtc.ICECandidateStats); ok {
			return c.CandidateType.String() + "/" + c.Protocol
		}
		return "?"
	}
	for _, s := range stats {
		if p, ok := s.(webrtc.ICECandidatePairStats); ok && p.Nominated {
			return fmt.Sprintf("path %s to %s, round trip %s", kind(p.LocalCandidateID), kind(p.RemoteCandidateID),
				time.Duration(p.CurrentRoundTripTime*float64(time.Second)).Round(time.Millisecond))
		}
	}
	return ""
}

// rtcPath: the router port, and the path in use or what each side had to offer.
func rtcPath(pc *webrtc.PeerConnection, port *rtcUPNPMapping) string {
	return rtcPathWithFallback(pc, port, "")
}

// rtcPathWithFallback is rtcPath, using a path snapshotted while connected if none is nominated at close.
func rtcPathWithFallback(pc *webrtc.PeerConnection, port *rtcUPNPMapping, saved string) string {
	var out string
	switch {
	case port == nil:
		out = "no router port"
	case !port.mapped:
		out = "UDP " + strconv.Itoa(port.port) + " not mapped on the router"
	case port.extIP == "":
		out = "UDP " + strconv.Itoa(port.port) + " mapped, router has no public address"
	default:
		out = "UDP " + strconv.Itoa(port.port) + " mapped on the router"
	}
	if p := rtcNominatedPath(pc); p != "" {
		return out + "; " + p
	}
	if saved != "" {
		return out + "; " + saved
	}
	return out + "; no path found (this PC offered " + rtcCandidates(pc.LocalDescription()) +
		", the other side " + rtcCandidates(pc.RemoteDescription()) + ")"
}

// rtcCandidates counts a description's addresses by kind, without naming them.
func rtcCandidates(d *webrtc.SessionDescription) string {
	n := map[string]int{}
	if d != nil {
		for _, l := range strings.Split(d.SDP, "\n") {
			f := strings.Fields(l)
			if len(f) > 7 && strings.HasPrefix(f[0], "a=candidate:") && f[6] == "typ" {
				n[f[7]]++
			}
		}
	}
	var l []string
	for k, v := range n {
		l = append(l, strconv.Itoa(v)+" "+k)
	}
	if len(l) == 0 {
		return "none"
	}
	sort.Strings(l)
	return strings.Join(l, " + ")
}

// noteLoss keeps what the viewer's receiver reports say (fraction is out of 256).
func (s *rtcSession) noteLoss(fraction uint8, total uint32) {
	now := int64(fraction) * 100 / 256
	s.lossNow.Store(now)
	s.lossAt.Store(time.Now().UnixNano())
	if now > s.lossWorst.Load() {
		s.lossWorst.Store(now)
	}
	s.lossTotal.Store(int64(total))
}

func (s *rtcSession) viewerReports() string {
	s.mu.Lock()
	dc265 := s.vdc != nil && s.codec == "h265"
	s.mu.Unlock()
	if dc265 {
		return fmt.Sprintf("H.265 on video channel (no RTCP stats); %d pictures sent, %d skipped",
			s.frames.Load(), s.skipped.Load())
	}
	return fmt.Sprintf("picture loss now %d %%, worst %d %%, %d packets in all, %d full pictures asked for; %d pictures sent, %d skipped",
		s.lossNow.Load(), s.lossWorst.Load(), s.lossTotal.Load(), s.keyAsks.Load(), s.frames.Load(), s.skipped.Load())
}

// rtcPortsHeld names what holds the router ports here; called with rtcUPNPMu held.
func rtcPortsHeld() string {
	var l []string
	for room, p := range rtcRoomPorts {
		l = append(l, strconv.Itoa(p.port)+" "+room)
	}
	if len(l) == 0 {
		return "none"
	}
	sort.Strings(l)
	return strings.Join(l, ", ")
}

// logText: a browser's words made safe for one line of the log.
func logText(s string, n int) string {
	r := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
