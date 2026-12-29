package main

// ---------- updates pushed to open pages and apps ----------
//
// A page or app used to ask every few seconds whether anything was new. It now keeps one
// request open (GET /api/events) and is told which part changed, then asks for that part.
// Devices tell each other (POST /api/peer/changed) when their alerts, transfers or tunnels
// change, so nothing travels while nothing happens.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	eventEvery = 2 * time.Second  // how soon a change reaches an open page; only memory is looked at
	eventLife  = 10 * time.Minute // then the page connects again, and its sign-in is checked again
)

// eventEpoch counts the changes this device and its peers reported, per topic.
var eventEpoch = struct {
	sync.Mutex
	n map[string]int
}{n: map[string]int{}}

// sharedTopics live on several devices, so a change is told to the others.
var sharedTopics = []string{"notes", "activity", "tunnels"}

func bumpTopic(t string) {
	eventEpoch.Lock()
	eventEpoch.n[t]++
	eventEpoch.Unlock()
}

func topicEpoch(t string) int {
	eventEpoch.Lock()
	defer eventEpoch.Unlock()
	return eventEpoch.n[t]
}

// ownState: what of a shared topic this device holds, in a form that changes when it does.
// Progress is left out: a page showing a running transfer asks for it itself.
func (a *App) ownState(topic string) string {
	switch topic {
	case "notes":
		n := a.notesFor("", time.Now().AddDate(0, 0, -14).Unix())
		last := int64(0)
		for _, x := range n {
			last = max(last, x.T)
		}
		return fmt.Sprint(len(n), " ", last)
	case "activity":
		var b strings.Builder
		if q := a.jobs; q != nil {
			q.mu.Lock()
			for _, j := range q.jobs {
				fmt.Fprint(&b, j.ID, j.Status, j.Attention != nil, ";")
			}
			q.mu.Unlock()
		}
		return b.String()
	case "tunnels":
		x, _ := json.Marshal(a.localActiveTunnels())
		return string(x)
	}
	return ""
}

// eventWatch notices changes to what this device holds and tells the other devices.
func (a *App) eventWatch() {
	last := map[string]string{}
	for _, t := range sharedTopics {
		last[t] = a.ownState(t)
	}
	tick := time.NewTicker(eventEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-a.stopCh:
			return
		}
		a.mu.Lock()
		in := a.inSite()
		a.mu.Unlock()
		if !in {
			continue
		}
		changed := []string{}
		for _, t := range sharedTopics {
			if s := a.ownState(t); s != last[t] {
				last[t] = s
				bumpTopic(t)
				changed = append(changed, t)
			}
		}
		if len(changed) == 0 {
			continue
		}
		body, _ := json.Marshal(map[string]any{"topics": changed})
		for _, id := range a.onlinePeers() {
			go func(id string) {
				// an older version answers 404; its own pages still ask on a timer
				if resp, err := a.peerDo(id, "POST", "/api/peer/changed", bytes.NewReader(body), "", 5*time.Second); err == nil {
					resp.Body.Close()
				}
			}(id)
		}
	}
}

func (a *App) hPeerChanged(w http.ResponseWriter, r *http.Request) {
	var in struct{ Topics []string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) == nil {
		for _, t := range in.Topics {
			if contains(sharedTopics, t) {
				bumpTopic(t)
			}
		}
	}
	okJSON(w)
}

// eventBuf catches a handler's answer.
type eventBuf struct {
	h    http.Header
	body bytes.Buffer
}

func (b *eventBuf) Header() http.Header         { return b.h }
func (b *eventBuf) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *eventBuf) WriteHeader(int)             {}

// volatileKeys change by themselves and are not news: clocks and counters.
var volatileKeys = map[string]bool{"lastSeen": true, "seen": true, "left": true, "metrics": true, "metricsAt": true, "rx": true, "tx": true, "lastUsed": true, "seq": true}

func stripVolatile(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, y := range x {
			if volatileKeys[k] {
				delete(x, k)
			} else {
				x[k] = stripVolatile(y)
			}
		}
	case []any:
		for i := range x {
			x[i] = stripVolatile(x[i])
		}
	}
	return v
}

// steadyJSON is an answer without its clocks, the same text for the same content.
func steadyJSON(b []byte) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	out, _ := json.Marshal(stripVolatile(v))
	return string(out)
}

// eventSigs: one signature per topic, as this user would see it.
func (a *App) eventSigs(r *http.Request, c *Ctx) map[string]string {
	ask := func(h ctxHandler) string {
		b := &eventBuf{h: http.Header{}}
		h(b, r, c)
		return steadyJSON(b.body.Bytes())
	}
	a.mu.Lock()
	_, db := a.digestLocked()
	usb := c.U.can("remote.desktop", a.node.NodeID)
	a.mu.Unlock()
	out := map[string]string{"site": ask(a.hSite), "prompts": ask(a.hPowerPrompts)}
	if usb {
		out["usb"] = ask(a.hUsbSessions)
	}
	for _, t := range sharedTopics {
		out[t] = fmt.Sprint(topicEpoch(t))
	}
	// alerts dismissed and schedules changed are records
	out["notes"] += db
	out["activity"] += db
	return out
}

// changedTopics lists what differs from before, in a stable order.
func changedTopics(before, now map[string]string) []string {
	out := []string{}
	for t, s := range now {
		if before[t] != s {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// hEvents: GET /api/events streams {"changed":[topics]}; the first names every topic.
func (a *App) hEvents(w http.ResponseWriter, r *http.Request, c *Ctx) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	tick := time.NewTicker(eventEvery)
	defer tick.Stop()
	end := time.After(eventLife)
	last := map[string]string{}
	sent := time.Now()
	for {
		now := a.eventSigs(r, c)
		if t := changedTopics(last, now); len(t) > 0 {
			b, _ := json.Marshal(map[string]any{"changed": t})
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			fl.Flush()
			last, sent = now, time.Now()
		} else if time.Since(sent) >= time.Minute {
			if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
				return
			}
			fl.Flush()
			sent = time.Now()
		}
		select {
		case <-tick.C:
		case <-r.Context().Done():
			return
		case <-a.stopCh:
			return
		case <-end:
			return
		}
		a.mu.Lock()
		locked := a.lockedLocked() != nil
		a.mu.Unlock()
		if locked {
			return
		}
	}
}
