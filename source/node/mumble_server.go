package main

// ---------- The cluster's own Mumble server (0.7.2) ----------
//
// The Cluster Master hosts a small Mumble server on TCP port 64738 (TLS with the device's own
// certificate), always on while it holds the role, the same way it hosts the IRC chat. The
// apps join it with nothing to set up: the device the app is connected to signs a short-lived
// ticket with the cluster key, so nobody types a server address or password. Ordinary Mumble
// programs connect too, with the Action Tunnel account as the password ("name:password", or
// "name:password:123456" with two-factor sign-in).
//
// What it does: channels (Root plus any made by people, removed when empty), voice relayed
// to everyone in the same channel (Opus, in the TCP connection: Mumble's "UDP tunnel", which
// every client falls back to without UDP), text messages, mute and deafen, and moving between
// channels. It reports itself as version 1.4, so clients use the long-standing voice format.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const mumblePort = 64738

var celtAlpha = func() uint64 { v := int64(-2147483637); return uint64(v) }()

const (
	mCryptSetup      = 15
	mPermissionQuery = 20
	mServerConfig    = 24
)

// 0.9.5: Action Tunnel's own additions. Ordinary Mumble programs never see the messages (they
// go only to sessions that asked for them) and skip the extra UserState fields, as protobuf
// readers skip fields they do not know.
const (
	mVideo     = 200 // a screen-share frame: [flags][data] in, [session 4][flags][data] out (flags 1: keyframe)
	mVideoWant = 201 // [1 byte]: this session shows screen shares (1) or not (0)
	mVideoKey  = 202 // [session 4]: ask that sharer for a keyframe; to the sharer: empty
	// 1.0: the sound of a shared screen (20 ms Opus, stereo): [data] in, [session 4][data] out.
	// The sharer's browser or phone leaves the voice chat's own sound out of it (no echo).
	mShareAudio  = 203
	mVideoStats  = 208 // a sharer's figures: [json] in, [session 4][json] out to its viewers
	mVideoCodec  = 209 // to a sharer: [1] everyone watching plays H.265, [1] nobody is watching, [1] only some play it
	mVideoDirect = 211 // [sharer session 4][1 byte]: the viewer has that picture directly (1) or wants it here again (0)
	mVideoSig    = 210 // direct WebRTC signaling between viewer and sharer: [target 4][json] in, [from 4][json] out
	mVoiceSig    = 212 // voice over WebRTC with this server (voice_sfu.go): json both ways
	mShareSig    = 213 // a screen share sent as a WebRTC track (voice_share_rtc.go): json both ways
	// chat messages carry an id (field usTextID) so an administrator can delete one.
	// mTextIDs: from a client, empty: "I know ids"; to a sender: {1: id, 2: ref} for their own line.
	// mTextDelete: {1: id}, from an administrator and on to everyone who knows ids.
	mTextIDs    = 204
	mTextDelete = 205
)

// UserState fields of our own: push to talk (bool), latency in ms, the codec of the screen
// being shared ("" none), and who made the guest link someone came in by
const (
	usPTT     = 101
	usLatency = 102
	usShare   = 103
	usGuestBy = 104
	usTextID  = 101 // TextMessage: the line's id
	usTextRef = 102 // TextMessage from a client: its own number for the line, sent back with the id
	usCam     = 105 // after 1.0.5: what is shared is a webcam, not the screen
	// how someone's voice travels, "udp" or "tcp". From a client: what it sees itself. From the
	// server: sent to that person and to signed-in people only, never from a guest to another.
	usVia = 106
)

// what everyone may do: traverse, enter, speak, whisper, text, make temporary channels
const mumblePerms = 0x2 | 0x4 | 0x8 | 0x100 | 0x200 | 0x400

// 0.8.7: what the master and accounts that manage users may do as well: write (remove a
// channel), mute and deafen others, move others, kick
const mumbleModPerms = mumblePerms | 0x1 | 0x10 | 0x20 | 0x10000

type mumbleChan struct {
	id, parent uint32
	name       string
	temp       bool
	pos        int32
}

type mumbleSess struct {
	id         uint32
	name, user string
	ch         uint32
	selfMute   bool
	selfDeaf   bool
	mute, deaf bool            // set by a moderator (0.8.7)
	mod        bool            // the master or an account that manages users (0.8.7)
	guest      string          // the guest link they came in by (0.8.7), else ""
	devId      string          // browser/device fingerprint for single-connection dedup
	c2         uint32          // a guest link's room: where they start
	c2name     string          // 0.9.5: and its name (a temporary channel made again when it went)
	guestBy    string          // 0.9.5: who made that link (may remove the guests it let in)
	ptt        bool            // 0.9.5: talks by push to talk
	lat        uint32          // 0.9.5: latency they last reported (ms)
	share      string          // 0.9.5: the codec of the screen they share, "" when not sharing
	cam        bool            // the picture shared is a webcam, not the screen
	video      bool            // 0.9.5: shows screen shares
	hevc       bool            // this session plays H.265 screen shares
	toldHevc   bool            // as a sharer: told that everyone watching does
	toldMixed  bool            // as a sharer: told that only some of them do
	toldIdle   bool            // as a sharer: told that nobody watches
	textIDs    bool            // knows chat message ids (can be told one was deleted)
	vwait      map[uint32]bool // sharers whose frames are skipped until their next keyframe
	direct     map[uint32]bool // sharers whose picture this session gets over WebRTC, not from here
	sfu        *sfuPeer        // voice over WebRTC (voice_sfu.go)
	sfuAsked   time.Time
	viaSaid    string // how their client says its voice travels (usVia), "" when it does not
	via        string // what was last told of it
	// a screen share that comes over WebRTC (voice_sfu_video.go)
	sfuVideo, sfuH265 bool
	sfuViewers        map[uint32]*sfuViewer // who gets it as a track, by session
	sfuOffered        map[uint32]time.Time  // as a viewer: when each sharer was last asked
	sfuKeyAt          time.Time
	pub               *sharePub // its screen share as a WebRTC track (voice_share_rtc.go)
	pubAsked          time.Time
	vkeyAt            map[uint32]time.Time // when a keyframe was last asked of a sharer for this viewer
	vout              chan []byte          // screen-share frames: dropped, never queued, when full
	aout              chan []byte          // screen-share sound (50 Hz): kept separate so it never evicts video
	c                 net.Conn
	out               chan []byte
	once              sync.Once
	closed            chan struct{}
}

type mumbleServer struct {
	a     *App
	mu    sync.Mutex
	next  uint32
	nextC uint32
	texts uint64 // the last chat message id given out
	sess  map[uint32]*mumbleSess
	chans map[uint32]*mumbleChan
}

// mumbleRooms (0.8.7): channels that are always there, so groups can keep apart
var mumbleRooms = []string{"Room 1", "Room 2", "Room 3"}

