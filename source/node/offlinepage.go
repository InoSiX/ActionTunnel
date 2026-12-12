package main

// 0.9.2: a page for a device that is off or asleep. A web page opened through the front
// door (/plex, /dsm, ...) or through a device's web interface relay used to answer with
// a bare "could not reach 192.168.24.50:32400: dial tcp ... i/o timeout". A browser
// opening the page now gets a page that names the device, says whether it is asleep,
// shut down or restarting, offers Wake on LAN when the device can be woken and the
// account may wake it, and tries again by itself. Scripts still get the plain 502.

import (
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type downDev struct {
	ID, Name string
	State    string // "" on, sleep, shutdown, restart, stopped, unknown; "?" a wake-only device
	CanWake  bool   // a MAC address is known and wake-on-LAN is not turned off
}

// deviceAt: the device of the cluster (or a wake-only device) at host, nil when none.
func (a *App) deviceAt(host string) *downDev {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "" {
		return nil
	}
	short := ""
	if net.ParseIP(h) == nil {
		short, _, _ = strings.Cut(h, ".")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.recList("node") {
		n := decode[NodeRec](r)
		if n == nil || !nodeAt(n, h, short) {
			continue
		}
		d := &downDev{ID: r.ID, Name: n.Name}
		if r.ID != a.node.NodeID {
			d.State = a.offStateIf(r.ID)
		}
		if t := a.wakeTargetOf(r.ID); t != nil && len(t.MACs) > 0 && !n.NoWake {
			d.CanWake = true
		}
		return d
	}
	for _, r := range a.recList("wakedev") {
		wd := decode[WakeDevRec](r)
		if wd == nil {
			continue
		}
		if strings.EqualFold(wd.IP, h) || (short != "" && strings.EqualFold(wd.Name, short)) {
			return &downDev{ID: r.ID, Name: wd.Name, State: "?", CanWake: wd.MAC != ""}
		}
	}
	return nil
}

func nodeAt(n *NodeRec, h, short string) bool {
	if short != "" && strings.EqualFold(n.Name, short) {
		return true
	}
	for _, x := range n.Nets {
		if x.IP != "" && strings.EqualFold(x.IP, h) {
			return true
		}
	}
	for _, ip := range n.ListenIPs {
		if strings.EqualFold(ip, h) {
			return true
		}
	}
	if n.WebUI != "" {
		if u, err := url.Parse(normalizeURL(n.WebUI)); err == nil && strings.EqualFold(u.Hostname(), h) {
			return true
		}
	}
	return false
}

func urlHostPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	if u.Scheme == "http" {
		return net.JoinHostPort(u.Hostname(), "80")
	}
	return net.JoinHostPort(u.Hostname(), "443")
}

// knownDown: the target's device is known to be off or asleep and does not answer
// either, so the page shows at once instead of after a 30-second connect timeout.
func (a *App) knownDown(target *url.URL) bool {
	d := a.deviceAt(target.Hostname())
	if d == nil || d.State == "" || d.State == "?" {
		return false
	}
	c, err := net.DialTimeout("tcp", urlHostPort(target), 2500*time.Millisecond)
	if err != nil {
		return true
	}
	c.Close()
	return false
}

func (a *App) mayWake(user, id string) bool {
	if user == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.userRec(user).can("power.wake", id)
}

var downTmpl = template.Must(template.New("down").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><title>{{.Title}}</title>
<style>
:root{color-scheme:light dark;--bg:#f3f5f8;--card:#fff;--fg:#1d2330;--mute:#5d6678;--acc:#2f6fed;--line:#dfe3ea}
@media(prefers-color-scheme:dark){:root{--bg:#14171d;--card:#1d222b;--fg:#e6e9ef;--mute:#9aa3b2;--acc:#5b8dff;--line:#2c3340}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--fg);font:15px/1.5 "Segoe UI",system-ui,-apple-system,Roboto,sans-serif;padding:20px}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;max-width:460px;width:100%;padding:28px 28px 22px;box-shadow:0 8px 30px rgba(0,0,0,.12)}
.st{display:inline-flex;align-items:center;gap:8px;font-size:13px;font-weight:600;letter-spacing:.02em;text-transform:uppercase;color:var(--mute)}
.dot{width:10px;height:10px;border-radius:50%;background:{{.Color}}}
h1{font-size:22px;margin:8px 0 10px;line-height:1.25}p{margin:0 0 12px;color:var(--mute)}
.row{display:flex;gap:10px;flex-wrap:wrap;margin-top:18px}
button{font:inherit;border-radius:8px;padding:9px 16px;cursor:pointer;border:1px solid var(--line);background:transparent;color:var(--fg)}
button.pri{background:var(--acc);border-color:var(--acc);color:#fff}button:disabled{opacity:.6;cursor:default}
#msg{margin-top:14px;font-size:14px;color:var(--fg)}#msg:empty{display:none}
details{margin-top:16px;font-size:12px;color:var(--mute)}code{word-break:break-all}
.foot{margin-top:18px;font-size:12px;color:var(--mute)}
</style></head><body><div class="card">
<div class="st"><span class="dot"></span>{{.Badge}}</div>
<h1>{{.Head}}</h1>
<p>{{.Text}}</p>
{{if .WakeNote}}<p>{{.WakeNote}}</p>{{end}}
<div class="row">
{{if .Wake}}<button class="pri" id="wake">Wake {{.Name}}</button>{{end}}
<button id="again"{{if not .Wake}} class="pri"{{end}}>Try again</button>
</div>
<div id="msg"></div>
<div class="foot" id="auto"></div>
{{if .Err}}<details><summary>Details</summary><code>{{.Err}}</code></details>{{end}}
</div>
<script>
(function(){
var key="atWake:"+{{.Key}}, every={{.Every}}, left=every, msg=document.getElementById("msg"), auto=document.getElementById("auto");
function ago(){var t=+sessionStorage.getItem(key)||0;if(!t||Date.now()-t>300000)return;var s=Math.round((Date.now()-t)/1000);
msg.textContent="A wake signal was sent "+(s<5?"just now":s+" seconds ago")+". Waking up usually takes under a minute, and this page opens by itself once the device answers.";every=10;}
ago();left=every;
function tick(){auto.textContent="Trying again in "+left+" s.";if(--left<0)location.reload();}
tick();setInterval(tick,1000);
document.getElementById("again").onclick=function(){location.reload();};
var b=document.getElementById("wake");
if(b)b.onclick=function(){b.disabled=true;msg.textContent="Sending the wake signal...";
fetch({{.WakeURL}},{method:"POST",credentials:"same-origin",headers:{"Content-Type":"application/json"},body:JSON.stringify({name:{{.Key}}})})
.then(function(r){return r.json().then(function(j){if(!r.ok)throw new Error(j.error||("error "+r.status));return j;});})
.then(function(j){sessionStorage.setItem(key,Date.now());ago();left=every;
if(j.senders&&j.senders.length)msg.textContent+=" Sent by "+j.senders.join(", ")+".";b.disabled=false;})
.catch(function(e){msg.textContent="Could not wake it: "+e.message;b.disabled=false;});};
})();
</script></body></html>`))

// downPage answers a request for a page whose device did not answer. key names the page
// (the front door's name, or the relay's target) for the wake call and the page's memory
// of it; user is the signed-in account ("" when not known).
func (a *App) downPage(w http.ResponseWriter, r *http.Request, target *url.URL, err error, title, key, user string) {
	hp := urlHostPort(target)
	if !(r.Method == http.MethodGet || r.Method == http.MethodHead) || !fdNavigation(r) {
		msg := "Action Tunnel could not reach " + target.Host
		if err != nil {
			msg += ": " + err.Error()
		}
		http.Error(w, msg, http.StatusBadGateway)
		return
	}
	d := a.deviceAt(target.Hostname())
	if title == "" {
		title = hp
	}
	v := map[string]any{"Title": title + " is not available", "Key": key, "WakeURL": "/__at/wake", "Every": 30,
		"Color": "#8a93a3", "Name": "", "Wake": false, "WakeNote": ""}
	if err != nil {
		v["Err"] = err.Error()
	}
	page := "“" + title + "”"
	if d == nil {
		v["Badge"], v["Head"] = "Not answering", "Nothing answers at "+hp
		v["Text"] = "The device behind " + page + " may be off, asleep or off the network. Action Tunnel does not know this device, so it cannot wake it from here."
	} else {
		v["Name"] = d.Name
		switch d.State {
		case "":
			v["Badge"], v["Color"], v["Head"] = "Device on, page not answering", "#e0a526", page+" is not answering"
			v["Text"] = d.Name + " is on, but nothing answers at " + hp + ". The program behind this page may be stopped or still starting."
		case "sleep":
			v["Badge"], v["Color"], v["Head"] = "Asleep", "#6c7bd9", d.Name+" is asleep"
			v["Text"] = d.Name + " went to sleep, so " + page + " cannot open right now."
		case "shutdown":
			v["Badge"], v["Color"], v["Head"] = "Shut down", "#d9534f", d.Name+" is shut down"
			v["Text"] = d.Name + " was shut down, so " + page + " cannot open right now."
		case "restart":
			v["Badge"], v["Color"], v["Head"] = "Restarting", "#e0a526", d.Name+" is restarting"
			v["Text"] = page + " opens again once " + d.Name + " is back. This page tries again by itself."
			v["Every"] = 10
		case "stopped":
			v["Badge"], v["Color"], v["Head"] = "Offline", "#d9534f", d.Name+" is offline"
			v["Text"] = "Action Tunnel was stopped on " + d.Name + ", and " + page + " does not answer either."
		case "?":
			v["Badge"], v["Head"] = "Not answering", d.Name+" is not answering"
			v["Text"] = d.Name + " may be off or asleep, so " + page + " cannot open right now."
		default:
			v["Badge"], v["Color"], v["Head"] = "Offline", "#d9534f", d.Name+" is offline"
			v["Text"] = d.Name + " stopped answering without saying why: it may be off, asleep or off the network."
		}
		if d.State != "" && d.State != "restart" {
			switch {
			case !d.CanWake:
				v["WakeNote"] = "It cannot be woken from here: no network adapter is known for it, or wake-on-LAN is turned off for it."
			case !a.mayWake(user, d.ID):
				v["WakeNote"] = "Your account may not wake it. Someone who may can wake it from Action Tunnel."
			default:
				v["Wake"] = true
			}
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'")
	h.Del("Content-Length")
	h.Set("Retry-After", "30")
	w.WriteHeader(http.StatusServiceUnavailable)
	if r.Method == http.MethodHead {
		return
	}
	downTmpl.Execute(w, v)
}

// downWake: the page's Wake button. The device is the one at host; the account must be
// allowed to wake it, and the request must come from the page itself.
func (a *App) downWake(w http.ResponseWriter, r *http.Request, host, user string) {
	if r.Method != http.MethodPost {
		fail(w, 405, "POST only")
		return
	}
	if !sameOrigin(r) {
		fail(w, 403, "this request did not come from Action Tunnel's page")
		return
	}
	d := a.deviceAt(host)
	if d == nil {
		fail(w, 404, "Action Tunnel does not know the device at "+host)
		return
	}
	if !d.CanWake {
		fail(w, 409, d.Name+" cannot be woken: no network adapter is known for it, or wake-on-LAN is turned off for it")
		return
	}
	if !a.mayWake(user, d.ID) {
		fail(w, 403, "your account may not wake "+d.Name)
		return
	}
	a.mu.Lock()
	u := a.userRec(user)
	me := a.node.Name
	a.mu.Unlock()
	c := &Ctx{U: u, Name: user, IP: clientIP(r)}
	senders, err := a.wakeNode(d.ID)
	a.auditLog(c, "power.wake", d.Name, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.trackWake(d.ID, user+" through "+me)
	writeJSON(w, 200, map[string]any{"ok": true, "senders": senders})
}

// sameOrigin: a script of a page of this address (fetch sends Origin on POST).
func sameOrigin(r *http.Request) bool {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// fdWake: POST /__at/wake on the front door, {"name": the page's name}.
func (a *App) fdWake(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, 400, "bad request")
		return
	}
	p := a.frontDoorCfg().path(strings.ToLower(in.Name))
	if p == nil {
		fail(w, 404, "no page by that name")
		return
	}
	user, code, msg := a.fdSignedIn(r, p)
	if code != 0 {
		fail(w, code, msg)
		return
	}
	t, err := url.Parse(normalizeURL(p.Target))
	if err != nil {
		fail(w, 400, "this page's address is not valid")
		return
	}
	a.downWake(w, r, t.Hostname(), user)
}
