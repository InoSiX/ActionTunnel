package main

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestVoiceSFU(t *testing.T) {
	allowLoopbackDial(t)
	sfuNoUPnP.Store(true)
	defer sfuNoUPnP.Store(false)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t)
	a.node.SiteKey = make([]byte, 32)
	for _, u := range []string{"bob", "carol", "dave"} {
		ud, _ := json.Marshal(UserRec{Name: u, Status: "active"})
		a.db.Recs[rkey("user", u)] = &Record{Kind: "user", ID: u, Data: ud}
	}
	ms := newMumbleServer(a)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go ms.serve(c)
		}
	}()

	type client struct {
		mc    *mumbleConn
		mu    sync.Mutex
		ready bool
		tcp   int
		slots map[int]uint32
		talk  int
		rtp   map[string][]uint16 // track -> sequence numbers
		pc    *webrtc.PeerConnection
		dc    *webrtc.DataChannel
		opus  []byte
	}
	join := func(name string) *client {
		c := &client{slots: map[int]uint32{}, rtp: map[string][]uint16{}}
		mc, err := mumbleDial(l.Addr().String(), name+"@pc", mumbleTicket(a.node.SiteKey, name, "pc"), "")
		if err != nil {
			t.Fatal(err)
		}
		c.mc = mc
		mc.out = func(v any) {
			m, ok := v.(map[string]any)
			if !ok {
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			switch {
			case m["t"] == "ready":
				c.ready = true
			case m["t"] == "vsfu" && m["k"] == "answer":
				if err := c.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: m["sdp"].(string)}); err != nil {
					t.Error(err)
				}
			case m["t"] == "vsfu" && m["k"] == "slot":
				c.slots[int(m["i"].(float64))] = uint32(m["s"].(float64))
			case m["t"] == "vsfu" && m["k"] == "talk":
				c.talk++
			}
		}
		mc.voice = func([]byte) { c.mu.Lock(); c.tcp++; c.mu.Unlock() }
		go mc.reader()
		t.Cleanup(mc.close)
		return c
	}
	wait := func(what string, f func() bool) {
		t.Helper()
		for i := 0; i < 500; i++ {
			if f() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal(what)
	}
	webRTC := func(c *client) {
		t.Helper()
		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		no, zero := false, uint16(0)
		dc, err := pc.CreateDataChannel("voice", &webrtc.DataChannelInit{Ordered: &no, MaxRetransmits: &zero})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < sfuSlots; i++ {
			if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
				t.Fatal(err)
			}
		}
		pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			for {
				p, _, err := tr.ReadRTP()
				if err != nil {
					return
				}
				c.mu.Lock()
				c.rtp[tr.StreamID()] = append(c.rtp[tr.StreamID()], p.SequenceNumber)
				c.opus = append([]byte(nil), p.Payload...)
				c.mu.Unlock()
			}
		})
		offer, err := pc.CreateOffer(nil)
		if err != nil {
			t.Fatal(err)
		}
		gathered := rtcGathered(pc)
		if err := pc.SetLocalDescription(offer); err != nil {
			t.Fatal(err)
		}
		gathered()
		c.mu.Lock()
		c.pc, c.dc = pc, dc
		c.mu.Unlock()
		js, _ := json.Marshal(map[string]any{"sdp": pc.LocalDescription().SDP})
		c.mc.send(mVoiceSig, js)
		wait("WebRTC did not connect", func() bool {
			return pc.ConnectionState() == webrtc.PeerConnectionStateConnected && dc.ReadyState() == webrtc.DataChannelStateOpen
		})
	}
	bob, carol, dave := join("bob"), join("carol"), join("dave")
	wait("not signed in", func() bool {
		for _, c := range []*client{bob, carol, dave} {
			c.mu.Lock()
			ok := c.ready && c.mc.ours.Load()
			c.mu.Unlock()
			if !ok {
				return false
			}
		}
		return true
	})
	webRTC(bob)
	webRTC(carol)
	wait("no slots before anyone speaks", func() bool { carol.mu.Lock(); defer carol.mu.Unlock(); return len(carol.slots) == 2 })
	time.Sleep(200 * time.Millisecond) // the server hears of "connected" after the client does

	// bob's microphone, number 2 lost on the way: a gap in carol's track, TCP for dave
	frame := []byte{0x78, 1, 2, 3} // 20 ms
	for _, n := range []byte{1, 3, 4} {
		if err := bob.dc.Send(append([]byte{0, 0, n}, frame...)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var track []uint16
	wait("carol got no track audio", func() bool {
		carol.mu.Lock()
		defer carol.mu.Unlock()
		for _, l := range carol.rtp {
			track = append([]uint16(nil), l...)
		}
		return len(track) == 3 && carol.talk > 0
	})
	if track[1]-track[0] != 2 || track[2]-track[1] != 1 {
		t.Fatalf("sequence numbers %v: the lost frame should leave one gap", track)
	}
	wait("dave got nothing over TCP", func() bool { dave.mu.Lock(); defer dave.mu.Unlock(); return dave.tcp == 3 })
	carol.mu.Lock()
	if carol.tcp != 0 || string(carol.opus) != string(frame) || len(carol.rtp) != 1 {
		t.Fatalf("carol: %d over TCP, %v, %d tracks", carol.tcp, carol.opus, len(carol.rtp))
	}
	carol.mu.Unlock()
	// someone without WebRTC is heard as a track too, on their own slot
	dave.mc.voiceOut(frame, true)
	wait("dave not heard as a track", func() bool { carol.mu.Lock(); defer carol.mu.Unlock(); return len(carol.rtp) == 2 })
	// a screen share sent over the same connection: bob shares, carol watches
	screen, err := bob.pc.CreateDataChannel("screen", nil)
	if err != nil {
		t.Fatal(err)
	}
	wait("screen channel", func() bool { return screen.ReadyState() == webrtc.DataChannelStateOpen })
	carol.mc.send(mVideoWant, []byte{1, 0})
	bob.mc.send(mUserState, pbuf{}.uint(1, uint64(bob.mc.session.Load())).str(usShare, "avc1.42E032"))
	var frames, ends int
	var answer string
	carol.mu.Lock()
	carol.mc.videoOut = func([]byte) { carol.mu.Lock(); frames++; carol.mu.Unlock() }
	carol.mc.sigOut = func(_ uint32, raw []byte) {
		var m struct{ T, SDP string }
		json.Unmarshal(raw, &m)
		carol.mu.Lock()
		defer carol.mu.Unlock()
		switch m.T {
		case "answer":
			answer = m.SDP
		case "end":
			ends++
		}
	}
	carol.mc.video.Store(true)
	carol.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	// SPS, PPS and an IDR slice, as an encoder's key frame starts
	key := []byte{1, 0, 0, 0, 1, 0x67, 0x42, 0xe0, 0x1f, 0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80, 0, 0, 0, 1, 0x65, 0x88, 0x84, 0}
	num := uint16(0)
	sendFrame := func(f []byte) {
		num++
		b := binary.BigEndian.AppendUint16(nil, num)
		b = binary.BigEndian.AppendUint16(b, 0)
		b = binary.BigEndian.AppendUint16(b, 1)
		if err := screen.Send(append(b, f...)); err != nil {
			t.Fatal(err)
		}
	}
	sendFrame(key)
	wait("no frame from the server, or viewers not told to ask again", func() bool {
		carol.mu.Lock()
		defer carol.mu.Unlock()
		return frames == 1 && ends == 1
	})
	view, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		if _, err := view.AddTransceiverFromKind(k, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
			t.Fatal(err)
		}
	}
	video := 0
	view.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
			carol.mu.Lock()
			video++
			carol.mu.Unlock()
		}
	})
	offer, err := view.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := rtcGathered(view)
	if err := view.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	gathered()
	js, _ := json.Marshal(map[string]any{"t": "offer", "sdp": view.LocalDescription().SDP})
	carol.mc.send(mVideoSig, append(binary.BigEndian.AppendUint32(nil, bob.mc.session.Load()), js...))
	wait("the server did not answer the viewer", func() bool { carol.mu.Lock(); defer carol.mu.Unlock(); return answer != "" })
	if err := view.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	wait("no picture on the track", func() bool {
		sendFrame(key)
		time.Sleep(20 * time.Millisecond)
		carol.mu.Lock()
		defer carol.mu.Unlock()
		return video > 0
	})
	// frames over the voice connection again: the track ends, the viewer is told
	bob.mc.send(mVideo, key)
	wait("viewer not told that the track ended", func() bool { carol.mu.Lock(); defer carol.mu.Unlock(); return ends == 2 })
	bob.mc.send(mUserState, pbuf{}.uint(1, uint64(bob.mc.session.Load())).str(usShare, ""))

	// deafened: nothing
	ms.mu.Lock()
	ms.sess[carol.mc.session.Load()].selfDeaf = true
	ms.mu.Unlock()
	dave.mc.voiceOut(frame, true)
	time.Sleep(300 * time.Millisecond)
	carol.mu.Lock()
	n := 0
	for _, l := range carol.rtp {
		n += len(l)
	}
	carol.mu.Unlock()
	if n != 4 {
		t.Fatalf("deafened, yet %d frames", n)
	}
}

