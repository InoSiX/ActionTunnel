package main

// ---------- Mumble voice chat (0.7.1) ----------
//
// A Mumble client in the apps. The device the app is connected to (the PC itself in the
// Windows app: never through the Cluster Master) holds the connection to the Mumble server
// (TLS, the Mumble protocol) and passes it to the page over a WebSocket: channels, people
// and text as JSON, voice as Opus frames, which the page decodes and encodes itself
// (WebCodecs). Voice travels in the TCP connection (Mumble's "UDP tunnel"), which every
// Mumble server accepts.

import (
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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"
)

// Mumble's control messages
const (
	mVersion       = 0
	mUDPTunnel     = 1
	mAuthenticate  = 2
	mPing          = 3
	mReject        = 4
	mServerSync    = 5
	mChannelRemove = 6
	mChannelState  = 7
	mUserRemove    = 8
	mUserState     = 9
	mTextMessage   = 11
	mPermDenied    = 12
	mCodecVersion  = 21
)

// ---- a small protobuf writer and reader (the few fields Mumble needs) ----

type pbuf []byte

func (b pbuf) varint(v uint64) pbuf {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}
func (b pbuf) uint(f int, v uint64) pbuf { return b.varint(uint64(f << 3)).varint(v) }
func (b pbuf) boolean(f int, v bool) pbuf {
	x := uint64(0)
	if v {
		x = 1
	}
	return b.uint(f, x)
}
func (b pbuf) str(f int, s string) pbuf {
	return b.varint(uint64(f<<3 | 2)).varint(uint64(len(s))).raw(s)
}
func (b pbuf) raw(s string) pbuf { return append(b, s...) }
func (b pbuf) fixed32(f int, v uint32) pbuf {
	b = b.varint(uint64(f<<3 | 5))
	return binary.LittleEndian.AppendUint32(b, v)
}

type pbField struct {
	n   int
	v   uint64
	b   []byte
	wt  int
	err bool
}

func pbRead(b []byte) []pbField {
	out := []pbField{}
	rd := func() (uint64, bool) {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return 0, false
		}
		b = b[n:]
		return v, true
	}
	for len(b) > 0 {
		k, ok := rd()
		if !ok {
			break
		}
		f := pbField{n: int(k >> 3), wt: int(k & 7)}
		switch f.wt {
		case 0:
			f.v, ok = rd()
		case 1:
			if len(b) < 8 {
				return out
			}
			f.v, b = binary.LittleEndian.Uint64(b), b[8:]
		case 2:
			var l uint64
			l, ok = rd()
			if !ok || uint64(len(b)) < l {
				return out
			}
			f.b, b = b[:l], b[l:]
		case 5:
			if len(b) < 4 {
				return out
			}
			f.v, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		default:
			return out
		}
		if !ok {
			return out
		}
		out = append(out, f)
	}
	return out
}

// ---- Mumble's own varint, used in voice packets ----

func mvarintPut(b []byte, v uint64) []byte {
	switch {
	case v < 0x80:
		return append(b, byte(v))
	case v < 0x4000:
		return append(b, byte(v>>8)|0x80, byte(v))
	case v < 0x200000:
		return append(b, byte(v>>16)|0xC0, byte(v>>8), byte(v))
	case v < 0x10000000:
		return append(b, byte(v>>24)|0xE0, byte(v>>16), byte(v>>8), byte(v))
	case v < 0x100000000:
		return append(b, 0xF0, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
	b = append(b, 0xF4)
	for i := 7; i >= 0; i-- {
		b = append(b, byte(v>>(8*i)))
	}
	return b
}

func mvarintGet(b []byte) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	c := b[0]
	need := func(n int) bool { return len(b) >= n }
	switch {
	case c&0x80 == 0:
		return uint64(c & 0x7F), 1
	case c&0xC0 == 0x80:
		if !need(2) {
			return 0, 0
		}
		return uint64(c&0x3F)<<8 | uint64(b[1]), 2
	case c&0xE0 == 0xC0:
		if !need(3) {
			return 0, 0
		}
		return uint64(c&0x1F)<<16 | uint64(b[1])<<8 | uint64(b[2]), 3
	case c&0xF0 == 0xE0:
		if !need(4) {
			return 0, 0
		}
		return uint64(c&0x0F)<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3]), 4
	case c&0xFC == 0xF0:
		if !need(5) {
			return 0, 0
		}
		return uint64(binary.BigEndian.Uint32(b[1:5])), 5
	case c&0xFC == 0xF4:
		if !need(9) {
			return 0, 0
		}
		return binary.BigEndian.Uint64(b[1:9]), 9
	}
	return 0, 0
}

// ---- the connection ----

type mumbleConn struct {
	c       *tls.Conn
	wmu     sync.Mutex
	session atomic.Uint32
	seq     uint64
	seqMu   sync.Mutex     // voiceOut: the WebSocket and the UDP channel both send
	out     func(v any)    // JSON to the page
	voice   func(b []byte) // a voice frame to the page
	users   map[uint32]map[string]any
	chans   map[uint32]map[string]any
	mu      sync.Mutex
	closed  chan struct{}
	fp      string
	// 0.9.5: latency, page to this device and this device to the server (ms)
	pageRTT  atomic.Int64
	srvRTT   atomic.Int64
	video    atomic.Bool // the page shows screen shares
	videoOut func(b []byte)
	sigOut   func(from uint32, raw []byte)
	peers    func(stays func(uint32) bool) // people moved or left: who is still in this channel
	ours     atomic.Bool                   // the server is Action Tunnel's own (it knows mVoiceSig)
	// 1.0: the page plays the sound of shared screens (it said so: older pages and the
	// phone app before 1.0 do not, and never get it)
	shareAudio atomic.Bool
	audioOut   func(b []byte)
	// for the UDP/TCP mark: the server is on this device, and what it was last told
	// (both the page's read loop's only)
	local bool
	via   string
}

