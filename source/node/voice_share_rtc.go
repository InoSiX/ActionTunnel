package main

// ---------- a browser's screen share as a real WebRTC video stream ----------
//
// A page (the applet, a browser, the apps' web pages) sends its shared screen to the voice
// server as a video track: the browser's own encoder then follows the connection (it lowers
// the data rate when packets are lost or queue up, and sends lost packets again). The server
// puts the pictures together again and passes them on exactly as frames that came over the
// voice connection (voice_sfu_video.go), so viewers need nothing new. Offer and answer travel
// inside the voice connection (mShareSig). A page keeps sending frames the old way until the
// server says pictures have arrived, and goes back to that when the connection fails.

import (
	"encoding/json"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

const (
	sharePubWait    = 600 * time.Millisecond // for a lost packet to be sent again
	sharePubHeld    = 1500                   // packets held while waiting
	sharePubKeyWait = 500 * time.Millisecond // between asks for a full picture
)

type sharePub struct {
	pc    *webrtc.PeerConnection
	upnp  *rtcUPNPMapping
	live  atomic.Bool // pictures have arrived this way: frames on the voice connection are stale
	ssrc  atomic.Uint32
	once  sync.Once
	mu    sync.Mutex
	asked time.Time
}

func (p *sharePub) close() {
	if p == nil {
		return
	}
	p.once.Do(func() {
		p.live.Store(false)
		go func() {
			p.pc.Close()
			p.upnp.close()
		}()
	})
}

// askKey asks the sharer's browser for a full picture (it takes no other way to be asked).
func (p *sharePub) askKey() {
	p.mu.Lock()
	defer p.mu.Unlock()
	ssrc := p.ssrc.Load()
	if ssrc == 0 || time.Since(p.asked) < sharePubKeyWait {
		return
	}
	p.asked = time.Now()
	go p.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}})
}

// askSharerLocked: a full picture is needed from this sharer, whichever way it sends.
func askSharerLocked(s *mumbleSess) {
	if p := s.pub; p != nil && p.live.Load() {
		p.askKey()
		return
	}
	s.queue(mVideoKey, nil)
}

// sharePubSig: a sharer's offer, or (with none) that it stops sending this way.
func (ms *mumbleServer) sharePubSig(s *mumbleSess, b []byte) {
	var in struct {
		SDP string `json:"sdp"`
	}
	if json.Unmarshal(b, &in) != nil {
		return
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if in.SDP == "" {
		s.pub.close()
		s.pub = nil
		return
	}
	if time.Since(s.pubAsked) < time.Second || ms.isWatchSessLocked(s) {
		return
	}
	s.pubAsked = time.Now()
	go func() {
		p, ans, err := ms.sharePubOpen(s, in.SDP)
		if err != nil {
			logf("voice: WebRTC screen share of %s: %v (it goes the other way)", s.name, err)
			ms.mu.Lock()
			s.pubTell(map[string]any{"k": "end"})
			ms.mu.Unlock()
			return
		}
		ms.mu.Lock()
		defer ms.mu.Unlock()
		if ms.sess[s.id] != s {
			p.close()
			return
		}
		s.pub.close()
		s.pub = p
		s.pubTell(map[string]any{"k": "answer", "sdp": ans})
	}()
}

func (s *mumbleSess) pubTell(v map[string]any) {
	b, _ := json.Marshal(v)
	s.queue(mShareSig, b)
}

func (ms *mumbleServer) sharePubOpen(s *mumbleSess, offer string) (*sharePub, string, error) {
	m := &webrtc.MediaEngine{}
	// H.264 only, and no separate stream for packets sent again: they come as they were
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
			SDPFmtpLine:  "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e034",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}},
		},
		PayloadType: 102,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, "", err
	}
	// asks for lost packets again, and tells the sender how they arrive (its rate follows that)
	ic := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, ic); err != nil {
		return nil, "", err
	}
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(6*time.Second, 20*time.Second, 2*time.Second)
	var upnp *rtcUPNPMapping
	if !sfuNoUPnP.Load() {
		upnp = rtcUPNPOpen(&se, sfuShareMapName)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ic), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(ms.a.rtcICE())})
	if err != nil {
		upnp.close()
		return nil, "", err
	}
	p := &sharePub{pc: pc, upnp: upnp}
	fail := func(err error) (*sharePub, string, error) {
		p.close()
		return nil, "", err
	}
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if tr.Kind() != webrtc.RTPCodecTypeVideo {
			return
		}
		p.ssrc.Store(uint32(tr.SSRC()))
		var join h264Join
		for {
			pkt, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			frames, needKey := join.add(pkt, time.Now())
			if needKey {
				p.askKey()
			}
			for _, f := range frames {
				ms.sharePubFrame(s, p, f)
			}
		}
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		rtcTrouble("screen share of "+s.name, pc, upnp, st)
		if st != webrtc.PeerConnectionStateFailed && st != webrtc.PeerConnectionStateClosed {
			return
		}
		ms.mu.Lock()
		defer ms.mu.Unlock()
		p.close()
		if s.pub == p {
			s.pub = nil
			s.pubTell(map[string]any{"k": "end"})
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return fail(err)
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		return fail(err)
	}
	gathered := rtcGathered(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		return fail(err)
	}
	gathered()
	return p, upnp.advertise(pc.LocalDescription().SDP), nil
}

