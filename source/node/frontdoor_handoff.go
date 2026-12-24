package main

// ---------- Front door hand-off to the Secondary Cluster Master ----------
//
// The router forwards the front door's outside port (443) to one device. The Primary
// Cluster Master holds it; when it stops answering, the Secondary takes it over and gives
// it back once the Primary is back. Both are on the same home network and check each other
// there, at each other's home addresses (never the internet name, which leads back to
// whoever holds the port): the Secondary asks the Primary's front door every 10 seconds,
// takes over after 3 missed answers in a row (about 30 seconds), and hands back after the
// Primary has answered for a minute.
//
// The port moves by UPnP, or, where UPnP is off or the router refuses it, by the router's
// own port forward through the ASUS router addon (frontdoor_asusfwd.go). A forward set by
// hand on the router under another name leads to one device only and is left alone. The Secondary keeps a copy of the Primary's certificate
// so it answers with the trusted one straight away.

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	fdCheckEvery = 10 * time.Second
	fdMissesTake = 3               // missed answers before the Secondary takes the port
	fdBackFor    = time.Minute     // the Primary answering this long before it gets it back
)

var fdHand = struct {
	mu        sync.Mutex
	active    bool      // this device (the Secondary) holds the port in the Primary's place
	misses    int       // the Primary's missed answers in a row
	upSince   time.Time // the Primary answering since
	lastCheck time.Time
	lastOK    time.Time
	since     time.Time // holding since
}{}

// frontDoorRolesLocked: the Primary and the Secondary for the hand-off ("" when there is
// no Secondary or the hand-off is off). Caller holds a.mu.
func (a *App) frontDoorRolesLocked(c *FrontDoorCfg) (string, string) {
	p := a.primaryLocked()
	if c.NoHandoff {
		return p, ""
	}
	return p, a.secondaryLocked()
}

// frontDoorHoldsLocked: this device answers for the front door on the router (maps the
// port, keeps the certificate). Caller holds a.mu.
func (a *App) frontDoorHoldsLocked(c *FrontDoorCfg) bool {
	p, s := a.frontDoorRolesLocked(c)
	self := a.node.NodeID
	if s == "" || p == "" {
		return a.relayHolder() == self // no hand-off: the Cluster Master, as before
	}
	if self == p {
		return true
	}
	if self == s {
		fdHand.mu.Lock()
		defer fdHand.mu.Unlock()
		return fdHand.active
	}
	return false
}

// fdHomeAddrs: a device's home network addresses, for its front door.
func fdHomeAddrs(n *NodeRec) []string {
	out := []string{}
	if n == nil || n.Port <= 0 {
		return out
	}
	for _, x := range n.Nets {
		if ip := net.ParseIP(x.IP); ip != nil && privateIP(x.IP) {
			out = append(out, net.JoinHostPort(x.IP, strconv.Itoa(n.Port+5)))
		}
	}
	return out
}

var fdCheckClient = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
	TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // the front door's certificate is for the internet name
	Proxy:           nil, TLSHandshakeTimeout: 3 * time.Second, DisableKeepAlives: true}}

// fdAnswers: the device's front door answers at one of its home addresses, as that device.
func fdAnswers(id string, n *NodeRec) bool {
	for _, ad := range fdHomeAddrs(n) {
		resp, err := fdCheckClient.Get("https://" + ad + "/api/status")
		if err != nil {
			continue
		}
		var st struct{ Node string }
		json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&st)
		resp.Body.Close()
		if st.Node == id {
			return true
		}
	}
	return false
}

// frontDoorHandoffLoop: on the Secondary, watch the Primary and take or give back the port.
func (a *App) frontDoorHandoffLoop() {
	time.Sleep(20 * time.Second)
	for {
		a.frontDoorHandoffRound()
		time.Sleep(fdCheckEvery)
	}
}

