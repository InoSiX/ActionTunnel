package main

// ---------- Interactive human check relay for website backups ----------
//
// When a website shows a "prove you are human" check during a backup, the challenged browser
// tab is exposed to the user who requested the backup (via GET/POST /api/websites/human,
// proxied to the downloading node via X-AT-Node / ?node=). The requester sees a live view of
// the tab and can click, scroll, type, or reload it directly inside Action Tunnel — even when
// the backup is running on another PC or a headless Linux/service node.
//
// Nothing here solves, clicks, or bypasses the check automatically: all actions come strictly
// from the authenticated requesting user.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type humanCheck struct {
	tab      *cdpTab
	owner    string
	url      string
	nodeName string

	mu      sync.Mutex
	active  bool
	passed  bool
	cont    bool // the person pressed "Save this page" (1.0.3)
	endedAt time.Time
	frame   string // data:image/jpeg;base64,...
	frameAt time.Time
	vw, vh  float64
}

var (
	humanChecksMu sync.Mutex
	humanChecks   = map[string]*humanCheck{}
)

func registerHumanCheck(jobID, owner string, tab *cdpTab, u *url.URL, nodeName string) {
	if jobID == "" {
		return
	}
	now := time.Now()
	humanChecksMu.Lock()
	for id, hc := range humanChecks {
		hc.mu.Lock()
		expired := !hc.active && !hc.endedAt.IsZero() && now.Sub(hc.endedAt) > 2*time.Minute
		hc.mu.Unlock()
		if expired {
			delete(humanChecks, id)
		}
	}
	humanChecks[jobID] = &humanCheck{
		tab:      tab,
		owner:    owner,
		url:      u.String(),
		nodeName: nodeName,
		active:   true,
		vw:       1280,
		vh:       900,
	}
	humanChecksMu.Unlock()
}

func finishHumanCheck(jobID string, passed bool) {
	if jobID == "" {
		return
	}
	humanChecksMu.Lock()
	hc := humanChecks[jobID]
	humanChecksMu.Unlock()
	if hc == nil {
		return
	}
	hc.mu.Lock()
	hc.active = false
	hc.passed = passed
	hc.endedAt = time.Now()
	hc.tab = nil
	hc.mu.Unlock()
	// the requester's window reads the result for a little while, then the record goes
	time.AfterFunc(2*time.Minute+time.Second, func() {
		humanChecksMu.Lock()
		if humanChecks[jobID] == hc {
			delete(humanChecks, jobID)
		}
		humanChecksMu.Unlock()
	})
}

// humanContinued: the person said the page is as it should be saved.
func humanContinued(jobID string) bool {
	hc := getHumanCheck(jobID)
	if hc == nil {
		return false
	}
	hc.mu.Lock()
	defer hc.mu.Unlock()
	return hc.cont
}

func getHumanCheck(jobID string) *humanCheck {
	humanChecksMu.Lock()
	hc := humanChecks[jobID]
	humanChecksMu.Unlock()
	return hc
}

func (a *App) humanCheckAuth(c *Ctx, hc *humanCheck, jobID string) (int, string) {
	owner := hc.owner
	if owner == "" && a.jobs != nil {
		if j := a.jobs.get(jobID); j != nil {
			owner = j.Owner
		}
	}
	if owner != "" && owner != c.Name && !c.U.Master && !c.U.can("users.manage", "*") {
		return 403, "this is someone else's website backup"
	}
	return 0, ""
}

func (hc *humanCheck) tabAndSize(ctx context.Context) (*cdpTab, float64, float64) {
	hc.mu.Lock()
	tab, vw, vh := hc.tab, hc.vw, hc.vh
	hc.mu.Unlock()
	if tab == nil {
		return nil, vw, vh
	}
	var m struct {
		CSSLayoutViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"cssLayoutViewport"`
		LayoutViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"layoutViewport"`
	}
	if tab.b.call(ctx, tab.session, "Page.getLayoutMetrics", nil, &m) == nil {
		w, h := m.CSSLayoutViewport.ClientWidth, m.CSSLayoutViewport.ClientHeight
		if w <= 0 || h <= 0 {
			w, h = m.LayoutViewport.ClientWidth, m.LayoutViewport.ClientHeight
		}
		if w > 0 && h > 0 {
			hc.mu.Lock()
			hc.vw, hc.vh = w, h
			hc.mu.Unlock()
			vw, vh = w, h
		}
	}
	return tab, vw, vh
}

