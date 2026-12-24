package main

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"
)

// 0.9.5: whoever made a guest link removes its guests (others cannot), push to talk and
// latency show to everyone, and a shared screen reaches those in the channel who show it.
func TestMumble095(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir()}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	for _, u := range []UserRec{{Name: "bob", Status: "active"}, {Name: "carol", Status: "active"}} {
		ud, _ := json.Marshal(u)
		a.db.Recs[rkey("user", u.Name)] = &Record{Kind: "user", ID: u.Name, Data: ud}
	}
	exp := time.Now().Add(time.Hour).Unix()
	guestMu.Lock()
	a.guestsSaveLocked([]voiceGuest{{ID: "g1", Hash: "x", By: "bob", Exp: exp, Room: 99, RoomName: "Bob's room"}})
	guestMu.Unlock()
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
	type got struct {
		mu     sync.Mutex
		msgs   []map[string]any
		frames [][]byte
		sound  [][]byte
	}
	dial := func(name, pass string) (*mumbleConn, *got) {
		g := &got{}
		mc, err := mumbleDial(l.Addr().String(), name, pass, "")
		if err != nil {
			t.Fatal(err)
		}
		mc.out = func(v any) {
			if m, ok := v.(map[string]any); ok {
				g.mu.Lock()
				g.msgs = append(g.msgs, m)
				g.mu.Unlock()
			}
		}
		mc.voice = func(b []byte) {}
		mc.videoOut = func(b []byte) { g.mu.Lock(); g.frames = append(g.frames, append([]byte(nil), b...)); g.mu.Unlock() }
		mc.audioOut = func(b []byte) { g.mu.Lock(); g.sound = append(g.sound, append([]byte(nil), b...)); g.mu.Unlock() }
		go mc.reader()
		return mc, g
	}
	join := func(user string) (*mumbleConn, *got) {
		return dial(user+"@pc", mumbleTicket(a.node.SiteKey, user, "pc"))
	}
	wait := func(f func() bool) bool {
		for i := 0; i < 150; i++ {
			if f() {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	has := func(g *got, f func(m map[string]any) bool) func() bool {
		return func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			for _, m := range g.msgs {
				if f(m) {
					return true
				}
			}
			return false
		}
	}
	ready := func(m map[string]any) bool { return m["t"] == "ready" }
	bob, gb := join("bob")
	defer bob.close()
	carol, gc := join("carol")
	defer carol.close()
	guest, gg := dial("Sam", guestTicket(a.node.SiteKey, "g1", exp))
	defer guest.close()
	if !wait(has(gb, ready)) || !wait(has(gc, ready)) || !wait(has(gg, ready)) {
		t.Fatal("not ready")
	}
	gs := uint64(guest.session.Load())
	// the guest went into the link's channel, made again by name, and is marked with bob's link
	if !wait(has(gb, func(m map[string]any) bool {
		return m["t"] == "user" && m["session"] == uint32(gs) && m["guestBy"] == "bob"
	})) {
		t.Fatal("guest not marked with its link's maker")
	}
	ms.mu.Lock()
	gch := ms.sess[uint32(gs)].ch
	name := ms.chans[gch].name
	ms.mu.Unlock()
	if name != "Bob's room" {
		t.Fatalf("guest started in %q", name)
	}
	// push to talk and latency reach the others
	bob.send(mUserState, pbuf{}.uint(1, uint64(bob.session.Load())).boolean(usPTT, true))
	if !wait(has(gc, func(m map[string]any) bool {
		return m["t"] == "user" && m["session"] == bob.session.Load() && m["ptt"] == true
	})) {
		t.Fatal("ptt not seen")
	}
	carol.send(mPing, pbuf{}.uint(1, 1).fixed32(10, math.Float32bits(87)))
	if !wait(has(gb, func(m map[string]any) bool {
		return m["t"] == "user" && m["session"] == carol.session.Load() && m["latency"] == uint64(87)
	})) {
		t.Fatal("latency not seen")
	}
	// a shared screen: bob and carol in Room 1, carol shows screens, bob shares
	bob.send(mUserState, pbuf{}.uint(1, uint64(bob.session.Load())).uint(5, 1))
	carol.send(mUserState, pbuf{}.uint(1, uint64(carol.session.Load())).uint(5, 1))
	bob.send(mUserState, pbuf{}.uint(1, uint64(bob.session.Load())).str(usShare, "vp8"))
	if !wait(func() bool {
		ms.mu.Lock()
		defer ms.mu.Unlock()
		return ms.sess[bob.session.Load()].share == "vp8" && ms.sess[carol.session.Load()].ch == 1
	}) {
		t.Fatal("share state")
	}
	carol.video.Store(true)
	carol.send(mVideoWant, []byte{1})
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "vkey" })) {
		t.Fatal("sharer not asked for a keyframe")
	}
	bob.send(mVideo, []byte{1, 9, 9, 9})
	if !wait(func() bool { gc.mu.Lock(); defer gc.mu.Unlock(); return len(gc.frames) == 1 }) {
		t.Fatal("frame not relayed")
	}
	gc.mu.Lock()
	f := gc.frames[0]
	gc.mu.Unlock()
	if binary.BigEndian.Uint32(f) != bob.session.Load() || f[4] != 1 || string(f[5:]) != "\x09\x09\x09" {
		t.Fatalf("frame %x", f)
	}
	// H.265 only while everyone watching plays it
	codec := func(want bool) bool {
		return wait(func() bool {
			gb.mu.Lock()
			defer gb.mu.Unlock()
			got := false
			for _, m := range gb.msgs {
				if m["t"] == "vcodec" {
					got = m["hevc"] == true
				}
			}
			return got == want
		})
	}
	carol.send(mVideoWant, []byte{1, 1})
	if !codec(true) {
		t.Fatal("sharer not told that H.265 will do")
	}
	carol.send(mVideoWant, []byte{1, 0})
	if !codec(false) {
		t.Fatal("sharer not told to go back to H.264")
	}
	// the sharer's figures reach those who show the screen
	bob.send(mVideoStats, []byte(`{"fps":30}`))
	if !wait(has(gc, func(m map[string]any) bool {
		raw, _ := m["s"].(json.RawMessage)
		return m["t"] == "vstats" && m["session"] == uint32(bob.session.Load()) && string(raw) == `{"fps":30}`
	})) {
		t.Fatal("stats not relayed")
	}
	// 1.0: the shared screen's sound reaches carol only once her page asked for it
	bob.send(mShareAudio, []byte{0xFC, 1, 2})
	time.Sleep(150 * time.Millisecond)
	gc.mu.Lock()
	n := len(gc.sound)
	gc.mu.Unlock()
	if n != 0 {
		t.Fatal("sound sent to a page that did not ask for it")
	}
	carol.shareAudio.Store(true)
	bob.send(mShareAudio, []byte{0xFC, 1, 2})
	if !wait(func() bool { gc.mu.Lock(); defer gc.mu.Unlock(); return len(gc.sound) == 1 }) {
		t.Fatal("sound not relayed")
	}
	gc.mu.Lock()
	f = gc.sound[0]
	gc.mu.Unlock()
	if binary.BigEndian.Uint32(f) != bob.session.Load() || string(f[4:]) != "\xFC\x01\x02" {
		t.Fatalf("sound %x", f)
	}
	gb.mu.Lock()
	n = len(gb.sound)
	gb.mu.Unlock()
	if n != 0 {
		t.Fatal("the sharer got its own sound back")
	}
	// carol (not the link's maker, no admin) cannot remove the guest; bob can
	carol.send(mUserRemove, pbuf{}.uint(1, gs).str(3, "x"))
	if !wait(has(gc, func(m map[string]any) bool { return m["t"] == "notice" })) {
		t.Fatal("carol was not refused")
	}
	bob.send(mUserRemove, pbuf{}.uint(1, gs).str(3, "bye"))
	if !wait(has(gg, func(m map[string]any) bool { return m["t"] == "userGone" && m["reason"] == "bye" })) {
		t.Fatal("guest not removed by the link's maker")
	}
}
