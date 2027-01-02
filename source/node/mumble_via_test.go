package main

import (
	"crypto/tls"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// The UDP/TCP mark: signed-in people are told everyone's, a guest only their own.
func TestMumbleViaVisibility(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir()}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	for _, u := range []UserRec{{Name: "six", Status: "active", Master: true}} {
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
	exp := time.Now().Add(time.Hour).Unix()
	guestMu.Lock()
	a.guestsSaveLocked([]voiceGuest{{ID: "g1", Hash: "x", Room: 2, Exp: exp}})
	guestMu.Unlock()

	var mu sync.Mutex
	seen := map[string]map[uint32]string{} // who -> session -> mark last told
	join := func(who, name, pass string) *mumbleConn {
		mc, err := mumbleDial(l.Addr().String(), name, pass, "")
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		seen[who] = map[uint32]string{}
		mu.Unlock()
		mc.out = func(v any) {
			m, ok := v.(map[string]any)
			if !ok || m["t"] != "user" {
				return
			}
			if via, ok := m["via"].(string); ok {
				mu.Lock()
				seen[who][m["session"].(uint32)] = via
				mu.Unlock()
			}
		}
		mc.voice = func([]byte) {}
		go mc.reader()
		for i := 0; i < 100 && mc.session.Load() == 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		return mc
	}
	say := func(mc *mumbleConn, via string) {
		mc.send(mUserState, pbuf{}.uint(1, uint64(mc.session.Load())).str(usVia, via))
	}
	sees := func(who string, of *mumbleConn) string {
		mu.Lock()
		defer mu.Unlock()
		return seen[who][of.session.Load()]
	}
	wait := func(what string, f func() bool) {
		for i := 0; i < 100; i++ {
			if f() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: %v", what, seen)
	}

	six := join("six", "six@pc", mumbleTicket(a.node.SiteKey, "six", "pc"))
	defer six.close()
	say(six, "udp")
	g := join("guest", "Bob", guestTicket(a.node.SiteKey, "g1", exp))
	defer g.close()
	say(g, "tcp")
	wait("signed in sees the guest", func() bool { return sees("six", g) == "tcp" })
	wait("guest sees their own", func() bool { return sees("guest", g) == "tcp" })
	say(six, "tcp")
	wait("signed in sees their own", func() bool { return sees("six", six) == "tcp" })
	// joining after: the mark comes with the person list
	late := join("late", "six@phone", mumbleTicket(a.node.SiteKey, "six", "phone"))
	defer late.close()
	wait("late sees the guest", func() bool { return sees("late", g) == "tcp" })
	say(g, "udp")
	wait("change is told", func() bool { return sees("six", g) == "udp" })
	time.Sleep(200 * time.Millisecond)
	if v := sees("guest", six); v != "" {
		t.Fatalf("the guest was told someone else's: %q", v)
	}
}

func TestPageVia(t *testing.T) {
	for _, c := range []struct {
		page  string
		local bool
		want  string
	}{{"webrtc", false, "udp"}, {"udp", true, "udp"}, {"udp", false, "tcp"}, {"tcp", true, "tcp"}, {"", true, ""}, {"x", true, ""}} {
		if got := pageVia(c.page, c.local); got != c.want {
			t.Errorf("pageVia(%q,%v) = %q, want %q", c.page, c.local, got, c.want)
		}
	}
}
