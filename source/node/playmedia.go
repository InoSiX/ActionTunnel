package main

// ---------- Play Together: shared room encoder fan-out ----------
//
// Instead of running a separate capture helper and GPU encoder per guest, each Play Together
// room runs one shared capture helper per codec in use (one encoder for the whole room by
// default, or at most two when "Mixed" allows H.265 and H.264 simultaneously). The helper's
// Annex-B video frames and Opus audio packets are fanned out in memory to every subscribed
// guest's PeerConnection without re-encoding.

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

const playKeyCooldown = time.Second

type playSub struct {
	guest string
	s     *rtcSession
	vq    *videoQueue // nil for dc265-only viewers
}

type playEncoder struct {
	link  string
	codec string // current encoder codec ("h264" or "h265")
	mode  string // "smooth" or "eco"
	pct   int    // last bitrate percent sent to helper
	s     *rtcSession

	mu     sync.Mutex
	subs   map[string]*playSub // guest rtcSession.id -> subscriber
	lastV  time.Time
	lastKF time.Time
	closed bool
}

func (e *playEncoder) askKeyFrame(force bool) {
	e.mu.Lock()
	if e.closed || e.s == nil {
		e.mu.Unlock()
		return
	}
	now := time.Now()
	if !force && !e.lastKF.IsZero() && now.Sub(e.lastKF) < playKeyCooldown {
		e.mu.Unlock()
		return
	}
	e.lastKF = now
	ch := e.s.input
	e.mu.Unlock()
	select {
	case ch <- `{"t":"kf"}`:
	default:
	}
}

func (e *playEncoder) sendCtrl(m map[string]any) {
	b, _ := json.Marshal(m)
	e.mu.Lock()
	s := e.s
	closed := e.closed
	e.mu.Unlock()
	if closed || s == nil {
		return
	}
	select {
	case s.input <- string(b):
	default:
	}
}

func (e *playEncoder) addSub(guest string, s *rtcSession) {
	var vq *videoQueue
	if s.video != nil {
		vq = newVideoQueue(s.video, s.passed)
	}
	sub := &playSub{guest: guest, s: s, vq: vq}
	e.mu.Lock()
	e.subs[s.id] = sub
	e.mu.Unlock()
	s.mu.Lock()
	s.codec = e.codec
	s.wantCodec = e.codec
	s.wantMode = e.mode
	s.onKeyAsk = func() { e.askKeyFrame(false) }
	s.onUnsub = func() { e.removeSub(s.id) }
	s.mu.Unlock()
	// Ask for a fresh keyframe so the joining viewer can start decoding immediately.
	e.askKeyFrame(true)
}

func (e *playEncoder) removeSub(sid string) *playSub {
	e.mu.Lock()
	sub := e.subs[sid]
	delete(e.subs, sid)
	empty := len(e.subs) == 0
	e.mu.Unlock()
	if sub != nil && sub.vq != nil {
		sub.vq.close()
	}
	if empty {
		playMaybeStopEncoder(e.link, e)
	}
	return sub
}

func (e *playEncoder) detachSub(sid string) bool {
	e.mu.Lock()
	sub := e.subs[sid]
	delete(e.subs, sid)
	e.mu.Unlock()
	if sub != nil && sub.vq != nil {
		sub.vq.close()
		return true
	}
	return sub != nil
}

func (e *playEncoder) subCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.subs)
}

func (e *playEncoder) subSessions() []*rtcSession {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*rtcSession, 0, len(e.subs))
	for _, sub := range e.subs {
		out = append(out, sub.s)
	}
	return out
}

