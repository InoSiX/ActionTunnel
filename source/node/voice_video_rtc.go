package main

// ---------- WebRTC H.264 video transport for Voice Screen Share ----------
//
// Sends one sharer's Annex B H.264 frames over a dedicated Pion WebRTC video track
// (one PeerConnection per viewer/sharer pair, so multiple sharers work with zero
// renegotiation and zero offer glare). Uses TrackLocalStaticRTP with real monotonic
// 90 kHz timestamps so variable frame intervals never drift or burst.

import (
	"math/rand/v2"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

type voiceVideoPeer struct {
	mu      sync.Mutex
	pc      *webrtc.PeerConnection
	track   *webrtc.TrackLocalStaticRTP
	pay     *codecs.H264Payloader
	ssrc    uint32
	seq     uint16
	t0      time.Time
	lastTS  uint32
	lastKey time.Time
	waitKey bool
	open    bool
	closed  bool
	onClose func()
}

func (v *voiceVideoPeer) isOpen() bool {
	if v == nil {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.open && !v.closed
}

// writeH264 packetizes one complete Annex B H.264 access unit and sends it over RTP.
// Returns true if the peer took the frame (so the caller can skip the WS duplicate).
func (v *voiceVideoPeer) writeH264(key bool, data []byte) bool {
	if v == nil || len(data) == 0 {
		return false
	}
	v.mu.Lock()
	if v.closed || !v.open || v.track == nil {
		v.mu.Unlock()
		return false
	}
	if v.waitKey {
		if !key {
			v.mu.Unlock()
			return true // suppress stale P-frames on WS while waiting for our first WebRTC IDR
		}
		v.waitKey = false
	}
	now := time.Now()
	if v.t0.IsZero() {
		v.t0 = now
	}
	ts := uint32(now.Sub(v.t0).Seconds() * 90000)
	if v.lastTS != 0 && ts <= v.lastTS {
		ts = v.lastTS + 1
	}
	v.lastTS = ts

	payloads := v.pay.Payload(1200, data)
	if len(payloads) == 0 {
		v.mu.Unlock()
		return true
	}
	tr := v.track
	ssrc := v.ssrc
	pkts := make([]*rtp.Packet, len(payloads))
	for i, pl := range payloads {
		v.seq++
		pkts[i] = &rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				PayloadType:    102,
				Marker:         i == len(payloads)-1,
				SequenceNumber: v.seq,
				Timestamp:      ts,
				SSRC:           ssrc,
			},
			Payload: pl,
		}
	}
	v.mu.Unlock()

	for _, pkt := range pkts {
		if err := tr.WriteRTP(pkt); err != nil {
			v.close()
			return false
		}
	}
	return true
}

func (v *voiceVideoPeer) close() {
	if v == nil {
		return
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	v.open = false
	pc := v.pc
	v.pc = nil
	v.track = nil
	cb := v.onClose
	v.onClose = nil
	v.mu.Unlock()
	if pc != nil {
		_ = pc.Close()
	}
	if cb != nil {
		cb()
	}
}

// voiceVideoRTCOpen accepts a browser's recvonly H.264 SDP offer for one sharer's screen
// and returns the peer + SDP answer. reqKey asks that sharer for a fresh IDR.
// upnp: the name of a router port to share, or "" for none.
func (a *App) voiceVideoRTCOpen(offerSDP string, reqKey func(), onClose func(), upnp string) (*voiceVideoPeer, string, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:     webrtc.MimeTypeH264,
			ClockRate:    90000,
			SDPFmtpLine:  "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}},
		},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, "", err
	}
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(6*time.Second, 20*time.Second, 2*time.Second)
	var port *rtcUPNPMapping
	if upnp != "" {
		port = rtcUPNPOpen(&se, upnp)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(a.rtcICE())})
	if err != nil {
		port.close()
		return nil, "", err
	}

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:    webrtc.MimeTypeH264,
		ClockRate:   90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
	}, "video", "vshare")
	if err != nil {
		_ = pc.Close()
		port.close()
		return nil, "", err
	}

	snd, err := pc.AddTrack(track)
	if err != nil {
		_ = pc.Close()
		port.close()
		return nil, "", err
	}

	v := &voiceVideoPeer{
		pc:      pc,
		track:   track,
		pay:     &codecs.H264Payloader{},
		ssrc:    rand.Uint32(),
		waitKey: true,
		onClose: func() {
			port.close()
			if onClose != nil {
				onClose()
			}
		},
	}

	askKey := func() {
		if reqKey == nil {
			return
		}
		v.mu.Lock()
		now := time.Now()
		if v.closed || now.Sub(v.lastKey) < 400*time.Millisecond {
			v.mu.Unlock()
			return
		}
		v.lastKey = now
		v.mu.Unlock()
		reqKey()
	}

	go func() {
		for {
			pkts, _, err := snd.ReadRTCP()
			if err != nil {
				return
			}
			for _, p := range pkts {
				switch p.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					askKey()
				}
			}
		}
	}()

	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		rtcTrouble("voice shared picture", pc, port, st)
		switch st {
		case webrtc.PeerConnectionStateConnected:
			v.mu.Lock()
			if !v.closed {
				v.open = true
			}
			v.mu.Unlock()
			askKey()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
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
	return v, port.advertise(pc.LocalDescription().SDP), nil
}