func newMumbleServer(a *App) *mumbleServer {
	ms := &mumbleServer{a: a, next: 1, nextC: 1, texts: uint64(time.Now().UnixMilli()), sess: map[uint32]*mumbleSess{},
		chans: map[uint32]*mumbleChan{0: {id: 0, name: "Lobby"}}}
	for i, n := range mumbleRooms {
		ms.chans[ms.nextC] = &mumbleChan{id: ms.nextC, parent: 0, name: n}
		ms.chans[ms.nextC].pos = int32(i + 1)
		ms.nextC++
	}
	return ms
}

func mframe(t uint16, payload []byte) []byte {
	h := make([]byte, 6, 6+len(payload))
	binary.BigEndian.PutUint16(h, t)
	binary.BigEndian.PutUint32(h[2:], uint32(len(payload)))
	return append(h, payload...)
}

// queue: never blocks the server; a session that cannot keep up is dropped
func (s *mumbleSess) queue(t uint16, p []byte) {
	select {
	case <-s.closed:
	case s.out <- mframe(t, p):
	default:
		s.close()
	}
}

func (s *mumbleSess) close() {
	s.once.Do(func() { close(s.closed); s.c.Close() })
}

func (s *mumbleSess) writer() {
	for {
		var b []byte
		// voice and state first, then screen sound, then screen-share video
		select {
		case <-s.closed:
			return
		case b = <-s.out:
		default:
			select {
			case <-s.closed:
				return
			case b = <-s.out:
			case b = <-s.aout:
			default:
				select {
				case <-s.closed:
					return
				case b = <-s.out:
				case b = <-s.aout:
				case b = <-s.vout:
				}
			}
		}
		s.c.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if _, err := s.c.Write(b); err != nil {
			s.close()
			return
		}
	}
}

// vqueue (0.9.5): a screen-share frame for this viewer; never blocks and never drops the
// session. A frame that does not fit is skipped, and so are that sharer's next frames until
// a keyframe (which is asked for), so the picture never decodes from a gap.
func (ms *mumbleServer) vqueueLocked(o, from *mumbleSess, key bool, b []byte) {
	if o.vwait == nil {
		o.vwait, o.vkeyAt = map[uint32]bool{}, map[uint32]time.Time{}
	}
	// frame flags: 2 = H.265, 4 = one of two streams of the same picture (a sharer that lets
	// each viewer have the best codec): each viewer gets the one for them, and only that one
	if len(b) > 4 && b[4]&4 != 0 && (b[4]&2 != 0) != o.hevc {
		return
	}
	if o.direct[from.id] { // the sound still comes from here (shareAudioIn)
		return
	}
	if o.vwait[from.id] && !key {
		ms.askKeyLocked(o, from) // once a second at most: an ask that was too soon is made again
		return
	}
	if len(b) > 4 && b[4]&2 != 0 && !o.hevc { // H.265 still on its way to someone who cannot play it
		o.vwait[from.id] = true
		return
	}
	select {
	case o.vout <- mframe(mVideo, b):
		delete(o.vwait, from.id)
	default:
		o.vwait[from.id] = true
		ms.askKeyLocked(o, from)
	}
}

// videoCodecLocked tells each sharer whether anyone watches (with nobody, it stops coding),
// whether only some viewers play H.265 (it may then send both, see vqueueLocked) and
// whether H.265 will do: only while at least one person watches and every one of them plays it. One stream goes to everyone, so one H.264-only viewer
// makes it H.264 again; the sharer changes over in the stream, nobody reconnects.
func (ms *mumbleServer) videoCodecLocked() {
	for _, s := range ms.sess {
		if s.share == "" {
			s.toldHevc, s.toldMixed, s.toldIdle = false, false, false
			continue
		}
		n, all, any := 0, true, false
		for _, o := range ms.sess {
			if o != s && o.ch == s.ch && o.video {
				n++
				all = all && o.hevc
				any = any || o.hevc
			}
		}
		want, mixed, idle := n > 0 && all, any && !all, n == 0
		if want != s.toldHevc || mixed != s.toldMixed || idle != s.toldIdle {
			s.toldHevc, s.toldMixed, s.toldIdle = want, mixed, idle
			flag := map[bool]byte{true: 1}
			s.queue(mVideoCodec, []byte{flag[want], flag[idle], flag[mixed]})
		}
	}
}

// askKeyLocked asks a sharer for a keyframe on a viewer's behalf (once a second at most).
func (ms *mumbleServer) askKeyLocked(viewer, sharer *mumbleSess) {
	if viewer.vkeyAt == nil {
		viewer.vwait, viewer.vkeyAt = map[uint32]bool{}, map[uint32]time.Time{}
	}
	if time.Since(viewer.vkeyAt[sharer.id]) < time.Second {
		return
	}
	viewer.vkeyAt[sharer.id] = time.Now()
	askSharerLocked(sharer)
}

func (ms *mumbleServer) userState(s *mumbleSess) []byte {
	b := pbuf{}.uint(1, uint64(s.id)).str(3, s.name).uint(5, uint64(s.ch)).boolean(6, s.mute).boolean(7, s.deaf).boolean(9, s.selfMute).boolean(10, s.selfDeaf)
	b = b.boolean(usPTT, s.ptt).uint(usLatency, uint64(s.lat)).str(usShare, s.share).boolean(usCam, s.cam && s.share != "")
	if s.guest != "" {
		b = b.str(usGuestBy, s.guestBy)
	}
	return b
}

// viaOf: how a session's voice travels. An open WebRTC connection with this server settles
// it; otherwise it is what their client says, and "" while neither is known.
func viaOf(s *mumbleSess) string {
	if s.sfu != nil && s.sfu.open.Load() {
		return "udp"
	}
	return s.viaSaid
}

// viaState: a UserState carrying only how s's voice travels, for those who may know it.
func viaState(s *mumbleSess) []byte {
	return pbuf{}.uint(1, uint64(s.id)).str(usVia, s.via)
}

func viaVisible(to, of *mumbleSess) bool { return to == of || to.guest == "" }

// viaChangedLocked tells of a change in how s's voice travels.
func (ms *mumbleServer) viaChangedLocked(s *mumbleSess) {
	v := viaOf(s)
	if ms.sess[s.id] != s || v == s.via {
		return
	}
	s.via = v
	for _, o := range ms.sess {
		if viaVisible(o, s) {
			o.queue(mUserState, viaState(s))
		}
	}
}

func (s *mumbleSess) perms() uint64 {
	if s.mod {
		return mumbleModPerms
	}
	if s.guest != "" { // guests talk, listen, write and move between channels; they make none
		return mumblePerms &^ 0x400
	}
	return mumblePerms
}

func (ms *mumbleServer) chanState(c *mumbleChan) []byte {
	b := pbuf{}.uint(1, uint64(c.id))
	if c.id != 0 {
		b = b.uint(2, uint64(c.parent))
	}
	b = b.str(3, c.name)
	if c.pos != 0 {
		b = b.uint(9, uint64(c.pos))
	}
	if c.temp {
		b = b.boolean(8, true)
	}
	return b
}

