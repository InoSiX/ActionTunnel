package main

// ---------- voice over WebRTC, straight from the voice server ----------
//
// A page that joins the cluster's own voice server also opens a WebRTC connection to that
// server itself (the offer and answer travel inside the voice connection, mVoiceSig). Its
// microphone frames go up an unordered, never-resent data channel, and everyone it hears
// arrives as a real audio track, one per person, so the browser orders the packets, evens out
// their timing and conceals the lost ones. Nothing is mixed or re-encoded here.
//
// Every way in and out keeps working: a page without this connection (or an older one, the
// phone app, Mumla) gets voice as before, and can talk with those who have it.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

const (
	sfuSlots      = 12 // people one listener gets as tracks; more than that come the old way
	sfuPulse      = 200 * time.Millisecond
	sfuSlotIdle   = 2 * time.Second // a slot silent this long may be given to someone else
	sfuNewSpurt   = 100 * time.Millisecond
	sfuRemapEvery = 20 * time.Minute // the router's mapping is asked for again (its lease is an hour)
)

type sfuSlot struct {
	track *webrtc.TrackLocalStaticRTP
	// under mumbleServer.mu
	session uint32
	used    time.Time
	pulse   time.Time
	// the writer's own
	owner  uint32
	seq    uint16
	ts     uint32
	srcSeq uint64
	at     time.Time
}

type sfuFrame struct {
	slot    *sfuSlot
	session uint32
	seq     uint64 // Mumble's: in 10 ms steps
	opus    []byte
	at      time.Time
}

type sfuPeer struct {
	pc    *webrtc.PeerConnection
	slots []*sfuSlot
	open  atomic.Bool
	out   chan sfuFrame
	done  chan struct{}
	once  sync.Once
}

func (p *sfuPeer) close() {
	if p == nil {
		return
	}
	p.once.Do(func() {
		p.open.Store(false)
		close(p.done)
		go func() {
			p.pc.Close()
			sfuNet.release()
		}()
	})
}

// sfuNet: the one UDP port all these connections share, forwarded on the router (UPnP) while
// anyone uses it.
var sfuNet sfuNetT

type sfuNetT struct {
	mu   sync.Mutex
	n    int
	se   webrtc.SettingEngine
	upnp *rtcUPNPMapping
	ext  string // the router's outside address, when the port is forwarded
	stop chan struct{}
}

const sfuMapName = "Action Tunnel voice"

func (s *sfuNetT) acquire() (se webrtc.SettingEngine, port int, ext string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n == 0 {
		s.se = webrtc.SettingEngine{}
		s.se.SetICETimeouts(6*time.Second, 20*time.Second, 2*time.Second)
		s.ext, s.stop = "", make(chan struct{})
		s.upnp = nil
		if !sfuNoUPnP.Load() {
			s.upnp = rtcUPNPOpen(&s.se, sfuMapName)
		}
		if s.upnp != nil && s.upnp.mapped {
			if ip, err := upnpExternalIP(); err == nil {
				s.ext = ip
			}
			go func(port int, stop chan struct{}) {
				t := time.NewTicker(sfuRemapEvery)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case <-t.C:
						if err := upnpMapExact(port, port, "UDP", sfuMapName); err != nil {
							logf("voice: the router did not renew UDP %d: %v", port, err)
						}
					}
				}
			}(s.upnp.port, s.stop)
		}
	}
	s.n++
	if s.upnp != nil {
		port = s.upnp.port
	}
	return s.se, port, s.ext
}

func (s *sfuNetT) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n == 0 {
		return
	}
	if s.n--; s.n == 0 {
		close(s.stop)
		s.upnp.close()
		s.upnp = nil
	}
}

// sfuNoUPnP: tests leave the router alone.
var sfuNoUPnP atomic.Bool

// sfuOutsideCandidate adds the router's forwarded address to an answer: STUN alone would name
// the port the router picks for outgoing packets, not the one that was opened.
func sfuOutsideCandidate(sdp, ext string, port int) string {
	if ext == "" || port == 0 {
		return sdp
	}
	line := fmt.Sprintf("a=candidate:9001 1 udp 1694498815 %s %d typ srflx raddr 0.0.0.0 rport 0\r\n", ext, port)
	i := strings.Index(sdp, "a=candidate:")
	if i < 0 {
		return sdp
	}
	return sdp[:i] + line + sdp[i:]
}

