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

func noteWakeSent(macs ...string) {
	wakesSent.Lock()
	defer wakesSent.Unlock()
	for _, m := range macs {
		wakesSent.m[normMACKey(m)] = time.Now()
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
		return "A network packet that Action Tunnel did not send woke it (" + orText(lw.Detail, "network adapter") + ")."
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
		asked = a.askedToWake(int(time.Since(start).Seconds()) + 120)
	}
	why := unexpectedWake(lw, asked)
	if why == "" {
		return
	}
	a.logPower(PowerLogEntry{T: start.Unix(), Action: "wake", Result: "woke", Msg: why})
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	a.raise("unexpected_wake", "", name+" woke up by itself", why, "warning")
	// whoever sits down at it finds the message in Windows' notification list; clicking it
	// after a scheduled task opens where that task is changed or disabled
	if a.helper.connected() {
		text, page := "This PC woke up by itself. "+why, ""
		if lw.Kind == "timer" {
			a.mu.Lock()
			page = "tools/wol?node=" + url.QueryEscape(a.node.NodeID) + "&at=wake"
			a.mu.Unlock()
			text = cut(text, 190) + " Click to change or disable it."
		}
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
