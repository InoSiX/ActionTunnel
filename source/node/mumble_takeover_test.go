package main

import (
	"crypto/tls"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// A second app or browser of the same person takes over: the first is told why, so that it does
// not reconnect and push the second out again. The same one coming back is told nothing.
func TestMumbleServerTakeover(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{}
	a.node.SiteKey = make([]byte, 32)
	a.db.Recs = map[string]*Record{}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active"})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Data: ud}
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
	var mu sync.Mutex
	ready, told := map[int]bool{}, map[int]bool{}
	join := func(n int, dev string) *mumbleConn {
		mc, err := mumbleDialWithDev(l.Addr().String(), "six@pc", mumbleTicket(a.node.SiteKey, "six", "pc"), "", dev, false)
		if err != nil {
			t.Fatal(err)
		}
		mc.out = func(v any) {
			if m, ok := v.(map[string]any); ok {
				mu.Lock()
				defer mu.Unlock()
				switch m["t"] {
				case "ready":
					ready[n] = true
				case "userGone":
					if m["reason"] != nil {
						told[n] = true
					}
				}
			}
		}
		go mc.reader()
		for i := 0; i < 100; i++ {
			mu.Lock()
			ok := ready[n]
			mu.Unlock()
			if ok {
				return mc
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("did not sign in")
		return nil
	}
	first := join(1, "applet")
	defer first.close()
	again := join(2, "applet") // the same one reconnecting
	defer again.close()
	time.Sleep(500 * time.Millisecond)
	browser := join(3, "browser")
	defer browser.close()
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if told[1] || !told[2] || told[3] {
		t.Fatalf("told to stay out: %v, want only the second", told)
	}
}