func (hc *humanCheck) capture(ctx context.Context) (string, float64, float64, error) {
	hc.mu.Lock()
	if hc.tab == nil {
		vw, vh := hc.vw, hc.vh
		hc.mu.Unlock()
		return "", vw, vh, nil
	}
	if hc.frame != "" && time.Since(hc.frameAt) < 250*time.Millisecond {
		f, vw, vh := hc.frame, hc.vw, hc.vh
		hc.mu.Unlock()
		return f, vw, vh, nil
	}
	hc.mu.Unlock()

	tab, vw, vh := hc.tabAndSize(ctx)
	if tab == nil {
		return "", vw, vh, nil
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := tab.b.call(ctx, tab.session, "Page.captureScreenshot", map[string]any{
		"format":  "jpeg",
		"quality": 68,
	}, &shot); err != nil {
		return "", vw, vh, err
	}
	dataURL := "data:image/jpeg;base64," + shot.Data
	hc.mu.Lock()
	hc.frame = dataURL
	hc.frameAt = time.Now()
	hc.mu.Unlock()
	return dataURL, vw, vh, nil
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (hc *humanCheck) invalidateFrame() {
	hc.mu.Lock()
	hc.frameAt = time.Time{}
	hc.mu.Unlock()
}

// GET /api/websites/human?id=<jobID>
func (a *App) hWebHumanState(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if id == "" {
		fail(w, 400, "missing job id")
		return
	}
	hc := getHumanCheck(id)
	if hc == nil {
		// Check whether the job exists and simply isn't waiting anymore.
		if a.jobs != nil {
			if j := a.jobs.get(id); j != nil {
				if j.Owner != c.Name && !c.U.Master && !c.U.can("users.manage", "*") {
					fail(w, 403, "this is someone else's website backup")
					return
				}
				// no record (the device restarted, or it was cleared): passed only if the job got past it
				writeJSON(w, 200, map[string]any{"active": false, "passed": j.Status == "running" || j.Status == "done"})
				return
			}
		}
		fail(w, 404, "human check not found")
		return
	}
	if code, msg := a.humanCheckAuth(c, hc, id); code != 0 {
		fail(w, code, msg)
		return
	}
	hc.mu.Lock()
	active, passed, u, nn := hc.active, hc.passed, hc.url, hc.nodeName
	hc.mu.Unlock()
	if !active {
		writeJSON(w, 200, map[string]any{"active": false, "passed": passed, "url": u, "nodeName": nn})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	frame, vw, vh, err := hc.capture(ctx)
	if err != nil {
		// Tab may have just closed or navigated; report non-fatal error so client retries.
		writeJSON(w, 200, map[string]any{"active": true, "url": u, "nodeName": nn, "width": vw, "height": vh, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"active":   true,
		"url":      u,
		"nodeName": nn,
		"width":    vw,
		"height":   vh,
		"frame":    frame,
	})
}

// POST /api/websites/human
func (a *App) hWebHumanAct(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID         string  `json:"id"`
		Action     string  `json:"action"` // click, wheel, key, text, reload, continue
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		DX         float64 `json:"dx"`
		DY         float64 `json:"dy"`
		Button     string  `json:"button"`
		ClickCount int     `json:"clickCount"`
		Key        string  `json:"key"`
		Code       string  `json:"code"`
		Text       string  `json:"text"`
		VK         int     `json:"vk"`
	}
	if !readJSON(w, r, &in) || in.ID == "" {
		return
	}
	hc := getHumanCheck(in.ID)
	if hc == nil {
		fail(w, 404, "human check is no longer active")
		return
	}
	if code, msg := a.humanCheckAuth(c, hc, in.ID); code != 0 {
		fail(w, code, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tab, vw, vh := hc.tabAndSize(ctx)
	if tab == nil {
		fail(w, 409, "human check is no longer active")
		return
	}
	switch in.Action {
	case "continue":
		hc.mu.Lock()
		hc.cont = true
		hc.mu.Unlock()
	case "click":
		px, py := clamp01(in.X)*vw, clamp01(in.Y)*vh
		btn := "left"
		switch in.Button {
		case "right", "middle":
			btn = in.Button
		}
		cc := in.ClickCount
		if cc < 1 || cc > 3 {
			cc = 1
		}
		if err := tab.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseMoved", "x": px, "y": py,
		}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
		if err := tab.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{
			"type": "mousePressed", "x": px, "y": py, "button": btn, "clickCount": cc,
		}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
		if err := tab.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseReleased", "x": px, "y": py, "button": btn, "clickCount": cc,
		}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
	case "wheel":
		px, py := clamp01(in.X)*vw, clamp01(in.Y)*vh
		dx, dy := in.DX, in.DY
		if dx > 2000 {
			dx = 2000
		} else if dx < -2000 {
			dx = -2000
		}
		if dy > 2000 {
			dy = 2000
		} else if dy < -2000 {
			dy = -2000
		}
		if err := tab.b.call(ctx, tab.session, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseWheel", "x": px, "y": py, "deltaX": dx, "deltaY": dy,
		}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
	case "key":
		if in.Key == "" && in.Text == "" {
			fail(w, 400, "missing key")
			return
		}
		p := map[string]any{"type": "keyDown", "key": in.Key}
		if in.Code != "" {
			p["code"] = in.Code
		}
		if in.Text != "" {
			p["text"] = in.Text
		}
		if in.VK > 0 {
			p["windowsVirtualKeyCode"] = in.VK
		}
		if err := tab.b.call(ctx, tab.session, "Input.dispatchKeyEvent", p, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
		up := map[string]any{"type": "keyUp", "key": in.Key}
		if in.Code != "" {
			up["code"] = in.Code
		}
		if in.VK > 0 {
			up["windowsVirtualKeyCode"] = in.VK
		}
		tab.b.call(ctx, tab.session, "Input.dispatchKeyEvent", up, nil)
	case "text":
		if rs := []rune(in.Text); len(rs) > 256 {
			in.Text = string(rs[:256])
		}
		if err := tab.b.call(ctx, tab.session, "Input.insertText", map[string]any{"text": in.Text}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
	case "reload":
		if err := tab.b.call(ctx, tab.session, "Page.reload", map[string]any{"ignoreCache": false}, nil); err != nil {
			fail(w, 502, err.Error())
			return
		}
	default:
		fail(w, 400, fmt.Sprintf("unknown action %q", in.Action))
		return
	}
	hc.invalidateFrame()
	okJSON(w)
}