// sfuSig: a client's offer. Answered on its voice connection.
func (ms *mumbleServer) sfuSig(s *mumbleSess, b []byte) {
	var in struct {
		SDP string `json:"sdp"`
	}
	if json.Unmarshal(b, &in) != nil || in.SDP == "" {
		return
	}
	ms.mu.Lock()
	tooSoon := time.Since(s.sfuAsked) < 2*time.Second
	if !tooSoon {
		s.sfuAsked = time.Now()
	}
	ms.mu.Unlock()
	if tooSoon {
		return
	}
	go func() {
		p, ans, err := ms.sfuOpen(s, in.SDP)
		if err != nil {
			logf("voice: WebRTC for %s: %v (voice goes the other way)", s.name, err)
			return
		}
		ms.mu.Lock()
		defer ms.mu.Unlock()
		if ms.sess[s.id] != s {
			p.close()
			return
		}
		s.sfu.close()
		s.sfu = p
		s.sfuTell(map[string]any{"k": "answer", "sdp": ans})
		ms.sfuAssignLocked()
	}()
}

func (s *mumbleSess) sfuTell(v map[string]any) {
	b, _ := json.Marshal(v)
	s.queue(mVoiceSig, b)
}

func (ms *mumbleServer) sfuOpen(s *mumbleSess, offer string) (*sfuPeer, string, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, "", err
	}
	se, port, ext := sfuNet.acquire()
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(ms.a.rtcICE())})
	if err != nil {
		sfuNet.release()
		return nil, "", err
	}
	p := &sfuPeer{pc: pc, out: make(chan sfuFrame, 128), done: make(chan struct{})}
	fail := func(err error) (*sfuPeer, string, error) {
		p.close()
		return nil, "", err
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return fail(err)
	}
	// one track for each audio line the client asked to receive
	want := 0
	for _, t := range pc.GetTransceivers() {
		if t.Kind() == webrtc.RTPCodecTypeAudio {
			want++
		}
	}
	for i := 0; i < want && i < sfuSlots; i++ {
		id := fmt.Sprintf("slot%d", i)
		tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, id, id)
		if err != nil {
			return fail(err)
		}
		snd, err := pc.AddTrack(tr)
		if err != nil {
			return fail(err)
		}
		go func() {
			buf := make([]byte, 1500)
			for {
				if _, _, err := snd.Read(buf); err != nil {
					return
				}
			}
		}()
		p.slots = append(p.slots, &sfuSlot{track: tr})
	}
	// microphone frames: [last 1 byte][number 2 bytes][Opus]
	var up sfuUp
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "voice" {
			return
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if msg.IsString {
				return
			}
			if pkt := up.packet(msg.Data); pkt != nil {
				ms.voice(s, pkt)
			}
		})
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		switch st {
		case webrtc.PeerConnectionStateConnected:
			p.open.Store(true)
		case webrtc.PeerConnectionStateDisconnected:
			p.open.Store(false) // the old way until it is back
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			p.close()
		}
	})
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		return fail(err)
	}
	gathered := rtcGathered(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		return fail(err)
	}
	gathered()
	go p.write()
	return p, sfuOutsideCandidate(pc.LocalDescription().SDP, ext, port), nil
}

// sfuUp turns the client's frames into Mumble voice packets, keeping count of its numbers
// (16 bits, counted on) so a frame lost on the way leaves a gap the listeners conceal.
type sfuUp struct {
	mu   sync.Mutex
	last uint64
	any  bool
}

func (u *sfuUp) packet(b []byte) []byte {
	if len(b) < 4 || len(b) > 4003 || b[0] > 1 {
		return nil
	}
	n := binary.BigEndian.Uint16(b[1:3])
	u.mu.Lock()
	if !u.any {
		u.any, u.last = true, 1<<16+uint64(n)
	}
	full := u.last + uint64(int64(int16(n-uint16(u.last))))
	if full > u.last {
		u.last = full
	}
	u.mu.Unlock()
	frame := b[3:]
	h := uint64(len(frame))
	if b[0] == 1 {
		h |= 0x2000
	}
	pk := mvarintPut([]byte{4 << 5}, full*2) // 20 ms frames, counted in 10 ms steps
	pk = mvarintPut(pk, h)
	return append(pk, frame...)
}

// sfuSlotLocked: the slot of one speaker at this listener, giving them one if there is room.
func (ms *mumbleServer) sfuSlotLocked(o *mumbleSess, from uint32) (int, *sfuSlot) {
	free, idle := -1, -1
	for i, sl := range o.sfu.slots {
		switch {
		case sl.session == from:
			return i, sl
		case sl.session == 0:
			if free < 0 {
				free = i
			}
		case time.Since(sl.used) > sfuSlotIdle && (idle < 0 || sl.used.Before(o.sfu.slots[idle].used)):
			idle = i
		}
	}
	if free < 0 {
		free = idle
	}
	if free < 0 {
		return -1, nil
	}
	sl := o.sfu.slots[free]
	sl.session, sl.used = from, time.Time{}
	o.sfuTell(map[string]any{"k": "slot", "i": free, "s": from})
	return free, sl
}

