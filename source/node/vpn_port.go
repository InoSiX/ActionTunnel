package main

// ---------- is the VPN port open from the internet? (0.6.9) ----------
//
// VPN › Check the port, answered by the relay holder. WireGuard does not answer strangers,
// so nothing can simply knock on UDP 47112 from here. The check gathers what proves it:
//  1. the holder listens on the port;
//  2. the router forwards it to the holder (asked over UPnP);
//  3. the site's internet name points to the router's public address;
//  4. best proof: a VPN device connected recently from an address outside the home.

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// vpnEndpoints: each peer's last address and handshake, from WireGuard.
func vpnEndpoints() map[string][2]string {
	s := &vpnSrv
	s.mu.Lock()
	d := s.dev
	s.mu.Unlock()
	out := map[string][2]string{}
	if d == nil {
		return out
	}
	txt, err := d.IpcGet()
	if err != nil {
		return out
	}
	cur, ep := "", ""
	for _, ln := range strings.Split(txt, "\n") {
		k, v, _ := strings.Cut(ln, "=")
		switch k {
		case "public_key":
			cur, ep = "", ""
			if b, err := hex.DecodeString(v); err == nil {
				cur = base64.StdEncoding.EncodeToString(b)
			}
		case "endpoint":
			ep = v
		case "last_handshake_time_sec":
			if cur != "" {
				out[cur] = [2]string{ep, v}
			}
		}
	}
	return out
}

