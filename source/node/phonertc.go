package main

// ---------- an Android phone's screen, with control (0.6.9) ----------
//
// Remote Desktop › Phones: the phone's screen in a window of Action Tunnel, with taps,
// swipes, keys and text, in any modern browser or the Windows app.
//
//   viewer ──offer/answer──▶ device D (the one the viewer uses; it holds the session)
//   viewer ◀═══ WebRTC data channels (as for a PC screen, rtc.go) ═══▶ D
//   D ──push "screen" / GET /api/phone/want──▶ phone: asks the person holding it
//   phone ──PUT frames (JPEG), long poll for input──▶ D (routed by ?node=D, so it works
//   wherever the phone is connected, at home or through the relay)
//
// After 1.0.3, Fast capture: the phone's ScreenDup engine (MediaProjection straight into the
// hardware encoder, the Android counterpart of Desktop Duplication) sends H.264 or H.265
// instead of JPEG. The frames come in the same PUTs ("ATV1" batches) and D puts them on a
// WebRTC video track, so the viewer's own video decoder shows them; the viewer's lost-picture
// requests (PLI) reach the phone as {"t":"kf"} on its input, and its loss reports come back
// in the PUT's answer for the phone's bitrate. Older phone apps keep sending JPEG.
//
// The phone asks every time: Android shows its own "start recording or casting" prompt,
// and nothing is shared until the person holding the phone accepts. Control needs the
// Action Tunnel accessibility service, which the person turns on once in Android's
// settings; without it the screen is shown only. Everything is open source (pion/webrtc,
// MIT) or part of Android itself, so the Apache 2.0 licence of Action Tunnel is kept.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

type phoneRTC struct {
	id, dev, user, node string
	pc                  *webrtc.PeerConnection
	mu                  sync.Mutex
	screen              *webrtc.DataChannel
	input               chan string
	state               string // asking, sharing, declined, closed
	asked               int64
	closed              bool
	lastFrame           time.Time
	frames              atomic.Int64
	bytes               atomic.Int64
	video               *webrtc.TrackLocalStaticSample // after 1.0.3: Fast capture (nil: JPEG only)
	vdc                 *dcVideo                       // after 1.0.4: H.265 on a data channel instead of the track
	codec, mode         string                         // what the viewer was given: "h264"/"h265", "smooth"/"eco"
	loss                atomic.Int32                   // the viewer's last fraction lost (0…255)
	audio               *webrtc.TrackLocalStaticSample // after 1.0.4: what the phone plays (nil: the viewer did not ask)
	soundSaid           atomic.Bool                    // the viewer was told about the sound (answers repeat on rotation)
}

var phoneRTCs sync.Map // session id -> *phoneRTC

// pending requests, known on every device so the phone learns them wherever it is connected
type phoneScreenReq struct {
	SID   string `json:"sid"`
	Node  string `json:"node"`
	User  string `json:"user"`
	T     int64  `json:"t"`
	Codec string `json:"codec,omitempty"` // after 1.0.3: "h264"/"h265" for Fast capture, "" for JPEG
	Mode  string `json:"mode,omitempty"`  // "smooth" (60) or "eco" (30)
}

// phoneCaptureCaps: what the phone's Fast capture can send, from its last metrics report
// (nil: an app from before Fast capture, which sends only JPEG).
func phoneCaptureCaps(dev string) map[string]any {
	v, ok := phoneMetrics.Load(dev)
	if !ok {
		return nil
	}
	rep, ok := v.(phoneReport)
	if !ok || rep.Data == nil {
		return nil
	}
	c, _ := rep.Data["capture"].(map[string]any)
	return c
}

// GET /api/phonertc/caps?dev=: whether the phone has an H.265 encoder, from its last report
// (null: not known on this device), so viewers can grey the choice.
func (a *App) hPhoneRTCCaps(w http.ResponseWriter, r *http.Request, c *Ctx) {
	dev := r.URL.Query().Get("dev")
	if d, ok := a.phoneVisible(c, dev); !ok && (d == nil || !(d.Owner == c.Name || c.U.can("remote.desktop", a.node.NodeID))) {
		fail(w, 403, "you may not see this phone's screen")
		return
	}
	var h265 any
	if caps := phoneCaptureCaps(dev); caps != nil {
		h265, _ = caps["h265"].(bool)
	}
	writeJSON(w, 200, map[string]any{"h265": h265})
}