// sfuAssignLocked gives everyone in a listener's channel their slot before they speak (so the
// first word already has that person's volume), and frees the slots of those who left it.
func (ms *mumbleServer) sfuAssignLocked() {
	for _, o := range ms.sess {
		if o.sfu == nil {
			continue
		}
		for i, sl := range o.sfu.slots {
			if from := ms.sess[sl.session]; sl.session != 0 && (from == nil || from.ch != o.ch) {
				sl.session = 0
				o.sfuTell(map[string]any{"k": "slot", "i": i, "s": 0})
			}
		}
		have := map[uint32]bool{}
		room := 0
		for _, sl := range o.sfu.slots {
			have[sl.session] = true
			if sl.session == 0 {
				room++
			}
		}
		for id, from := range ms.sess {
			if room > 0 && id != o.id && from.ch == o.ch && !have[id] {
				ms.sfuSlotLocked(o, id)
				room--
			}
		}
	}
}

// sfuVoiceLocked sends a voice packet ([kind][session][number][Opus header][data]) to a
// listener as a track, and says whether it did; if not, it goes the old way.
func (ms *mumbleServer) sfuVoiceLocked(o *mumbleSess, from uint32, pkt []byte) bool {
	p := o.sfu
	if p == nil || !p.open.Load() || len(pkt) < 2 || pkt[0]>>5 != 4 {
		return false
	}
	b := pkt[1:]
	_, n := mvarintGet(b) // session
	if n == 0 {
		return false
	}
	b = b[n:]
	seq, n := mvarintGet(b)
	if n == 0 {
		return false
	}
	b = b[n:]
	h, n := mvarintGet(b)
	if n == 0 {
		return false
	}
	b = b[n:]
	size := int(h & 0x1FFF)
	if size > len(b) {
		return false
	}
	_, sl := ms.sfuSlotLocked(o, from)
	if sl == nil {
		return false
	}
	if size == 0 { // only the end of a sentence
		return true
	}
	now := time.Now()
	sl.used = now
	select {
	case p.out <- sfuFrame{slot: sl, session: from, seq: seq, opus: b[:size], at: now}:
	default: // a listener that cannot keep up loses frames, never holds up the others
		return true
	}
	// so the page can light the speaker up: it does not see the track's packets
	if now.Sub(sl.pulse) >= sfuPulse {
		sl.pulse = now
		o.sfuTell(map[string]any{"k": "talk", "s": from})
	}
	return true
}

func (p *sfuPeer) write() {
	for {
		select {
		case <-p.done:
			return
		case f := <-p.out:
			if pkt := f.slot.next(f); pkt != nil {
				_ = f.slot.track.WriteRTP(pkt)
			}
		}
	}
}

// next numbers a frame for the slot's track: one stream that goes on when the slot changes
// hands, with the gaps of lost frames and of silence kept.
func (sl *sfuSlot) next(f sfuFrame) *rtp.Packet {
	units := uint64(opusSamples(f.opus) / 480) // 10 ms steps in this packet
	if units == 0 {
		units = 1
	}
	d := int64(f.seq - sl.srcSeq)
	marker := false
	switch {
	case sl.owner == f.session && f.at.Sub(sl.at) < sfuNewSpurt && d > 0 && d <= 100:
		lost := d/int64(units) - 1
		if lost < 0 {
			lost = 0
		}
		sl.seq += uint16(1 + lost)
		sl.ts += uint32(d * 480)
	case sl.owner == f.session && d <= 0 && d > -10: // came out of order: its own place
		back := uint16((-d) / int64(units))
		return sfuPacket(sl.seq-back, sl.ts-uint32(-d*480), false, f.opus)
	default: // someone starts to speak
		gap := f.at.Sub(sl.at)
		if sl.at.IsZero() || gap > time.Hour {
			gap = time.Second
		}
		sl.seq++
		sl.ts += uint32(gap.Seconds() * 48000)
		marker = true
	}
	sl.owner, sl.srcSeq, sl.at = f.session, f.seq, f.at
	return sfuPacket(sl.seq, sl.ts, marker, f.opus)
}

func sfuPacket(seq uint16, ts uint32, marker bool, opus []byte) *rtp.Packet {
	return &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: ts, Marker: marker}, Payload: opus}
}

// opusSamples: how many 48 kHz samples an Opus packet holds (RFC 6716, its first bytes).
func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	c := int(p[0] >> 3)
	var frame int
	switch {
	case c < 12:
		frame = []int{480, 960, 1920, 2880}[c%4]
	case c < 16:
		frame = []int{480, 960}[c%2]
	default:
		frame = []int{120, 240, 480, 960}[c%4]
	}
	switch p[0] & 3 {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	}
	if len(p) < 2 {
		return 0
	}
	return int(p[1]&0x3F) * frame
}