func TestOpusSamples(t *testing.T) {
	for _, c := range []struct {
		p []byte
		n int
	}{{[]byte{0x78}, 960}, {[]byte{0x08}, 960}, {[]byte{0x18}, 2880}, {[]byte{0x79}, 1920}, {[]byte{0x7b, 3}, 2880}, {nil, 0}} {
		if got := opusSamples(c.p); got != c.n {
			t.Fatalf("%v: %d, want %d", c.p, got, c.n)
		}
	}
}

func TestSFUScreenPieces(t *testing.T) {
	piece := func(num, i, n uint16, data ...byte) []byte {
		b := binary.BigEndian.AppendUint16(nil, num)
		b = binary.BigEndian.AppendUint16(b, i)
		return append(binary.BigEndian.AppendUint16(b, n), data...)
	}
	var f sfuScreen
	if got, ask := f.add(piece(1, 0, 2, 1, 'a')); got != nil || ask {
		t.Fatal("half a frame")
	}
	if got, ask := f.add(piece(1, 1, 2, 'b')); string(got) != "\x01ab" || ask {
		t.Fatalf("whole frame: %q", got)
	}
	// frame 2 never comes: the next picture builds on it, so wait for a key frame
	if got, ask := f.add(piece(3, 0, 1, 0, 'c')); got != nil || !ask {
		t.Fatal("a picture after a gap")
	}
	if got, _ := f.add(piece(4, 0, 1, 0, 'd')); got != nil {
		t.Fatal("still waiting for a key")
	}
	if got, ask := f.add(piece(5, 0, 1, 1, 'k')); string(got) != "\x01k" || ask {
		t.Fatal("key frame")
	}
	if got, _ := f.add(piece(6, 0, 1, 0, 'e')); got == nil {
		t.Fatal("pictures again")
	}
	// a piece lost inside a frame
	f.add(piece(7, 0, 3, 0, 'x'))
	if got, ask := f.add(piece(7, 2, 3, 'z')); got != nil || !ask {
		t.Fatal("frame with a hole")
	}
}
