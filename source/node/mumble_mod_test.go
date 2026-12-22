package main

import (
	"crypto/tls"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// 0.8.7: the master (or an account that manages users) moves, mutes and removes people in
// the cluster's voice; everyone else is refused.
func TestMumbleServerModeration(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	for _, u := range []UserRec{{Name: "six", Status: "active", Master: true}, {Name: "bob", Status: "active"}} {
		ud, _ := json.Marshal(u)
		a.db.Recs[rkey("user", u.Name)] = &Record{Kind: "user", ID: u.Name, Data: ud}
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
	type got struct {
		mu    sync.Mutex
		msgs  []map[string]any
		voice int
	}
	join := func(user, dev string) (*mumbleConn, *got) {
		g := &got{}
		mc, err := mumbleDial(l.Addr().String(), user+"@"+dev, mumbleTicket(a.node.SiteKey, user, dev), "")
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
		mc.voice = func(b []byte) { g.mu.Lock(); g.voice++; g.mu.Unlock() }
		go mc.reader()
		return mc, g
	}
	wait := func(f func() bool) bool {
		for i := 0; i < 100; i++ {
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
	isReady := func(m map[string]any) bool { return m["t"] == "ready" }
	six, gs := join("six", "pc")
	bob, gb := join("bob", "phone")
	defer six.close()
	defer bob.close()
	if !wait(has(gs, isReady)) || !wait(has(gb, isReady)) {
		t.Fatal("not both signed in")
	}
	if !wait(has(gs, func(m map[string]any) bool { return m["t"] == "ready" && m["perms"].(uint64)&0x20 != 0 })) {
		t.Fatal("the master was not told it may move people")
	}
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "ready" && m["perms"].(uint64)&0x20 == 0 })) {
		t.Fatal("an ordinary account was told it may move people")
	}
	// bob may not mute six
	bob.send(mUserState, pbuf{}.uint(1, uint64(six.session.Load())).boolean(6, true))
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "notice" })) {
		t.Fatal("bob was not refused")
	}
	// six mutes bob: bob's voice no longer reaches six
	six.send(mUserState, pbuf{}.uint(1, uint64(bob.session.Load())).boolean(6, true))
	if !wait(has(gs, func(m map[string]any) bool {
		return m["t"] == "user" && m["session"] == bob.session.Load() && m["mute"] == true
	})) {
		t.Fatal("server mute not shown")
	}
	bob.voiceOut([]byte{1, 2, 3}, true)
	time.Sleep(150 * time.Millisecond)
	gs.mu.Lock()
	if gs.voice != 0 {
		t.Fatal("a muted person's voice was relayed")
	}
	gs.mu.Unlock()
	// six makes a channel (and moves in), then moves bob there
	six.send(mChannelState, pbuf{}.uint(2, 0).str(3, "Games").boolean(8, true))
	var games uint64
	if !wait(func() bool {
		gs.mu.Lock()
		defer gs.mu.Unlock()
		for _, m := range gs.msgs {
			if m["t"] == "channel" && m["name"] == "Games" {
				games = uint64(m["id"].(uint32))
				return true
			}
		}
		return false
	}) {
		t.Fatal("no channel")
	}
	six.send(mUserState, pbuf{}.uint(1, uint64(bob.session.Load())).uint(5, games))
	if !wait(has(gb, func(m map[string]any) bool {
		ch, _ := m["channel"].(uint64)
		return m["t"] == "user" && m["session"] == bob.session.Load() && ch == games
	})) {
		t.Fatal("bob was not moved")
	}
	// six removes bob from voice, with a reason bob sees
	six.send(mUserRemove, pbuf{}.uint(1, uint64(bob.session.Load())).str(3, "too loud"))
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "userGone" && m["reason"] == "too loud" && m["by"] != "" })) {
		t.Fatal("bob was not told why")
	}
	if !wait(has(gs, func(m map[string]any) bool { return m["t"] == "userGone" && m["reason"] == "too loud" && m["by"] != nil })) {
		t.Fatal("the others were not told why")
	}
	if !wait(func() bool { ms.mu.Lock(); defer ms.mu.Unlock(); return ms.sess[bob.session.Load()] == nil }) {
		t.Fatal("bob still connected")
	}
}
