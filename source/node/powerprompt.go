package main

// ---------- the cancel prompt on a PC, seen in every app ----------
//
// While a PC shows its "sleeping / shutting down in N seconds" prompt, it tells the other
// devices, so that every app can show "Turning off: 0:30" or "Going Zzz: 0:30" next to it,
// not only the window that asked.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

type powerPrompt struct {
	Seq    int64  `json:"seq"`
	Action string `json:"action"`
	Stage  string `json:"stage"` // countdown, message; "" = nothing on screen
	Left   int    `json:"left"`  // seconds
}

type heardPrompt struct {
	seq           int64
	action, stage string
	until         time.Time
}

var prompts = struct {
	sync.Mutex
	m map[string]heardPrompt
}{m: map[string]heardPrompt{}}

// ownPrompt: what this device shows on its screen right now.
func (a *App) ownPrompt() powerPrompt {
	a.power.mu.Lock()
	defer a.power.mu.Unlock()
	p := powerPrompt{Seq: time.Now().UnixNano()}
	if pp := a.power.pending; pp != nil && (pp.Stage == "countdown" || pp.Stage == "message") {
		p.Action, p.Stage = pp.Action, pp.Stage
		if p.Left = int(time.Until(time.Unix(pp.Until, 0)).Round(time.Second).Seconds()); p.Left < 0 {
			p.Left = 0
		}
	}
	return p
}

// sharePrompt tells the online devices what is on this screen (or that it is gone).
func (a *App) sharePrompt() {
	p := a.ownPrompt()
	go func() {
		if !a.inSite() {
			return
		}
		b, _ := json.Marshal(p)
		for _, id := range a.onlinePeers() {
			go func(id string) {
				if resp, err := a.peerDo(id, "POST", "/api/peer/powerprompt", bytes.NewReader(b), "", 4*time.Second); err == nil {
					resp.Body.Close()
				}
			}(id)
		}
	}()
}

func hearPrompt(from string, p powerPrompt) {
	prompts.Lock()
	defer prompts.Unlock()
	if old, ok := prompts.m[from]; ok && p.Seq < old.seq {
		return // arrived out of order
	}
	if p.Left > 600 {
		p.Left = 600
	}
	// an empty stage is kept too, so that a late older message does not bring the pill back
	prompts.m[from] = heardPrompt{p.Seq, p.Action, p.Stage, time.Now().Add(time.Duration(p.Left) * time.Second)}
}

func (a *App) hPeerPowerPrompt(w http.ResponseWriter, r *http.Request) {
	var in powerPrompt
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Action {
	case "", "sleep", "hibernate", "shutdown", "restart", "signout":
	default:
		fail(w, 400, "unknown action")
		return
	}
	if in.Stage != "" && in.Stage != "countdown" && in.Stage != "message" {
		fail(w, 400, "unknown stage")
		return
	}
	hearPrompt(r.Header.Get("X-AT-From"), in)
	okJSON(w)
}

// hPowerPrompts (GET /api/power/prompts): every prompt on screen in the cluster. Apps ask
// every few seconds, so it stays small.
func (a *App) hPowerPrompts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	out := map[string]powerPrompt{}
	prompts.Lock()
	for id, h := range prompts.m {
		left := int(time.Until(h.until).Round(time.Second).Seconds())
		if h.stage != "" && left >= -3 {
			out[id] = powerPrompt{Action: h.action, Stage: h.stage, Left: max(left, 0)}
		}
	}
	prompts.Unlock()
	if p := a.ownPrompt(); p.Stage != "" {
		a.mu.Lock()
		me := a.node.NodeID
		a.mu.Unlock()
		out[me] = p
	}
	writeJSON(w, 200, map[string]any{"prompts": out})
}