// ownName is this person's name on the voice server.
func (m *mumbleConn) ownName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	name, _ := m.users[m.session.Load()]["name"].(string)
	return name
}

// peersChanged ends the direct screen sessions of people no longer in this channel.
func (m *mumbleConn) peersChanged() {
	if m.peers == nil {
		return
	}
	m.peers(func(viewer uint32) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		me, v := m.users[m.session.Load()], m.users[viewer]
		return me != nil && v != nil && fmt.Sprint(me["channel"]) == fmt.Sprint(v["channel"])
	})
}

// sendSig sends direct-screen signaling to another person, through the voice server.
func sendSig(m *mumbleConn, to uint32, v any) {
	js, _ := json.Marshal(v)
	m.send(mVideoSig, append(binary.BigEndian.AppendUint32(nil, to), js...))
}

func (m *mumbleConn) send(t uint16, payload []byte) error {
	h := make([]byte, 6, 6+len(payload))
	binary.BigEndian.PutUint16(h, t)
	binary.BigEndian.PutUint32(h[2:], uint32(len(payload)))
	m.wmu.Lock()
	defer m.wmu.Unlock()
	m.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := m.c.Write(append(h, payload...))
	return err
}

func mumbleDial(addr, user, pass, pin string) (*mumbleConn, error) {
	return mumbleDialWith(addr, user, pass, pin, false)
}

func mumbleDialWith(addr, user, pass, pin string, allowLocal bool) (*mumbleConn, error) {
	return mumbleDialWithDev(addr, user, pass, pin, "", allowLocal)
}

func mumbleDialWithDev(addr, user, pass, pin, devId string, allowLocal bool) (*mumbleConn, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, strconv.Itoa(mumblePort))
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowLocal {
		d.Control = safeDialControl
	}
	c, err := tls.DialWithDialer(d, "tcp", addr, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12})
	if err != nil {
		return nil, fmt.Errorf("could not reach the Mumble server at %s: %v", addr, err)
	}
	st := c.ConnectionState()
	fp := ""
	if len(st.PeerCertificates) > 0 {
		h := sha256.Sum256(st.PeerCertificates[0].Raw)
		fp = hex.EncodeToString(h[:])
	}
	if pin != "" && !strings.Contains(","+pin+",", ","+fp+",") {
		c.Close()
		return nil, errors.New("the Mumble server's certificate changed since you last connected. If you expected this, forget the server's certificate and connect again.")
	}
	m := &mumbleConn{c: c, users: map[uint32]map[string]any{}, chans: map[uint32]map[string]any{}, closed: make(chan struct{}), fp: fp}
	// version 1.4: voice in the long-standing format every server understands
	m.send(mVersion, pbuf{}.uint(1, 1<<16|4<<8).str(2, "Action Tunnel "+version).str(3, "Action Tunnel").str(4, version))
	auth := pbuf{}.str(1, user).str(2, pass).boolean(5, true)
	if devId = cleanDevID(devId); devId != "" {
		auth = auth.str(6, devId)
	}
	m.send(mAuthenticate, auth)
	return m, nil
}

func (m *mumbleConn) close() {
	select {
	case <-m.closed:
	default:
		close(m.closed)
		m.c.Close()
	}
}

// pinger keeps the connection alive and (0.9.5) measures it: the server answers with the
// time sent (in ms since 1970), and each ping carries the latency from the page to the server
// (tcp_ping_avg), which the cluster's server shows next to each name.
func (m *mumbleConn) pinger() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	ping := func() error {
		b := pbuf{}.uint(1, uint64(time.Now().UnixMilli()))
		if tot := m.srvRTT.Load() + m.pageRTT.Load(); m.srvRTT.Load() > 0 {
			b = b.fixed32(10, math.Float32bits(float32(tot)))
		}
		return m.send(mPing, b)
	}
	// at once, then again when the first answer gave a time to report, then every 10 s
	time.Sleep(time.Second)
	if ping() != nil {
		m.close()
		return
	}
	time.Sleep(2 * time.Second)
	for {
		if ping() != nil {
			m.close()
			return
		}
		select {
		case <-m.closed:
			return
		case <-t.C:
		}
	}
}

func (m *mumbleConn) state() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	us, cs := []map[string]any{}, []map[string]any{}
	for _, u := range m.users {
		us = append(us, u)
	}
	for _, c := range m.chans {
		cs = append(cs, c)
	}
	return map[string]any{"t": "state", "users": us, "channels": cs, "me": m.session.Load()}
}

