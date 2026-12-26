package main

// ---------- WebRTC UDP voice transport (optional fast path) ----------
//
// Carries the same 20 ms Opus frames as /api/mumble over an unordered, never-retransmitted
// WebRTC DataChannel ("voice": SCTP over DTLS over UDP). Signaling rides on the existing
// WebSocket so zero-account tunnels (Cloudflare Quick Tunnel / localhost.run) keep working
// unchanged. When UDP/TURN is unavailable or drops, both sides fall back silently to the
// existing WebSocket/TCP path.

import (
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

type voiceRTCPeer struct {
	mu     sync.Mutex
	pc     *webrtc.PeerConnection
	dc     *webrtc.DataChannel
	closed bool
}

func (v *voiceRTCPeer) send(b []byte) bool {
	if v == nil {
		return false
	}
	v.mu.Lock()
	dc := v.dc
	closed := v.closed
	v.mu.Unlock()
	if closed || dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	return dc.Send(b) == nil
}

func (v *voiceRTCPeer) close() {
	if v == nil {
		return
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	pc, dc := v.pc, v.dc
	v.dc, v.pc = nil, nil
	v.mu.Unlock()
	if dc != nil {
		dc.Close()
	}
	if pc != nil {
		pc.Close()
	}
}

// voiceRTCOpen accepts a browser's SDP offer for the unordered "voice" DataChannel, using
// the cluster's existing STUN/TURN configuration (rtcICE). Returns the peer and SDP answer.
func (a *App) voiceRTCOpen(offerSDP string, onVoice func([]byte)) (*voiceRTCPeer, string, error) {
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(6*time.Second, 20*time.Second, 2*time.Second)
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(a.rtcICE())})
	if err != nil {
		return nil, "", err
	}
	v := &voiceRTCPeer{pc: pc}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "voice" {
			return
		}
		v.mu.Lock()
		if v.closed {
			v.mu.Unlock()
			dc.Close()
			return
		}
		v.dc = dc
		v.mu.Unlock()
		dc.OnMessage(func(m webrtc.DataChannelMessage) {
			if m.IsString || len(m.Data) < 2 || len(m.Data) > 4001 || m.Data[0] > 1 {
				return
			}
			if onVoice != nil {
				onVoice(m.Data)
			}
		})
		dc.OnClose(func() {
			v.mu.Lock()
			if v.dc == dc {
				v.dc = nil
			}
			v.mu.Unlock()
		})
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			v.close()
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offerSDP}); err != nil {
		v.close()
		return nil, "", err
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		v.close()
		return nil, "", err
	}
	gathered := rtcGathered(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		v.close()
		return nil, "", err
	}
	gathered()
	return v, pc.LocalDescription().SDP, nil
}
