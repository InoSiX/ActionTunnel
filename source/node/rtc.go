package main

// ---------- remote desktop over WebRTC (0.6.8) ----------
//
// A browser (or the Windows app) shows a Windows PC's screen and controls it, with no
// VNC or RDP server on the PC and nothing to install on the viewing side.
//
//   viewer ──offer/answer (the normal, signed-in API; through the relay when away)──▶ PC's service
//   viewer ◀════ WebRTC data channels, encrypted (DTLS), peer to peer ════▶ PC's service
//   PC's service ◀── local WebSocket, pinned certificate ──▶ tray helper in the signed-in session
//
// The service runs in session 0 and cannot see the desktop, so the tray helper captures
// the screen (JPEG frames, sent only when the picture changed) and injects the mouse and
// keyboard. The service passes frames to the "screen" channel and input from the "input"
// channel back to the helper.
//
// Connecting: at home and over the Action Tunnel VPN the two ends reach each other
// directly. Elsewhere STUN finds the public addresses, and when the routers do not allow a
// direct path the relay holder relays the packets (TURN, UDP port + 4, opened on the
// router by UPnP). TURN credentials are short-lived and derived from the site key, so
// every device of the site can issue them and the holder can check them.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/turn/v4"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"golang.org/x/net/websocket"
)

type rtcSession struct {
	id      string
	user    string
	session int // Windows session of the helper that serves it
	pc      *webrtc.PeerConnection
	mu      sync.Mutex
	screen  *webrtc.DataChannel
	input   chan string
	helper  *websocket.Conn
	ready   chan struct{} // closed once the helper is connected
	closed  bool
	started time.Time
	frames  atomic.Int64
	saw     atomic.Int32 // reports from the viewer, logged
	bytes   atomic.Int64
	drops   int    // 0.8.0: pictures skipped because the viewer's path was full
	stopAgt func() // ends the SYSTEM agent (0.7.0); nil when the tray app serves it
	// 0.7.6: the picture as H.264 video, when the viewer takes it and the PC can encode it
	video videoOut
	vdc   *dcVideo // after 1.0.4: H.265 on a data channel instead of the track (nil: not used)
	// rtc_switch.go: H.264 and H.265 change places while connected
	switchable          bool   // started as H.264 or H.265
	no265               bool   // a guest whose browser failed to decode H.265
	wantCodec, wantMode string // what the helper was last asked for
	lastV               time.Time
	// 1.0.2: the PC's sound (Opus, 20 ms a packet) when the viewer asked for it
	audio *webrtc.TrackLocalStaticSample
	// after 1.0.2 (Play Together): controllers on their own unordered, never-resent channel
	// ("pad"), passed to the helper ahead of anything else; play: a guest (screen and
	// controllers only, no mouse, keys or clipboard)
	play string // the Play Together guest's session id ("" for a signed-in viewer)
	// a remote desktop link's guest (guestdesk.go): nothing is passed either way until the
	// tray app has said it keeps Action Tunnel's own windows away from them
	guest      bool
	guestReady atomic.Bool

	activity                                        string       // what this connection is for, in the log
	lossNow, lossWorst, lossTotal, keyAsks, skipped atomic.Int64 // from the viewer's own reports (rtc_stats.go)
	lossAt                                          atomic.Int64 // when the last of them came (UnixNano)
	// the Play Together room's controller/media helpers (playhost.go, playmedia.go): no viewer PC
	onNote, onRumble func([]byte)
	onVideo          func(frame []byte, size int)
	onAudio          func(pkt []byte)
	onKeyAsk         func()
	onUnsub          func()
	pad              chan []byte
	padSlots         *padSlotBuf // Play Together padHost: latest state per slot, no cross-player eviction
	padDC            *webrtc.DataChannel
	padSeq           [4]uint16
	padHas           [4]bool
	padAt            [4]time.Time
	padN             atomic.Int64 // controller packets passed on
	// after 1.0.7: a viewer's tabs keep one connection per screen or window; the hidden ones
	// are held (nothing captured or sent)
	held      atomic.Bool
	codec     string // what the viewer was answered with
	monitor   int
	window    int64
	soundOnly bool
	// a Raspberry Pi or Linux PC serves its own screen (rtc_pi_linux.go)
	// dynamic UPnP UDP port mapping for direct low-latency P2P (Play Together / Voice WebRTC)
	upnp        *rtcUPNPMapping
	stopLocal   func()
	lastPerfLog time.Time
	helperErr   string // why the helper said it stopped, in its own words
	lastPath    string // nominated ICE path captured while connected (rtc_stats.go)
	lastAct     atomic.Int64 // unix nano of last remote desktop input (2h idle auto-disconnect)
}

var rtcSessions sync.Map // id -> *rtcSession

var rtcApp *App // for the sessions' own clean-up

// rtcMonitors: how many screens the PC has (0 = not known yet), so the Remote Desktop page
// can offer each screen on its own (0.6.9). The tray app reports it with every poll, and a
// screen helper's note while sharing; it is kept in the device's record over restarts.
var rtcMonitors struct {
	sync.Mutex
	n int
}

// rtcOS: Windows only. AT_RTC_ANYOS=1 lets a test build on Linux answer, with a stand-in helper.
var rtcOS = runtime.GOOS == "windows" || os.Getenv("AT_RTC_ANYOS") == "1"

func (s *rtcSession) sessionID() int {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	return sess
}

func (s *rtcSession) close(why string) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	said := s.helperErr
	h := s.helper
	dc := s.screen
	local := s.stopLocal
	s.mu.Unlock()
	if h != nil {
		h.Close()
	}
	// 0.7.9: the viewer is told why, instead of a bare "disconnected"
	if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen && !strings.Contains(why, "viewer") {
		text := "The screen sharing ended: " + why + "."
		if said != "" {
			text = said // the helper's own reason says more than ours
		}
		b, _ := json.Marshal(map[string]string{"error": text})
		dc.SendText(string(b))
		time.Sleep(300 * time.Millisecond)
	}
	if local != nil {
		local()
	}
	if s.pc != nil {
		if s.activity != "" {
			s.mu.Lock()
			savedPath := s.lastPath
			s.mu.Unlock()
			logf("%s session %s: %s; %s", s.activity, s.id, rtcPathWithFallback(s.pc, s.upnp, savedPath), s.viewerReports())
		}
		s.pc.Close()
	}
	if s.upnp != nil {
		s.upnp.close()
	}
	s.mu.Lock()
	stopAgt := s.stopAgt
	s.stopAgt = nil
	sess := s.session
	s.mu.Unlock()
	if stopAgt != nil {
		stopAgt()
		if rtcApp != nil { // the tray stops showing "Stop screen sharing"
			rtcApp.helper.add(HelperCmd{Type: "rtc-notice", Text: s.id, Action: "end", Session: sess})
		}
	}
	rtcSessions.Delete(s.id)
	if unsub := s.onUnsub; unsub != nil {
		s.onUnsub = nil
		unsub()
	}
	if s.play != "" && s.pc != nil && rtcApp != nil {
		go rtcApp.playRecodecSoon(s.play) // the room may go back to H.265 (rtc_switch.go)
	}
	logf("remote screen: session %s ended (%s) after %s, %d frames, %s", s.id, why, time.Since(s.started).Round(time.Second), s.frames.Load(), humanBytes(s.bytes.Load()))
}

