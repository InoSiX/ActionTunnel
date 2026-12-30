package main

// Switching between H.264 and H.265 on a connection that is already up. The PC's encoder is
// reopened in the other format and the pictures keep coming over the same connection, so the
// viewer sees a short pause and no reconnect. A browser gets both on one video track (the
// answer names both, and only the packet type changes); the Windows app and the Android app get
// H.265 on the "video" data channel and H.264 on the track.

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// A sender may tell the browser how long to sit on a picture. Without this the browser sets its
// own wait to even out uneven arrival, whatever jitterBufferTarget the page asks for.
const playoutDelayURI = "http://www.webrtc.org/experiments/rtp-hdrext/playout-delay"

// swapTrack is one video track that can change codec: one stream (SSRC, sequence numbers and
// clock carry on) whose packet type follows the codec in use.
type swapTrack struct {
	mu      sync.Mutex
	writeMu sync.Mutex // serializes paced RTP writes without blocking has/use/Unbind
	cur     string     // "h264" or "h265"
	pt      map[string]uint8
	offer   map[string]webrtc.RTPCodecParameters
	ssrc    webrtc.SSRC
	out     webrtc.TrackLocalWriter
	pay     map[string]rtp.Payloader
	seq     uint16
	ts      uint32
	bound   bool
	stream  string
	atOnce  bool   // the viewer is to show each picture as soon as it has it
	delay   uint8  // the viewer's id for the playout delay header, 0 when it takes none
	wrap    bool   // H.265 goes as VP8 (rtc_wrap265.go)
	num     uint32 // the number of the next wrapped picture
}

func newSwapTrack(codec, stream string) *swapTrack {
	return &swapTrack{cur: codec, stream: stream, seq: uint16(rand.Uint32()), ts: rand.Uint32()}
}

func (t *swapTrack) ID() string                { return "video" }
func (t *swapTrack) RID() string               { return "" }
func (t *swapTrack) StreamID() string          { return t.stream }
func (t *swapTrack) Kind() webrtc.RTPCodecType { return webrtc.RTPCodecTypeVideo }

// Bind notes the packet type the viewer gave each codec.
func (t *swapTrack) Bind(c webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pt, t.offer = map[string]uint8{}, map[string]webrtc.RTPCodecParameters{}
	score := map[string]int{}
	for _, p := range c.CodecParameters() {
		name, n := "", 1
		switch {
		case t.wrap && strings.EqualFold(p.MimeType, webrtc.MimeTypeVP8):
			name = "h265"
		case strings.EqualFold(p.MimeType, webrtc.MimeTypeH265) && !t.wrap:
			name = "h265"
		case strings.EqualFold(p.MimeType, webrtc.MimeTypeH264):
			name = "h264"
			if strings.Contains(p.SDPFmtpLine, "packetization-mode=1") {
				n += 2
			}
			if strings.Contains(strings.ToLower(p.SDPFmtpLine), "profile-level-id=42e0") {
				n++
			}
		default:
			continue
		}
		if n > score[name] {
			score[name], t.pt[name], t.offer[name] = n, uint8(p.PayloadType), p
		}
	}
	p, ok := t.offer[t.cur]
	if !ok {
		return webrtc.RTPCodecParameters{}, webrtc.ErrUnsupportedCodec
	}
	t.ssrc, t.out, t.bound = c.SSRC(), c.WriteStream(), true
	t.delay = 0
	for _, h := range c.HeaderExtensions() {
		if h.URI == playoutDelayURI {
			t.delay = uint8(h.ID)
		}
	}
	t.pay = map[string]rtp.Payloader{"h264": &codecs.H264Payloader{}, "h265": &codecs.H265Payloader{}}
	if t.wrap {
		t.pay["h265"] = vp8Plain{}
	}
	return p, nil
}

func (t *swapTrack) Unbind(webrtc.TrackLocalContext) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bound = false
	return nil
}

// has: the viewer's offer takes this codec.
func (t *swapTrack) has(codec string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.pt[codec]
	return ok
}

