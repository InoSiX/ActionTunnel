package main

// ---------- what the phone app reports about the phone (0.6.5) ----------
//
// The Android app sends a small report about the phone once a minute while it is
// open: battery, storage, memory, network, the VPN and how it reaches the site. The
// device that receives it shares it with the other online devices, so every app
// shows it wherever it is connected. Reports live in memory only.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

var phoneMetrics sync.Map // device ID -> phoneReport

type phoneReport struct {
	At   int64          `json:"at"`
	Data map[string]any `json:"data"`
}

func (a *App) hPhoneMetrics(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.Dev == "" {
		fail(w, 400, "only the phone app reports phone metrics")
		return
	}
	var in map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&in) != nil {
		fail(w, 400, "bad report")
		return
	}
	rep := phoneReport{At: time.Now().Unix(), Data: in}
	phoneMetrics.Store(c.Dev, rep)
	b, _ := json.Marshal(map[string]any{"dev": c.Dev, "report": rep})
	go func() {
		for _, id := range a.onlinePeers() {
			if resp, err := a.peerDo(id, "POST", "/api/peer/phonemetrics", bytes.NewReader(b), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}
	}()
	okJSON(w)
}

func (a *App) hPeerPhoneMetrics(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dev    string      `json:"dev"`
		Report phoneReport `json:"report"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || in.Dev == "" {
		fail(w, 400, "bad report")
		return
	}
	a.mu.Lock()
	known := a.recGet("device", in.Dev) != nil
	a.mu.Unlock()
	if !known {
		fail(w, 404, "unknown phone")
		return
	}
	if old, ok := phoneMetrics.Load(in.Dev); !ok || old.(phoneReport).At <= in.Report.At {
		phoneMetrics.Store(in.Dev, in.Report)
	}
	okJSON(w)
}
