package main

// ---------- Site-wide connectivity diagnostics (0.6.4) ----------
//
// "Check connection" (diag.go) answers from one device. That is not enough when the
// device answering the app sits on the same home network as the device being checked:
// a LAN success then hides a broken way in from the internet. This asks EVERY online
// device to try the target from where it sits, and reasons across the answers:
//
//   - If an off-network device reaches the target, the internet path is proven good.
//   - If every off-network device fails but on-network ones succeed, the router is no
//     longer forwarding the port (an expired UPnP lease, a changed address, double NAT).
//   - If the only devices that can see the target are on its own network, the check says
//     so plainly and asks the user to run it from the phone on mobile data, rather than
//     report a false "all good".
//
// hDiagBundle gathers a redacted support export (no keys, tokens or hashes), writes an
// audit entry, and is gated on the admin permission. It is an owner-initiated, logged
// diagnostic export, not a hidden channel.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

// vantageResult is one device's attempt to reach the target, from where that device
// sits on the network.
type vantageResult struct {
	Node     string      `json:"node"`
	NodeID   string      `json:"nodeId"`
	IsHolder bool        `json:"isHolder"` // vantage currently holds the relay
	SameLAN  bool        `json:"sameLan"`  // vantage shares a subnet with the target
	Self     bool        `json:"self"`     // vantage IS the target (cannot probe itself)
	Probes   []diagProbe `json:"probes"`
}

// netsShareSubnet reports whether any interface in a shares a subnet with any in b. Built
// on sameSubnet (site.go) so it matches how the rest of the site decides "same network".
func netsShareSubnet(a, b []ifInfo) bool {
	for _, x := range a {
		for _, y := range b {
			if sameSubnet(x, y) {
				return true
			}
		}
	}
	return false
}

// probeTarget tries every address known for id from this device's position. It reads the
// site records under the lock, then does all network I/O with the lock released.
func (a *App) probeTarget(id string) vantageResult {
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		a.mu.Unlock()
		return vantageResult{}
	}
	meName, meID, holder := a.node.Name, a.node.NodeID, a.relayHolder()
	if id == meID {
		a.mu.Unlock()
		return vantageResult{Node: meName, NodeID: meID, IsHolder: meID == holder, SameLAN: true, Self: true, Probes: []diagProbe{}}
	}
	dn := a.ddnsForLocked(n)
	names := map[string]string{}
	for _, rr := range a.recList("node") {
		if x := decode[NodeRec](rr); x != nil {
			names[rr.ID] = x.Name
		}
	}
	own := decode[NodeRec](a.recGet("node", meID))
	fp, next := n.CertFP, n.NextFP
	port, outside, pub := n.Port, n.outsidePort(), n.PublicIP
	var lan []string
	for _, x := range n.Nets {
		lan = append(lan, x.IP)
	}
	sameLAN := own != nil && netsShareSubnet(own.Nets, n.Nets)
	a.mu.Unlock()

	type cand struct{ addr, kind string }
	var cands []cand
	for _, ip := range lan {
		cands = append(cands, cand{net.JoinHostPort(ip, strconv.Itoa(port)), "lan"})
	}
	if dn != "" {
		cands = append(cands, cand{net.JoinHostPort(dn, strconv.Itoa(outside)), "ddns"})
	}
	if pub != "" {
		cands = append(cands, cand{net.JoinHostPort(pub, strconv.Itoa(outside)), "public"})
	}
	probes := make([]diagProbe, len(cands))
	done := make(chan struct{}, len(cands))
	for i, cd := range cands {
		go func(i int, cd cand) {
			probes[i] = probeNode(cd.addr, cd.kind, id, fp, next, names)
			done <- struct{}{}
		}(i, cd)
	}
	for range cands {
		<-done
	}
	return vantageResult{Node: meName, NodeID: meID, IsHolder: meID == holder, SameLAN: sameLAN, Probes: probes}
}

// hPeerDiagProbe lets another node ask this one to probe a target from here. Node-to-node
// authenticated (wrapped with a.peer), so only sites' own devices can call it.
func (a *App) hPeerDiagProbe(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	writeJSON(w, 200, a.probeTarget(id))
}