func (ms *mumbleServer) broadcastLocked(t uint16, p []byte, skip uint32) {
	if t == mUserState || t == mUserRemove {
		defer ms.sfuAssignLocked() // who is in which channel may have changed
		defer ms.sfuVideoPruneLocked()
	}
	for id, s := range ms.sess {
		if id != skip {
			s.queue(t, p)
		}
	}
}

// mumbleTicket: what a cluster device sends as the password for one of its signed-in people.
func mumbleTicket(key []byte, user, dev string) string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "mumble|%s|%s|%s", user, dev, ts)
	return "at1:" + user + ":" + dev + ":" + ts + ":" + hex.EncodeToString(m.Sum(nil))
}

// mumlaTicket (0.7.4): 0.7.6 makes it "at3" + hex(user|dev|exp) + "x" + hmac: only letters
// and digits. Mumla takes the password from the link's "user:password" part and cut the old
// ticket at its first colon, so the server saw "at2" and refused it as a wrong password.
func mumlaTicket(key []byte, user, dev string, exp int64) string {
	es := strconv.FormatInt(exp, 10)
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "mumla|%s|%s|%s", user, dev, es)
	return "at3" + hex.EncodeToString([]byte(user+"|"+dev+"|"+es)) + "x" + hex.EncodeToString(m.Sum(nil))
}

// mumlaTicketV2 (0.7.4): a ticket for the Mumla app on a phone. It lasts 12 hours, so Mumla can
// reconnect after a drop, and is bound to the phone's device record: revoking the phone ends it.
func mumlaTicketV2(key []byte, user, dev string, exp int64) string {
	es := strconv.FormatInt(exp, 10)
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "mumla|%s|%s|%s", user, dev, es)
	return "at2:" + user + ":" + dev + ":" + es + ":" + hex.EncodeToString(m.Sum(nil))
}

// mumbleDisplay builds a display name from the authenticated account name and an optional
// sanitized @device suffix so clients cannot impersonate other accounts.
func mumbleDisplay(account, dev string) string {
	dev = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' || r == ' ' || r == '(' || r == ')' {
			return r
		}
		return -1
	}, strings.TrimSpace(dev))
	if len([]rune(dev)) > 32 {
		dev = string([]rune(dev)[:32])
	}
	if dev == "" {
		return account
	}
	return account + "@" + dev
}

// authenticate checks a ticket from a cluster device, or an account password.
func (ms *mumbleServer) authenticate(name, pass, ip string) (user, display string, err error) {
	a := ms.a
	if a.locked() {
		return "", "", errors.New(lockMsg)
	}
	if strings.HasPrefix(pass, "atga:") {
		// Unlimited voice guest account (safe list, scoped strictly to Voice)
		acc, ok := a.voiceAccountTicketOK(pass)
		if !ok {
			return "", "", errors.New("your voice session expired: sign in again")
		}
		return "gacc:" + acc.ID, acc.Username + " (guest)", nil
	}
	if strings.HasPrefix(pass, "atg:") {
		// 0.8.7: a guest who came by a guest link (checked again here: links can be ended)
		id, ok := a.guestTicketOK(pass)
		if !ok {
			return "", "", errors.New("this guest link has ended")
		}
		disp := guestName(strings.TrimSuffix(name, " (guest)"))
		return "guest:" + id, disp, nil
	}
	if strings.HasPrefix(pass, "atw:") {
		// 0.9.5: a Watch Together guest, for their room's voice channel
		sid, _, err := a.watchVoiceTicketOK(pass)
		if err != nil {
			return "", "", err
		}
		return "wguest:" + sid, guestName(strings.TrimSuffix(name, " (guest)")), nil
	}
	if strings.HasPrefix(pass, "at3") {
		// at3<hex user|dev|exp>x<hex mac>: rewritten into the at2 form and checked below
		body, mac, ok := strings.Cut(strings.TrimPrefix(pass, "at3"), "x")
		raw, err := hex.DecodeString(body)
		if !ok || err != nil || strings.Count(string(raw), "|") != 2 {
			return "", "", errors.New("bad ticket")
		}
		pass = "at2:" + strings.ReplaceAll(string(raw), "|", ":") + ":" + mac
	}
	if strings.HasPrefix(pass, "at2:") {
		p := strings.Split(pass, ":")
		if len(p) != 5 {
			return "", "", errors.New("bad ticket")
		}
		exp, _ := strconv.ParseInt(p[3], 10, 64)
		if time.Now().Unix() > exp || exp-time.Now().Unix() > 13*3600 {
			return "", "", errors.New("the link expired: open voice from the Action Tunnel app again")
		}
		a.mu.Lock()
		key := a.node.SiteKey
		u := a.userRec(strings.ToLower(p[1]))
		d := decode[DeviceRec](a.recGet("device", p[2]))
		a.mu.Unlock()
		m := hmac.New(sha256.New, key)
		fmt.Fprintf(m, "mumla|%s|%s|%s", p[1], p[2], p[3])
		if !hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(p[4])) || u == nil || !u.can("voice.use", "*") || a.devRevokedLocking(p[2], d) || !strings.EqualFold(d.Owner, u.Name) {
			return "", "", errors.New("not signed in")
		}
		_, dev, _ := strings.Cut(name, "@")
		if strings.TrimSpace(dev) == "" && d != nil {
			dev = strings.SplitN(d.Name, " (", 2)[0]
		}
		return u.Name, mumbleDisplay(u.Name, dev), nil
	}
	if strings.HasPrefix(pass, "at1:") {
		p := strings.Split(pass, ":")
		if len(p) != 5 {
			return "", "", errors.New("bad ticket")
		}
		ts, _ := strconv.ParseInt(p[3], 10, 64)
		if d := time.Since(time.Unix(ts, 0)); d > 5*time.Minute || d < -5*time.Minute {
			return "", "", errors.New("the ticket expired: check the clocks of your devices")
		}
		a.mu.Lock()
		key := a.node.SiteKey
		u := a.userRec(strings.ToLower(p[1]))
		a.mu.Unlock()
		m := hmac.New(sha256.New, key)
		fmt.Fprintf(m, "mumble|%s|%s|%s", p[1], p[2], p[3])
		want := hex.EncodeToString(m.Sum(nil))
		if !hmac.Equal([]byte(want), []byte(p[4])) || u == nil || !u.can("voice.use", "*") {
			return "", "", errors.New("not signed in")
		}
		dev := p[2]
		if dev == "" {
			_, dev, _ = strings.Cut(name, "@")
		}
		return u.Name, mumbleDisplay(u.Name, dev), nil
	}
	ts, allowed := ircFailTake(ip)
	// the account is the user name ("six" or "six@laptop") with the password "password[:code]";
	// or the password holds both, "six:password[:code]", as for the IRC chat
	acct, _, _ := strings.Cut(name, "@")
	pw, code, _ := strings.Cut(pass, ":")
	a.mu.Lock()
	known := a.userRec(strings.ToLower(acct)) != nil
	a.mu.Unlock()
	if x, rest, ok := strings.Cut(pass, ":"); ok && (!known || a.userRecName(x)) {
		acct = x
		pw, code, _ = strings.Cut(rest, ":")
	}
	a.mu.Lock()
	u := a.userRec(strings.ToLower(acct))
	a.mu.Unlock()
	if !allowed || u == nil || !u.can("voice.use", "*") || !u.checkPw(pw) || (u.TOTP != "" && !totpOK(u.TOTP, code)) {
		time.Sleep(time.Second)
		return "", "", errors.New("wrong password. Use your Action Tunnel account: name:password (name:password:code with two-factor sign-in)")
	}
	ircFailClear(ip, ts)
	_, dev, _ := strings.Cut(name, "@")
	if strings.TrimSpace(dev) == "" {
		dev = "mumble"
	}
	return u.Name, mumbleDisplay(u.Name, dev), nil
}

