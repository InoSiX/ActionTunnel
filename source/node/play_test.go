package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func padPkt(i byte, seq uint16, gone bool) []byte {
	b := make([]byte, 20)
	b[0], b[1], b[2], b[3] = 'P', i, byte(seq), byte(seq>>8)
	b[4] = 0x01 // d-pad up
	if gone {
		b[16] = 1
	}
	return b
}

// Play Together: the controller channel passes the newest state on, drops late and repeated
// packets (it is unordered), lets an unplug through, and answers pings at once.
func TestPlayPadChannel(t *testing.T) {
	s := &rtcSession{pad: make(chan []byte, 64)}
	msg := func(b []byte) webrtc.DataChannelMessage { return webrtc.DataChannelMessage{Data: b} }
	s.onPad(nil, msg(padPkt(0, 5, false)))
	s.onPad(nil, msg(padPkt(0, 4, false))) // late
	s.onPad(nil, msg(padPkt(0, 5, false))) // repeat
	s.onPad(nil, msg(padPkt(1, 1, false))) // another controller has its own count
	s.onPad(nil, msg(padPkt(0, 6, false)))
	s.onPad(nil, msg(padPkt(0, 65535, false))) // older after wrapping round
	s.onPad(nil, msg(padPkt(0, 2, true)))      // unplugged: always passed on and resets sequence
	s.onPad(nil, msg(padPkt(0, 1, false)))     // replugged controller starting fresh from seq=1
	s.onPad(nil, msg([]byte{'P', 0, 7}))       // too short
	s.onPad(nil, webrtc.DataChannelMessage{IsString: true, Data: []byte(`{"t":"k"}`)})
	var got []uint16
	for len(s.pad) > 0 {
		b := <-s.pad
		got = append(got, uint16(b[2])|uint16(b[3])<<8+uint16(b[1])*1000)
	}
	want := []uint16{5, 1001, 6, 2, 1}
	if len(got) != len(want) {
		t.Fatalf("passed on %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("passed on %v, want %v", got, want)
		}
	}
	// a full queue keeps the newest
	s2 := &rtcSession{pad: make(chan []byte, 2)}
	for q := uint16(1); q <= 5; q++ {
		s2.onPad(nil, msg(padPkt(0, q, false)))
	}
	<-s2.pad
	if b := <-s2.pad; b[2] != 5 {
		t.Fatalf("a full queue lost the newest state (got %d)", b[2])
	}

	// over a real WebRTC pair: an unordered, never-resent channel, and the ping echo
	viewer, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer viewer.Close()
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer pc.Close()
	srv := &rtcSession{pad: make(chan []byte, 64)}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() == "pad" {
			dc.OnMessage(func(m webrtc.DataChannelMessage) { srv.onPad(dc, m) })
		}
	})
	ord, zero := false, uint16(0)
	ch, err := viewer.CreateDataChannel("pad", &webrtc.DataChannelInit{Ordered: &ord, MaxRetransmits: &zero})
	if err != nil {
		t.Fatal(err)
	}
	echo := make(chan []byte, 1)
	ch.OnMessage(func(m webrtc.DataChannelMessage) { echo <- m.Data })
	ch.OnOpen(func() {
		ch.Send(padPkt(0, 1, false))
		ch.Send([]byte{'T', 1, 2, 3, 4, 5, 6, 7, 8})
	})
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	pc.SetRemoteDescription(*viewer.LocalDescription())
	ans, _ := pc.CreateAnswer(nil)
	g2 := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(ans)
	<-g2
	viewer.SetRemoteDescription(*pc.LocalDescription())
	select {
	case b := <-echo:
		if !bytes.Equal(b, []byte{'T', 1, 2, 3, 4, 5, 6, 7, 8}) {
			t.Fatalf("ping came back as %v", b)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no ping answer")
	}
	select {
	case b := <-srv.pad:
		if b[0] != 'P' || len(b) != 20 {
			t.Fatalf("bad controller packet %v", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the controller packet did not arrive")
	}
}

func playCall(t *testing.T, a *App, op string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "/api/guest/play/"+op, bytes.NewReader(b))
	w := httptest.NewRecorder()
	a.playServe(w, r, op, "203.0.113.9")
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

// Play Together links: the link's guest count is kept, leaving frees the place,
// a removed or ended link lets nobody in.
func TestPlayGuestJoin(t *testing.T) {
	a := newTestApp(t)
	playHub.Lock()
	playHub.links, playHub.guests = map[string]*playLink{}, map[string]*playGuest{}
	sum := sha256.Sum256([]byte("tok1"))
	playHub.links["L1"] = &playLink{ID: "L1", Hash: hex.EncodeToString(sum[:]), Exp: time.Now().Add(time.Hour).Unix(), Players: 1, Width: 1920, FPS: 60}
	playHub.Unlock()
	playHub.links["L1"].Label = "Racing"
	if c, m := playCall(t, a, "info", map[string]string{"token": "tok1"}); c != 200 || m["label"] != "Racing" {
		t.Fatalf("info: %d %v", c, m)
	}
	if c, _ := playCall(t, a, "info", map[string]string{"token": "nope"}); c != 410 {
		t.Fatalf("info with a wrong token: %d", c)
	}
	if c, _ := playCall(t, a, "join", map[string]string{"token": "nope", "name": "Sam"}); c != 410 {
		t.Fatalf("wrong token: %d", c)
	}
	c, m := playCall(t, a, "join", map[string]string{"token": "tok1", "name": "Sam"})
	if c != 200 || m["sid"] == "" || m["player"].(float64) != 2 {
		t.Fatalf("join: %d %v", c, m)
	}
	sid := m["sid"].(string)
	if c, _ := playCall(t, a, "join", map[string]string{"token": "tok1", "name": "Alex"}); c != 409 {
		t.Fatalf("a second guest on a one-guest link: %d", c)
	}
	// the same tab coming back takes its own place
	c, m = playCall(t, a, "join", map[string]string{"token": "tok1", "name": "Sam", "sid": sid})
	if c != 200 {
		t.Fatalf("rejoin: %d %v", c, m)
	}
	sid = m["sid"].(string)
	if !rtcOS {
		if c, _ := playCall(t, a, "offer", map[string]string{"sid": sid, "sdp": "x"}); c != 400 {
			t.Fatalf("offer on a PC that cannot share: %d", c)
		}
	}
	playCall(t, a, "leave", map[string]string{"sid": sid})
	if c, _ := playCall(t, a, "offer", map[string]string{"sid": sid, "sdp": "x"}); c != 410 {
		t.Fatalf("offer after leaving: %d", c)
	}
	if c, _ := playCall(t, a, "join", map[string]string{"token": "tok1", "name": "Alex"}); c != 200 {
		t.Fatalf("join after the place was freed: %d", c)
	}
	playHub.Lock()
	playHub.links["L1"].Exp = time.Now().Unix() - 1
	playHub.Unlock()
	if c, _ := playCall(t, a, "join", map[string]string{"token": "tok1", "name": "Kim"}); c != 410 {
		t.Fatalf("ended link: %d", c)
	}
	playHub.Lock()
	n := len(playHub.guests)
	playHub.Unlock()
	if n != 0 {
		t.Fatalf("guests of an ended link stayed: %d", n)
	}
}

// The room: first press takes the next open slot, the host can bench and swap, and a closed
// host window ends the link.
func TestPlayRoomSlots(t *testing.T) {
	playHub.Lock()
	defer playHub.Unlock()
	l := &playLink{ID: "R1", Exp: time.Now().Add(time.Hour).Unix(), Created: time.Now().Unix()}
	playHub.links, playHub.guests = map[string]*playLink{"R1": l}, map[string]*playGuest{}
	a := &playGuest{sid: "a", link: "R1", joined: 1}
	b := &playGuest{sid: "b", link: "R1", joined: 2}
	playHub.guests["a"], playHub.guests["b"] = a, b
	press := func(sid string, buttons byte) {
		d := make([]byte, 20)
		d[0], d[4] = 'P', buttons
		playHub.Unlock()
		playPad(sid, d)
		playHub.Lock()
	}
	press("b", 0)
	if b.slot != 0 {
		t.Fatal("a resting controller took a slot")
	}
	press("b", 1)
	press("a", 1)
	if b.slot != 2 || a.slot != 3 {
		t.Fatalf("slots by first press: b=%d a=%d", b.slot, a.slot)
	}
	playMoveLocked(l, a, 2)
	if a.slot != 2 || b.slot != 3 {
		t.Fatalf("swap: a=%d b=%d", a.slot, b.slot)
	}
	playMoveLocked(l, a, 0)
	press("a", 1)
	if a.slot != 0 {
		t.Fatal("a benched guest was seated by a press")
	}
	now := time.Now()
	if playHostGone(l, now) || !playHostGone(l, now.Add(playHostNever+time.Second)) {
		t.Fatal("a window that never opened")
	}
	l.hostSeen, l.hostBusy = now, 1
	if playHostGone(l, now.Add(time.Hour)) {
		t.Fatal("ended while the window was asking")
	}
	l.hostBusy = 0
	if !playHostGone(l, now.Add(playHostLost+time.Second)) {
		t.Fatal("still open after the window went")
	}
	playEndLocked(l, "test")
	if len(playHub.links) != 0 || len(playHub.guests) != 0 {
		t.Fatal("the room did not empty")
	}
}

// A guest gets into their link's voice channel only, and leaving the game ends that too.
func TestPlayGuestVoice(t *testing.T) {
	a := newTestApp(t)
	playHub.Lock()
	playHub.links, playHub.guests = map[string]*playLink{}, map[string]*playGuest{}
	sum := sha256.Sum256([]byte("tok2"))
	playHub.links["L2"] = &playLink{ID: "L2", Hash: hex.EncodeToString(sum[:]), Exp: time.Now().Add(time.Hour).Unix(), Players: 2, Voice: "Play: Den abcd"}
	playHub.Unlock()
	_, m := playCall(t, a, "join", map[string]string{"token": "tok2", "name": "Sam"})
	sid := m["sid"].(string)
	c, v := playCall(t, a, "voice", map[string]string{"sid": sid})
	if c != 200 {
		t.Fatalf("voice: %d %v", c, v)
	}
	tk := v["ticket"].(string)
	if s, ch, err := a.watchVoiceTicketOK(tk); err != nil || s != sid || ch != "Play: Den abcd" {
		t.Fatalf("ticket: %q %q %v", s, ch, err)
	}
	playCall(t, a, "leave", map[string]string{"sid": sid})
	for i := 0; ; i++ {
		if _, _, err := a.watchVoiceTicketOK(tk); err != nil {
			break
		}
		if i > 200 {
			t.Fatal("the voice ticket still works after leaving")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if c, _ := playCall(t, a, "voice", map[string]string{"sid": sid}); c != 410 {
		t.Fatalf("voice after leaving: %d", c)
	}
}

// Per-slot latest-state mailbox: spamming one slot never evicts another, only the newest
// state per slot is delivered, and draining proceeds round-robin across slots.
func TestPlayPadSlotBuf(t *testing.T) {
	s := &rtcSession{padSlots: newPadSlotBuf()}
	s.padSlots.set(0, padPkt(0, 10, false))
	for seq := uint16(1); seq <= 100; seq++ {
		s.padSlots.set(1, padPkt(1, seq, false))
	}
	s.padSlots.set(2, padPkt(2, 42, false))

	var got []uint16
	for {
		b, ok := s.nextPadSlot()
		if !ok {
			break
		}
		got = append(got, uint16(b[1])*1000+(uint16(b[2])|uint16(b[3])<<8))
	}
	want := []uint16{10, 1100, 2042}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// After drain, nothing remains until a new update arrives.
	if _, ok := s.nextPadSlot(); ok {
		t.Fatal("expected empty mailbox after drain")
	}
}

// The guest page draws the seats from this.
func TestPlayGuestRoom(t *testing.T) {
	a := newTestApp(t)
	sum := sha256.Sum256([]byte("tok-room"))
	playHub.Lock()
	playHub.links["r1"] = &playLink{ID: "r1", By: "six", Hash: hex.EncodeToString(sum[:]), Players: 2, Exp: time.Now().Unix() + 600, Created: time.Now().Unix()}
	playHub.guests["g1"] = &playGuest{sid: "g1", link: "r1", name: "Sam (guest)", joined: 1, seen: time.Now().Unix(), playSeat: playSeat{slot: 2, ping: 8}}
	playHub.guests["g2"] = &playGuest{sid: "g2", link: "r1", name: "Kim (guest)", joined: 2, seen: time.Now().Unix()}
	playHub.Unlock()
	defer func() {
		playHub.Lock()
		delete(playHub.links, "r1")
		delete(playHub.guests, "g1")
		delete(playHub.guests, "g2")
		playHub.Unlock()
	}()
	c, m := playCall(t, a, "room", map[string]string{"sid": "g2"})
	ps, _ := m["players"].([]any)
	if c != 200 || m["by"] != "six" || len(ps) != 2 {
		t.Fatalf("room: %d %v", c, m)
	}
	first, second := ps[0].(map[string]any), ps[1].(map[string]any)
	if first["name"] != "Sam" || first["slot"] != 2.0 || first["you"] != false || second["you"] != true || second["slot"] != 0.0 {
		t.Fatalf("players: %v", ps)
	}
	if first["sid"] != nil {
		t.Fatal("a guest must not learn another guest's session")
	}
	if c, _ := playCall(t, a, "room", map[string]string{"sid": "nobody"}); c != 410 {
		t.Fatalf("stranger: %d", c)
	}
}

// The room window is told what each guest's page receives, while the figures are fresh.
func TestPlayStreamStats(t *testing.T) {
	now := time.Now()
	s := playStream{Codec: "H264\n", Res: "1920 × 1080", FPS: 60, Mbps: -3, Loss: 250, Held: 12}.clean(now)
	if s.Codec != "H264 " || s.Mbps != 0 || s.Loss != 100 || s.Held != 12 || s.at != now {
		t.Fatalf("not kept within reason: %+v", s)
	}
	playHub.Lock()
	defer playHub.Unlock()
	l := &playLink{ID: "S1", Exp: now.Add(time.Hour).Unix()}
	g := &playGuest{sid: "s", link: "S1", rtc: "stats-rtc", stream: s}
	playHub.links, playHub.guests = map[string]*playLink{"S1": l}, map[string]*playGuest{"s": g}
	defer func() { playHub.links, playHub.guests = map[string]*playLink{}, map[string]*playGuest{} }()
	rtcSessions.Store("stats-rtc", &rtcSession{})
	defer rtcSessions.Delete("stats-rtc")
	shown := func() any { return playStateLocked(l, "")["guests"].([]map[string]any)[0]["stream"] }
	if shown() == nil {
		t.Fatal("fresh figures are not shown")
	}
	g.stream.at = now.Add(-playStreamFresh - time.Second)
	if shown() != nil {
		t.Fatal("old figures are still shown")
	}
}