// rtcTurnSecret: the TURN secret every device of the site computes the same way.
func (a *App) rtcTurnSecret() []byte {
	a.mu.Lock()
	k := append([]byte{}, a.node.SiteKey...)
	a.mu.Unlock()
	m := hmac.New(sha256.New, k)
	m.Write([]byte("actiontunnel-turn-v1"))
	return m.Sum(nil)
}

func turnPassword(secret []byte, user string) string {
	m := hmac.New(sha1.New, secret)
	m.Write([]byte(user))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

const turnRealm = "actiontunnel"

func (a *App) turnPort() int { return a.node.Port + 4 }

// rtcICE: the servers the viewer and this PC use to find a path: public STUN, the site's
// own TURN on the relay holder (its home address and the site's internet name), and any
// the master added in Settings › Remote connections.
func (a *App) rtcICE() []map[string]any {
	a.mu.Lock()
	st := a.settings()
	holder := decode[NodeRec](a.recGet("node", a.relayHolder()))
	extra := append([]string{}, st.RTCICE...)
	ddns := st.DDNS
	if holder != nil && holder.DDNS != "" {
		ddns = holder.DDNS
	}
	port := 47114
	if holder != nil && holder.Port > 0 {
		port = holder.Port + 4
	}
	outside := st.outPort("turn", port) // 0.7.6
	a.mu.Unlock()
	out := []map[string]any{{"urls": []string{"stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302"}}}
	if holder != nil {
		user := strconv.FormatInt(time.Now().Add(12*time.Hour).Unix(), 10) + ":at"
		pass := turnPassword(a.rtcTurnSecret(), user)
		urls := []string{}
		for _, n := range holder.Nets {
			if n.IP != "" && !strings.Contains(n.IP, ":") {
				urls = append(urls, fmt.Sprintf("turn:%s:%d?transport=udp", n.IP, port))
				break
			}
		}
		if ddns != "" {
			urls = append(urls, fmt.Sprintf("turn:%s:%d?transport=udp", ddns, outside))
		}
		if len(urls) > 0 {
			out = append(out, map[string]any{"urls": urls, "username": user, "credential": pass})
		}
	}
	for _, u := range extra {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, map[string]any{"urls": []string{u}})
		}
	}
	return out
}

func iceForPion(l []map[string]any) []webrtc.ICEServer {
	out := []webrtc.ICEServer{}
	for _, s := range l {
		is := webrtc.ICEServer{}
		if u, ok := s["urls"].([]string); ok {
			is.URLs = u
		}
		if v, ok := s["username"].(string); ok {
			is.Username = v
		}
		if v, ok := s["credential"].(string); ok {
			is.Credential = v
		}
		out = append(out, is)
	}
	return out
}

// GET /api/rtc/config: whether this device can share its screen, and the ICE servers.
func (a *App) hRTCConfig(w http.ResponseWriter, r *http.Request, c *Ctx) {
	ok, why := true, ""
	pi, piWhy := a.rtcPiReady()
	if piWhy != "" || pi {
		ok, why = pi, piWhy
	} else if !rtcOS {
		ok, why = false, "Screen sharing over WebRTC needs a Windows PC."
	} else if !a.helper.connected() && a.rtcAgentSession() < 0 {
		ok, why = false, "Nobody is signed in to this PC's desktop, or the Action Tunnel tray app is not running there."
	}
	rtcMonitors.Lock()
	mons := rtcMonitors.n
	rtcMonitors.Unlock()
	codecs, _, hasFF, codecWhy := a.rtcCodecsDetailed() // 0.9.3+: what this PC can send as video, best first
	writeJSON(w, 200, map[string]any{"ok": ok, "why": why, "iceServers": a.rtcICE(), "monitors": mons, "codecs": codecs, "ffmpeg": hasFF, "codecWhy": codecWhy, "tabs": !pi, "liveCodec": !pi, "videoOnly": pi})
}

// POST /api/rtc/identify: every screen of this PC shows its number for a few seconds, so
// that a screen can be told apart wherever one is picked. The tray app draws them.
func (a *App) hRTCIdentify(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !rtcOS || !a.helper.connected() {
		fail(w, 409, "The numbers cannot be shown: nobody is signed in to this PC's desktop, or the Action Tunnel tray app is not running there.")
		return
	}
	a.helper.add(HelperCmd{Type: "identify"})
	okJSON(w)
}

// POST /api/rtc/offer {sdp, fps, width, quality}: the viewer's offer; answers with this PC's.
// rtcOfferIn: what a viewer asks for.
type rtcOfferIn struct {
	SDP      string `json:"sdp"`
	FPS      int    `json:"fps"`
	Width    int    `json:"width"`
	Quality  int    `json:"quality"`
	Monitor  int    `json:"monitor"`
	Window   int64  `json:"-"`        // Play Together: one window instead of a screen
	Second   int    `json:"-"`        // Play Together: 1 + a second screen shared with Monitor
	Sound    int64  `json:"-"`        // Play Together: the host's choice of sound (playRoom.Sound)
	Direct   bool   `json:"direct"`   // 0.7.1: never through the Cluster Master's relay (TURN)
	Codec    string `json:"codec"`    // 0.9.3: "av1", "vp9", "vp8", "h264" (default) for the video track
	H264Mode string `json:"h264Mode"` // "smooth" (constant fps) or "eco" (<=30 fps, change-driven)
	Room     string `json:"-"`        // the Play Together link whose router port this uses
	AtOnce   bool   `json:"-"`        // Play Together: each picture shown as it arrives, unbuffered
	Cursor   *bool  `json:"cursor"`   // 1.0.1: false when the viewer shows its own mouse pointer (no second, drawn one)
	Audio    bool   `json:"audio"`    // 1.0.2: the viewer takes the PC's sound (its offer has an audio line)
	DC265    bool   `json:"dc265"`    // after 1.0.4: the viewer decodes H.265 from a data channel (the Windows app)
	Wrap265  bool   `json:"-"`        // the page takes H.265 labelled VP8 (rtc_wrap265.go)
	Pct      int    `json:"-"`        // Play Together: picture data as a percent of the usual
	EncSpeed int    `json:"-"`        // QualityVsSpeed (0..100)
	H264Prof int    `json:"-"`        // 0 auto, 66 Baseline, 77 Main, 100 High
	RateCtrl string `json:"-"`        // "vbr" or "cbr"
	KeySecs  int    `json:"-"`        // 0 default, or 2..30 s
	// after 1.0.6: no picture, only the PC's sound (the VNC viewer, whose protocol has none)
	SoundOnly bool `json:"soundOnly"`
	// after 1.0.7: opened as a hidden tab (capture starts when it is shown)
	Held bool `json:"held"`
	// after 1.0.7: a signed-in viewer's tab of one window (Window is what counts; Play
	// Together sets it itself and never from what a guest sends)
	ViewWindow int64  `json:"window"`
	GuestDesk  string `json:"-"` // a remote desktop link's id: its guest (guestdesk.go)
	Shared     bool   `json:"-"` // Play Together: attach to the room's shared encoder instead of starting one
}