const (
	mumblePreAuthMaxFrame  = 64 << 10
	mumblePreAuthMaxFrames = 50
	mumblePreAuthTimeout   = 30 * time.Second
	mumblePostAuthMaxFrame = 2 << 20
)

func (ms *mumbleServer) serve(c net.Conn) {
	defer c.Close()
	ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	read := func(maxFrame uint32, refresh bool) (uint16, []byte, error) {
		h := make([]byte, 6)
		if refresh {
			c.SetReadDeadline(time.Now().Add(90 * time.Second))
		}
		if _, err := io.ReadFull(c, h); err != nil {
			return 0, nil, err
		}
		n := binary.BigEndian.Uint32(h[2:])
		if n > maxFrame {
			return 0, nil, errors.New("too large")
		}
		b := make([]byte, n)
		_, err := io.ReadFull(c, b)
		return binary.BigEndian.Uint16(h), b, err
	}
	// the client's Version, then Authenticate (bounded size, frame count and total time)
	c.SetReadDeadline(time.Now().Add(mumblePreAuthTimeout))
	var name, pass, devId string
	for frames := 0; name == "" && pass == ""; frames++ {
		if frames >= mumblePreAuthMaxFrames {
			return
		}
		t, b, err := read(mumblePreAuthMaxFrame, false)
		if err != nil {
			return
		}
		if t == mAuthenticate {
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					name = string(f.b)
				case 2:
					pass = string(f.b)
				case 6:
					devId = cleanDevID(string(f.b))
				}
			}
			if name == "" && pass == "" {
				name = "?"
			}
		}
	}
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	c.Write(mframe(mVersion, pbuf{}.uint(1, 1<<16|4<<8).str(2, "Action Tunnel "+version).str(3, "Action Tunnel").str(4, version)))
	user, disp, err := ms.authenticate(name, pass, ip)
	if err != nil {
		c.Write(mframe(mReject, pbuf{}.uint(1, 4).str(2, err.Error()))) // 4: wrong password
		return
	}
	// 0.8.2: Mumla opened from a media room on the phone goes straight into the room's voice channel
	roomVoice := ""
	if dev := mumlaDev(pass); dev != "" {
		roomVoice = ms.a.watchVoiceFor(user, dev)
	}
	s := &mumbleSess{name: disp, user: user, devId: devId, c: c, out: make(chan []byte, 512), aout: make(chan []byte, 48), vout: make(chan []byte, 96), closed: make(chan struct{})}
	if aid, ok := strings.CutPrefix(user, "gacc:"); ok {
		s.guest = "ga:" + aid
		if acc := ms.a.voiceAccountByID(aid); acc != nil {
			s.c2, s.c2name, s.guestBy = acc.Room, acc.RoomName, acc.By
		}
	} else if sid, ok := strings.CutPrefix(user, "wguest:"); ok {
		// 0.9.5: a Watch Together guest starts (and stays) in their room's voice channel
		s.guest = "w:" + sid
		if _, ch, err := ms.a.watchVoiceTicketOK(pass); err == nil {
			roomVoice = ch
		}
	} else if id, ok := strings.CutPrefix(user, "guest:"); ok {
		s.guest = id
		if g := ms.a.guestLink(id); g != nil {
			s.c2, s.c2name, s.guestBy = g.Room, g.RoomName, g.By
		}
	} else {
		ms.a.mu.Lock()
		if u := ms.a.userRec(strings.ToLower(user)); u != nil {
			s.mod = u.Master || u.can("users.manage", "*")
		}
		ms.a.mu.Unlock()
	}
	ms.mu.Lock()
	// the same user and name (or same device on the same guest link/account): the old connection gives way
	for _, o := range ms.sess {
		sameUser := strings.EqualFold(o.user, user)
		sameName := strings.EqualFold(o.name, disp)
		sameDev := devId != "" && o.devId == devId && o.guest != "" && o.guest == s.guest
		if !(sameUser && sameName) && !sameDev {
			continue
		}
		if devId == "" || o.devId == "" || o.devId == devId {
			o.close()
			continue
		}
		// another app or browser, which may well be connected still: it is told why, as one
		// removed is, so it stays out instead of reconnecting and taking this one's place
		// (the applet and a browser did that to each other without end)
		o.queue(mUserRemove, pbuf{}.uint(1, uint64(o.id)).str(3, "you joined from another app or browser"))
		go func(o *mumbleSess) { time.Sleep(300 * time.Millisecond); o.close() }(o)
	}
	s.id = ms.next
	ms.next++
	ms.sess[s.id] = s
	go s.writer()
	if roomVoice != "" {
		s.ch = ms.tempChanLocked(roomVoice)
	} else if s.c2 != 0 && ms.chans[s.c2] != nil {
		s.ch = s.c2
	} else if s.c2 != 0 && s.c2name != "" {
		// 0.9.5: the link was made for a channel that went when it emptied: made again
		s.ch = ms.tempChanLocked(s.c2name)
	}
	// alpha -2147483637 (CELT 0.7, unused), beta 0, prefer alpha, Opus
	s.queue(mCodecVersion, pbuf{}.uint(1, celtAlpha).uint(2, 0).boolean(3, true).boolean(4, true))
	ids := []uint32{}
	for id := range ms.chans {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		s.queue(mChannelState, ms.chanState(ms.chans[id]))
	}
	for _, o := range ms.sess {
		if o != s {
			s.queue(mUserState, ms.userState(o))
			if o.via != "" && viaVisible(s, o) {
				s.queue(mUserState, viaState(o))
			}
		}
	}
	ms.broadcastLocked(mUserState, ms.userState(s), 0)
	s.queue(mServerSync, pbuf{}.uint(1, uint64(s.id)).uint(2, 558000).str(3, "Welcome to the voice chat, hosted by "+ms.a.node.Name+".").uint(4, s.perms()))
	// 0.7.7: image_message_length (5) too, so Mumla and Mumble may send pictures; before, it was
	// unset and every message over 5000 bytes (any picture) was dropped here
	s.queue(mServerConfig, pbuf{}.uint(1, 558000).boolean(3, true).uint(4, mumbleTextMax).uint(5, mumbleImageMax).uint(6, 100))
	ms.mu.Unlock()
	logf("mumble: %s joined from %s", disp, ip)
	defer func() {
		s.close()
		ms.mu.Lock()
		s.sfu.close() // also when they were removed
		s.sfu = nil
		s.pub.close()
		s.pub = nil
		for _, w := range s.sfuViewers {
			w.close()
		}
		s.sfuViewers = nil
		if ms.sess[s.id] == s {
			delete(ms.sess, s.id)
			ms.broadcastLocked(mUserRemove, pbuf{}.uint(1, uint64(s.id)), 0)
			ms.dropEmptyLocked()
		}
		ms.mu.Unlock()
	}()
	for {
		t, b, err := read(mumblePostAuthMaxFrame, true)
		if err != nil {
			return
		}
		switch t {
		case mPing:
			ts := uint64(0)
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					ts = f.v
				case 10: // tcp_ping_avg (ms, a float): 0.9.5 shows everyone's latency
					if f.wt == 5 {
						ms.setLatency(s, math.Float32frombits(uint32(f.v)))
					}
				}
			}
			s.queue(mPing, pbuf{}.uint(1, ts))
		case mVideo:
			if ms.pubLive(s) { // the track carries it now: a last frame the old way is stale
				continue
			}
			ms.sfuTCPFrame(s)
			ms.videoIn(s, b)
		case mShareAudio:
			ms.shareAudioIn(s, b)
		case mVideoStats:
			ms.videoStatsIn(s, b)
		case mVideoWant:
			ms.mu.Lock()
			if ms.isWatchSessLocked(s) {
				s.video = false
				ms.mu.Unlock()
				continue
			}
			s.video = len(b) > 0 && b[0] == 1
			s.direct = nil
			s.hevc = len(b) > 1 && b[1] == 1
			if s.video { // what is shared in their channel starts with a keyframe
				for _, o := range ms.sess {
					if o != s && o.ch == s.ch && o.share != "" {
						s.vwait = nil
						ms.askKeyLocked(s, o)
					}
				}
			}
			ms.videoCodecLocked()
			ms.mu.Unlock()
		case mVideoKey:
			if len(b) >= 4 {
				ms.mu.Lock()
				if !ms.isWatchSessLocked(s) {
					if o := ms.sess[binary.BigEndian.Uint32(b)]; o != nil && o.share != "" && o.ch == s.ch {
						ms.askKeyLocked(s, o)
					}
				}
				ms.mu.Unlock()
			}
		case mVideoDirect:
			if len(b) >= 5 {
				ms.videoDirect(s, binary.BigEndian.Uint32(b), b[4] == 1)
			}
		case mVideoSig:
			if len(b) >= 4 && len(b) <= 65536 {
				target := binary.BigEndian.Uint32(b[:4])
				ms.mu.Lock()
				o := ms.sess[target]
				// an offer asks the other side to send their screen: only while they share one
				var sig struct {
					T   string `json:"t"`
					SDP string `json:"sdp"`
				}
				json.Unmarshal(b[4:], &sig)
				if o != nil && o != s && o.ch == s.ch && !ms.isWatchSessLocked(s) && (sig.T != "offer" || o.share != "" && !o.cam) && !ms.sfuVideoSigLocked(s, o, sig.T, sig.SDP) {
					out := make([]byte, len(b))
					binary.BigEndian.PutUint32(out[:4], s.id)
					copy(out[4:], b[4:])
					o.queue(mVideoSig, out)
				}
				ms.mu.Unlock()
			}
		case mShareSig:
			ms.sharePubSig(s, b)
		case mVoiceSig:
			if len(b) <= 65536 {
				ms.sfuSig(s, b)
			}
		case mUDPTunnel:
			ms.voice(s, b)
		case mUserState:
			ms.userChange(s, b)
		case mTextMessage:
			ms.text(s, b)
		case mTextIDs:
			ms.mu.Lock()
			s.textIDs = true
			ms.mu.Unlock()
		case mTextDelete:
			ms.deleteText(s, b)
		case mChannelState:
			ms.makeChannel(s, b)
		case mChannelRemove:
			ms.removeChannel(s, b)
		case mUserRemove:
			ms.kick(s, b)
		case mPermissionQuery:
			ch := uint64(0)
			for _, f := range pbRead(b) {
				if f.n == 1 {
					ch = f.v
				}
			}
			s.queue(mPermissionQuery, pbuf{}.uint(1, ch).uint(2, s.perms()))
		}
	}
}

