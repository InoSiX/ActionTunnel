package main

// ---------- the site's network map (0.6.3) ----------
//
// GET /api/netmap describes the site as the apps draw it: devices at home (behind the
// router, the "gateway") and away (laptops on another network, phones), the links
// between them and the internet, each link's state and, where something is wrong, what
// is wrong and how to fix it. With ?from=&to= it also gives the route a request from
// one to the other takes, step by step.

import (
	"net"
	"net/http"
	"strconv"
	"time"
)

type mapNode struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`  // gateway, internet, node, agent, laptop, phone
	Group  string   `json:"group"` // home, away, internet
	OS     string   `json:"os,omitempty"`
	Online bool     `json:"online"`
	Seen   bool     `json:"seen,omitempty"` // heard from lately but does not answer: on, not asleep
	Relay  bool     `json:"relay,omitempty"`
	Addr   string   `json:"addr,omitempty"`
	Issues []string `json:"issues,omitempty"`
}

type mapLink struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`  // lan, wan, port, relay
	State string `json:"state"` // ok, warn, bad, off
	Label string `json:"label,omitempty"`
	Issue string `json:"issue,omitempty"`
	Fix   string `json:"fix,omitempty"`
}

type mapStep struct {
	From, To, Via string
	Text          string `json:"text"`
	State         string `json:"state"`
	Fix           string `json:"fix,omitempty"`
}

func (a *App) hNetMap(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	holder := a.relayHolder()
	hrec := decode[NodeRec](a.recGet("node", holder))
	site := st.DDNS
	if site == "" && hrec != nil {
		site = hrec.DDNS
	}
	pub := ""
	if hrec != nil {
		pub = hrec.PublicIP
	}
	gwAddr := site
	if gwAddr == "" {
		gwAddr = pub
	}
	nodes := []mapNode{{ID: "internet", Name: "Internet", Kind: "internet", Group: "internet", Online: true},
		{ID: "gateway", Name: "Home router", Kind: "gateway", Group: "home", Online: true, Addr: gwAddr}}
	links := []mapLink{}
	gwIssues := []string{}
	if site == "" {
		gwIssues = append(gwIssues, "The site has no internet name: away from home, devices are found by the public IP, which can change. Set one in Settings › Connection.")
	}
	recs := map[string]*NodeRec{}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		recs[rr.ID] = n
		home := a.atHomeLocked(n)
		on := a.isOnline(rr.ID)
		// isOnline is already false for a device that is heard from but does not answer,
		// so tell the two apart here: one is asleep, the other is on behind a wall.
		deaf := !on && a.notAnswering(rr.ID) && a.heardLately(rr.ID)
		kind := n.Kind
		if n.Laptop {
			kind = "laptop"
		}
		m := mapNode{ID: rr.ID, Name: n.Name, Kind: kind, Group: map[bool]string{true: "home", false: "away"}[home], OS: n.OS, Online: on, Seen: deaf, Relay: rr.ID == holder, Addr: a.mapAddrLocked(n, recs[holder])}
		if n.DoubleNAT {
			m.Issues = append(m.Issues, "Behind two routers (double NAT): UPnP opens only the inner one. Forward the ports on the outer router too, or put the inner router in access-point mode.")
			gwIssues = append(gwIssues, n.Name+" reports two routers in front of the internet (double NAT).")
		}
		switch {
		case deaf:
			m.Issues = append(m.Issues, "On and sending signs of life, but does not accept connections on port "+strconv.Itoa(n.Port)+" at "+orNone(lanIPs(n))+" (firewall, Windows calls the network Public, or a VPN on it blocks the home network).")
		case !on:
			m.Issues = append(m.Issues, "Asleep or off. Apps wake it through "+nameOrID(recs, holder, a)+" when needed.")
		}
		nodes = append(nodes, m)
		// its link: home devices to the router on the home network, away devices to the internet
		l := mapLink{From: rr.ID, To: "gateway", Kind: "lan", State: "ok", Label: "home network"}
		if !home {
			l = mapLink{From: rr.ID, To: "internet", Kind: "wan", State: "ok", Label: "its own connection"}
		}
		switch {
		case deaf:
			l.State, l.Issue = "bad", n.Name+" is on but does not accept connections."
			l.Fix = "Open Check connection for it (Admin › Devices); on Windows set the network to Private, and let a VPN on it reach the local network."
		case !on:
			l.State, l.Issue = "off", n.Name+" is asleep or off."
			l.Fix = "Wake it (Home › its tile › Wake)."
		}
		links = append(links, l)
		// how it is reached from outside
		if home && (n.Mode == "direct" || rr.ID == holder) {
			pl := mapLink{From: "gateway", To: rr.ID, Kind: "port", State: "ok", Label: "port " + strconv.Itoa(n.outsidePort())}
			switch {
			case n.DoubleNAT:
				pl.State, pl.Issue, pl.Fix = "bad", "Double NAT: the outer router does not pass port "+strconv.Itoa(n.outsidePort())+" on.", "Forward TCP "+strconv.Itoa(n.outsidePort())+" (and UDP 47112 for the VPN) on the outer router to the inner router."
			case n.UPnP != "" && n.UPnP != "ok":
				pl.State, pl.Issue, pl.Fix = "warn", "The router refused the port mapping: "+n.UPnP, "Turn UPnP on in the router, or forward TCP "+strconv.Itoa(n.outsidePort())+" to "+firstLANIP(n)+" by hand."
			}
			links = append(links, pl)
		}
	}
	nodes[1].Issues = gwIssues
	links = append(links, mapLink{From: "gateway", To: "internet", Kind: "wan", State: "ok", Label: gwAddr})
	// phones: away unless seen on the home network lately
	for _, rr := range a.recList("device") {
		d := decode[DeviceRec](rr)
		if d == nil || d.Revoked || d.Kind != "android" {
			continue
		}
		m := mapNode{ID: "p:" + rr.ID, Name: d.Name, Kind: "phone", Group: "away"}
		l := mapLink{From: m.ID, To: "internet", Kind: "wan", State: "off", Label: "mobile or other Wi-Fi"}
		if v, ok := phoneSeen.Load(rr.ID); ok {
			pi := v.(phoneInfo)
			m.Online = time.Since(time.Unix(pi.At, 0)) < 2*time.Minute
			m.Addr = pi.IP
			if ip := net.ParseIP(pi.IP); ip != nil && (ip.IsPrivate() || ip.IsLoopback()) {
				m.Group, l = "home", mapLink{From: m.ID, To: "gateway", Kind: "lan", Label: "home Wi-Fi"}
			}
			l.State = map[bool]string{true: "ok", false: "off"}[m.Online]
		}
		nodes = append(nodes, m)
		links = append(links, l)
	}
	out := map[string]any{"nodes": nodes, "links": links, "holder": holder, "site": site}
	if from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to"); from != "" && to != "" {
		out["route"] = a.routeLocked(from, to, nodes, recs, holder, gwAddr)
	}
	writeJSON(w, 200, out)
}