func (s *rtcSession) requestKey() {
	s.mu.Lock()
	cb := s.onKeyAsk
	s.mu.Unlock()
	if cb != nil {
		cb()
		return
	}
	select {
	case s.input <- `{"t":"kf"}`:
	default:
	}
}

func (a *App) hRTCOffer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in rtcOfferIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Window = in.ViewWindow
	res, code, msg := a.rtcOpen(in, c.Name, "")
	if code != 0 {
		fail(w, code, msg)
		return
	}
	a.auditLog(c, "remote screen", "WebRTC session "+res["id"].(string), true)
	writeJSON(w, 200, res)
}

// rtcOpen answers a viewer's offer and starts the capture on the PC. who is the viewer's name;
// play is set for a Play Together guest (after 1.0.2): the screen and controllers only.
// On failure it gives the HTTP status and the reason.
func (a *App) rtcOpen(in rtcOfferIn, who, play string) (map[string]any, int, string) {
	pi, piWhy := a.rtcPiReady()
	guest := in.GuestDesk != ""
	if play != "" || guest {
		pi = false // Play Together and remote desktop links are hosted by Windows PCs
	}
	if piWhy != "" && play == "" && !guest {
		return nil, 409, piWhy
	}
	if !rtcOS && !pi {
		return nil, 400, "screen sharing over WebRTC needs a Windows PC"
	}
	// a link's guest is served only by the tray app (the signed-in person's rights): the SYSTEM
	// agent would let them answer administrator prompts and so switch Action Tunnel off
	if !pi && !a.helper.connected() && (guest || a.rtcAgentSession() < 0) {
		return nil, 409, "nobody is signed in to the desktop, or the Action Tunnel tray app is not running there"
	}
	// hidden tabs cost next to nothing: four pictures at once, twelve connections in all
	n, all := 0, 0
	rtcSessions.Range(func(_, v any) bool {
		if s := v.(*rtcSession); s.pc != nil {
			all++
			if !s.held.Load() {
				n++
			}
		}
		return true
	})
	if n >= 4 && !in.Held || all >= 12 {
		return nil, 429, "four people are already viewing this screen"
	}
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(8*time.Second, 25*time.Second, 2*time.Second)
	var upnp *rtcUPNPMapping
	activity := "remote screen"
	if play != "" {
		room, desc := in.Room, "Action Tunnel Play Together"
		activity = "Play Together"
		if room == "" { // voice screen share
			room, desc, activity = sfuShareMapName, sfuShareMapName, "voice screen share"
		}
		upnp = rtcUPNPOpen(&se, desc, room)
	} else if guest {
		activity = "guest remote desktop"
		upnp = rtcUPNPOpen(&se, "Action Tunnel remote desktop link", in.Room)
	}
	resendPlain := &atomic.Bool{} // set below for a track that can change codec
	api, err := rtcSwitchAPI(se, resendPlain)
	if err != nil {
		upnp.close()
		return nil, 500, err.Error()
	}
	ice := a.rtcICE()
	if in.Direct {
		ice = iceDirectOnly(ice)
	}
	pc, err := api.NewPeerConnection(webrtc.Configuration{ICEServers: iceForPion(ice)})
	if err != nil {
		upnp.close()
		return nil, 500, err.Error()
	}
	s := &rtcSession{id: randHex(8), user: who, pc: pc, upnp: upnp, input: make(chan string, 256), ready: make(chan struct{}), started: time.Now(),
		play: play, guest: guest, activity: activity, pad: make(chan []byte, 64), monitor: in.Monitor, window: in.Window, soundOnly: in.SoundOnly}
	s.held.Store(in.Held && play == "")
	s.lastAct.Store(time.Now().UnixNano())
	if play == "" {
		go func() {
			tk := time.NewTicker(time.Minute)
			defer tk.Stop()
			for range tk.C {
				s.mu.Lock()
				closed := s.closed
				s.mu.Unlock()
				if closed {
					return
				}
				if time.Since(time.Unix(0, s.lastAct.Load())) >= 2*time.Hour {
					s.close("no activity for 2 hours")
					return
				}
			}
		}()
	}
	wrap := offerTakesWrap(in.SDP, in.Wrap265)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "screen":
			s.mu.Lock()
			s.screen = dc
			s.mu.Unlock()
			dc.SetBufferedAmountLowThreshold(512 << 10)
			if wrap {
				s.wrapKeyAsks(dc)
			}
		case "video":
			if s.vdc != nil {
				s.vdc.open(dc, s.requestKey)
			}
		case "pad":
			if guest {
				return
			}
			s.mu.Lock()
			s.padDC = dc
			s.mu.Unlock()
			dc.OnMessage(func(m webrtc.DataChannelMessage) {
				s.lastAct.Store(time.Now().UnixNano())
				s.onPad(dc, m)
			})
		case "input":
			if play != "" { // a guest's mouse, keys and clipboard are never taken
				dc.OnMessage(func(m webrtc.DataChannelMessage) {
					if m.IsString && string(m.Data) == `{"t":"bye"}` {
						go s.close("the viewer closed it")
					}
				})
				return
			}
			dc.OnMessage(func(m webrtc.DataChannelMessage) {
				if m.IsString && len(m.Data) < 200 && s.viewerSaid(m.Data) {
					return
				}
				// clipboard text (0.7.4) may be longer than an input event
				if !m.IsString || len(m.Data) > 4096 && !(len(m.Data) <= 64<<10 && strings.HasPrefix(string(m.Data), `{"t":"clip"`)) {
					return
				}
				if string(m.Data) == `{"t":"bye"}` {
					go s.close("the viewer closed it")
					return
				}
				if guest && (!s.guestReady.Load() || !deskInputAllowed(m.Data)) {
					return
				}
				if strings.HasPrefix(string(m.Data), `{"t":"codec"`) {
					go a.viewerSwitch(s, string(m.Data))
					return
				}
				if strings.HasPrefix(string(m.Data), `{"t":"hold"`) {
					on := strings.Contains(string(m.Data), `"on":1`)
					if s.held.Swap(on) != on {
						if on {
							logf("remote screen: session %s: held (tab hidden)", s.id)
						} else {
							logf("remote screen: session %s: resumed (tab shown)", s.id)
						}
					}
				} else {
					s.lastAct.Store(time.Now().UnixNano())
				}
				select {
				case s.input <- string(m.Data):
				default: // the helper is not keeping up: drop, the next event carries the state
				}
			})
		}
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		rtcTrouble(s.activity+" session "+s.id+" ("+who+")", pc, upnp, st, s.viewerReports)
		switch st {
		case webrtc.PeerConnectionStateConnected:
			if p := rtcNominatedPath(pc); p != "" {
				s.mu.Lock()
				s.lastPath = p
				s.mu.Unlock()
			}
			logf("remote screen: session %s: the viewer connected after %s", s.id, s.age())
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
			go s.close("connection " + st.String())
		case webrtc.PeerConnectionStateDisconnected:
			go func() {
				time.Sleep(15 * time.Second)
				if s.pc.ConnectionState() == webrtc.PeerConnectionStateDisconnected {
					s.close("the viewer went away")
				}
			}()
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: in.SDP}); err != nil {
		pc.Close()
		return nil, 400, "the viewer's offer was not understood: " + err.Error()
	}
	// 0.7.6: a viewer that asks for video gets the picture as H.264 (Media Foundation on the
	// PC); the JPEG frames on the "screen" channel stay as the fallback
	// 0.9.3: or AV1, VP9, VP8 through ffmpeg on the PC, when the viewer asks and both have it
	have, encs := a.rtcCodecs()
	vcodec := rtcPickCodec(strings.ToLower(in.Codec), dcOfferSDP(in.SDP, in.DC265 || wrap), have)
	s.switchable = vcodec == "h264" || vcodec == "h265"
	track := vcodec
	if in.DC265 && s.switchable {
		// H.265 goes on the data channel; the track beside it carries H.264 when that is chosen
		s.vdc = &dcVideo{}
		track = "h264"
		if !strings.Contains(strings.ToUpper(in.SDP), "H264/90000") {
			track = ""
		}
	}
	if capab, ok := rtcCodecMime(track); ok {
		var tr videoOut
		var err error
		if s.switchable {
			st := newSwapTrack(track, "screen")
			st.atOnce, st.wrap = in.AtOnce, wrap
			tr = st
			resendPlain.Store(true)
		} else {
			tr, err = webrtc.NewTrackLocalStaticSample(capab, "video", "screen")
		}
		if err == nil {
			if snd, err := pc.AddTrack(tr); err == nil {
				s.video = tr
				go func() { // the viewer asks for a fresh key frame after a loss (PLI/FIR)
					for {
						pkts, _, err := snd.ReadRTCP()
						if err != nil {
							return
						}
						for _, p := range pkts {
							switch rr := p.(type) {
							case *rtcp.ReceiverReport:
								for _, r := range rr.Reports {
									s.noteLoss(r.FractionLost, r.TotalLost)
								}
							case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
								if st, ok := tr.(*swapTrack); ok && st.wrapped() {
									continue
								}
								s.keyAsks.Add(1)
								s.requestKey()
							}
						}
					}
				}()
			}
		}
	}
	// 1.0.2: the PC's sound on an audio track (the helper captures what the speakers play)
	if in.Audio && rtcOfferHasAudio(in.SDP) {
		// The sound has a stream name of its own: under the picture's name the viewer holds the
		// picture, and so the mouse, back to match the sound (about 125 ms on H.264).
		if tr, err := rtcAddAudio(pc, "screen-sound"); err == nil {
			s.audio = tr
		}
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		pc.Close()
		return nil, 500, err.Error()
	}
	gathered := rtcGathered(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		pc.Close()
		return nil, 500, err.Error()
	}
	s.codec = ""
	if s.video != nil || s.vdc != nil {
		s.codec = vcodec
	}
	rtcSessions.Store(s.id, s)
	// the tray app in the signed-in session captures and controls the screen
	ov := map[string]any{"fps": clampInt(in.FPS, 1, 60, 15), "width": clampInt(in.Width, 640, 3840, 1600),
		"quality": clampInt(in.Quality, 20, 95, 60), "monitor": in.Monitor, "cursor": in.Cursor == nil || *in.Cursor}
	if s.audio != nil {
		ov["audio"] = true
	}
	if in.Pct > 0 {
		ov["pct"] = in.Pct
	}
	if in.EncSpeed > 0 {
		ov["encSpeed"] = in.EncSpeed
	}
	if in.H264Prof == 66 || in.H264Prof == 77 || in.H264Prof == 100 {
		ov["h264Prof"] = in.H264Prof
	}
	if in.RateCtrl == "vbr" || in.RateCtrl == "cbr" {
		ov["rateCtrl"] = in.RateCtrl
	}
	if in.KeySecs >= 2 && in.KeySecs <= 30 {
		ov["keySecs"] = in.KeySecs
	}
	if play != "" {
		ov["play"] = true
	}
	if guest {
		ov["guest"] = true
	}
	if in.Second > 0 {
		ov["mon2"] = in.Second - 1
	}
	if in.Window != 0 {
		ov["window"] = in.Window
	}
	if in.Sound != 0 {
		ov["snd"] = in.Sound
	}
	if s.held.Load() {
		ov["hold"] = true
	}
	if in.SoundOnly {
		ov["soundOnly"] = true
	}
	// the viewer says it decodes a better H.264 profile than Baseline
	if play != "" && offerTakesMain(in.SDP) {
		ov["main264"] = true
	}
	if play != "" && offerTakesHigh(in.SDP) {
		ov["high264"] = true
	}
	// H.265 that gives no picture may change to H.264 on the track that is there
	if s.switchable && s.video != nil && strings.Contains(strings.ToUpper(in.SDP), "H264/90000") {
		ov["toH264"] = true
	}
	if s.video != nil || s.vdc != nil {
		ov["codec"] = vcodec
		s.wantCodec, s.wantMode = vcodec, "smooth"
		if in.H264Mode == "eco" {
			s.wantMode = "eco"
		}
		if (vcodec == "h264" || vcodec == "h265") && (in.H264Mode == "smooth" || in.H264Mode == "eco") {
			ov["h264Mode"] = in.H264Mode
		}
		if e := encs[vcodec]; e != "" {
			ov["ffmpeg"], ov["encoder"], ov["encArgs"] = a.ffmpegPath(), e, rtcEncoderArgs(e)
		}
	}
	if in.Shared {
		rtcApp = a
	} else if pi {
		rtcApp = a
		a.rtcPiStart(s, ov, who)
	} else {
		a.rtcStartCapture(s, ov, who, play)
	}
	// waited for last: the capture helper above starts while the addresses are still being found
	gathered()
	return map[string]any{"sdp": s.upnp.advertise(pc.LocalDescription().SDP), "id": s.id, "dc265": s.vdc != nil && vcodec == "h265", "codec": vcodec, "wrap": wrap, "soundOnly": in.SoundOnly}, 0, ""
}

