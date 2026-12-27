package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

// A viewer's offer makes a computer capture its screen: only that computer's own share may.
func TestVoiceScreenOnlyWhileSharingIt(t *testing.T) {
	allowLoopbackDial(t)
	cert, err := selfSignedForTest()
	if err != nil {
		t.Fatal(err)
	}
	was := rtcOS
	rtcOS = true // a stand-in for the Windows capture: the helper queue shows what was asked of it
	t.Cleanup(func() { rtcOS = was })
	a := newTestApp(t)
	a.node.SiteKey = make([]byte, 32)
	a.helper = &HelperQueue{seen: map[int]time.Time{1: time.Now()}}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active", Master: true})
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
	exp := time.Now().Add(time.Hour).Unix()
	guestMu.Lock()
	a.guestsSaveLocked([]voiceGuest{{ID: "g1", Hash: "x", Room: 0, Exp: exp}})
	guestMu.Unlock()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mumbleWS(w, r, func(in mumbleConnect) (string, string, string, string, bool, error) {
			if r.URL.Path == "/api/mumble" {
				return l.Addr().String(), "six@" + in.User, mumbleTicket(a.node.SiteKey, "six", in.User), "", true, nil
			}
			return l.Addr().String(), "Stranger", guestTicket(a.node.SiteKey, "g1", exp), "", true, nil
		})
	}))
	defer hs.Close()

	type page struct {
		ws *websocket.Conn
		ch chan map[string]any
		me any
	}
	send := func(p *page, v map[string]any) {
		b, _ := json.Marshal(v)
		websocket.Message.Send(p.ws, string(b))
	}
	next := func(p *page, wait time.Duration, is func(map[string]any) bool) map[string]any {
		end := time.After(wait)
		for {
			select {
			case m := <-p.ch:
				if is(m) {
					return m
				}
			case <-end:
				return nil
			}
		}
	}
	kind := func(k string) func(map[string]any) bool {
		return func(m map[string]any) bool { return m["t"] == k }
	}
	join := func(path, name, forwardedFor string) *page {
		cfg, err := websocket.NewConfig("ws"+strings.TrimPrefix(hs.URL, "http")+path, hs.URL)
		if err != nil {
			t.Fatal(err)
		}
		if forwardedFor != "" {
			cfg.Header.Set("X-Forwarded-For", forwardedFor)
		}
		ws, err := websocket.DialConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.Close() })
		p := &page{ws: ws, ch: make(chan map[string]any, 500)}
		go func() {
			for {
				var s string
				if websocket.Message.Receive(ws, &s) != nil {
					return
				}
				var m map[string]any
				if json.Unmarshal([]byte(s), &m) == nil {
					p.ch <- m
				}
			}
		}()
		send(p, map[string]any{"t": "connect", "user": name})
		r := next(p, 5*time.Second, kind("ready"))
		if r == nil {
			t.Fatal(name + " did not get in")
		}
		p.me = r["me"]
		return p
	}
	guest := join("/api/guest/voice", "guest", "")
	started := func() (n int) {
		a.helper.mu.Lock()
		defer a.helper.mu.Unlock()
		for _, c := range a.helper.cmds {
			if c.Type == "rtc-start" {
				n++
			}
		}
		return n
	}
	// ask: the guest asks for that person's screen; true when an answer came
	ask := func(of *page) bool {
		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
		off, _ := pc.CreateOffer(nil)
		g := rtcGathered(pc)
		pc.SetLocalDescription(off)
		g()
		send(guest, map[string]any{"t": "vsig", "session": of.me, "sdp": pc.LocalDescription().SDP})
		return next(guest, 12*time.Second, kind("vsig")) != nil
	}
	share := func(p *page, name string) {
		send(p, map[string]any{"t": "share", "name": name})
		if next(guest, 5*time.Second, func(m map[string]any) bool {
			s, _ := m["share"].(string)
			return m["t"] == "user" && m["session"] == p.me && s == name
		}) == nil {
			t.Fatal("the guest did not see the share change to " + name)
		}
	}
	capture := map[string]any{"t": "vshare_cfg", "mon": 0, "width": 1920, "fps": 30}
	refused := func(p *page, why string) {
		before := started()
		if ask(p) || started() != before {
			t.Fatal("a screen was captured: " + why)
		}
	}

	pc := join("/api/mumble", "pc", "")
	refused(pc, "not sharing")
	share(pc, "avc1.42E032") // a browser's share, a phone's: no word of what the app captures
	refused(pc, "the share is not this computer's capture")
	share(pc, "")

	send(pc, capture)
	share(pc, "avc1.42E032")
	if !ask(pc) || started() != 1 {
		t.Fatal("a share of this computer's own screen did not start the direct picture")
	}
	send(pc, map[string]any{"t": "vshare_cfg", "mon": 0, "win": 77, "width": 1920, "fps": 30})
	if next(guest, 5*time.Second, kind("vsig_end")) == nil {
		t.Fatal("the viewer was not told that what is shared changed")
	}
	share(pc, "")
	refused(pc, "the share had stopped")

	far := join("/api/mumble", "far", "203.0.113.7") // a page elsewhere, coming in through a proxy
	send(far, capture)
	share(far, "avc1.42E032")
	refused(far, "the page is not on this computer")
}

func TestLocalVoicePage(t *testing.T) {
	for _, c := range []struct {
		path, remote, host, fwd string
		want                    bool
	}{
		{"/api/mumble", "127.0.0.1:5000", "localhost:47110", "", true},
		{"/api/mumble", "[::1]:5000", "[::1]:47110", "", true},
		{"/api/guest/voice", "127.0.0.1:5000", "localhost:47110", "", false},
		{"/api/mumble", "192.168.1.20:5000", "localhost:47110", "", false},
		{"/api/mumble", "127.0.0.1:5000", "x.trycloudflare.com", "", false},
		{"/api/mumble", "127.0.0.1:5000", "localhost:47110", "203.0.113.7", false},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if c.fwd != "" {
			r.Header.Set("X-Forwarded-For", c.fwd)
		}
		if got := localVoicePage(r); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}
