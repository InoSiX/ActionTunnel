package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// Needs cloudflared on PATH and the internet: AT_LIVE_TUNNEL=1 go test -run VoiceTunnelLive
func TestVoiceTunnelLive(t *testing.T) {
	if os.Getenv("AT_LIVE_TUNNEL") == "" {
		t.Skip("set AT_LIVE_TUNNEL=1")
	}
	a := &App{dir: t.TempDir()}
	a.db.Recs = map[string]*Record{}
	u, err := a.ensureVoiceTunnel(dropTunnelCloudflare)
	if err != nil {
		t.Fatal(err)
	}
	defer a.stopVoiceTunnel()
	t.Log(u)
	var body string
	for i := 0; i < 30; i++ { // the new name takes a moment to resolve
		r, err := http.Get(u + "/voice")
		if err == nil {
			b := make([]byte, 1<<16)
			n, _ := r.Body.Read(b)
			r.Body.Close()
			body = string(b[:n])
			if r.StatusCode == 200 {
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	if !strings.Contains(body, "<html") {
		t.Fatalf("no guest page: %.200s", body)
	}
	host := strings.TrimPrefix(u, "https://")
	cfg, _ := websocket.NewConfig("wss://"+host+"/api/guest/voice", "https://"+host)
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	websocket.Message.Send(ws, `{"t":"connect","password":"wrong","user":"Sam"}`)
	ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	var msg string
	if err := websocket.Message.Receive(ws, &msg); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal([]byte(msg), &m)
	if m["t"] != "error" || !strings.Contains(m["text"].(string), "guest link") {
		t.Fatalf("answer %s", msg)
	}
}