// rtcStartCapture starts the helper that captures (or, for a Play Together room, only takes
// controllers) for a session.
func (a *App) rtcStartCapture(s *rtcSession, ov map[string]any, who, play string) {
	if ov["play"] == true {
		if exes := playExcludeExes(a.settings().playExclude()); len(exes) > 0 {
			ov["mute"] = exes
		}
	}
	opts, _ := json.Marshal(ov)
	a.mu.Lock()
	port := a.node.Port
	a.mu.Unlock()
	rtcApp = a
	// 0.7.0: the SYSTEM agent in the console session first (it reaches programs run as
	// administrator and the sign-in screen); the tray app when the agent cannot start.
	// Play Together takes the tray app first: Windows captures a single window only for the
	// signed-in user, and the voices to leave out of the sound play in that app.
	// A viewer's tab of one window goes the same way, for the same reason.
	if as := a.rtcAgentSession(); as >= 0 && !s.guest && (play == "" && ov["window"] == nil || !a.helper.connected()) {
		s.mu.Lock()
		s.session = as // 0.7.9: before the agent starts, so a quick agent is not refused
		s.mu.Unlock()
		if stop, err := a.rtcStartAgent(s.id, port, opts, who, as); err == nil {
			s.mu.Lock()
			s.stopAgt = stop
			s.mu.Unlock()
			a.helper.add(HelperCmd{Type: "rtc-notice", Text: s.id, Body: rtcNoticeName(who, play), Session: as})
		} else {
			logf("remote screen: the agent did not start (%v); using the tray app", err)
		}
	}
	s.mu.Lock()
	noAgent := s.stopAgt == nil
	s.mu.Unlock()
	if noAgent {
		sess := activeSession()
		s.mu.Lock()
		s.session = sess
		s.mu.Unlock()
		a.helper.add(HelperCmd{Type: "rtc-start", Text: s.id, Cmd: string(opts), Session: sess, Action: strconv.Itoa(port),
			Body: who})
	}
	logf("remote screen: %s opened session %s", who, s.id)
	go func() { // the helper did not come: tell the viewer and end it
		s.mu.Lock()
		agt := s.stopAgt != nil
		s.mu.Unlock()
		if agt { // the agent did not connect: the tray app instead (0.7.0)
			select {
			case <-s.ready:
				return
			case <-time.After(10 * time.Second):
			}
			s.mu.Lock()
			stop := s.stopAgt
			s.stopAgt = nil
			sess := s.session
			s.mu.Unlock()
			if stop != nil {
				stop()
			}
			a.helper.add(HelperCmd{Type: "rtc-notice", Text: s.id, Action: "end", Session: sess})
			if a.helper.connected() {
				logf("remote screen: the agent did not connect; using the tray app")
				sess := activeSession()
				s.mu.Lock()
				s.session = sess
				s.mu.Unlock()
				a.helper.add(HelperCmd{Type: "rtc-start", Text: s.id, Cmd: string(opts), Session: sess, Action: strconv.Itoa(port), Body: who})
			}
		}
		select {
		case <-s.ready:
		case <-time.After(20 * time.Second):
			s.mu.Lock()
			dc := s.screen
			s.mu.Unlock()
			if dc != nil {
				dc.SendText(`{"error":"The tray app on the PC did not start the screen capture. Make sure it runs and is up to date (0.6.8 or newer)."}`)
			}
			time.Sleep(time.Second)
			s.close("the tray app did not answer")
		}
	}()
}