// sharePubFrame: a whole picture ([flags][data]) that came on the track.
func (ms *mumbleServer) sharePubFrame(s *mumbleSess, p *sharePub, frame []byte) {
	ms.mu.Lock()
	if s.pub != p || s.share == "" || s.cam {
		ms.mu.Unlock()
		return
	}
	first := !p.live.Swap(true)
	if first {
		s.pubTell(map[string]any{"k": "live"})
	}
	ms.mu.Unlock()
	ms.sfuFrameIn(s, frame)
}

// h264Join puts RTP packets back into whole H.264 pictures, in order. A packet that is still
// missing after a moment is given up: the pictures that build on it are skipped up to the
// next full one, which is asked for.
type h264Join struct {
	held    map[uint16]*rtp.Packet
	next    uint16
	started bool
	synced  bool      // a full picture went out and nothing is missing since
	stuck   time.Time // since when the next packet has been missing
}

func (j *h264Join) add(p *rtp.Packet, now time.Time) (frames [][]byte, needKey bool) {
	if !j.started {
		j.started, j.next, j.held = true, p.SequenceNumber, map[uint16]*rtp.Packet{}
	}
	if int16(p.SequenceNumber-j.next) < 0 {
		return nil, false
	}
	j.held[p.SequenceNumber] = p
	for {
		// from next: fill-only packets (the sender probing its rate) are passed over
		for q := j.held[j.next]; q != nil && len(q.Payload) == 0; q = j.held[j.next] {
			delete(j.held, j.next)
			j.next++
		}
		end, whole := j.next, false
		for q := j.held[end]; q != nil; q = j.held[end] {
			if q.Marker {
				whole = true
				break
			}
			end++
		}
		if !whole {
			break
		}
		var dep codecs.H264Packet
		frame := []byte{0}
		var nals uint32
		for q := j.next; ; q++ {
			if pl := j.held[q].Payload; len(pl) > 0 {
				b, err := dep.Unmarshal(pl)
				if err == nil {
					frame = append(frame, b...)
				}
			}
			delete(j.held, q)
			if q == end {
				break
			}
		}
		j.next, j.stuck = end+1, time.Time{}
		for i := 1; i+3 < len(frame); i++ {
			if frame[i] == 0 && frame[i+1] == 0 && frame[i+2] == 1 {
				nals |= 1 << (frame[i+3] & 31)
			}
		}
		if nals&(1<<5) != 0 && nals&(1<<7) != 0 { // a full picture with its description
			frame[0], j.synced = 1, true
		}
		if j.synced && len(frame) > 1 && len(frame) <= sfuFrameMax {
			frames = append(frames, frame)
		} else {
			j.synced, needKey = false, true
		}
	}
	if len(j.held) == 0 {
		j.stuck = time.Time{}
		return frames, needKey
	}
	if _, here := j.held[j.next]; here { // a picture still arriving
		end := j.next
		for j.held[end] != nil {
			end++
		}
		if len(j.held) == int(end-j.next) {
			j.stuck = time.Time{}
			return frames, needKey
		}
	}
	if j.stuck.IsZero() {
		j.stuck = now
	}
	if now.Sub(j.stuck) < sharePubWait && len(j.held) < sharePubHeld {
		return frames, needKey
	}
	// give up: go on after the last whole picture that is waiting
	var ends []int
	for seq, q := range j.held {
		if q.Marker {
			ends = append(ends, int(seq-j.next))
		}
	}
	if len(ends) == 0 {
		var all []int
		for seq := range j.held {
			all = append(all, int(seq-j.next))
		}
		ends = all
	}
	sort.Ints(ends)
	last := j.next + uint16(ends[len(ends)-1])
	for seq := range j.held {
		if int16(seq-last) <= 0 {
			delete(j.held, seq)
		}
	}
	j.next, j.synced, j.stuck = last+1, false, time.Time{}
	return frames, true
}