func (a *App) frontDoorHandoffRound() {
	a.mu.Lock()
	c := a.frontDoorCfgLocked()
	p, s := a.frontDoorRolesLocked(c)
	on := a.inSite() && c.On && !a.strand.holding()
	self := a.node.NodeID
	pn := decode[NodeRec](a.recGet("node", p))
	held, heldWhy := a.routerHoldLocked() // updstagger.go: a short update or blink needs no port move
	a.mu.Unlock()
	if !on || s == "" || self != s || pn == nil {
		fdHand.mu.Lock()
		was := fdHand.active
		fdHand.active, fdHand.misses, fdHand.upSince = false, 0, time.Time{}
		fdHand.mu.Unlock()
		if was {
			logf("front door: no longer the Secondary; the port goes back")
		}
		return
	}
	ok := fdAnswers(p, pn)
	now := time.Now()
	fdHand.mu.Lock()
	fdHand.lastCheck = now
	if ok {
		fdHand.misses, fdHand.lastOK = 0, now
		if fdHand.upSince.IsZero() {
			fdHand.upSince = now
		}
		if fdHand.active && now.Sub(fdHand.upSince) >= fdBackFor {
			fdHand.active = false
			fdHand.mu.Unlock()
			logf("front door: the Primary answers again; handing the port back")
			go a.frontDoorHandoffApply()
			return
		}
	} else {
		fdHand.misses++
		fdHand.upSince = time.Time{}
		if !fdHand.active && fdHand.misses >= fdMissesTake && held {
			if fdHand.misses == fdMissesTake {
				logf("front door: the Primary does not answer on the home network; leaving the port with it for now (%s)", heldWhy)
			}
		} else if !fdHand.active && fdHand.misses >= fdMissesTake {
			fdHand.active, fdHand.since = true, now
			fdHand.mu.Unlock()
			logf("front door: the Primary does not answer on the home network; taking the port over")
			go a.frontDoorHandoffApply()
			return
		}
	}
	fdHand.mu.Unlock()
	// 0.9.3: the copy of the Primary's certificate is kept by clustercert.go
}

// hPeerFDCert: the certificate in use, for the Secondary only.
func (a *App) hPeerFDCert(w http.ResponseWriter, r *http.Request) {
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	c := a.frontDoorCfgLocked()
	_, s := a.frontDoorRolesLocked(c)
	a.mu.Unlock()
	if s == "" || from != s {
		fail(w, 403, "only the Secondary Cluster Master keeps a copy of the front door's certificate")
		return
	}
	cert, key, err := readClusterCert(a.dir, "main") // 0.9.3: the cluster's certificate
	if err != nil {
		fail(w, 404, "this device has no copy of the router's certificate yet")
		return
	}
	writeJSON(w, 200, map[string]string{"cert": string(cert), "key": string(key)})
}

// frontDoorStealable: the router forwards the outside port to another device of the
// cluster at home whose front door does not answer there; it may be taken over.
func (a *App) frontDoorStealable(to string) bool {
	host, port, err := net.SplitHostPort(to)
	if err != nil || host == "" {
		return false
	}
	a.mu.Lock()
	var id string
	var n *NodeRec
	for _, rr := range a.recList("node") {
		x := decode[NodeRec](rr)
		if x == nil || rr.ID == a.node.NodeID || strconv.Itoa(x.Port+5) != port {
			continue
		}
		for _, ni := range x.Nets {
			if ni.IP == host {
				id, n = rr.ID, x
			}
		}
	}
	a.mu.Unlock()
	return n != nil && !fdAnswers(id, n)
}

// frontDoorHandoffStatus: for the settings page.
func (a *App) frontDoorHandoffStatus() map[string]any {
	a.mu.Lock()
	c := a.frontDoorCfgLocked()
	p, s := a.frontDoorRolesLocked(c)
	self := a.node.NodeID
	a.mu.Unlock()
	pName, sName := a.nodeNameOf(p), a.nodeNameOf(s)
	fdHand.mu.Lock()
	defer fdHand.mu.Unlock()
	st := map[string]any{"primary": p, "primaryName": pName, "secondary": s, "secondaryName": sName, "off": c.NoHandoff,
		"self": map[bool]string{true: "primary", false: ""}[self == p && p != ""]}
	if s != "" && self == s {
		st["self"] = "secondary"
		st["active"] = fdHand.active
		st["since"] = unixOr0(fdHand.since)
		st["lastCheck"] = unixOr0(fdHand.lastCheck)
		st["lastOK"] = unixOr0(fdHand.lastOK)
		st["misses"] = fdHand.misses
		cc.Lock() // 0.9.3: the copy of the cluster's certificate
		if m := cc.slots["main"]; m != nil {
			st["copied"], st["copyErr"] = unixOr0(m.copied), m.err
		}
		cc.Unlock()
	}
	return st
}

// frontDoorHandoffApply: take or give back the port now rather than at the front door's
// next round (up to 30 seconds later).
func (a *App) frontDoorHandoffApply() {
	a.mu.Lock()
	cfg := *a.frontDoorCfgLocked()
	holder := a.frontDoorHoldsLocked(&cfg)
	upnp, port := a.node.UPnP, a.frontDoorPort()
	a.mu.Unlock()
	if holder {
		a.frontDoorCert(&cfg, false)
		a.frontDoorMap(port, cfg.outPort(), cfg.Conn, upnp)
		return
	}
	a.frontDoorRelease(cfg.Conn)
}