func nameOrID(recs map[string]*NodeRec, id string, a *App) string {
	if n := recs[id]; n != nil {
		return n.Name
	}
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		return n.Name
	}
	return "the relay holder"
}

// routeLocked: the way a request from one device to another goes, and what may stop it.
func (a *App) routeLocked(from, to string, nodes []mapNode, recs map[string]*NodeRec, holder, gw string) map[string]any {
	find := func(id string) *mapNode {
		for i := range nodes {
			if nodes[i].ID == id {
				return &nodes[i]
			}
		}
		return nil
	}
	f, t := find(from), find(to)
	if f == nil || t == nil {
		return map[string]any{"error": "unknown device"}
	}
	path := []string{f.ID}
	steps := []mapStep{}
	add := func(a, b, text, state, fix string) {
		path = append(path, b)
		steps = append(steps, mapStep{From: a, To: b, Text: text, State: state, Fix: fix})
	}
	hn := nameOrID(recs, holder, a)
	tn := recs[t.ID]
	if t.Seen {
		steps = append(steps, mapStep{Text: t.Name + " is on but does not accept connections: the request will fail until that is fixed.", State: "bad",
			Fix: "Open Check connection for it (Admin › Devices)."})
	} else if !t.Online && t.Kind != "phone" {
		steps = append(steps, mapStep{Text: t.Name + " is asleep: " + hn + " wakes it first (Wake-on-LAN on the home network), then the request goes ahead.", State: "warn"})
	}
	switch {
	case f.Group == "home" && t.Group == "home":
		add(f.ID, "gateway", "On the home network", "ok", "")
		add("gateway", t.ID, "Straight to "+t.Name+" at "+t.Addr+" (no internet involved)", stateOf(t), "")
	case f.Group == "away" && t.Group == "home":
		add(f.ID, "internet", "Over "+f.Name+"'s own internet connection", "ok", "")
		direct := tn != nil && tn.Mode == "direct" && tn.UPnP == "ok" && !tn.DoubleNAT
		if direct || t.ID == holder {
			st, fix := "ok", ""
			if tn != nil && tn.DoubleNAT {
				st, fix = "bad", "Forward the port on the outer router too (double NAT)."
			}
			add("internet", "gateway", "To the home router at "+gw, st, fix)
			add("gateway", t.ID, "The router passes the port to "+t.Name, stateOf(t), "")
		} else {
			add("internet", "gateway", "To the home router at "+gw, "ok", "")
			add("gateway", holder, "The router passes the port to "+hn+" (relay holder)", "ok", "")
			add(holder, t.ID, hn+" relays it to "+t.Name+" on the home network (its own port is not open to the internet)", stateOf(t),
				"For a faster, direct way in: Settings › Connection on "+t.Name+" › Direct, with port mapping.")
		}
	case t.Group == "away" && t.Kind == "phone":
		add(f.ID, "internet", "Phones are not reached directly: they ask the site, and the site answers", "warn", "")
	case t.Group == "away":
		add(f.ID, "internet", "Out to the internet", "ok", "")
		if tn != nil && (tn.DDNS != "" || tn.PublicIP != "") && tn.Mode == "direct" {
			add("internet", t.ID, "To "+t.Name+" at its own address", stateOf(t), "")
		} else {
			add("internet", t.ID, t.Name+" is away and has no address of its own that is open", "bad",
				"Give it its own internet name and direct mode (Settings › Connection on "+t.Name+"), or reach it through the VPN when it is back home.")
		}
	default:
		add(f.ID, t.ID, "Direct", stateOf(t), "")
	}
	return map[string]any{"path": path, "steps": steps}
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
	s := l[0]
	for _, x := range l[1:] {
		s += ", " + x
	}
	return s
}

func stateOf(n *mapNode) string {
	if n.Seen {
		return "bad"
	}
	if !n.Online {
		return "warn"
	}
	if len(n.Issues) > 0 {
		return "warn"
	}
	return "ok"
}