func (t *swapTrack) use(codec string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.pt[codec]; ok {
		t.cur = codec
	}
}

// WriteSample works as TrackLocalStaticSample's does: the data is stamped with the clock as it
// is, then the clock moves on by Duration (writeVideoFrame relies on that).
func (t *swapTrack) WriteSample(s media.Sample) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	t.mu.Lock()
	ts := t.ts
	t.ts += uint32(s.Duration.Seconds() * 90000)
	if !t.bound || len(s.Data) == 0 {
		t.mu.Unlock()
		return nil
	}
	data := s.Data
	if t.wrap && t.cur == "h265" {
		data = wrap265(data, t.num)
		t.num++
	}
	parts := t.pay[t.cur].Payload(1188, data)
	pt := t.pt[t.cur]
	seq := t.seq
	t.seq += uint16(len(parts))
	ssrc := uint32(t.ssrc)
	out := t.out
	atOnce := t.atOnce
	delay := t.delay
	t.mu.Unlock()

	// Smooth out large-frame RTP bursts (e.g. 2560x1440 keyframes) into at most 4 micro-bursts
	// spaced by 1 ms so the UDP socket/router doesn't drop packets and trigger NACK freezes.
	// Small P-frames (<= 24 packets) go out immediately with zero added latency.
	paceEvery := 0
	if len(parts) > 24 {
		paceEvery = (len(parts) + 3) / 4
	}
	var first error
	for i, b := range parts {
		h := &rtp.Header{Version: 2, PayloadType: pt, SequenceNumber: seq, Timestamp: ts, SSRC: ssrc, Marker: i == len(parts)-1}
		seq++
		if atOnce && delay != 0 {
			// minimum 0, maximum 0: shown as soon as it is whole
			if err := h.SetExtension(delay, []byte{0, 0, 0}); err != nil && first == nil {
				first = err
			}
		}
		if _, err := out.WriteRTP(h, b); err != nil && first == nil {
			first = err
		}
		if paceEvery > 0 && i > 0 && i%paceEvery == 0 && i < len(parts)-1 {
			time.Sleep(time.Millisecond)
		}
	}
	return first
}

// Lost packets of a swapTrack are sent again as they were. The usual way (a second stream, RTX)
// is tied to the packet type the track started with, so after a change the viewer would take a
// resent H.265 packet for H.264. plainResend, put ahead of pion's own interceptors, leaves the
// second stream unused when on is set.
type plainResend struct {
	interceptor.NoOp
	on *atomic.Bool
}

func (p *plainResend) NewInterceptor(string) (interceptor.Interceptor, error) { return p, nil }

func (p *plainResend) BindLocalStream(info *interceptor.StreamInfo, w interceptor.RTPWriter) interceptor.RTPWriter {
	if p.on.Load() && strings.HasPrefix(strings.ToLower(info.MimeType), "video/") {
		info.SSRCRetransmission, info.PayloadTypeRetransmission = 0, 0
	}
	return w
}

// rtcSwitchAPI is pion's usual API (its default codecs and interceptors) with plainResend.
func rtcSwitchAPI(se webrtc.SettingEngine, on *atomic.Bool) (*webrtc.API, error) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, err
	}
	if err := m.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: playoutDelayURI}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	reg := &interceptor.Registry{}
	reg.Add(&plainResend{on: on})
	if err := webrtc.RegisterDefaultInterceptors(m, reg); err != nil {
		return nil, err
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se), webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(reg)), nil
}

// videoOut: a video track frames can be written to (swapTrack, or pion's own for the codecs
// that never change).
type videoOut interface {
	webrtc.TrackLocal
	WriteSample(media.Sample) error
}

// canSwitch: this session can be sent the codec while it runs. pc lists what this PC sends.
func (s *rtcSession) canSwitch(codec string, pc []string) bool {
	if codec != "h264" && codec != "h265" || !s.switchable {
		return false
	}
	ok := false
	for _, c := range pc {
		ok = ok || c == codec
	}
	if codec == "h265" && s.vdc != nil {
		return ok
	}
	t, is := s.video.(*swapTrack)
	return ok && is && !(codec == "h265" && s.no265) && t.has(codec)
}

