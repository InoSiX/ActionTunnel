package main

// ---------- a wake-up nobody asked for ----------
//
// After a wake, a PC asks Windows what woke it. A scheduled task, a network packet that no
// Action Tunnel device sent, or a device other than the keyboard and mouse is noted in the
// power history, sent as a notification and shown in the apps until dismissed.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// wakesSent: when this device last sent a wake packet to each MAC address.
var wakesSent = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

func noteWakeSent(macs ...string) { noteWakeSentAt(time.Now(), macs...) }

func noteWakeSentAt(at time.Time, macs ...string) {
	wakesSent.Lock()
	defer wakesSent.Unlock()
	for _, m := range macs {
		if k := normMACKey(m); at.After(wakesSent.m[k]) {
			wakesSent.m[k] = at
		}
	}
}

func normMACKey(m string) string {
	return strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(m))
}

func wakeSentWithin(macs []string, d time.Duration) bool {
	wakesSent.Lock()
	defer wakesSent.Unlock()
	for _, m := range macs {
		if t, ok := wakesSent.m[normMACKey(m)]; ok && time.Since(t) <= d {
			return true
		}
	}
	return false
}

// hWakeSent (POST /api/wake/sent {id, ago}): a phone sent the wake packet itself, because no
// device answered when it was pressed. It says so once one does, so the woken PC does not
// call it a wake-up nobody asked for.
func (a *App) hWakeSent(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID  string `json:"id"`
		Ago int    `json:"ago"` // seconds since the packet went out
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	ok := c.U.can("power.wake", in.ID) && (len(c.Scope) == 0 || scopeHas(c.Scope, "power:"+in.ID))
	t := a.wakeTargetOf(in.ID)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "your account may not wake this device")
		return
	}
	if t == nil {
		fail(w, 404, "device not found")
		return
	}
	if in.Ago >= 0 && in.Ago <= 600 {
		noteWakeSentAt(time.Now().Add(-time.Duration(in.Ago)*time.Second), t.MACs...)
		a.auditLog(c, "power.wake", t.Name+" (packet sent by the phone)", true)
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

type wakeSentQuery struct {
	MACs []string `json:"macs"`
	Secs int      `json:"secs"`
}

// hPeerWakeSent: "did you send me a wake packet lately?"
func (a *App) hPeerWakeSent(w http.ResponseWriter, r *http.Request) {
	var in wakeSentQuery
	if !readJSON(w, r, &in) {
		return
	}
	writeJSON(w, 200, map[string]any{"sent": wakeSentWithin(in.MACs, time.Duration(in.Secs)*time.Second)})
}

// Windows names a task that woke the PC as 'NT TASK\Folder\Name'.
var wakeTaskName = regexp.MustCompile(`'NT TASK(\\[^']+)'`)

// unexpectedWake says what to report about a wake-up, or "" when it was expected:
// someone pressed a button or used the keyboard or mouse (which Windows often reports as
// the USB controller they hang on), Action Tunnel's own task or
// packet did it, or Windows does not know.
func unexpectedWake(lw *LastWake, askedByAT bool) string {
	if lw == nil {
		return ""
	}
	switch lw.Kind {
	case "timer":
		if strings.Contains(lw.Detail, `ActionTunnel\`) {
			return ""
		}
		if lw.Detail == "" {
			return "A scheduled task or wake timer woke it."
		}
		if m := wakeTaskName.FindStringSubmatch(lw.Detail); m != nil {
			return "The scheduled task " + m[1] + " woke it."
		}
		return "A scheduled task or wake timer woke it: " + lw.Detail
	case "wol":
		if askedByAT {
			return ""
		}
		return "A network packet woke it (" + orText(lw.Detail, "network adapter") + "), and no device of the cluster reports sending a wake packet. It may be a phone that could not report back, another Wake-on-LAN app or the router, or other network traffic if the adapter also wakes on pattern match."
	case "device":
		low := strings.ToLower(lw.Source + " " + lw.Detail)
		for _, k := range []string{"keyboard", "mouse", "power button", "lid ", "touchpad", "hid", "xhci", "usb root hub", "host controller"} {
			if strings.Contains(low, k) {
				return ""
			}
		}
		return "A device woke it: " + lw.Source + "."
	}
	return ""
}

// expectedWake words a wake-up that unexpectedWake has nothing to say about.
func expectedWake(lw *LastWake, askedByAT bool) string {
	switch {
	case lw.Kind == "timer":
		return "Action Tunnel's own wake timer woke it."
	case lw.Kind == "wol" && askedByAT:
		return "A wake packet sent through Action Tunnel woke it."
	case lw.Kind == "button":
		return "The " + strings.ToLower(lw.Source) + " woke it."
	case lw.Kind == "device":
		return "Someone at the PC woke it (" + lw.Source + ")."
	}
	return "Windows did not record what woke it."
}

func orText(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// parseWakeEvent reads the newest Power-Troubleshooter event 1 (wevtutil /f:xml), which
// names the wake timer on PCs where "powercfg /lastwake" says nothing.
func parseWakeEvent(out string, now time.Time) *LastWake {
	var ev struct {
		Data []struct {
			Name  string `xml:"Name,attr"`
			Value string `xml:",chardata"`
		} `xml:"EventData>Data"`
	}
	if err := xml.NewDecoder(strings.NewReader(out)).Decode(&ev); err != nil && err != io.EOF {
		return nil
	}
	kv := map[string]string{}
	for _, d := range ev.Data {
		kv[d.Name] = strings.TrimSpace(d.Value)
	}
	woke, err := time.Parse(time.RFC3339Nano, kv["WakeTime"])
	if err != nil || now.Sub(woke) > 10*time.Minute {
		return nil // an older wake-up
	}
	if o, c := kv["WakeTimerOwner"], kv["WakeTimerContext"]; o != "" || c != "" {
		return &LastWake{Kind: "timer", Source: "Wake timer", Detail: orText(c, o)}
	}
	return nil
}

// wakeWin boils "powercfg /lastwake" down to the lines that say something.
func wakeWin(raw string) string {
	var keep []string
	for _, l := range strings.Split(raw, "\n") {
		l = strings.TrimSpace(l)
		k, v, ok := strings.Cut(l, ":")
		if !ok || strings.TrimSpace(v) == "" || strings.HasPrefix(k, "Instance Path") {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) == 0 && strings.Contains(raw, "Wake History Count - 0") {
		return "Wake History Count - 0 (Windows recorded no wake source)"
	}
	return strings.Join(keep, "\n")
}

// reportWait: how often, and how far apart, a woken PC asks again about a wake packet. A
// phone that sent it itself can only say so once a device answers it, which may be this one.
const reportTries, reportWait = 6, 20 * time.Second

// noteWake runs after a resume. It waits for the network, then decides what to say.
func (a *App) noteWake(gap time.Duration) {
	if gap < time.Minute {
		return
	}
	start := time.Now()
	time.Sleep(25 * time.Second)
	lw := osWakeCause()
	if lw == nil {
		return
	}
	asked := false
	if lw.Kind == "wol" {
		for i := 0; !asked && i < reportTries; i++ {
			if i > 0 {
				time.Sleep(reportWait)
			}
			asked = a.askedToWake(int(time.Since(start).Seconds()) + 120)
		}
	}
	why, win := unexpectedWake(lw, asked), wakeWin(lw.Raw)
	a.setLastWake(PowerLogEntry{T: start.Unix(), Msg: orText(why, expectedWake(lw, asked)), Win: win})
	if why == "" {
		return
	}
	a.logPower(PowerLogEntry{T: start.Unix(), Action: "wake", Result: "woke", Msg: why, Win: win})
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	body := why
	if win != "" {
		body += " powercfg /lastwake: " + strings.ReplaceAll(win, "\n", "; ")
	}
	a.raise("unexpected_wake", "", name+" woke up by itself", body, "warning")
	// whoever sits down at it finds the message in Windows' notification list; clicking it
	// opens the list of what can wake this PC
	if a.helper.connected() {
		a.mu.Lock()
		page := "tools/wol?node=" + url.QueryEscape(a.node.NodeID) + "&at=wake"
		a.mu.Unlock()
		text := cut("This PC woke up by itself. "+why, 180) + " Click to see what can wake it."
		a.helper.add(HelperCmd{Type: "toast", Text: text, Action: page})
	}
}

// askedToWake: did any device of the cluster send this one a wake packet lately?
func (a *App) askedToWake(secs int) bool {
	a.mu.Lock()
	t := a.wakeTargetOf(a.node.NodeID)
	a.mu.Unlock()
	if t == nil {
		return false
	}
	if wakeSentWithin(t.MACs, time.Duration(secs)*time.Second) {
		return true
	}
	b, _ := json.Marshal(wakeSentQuery{MACs: t.MACs, Secs: secs})
	a.mu.Lock()
	ids := []string{}
	for _, r := range a.recList("node") {
		if r.ID != a.node.NodeID {
			ids = append(ids, r.ID)
		}
	}
	a.mu.Unlock()
	res := make(chan bool, len(ids))
	for _, id := range ids {
		go func(id string) {
			var out struct{ Sent bool }
			if resp, err := a.peerDo(id, "POST", "/api/peer/wakesent", bytes.NewReader(b), "", 8*time.Second); err == nil {
				json.NewDecoder(resp.Body).Decode(&out)
				resp.Body.Close()
			}
			res <- out.Sent
		}(id)
	}
	yes := false
	for range ids {
		yes = <-res || yes
	}
	return yes
}