// reader handles what the server sends until the connection ends.
func (m *mumbleConn) reader() error {
	defer m.close()
	h := make([]byte, 6)
	for {
		m.c.SetReadDeadline(time.Now().Add(60 * time.Second))
		if _, err := io.ReadFull(m.c, h); err != nil {
			return err
		}
		t, n := binary.BigEndian.Uint16(h), binary.BigEndian.Uint32(h[2:])
		if n > 8<<20 {
			return errors.New("message too large")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(m.c, b); err != nil {
			return err
		}
		switch t {
		case mVersion:
			for _, f := range pbRead(b) {
				if f.n == 2 && strings.HasPrefix(string(f.b), "Action Tunnel") {
					m.ours.Store(true)
				}
			}
		case mUDPTunnel:
			m.voiceIn(b)
		case mVoiceSig: // voice over WebRTC with the server: passed to the page as it is
			var v map[string]any
			if json.Unmarshal(b, &v) == nil && v != nil {
				v["t"] = "vsfu"
				m.out(v)
			}
		case mShareSig: // a screen share sent as a track: the server's answer, and how it goes
			var v map[string]any
			if json.Unmarshal(b, &v) == nil && v != nil {
				v["t"] = "vpub"
				m.out(v)
			}
		case mPing: // 0.9.5: our own ping answered: the time it took
			for _, f := range pbRead(b) {
				if f.n == 1 && f.wt == 0 {
					if d := time.Now().UnixMilli() - int64(f.v); d >= 0 && d < 60000 {
						m.srvRTT.Store(d)
						m.out(map[string]any{"t": "lat", "server": d})
					}
				}
			}
		case mVideo: // 0.9.5: a shared screen's frame: [FF FF FF FF][session 4][flags][data]
			if m.video.Load() && len(b) > 5 && m.videoOut != nil {
				m.videoOut(b)
			}
		case mShareAudio: // 1.0: a shared screen's sound: [FF FF FF FE][session 4][Opus]
			if m.video.Load() && m.shareAudio.Load() && len(b) > 4 && m.audioOut != nil {
				m.audioOut(b)
			}
		case mVideoStats:
			if m.video.Load() && len(b) > 4 && json.Valid(b[4:]) {
				m.out(map[string]any{"t": "vstats", "session": binary.BigEndian.Uint32(b), "s": json.RawMessage(append([]byte(nil), b[4:]...))})
			}
		case mVideoCodec:
			m.out(map[string]any{"t": "vcodec", "hevc": len(b) > 0 && b[0] == 1, "idle": len(b) > 1 && b[1] == 1, "mixed": len(b) > 2 && b[2] == 1})
		case mVideoKey:
			m.out(map[string]any{"t": "vkey"})
		case mVideoSig:
			if len(b) > 4 && m.sigOut != nil {
				m.sigOut(binary.BigEndian.Uint32(b[:4]), append([]byte(nil), b[4:]...))
			}
		case mReject:
			why := ""
			for _, f := range pbRead(b) {
				if f.n == 2 {
					why = string(f.b)
				}
			}
			if why == "" {
				why = "the server refused the sign-in"
			}
			m.out(map[string]any{"t": "error", "text": why})
			return errors.New(why)
		case mServerSync:
			var perms uint64
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					m.session.Store(uint32(f.v))
				case 3:
					m.out(map[string]any{"t": "text", "from": "", "text": string(f.b), "welcome": true})
				case 4:
					perms = f.v
				}
			}
			m.out(map[string]any{"t": "ready", "me": m.session.Load(), "fp": m.fp, "perms": perms})
			m.out(m.state())
		case mChannelState:
			m.mu.Lock()
			var id uint32
			fs := pbRead(b)
			for _, f := range fs {
				if f.n == 1 {
					id = uint32(f.v)
				}
			}
			ch := m.chans[id]
			if ch == nil {
				ch = map[string]any{"id": id, "parent": -1, "name": "", "position": 0}
				m.chans[id] = ch
			}
			for _, f := range fs {
				switch f.n {
				case 2:
					ch["parent"] = f.v
				case 3:
					ch["name"] = string(f.b)
				case 5:
					ch["description"] = string(f.b)
				case 8:
					ch["temporary"] = f.v != 0
				case 9:
					ch["position"] = int32(f.v)
				case 11:
					ch["maxUsers"] = f.v
				}
			}
			cp := map[string]any{"t": "channel"}
			for k, v := range ch {
				cp[k] = v
			}
			m.mu.Unlock()
			m.out(cp)
		case mChannelRemove:
			for _, f := range pbRead(b) {
				if f.n == 1 {
					m.mu.Lock()
					delete(m.chans, uint32(f.v))
					m.mu.Unlock()
					m.out(map[string]any{"t": "channelGone", "id": f.v})
				}
			}
		case mUserState:
			m.mu.Lock()
			var id uint32
			fs := pbRead(b)
			for _, f := range fs {
				if f.n == 1 {
					id = uint32(f.v)
				}
			}
			u := m.users[id]
			if u == nil {
				u = map[string]any{"session": id, "name": "", "channel": 0}
				m.users[id] = u
			}
			for _, f := range fs {
				switch f.n {
				case 3:
					u["name"] = string(f.b)
				case 4:
					u["registered"] = true
				case 5:
					u["channel"] = f.v
				case 6:
					u["mute"] = f.v != 0
				case 7:
					u["deaf"] = f.v != 0
				case 8:
					u["suppress"] = f.v != 0
				case 9:
					u["selfMute"] = f.v != 0
				case 10:
					u["selfDeaf"] = f.v != 0
				case 14:
					u["comment"] = string(f.b)
				case 18:
					u["prioritySpeaker"] = f.v != 0
				case 19:
					u["recording"] = f.v != 0
				case usPTT: // 0.9.5: the cluster's server tells more
					u["ptt"] = f.v != 0
				case usLatency:
					u["latency"] = f.v
				case usShare:
					u["share"] = string(f.b)
				case usCam:
					u["cam"] = f.v != 0
				case usVia:
					u["via"] = string(f.b)
				case usGuestBy:
					u["guestBy"] = string(f.b)
				}
			}
			cp := map[string]any{"t": "user"}
			for k, v := range u {
				cp[k] = v
			}
			m.mu.Unlock()
			m.out(cp)
			m.peersChanged()
		case mUserRemove:
			// 0.8.7: who removed them and why (a kick), when it was not just leaving
			var sess, actor uint64
			reason := ""
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					sess = f.v
				case 2:
					actor = f.v
				case 3:
					reason = string(f.b)
				}
			}
			m.mu.Lock()
			delete(m.users, uint32(sess))
			by := ""
			if u := m.users[uint32(actor)]; u != nil && actor != sess {
				by, _ = u["name"].(string)
			}
			m.mu.Unlock()
			gone := map[string]any{"t": "userGone", "session": sess}
			if by != "" {
				gone["by"] = by
			}
			if reason != "" { // also without "by": the guest link ended
				gone["reason"] = reason
			}
			m.out(gone)
			m.peersChanged()
		case mTextMessage:
			var actor uint64
			text, private := "", false
			id := uint64(0)
			for _, f := range pbRead(b) {
				switch f.n {
				case usTextID:
					id = f.v
				case 1:
					actor = f.v
				case 2:
					private = true // sent to people, not to a channel (0.8.7)
				case 5:
					text = string(f.b)
				}
			}
			m.mu.Lock()
			name := ""
			if u := m.users[uint32(actor)]; u != nil {
				name, _ = u["name"].(string)
			}
			m.mu.Unlock()
			m.out(map[string]any{"t": "text", "from": name, "session": actor, "text": text, "private": private, "id": id})
		case mTextIDs, mTextDelete: // our own server only
			id, ref := uint64(0), uint64(0)
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					id = f.v
				case 2:
					ref = f.v
				}
			}
			if t == mTextDelete {
				m.out(map[string]any{"t": "textdel", "id": id})
			} else {
				m.out(map[string]any{"t": "textid", "id": id, "ref": ref})
			}
		case mPermDenied:
			why := ""
			for _, f := range pbRead(b) {
				if f.n == 4 {
					why = string(f.b)
				}
			}
			if why == "" {
				why = "the server did not allow that"
			}
			m.out(map[string]any{"t": "notice", "text": why})
		case mPermissionQuery: // 0.8.7: what we may do in a channel
			var ch, perms uint64
			flush := false
			for _, f := range pbRead(b) {
				switch f.n {
				case 1:
					ch = f.v
				case 2:
					perms = f.v
				case 3:
					flush = f.v != 0
				}
			}
			m.out(map[string]any{"t": "perm", "channel": ch, "perms": perms, "flush": flush})
		}
	}
}