// rtcGathered waits for enough network addresses to answer with, not for every STUN and TURN
// server to answer or time out (up to 5 seconds on each connect). Call it before
// SetLocalDescription; call what it returns when the answer is about to be sent.
func rtcGathered(pc *webrtc.PeerConnection) func() {
	done := webrtc.GatheringCompletePromise(pc)
	found := make(chan bool, 64) // true: an address beyond this PC's own
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			select {
			case found <- c.Typ != webrtc.ICECandidateTypeHost:
			default:
			}
		}
	})
	start := time.Now()
	return func() {
		limit := time.After(time.Until(start.Add(3 * time.Second)))
		var quiet <-chan time.Time
		outside := false
		for {
			select {
			case <-done:
				return
			case <-limit: // send what was found so far
				return
			case <-quiet:
				return
			case o := <-found:
				outside = outside || o
				wait := 1500 * time.Millisecond
				if outside {
					wait = 400 * time.Millisecond
				}
				quiet = time.After(wait)
			}
		}
	}
}

func rtcNoticeName(who, play string) string {
	if play != "" {
		return who + " (Play Together)"
	}
	return who
}

// padSlotBuf holds the latest 20-byte controller state for each Play Together guest slot
// (slots 2-4 -> indices 0-2). Keeping one cell per slot prevents one player's stick spam
// from evicting another player's button press when the loopback socket stalls.
type padSlotBuf struct {
	mu    sync.Mutex
	data  [3][20]byte
	dirty uint8
	rr    int
	wake  chan struct{}
}

func newPadSlotBuf() *padSlotBuf {
	return &padSlotBuf{wake: make(chan struct{}, 1)}
}

func (ps *padSlotBuf) set(idx int, b []byte) {
	if idx < 0 || idx > 2 || len(b) < 20 {
		return
	}
	ps.mu.Lock()
	copy(ps.data[idx][:], b[:20])
	ps.dirty |= 1 << idx
	ps.mu.Unlock()
	select {
	case ps.wake <- struct{}{}:
	default:
	}
}

