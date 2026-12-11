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
// The phone asks every time: Android shows its own "start recording or casting" prompt,
// and nothing is shared until the person holding the phone accepts. Control needs the
// Action Tunnel accessibility service, which the person turns on once in Android's
// settings; without it the screen is shown only. Everything is open source (pion/webrtc,
// MIT) or part of Android itself, so the Apache 2.0 licence of Action Tunnel is kept.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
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
}

var phoneRTCs sync.Map // session id -> *phoneRTC

// pending requests, known on every device so the phone learns them wherever it is connected
type phoneScreenReq struct {
	SID  string `json:"sid"`
	Node string `json:"node"`
	User string `json:"user"`
	T    int64  `json:"t"`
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
		Dev string `json:"dev"`
		SDP string `json:"sdp"`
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
	req := phoneScreenReq{SID: s.id, Node: self, User: c.Name, T: time.Now().Unix()}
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
	writeJSON(w, 200, map[string]any{"sdp": ld.SDP, "id": s.id})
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
	}
	okJSON(w)
}

// PUT /api/phonertc/frame?sid=: one JPEG picture of the screen.
func (a *App) hPhoneRTCFrame(w http.ResponseWriter, r *http.Request, c *Ctx) {
	s := a.phoneSess(w, c, r.URL.Query().Get("sid"))
	if s == nil {
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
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