func (e *playEncoder) fanoutVideo(frame []byte, size int) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	now := time.Now()
	var gap time.Duration
	if !e.lastV.IsZero() {
		gap = now.Sub(e.lastV)
	}
	e.lastV = now
	codec := e.codec
	subs := make([]*playSub, 0, len(e.subs))
	for _, sub := range e.subs {
		subs = append(subs, sub)
	}
	e.mu.Unlock()

	if len(subs) == 0 {
		return
	}
	isKey := isAnnexBKey(codec, frame)
	for _, sub := range subs {
		s := sub.s
		s.mu.Lock()
		onDC := s.vdc != nil && codec == "h265"
		s.mu.Unlock()
		if onDC {
			if s.vdc.send(frame, func() { e.askKeyFrame(false) }) {
				s.passed(size)
			} else if why := s.vdc.stuck(s.pc != nil && s.pc.ConnectionState() == webrtc.PeerConnectionStateConnected, now); why != "" {
				logf("play together: session %s: H.265 is not getting through: %s", s.id, why)
				s.mu.Lock()
				s.no265 = true
				s.mu.Unlock()
				if rtcApp != nil {
					go rtcApp.playRecodec(e.link)
				}
			}
			continue
		}
		if sub.vq != nil {
			if !sub.vq.writeDrop(frame, gap, size, isKey) {
				s.skipped.Add(1)
				e.askKeyFrame(false)
			}
		}
	}
}

func (e *playEncoder) fanoutAudio(pkt []byte) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	subs := make([]*playSub, 0, len(e.subs))
	for _, sub := range e.subs {
		subs = append(subs, sub)
	}
	e.mu.Unlock()
	if len(subs) == 0 {
		return
	}
	dur := opusDuration(pkt)
	sample := media.Sample{Data: pkt, Duration: dur}
	for _, sub := range subs {
		s := sub.s
		if s.audio != nil && s.audio.WriteSample(sample) == nil {
			s.bytes.Add(int64(len(pkt)))
		}
	}
}

func (e *playEncoder) fanoutNote(msg []byte) {
	// Codec switch notification from the shared encoder: drain each subscriber's queue and update its codec.
	if len(msg) > 9 && string(msg[:10]) == `{"switch":` {
		var n struct {
			Switch string `json:"switch"`
			Why    string `json:"why"`
		}
		if json.Unmarshal(msg, &n) == nil && (n.Switch == "h264" || n.Switch == "h265") {
			e.mu.Lock()
			e.codec = n.Switch
			subs := make([]*playSub, 0, len(e.subs))
			for _, sub := range e.subs {
				subs = append(subs, sub)
			}
			e.mu.Unlock()
			for _, sub := range subs {
				if sub.vq != nil {
					sub.vq.drain()
				}
				sub.s.switched(msg)
				sub.s.mu.Lock()
				dc := sub.s.screen
				sub.s.mu.Unlock()
				if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
					dc.SendText(string(msg))
				}
			}
		}
		return
	}
	// Forward display / video / error notes to all subscribers.
	e.mu.Lock()
	subs := make([]*playSub, 0, len(e.subs))
	for _, sub := range e.subs {
		subs = append(subs, sub)
	}
	e.mu.Unlock()
	for _, sub := range subs {
		sub.s.mu.Lock()
		dc := sub.s.screen
		sub.s.mu.Unlock()
		if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
			dc.SendText(string(msg))
		}
	}
}

func (e *playEncoder) stop(why string) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	s := e.s
	e.s = nil
	subs := make([]*playSub, 0, len(e.subs))
	for _, sub := range e.subs {
		subs = append(subs, sub)
	}
	e.subs = map[string]*playSub{}
	e.mu.Unlock()
	for _, sub := range subs {
		if sub.vq != nil {
			sub.vq.close()
		}
	}
	if s != nil {
		go s.close(why)
	}
}

func playMaybeStopEncoder(link string, e *playEncoder) {
	playHub.Lock()
	l := playHub.links[link]
	if l != nil && l.encs != nil {
		for k, cur := range l.encs {
			if cur == e && e.subCount() == 0 {
				delete(l.encs, k)
				playHub.Unlock()
				e.stop("no guests subscribed")
				return
			}
		}
	}
	playHub.Unlock()
}