// phonePickCodec: the codec for a viewer that asked for want ("h264", "h265", or "" / "jpeg"
// for pictures), given the phone's encoders and what the viewer's offer can decode.
func phonePickCodec(want, sdp string, caps map[string]any) string {
	if want == "" || want == "jpeg" {
		return ""
	}
	if caps == nil {
		// no report from the phone on this device yet (it reports to the device it is connected
		// to, and a restart forgets): offer H.264, which every phone has; an app without Fast
		// capture answers that it sends pictures, and the viewer is told
		// (H.265 when asked: a phone without a hardware H.265 encoder then sends pictures and says why)
		caps = map[string]any{"h264": true, "h265": want == "h265"}
	}
	have := []string{}
	if b, _ := caps["h265"].(bool); b && want == "h265" {
		have = append(have, "h265")
	}
	if b, _ := caps["h264"].(bool); b {
		have = append(have, "h264")
	}
	if len(have) == 0 {
		return ""
	}
	c := rtcPickCodec(want, sdp, have)
	if c == "h264" && !contains(have, "h264") {
		return ""
	}
	return c
}

var phoneScreenReqs sync.Map // device ID -> phoneScreenReq

func (s *phoneRTC) note(v any) {
	b, _ := json.Marshal(v)
	s.mu.Lock()
	dc := s.screen
	s.mu.Unlock()
	if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
		dc.SendText(string(b))
	}
}

func (s *phoneRTC) close(why string) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	time.AfterFunc(2*time.Second, func() { s.pc.Close() })
	time.AfterFunc(time.Minute, func() { phoneRTCs.Delete(s.id) })
	if r, ok := phoneScreenReqs.Load(s.dev); ok && r.(phoneScreenReq).SID == s.id {
		phoneScreenReqs.Delete(s.dev)
	}
	logf("phone screen: session %s ended (%s), %d frames, %s", s.id, why, s.frames.Load(), humanBytes(s.bytes.Load()))
}