func (s *rtcSession) nextPadSlot() ([]byte, bool) {
	ps := s.padSlots
	if ps == nil {
		return nil, false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.dirty == 0 {
		return nil, false
	}
	for n := 0; n < 3; n++ {
		i := (ps.rr + n) % 3
		if ps.dirty&(1<<i) != 0 {
			ps.dirty &^= 1 << i
			ps.rr = (i + 1) % 3
			b := ps.data[i]
			return b[:], true
		}
	}
	return nil, false
}

// onPad: one message on the "pad" channel. [P]: a controller's state (20 bytes), passed on
// unless an older one than the last arrived (the channel is unordered); [T]: a ping, sent
// straight back so the viewer sees the delay to this PC.
func (s *rtcSession) onPad(dc *webrtc.DataChannel, m webrtc.DataChannelMessage) {
	if m.IsString || len(m.Data) == 0 || len(m.Data) > 64 {
		return
	}
	d := m.Data
	switch d[0] {
	case 'T':
		dc.Send(d)
	case 'Q': // a Play Together guest's measured ping (ms)
		if s.play != "" && len(d) >= 3 {
			playPing(s.play, int(d[1])|int(d[2])<<8)
		}
	case 'P':
		if len(d) < 20 {
			return
		}
		i := d[1] & 3
		seq := uint16(d[2]) | uint16(d[3])<<8
		now := time.Now()
		gone := d[16]&1 != 0
		if gone {
			// Reset sequence tracking on disconnect so a replugged controller starting
			// from a fresh sequence number is never dropped as stale.
			s.padHas[i] = false
			s.padAt[i] = time.Time{}
		} else {
			if s.padHas[i] && now.Sub(s.padAt[i]) < time.Second && int16(seq-s.padSeq[i]) <= 0 {
				return // late or a repeat
			}
			s.padHas[i], s.padSeq[i], s.padAt[i] = true, seq, now
		}
		if s.play != "" { // the room decides which controller this is (playhost.go)
			playPad(s.play, d[:20])
			s.padN.Add(1)
			return
		}
		b := append([]byte(nil), d[:20]...)
		select {
		case s.pad <- b:
		default: // full: the oldest goes, the newest state matters
			select {
			case <-s.pad:
			default:
			}
			select {
			case s.pad <- b:
			default:
			}
		}
		s.padN.Add(1)
	}
}

// rtcAddAudio adds the PC's sound track (Opus, stereo) to the answer.
func rtcAddAudio(pc *webrtc.PeerConnection, stream ...string) (*webrtc.TrackLocalStaticSample, error) {
	name := "screen" // the picture's stream: the viewer keeps the two in step
	if len(stream) > 0 {
		name = stream[0]
	}
	tr, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2,
		SDPFmtpLine: "minptime=10;useinbandfec=1;stereo=1;sprop-stereo=1"}, "audio", name)
	if err != nil {
		return nil, err
	}
	snd, err := pc.AddTrack(tr)
	if err != nil {
		return nil, err
	}
	go func() { // read (and drop) the viewer's reports, so the sender keeps going
		buf := make([]byte, 1500)
		for {
			if _, _, err := snd.Read(buf); err != nil {
				return
			}
		}
	}()
	return tr, nil
}

// rtcOfferHasAudio: the viewer's offer can receive sound (an audio line that takes Opus).
func rtcOfferHasAudio(sdp string) bool {
	low := strings.ToLower(sdp)
	return strings.Contains(low, "m=audio ") && strings.Contains(low, "opus/48000")
}

// writeVideoFrame sends one frame stamped with when it came, gap after the one before.
// WriteSample stamps a frame with the time so far and adds Duration afterwards, so passing
// the gap as Duration stamped every frame one gap late: after a still screen the next
// picture looked very late to the viewer, which then buffered more (a sluggish feel). An
// empty sample moves the clock alone (no packet, no sequence number).
func writeVideoFrame(t videoOut, frame []byte, gap time.Duration) error {
	if gap > 0 {
		if err := t.WriteSample(media.Sample{Duration: gap}); err != nil {
			return err
		}
	}
	return t.WriteSample(media.Sample{Data: frame})
}

// offerTakesMain: the offer names H.264 Main (4d) or High (64, which includes Main).
func offerTakesMain(sdp string) bool {
	l := strings.ToLower(sdp)
	return strings.Contains(l, "profile-level-id=4d") || strings.Contains(l, "profile-level-id=64")
}

// offerTakesHigh: the offer explicitly advertises H.264 High profile (64).
func offerTakesHigh(sdp string) bool {
	return strings.Contains(strings.ToLower(sdp), "profile-level-id=64")
}

// iceDirectOnly drops the relay (TURN) servers: the picture goes straight between the two
// devices or not at all (0.7.1).
func iceDirectOnly(l []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, s := range l {
		keep := []string{}
		us, _ := s["urls"].([]string)
		for _, u := range us {
			if !strings.HasPrefix(u, "turn") {
				keep = append(keep, u)
			}
		}
		if len(keep) > 0 {
			out = append(out, map[string]any{"urls": keep})
		}
	}
	return out
}

func clampInt(v, lo, hi, def int) int {
	if v == 0 {
		return def
	}
	return max(lo, min(hi, v))
}