// GET /api/vpn/portcheck (on the relay holder)
func (a *App) hVPNPortCheck(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	holder := a.roleHolder("vpn") == a.node.NodeID
	me := decode[NodeRec](a.recGet("node", a.node.NodeID))
	dd := ""
	if me != nil {
		dd = a.ddnsForLocked(me)
	}
	peers := a.vpnPeersLocked(false)
	upnpOn := a.node.UPnP
	a.mu.Unlock()
	type step struct {
		Name   string `json:"name"`
		State  string `json:"state"` // ok, warn, bad
		Detail string `json:"detail"`
	}
	steps := []step{}
	if !holder {
		writeJSON(w, 200, map[string]any{"verdict": "unknown", "text": "This device is not the Cluster Master; ask the Cluster Master.", "steps": steps})
		return
	}
	vpnSrv.mu.Lock()
	listening, verr := vpnSrv.dev != nil, vpnSrv.err
	vpnSrv.mu.Unlock()
	if listening {
		steps = append(steps, step{"Listening", "ok", "WireGuard listens on UDP " + strconv.Itoa(vpnPort) + " on this device."})
	} else {
		steps = append(steps, step{"Listening", "bad", "The VPN is not running here" + map[bool]string{true: ": " + verr, false: "."}[verr != ""]})
	}
	// the router's mapping
	lanIP := ""
	if me != nil {
		for _, n := range me.Nets {
			if n.IP != "" && !strings.Contains(n.IP, ":") {
				lanIP = n.IP
				break
			}
		}
		// 0.8.2: with two addresses, the one its internet traffic leaves from is the one to forward to
		out := outboundIP()
		for _, n := range me.Nets {
			if n.IP == out {
				lanIP = out
			}
		}
	}
	mapped := false
	if e := upnpEntry(vpnPort, "UDP"); e == nil {
		st := "warn"
		d := "The router does not answer UPnP, so it cannot be asked. Make sure it forwards UDP " + strconv.Itoa(vpnPort) + " to " + lanIP + "."
		if !upnpOn {
			d = "UPnP is off for this device. Forward UDP " + strconv.Itoa(vpnPort) + " to " + lanIP + " on the router by hand."
		}
		steps = append(steps, step{"Router forwards the port", st, d})
	} else if e["error"] != "" {
		// 0.8.2: a forward set by hand on the router's own page is invisible to UPnP, so
		// "no UPnP mapping" is not proof that the port is closed (it was shown red before)
		steps = append(steps, step{"Router forwards the port", "warn", "The router reports no UPnP forwarding for UDP " + strconv.Itoa(vpnPort) + ". A forward set by hand on the router's own page does not show here; if you made one, check that it goes to " + lanIP + map[bool]string{true: ". Otherwise UPnP (on) adds it within a minute; if it never appears, forward it by hand.", false: ". Otherwise forward it on the router, or turn on UPnP (Settings › Connection)."}[upnpOn]})
	} else {
		to := e["to"]
		host, _, _ := strings.Cut(to, ":")
		if host == lanIP || host == e["thisDevice"] {
			mapped = true
			steps = append(steps, step{"Router forwards the port", "ok", "UDP " + strconv.Itoa(vpnPort) + " goes to " + to + " (this device)."})
		} else {
			steps = append(steps, step{"Router forwards the port", "bad", "UDP " + strconv.Itoa(vpnPort) + " goes to " + to + ", not to this device (" + lanIP + "). Another device or an old rule holds it."})
		}
	}
	if me != nil && me.DoubleNAT {
		steps = append(steps, step{"One router", "bad", "This device is behind two routers. The outer one must forward UDP " + strconv.Itoa(vpnPort) + " as well, or the inner one should be an access point."})
	}
	// 0.8.2: answers to the internet leave from the address the router forwards to
	if me != nil {
		live := *me
		live.OutIP = outboundIP()
		live.InIP, _, _ = inboundAddr()
		if c := splitPathConflict(&live, true); c != nil {
			steps = append(steps, step{"Answers leave by the same port", c.Level, c.Text + " " + c.Fix})
		} else if live.InIP != "" {
			steps = append(steps, step{"Answers leave by the same port", "ok", "Connections from outside arrive at " + live.InIP + " and the answers leave from it."})
		}
	}
	// the internet name
	pub := ""
	if me != nil {
		pub = me.PublicIP
	}
	if ip, err := upnpExternalIP(); err == nil && ip != "" {
		pub = ip
	}
	if dd == "" {
		steps = append(steps, step{"Internet name", "warn", "The cluster has no internet name: devices away from home use the public address " + pub + ", which can change."})
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ips, err := net.DefaultResolver.LookupHost(ctx, dd)
		cancel()
		switch {
		case err != nil:
			steps = append(steps, step{"Internet name", "bad", dd + " does not resolve: " + err.Error()})
		case pub != "" && !contains(ips, pub):
			steps = append(steps, step{"Internet name", "bad", dd + " points to " + strings.Join(ips, ", ") + ", but the router's public address is " + pub + ". The dynamic DNS is not up to date (or two devices update it)."})
		default:
			steps = append(steps, step{"Internet name", "ok", dd + " points to " + strings.Join(ips, ", ") + "."})
		}
	}
	// proof: a VPN device connected from outside
	eps := vpnEndpoints()
	best, bestAt := "", int64(0)
	for _, p := range peers {
		e, ok := eps[p.Pub]
		if !ok || e[0] == "" {
			continue
		}
		host, _, _ := net.SplitHostPort(e[0])
		at, _ := strconv.ParseInt(e[1], 10, 64)
		if host == "" || privateIP(host) || at <= bestAt {
			continue
		}
		best, bestAt = p.Name+" from "+host, at
	}
	verdict, text := "unknown", ""
	if bestAt > 0 {
		steps = append(steps, step{"Seen from outside", "ok", best + ", " + time.Since(time.Unix(bestAt, 0)).Round(time.Minute).String() + " ago."})
	} else {
		steps = append(steps, step{"Seen from outside", "warn", "No VPN device has connected from outside the home yet. To prove the port is open: switch the phone to mobile data, turn on the VPN in the app, and check again."})
	}
	bad := false
	for _, s := range steps {
		if s.State == "bad" {
			bad = true
		}
	}
	switch {
	case bestAt > 0 && time.Since(time.Unix(bestAt, 0)) < 24*time.Hour && listening:
		verdict, text = "open", "Open: a device reached the VPN from the internet."
	case bad:
		verdict, text = "closed", "Probably closed: see the red lines."
	case mapped && listening:
		verdict, text = "likely", "Probably open: the router forwards the port to this device. Not yet confirmed by a device outside the home."
	default:
		text = "Cannot tell from here: see the lines below."
	}
	writeJSON(w, 200, map[string]any{"verdict": verdict, "text": text, "steps": steps, "port": vpnPort, "publicIp": pub, "ddns": dd})
}