// pageVia turns what a page says of its connection ("webrtc", "udp", "tcp") into how its
// voice really travels. "udp" is only the page's link to this device: when the voice server
// is on another one, the rest of the way is TCP. "" when the page says nothing.
func pageVia(page string, local bool) string {
	switch page {
	case "webrtc":
		return "udp"
	case "udp":
		if local {
			return "udp"
		}
		return "tcp"
	case "tcp":
		return "tcp"
	}
	return ""
}

// voiceIn: an Opus frame from someone: [type/target][session][sequence][opus header][data]
func (m *mumbleConn) voiceIn(b []byte) {
	if len(b) < 2 || b[0]>>5 != 4 { // only Opus
		return
	}
	p := b[1:]
	sess, n := mvarintGet(p)
	if n == 0 {
		return
	}
	p = p[n:]
	if _, n = mvarintGet(p); n == 0 { // sequence
		return
	}
	p = p[n:]
	hdr, n := mvarintGet(p)
	if n == 0 {
		return
	}
	p = p[n:]
	size := int(hdr & 0x1FFF)
	if size > len(p) {
		return
	}
	out := make([]byte, 5+size)
	binary.BigEndian.PutUint32(out, uint32(sess))
	if hdr&0x2000 != 0 {
		out[4] = 1 // the last frame: they stopped talking
	}
	copy(out[5:], p[:size])
	m.voice(out)
}

// voiceOut: a frame from the page's microphone.
func (m *mumbleConn) voiceOut(frame []byte, last bool) {
	m.seqMu.Lock()
	defer m.seqMu.Unlock()
	if len(frame) > 0x1FFF {
		return
	}
	pk := []byte{4 << 5}
	pk = mvarintPut(pk, m.seq)
	m.seq += 2 // 20 ms frames, counted in 10 ms steps
	h := uint64(len(frame))
	if last {
		h |= 0x2000
	}
	pk = mvarintPut(pk, h)
	pk = append(pk, frame...)
	m.send(mUDPTunnel, pk)
}