// POST /api/phonertc/offer {dev, sdp}: a viewer asks for a phone's screen.
func (a *App) hPhoneRTCOffer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Dev   string `json:"dev"`
		SDP   string `json:"sdp"`
		Codec string `json:"codec"` // after 1.0.3: "h264", "h265", or "jpeg"
		Mode  string `json:"mode"`  // "smooth" or "eco"
		Audio bool   `json:"audio"` // after 1.0.4: the viewer takes the phone's sound
		DC265 bool   `json:"dc265"` // after 1.0.4: the viewer decodes H.265 from a data channel
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.phoneVisible(c, in.Dev)
	if !ok || !(c.U.Master || d.Owner == c.Name || c.U.can("remote.desktop", a.node.NodeID)) {
		fail(w, 403, "you may not see this phone's screen")
		return
	}
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(8*time.Second, 25*time.Second, 2*time.Second)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(a.rtcICE())})
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	s := &phoneRTC{id: randHex(8), dev: in.Dev, user: c.Name, node: self, pc: pc, input: make(chan string, 512), state: "asking", asked: time.Now().Unix()}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "screen":
			s.mu.Lock()
			s.screen = dc
			s.mu.Unlock()
			dc.OnOpen(func() { s.note(map[string]any{"asking": true, "phone": d.Name}) })
		case "video":
			if s.vdc != nil {
				s.vdc.open(dc, askKeyFrame(s.input))
			}
		case "input":
			dc.OnMessage(func(m webrtc.DataChannelMessage) {
				if !m.IsString || len(m.Data) > 4096 {
					return
				}
				if string(m.Data) == `{"t":"bye"}` {
					go s.close("the viewer closed it")
					return
				}
				select {
				case s.input <- string(m.Data):
				default:
				}
			})
		}
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			go s.close("connection " + st.String())
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: in.SDP}); err != nil {
		pc.Close()
		fail(w, 400, "the viewer's offer was not understood: "+err.Error())
		return
	}
	if vc := phonePickCodec(strings.ToLower(in.Codec), dcOfferSDP(in.SDP, in.DC265), phoneCaptureCaps(in.Dev)); vc != "" {
		if in.DC265 && vc == "h265" {
			s.vdc = &dcVideo{}
		} else {
			s.addVideo(pc, vc)
		}
		if s.video != nil || s.vdc != nil {
			s.codec = vc
			s.mode = "smooth"
			if in.Mode == "eco" {
				s.mode = "eco"
			}
		}
	}
	// after 1.0.4: the phone's sound on an audio track; the phone PUTs it as "ATA1" batches
	if in.Audio && rtcOfferHasAudio(in.SDP) {
		if tr, err := rtcAddAudio(pc); err == nil {
			s.audio = tr
		}
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		pc.Close()
		fail(w, 500, err.Error())
		return
	}
	gather := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		pc.Close()
		fail(w, 500, err.Error())
		return
	}
	select {
	case <-gather:
	case <-time.After(5 * time.Second):
	}
	ld := pc.LocalDescription()
	if ld == nil {
		pc.Close()
		fail(w, 500, "could not create local description")
		return
	}
	phoneRTCs.Store(s.id, s)
	logf("phone screen: session %s for %s asks %q (%s), sends %q", s.id, d.Name, in.Codec, in.Mode, s.codec)
	req := phoneScreenReq{SID: s.id, Node: self, User: c.Name, T: time.Now().Unix(), Codec: s.codec, Mode: s.mode}
	phoneScreenReqs.Store(in.Dev, req)
	b, _ := json.Marshal(map[string]any{"dev": in.Dev, "req": req})
	go func() {
		for _, id := range a.onlinePeers() {
			if resp, err := a.peerDo(id, "POST", "/api/peer/phonescreen", bytesReader(b), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}
	}()
	go a.deliverPushKind([]string{d.Owner}, "metrics") // wakes the phone's listener; it then asks /api/phone/want
	a.auditLog(c, "phone screen", d.Name, true)
	go func() { // nobody answered on the phone
		time.Sleep(120 * time.Second)
		s.mu.Lock()
		st := s.state
		s.mu.Unlock()
		if st == "asking" {
			s.note(map[string]any{"error": "Nobody accepted on the phone. The Action Tunnel app must be open there, or listening for alerts (app › Settings › Notifications), and someone must allow the screen to be shared."})
			s.close("not accepted in time")
		}
	}()
	writeJSON(w, 200, map[string]any{"sdp": ld.SDP, "id": s.id, "dc265": s.vdc != nil})
}

