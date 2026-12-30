package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"
)

func deskTestApp(t *testing.T) *App {
	a := newTestApp(t)
	a.helper = newHelperQueue()
	a.helper.seen[0] = time.Now()
	old := rtcOS
	rtcOS = true
	t.Cleanup(func() { rtcOS = old; deskEndAll("test over") })
	return a
}

func deskMake(t *testing.T, a *App, hours float64) (int, map[string]any) {
	b, _ := json.Marshal(map[string]any{"hours": hours})
	w := httptest.NewRecorder()
	a.hDesk(w, httptest.NewRequest(http.MethodPost, "/api/desk", bytes.NewReader(b)), &Ctx{Name: "me", U: &UserRec{Master: true, Status: "active"}})
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func deskCall(a *App, op string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	a.deskServe(w, httptest.NewRequest(http.MethodPost, "/api/guest/desk/"+op, bytes.NewReader(b)), op, "203.0.113.9")
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func TestDeskPassword(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9!@#$%*]{4} [0-9!@#$%*]{4} [0-9!@#$%*]{4}$`)
	for i := 0; i < 500; i++ {
		p := deskPassword()
		sym := 0
		for _, r := range p {
			if strings.ContainsRune(deskSymbols, r) {
				sym++
			}
		}
		if !shape.MatchString(p) || sym != 2 {
			t.Fatalf("password %q", p)
		}
	}
}

func TestDeskLinkRules(t *testing.T) {
	a := deskTestApp(t)
	if c, _ := deskMake(t, a, 25); c != 400 {
		t.Fatalf("25 hours: %d", c)
	}
	if c, _ := deskMake(t, a, -1); c != 400 {
		t.Fatalf("negative: %d", c)
	}
	c, m := deskMake(t, a, 0)
	if c != 200 || int64(m["exp"].(float64))-time.Now().Unix() < 3590 || int64(m["exp"].(float64))-time.Now().Unix() > 3600 {
		t.Fatalf("default length: %d %v", c, m)
	}
	tok, pw := m["token"].(string), m["password"].(string)
	if c, _ := deskCall(a, "offer", map[string]any{"token": tok, "sdp": "x"}); c != 403 {
		t.Fatalf("offer without the password: %d", c)
	}
	if c, _ := deskCall(a, "login", map[string]any{"token": tok, "password": "0000 0000 0000"}); c != 403 {
		t.Fatalf("wrong password: %d", c)
	}
	c, r := deskCall(a, "login", map[string]any{"token": tok, "password": strings.ReplaceAll(pw, " ", "-"), "name": "Sam"})
	if c != 200 || r["sid"] == "" {
		t.Fatalf("login: %d %v", c, r)
	}
	if c, _ := deskCall(a, "login", map[string]any{"token": tok, "password": pw}); c != 409 {
		t.Fatalf("the password worked twice: %d", c)
	}
	if _, r2 := deskCall(a, "info", map[string]any{"token": tok, "sid": r["sid"]}); r2["mine"] != true {
		t.Fatalf("the same browser is not known: %v", r2)
	}
	_, m = deskMake(t, a, 1)
	tok = m["token"].(string)
	for i := 1; i <= deskMaxTries; i++ {
		c, _ := deskCall(a, "login", map[string]any{"token": tok, "password": "x"})
		if want := map[bool]int{true: 410, false: 403}[i == deskMaxTries]; c != want {
			t.Fatalf("try %d: %d", i, c)
		}
	}
	if c, _ := deskCall(a, "login", map[string]any{"token": tok, "password": m["password"]}); c != 410 {
		t.Fatalf("a destroyed link still works: %d", c)
	}
}

// Over a real WebRTC pair with a stand-in tray app: nothing passes until the app says it guards
// Action Tunnel, then only the allowed input, and the link running out disconnects at once.
func TestDeskSession(t *testing.T) {
	a := deskTestApp(t)
	srv := httptest.NewServer(http.HandlerFunc(a.hRTCHelper))
	defer srv.Close()
	_, m := deskMake(t, a, 1)
	tok := m["token"].(string)
	_, r := deskCall(a, "login", map[string]any{"token": tok, "password": m["password"]})

	viewer, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer viewer.Close()
	screen, _ := viewer.CreateDataChannel("screen", nil)
	input, _ := viewer.CreateDataChannel("input", nil)
	notes := make(chan string, 20)
	screen.OnMessage(func(m webrtc.DataChannelMessage) { notes <- string(m.Data) })
	open := make(chan struct{})
	input.OnOpen(func() { close(open) })
	offer, _ := viewer.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(viewer)
	viewer.SetLocalDescription(offer)
	<-g
	c, ans := deskCall(a, "offer", map[string]any{"token": tok, "sid": r["sid"], "sdp": viewer.LocalDescription().SDP})
	if c != 200 {
		t.Fatalf("offer: %d %v", c, ans)
	}
	id := ans["id"].(string)
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/local/rtc?sid="+id, "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	got := make(chan string, 20)
	go func() {
		for {
			var s string
			if websocket.Message.Receive(ws, &s) != nil {
				close(got)
				return
			}
			got <- s
		}
	}()
	viewer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans["sdp"].(string)})
	select {
	case <-open:
	case <-time.After(5 * time.Second):
		t.Fatal("not connected")
	}
	input.SendText(`{"t":"k","code":"KeyA","down":true}`) // before the app is ready: dropped
	websocket.Message.Send(ws, `{"screen":{"monitors":9}}`)
	time.Sleep(300 * time.Millisecond)
	websocket.Message.Send(ws, `{"guestReady":true}`)
	time.Sleep(300 * time.Millisecond)
	for _, s := range []string{`{"t":"cad"}`, `{"t":"clipshare","on":1}`, `{"t":"pad"}`, `{"t":"ping","x":0.5,"y":0.5}`} {
		input.SendText(s)
	}
	select {
	case s := <-got:
		if !strings.Contains(s, `"ping"`) {
			t.Fatalf("passed on to the PC: %s", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the ping did not arrive")
	}
	deskHub.Lock() // the hour is nearly up
	for _, l := range deskHub.links {
		l.Exp = time.Now().Unix() + 2
		l.timer.Reset(2 * time.Second)
	}
	deskHub.Unlock()
	deadline := time.After(10 * time.Second)
	for told := false; ; {
		select {
		case n := <-notes:
			if strings.Contains(n, "monitors") && strings.Contains(n, "9") {
				t.Fatal("a note from before the app was ready reached the guest")
			}
			told = told || strings.Contains(n, "expired")
		case s, ok := <-got:
			if ok {
				t.Fatalf("unexpected: %s", s)
			}
			if _, still := rtcSessions.Load(id); still {
				time.Sleep(500 * time.Millisecond)
			}
			for len(notes) > 0 {
				told = told || strings.Contains(<-notes, "expired")
			}
			if !told {
				t.Fatal("the guest was not told why")
			}
			if c, _ := deskCall(a, "info", map[string]any{"token": tok, "sid": r["sid"]}); c != 410 {
				t.Fatalf("after expiry: %d", c)
			}
			return
		case <-deadline:
			t.Fatal("still connected after the link ran out")
		}
	}
}