// GET /api/mumble (WebSocket): {"t":"connect",server,user,password,pin} first; then
// {"t":"text",text,channel} (or session: a private message) · {"t":"join",channel} ·
// {"t":"mute"/"deaf",on} · {"t":"mkchan",name,parent}; 0.8.7, what the server allows:
// {"t":"move",session,channel} · {"t":"smute"/"sdeaf",session,on} · {"t":"kick",session,text}
// · {"t":"rmchan",channel} · {"t":"perm",channel}; binary = an Opus frame of 20 ms (first
// byte 1 on the last frame of a sentence).
func (a *App) hMumble(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mumbleWS(w, r, func(in mumbleConnect) (server, user, pass, pin string, local bool, err error) {
		user = strings.TrimSpace(in.User)
		if user == "" {
			user = c.Name
		}
		server, pass, pin = strings.TrimSpace(in.Server), in.Password, in.Pin
		if server == "" || server == "cluster" {
			// the cluster's own server on the Cluster Master (0.7.2): its address, and a
			// ticket signed with the cluster key instead of a password
			nick := a.chatNick(c, in.Device)
			_, dev, _ := strings.Cut(nick, "@")
			if strings.TrimSpace(in.User) == "" {
				user = nick
			}
			var host string
			server, pass, host, err = a.mumbleTarget(c, dev)
			if err != nil {
				return
			}
			pin = a.mumblePins(host)
			local = server == net.JoinHostPort("127.0.0.1", strconv.Itoa(mumblePort))
			return
		}
		// another Mumble server the person chose: dialled with safeDialControl (local is
		// false), so it can be any LAN or internet server but never this device's loopback
		// services, link-local or metadata addresses
		return
	})
}

// mumbleConnect: what the page sends first ({"t":"connect",...}).
type mumbleConnect struct{ Server, User, Password, Pin, Device, DevID string }