// GET /api/local/rtc?sid=…: the tray helper's WebSocket for one session (loopback only,
// from the Windows session the session was given to).
func (a *App) hRTCHelper(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return
	}
	v, ok := rtcSessions.Load(r.URL.Query().Get("sid"))
	if !ok {
		fail(w, 404, "no such session")
		return
	}
	s := v.(*rtcSession)
	s.mu.Lock()
	want := s.session
	s.mu.Unlock()
	if sess, err := helperSession(r); err != nil || (runtime.GOOS == "windows" && sess != want) {
		logf("remote screen: session %s refused a capture helper from Windows session %d (wants %d): %v", s.id, sess, want, err)
		fail(w, 403, "this session belongs to another desktop")
		return
	}
	websocket.Server{Handshake: func(*websocket.Config, *http.Request) error { return nil }, Handler: func(ws *websocket.Conn) {
		ws.MaxPayloadBytes = 8 << 20
		s.mu.Lock()
		if s.helper != nil || s.closed {
			s.mu.Unlock()
			ws.Close()
			return
		}
		s.helper = ws
		s.mu.Unlock()
		logf("remote screen: session %s: the capture helper connected after %s", s.id, s.age())
		close(s.ready)
		if s.guest {
			time.AfterFunc(10*time.Second, func() {
				if !s.guestReady.Load() {
					s.close("the Action Tunnel app on the PC needs an update before it can take link guests")
				}
			})
		}
		done := make(chan struct{})
		go func() { // input from the viewer to the helper (controllers first, as binary)
			var slotWake <-chan struct{}
			if s.padSlots != nil {
				slotWake = s.padSlots.wake
			}
			for {
				if p, ok := s.nextPadSlot(); ok {
					if websocket.Message.Send(ws, p) != nil {
						return
					}
					continue
				}
				select {
				case p := <-s.pad:
					if websocket.Message.Send(ws, p) != nil {
						return
					}
					continue
				default:
				}
				select {
				case <-slotWake:
					if p, ok := s.nextPadSlot(); ok {
						if websocket.Message.Send(ws, p) != nil {
							return
						}
					}
				case p := <-s.pad:
					if websocket.Message.Send(ws, p) != nil {
						return
					}
				case m := <-s.input:
					if websocket.Message.Send(ws, m) != nil {
						return
					}
				case <-done:
					return
				}
			}
		}()
		defer close(done)
		// Pace video writes off the WebSocket receive goroutine so RTP micro-burst sleeps
		// never stall incoming 10 ms Opus audio packets or controller rumble messages.
		var video *videoQueue
		if s.video != nil {
			video = newVideoQueue(s.video, s.passed)
			defer video.close()
		}
		var early [][]byte // codec changes said before the viewer's channel was up
		for {              // frames (binary) and notes (text) from the helper to the viewer
			var msg []byte
			if err := websocket.Message.Receive(ws, &msg); err != nil {
				s.mu.Lock()
				closed := s.closed
				s.mu.Unlock()
				if !closed { // not ended from this side
					logf("remote screen: session %s: lost the capture helper: %v (%s)", s.id, err, s.videoState())
				}
				break
			}
			if bytes.HasPrefix(msg, []byte(`{"error":`)) {
				s.noteHelperError(msg) // and on to the viewer below
			} else if s.guest && !s.guestReady.Load() {
				if bytes.HasPrefix(msg, []byte(`{"guestReady":`)) {
					s.guestReady.Store(true)
				}
				if !bytes.HasPrefix(msg, []byte(`{"log":`)) {
					continue // no picture, sound or note reaches a guest before that
				}
			}
			// shared room media encoder (playmedia.go): fan out Annex-B video and Opus audio directly
			if len(msg) > 1 && msg[0] == 'H' && s.onVideo != nil {
				s.onVideo(msg[1:], len(msg))
				continue
			}
			if len(msg) > 1 && msg[0] == 'A' && s.onAudio != nil {
				s.onAudio(msg[1:])
				continue
			}
			// after 1.0.4: H.265 for a viewer that decodes it itself
			s.mu.Lock()
			onDC := s.vdc != nil && s.codec == "h265"
			s.mu.Unlock()
			if len(msg) > 1 && msg[0] == 'H' && onDC {
				if s.vdc.send(msg[1:], askKeyFrame(s.input)) {
					s.passed(len(msg))
				} else if why := s.vdc.stuck(s.pc.ConnectionState() == webrtc.PeerConnectionStateConnected, time.Now()); why != "" {
					logf("remote screen: session %s: H.265 is not getting through: %s", s.id, why)
					b, _ := json.Marshal(map[string]string{"t": "novideo", "why": why})
					select {
					case s.input <- string(b):
					default:
					}
				}
				continue
			}
			// 0.7.6: H.264 (Annex B, one frame per message, after an "H") goes on the video track
			if len(msg) > 1 && msg[0] == 'H' && video != nil {
				now := time.Now()
				var gap time.Duration
				if !s.lastV.IsZero() {
					gap = now.Sub(s.lastV)
				}
				s.lastV = now
				video.write(msg[1:], gap, len(msg))
				continue
			}
			// after 1.0.2: a game made a controller rumble: [R][index][large][small] to the viewer
			if len(msg) == 4 && msg[0] == 'R' {
				if s.onRumble != nil {
					s.onRumble(msg)
					continue
				}
				s.mu.Lock()
				pdc := s.padDC
				s.mu.Unlock()
				if pdc != nil && pdc.ReadyState() == webrtc.DataChannelStateOpen {
					pdc.Send(msg)
				}
				continue
			}
			if bytes.HasPrefix(msg, []byte(`{"log":`)) { // the helper's line for this log
				var n struct {
					Log string `json:"log"`
				}
				if json.Unmarshal(msg, &n) == nil {
					logf("remote screen: session %s: %s (%s)", s.id, n.Log, s.videoState())
				}
				continue
			}
			if bytes.HasPrefix(msg, []byte(`{"video":"jpeg"`)) {
				s.mu.Lock()
				s.codec, s.wantCodec = "", "" // pictures now; any codec may be picked again
				s.mu.Unlock()
			}
			if bytes.HasPrefix(msg, []byte(`{"switch":`)) {
				if video != nil {
					video.drain() // pictures still waiting are in the codec before
				}
				s.switched(msg) // and on to the viewer below
			}
			if s.onNote != nil && len(msg) > 0 && msg[0] == '{' {
				s.onNote(msg)
				continue
			}
			// the person at the PC stopped a link guest: the link ends with it
			if s.guest && bytes.HasPrefix(msg, []byte(`{"guestStop":`)) {
				deskStopped(s.id)
				continue
			}
			// 1.0.2: the PC's sound, one Opus packet after an "A" (10 ms; 20 from an older helper)
			if len(msg) > 1 && msg[0] == 'A' {
				if s.audio != nil && s.audio.WriteSample(media.Sample{Data: msg[1:], Duration: opusDuration(msg[1:])}) == nil {
					s.bytes.Add(int64(len(msg)))
				}
				continue
			}
			s.mu.Lock()
			dc := s.screen
			s.mu.Unlock()
			// how many screens there are is noted even before the viewer's path is up
			if len(msg) > 0 && msg[0] == '{' {
				a.rtcNoteMonitors(msg)
			}
			if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
				// kept: a viewer that misses one would watch the wrong picture
				if (bytes.HasPrefix(msg, []byte(`{"switch":`)) || bytes.HasPrefix(msg, []byte(`{"video":`)) || bytes.HasPrefix(msg, []byte(`{"display":`))) && len(early) < 8 {
					early = append(early, msg)
				}
				continue
			}
			for _, n := range early {
				dc.SendText(string(n))
			}
			early = nil
			if len(msg) > 0 && msg[0] == '{' { // a note (JSON); frames are JPEG (0xFF 0xD8)
				// 0.8.0: the helper's timings go out with what this end skipped
				if len(msg) > 8 && string(msg[:8]) == `{"perf":` {
					var m map[string]any
					if json.Unmarshal(msg, &m) == nil {
						if p, ok := m["perf"].(map[string]any); ok {
							p["drop"] = s.drops
							p["buf"] = dc.BufferedAmount()
							s.drops = 0
							if b, err := json.Marshal(m); err == nil {
								msg = b
							}
						}
					}
				}
				dc.SendText(string(msg))
				continue
			}
			if dc.BufferedAmount() > 4<<20 {
				s.drops++
				s.skipped.Add(1)
				continue // the viewer's path is slower than the screen changes: skip a frame
			}
			if sendChunked(dc, msg) == nil {
				s.passed(len(msg))
			}
		}
		s.close("the tray app stopped")
	}}.ServeHTTP(w, r)
}