// voice: [type/target][sequence][payload] in, [type/target][session][sequence][payload] out
func (ms *mumbleServer) voice(s *mumbleSess, b []byte) {
	if len(b) < 2 {
		return
	}
	kind, target := b[0]>>5, b[0]&0x1F
	if kind == 1 { // a ping inside the tunnel: echoed
		s.queue(mUDPTunnel, b)
		return
	}
	out := mvarintPut([]byte{kind << 5}, uint64(s.id))
	out = append(out, b[1:]...)
	if target == 31 { // the server loopback, for testing one's microphone
		s.queue(mUDPTunnel, out)
		return
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.selfMute || s.mute {
		return
	}
	for id, o := range ms.sess {
		if id != s.id && o.ch == s.ch && !o.selfDeaf && !o.deaf && !ms.sfuVoiceLocked(o, s.id, out) {
			o.queue(mUDPTunnel, out)
		}
	}
}

// setLatency (0.9.5): what a client reports; everyone hears of a change worth showing.
func (ms *mumbleServer) setLatency(s *mumbleSess, v float32) {
	if v < 0 || v > 60000 || v != v {
		return
	}
	n := uint32(v + 0.5)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	d := int64(n) - int64(s.lat)
	if d < 0 {
		d = -d
	}
	if s.lat != 0 && d < 5 && d*5 < int64(s.lat) {
		return
	}
	s.lat = n
	ms.broadcastLocked(mUserState, ms.userState(s), 0)
}

// isWatchSessLocked reports whether the session is a Watch Together guest or inside a Watch Together channel.
func (ms *mumbleServer) isWatchSessLocked(s *mumbleSess) bool {
	if s == nil {
		return false
	}
	if strings.HasPrefix(s.guest, "w:") {
		return true
	}
	if ch := ms.chans[s.ch]; ch != nil && strings.HasPrefix(ch.name, "Watch: ") {
		return true
	}
	return false
}

// videoIn (0.9.5): a frame of a shared screen, passed to those in the same channel who show
// screen shares.
func (ms *mumbleServer) videoIn(s *mumbleSess, b []byte) {
	if len(b) < 2 {
		return
	}
	key := b[0]&1 != 0
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out, s.id)
	copy(out[4:], b)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.share == "" || ms.isWatchSessLocked(s) {
		return
	}
	for id, o := range ms.sess {
		if id != s.id && o.ch == s.ch && o.video {
			ms.vqueueLocked(o, s, key, out)
		}
	}
	ms.sfuTracksLocked(s, b)
}