func (a *App) hPeerPhoneScreen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dev string         `json:"dev"`
		Req phoneScreenReq `json:"req"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil || in.Dev == "" || in.Req.SID == "" {
		fail(w, 400, "bad request")
		return
	}
	phoneScreenReqs.Store(in.Dev, in.Req)
	okJSON(w)
}

// pendingScreen: a request for this phone's screen not yet answered (for /api/phone/want).
func pendingScreen(dev string) *phoneScreenReq {
	v, ok := phoneScreenReqs.Load(dev)
	if !ok {
		return nil
	}
	q := v.(phoneScreenReq)
	if time.Now().Unix()-q.T > 120 {
		phoneScreenReqs.Delete(dev)
		return nil
	}
	return &q
}

func (a *App) phoneSess(w http.ResponseWriter, c *Ctx, sid string) *phoneRTC {
	v, ok := phoneRTCs.Load(sid)
	if !ok {
		fail(w, 410, "this screen request has ended")
		return nil
	}
	s := v.(*phoneRTC)
	if c.Dev == "" || c.Dev != s.dev {
		fail(w, 403, "only the phone itself answers this")
		return nil
	}
	return s
}

// POST /api/phonertc/answer {sid, ok, why, control, w, h}: the person on the phone answered.
func (a *App) hPhoneRTCAnswer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		SID     string `json:"sid"`
		OK      bool   `json:"ok"`
		Why     string `json:"why"`
		Control bool   `json:"control"`
		W       int    `json:"w"`
		H       int    `json:"h"`
		Video   string `json:"video"` // after 1.0.3: what the phone sends: "h264", "h265", "jpeg" ("" older apps)
		Enc     string `json:"enc"`   // its encoder
		VWhy    string `json:"vwhy"`  // why pictures, when video was asked for
		Sound   string `json:"sound"` // after 1.0.4: "on" or "off" ("" older apps)
		SWhy    string `json:"swhy"`  // why no sound
	}
	if !readJSON(w, r, &in) {
		return
	}
	s := a.phoneSess(w, c, in.SID)
	if s == nil {
		return
	}
	phoneScreenReqs.Delete(s.dev)
	s.mu.Lock()
	if !in.OK {
		s.state = "declined"
	} else {
		s.state = "sharing"
	}
	s.mu.Unlock()
	if !in.OK {
		why := in.Why
		if why == "" {
			why = "The person on the phone declined."
		}
		s.note(map[string]any{"error": why})
		s.close("declined")
	} else {
		s.note(map[string]any{"screen": map[string]any{"monitors": 1, "monitor": 0, "w": in.W, "h": in.H, "phone": true, "control": in.Control}})
		hasVideo := s.video != nil || s.vdc != nil
		if hasVideo && (in.Video == "h264" || in.Video == "h265") {
			s.note(map[string]any{"video": in.Video, "encoder": in.Enc})
		} else if hasVideo {
			why := in.VWhy
			if why == "" {
				why = "The phone sends pictures (JPEG): update its Action Tunnel app for Fast capture."
			}
			s.note(map[string]any{"video": "jpeg", "why": why})
		}
		if s.audio != nil && (in.Sound != "" || !s.soundSaid.Swap(true)) {
			s.soundSaid.Store(true)
			switch {
			case in.Sound == "on":
				s.note(map[string]any{"sound": "on"})
			case in.Sound == "off":
				why := in.SWhy
				if why == "" {
					why = "the phone could not capture its sound"
				}
				s.note(map[string]any{"sound": "off", "why": why})
			default:
				s.note(map[string]any{"sound": "off", "why": "update the phone's Action Tunnel app to hear it"})
			}
		}
	}
	okJSON(w)
}

// GET /api/phonertc/want?sid=: what the viewer asked for, straight from the device that holds
// the session. The request also reaches the phone through whichever device it is connected
// to, and a device on an older version drops the codec on the way, so the phone asks here.
func (a *App) hPhoneRTCWant(w http.ResponseWriter, r *http.Request, c *Ctx) {
	s := a.phoneSess(w, c, r.URL.Query().Get("sid"))
	if s == nil {
		return
	}
	writeJSON(w, 200, map[string]any{"codec": s.codec, "mode": s.mode})
}

// PUT /api/phonertc/frame?sid=: one JPEG picture of the screen.
func (a *App) hPhoneRTCFrame(w http.ResponseWriter, r *http.Request, c *Ctx) {
	s := a.phoneSess(w, c, r.URL.Query().Get("sid"))
	if s == nil {
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err == nil && len(b) > 4 && string(b[:4]) == "ATV1" {
		a.phoneVideoFrames(w, s, b[4:])
		return
	}
	if err == nil && len(b) > 4 && string(b[:4]) == "ATA1" {
		phoneSound(w, s, b[4:])
		return
	}
	if err != nil || len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		fail(w, 400, "not a JPEG picture")
		return
	}
	s.mu.Lock()
	dc, closed := s.screen, s.closed
	s.lastFrame = time.Now()
	s.mu.Unlock()
	if closed {
		fail(w, 410, "the viewer closed the screen")
		return
	}
	if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen && dc.BufferedAmount() < 4<<20 {
		if sendChunked(dc, b) == nil {
			s.frames.Add(1)
			s.bytes.Add(int64(len(b)))
		}
	}
	// the phone slows down when the viewer's path is slow
	writeJSON(w, 200, map[string]any{"ok": true, "busy": dc != nil && dc.BufferedAmount() > 1<<20})
}

// GET /api/phonertc/input?sid=: what the viewer did (taps, swipes, keys, text), waiting up to 20 s.
func (a *App) hPhoneRTCInput(w http.ResponseWriter, r *http.Request, c *Ctx) {
	s := a.phoneSess(w, c, r.URL.Query().Get("sid"))
	if s == nil {
		return
	}
	// after 1.0.3: ?want=1 answers at once with what the viewer chose (as /api/phonertc/want).
	// The phone asks on this older route because a device it is connected to that runs an
	// older version forwards only the routes it knows.
	if r.URL.Query().Get("want") == "1" {
		writeJSON(w, 200, map[string]any{"codec": s.codec, "mode": s.mode})
		return
	}
	out := []json.RawMessage{}
	take := func() {
		for len(out) < 64 {
			select {
			case m := <-s.input:
				out = append(out, json.RawMessage(m))
			default:
				return
			}
		}
	}
	take()
	if len(out) == 0 {
		select {
		case m := <-s.input:
			out = append(out, json.RawMessage(m))
			take()
		case <-time.After(20 * time.Second):
		case <-r.Context().Done():
			return
		}
	}
	s.mu.Lock()
	done := s.closed
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"events": out, "done": done})
}

// POST /api/phonertc/stop {sid}: the phone stopped sharing.
func (a *App) hPhoneRTCStop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ SID string }
	if !readJSON(w, r, &in) {
		return
	}
	if s := a.phoneSess(w, c, in.SID); s != nil {
		s.note(map[string]any{"error": "The phone stopped sharing its screen."})
		s.close("stopped on the phone")
		okJSON(w)
	}
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// addVideo: a video track for Fast capture, and the viewer's RTCP back to the phone:
// lost pictures (PLI/FIR) ask it for a key frame, receiver reports carry the loss.
func (s *phoneRTC) addVideo(pc *webrtc.PeerConnection, codec string) {
	capab, ok := rtcCodecMime(codec)
	if !ok {
		return
	}
	tr, err := webrtc.NewTrackLocalStaticSample(capab, "video", "phone")
	if err != nil {
		return
	}
	snd, err := pc.AddTrack(tr)
	if err != nil {
		return
	}
	s.video = tr
	go func() {
		for {
			pkts, _, err := snd.ReadRTCP()
			if err != nil {
				return
			}
			for _, p := range pkts {
				switch p := p.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					select {
					case s.input <- `{"t":"kf"}`:
					default:
					}
				case *rtcp.ReceiverReport:
					for _, rr := range p.Reports {
						s.loss.Store(int32(rr.FractionLost))
					}
				}
			}
		}
	}()
}

// phoneVideoFrames: one batch from the phone's Fast capture: records of
// [flags 1 (1: key frame)][duration µs, 4][length 4][Annex B access unit].
func (a *App) phoneVideoFrames(w http.ResponseWriter, s *phoneRTC, b []byte) {
	s.mu.Lock()
	closed := s.closed
	s.lastFrame = time.Now()
	s.mu.Unlock()
	if closed {
		fail(w, 410, "the viewer closed the screen")
		return
	}
	if s.video == nil && s.vdc == nil {
		fail(w, 400, "this screen was not asked for as video")
		return
	}
	n := 0
	for len(b) >= 9 {
		dur := time.Duration(binary.BigEndian.Uint32(b[1:5])) * time.Microsecond
		l := int(binary.BigEndian.Uint32(b[5:9]))
		if l <= 0 || l > len(b)-9 {
			break
		}
		if dur <= 0 || dur > 10*time.Second {
			dur = 16 * time.Millisecond
		}
		ok := false
		if s.vdc != nil {
			ok = s.vdc.send(b[9:9+l], askKeyFrame(s.input))
		} else {
			// dur is the gap since the frame before: stamped before this one, not after it
			ok = writeVideoFrame(s.video, b[9:9+l], dur) == nil
		}
		if ok {
			s.frames.Add(1)
			s.bytes.Add(int64(l))
		}
		b = b[9+l:]
		n++
	}
	if n == 0 {
		fail(w, 400, "no video frames")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "loss": s.loss.Load()})
}

// phoneSound (after 1.0.4): one batch of the phone's sound: records of [length 2][Opus, 20 ms
// stereo], played in order on the audio track. Without a track (the viewer turned sound off)
// the batch is dropped and the phone is told, so it stops sending.
func phoneSound(w http.ResponseWriter, s *phoneRTC, b []byte) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		fail(w, 410, "the viewer closed the screen")
		return
	}
	if s.audio == nil {
		writeJSON(w, 200, map[string]any{"ok": true, "sound": false})
		return
	}
	for len(b) >= 2 {
		l := int(binary.BigEndian.Uint16(b))
		if l <= 0 || l > len(b)-2 {
			break
		}
		_ = s.audio.WriteSample(media.Sample{Data: b[2 : 2+l], Duration: 20 * time.Millisecond})
		b = b[2+l:]
	}
	writeJSON(w, 200, map[string]any{"ok": true, "sound": true})
}
