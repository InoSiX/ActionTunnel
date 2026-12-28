package main

// ---------- the site's network map (0.6.5) ----------
//
// GET /api/netmap describes the site's encrypted network, not the plain internet
// connection of each device: where an app away from home enters the site (the site
// address, forwarded by the router to the relay holder), which devices the relay
// holder passes commands on to, which devices take commands straight on their own
// port, the VPN the relay holder serves (and the 100.88.x.x addresses it hands out),
// and where every phone is attached right now. Each link says whether it works and,
// when not, why and how to fix it. Each device has its command path from away and
// from home, hop by hop.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type mapNode struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Kind   string    `json:"kind"`  // entry, node, agent, laptop, phone, vpn
	Group  string    `json:"group"` // away, entry, home
	OS     string    `json:"os,omitempty"`
	Online bool      `json:"online"`
	Seen   bool      `json:"seen,omitempty"` // heard from lately but does not answer: on, not asleep
	Asleep bool      `json:"asleep,omitempty"` // 0.9.3: said it was going to sleep (drawn with "zzz")
	Relay  bool      `json:"relay,omitempty"`
	Addr   string    `json:"addr,omitempty"`
	VPNIP  string    `json:"vpnIp,omitempty"`
	Reach  string    `json:"reach,omitempty"` // holder, relay, direct, own, home, none
	Roles  []string  `json:"roles,omitempty"`
	Issues []string  `json:"issues,omitempty"`
	Paths  []mapPath `json:"paths,omitempty"`
}

type mapLink struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`  // entry, relay, direct, vpn, app, lan
	State string `json:"state"` // ok, warn, bad, off
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"` // what travels over it
	Issue string `json:"issue,omitempty"`
	Fix   string `json:"fix,omitempty"`
	// Tunnel: the traffic on this line travels inside the site's WireGuard VPN (0.6.6)
	Tunnel bool `json:"tunnel,omitempty"`
}

// mapPath: how a command reaches a device, as the hops a picture can draw.
type mapPath struct {
	From  string   `json:"from"` // "away" or "home"
	Hops  []string `json:"hops"` // node ids, from where a command enters the site
	Text  string   `json:"text"`
	State string   `json:"state"`
	Fix   string   `json:"fix,omitempty"`
}

// vpnView: the relay holder's WireGuard endpoint, as seen by the holder.
type vpnView struct {
	Running    bool             `json:"running"`
	Err        string           `json:"err,omitempty"`
	Handshakes map[string]int64 `json:"handshakes"`
}

func localVPNView() vpnView {
	v := vpnView{Handshakes: vpnHandshakes()}
	vpnSrv.mu.Lock()
	v.Running, v.Err = vpnSrv.dev != nil, vpnSrv.err
	vpnSrv.mu.Unlock()
	return v
}

// hPeerVPNState: the holder's VPN state for a map drawn on another device.
func (a *App) hPeerVPNState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, localVPNView())
}

func (a *App) holderVPNView(holder string) (vpnView, bool) {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if holder == self {
		return localVPNView(), true
	}
	resp, err := a.peerDo(holder, "GET", "/api/peer/vpnstate", nil, "", 4*time.Second)
	if err != nil {
		return vpnView{}, false
	}
	defer resp.Body.Close()
	var v vpnView
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&v) != nil {
		return vpnView{}, false
	}
	return v, true
}