// switchCodec asks the capture helper for another codec or mode. The frames keep going as they
// did until the helper says the next one is in the new codec (switched, below).
func (s *rtcSession) switchCodec(codec, mode string) {
	s.mu.Lock()
	same := s.wantCodec == codec && s.wantMode == mode
	s.wantCodec, s.wantMode = codec, mode
	s.mu.Unlock()
	if same {
		return
	}
	b, _ := json.Marshal(map[string]string{"t": "codec", "c": codec, "m": mode})
	select {
	case s.input <- string(b):
	case <-time.After(time.Second):
		logf("remote screen: session %s: the helper is not reading, codec not changed", s.id)
	}
}

// switched: the helper's note {"switch":"h265"} came; every frame after it is in that codec.
func (s *rtcSession) switched(note []byte) {
	var n struct {
		Switch string `json:"switch"`
		Why    string `json:"why"`
	}
	if json.Unmarshal(note, &n) != nil || n.Switch != "h264" && n.Switch != "h265" {
		return
	}
	s.mu.Lock()
	s.codec = n.Switch
	if n.Why != "" { // the helper could not: it went back
		s.wantCodec = n.Switch
	}
	s.mu.Unlock()
	if t, ok := s.video.(*swapTrack); ok {
		t.use(n.Switch) // a data channel viewer's track stays H.264
	}
	if s.vdc != nil {
		s.vdc.restart()
	}
}

// age is how long ago the viewer asked, for the log's timeline.
func (s *rtcSession) age() time.Duration {
	return time.Since(s.started).Round(100 * time.Millisecond)
}

// passed counts a picture handed to the viewer's connection and logs the first one.
func (s *rtcSession) passed(n int) {
	s.bytes.Add(int64(n))
	if s.frames.Add(1) == 1 {
		logf("remote screen: session %s: first picture sent to the viewer after %s (%s)", s.id, s.age(), s.videoState())
	}
}

// viewerSaid logs what the viewer reports about its picture: {"t":"viewer","saw":"first"|"none"}.
// It is true for such a message, which goes no further.
func (s *rtcSession) viewerSaid(msg []byte) bool {
	var m struct {
		T, Saw string
		MS     int
	}
	if json.Unmarshal(msg, &m) != nil || m.T != "viewer" {
		return false
	}
	if s.saw.Add(1) > 20 { // a line or two is expected
		return true
	}
	switch m.Saw {
	case "first":
		logf("remote screen: session %s: the viewer shows a picture, %.1f s after connecting (%s after asking, %d pictures sent)", s.id, float64(m.MS)/1000, s.age(), s.frames.Load())
	case "none":
		logf("remote screen: session %s: the viewer has shown nothing for 12 s (%d pictures sent, %s)", s.id, s.frames.Load(), s.videoState())
	}
	return true
}

// videoState is the codec and how its picture travels, for the log.
func (s *rtcSession) videoState() string {
	s.mu.Lock()
	codec := s.codec
	s.mu.Unlock()
	if codec == "" {
		return "codec jpeg"
	}
	if s.vdc != nil && codec == "h265" {
		return "codec h265, " + s.vdc.state()
	}
	return "codec " + codec + " on the video track"
}

// viewerSwitch: a signed-in viewer asked for another codec on its input channel.
func (a *App) viewerSwitch(s *rtcSession, msg string) {
	var m struct{ C, M string }
	if json.Unmarshal([]byte(msg), &m) != nil || m.M != "smooth" && m.M != "eco" {
		return
	}
	have, _ := a.rtcCodecs()
	if !s.canSwitch(m.C, have) {
		s.mu.Lock()
		dc := s.screen
		s.mu.Unlock()
		if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
			b, _ := json.Marshal(map[string]string{"noswitch": m.C})
			dc.SendText(string(b))
		}
		return
	}
	s.switchCodec(m.C, m.M)
}