// hDiagSite runs the cross-vantage check for one device.
func (a *App) hDiagSite(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		a.mu.Unlock()
		fail(w, 404, "unknown device")
		return
	}
	targetName := n.Name
	dn := a.ddnsForLocked(n)
	outside, pub, upnp, doubleNAT, mode := n.outsidePort(), n.PublicIP, n.UPnP, n.DoubleNAT, n.Mode
	a.mu.Unlock()

	// vantage 1: this device.
	self := a.probeTarget(id)
	vantages := []vantageResult{self}

	// vantages 2..n: every other online device, in parallel.
	var peers []string
	for _, pid := range a.onlinePeers() {
		if pid != id && pid != self.NodeID {
			peers = append(peers, pid)
		}
	}
	ch := make(chan vantageResult, len(peers))
	for _, pid := range peers {
		go func(pid string) {
			v := vantageResult{}
			if resp, err := a.peerDo(pid, "GET", "/api/peer/diagprobe?id="+urlQ(id), nil, "", 15*time.Second); err == nil {
				json.NewDecoder(resp.Body).Decode(&v)
				resp.Body.Close()
			}
			ch <- v
		}(pid)
	}
	for range peers {
		if v := <-ch; v.NodeID != "" {
			vantages = append(vantages, v)
		}
	}

	// DDNS freshness: does the name resolve to the address the device last reported?
	ddnsResolved, ddnsStale := "", false
	if dn != "" && pub != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if ips, err := (&net.Resolver{}).LookupHost(ctx, dn); err == nil && len(ips) > 0 {
			ddnsResolved = ips[0]
			ddnsStale = !containsIP(ips, pub)
		}
		cancel()
	}

	adv := siteDiagAdvice(targetName, vantages, siteDiagFacts{outside: outside, pub: pub, ddns: dn,
		ddnsResolved: ddnsResolved, ddnsStale: ddnsStale, upnp: upnp, doubleNAT: doubleNAT, mode: mode})

	writeJSON(w, 200, map[string]any{
		"id": id, "name": targetName, "outsidePort": outside, "publicIp": pub, "ddns": dn,
		"ddnsResolved": ddnsResolved, "ddnsStale": ddnsStale, "upnp": upnp, "doubleNat": doubleNAT,
		"mode": mode, "vantages": vantages, "advice": adv, "time": time.Now().Unix(),
	})
}

func containsIP(ips []string, want string) bool {
	wi := net.ParseIP(want)
	for _, s := range ips {
		if net.ParseIP(s).Equal(wi) {
			return true
		}
	}
	return false
}

type siteDiagFacts struct {
	outside      int
	pub, ddns    string
	ddnsResolved string
	ddnsStale    bool
	upnp         string
	doubleNAT    bool
	mode         string
}

// siteDiagAdvice turns the vantage matrix into plain advice. Pure function (no I/O) so it
// is unit-tested directly.
func siteDiagAdvice(name string, vantages []vantageResult, f siteDiagFacts) []string {
	hasOutside := f.ddns != "" || f.pub != ""
	var offLan []vantageResult // devices NOT on the target's network that actually probed it
	anyLanOK, anyOutsideOK, anyOffLanTriedOutside := false, false, false
	for _, v := range vantages {
		if v.Self {
			continue
		}
		for _, p := range v.Probes {
			if p.Kind == "lan" && p.OK {
				anyLanOK = true
			}
			if p.Kind == "ddns" || p.Kind == "public" {
				if !v.SameLAN {
					anyOffLanTriedOutside = true
				}
				if p.OK && !v.SameLAN {
					anyOutsideOK = true
				}
			}
		}
		if !v.SameLAN && len(v.Probes) > 0 {
			offLan = append(offLan, v)
		}
	}

	var adv []string
	switch f.mode {
	case "lan":
		adv = append(adv, name+" is set to Home network only, so nothing from the internet is accepted — that is by design. The results below are only for devices on the same home network.")
	case "relay":
		adv = append(adv, name+" uses relay mode: other Cluster Nodes reach it through the Cluster Master, which must reach it on the home network. The home-network results below are the ones that matter.")
	}

	if f.mode != "lan" && f.mode != "relay" && hasOutside {
		switch {
		case len(offLan) == 0:
			adv = append(adv, "Every device that can see "+name+" right now is on the same home network as it, so this check cannot confirm whether "+name+" is reachable from the internet. Run Check connection from the phone app with Wi-Fi turned off (mobile data) to test the way in from outside.")
		case anyOutsideOK:
			who := firstOutsideOK(offLan)
			adv = append(adv, name+" is reachable from the internet — "+who+", off the home network, connected on its public address. The way in is working.")
		case anyOffLanTriedOutside:
			adv = append(adv, fmt.Sprintf("No device away from the home network can reach %s on its public address (TCP %d), even though it answers on the home network. The router is not forwarding that port to %s right now — most often an expired UPnP lease, a changed internal address, or double NAT. Re-run the connection check on %s (this re-opens the port with UPnP), or forward TCP %d to %s by hand.", name, f.outside, name, name, f.outside, name))
		}
	}

	if f.ddnsStale && f.ddns != "" {
		adv = append(adv, fmt.Sprintf("The name %s currently points to %s, but %s last reported its public address as %s. The dynamic-DNS record is stale: update it (or let Action Tunnel update it) so the name follows the current address.", f.ddns, f.ddnsResolved, name, f.pub))
	}
	if f.doubleNAT {
		adv = append(adv, name+" sits behind two routers (double NAT). UPnP only opens ports on the inner one, so from the internet nothing gets through. Put the inner router in access-point mode, or forward the port on the outer router to the inner one.")
	}
	if f.upnp != "" && f.upnp != "ok" {
		adv = append(adv, name+"'s router refused the UPnP port mapping: "+f.upnp+". Turn UPnP on in the router, or forward the port by hand.")
	}
	if !anyLanOK && len(vantages) > 0 && !onlySelf(vantages) {
		adv = append(adv, "No device could reach "+name+" on the home network either. It is likely asleep, powered off, or its Action Tunnel service is not running.")
	}
	if len(adv) == 0 {
		adv = append(adv, "Everything answers as it should.")
	}
	return adv
}