func (a *App) hNetMap(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	holder := a.relayHolder()
	a.mu.Unlock()
	vv, vok := a.holderVPNView(holder)
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	hrec := decode[NodeRec](a.recGet("node", holder))
	hname := nameOrID(nil, holder, a)
	site := st.DDNS
	if site == "" && hrec != nil {
		site = hrec.DDNS
	}
	pub := ""
	hport := 0
	if hrec != nil {
		pub, hport = hrec.PublicIP, hrec.outsidePort()
	}
	entryAddr := site
	if entryAddr == "" {
		entryAddr = pub
	}

	// ---- where apps away from home come in: the site address, forwarded to the holder
	entry := mapNode{ID: "entry", Name: "Cluster address", Kind: "entry", Group: "entry", Online: entryAddr != "", Addr: entryAddr}
	el := mapLink{From: "entry", To: holder, Kind: "entry", State: "ok", Label: "TCP " + strconv.Itoa(hport) + " · VPN " + strconv.Itoa(vpnPort),
		Text: "The router passes the cluster's ports to " + hname + ": TCP " + strconv.Itoa(hport) + " for commands (TLS, pinned certificate) and " + strconv.Itoa(vpnPort) + " (UDP and TCP) for the VPN (WireGuard)."}
	switch {
	case entryAddr == "":
		el.State, el.Issue, el.Fix = "bad", "The cluster has no internet address yet, so apps away from home cannot find it.", "Set the cluster's internet name in Settings › Cluster › Connection, or let "+hname+" find its public address (UPnP on the router)."
	case hrec != nil && hrec.DoubleNAT:
		el.State, el.Issue, el.Fix = "bad", hname+" is behind two routers (double NAT): the outer router does not pass the ports on.", "Forward TCP "+strconv.Itoa(hport)+" and UDP "+strconv.Itoa(vpnPort)+" on the outer router to the inner router, or put the inner router in access-point mode."
	case hrec != nil && hrec.UPnP != "" && hrec.UPnP != "ok":
		el.State, el.Issue, el.Fix = "bad", "The router refused to open the port for "+hname+": "+hrec.UPnP, "Turn UPnP on in the router, or forward TCP "+strconv.Itoa(hport)+" and UDP "+strconv.Itoa(vpnPort)+" to "+firstLANIP(hrec)+" by hand."
	case hrec != nil && hrec.UPnP == "":
		el.State, el.Issue, el.Fix = "warn", "Port mapping is off on "+hname+", so the router must forward the ports by hand. Action Tunnel cannot confirm that it does.", "Forward TCP "+strconv.Itoa(hport)+" and UDP "+strconv.Itoa(vpnPort)+" to "+firstLANIP(hrec)+", or turn on Open the port automatically on "+hname+"."
	}
	if site == "" && pub != "" {
		entry.Issues = append(entry.Issues, "No internet name: apps use the public address "+pub+", which can change. Set one in Settings › Cluster › Connection.")
	}
	if el.Issue != "" {
		entry.Issues = append(entry.Issues, el.Issue)
	}
	// each device is drawn once, with the one way it is reached right now (0.6.6)
	nodes := []mapNode{entry}
	links := []mapLink{el}

	// ---- the VPN the holder serves
	vpnOff := st.VPNOff
	peers := a.vpnPeersLocked(false)
	vpnRole := ""
	switch {
	case vpnOff:
		vpnRole = "VPN turned off for the cluster"
	case !vok:
		vpnRole = "VPN server (state unknown: " + hname + " did not answer)"
	case vv.Running:
		vpnRole = "VPN server: hands out 100.88.x.x addresses (" + strconv.Itoa(len(peers)) + " registered)"
	default:
		vpnRole = "VPN server not running" + map[bool]string{true: ": " + vv.Err, false: ""}[vv.Err != ""]
	}

	// ---- devices
	recs := map[string]*NodeRec{}
	ids := []string{}
	for _, rr := range a.recList("node") {
		if n := decode[NodeRec](rr); n != nil {
			recs[rr.ID] = n
			ids = append(ids, rr.ID)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] == holder && ids[j] != holder })
	holderOK := a.isOnline(holder)
	for _, id := range ids {
		n := recs[id]
		home := a.atHomeLocked(n)
		on := a.isOnline(id)
		deaf := !on && a.notAnswering(id) && a.heardLately(id)
		kind := n.Kind
		if n.Laptop {
			kind = "laptop"
		}
		m := mapNode{ID: id, Name: n.Name, Kind: kind, Group: map[bool]string{true: "home", false: "away"}[home], OS: n.OS, Online: on, Seen: deaf, Relay: id == holder,
			Addr: a.mapAddrLocked(n, hrec), Asleep: !on && !deaf && a.offStateLocked(id) == "sleep"}
		if m.Addr != "" {
			m.Addr += ":" + strconv.Itoa(n.Port)
		}
		switch {
		case deaf:
			m.Issues = append(m.Issues, "On, but does not accept connections on port "+strconv.Itoa(n.Port)+" at "+orNone(lanIPs(n))+" (a firewall or antivirus, or a VPN on it blocks the home network).")
		case m.Asleep:
			m.Issues = append(m.Issues, "Asleep. Commands wait while "+hname+" wakes it (Wake-on-LAN).")
		case !on:
			m.Issues = append(m.Issues, "Asleep or off. Commands wait while "+hname+" wakes it (Wake-on-LAN).")
		}
		if n.Mode == "vpn" && len(n.ListenIPs) > 0 && !anyIn(n.ListenIPs, lanIPs(n)) {
			m.Issues = append(m.Issues, "Listens only on "+strings.Join(n.ListenIPs, ", ")+": no home-network adapter, so "+hname+" cannot pass commands to it. Tick its home-network adapter in Settings › Connection.")
		}
		direct := n.Mode == "direct" && n.UPnP == "ok" && !n.DoubleNAT
		lanIP := orNone(lanIPs(n))
		if len(lanIPs(n)) > 0 {
			lanIP = a.mapAddrLocked(n, hrec)
		}
		devState := "ok"
		if deaf {
			devState = "bad"
		} else if !on {
			devState = "warn"
		}

		if id == holder {
			m.Reach = "holder"
			m.Roles = append(m.Roles, "Cluster Master: every app away from home comes in here")
			if vpnRole != "" {
				m.Roles = append(m.Roles, vpnRole)
			}
			if st.DDNSProv != "" {
				m.Roles = append(m.Roles, "Keeps the cluster's internet name up to date ("+st.DDNSProv+")")
			}
			m.Paths = append(m.Paths,
				mapPath{From: "away", Hops: []string{"entry", id}, Text: "App → cluster address " + orDefault(entryAddr, "(none)") + " → router → " + n.Name + ". Commands to " + n.Name + " stop here.", State: worst(el.State, devState), Fix: el.Fix},
				mapPath{From: "home", Hops: []string{id}, Text: "App on the home Wi-Fi → " + n.Name + " at " + lanIP + " directly.", State: devState})
			nodes = append(nodes, m)
			continue
		}

		// holder → device: how commands from away reach it
		rl := mapLink{From: holder, To: id, Kind: "relay", State: devState, Label: "relays",
			Text: hname + " passes commands on to " + n.Name + " over the home network (TLS, pinned certificate, signed by the cluster)."}
		switch {
		case !home:
			rl.State, rl.Issue = "bad", n.Name+" is away from home: "+hname+" cannot reach it over the home network."
			rl.Fix = "Give " + n.Name + " its own internet name and Direct mode (Settings › Connection), or use the VPN from it."
		case deaf:
			rl.Issue = n.Name + " is on but refuses connections from " + hname + "."
			rl.Fix = "Admin › Devices › Check connection. Check its firewall or antivirus, and let a VPN on it reach the local network."
		case !on:
			rl.Issue = n.Name + " is asleep: " + hname + " wakes it first, then passes the command on."
			rl.Fix = "Nothing to do if Wake-on-LAN works (Settings › Power and wake on " + n.Name + ")."
		case !holderOK:
			rl.State, rl.Issue = "bad", hname+", the Cluster Master, does not answer."
		}
		if n.Mode == "vpn" && len(n.ListenIPs) > 0 && !anyIn(n.ListenIPs, lanIPs(n)) {
			rl.State, rl.Issue, rl.Fix = "bad", n.Name+" does not listen on the home network.", "Tick its home-network adapter under Listen on (Settings › Connection on "+n.Name+")."
		}
		switch {
		case !home && a.linkedLocked(id):
			m.Reach = "relay"
			links = append(links, mapLink{From: id, To: "entry", Kind: "app", State: devState, Label: "away link",
				Text: n.Name + " is away from home and keeps one connection to " + hname + ", which passes commands on to it."})
			m.Paths = append(m.Paths, mapPath{From: "away", Hops: []string{"entry", holder, id}, Text: "App → " + hname + " → " + n.Name + " over the connection it keeps open while away.", State: devState})
		case !home && n.Mode == "direct" && (n.DDNS != "" || n.PublicIP != "") && n.UPnP == "ok":
			m.Reach = "own"
			addr := orDefault(n.DDNS, n.PublicIP) + ":" + strconv.Itoa(n.outsidePort())
			links = append(links, mapLink{From: id, To: "entry", Kind: "direct", State: devState, Label: addr, Text: n.Name + " is away from home and takes commands at its own address " + addr + "; it keeps in sync with the cluster through the cluster address."})
			m.Paths = append(m.Paths, mapPath{From: "away", Hops: []string{id}, Text: "App → " + n.Name + "'s own address " + addr + " (it is away from home).", State: devState})
		case !home:
			m.Reach = "none"
			m.Issues = append(m.Issues, "Away from home without an open address of its own: commands cannot reach it until it is home. It still connects out to the cluster to sync.")
			links = append(links, mapLink{From: id, To: "entry", Kind: "app", State: map[bool]string{true: "warn", false: "off"}[on], Label: "syncs out only",
				Text: n.Name + " is away from home. It connects out to the cluster to keep in sync, but nothing can connect in to it.", Issue: n.Name + " cannot take commands while away.", Fix: "It connects by itself when it runs this version and Settings › Connection is not Home network only."})
			m.Paths = append(m.Paths, mapPath{From: "away", Hops: []string{"entry", holder}, Text: "Commands stop at " + hname + ": " + n.Name + " is away and has no open address of its own.", State: "bad",
				Fix: "It connects by itself when it runs this version and Settings › Connection on " + n.Name + " is Direct or Through the Cluster Master."})
		case direct:
			m.Reach = "direct"
			addr := orDefault(site, pub) + ":" + strconv.Itoa(n.outsidePort())
			links = append(links, mapLink{From: "entry", To: id, Kind: "direct", State: devState, Label: "TCP " + strconv.Itoa(n.outsidePort()),
				Text: "The router passes TCP " + strconv.Itoa(n.outsidePort()) + " straight to " + n.Name + ": an app away from home can connect to it without " + hname + "."})
			m.Paths = append(m.Paths, mapPath{From: "away", Hops: []string{"entry", id}, Text: "App → " + addr + " → router → " + n.Name + " directly (its own open port). If that fails, the app falls back to " + hname + ".", State: devState})
		default:
			m.Reach = "relay"
			ps := worst(el.State, rl.State)
			links = append(links, rl)
			m.Paths = append(m.Paths, mapPath{From: "away", Hops: []string{"entry", holder, id}, Text: "App → cluster address " + orDefault(entryAddr, "(none)") + " → router → " + hname + " → " + n.Name + " on the home network. " + n.Name + " opens nothing to the internet.", State: ps,
				Fix: orDefault(rl.Fix, el.Fix)})
			if n.Mode == "direct" {
				reason := "the router has not opened its port"
				if n.DoubleNAT {
					reason = "it is behind two routers"
				} else if n.UPnP != "" && n.UPnP != "ok" {
					reason = "the router refused the port mapping (" + n.UPnP + ")"
				}
				m.Issues = append(m.Issues, "Set to Direct, but "+reason+", so commands go through "+hname+" instead.")
			}
		}
		if home {
			m.Paths = append(m.Paths, mapPath{From: "home", Hops: []string{id}, Text: "App on the home Wi-Fi → " + n.Name + " at " + lanIP + " directly; nothing leaves the home.", State: devState})
		}
		nodes = append(nodes, m)
	}

	// ---- phones: attached to whichever device answered them first
	vpnByOwner := map[string]VPNPeerRec{}
	vpnByDev := map[string]VPNPeerRec{}
	for _, p := range peers {
		vpnByOwner[strings.ToLower(p.User+"|"+p.Name)] = p
		if p.Dev != "" {
			vpnByDev[p.Dev] = p
		}
	}
	usedVPN := map[string]bool{}
	for _, rr := range a.recList("device") {
		d := decode[DeviceRec](rr)
		if d == nil || d.Revoked || d.Kind != "android" {
			continue
		}
		m := mapNode{ID: "p:" + rr.ID, Name: d.Name, Kind: "phone", Group: "away"}
		var vp *VPNPeerRec
		p, ok := vpnByDev[rr.ID]
		if !ok {
			p, ok = vpnByOwner[strings.ToLower(d.Owner+"|"+d.Name)]
		}
		if ok {
			m.VPNIP = p.IP
			usedVPN[p.Pub] = true
			vp = &p
		}
		if v, ok := phoneSeen.Load(rr.ID); ok {
			pi := v.(phoneInfo)
			m.Online = time.Since(time.Unix(pi.At, 0)) < 2*time.Minute
			m.Addr = pi.IP
			via := pi.Via
			vn := nameOrID(recs, via, a)
			ip := net.ParseIP(pi.IP)
			atHome := ip != nil && (ip.IsPrivate() || ip.IsLoopback()) && !strings.HasPrefix(pi.IP, "100.88.")
			state := map[bool]string{true: "ok", false: "off"}[m.Online]
			switch {
			case strings.HasPrefix(pi.IP, "100.88."):
				m.Group = "away"
				l := mapLink{From: m.ID, To: holder, Kind: "vpn", State: state, Label: pi.IP, Tunnel: true, Text: d.Name + " is inside the VPN tunnel (address " + pi.IP + ", given by " + hname + ") and sends its commands to " + vn + " through it."}
				if vp != nil {
					l = vpnLink(m.ID, holder, *vp, vv, vok, vpnOff)
					l.Text += " Its commands go to " + vn + " through the tunnel."
				}
				links = append(links, l)
			case atHome:
				m.Group = "home"
				links = append(links, mapLink{From: m.ID, To: via, Kind: "lan", State: state, Label: "home Wi-Fi", Text: d.Name + " is on the home network and sends its commands to " + vn + " directly. " + vn + " passes commands for other Cluster Nodes on."})
			default:
				links = append(links, mapLink{From: m.ID, To: "entry", Kind: "app", State: state, Label: "attached to " + vn, Text: d.Name + " is away from home and sends its commands to " + vn + " through the cluster address. " + vn + " passes commands for other Cluster Nodes on."})
			}
			if !m.Online {
				m.Issues = append(m.Issues, "Not heard from for "+agoText(time.Unix(pi.At, 0))+".")
			}
		} else {
			m.Issues = append(m.Issues, "Not heard from since "+nameOrID(nil, a.node.NodeID, a)+" started.")
			if vp != nil { // not seen by this device, but maybe in the tunnel
				if l := vpnLink(m.ID, holder, *vp, vv, vok, vpnOff); l.State == "ok" {
					m.Online = true
					links = append(links, l)
				}
			}
		}
		nodes = append(nodes, m)
	}
	// VPN keys that belong to no phone: a PC or tablet with a WireGuard configuration
	for _, p := range peers {
		if usedVPN[p.Pub] {
			continue
		}
		merged := false
		for i := range nodes {
			if nodes[i].Kind != "phone" && nodes[i].Kind != "entry" && strings.EqualFold(strings.TrimSpace(nodes[i].Name), strings.TrimSpace(p.Name)) {
				nodes[i].VPNIP = p.IP
				nodes[i].Roles = append(nodes[i].Roles, "Has a VPN key: "+hname+" gave it "+p.IP)
				merged = true
				break
			}
		}
		if merged {
			continue
		}
		sum := sha256.Sum256([]byte(p.Pub))
		m := mapNode{ID: "v:" + hex.EncodeToString(sum[:8]), Name: p.Name, Kind: "vpn", Group: "away", VPNIP: p.IP, Online: vv.Handshakes[p.Pub] > 0 && time.Since(time.Unix(vv.Handshakes[p.Pub], 0)) < 3*time.Minute}
		nodes = append(nodes, m)
		links = append(links, vpnLink(m.ID, holder, p, vv, vok, vpnOff))
	}
	// 0.7.3: the first two in the relay order, so the map can keep the primary beside the
	// Cluster Master while it is offline and the secondary in its place while it waits
	ranked := []string{}
	seenRank := map[string]bool{}
	for _, id := range a.relayOrderFull() {
		if seenRank[id] || a.recGet("node", id) == nil {
			continue
		}
		seenRank[id] = true
		ranked = append(ranked, id)
		if len(ranked) == 2 {
			break
		}
	}
	primary, secondary := "", ""
	if len(ranked) > 0 {
		primary = ranked[0]
	}
	if len(ranked) > 1 {
		secondary = ranked[1]
	}
	writeJSON(w, 200, map[string]any{"nodes": nodes, "links": links, "holder": holder, "holderName": hname, "site": site, "entry": entryAddr,
		"primary": primary, "secondary": secondary,
		"conflicts": a.conflictsLocked(), "vpn": map[string]any{"off": vpnOff, "running": vv.Running, "known": vok, "err": vv.Err, "net": vpnNet, "server": vpnServer, "port": vpnPort, "clients": len(peers)}})
}