// mumbleWS (0.8.7: shared by signed-in people and guests) passes a Mumble connection over
// a WebSocket; resolve says where to connect and as whom.
func (a *App) mumbleWS(w http.ResponseWriter, r *http.Request, resolve func(in mumbleConnect) (server, user, pass, pin string, local bool, err error)) {
	websocket.Server{Handshake: func(cfg *websocket.Config, req *http.Request) error {
		// only this page, never another website the person has open
		if o := req.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != req.Host {
				return errors.New("origin not allowed")
			}
		}
		return nil
	}, Handler: func(ws *websocket.Conn) {
		ws.MaxPayloadBytes = 1 << 20
		var wmu sync.Mutex
		sendJSON := func(v any) {
			b, _ := json.Marshal(v)
			wmu.Lock()
			ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			websocket.Message.Send(ws, string(b))
			wmu.Unlock()
		}
		sendBin := func(b []byte) {
			wmu.Lock()
			ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			websocket.Message.Send(ws, b)
			wmu.Unlock()
		}
		var mc *mumbleConn
		var health voiceHealth
		var vrtc *voiceRTCPeer
		var vrtcMu sync.Mutex
		vvrtc := map[uint32]*voiceVideoPeer{}
		var vvrtcMu sync.Mutex
		// Direct P2P WebRTC sessions (reusing Play Together's rtcOpen + rtc_switch + UPnP),
		// for this computer's own share only (voice_p2p.go)
		gate := &vshareGate{local: localVoicePage(r)}
		closeViewers := func(m map[uint32]string) {
			for _, id := range m {
				closeRtcSession(id, "voice share ended")
			}
		}
		vrtcCloseAll := func() { closeViewers(gate.reset()) }
		defer vrtcCloseAll()
		closeVRTC := func() {
			vrtcMu.Lock()
			p := vrtc
			vrtc = nil
			vrtcMu.Unlock()
			if p != nil {
				p.close()
			}
			vvrtcMu.Lock()
			old := vvrtc
			vvrtc = map[uint32]*voiceVideoPeer{}
			vvrtcMu.Unlock()
			for _, vp := range old {
				vp.close()
			}
		}
		defer func() {
			closeVRTC()
			if mc != nil {
				mc.close()
			}
		}()
		for {
			ws.SetReadDeadline(time.Now().Add(10 * time.Minute))
			var raw []byte
			if err := websocket.Message.Receive(ws, &raw); err != nil {
				return
			}
			if len(raw) > 1 && raw[0] <= 1 { // a voice frame: flag byte, then Opus
				if mc != nil {
					mc.voiceOut(raw[1:], raw[0] == 1)
				}
				continue
			}
			if len(raw) > 2 && raw[0] == 0x10 { // 0.9.5: a frame of the screen shared: [0x10][flags][data]
				if mc != nil {
					mc.send(mVideo, raw[1:])
				}
				continue
			}
			if len(raw) > 1 && raw[0] == 0x11 { // 1.0: the shared screen's sound: [0x11][Opus]
				if mc != nil && len(raw) <= 4001 {
					mc.send(mShareAudio, raw[1:])
				}
				continue
			}
			txt := string(raw)
			var in struct {
				T        string          `json:"t"`
				Server   string          `json:"server"`
				User     string          `json:"user"`
				Password string          `json:"password"`
				Pin      string          `json:"pin"`
				Device   string          `json:"device"`
				DevID    string          `json:"devId"`
				Text     string          `json:"text"`
				Channel  uint32          `json:"channel"`
				On       bool            `json:"on"`
				Hevc     bool            `json:"hevc"`    // "video": the page plays H.265
				Stats    json.RawMessage `json:"s"`       // "vstats": a sharer's figures
				Name     string          `json:"name"`    // mkchan (0.7.9)
				Cam      bool            `json:"cam"`     // "share": the picture is a webcam
				Audio    bool            `json:"audio"`   // 1.0: "video" with the shared screens' sound too
				Session  uint32          `json:"session"` // 0.8.7: a private message, or whom to move/mute/kick
				Parent   uint32          `json:"parent"`  // 0.8.7: mkchan under this channel (else Root)
				TS       float64         `json:"ts"`      // 0.9.5: ping
				RTT      float64         `json:"rtt"`     // 0.9.5: the page's last measured round trip (ms)
				Late     int             `json:"late"`    // "ping": voice pieces that came too late since the last
				Drop     int             `json:"drop"`    // "ping": and those skipped to stay close to live
				Hold     int             `json:"hold"`    // "ping": ms of voice the page holds in reserve
				Via      string          `json:"via"`     // "ping": "udp" or "tcp"
				ID       uint64          `json:"id"`      // "textdel": the chat line
				Ref      uint64          `json:"ref"`     // "text": the page's own number for the line
				SDP      string          `json:"sdp"`     // "vrtc": optional WebRTC UDP voice offer
				Mon      int             `json:"mon"`
				Mon2     int             `json:"mon2"`
				Win      int64           `json:"win"`
				Width    int             `json:"width"`
				FPS      int             `json:"fps"`
				Sound    int64           `json:"snd"`
			}
			if json.Unmarshal([]byte(txt), &in) != nil {
				continue
			}
			switch in.T {
			case "connect":
				closeVRTC()
				vrtcCloseAll()
				if mc != nil {
					mc.close()
				}
				server, user, pass, pin, local, err := resolve(mumbleConnect{in.Server, in.User, in.Password, in.Pin, in.Device, in.DevID})
				if err != nil {
					sendJSON(map[string]any{"t": "error", "text": err.Error()})
					continue
				}
				mc, err = mumbleDialWithDev(server, user, pass, pin, in.DevID, local)
				if err != nil {
					sendJSON(map[string]any{"t": "error", "text": err.Error()})
					mc = nil
					continue
				}
				mc.local = local
				// Voice frames go on their own prioritized queue (or UDP DataChannel when open),
				// so large screen-share keyframes never block voice or stall m.reader().
				voiceQ := make(chan []byte, 64)
				mc.out = sendJSON
				mc.voice = func(b []byte) {
					vrtcMu.Lock()
					p := vrtc
					vrtcMu.Unlock()
					if p != nil && p.send(b) {
						return
					}
					select {
					case voiceQ <- b:
					default:
						select {
						case <-voiceQ:
						default:
						}
						select {
						case voiceQ <- b:
						default:
						}
					}
				}
				// 0.9.5: screen-share frames go to the page by a queue of their own, so a slow
				// page skips frames (until the sharer's next keyframe) and voice never waits.
				// Screen sound (50 packets/s) uses a separate queue so it never evicts video frames.
				vq := make(chan []byte, 120)
				aq := make(chan []byte, 48)
				wait := map[uint32]bool{}
				m := mc
				mc.videoOut = func(b []byte) {
					sess, key := binary.BigEndian.Uint32(b), b[4]&1 != 0
					// Route H.264 screen-share frames straight into the viewer's WebRTC video track when open.
					if (b[4] & 2) == 0 {
						vvrtcMu.Lock()
						vp := vvrtc[sess]
						vvrtcMu.Unlock()
						if vp != nil && vp.isOpen() && vp.writeH264(key, b[5:]) {
							return
						}
					}
					if wait[sess] && !key {
						return
					}
					select {
					case vq <- append([]byte{0xFF, 0xFF, 0xFF, 0xFF}, b...):
						delete(wait, sess)
					default:
						if !wait[sess] {
							m.send(mVideoKey, binary.BigEndian.AppendUint32(nil, sess))
						}
						wait[sess] = true
					}
				}
				// 1.0: a shared screen's sound goes the same way; a full line drops it (no keyframes)
				mc.audioOut = func(b []byte) {
					select {
					case aq <- append([]byte{0xFF, 0xFF, 0xFF, 0xFE}, b...):
					default:
					}
				}
				mc.sigOut = func(from uint32, raw []byte) {
					var sm struct {
						T   string `json:"t"`
						SDP string `json:"sdp"`
					}
					if json.Unmarshal(raw, &sm) != nil {
						return
					}
					switch sm.T {
					case "answer":
						sendJSON(map[string]any{"t": "vsig", "session": from, "sdp": sm.SDP})
					case "bye":
						for _, id := range gate.drop(func(v uint32) bool { return v != from }) {
							closeRtcSession(id, "viewer closed")
						}
					case "end": // what the sharer captures changed: the page offers again
						sendJSON(map[string]any{"t": "vsig_end", "session": from})
					case "offer":
						cfg, gen, ok := gate.offer()
						if sm.SDP == "" || !ok { // not sharing this screen: the voice server carries the picture
							return
						}
						go func(from uint32, sdp string) {
							if cfg.Width <= 0 {
								cfg.Width = 2560
							}
							if cfg.FPS <= 0 {
								cfg.FPS = 60
							}
							res, code, msg := a.rtcOpen(rtcOfferIn{
								SDP:     sdp,
								Codec:   "h264",
								Monitor: cfg.Mon,
								Window:  cfg.Win,
								Width:   cfg.Width,
								FPS:     cfg.FPS,
								// as Play Together asks for it. The sound keeps going through the voice
								// server: viewers never play a sound track of this connection
								Quality: 70, H264Mode: "smooth",
							}, "Voice", "voice")
							if code != 0 {
								logf("voice webrtc: offer from %d failed (%d): %s", from, code, msg)
								return
							}
							id, _ := res["id"].(string)
							ans, _ := res["sdp"].(string)
							old, ok := gate.add(from, id, gen)
							if !ok {
								closeRtcSession(id, "voice share ended")
								return
							}
							closeRtcSession(old, "replaced by new offer")
							sendSig(m, from, map[string]any{"t": "answer", "sdp": ans})
						}(from, sm.SDP)
					}
				}
				mc.peers = func(stays func(uint32) bool) {
					for _, id := range gate.drop(stays) {
						closeRtcSession(id, "viewer left")
					}
				}
				go func() {
					for {
						// Always drain queued voice frames, then screen audio, before screen-share video.
						select {
						case <-m.closed:
							return
						case b := <-voiceQ:
							sendBin(b)
						default:
							select {
							case <-m.closed:
								return
							case b := <-voiceQ:
								sendBin(b)
							case b := <-aq:
								sendBin(b)
							default:
								select {
								case <-m.closed:
									return
								case b := <-voiceQ:
									sendBin(b)
								case b := <-aq:
									sendBin(b)
								case b := <-vq:
									sendBin(b)
								}
							}
						}
					}
				}()
				if local {
					mc.send(mTextIDs, nil)
				}
				go mc.pinger()
				go func(m *mumbleConn) {
					err := m.reader()
					msg := "the connection to the Mumble server ended"
					if err != nil && !errors.Is(err, net.ErrClosed) {
						msg += ": " + err.Error()
					}
					sendJSON(map[string]any{"t": "closed", "text": msg})
				}(mc)
			case "textdel":
				if mc != nil && in.ID != 0 {
					mc.send(mTextDelete, pbuf{}.uint(1, in.ID))
				}
			case "text":
				if mc != nil && strings.TrimSpace(in.Text) != "" {
					if in.Session != 0 {
						mc.send(mTextMessage, pbuf{}.uint(2, uint64(in.Session)).str(5, in.Text).uint(usTextRef, in.Ref))
					} else {
						mc.send(mTextMessage, pbuf{}.uint(3, uint64(in.Channel)).str(5, in.Text).uint(usTextRef, in.Ref))
					}
				}
			case "join":
				if mc != nil {
					mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).uint(5, uint64(in.Channel)))
				}
			case "mkchan": // 0.7.9: a temporary channel under Root (a watch room's); the server moves us in
				if n := strings.TrimSpace(in.Name); mc != nil && n != "" && len(n) <= 64 {
					mc.send(mChannelState, pbuf{}.uint(2, uint64(in.Parent)).str(3, n).boolean(8, true))
				}
			case "move":
				if mc != nil && in.Session != 0 {
					mc.send(mUserState, pbuf{}.uint(1, uint64(in.Session)).uint(5, uint64(in.Channel)))
				}
			case "smute":
				if mc != nil && in.Session != 0 {
					mc.send(mUserState, pbuf{}.uint(1, uint64(in.Session)).boolean(6, in.On))
				}
			case "sdeaf":
				if mc != nil && in.Session != 0 {
					mc.send(mUserState, pbuf{}.uint(1, uint64(in.Session)).boolean(7, in.On))
				}
			case "kick":
				if mc != nil && in.Session != 0 {
					mc.send(mUserRemove, pbuf{}.uint(1, uint64(in.Session)).str(3, strings.TrimSpace(in.Text)))
				}
			case "rmchan":
				if mc != nil && in.Channel != 0 {
					mc.send(mChannelRemove, pbuf{}.uint(1, uint64(in.Channel)))
				}
			case "perm":
				if mc != nil {
					mc.send(mPermissionQuery, pbuf{}.uint(1, uint64(in.Channel)))
				}
			case "mute":
				if mc != nil {
					mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).boolean(9, in.On))
				}
			case "deaf":
				if mc != nil {
					mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).boolean(10, in.On).boolean(9, in.On))
				}
			case "ping": // 0.9.5: answered, so the page can time the trip; it tells the last one it timed
				if in.RTT > 0 && in.RTT < 60000 && mc != nil {
					mc.pageRTT.Store(int64(in.RTT))
				}
				if mc != nil {
					if via := pageVia(in.Via, mc.local); via != mc.via && mc.ours.Load() {
						mc.via = via
						mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).str(usVia, via))
					}
					if line := health.note(time.Now(), int64(in.RTT), mc.srvRTT.Load(), in.Late, in.Drop, in.Hold, in.Via); line != "" {
						logf("voice: %q: %s", mc.ownName(), line)
					}
				}
				if in.TS != 0 {
					sendJSON(map[string]any{"t": "pong", "ts": in.TS})
				}
			case "ptt": // 0.9.5: talking by push to talk (others see a mark)
				if mc != nil {
					mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).boolean(usPTT, in.On))
				}
			case "share": // 0.9.5: sharing the screen (name: the codec) or not ("")
				if mc != nil && len(in.Name) <= 40 {
					closeViewers(gate.share(in.Name, in.Cam))
					mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).str(usShare, in.Name).boolean(usCam, in.Cam))
				}
			case "vstats": // the figures of the screen this page shares
				if mc != nil && len(in.Stats) > 1 && len(in.Stats) <= 600 {
					mc.send(mVideoStats, in.Stats)
				}
			case "video": // 0.9.5: shows screen shares (or stops)
				if mc != nil {
					mc.video.Store(in.On)
					mc.shareAudio.Store(in.On && in.Audio)
					mc.send(mVideoWant, []byte{map[bool]byte{true: 1}[in.On], map[bool]byte{true: 1}[in.Hevc]})
				}
			case "vkey": // 0.9.5: a keyframe from that sharer, please
				if mc != nil && in.Session != 0 {
					mc.send(mVideoKey, binary.BigEndian.AppendUint32(nil, in.Session))
				}
			case "vrtc": // optional WebRTC UDP voice DataChannel; falls back silently to WS/TCP if it fails
				if mc == nil || in.SDP == "" {
					continue
				}
				m := mc
				go func(sdp string) {
					p, ans, err := a.voiceRTCOpen(sdp, func(b []byte) {
						m.voiceOut(b[1:], b[0] == 1)
					})
					if err != nil {
						return
					}
					select {
					case <-m.closed:
						p.close()
						return
					default:
					}
					vrtcMu.Lock()
					old := vrtc
					vrtc = p
					vrtcMu.Unlock()
					if old != nil {
						old.close()
					}
					sendJSON(map[string]any{"t": "vrtc", "sdp": ans})
				}(in.SDP)
			case "vsfu": // voice over WebRTC straight from the server (our own servers only)
				if mc != nil && mc.ours.Load() && in.SDP != "" && len(in.SDP) <= 60000 {
					js, _ := json.Marshal(map[string]any{"sdp": in.SDP})
					mc.send(mVoiceSig, js)
				}
			case "vpub": // the shared screen as a WebRTC track to the server (none: stop)
				if mc != nil && mc.ours.Load() && len(in.SDP) <= 60000 {
					js, _ := json.Marshal(map[string]any{"sdp": in.SDP})
					mc.send(mShareSig, js)
				}
			case "vvrtc": // WebRTC H.264 video track for one sharer's screen (per viewer/sharer pair)
				if mc == nil || in.Session == 0 || in.SDP == "" {
					continue
				}
				m := mc
				sess := in.Session
				go func(sdp string) {
					p, ans, err := a.voiceVideoRTCOpen(sdp, func() {
						m.send(mVideoKey, binary.BigEndian.AppendUint32(nil, sess))
					}, func() {
						vvrtcMu.Lock()
						if cur, ok := vvrtc[sess]; ok && !cur.isOpen() {
							delete(vvrtc, sess)
						}
						vvrtcMu.Unlock()
					}, "")
					if err != nil {
						return
					}
					select {
					case <-m.closed:
						p.close()
						return
					default:
					}
					vvrtcMu.Lock()
					old := vvrtc[sess]
					vvrtc[sess] = p
					vvrtcMu.Unlock()
					if old != nil {
						old.close()
					}
					sendJSON(map[string]any{"t": "vvrtc", "session": sess, "sdp": ans})
				}(in.SDP)
			case "vvrtc_close":
				if in.Session != 0 {
					vvrtcMu.Lock()
					old := vvrtc[in.Session]
					delete(vvrtc, in.Session)
					vvrtcMu.Unlock()
					if old != nil {
						old.close()
					}
				}
			case "vshare_cfg":
				ended := gate.config(vshareCfg{Mon: max(in.Mon, 0), Mon2: in.Mon2, Win: max(in.Win, 0), Width: in.Width, FPS: in.FPS, Sound: in.Sound})
				closeViewers(ended)
				if mc != nil {
					for viewer := range ended {
						sendSig(mc, viewer, map[string]any{"t": "end"})
					}
				}
			case "vsig": // viewer -> sharer direct P2P WebRTC offer via Mumble mVideoSig
				if mc == nil || in.Session == 0 || in.SDP == "" {
					continue
				}
				js, _ := json.Marshal(map[string]any{"t": "offer", "sdp": in.SDP})
				pkt := make([]byte, 4+len(js))
				binary.BigEndian.PutUint32(pkt[:4], in.Session)
				copy(pkt[4:], js)
				mc.send(mVideoSig, pkt)
			case "vdirect": // this viewer has the direct picture (on), or needs the server's again
				if mc == nil || in.Session == 0 {
					continue
				}
				pkt := binary.BigEndian.AppendUint32(nil, in.Session)
				mc.send(mVideoDirect, append(pkt, map[bool]byte{true: 1}[in.On]))
			case "vsig_bye":
				if mc == nil || in.Session == 0 {
					continue
				}
				js := []byte(`{"t":"bye"}`)
				pkt := make([]byte, 4+len(js))
				binary.BigEndian.PutUint32(pkt[:4], in.Session)
				copy(pkt[4:], js)
				mc.send(mVideoSig, pkt)
			case "bye":
				return
			}
		}
	}}.ServeHTTP(w, r)
}