// playEnsureEncoderLocked returns an active shared encoder for key ("shared" when !l.Mixed,
// or the codec name when l.Mixed), starting one capture helper if needed. Caller holds playHub.
func (a *App) playEnsureEncoderLocked(l *playLink, key, codec, mode string, pct int, main264, high264 bool) *playEncoder {
	if l.encs == nil {
		l.encs = map[string]*playEncoder{}
	}
	if cur := l.encs[key]; cur != nil {
		cur.mu.Lock()
		alive := !cur.closed
		cur.mu.Unlock()
		if alive {
			return cur
		}
	}
	s := &rtcSession{
		id:       randHex(8),
		user:     "Play Together (shared stream)",
		input:    make(chan string, 64),
		ready:    make(chan struct{}),
		started:  time.Now(),
		play:     "room-media",
		activity: "Play Together shared stream",
		pad:      make(chan []byte, 4),
	}
	enc := &playEncoder{
		link:  l.ID,
		codec: codec,
		mode:  mode,
		pct:   pct,
		s:     s,
		subs:  map[string]*playSub{},
	}
	s.onVideo = func(frame []byte, size int) { enc.fanoutVideo(frame, size) }
	s.onAudio = func(pkt []byte) { enc.fanoutAudio(pkt) }
	s.onNote = func(msg []byte) { enc.fanoutNote(msg) }
	rtcSessions.Store(s.id, s)
	l.encs[key] = enc

	cur := true
	ov := map[string]any{
		"fps":      clampInt(l.FPS, 1, 60, 60),
		"width":    clampInt(l.Width, 640, 3840, 1920),
		"quality":  70,
		"monitor":  l.Monitor,
		"cursor":   cur,
		"audio":    true,
		"play":     true,
		"codec":    codec,
		"h264Mode": mode,
		"toH264":   true,
	}
	if pct > 0 {
		ov["pct"] = pct
	}
	if l.Second > 0 {
		ov["mon2"] = l.Second - 1
	}
	if l.Window != 0 {
		ov["window"] = l.Window
	}
	if l.Sound != 0 {
		ov["snd"] = l.Sound
	}
	if main264 {
		ov["main264"] = true
	}
	if high264 {
		ov["high264"] = true
	}
	if l.EncSpeed > 0 {
		ov["encSpeed"] = l.EncSpeed
	}
	if l.H264Prof != 0 {
		ov["h264Prof"] = l.H264Prof
	}
	if l.RateCtrl != "" {
		ov["rateCtrl"] = l.RateCtrl
	}
	if l.KeySecs != 0 {
		ov["keySecs"] = l.KeySecs
	}
	go a.rtcStartCapture(s, ov, "Play Together", "room-media")
	logf("play together: link %s started shared %s/%s encoder (%s)", l.ID, codec, mode, s.id)
	return enc
}

// playSubscribe attaches a Play Together guest rtcSession to the room's shared encoder.
func (a *App) playSubscribe(linkID, guestSID string, s *rtcSession, codec, mode string, pct int, main264, high264 bool) {
	playHub.Lock()
	l := playHub.links[linkID]
	if !playLinkLive(l) {
		playHub.Unlock()
		return
	}
	key := "shared"
	// AV1 has an encoder of its own: its picture cannot change codec on the way to a guest
	if l.Mixed || codec == "av1" {
		key = codec
	}
	enc := a.playEnsureEncoderLocked(l, key, codec, mode, pct, main264, high264)
	playHub.Unlock()
	enc.addSub(guestSID, s)
}

// playEncoderMinPctLocked updates each shared encoder's bitrate percent to the minimum
// across its connected guests when the room uses automatic quality (l.Pct == 0).
func playEncoderMinPctLocked(l *playLink) {
	if l.Pct > 0 || len(l.encs) == 0 {
		return
	}
	byRTC := map[string]*playGuest{}
	for _, g := range playPlayersLocked(l.ID) {
		if g.rtc != "" {
			byRTC[g.rtc] = g
		}
	}
	for _, enc := range l.encs {
		minPct := 0
		for _, s := range enc.subSessions() {
			if g := byRTC[s.id]; g != nil {
				p := g.rate.pct()
				if minPct == 0 || p < minPct {
					minPct = p
				}
			}
		}
		if minPct > 0 && minPct != enc.pct {
			enc.pct = minPct
			enc.sendCtrl(map[string]any{"t": "pq", "pct": minPct})
		}
	}
}