// vpnLink: a client's WireGuard tunnel to the relay holder.
func vpnLink(from, holder string, p VPNPeerRec, vv vpnView, vok, off bool) mapLink {
	l := mapLink{From: from, To: holder, Kind: "vpn", Label: p.IP, Tunnel: true, Text: "WireGuard tunnel to the Cluster Master. It gave this device the address " + p.IP + "; everything inside goes on from the Cluster Master."}
	hs := vv.Handshakes[p.Pub]
	switch {
	case off:
		l.State, l.Issue = "off", "The VPN is turned off for the cluster."
	case !vok:
		l.State = "off"
	case !vv.Running:
		l.State, l.Issue, l.Fix = "bad", "The Cluster Master's VPN is not running"+map[bool]string{true: ": " + vv.Err, false: "."}[vv.Err != ""], "Check that UDP "+strconv.Itoa(vpnPort)+" is free on the Cluster Master."
	case hs == 0:
		l.State, l.Issue = "off", "No handshake since the Cluster Master started: not connected."
	case time.Since(time.Unix(hs, 0)) < 3*time.Minute:
		l.State = "ok"
	default:
		l.State, l.Issue = "off", "Last handshake "+agoText(time.Unix(hs, 0))+": not connected now."
	}
	return l
}

func worst(a, b string) string {
	rank := map[string]int{"ok": 0, "off": 1, "warn": 2, "bad": 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

func anyIn(l, want []string) bool {
	for _, x := range l {
		for _, y := range want {
			if x == y {
				return true
			}
		}
	}
	return false
}

func nameOrID(recs map[string]*NodeRec, id string, a *App) string {
	if n := recs[id]; n != nil {
		return n.Name
	}
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		return n.Name
	}
	return "the Cluster Master"
}

// heardLately: a sign of life within the online window, whether or not it answered. Caller holds a.mu.
func (a *App) heardLately(id string) bool {
	t, ok := a.online[id]
	return ok && time.Since(t) < 65*time.Second
}

// mapAddrLocked: the address to show for a device — the one on the relay holder's home
// network when it has one, not whichever private address its first adapter has (a VPN
// or virtual adapter can come first on Windows).
func (a *App) mapAddrLocked(n, h *NodeRec) string {
	if h != nil && h != n {
		for _, x := range n.Nets {
			for _, y := range h.Nets {
				if sameSubnet(x, y) {
					return x.IP
				}
			}
		}
	}
	return firstLANIP(n)
}

func lanIPs(n *NodeRec) []string {
	out := []string{}
	for _, x := range n.Nets {
		if ip := net.ParseIP(x.IP); ip != nil && ip.IsPrivate() {
			out = append(out, x.IP)
		}
	}
	return out
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "no home-network address"
	}
	return strings.Join(l, ", ")
}
