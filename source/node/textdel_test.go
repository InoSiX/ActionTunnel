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
func TestMumbleTextDelete(t *testing.T) {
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
	six.send(mTextIDs, nil)
	bob.send(mTextIDs, nil)
	bob.send(mTextMessage, pbuf{}.uint(3, 0).str(5, "see https://example.com").uint(usTextRef, 7))
	var id uint64
	if !wait(has(gs, func(m map[string]any) bool {
		if m["t"] != "text" || m["from"] == "" {
			return false
		}
		id, _ = m["id"].(uint64)
		return id != 0
	})) {
		t.Fatal("the line came without an id")
	}
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "textid" && m["id"] == id && m["ref"] == uint64(7) })) {
		t.Fatal("the sender was not told the id of their line")
	}
	deleted := func(m map[string]any) bool { return m["t"] == "textdel" && m["id"] == id }
	// bob may not delete
	bob.send(mTextDelete, pbuf{}.uint(1, id))
	if !wait(has(gb, func(m map[string]any) bool { return m["t"] == "notice" })) {
		t.Fatal("an ordinary account was not refused")
	}
	if has(gs, deleted)() {
		t.Fatal("an ordinary account deleted a line")
	}
	six.send(mTextDelete, pbuf{}.uint(1, id))
	if !wait(has(gb, deleted)) || !wait(has(gs, deleted)) {
		t.Fatal("the administrator's delete did not reach everyone")
	}
}