// videoDirect: a viewer says it has a sharer's picture over WebRTC, so the frames need not be
// sent to it too; or that the direct picture ended, and it starts again here at a keyframe.
func (ms *mumbleServer) videoDirect(s *mumbleSess, sharer uint32, on bool) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if on {
		if s.direct == nil {
			s.direct = map[uint32]bool{}
		}
		s.direct[sharer] = true
		return
	}
	if !s.direct[sharer] {
		return
	}
	delete(s.direct, sharer)
	if o := ms.sess[sharer]; o != nil && o.share != "" && o.ch == s.ch {
		if s.vwait == nil {
			s.vwait, s.vkeyAt = map[uint32]bool{}, map[uint32]time.Time{}
		}
		s.vwait[sharer] = true
		ms.askKeyLocked(s, o)
	}
}

// shareAudioIn (1.0): the sound of a shared screen, to those in the same channel who show
// screen shares. Dropped, never queued, when a viewer's line is full (like a frame).
func (ms *mumbleServer) shareAudioIn(s *mumbleSess, b []byte) {
	if len(b) < 1 || len(b) > 4000 {
		return
	}
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out, s.id)
	copy(out[4:], b)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.share == "" || ms.isWatchSessLocked(s) {
		return
	}
	for id, o := range ms.sess {
		if id != s.id && o.ch == s.ch && o.video {
			select {
			case o.aout <- mframe(mShareAudio, out):
			default:
			}
		}
	}
}

// videoStatsIn: what a sharer measured of its own screen share, to those who show it.
func (ms *mumbleServer) videoStatsIn(s *mumbleSess, b []byte) {
	if len(b) < 2 || len(b) > 600 {
		return
	}
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out, s.id)
	copy(out[4:], b)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.share == "" || ms.isWatchSessLocked(s) {
		return
	}
	for id, o := range ms.sess {
		if id != s.id && o.ch == s.ch && o.video {
			o.queue(mVideoStats, out)
		}
	}
}

func (ms *mumbleServer) userChange(s *mumbleSess, b []byte) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	defer ms.videoCodecLocked()
	target := s.id
	for _, f := range pbRead(b) {
		if f.n == 1 {
			target = uint32(f.v)
		}
	}
	if target != s.id {
		// 0.8.7: a moderator moves, mutes and deafens others
		o := ms.sess[target]
		if !s.mod || o == nil {
			s.queue(mPermDenied, pbuf{}.str(4, "Only the master or an administrator can change other people.").uint(5, 1))
			return
		}
		for _, f := range pbRead(b) {
			switch f.n {
			case 5:
				if ch := ms.chans[uint32(f.v)]; ch != nil {
					o.ch = uint32(f.v)
					if strings.HasPrefix(ch.name, "Watch: ") {
						o.share = ""
						o.video = false
					}
				}
			case 6:
				o.mute = f.v != 0
				if !o.mute {
					o.deaf = false
				}
			case 7:
				o.deaf = f.v != 0
				if o.deaf {
					o.mute = true
				}
			}
		}
		ms.broadcastLocked(mUserState, append(ms.userState(o), pbuf{}.uint(2, uint64(s.id))...), 0)
		ms.dropEmptyLocked()
		return
	}
	for _, f := range pbRead(b) {
		switch f.n {
		case 5:
			if strings.HasPrefix(s.guest, "w:") && uint32(f.v) != s.ch {
				// 0.9.5: a Watch Together guest was invited to the room, not to the cluster's voice
				s.queue(mPermDenied, pbuf{}.str(4, "Guests stay in their room's voice channel.").uint(5, 1))
				continue
			}
			if ch := ms.chans[uint32(f.v)]; ch != nil {
				s.ch = uint32(f.v)
				if strings.HasPrefix(ch.name, "Watch: ") {
					s.share = ""
					s.video = false
				}
			}
		case 6, 7: // a moderator may also lift (or set) their own server mute
			if s.mod {
				if f.n == 6 {
					s.mute = f.v != 0
				} else {
					s.deaf = f.v != 0
				}
			}
		case usPTT:
			s.ptt = f.v != 0
		case usCam:
			s.cam = f.v != 0
		case usVia:
			if v := string(f.b); v == "" || v == "udp" || v == "tcp" {
				s.viaSaid = v
				ms.viaChangedLocked(s)
			}
		case usShare:
			if len(f.b) <= 40 {
				if len(f.b) > 0 && ms.isWatchSessLocked(s) {
					s.share = ""
					s.video = false
				} else {
					s.share = string(f.b)
				}
			}
		case 9:
			s.selfMute = f.v != 0
			if !s.selfMute {
				s.selfDeaf = false
			}
		case 10:
			s.selfDeaf = f.v != 0
			if s.selfDeaf {
				s.selfMute = true
			}
		}
	}
	ms.broadcastLocked(mUserState, append(ms.userState(s), pbuf{}.uint(2, uint64(s.id))...), 0)
	ms.dropEmptyLocked()
}