// noteHelperError logs why the helper stopped and keeps it for close, which would
// otherwise tell the viewer only that the tray app stopped.
func (s *rtcSession) noteHelperError(msg []byte) {
	var n struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(msg, &n) != nil || n.Error == "" {
		return
	}
	s.mu.Lock()
	s.helperErr = n.Error
	s.mu.Unlock()
	logf("remote screen: session %s: %s", s.id, n.Error)
}

// rtcNoteMonitors keeps the screen count a helper's note names.
func (a *App) rtcNoteMonitors(msg []byte) {
	var note struct {
		Screen struct {
			Monitors int `json:"monitors"`
		} `json:"screen"`
	}
	if json.Unmarshal(msg, &note) == nil {
		a.setMonitors(note.Screen.Monitors)
	}
}

// setMonitors keeps the screen count and tells the cluster when it changed.
func (a *App) setMonitors(n int) {
	if n < 1 || n > 16 {
		return
	}
	rtcMonitors.Lock()
	changed := rtcMonitors.n != n
	rtcMonitors.n = n
	rtcMonitors.Unlock()
	if changed {
		a.mu.Lock()
		a.publishSelfLocked()
		a.mu.Unlock()
	}
}

// monitorCount is the count for this device's record; before the first report after a
// restart (nobody signed in yet) it is the one the record had.
func monitorCount(prev *NodeRec) int {
	rtcMonitors.Lock()
	defer rtcMonitors.Unlock()
	if rtcMonitors.n == 0 && prev != nil {
		rtcMonitors.n = prev.Monitors
	}
	return rtcMonitors.n
}

// sendChunked sends one frame in messages of at most 60 KB (what every browser takes in
// one data-channel message): a 1-byte header per piece, 1 = more follows, 0 = last.
func sendChunked(dc *webrtc.DataChannel, b []byte) error {
	const max = 60 << 10
	for len(b) > 0 {
		n := min(len(b), max)
		flag := byte(0)
		if n < len(b) {
			flag = 1
		}
		if err := dc.Send(append([]byte{flag}, b[:n]...)); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// POST /api/rtc/close {id}: end a session (the viewer, or someone who may manage devices).
func (a *App) hRTCClose(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	if v, ok := rtcSessions.Load(in.ID); ok {
		v.(*rtcSession).close("closed by " + c.Name)
	}
	okJSON(w)
}

// ---------- TURN on the relay holder ----------

var turnSrv struct {
	sync.Mutex
	srv    *turn.Server
	mapped bool
}

func turnPeerAllowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	return true
}

func turnDown() {
	turnSrv.Lock()
	s := turnSrv.srv
	turnSrv.srv = nil
	turnSrv.Unlock()
	if s != nil {
		s.Close()
	}
}

// turnLoop keeps the TURN server running while this device holds the relay.
func (a *App) turnLoop() {
	for {
		a.mu.Lock()
		holder := a.inSite() && a.relayHolder() == a.node.NodeID && a.lockedLocked() == nil
		port, upnp := a.turnPort(), a.node.UPnP
		ip := ""
		var nets []ifInfo
		if me := decode[NodeRec](a.recGet("node", a.node.NodeID)); me != nil {
			nets = me.Nets
		}
		for _, n := range nets {
			if n.IP != "" && !strings.Contains(n.IP, ":") {
				ip = n.IP
				break
			}
		}
		a.mu.Unlock()
		turnSrv.Lock()
		running := turnSrv.srv != nil
		mapped := turnSrv.mapped
		turnSrv.Unlock()
		if holder && !running && ip != "" {
			if err := a.startTURN(port, ip); err != nil {
				logf("remote screen: TURN on UDP %d: %v", port, err)
			} else if upnp && !mapped {
				ok := upnpMap(port, "UDP", "Action Tunnel remote screen") == nil
				turnSrv.Lock()
				turnSrv.mapped = ok
				turnSrv.Unlock()
			}
		} else if !holder && running {
			turnDown()
		}
		time.Sleep(time.Minute)
	}
}

func (a *App) startTURN(port int, relayIP string) error {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return err
	}
	srv, err := turn.NewServer(turn.ServerConfig{
		Realm: turnRealm,
		AuthHandler: func(user, realm string, src net.Addr) ([]byte, bool) {
			if a.locked() {
				return nil, false
			}
			exp, _, _ := strings.Cut(user, ":")
			t, err := strconv.ParseInt(exp, 10, 64)
			if err != nil || time.Now().Unix() > t || t-time.Now().Unix() > 13*3600 {
				return nil, false
			}
			return turn.GenerateAuthKey(user, realm, turnPassword(a.rtcTurnSecret(), user)), true
		},
		PacketConnConfigs: []turn.PacketConnConfig{{
			PacketConn: conn,
			RelayAddressGenerator: &turn.RelayAddressGeneratorPortRange{
				RelayAddress: net.ParseIP(relayIP), Address: "0.0.0.0", MinPort: 49200, MaxPort: 49400,
			},
			PermissionHandler: func(_ net.Addr, peerIP net.IP) bool {
				return !a.locked() && turnPeerAllowed(peerIP)
			},
		}},
	})
	if err != nil {
		conn.Close()
		return err
	}
	turnSrv.Lock()
	turnSrv.srv = srv
	turnSrv.Unlock()
	logf("remote screen: TURN relay on UDP %d (relaying from %s)", port, relayIP)
	return nil
}

// opusDuration reads how much sound an Opus packet holds from its first bytes (RFC 6716, 3.1).
func opusDuration(p []byte) time.Duration {
	if len(p) == 0 {
		return 0
	}
	config := p[0] >> 3
	var one time.Duration
	switch {
	case config >= 16: // CELT: 2.5, 5, 10, 20 ms
		one = (2500 * time.Microsecond) << (config & 3)
	case config >= 12: // hybrid: 10, 20 ms
		one = (10 * time.Millisecond) << (config & 1)
	default: // SILK: 10, 20, 40, 60 ms
		one = [4]time.Duration{10, 20, 40, 60}[config&3] * time.Millisecond
	}
	switch p[0] & 3 {
	case 0:
		return one
	case 1, 2:
		return 2 * one
	}
	if len(p) < 2 {
		return one
	}
	return time.Duration(p[1]&63) * one
}