func onlySelf(vs []vantageResult) bool {
	for _, v := range vs {
		if !v.Self {
			return false
		}
	}
	return true
}

func firstOutsideOK(vs []vantageResult) string {
	for _, v := range vs {
		for _, p := range v.Probes {
			if p.OK && (p.Kind == "ddns" || p.Kind == "public") {
				return v.Node
			}
		}
	}
	return "a device"
}

// ---------- Support bundle (owner-initiated, logged, redacted) ----------

// hDiagBundle gathers a diagnostic export for support. It never includes secrets: the
// site key, DDNS tokens, VPN private keys, password hashes and device secrets are left
// out by building the output from an allow-list of fields. It is gated on the admin
// permission (users.manage) and writes an audit entry, so it is visible to the owner
// like any other action.
func (a *App) hDiagBundle(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	n := a.node
	site := map[string]any{"id": n.SiteID, "name": n.SiteName, "keyGen": n.KeyGen}
	thisNode := map[string]any{
		"name": n.Name, "kind": n.Kind, "id": n.NodeID, "version": version,
		"mode": n.Mode, "port": n.Port, "publicPort": n.PublicPort, "listenIps": n.ListenIPs,
		"upnp": n.UPnP, "ddnsProvider": n.DDNSProv, "ddnsDomain": n.DDNSDomain, "homeNet": n.HomeNet,
		"autoUpdate": n.AutoUpdate, "updateChannel": n.UpdateChan, "laptop": n.Laptop,
		"folderCount": len(n.Folders), "vpnConfigured": n.VPN.Pub != "",
	}
	var devices []map[string]any
	for _, rr := range a.recList("node") {
		d := decode[NodeRec](rr)
		if d == nil {
			continue
		}
		var lan []string
		for _, x := range d.Nets {
			lan = append(lan, x.IP+"/"+strconv.Itoa(x.Mask))
		}
		devices = append(devices, map[string]any{
			"id": rr.ID, "name": d.Name, "os": d.OS, "arch": d.Arch, "version": d.Version,
			"mode": d.Mode, "port": d.Port, "outsidePort": d.outsidePort(), "lanAddrs": lan,
			"publicIp": d.PublicIP, "ddns": d.DDNS, "upnp": d.UPnP, "doubleNat": d.DoubleNAT,
			"wake": d.Wake, "online": a.isOnline(rr.ID), "lastSeen": unixOr0(a.online[rr.ID]),
			"notAnswering": a.notAnswering(rr.ID), "isHolder": rr.ID == a.relayHolder(),
		})
	}
	var unreach []map[string]any
	for id, t := range a.unreach {
		unreach = append(unreach, map[string]any{"id": id, "since": t.Unix(), "ago": time.Since(t).Round(time.Second).String()})
	}
	a.mu.Unlock()

	logMu.Lock()
	logTail := append([]string(nil), a.logBuf...)
	logMu.Unlock()
	if len(logTail) > 150 {
		logTail = logTail[len(logTail)-150:]
	}

	audit := a.readAudit(60, "")

	a.auditLog(c, "diag.bundle", "support export", true)

	out := map[string]any{
		"generated": time.Now().Unix(), "version": version, "generatedBy": c.Name,
		"redacted":    []string{"siteKey", "prevKeys", "ddnsToken", "ddnsKey", "ddnsUrl", "publicIpUrl", "vpnPrivateKeys", "tokenOverride", "passwordHashes", "deviceSecrets", "sessionTokens"},
		"site":        site,
		"thisNode":    thisNode,
		"devices":     devices,
		"unreachable": unreach,
		"appLog":      logTail,
		"recentAudit": audit,
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ActionTunnel-diagnostics-%s.json"`, time.Now().Format("2006-01-02-1504")))
	b, _ := json.MarshalIndent(out, "", "  ")
	w.Write(b)
}