func (ms *mumbleServer) text(s *mumbleSess, b []byte) {
	var to []uint32
	var chans []uint32
	msg := ""
	ref := uint64(0)
	for _, f := range pbRead(b) {
		switch f.n {
		case usTextRef:
			ref = f.v
		case 2:
			to = append(to, uint32(f.v))
		case 3, 4:
			chans = append(chans, uint32(f.v))
		case 5:
			msg = string(f.b)
		}
	}
	if msg == "" || len(msg) > mumbleImageMax || (len(msg) > mumbleTextMax && !strings.Contains(strings.ToLower(msg), "<img")) {
		return
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	out := pbuf{}.uint(1, uint64(s.id))
	for _, x := range to {
		out = out.uint(2, uint64(x))
	}
	for _, x := range chans {
		out = out.uint(3, uint64(x))
	}
	ms.texts++
	out = out.str(5, msg).uint(usTextID, ms.texts)
	if s.textIDs {
		s.queue(mTextIDs, pbuf{}.uint(1, ms.texts).uint(2, ref))
	}
	for id, o := range ms.sess {
		if id == s.id {
			continue
		}
		hit := false
		for _, x := range to {
			hit = hit || x == id
		}
		for _, x := range chans {
			hit = hit || x == o.ch
		}
		if hit {
			o.queue(mTextMessage, out)
		}
	}
}

// deleteText: an administrator takes a chat line away from everyone who got it. The server
// keeps no history, so it only has to tell the pages that show it.
func (ms *mumbleServer) deleteText(s *mumbleSess, b []byte) {
	id := uint64(0)
	for _, f := range pbRead(b) {
		if f.n == 1 {
			id = f.v
		}
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if !s.mod {
		s.queue(mPermDenied, pbuf{}.str(4, "only an administrator can delete messages"))
		return
	}
	if id == 0 || id > ms.texts {
		return
	}
	for _, o := range ms.sess {
		if o.textIDs {
			o.queue(mTextDelete, pbuf{}.uint(1, id))
		}
	}
}

// Text messages: plain ones up to 5000 bytes, ones with a picture (an <img> with a data: URL,
// as Mumla and Mumble send them) up to 1 MiB (0.7.7).
const (
	mumbleTextMax  = 5000
	mumbleImageMax = 1 << 20
)

// makeChannel: a new temporary channel under another one; its maker moves into it
func (ms *mumbleServer) makeChannel(s *mumbleSess, b []byte) {
	var parent uint32
	name, hasID := "", false
	for _, f := range pbRead(b) {
		switch f.n {
		case 1:
			hasID = true
		case 2:
			parent = uint32(f.v)
		case 3:
			name = strings.TrimSpace(string(f.b))
		}
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if s.guest != "" {
		s.queue(mPermDenied, pbuf{}.str(4, "Guests cannot make channels.").uint(5, 1))
		return
	}
	if hasID || name == "" || len(name) > 64 || ms.chans[parent] == nil || len(ms.chans) > 200 {
		s.queue(mPermDenied, pbuf{}.str(4, "Only new channels can be made here (a name of up to 64 characters).").uint(5, 1))
		return
	}
	for _, c := range ms.chans {
		if c.parent == parent && strings.EqualFold(c.name, name) && c.id != 0 {
			s.ch = c.id
			ms.broadcastLocked(mUserState, ms.userState(s), 0)
			return
		}
	}
	c := &mumbleChan{id: ms.nextC, parent: parent, name: name, temp: true}
	ms.nextC++
	ms.chans[c.id] = c
	ms.broadcastLocked(mChannelState, ms.chanState(c), 0)
	s.ch = c.id
	ms.broadcastLocked(mUserState, ms.userState(s), 0)
}

// kick (0.8.7): a moderator removes someone from voice, with a reason everyone sees.
func (ms *mumbleServer) kick(s *mumbleSess, b []byte) {
	var target uint32
	reason := ""
	for _, f := range pbRead(b) {
		switch f.n {
		case 1:
			target = uint32(f.v)
		case 3:
			reason = strings.TrimSpace(string(f.b))
		}
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	o := ms.sess[target]
	// 0.9.5: whoever made a guest link may also remove the guests it let in
	creator := o != nil && o.guest != "" && o.guestBy != "" && strings.EqualFold(o.guestBy, s.user)
	if (!s.mod && !creator) || o == nil || o == s {
		s.queue(mPermDenied, pbuf{}.str(4, "Only the master, an administrator or whoever made their guest link can remove people from voice.").uint(5, 1))
		return
	}
	if len(reason) > 200 {
		reason = reason[:200]
	}
	// to everyone, the person removed too (so their app says why), before the connection ends
	ms.broadcastLocked(mUserRemove, pbuf{}.uint(1, uint64(o.id)).uint(2, uint64(s.id)).str(3, reason), 0)
	delete(ms.sess, o.id)
	go func() { time.Sleep(300 * time.Millisecond); o.close() }()
	ms.dropEmptyLocked()
	logf("mumble: %s removed %s from voice", s.name, o.name)
}

// endGuests (0.8.7): a guest link was ended: whoever came in by it leaves.
func (ms *mumbleServer) endGuests(id string) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	for sid, o := range ms.sess {
		if o.guest == id {
			ms.broadcastLocked(mUserRemove, pbuf{}.uint(1, uint64(sid)).str(3, "the guest link ended"), 0)
			delete(ms.sess, sid)
			go func(o *mumbleSess) { time.Sleep(300 * time.Millisecond); o.close() }(o)
		}
	}
	ms.dropEmptyLocked()
}

// guestCount: how many are in by each guest link.
func (ms *mumbleServer) guestCount() map[string]int {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	out := map[string]int{}
	for _, o := range ms.sess {
		if o.guest != "" {
			out[o.guest]++
		}
	}
	return out
}

// removeChannel (0.8.7): a moderator removes a channel (not Root) and those under it; the
// people in them move to the channel above.
func (ms *mumbleServer) removeChannel(s *mumbleSess, b []byte) {
	var id uint32
	for _, f := range pbRead(b) {
		if f.n == 1 {
			id = uint32(f.v)
		}
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	c := ms.chans[id]
	if !s.mod || c == nil || id == 0 {
		s.queue(mPermDenied, pbuf{}.str(4, "Only the master or an administrator can remove channels.").uint(5, 1))
		return
	}
	if !c.temp {
		s.queue(mPermDenied, pbuf{}.str(4, c.name+" is one of the cluster's permanent rooms and stays.").uint(5, 1))
		return
	}
	var drop func(id uint32)
	drop = func(id uint32) {
		for _, k := range ms.chans {
			if k.parent == id && k.id != id && k.id != 0 {
				drop(k.id)
			}
		}
		for _, o := range ms.sess {
			if o.ch == id {
				o.ch = c.parent
				ms.broadcastLocked(mUserState, ms.userState(o), 0)
			}
		}
		delete(ms.chans, id)
		ms.broadcastLocked(mChannelRemove, pbuf{}.uint(1, uint64(id)), 0)
	}
	drop(id)
	ms.dropEmptyLocked()
}

// dropEmptyLocked removes temporary channels nobody is in (and that have no sub-channels).
func (ms *mumbleServer) dropEmptyLocked() {
	ms.videoCodecLocked() // someone left or was moved: who watches whom may have changed
	for {
		removed := false
		for id, c := range ms.chans {
			if !c.temp {
				continue
			}
			used := false
			for _, s := range ms.sess {
				used = used || s.ch == id
			}
			for _, k := range ms.chans {
				used = used || k.parent == id && k.id != id
			}
			if !used {
				delete(ms.chans, id)
				ms.broadcastLocked(mChannelRemove, pbuf{}.uint(1, uint64(id)), 0)
				removed = true
			}
		}
		if !removed {
			return
		}
	}
}

func (ms *mumbleServer) count() int {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return len(ms.sess)
}

// mumbleLoop runs the server on the Cluster Master only; it starts and stops as the role moves.
func (a *App) mumbleLoop() {
	var ln net.Listener
	mapped := false // 0.7.6: the router passes the voice port (UPnP), so Mumla works by the internet name
	// right after start every device briefly sees itself as the only one online: wait until
	// the others have been heard from, so only the real Cluster Master opens the port
	time.Sleep(45 * time.Second)
	for {
		a.mu.Lock()
		master := a.roleHolder("voice") == a.node.NodeID && a.inSite() && !a.settings().MumbleOff && a.lockedLocked() == nil
		cert := a.cert
		upnp := a.node.UPnP && a.settings().outPort("voice", mumblePort) == mumblePort
		a.mu.Unlock()
		if master && upnp && !mapped {
			mapped = upnpMap(mumblePort, "TCP", "Action Tunnel voice") == nil
		} else if !master && mapped {
			go upnpUnmap(mumblePort, "TCP")
			mapped = false
		}
		if master && ln == nil {
			l, err := tls.Listen("tcp", fmt.Sprintf(":%d", mumblePort), withClusterCert(cert)) // 0.9.3: the cluster's certificate for its names
			if err == nil {
				ln = l
				a.mumbleMu.Lock()
				if a.mumbleS == nil {
					a.mumbleS = newMumbleServer(a)
				}
				srv := a.mumbleS
				a.mumbleMu.Unlock()
				logf("mumble: voice server on port %d", mumblePort)
				go func(l net.Listener) {
					for {
						c, err := l.Accept()
						if err != nil {
							return
						}
						go func() { defer trackLive(c)(); srv.serve(c) }()
					}
				}(l)
			} else {
				logf("mumble: port %d is in use (%v); another Mumble server on this device?", mumblePort, err)
			}
		} else if !master && ln != nil {
			ln.Close()
			ln = nil
		}
		time.Sleep(20 * time.Second)
	}
}

// mumbleTarget: where this device reaches the cluster's Mumble server, and a ticket for the person.
func (a *App) mumbleTarget(c *Ctx, dev string) (addr, ticket, host string, err error) {
	a.mu.Lock()
	master := a.roleHolder("voice")
	key := a.node.SiteKey
	self := a.node.NodeID
	n := decode[NodeRec](a.recGet("node", master))
	off := a.settings().MumbleOff
	a.mu.Unlock()
	if off {
		return "", "", "", errors.New("the cluster's voice server is switched off (Settings › Chat on the Cluster Master)")
	}
	if n != nil {
		host = n.Name
	}
	ticket = mumbleTicket(key, c.Name, dev)
	if master == self {
		return net.JoinHostPort("127.0.0.1", strconv.Itoa(mumblePort)), ticket, host, nil
	}
	_, pa, perr := a.peerClient(master, 10*time.Second)
	if perr != nil {
		return "", "", host, fmt.Errorf("the Cluster Master (%s) is not reachable from here: %v", host, perr)
	}
	h, _, _ := net.SplitHostPort(pa)
	return net.JoinHostPort(h, strconv.Itoa(mumblePort)), ticket, host, nil
}

// mumblePins: the Cluster Master's certificate fingerprints (current and next), by its name
func (a *App) mumblePins(name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := decode[NodeRec](a.recGet("node", a.roleHolder("voice"))); n != nil {
		if n.NextFP != "" {
			return n.CertFP + "," + n.NextFP
		}
		return n.CertFP
	}
	return ""
}

// GET /api/mumble/mumla (0.7.4): what the Android app hands to Mumla: the voice server's
// addresses to try (home network first, then the VPN) and a 12-hour ticket for this phone.
func (a *App) hMumla(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.Dev == "" {
		fail(w, 400, "only the Action Tunnel app on a phone can open Mumla")
		return
	}
	a.mu.Lock()
	master := a.roleHolder("voice")
	off := a.settings().MumbleOff
	key := a.node.SiteKey
	n := decode[NodeRec](a.recGet("node", master))
	vpnHere := a.roleHolder("vpn") == master && !a.vpnOff()
	dn := ""
	if n != nil {
		dn = a.ddnsForLocked(n)
	}
	if dn == "" {
		dn = a.settings().DDNS
	}
	outside := a.settings().outPort("voice", mumblePort)
	a.mu.Unlock()
	if off || n == nil {
		fail(w, 409, "the cluster's voice server is switched off (Settings › Cluster › Connection)")
		return
	}
	// 0.7.6: each target carries its port; away from home the internet name is tried with
	// the router's outside port (Settings › Connection › Outside ports).
	hosts := []string{}
	targets := []map[string]any{}
	for _, x := range n.Nets {
		hosts = append(hosts, x.IP)
		targets = append(targets, map[string]any{"host": x.IP, "port": mumblePort, "kind": "lan"})
	}
	if vpnHere {
		hosts = append(hosts, vpnServer)
		targets = append(targets, map[string]any{"host": vpnServer, "port": mumblePort, "kind": "vpn"})
	}
	if dn != "" {
		targets = append(targets, map[string]any{"host": dn, "port": outside, "kind": "ddns"})
	}
	exp := time.Now().Add(12 * time.Hour).Unix()
	writeJSON(w, 200, map[string]any{"hosts": hosts, "targets": targets, "port": mumblePort, "user": c.Name, "ticket": mumlaTicket(key, c.Name, c.Dev, exp),
		"exp": exp, "server": n.Name, "vpn": vpnHere, "ddns": dn})
}

// GET /api/mumble/info: the cluster's voice server, for the apps and for Mumble programs.
func (a *App) hMumbleInfo(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	master := a.roleHolder("voice")
	off := a.settings().MumbleOff
	n := decode[NodeRec](a.recGet("node", master))
	addrs := []string{}
	if n != nil {
		for _, x := range n.Nets {
			addrs = append(addrs, net.JoinHostPort(x.IP, strconv.Itoa(mumblePort)))
		}
		if dn := a.ddnsForLocked(n); dn != "" {
			addrs = append(addrs, net.JoinHostPort(dn, strconv.Itoa(a.settings().outPort("voice", mumblePort))))
		}
	}
	self := master == a.node.NodeID
	a.mu.Unlock()
	out := map[string]any{"builtin": !off, "port": mumblePort, "master": master, "addresses": addrs,
		"howto": "In a Mumble program: the address above, port " + strconv.Itoa(mumblePort) + ", your Action Tunnel account name as the user name and its password (password:123456 with two-factor sign-in)."}
	if n != nil {
		out["masterName"] = n.Name
	}
	if self {
		a.mumbleMu.Lock()
		if a.mumbleS != nil {
			out["people"] = a.mumbleS.count()
		}
		a.mumbleMu.Unlock()
	}
	writeJSON(w, 200, out)
}

func (a *App) userRecName(n string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.userRec(strings.ToLower(n)) != nil
}

// mumlaDev (0.8.2): the phone a Mumla ticket (at3 or at2, already checked) was made for.
func mumlaDev(pass string) string {
	if strings.HasPrefix(pass, "at3") {
		body, _, _ := strings.Cut(strings.TrimPrefix(pass, "at3"), "x")
		raw, err := hex.DecodeString(body)
		if p := strings.Split(string(raw), "|"); err == nil && len(p) == 3 {
			return p[1]
		}
		return ""
	}
	if p := strings.Split(pass, ":"); strings.HasPrefix(pass, "at2:") && len(p) == 5 {
		return p[2]
	}
	return ""
}

// tempChanLocked (0.8.2): the temporary channel of that name under Root, made when missing.
func (ms *mumbleServer) tempChanLocked(name string) uint32 {
	for _, c := range ms.chans {
		if c.parent == 0 && c.id != 0 && strings.EqualFold(c.name, name) {
			return c.id
		}
	}
	c := &mumbleChan{id: ms.nextC, parent: 0, name: name, temp: true}
	ms.nextC++
	ms.chans[c.id] = c
	ms.broadcastLocked(mChannelState, ms.chanState(c), 0)
	return c.id
}
