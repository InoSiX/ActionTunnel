package main

import (
	"crypto/tls"
	"sync"
	"testing"
	"time"
)

// 0.8.7: the three permanent rooms are there, a guest link lets someone in (into its room,
// marked as a guest, unable to make channels), and ending the link removes them.
func TestVoiceGuestLink(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir()}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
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
	exp := time.Now().Add(time.Hour).Unix()
	guestMu.Lock()
	a.guestsSaveLocked([]voiceGuest{{ID: "g1", Hash: "x", Room: 2, Exp: exp}})
	guestMu.Unlock()

	var mu sync.Mutex
	var msgs []map[string]any
	mc, err := mumbleDial(l.Addr().String(), "Bob <b>", guestTicket(a.node.SiteKey, "g1", exp), "")
	if err != nil {
		t.Fatal(err)
	}
	mc.out = func(v any) {
		if m, ok := v.(map[string]any); ok {
			mu.Lock()
			msgs = append(msgs, m)
			mu.Unlock()
		}
	}
	mc.voice = func([]byte) {}
	go mc.reader()
	find := func(f func(m map[string]any) bool) bool {
		for i := 0; i < 100; i++ {
			mu.Lock()
			for _, m := range msgs {
				if f(m) {
					mu.Unlock()
					return true
				}
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	if !find(func(m map[string]any) bool { return m["t"] == "ready" && m["perms"].(uint64)&0x400 == 0 }) {
		t.Fatal("guest not in, or allowed to make channels")
	}
	if !find(func(m map[string]any) bool { return m["t"] == "state" }) {
		t.Fatal("no state")
	}
	mu.Lock()
	var st map[string]any
	for _, m := range msgs {
		if m["t"] == "state" {
			st = m
		}
	}
	mu.Unlock()
	rooms := 0
	for _, c := range st["channels"].([]map[string]any) {
		if n, _ := c["name"].(string); n == "Room 1" || n == "Room 2" || n == "Room 3" {
			rooms++
		}
	}
	if rooms != 3 {
		t.Fatalf("%d permanent rooms", rooms)
	}
	ok := false
	for _, u := range st["users"].([]map[string]any) {
		if u["session"] == mc.session.Load() {
			ok = u["name"] == "Bob b (guest)" && u["channel"] == uint64(2)
			if !ok {
				t.Fatalf("guest shown as %v in channel %v", u["name"], u["channel"])
			}
		}
	}
	if !ok {
		t.Fatal("guest not listed")
	}
	// an ended link: the guest leaves, and the ticket no longer works
	guestMu.Lock()
	a.guestsSaveLocked(nil)
	guestMu.Unlock()
	ms.endGuests("g1")
	if !find(func(m map[string]any) bool { return m["t"] == "userGone" && m["session"] == uint64(mc.session.Load()) }) {
		t.Fatal("guest not removed")
	}
	if _, ok := a.guestTicketOK(guestTicket(a.node.SiteKey, "g1", exp)); ok {
		t.Fatal("ended link still accepted")
	}
}
