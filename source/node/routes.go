package main

// ---------- static routes on the home network (0.9.10) ----------
//
// Some homes have more than one network: a second router for the lab or the cameras, a NAS
// with two adapters on two subnets, a guest network. The way from one to the other is a
// static route, set on the main router (ASUS: LAN › Route) or on a device itself.
//
// Each device reads its own routing table and publishes the routes that lead through a
// gateway to another home network (not the default route, not the internet). The device
// that hosts the ASUS router addon adds the router's own static route list. With them:
//   - a device picks the best home address of another one: one on a network it is on
//     itself first, then one a static route leads to, then the rest (findAddr);
//   - the VPN passes those networks too, so a phone away from home reaches them;
//   - Settings › Cluster › Connection lists them, with where each one was found.

import (
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RouteInfo is one static route: Dest (a network, CIDR) is reached through the gateway Via.
type RouteInfo struct {
	Dest   string `json:"dest"`
	Via    string `json:"via"`
	Iface  string `json:"iface,omitempty"`
	Metric int    `json:"metric,omitempty"`
	Src    string `json:"src,omitempty"` // "" this device's own table, "router" the ASUS router's list
}

// staticRoute keeps a route only when it leads through a gateway to a private IPv4 network
// that is not the default route, not the cluster's VPN (100.88.0.0/16) and not a network
// the device is directly on.
func staticRoute(dest, via, iface string, metric int, src string, own []ifInfo) (RouteInfo, bool) {
	_, n, err := net.ParseCIDR(dest)
	g := net.ParseIP(via)
	if err != nil || g == nil || g.To4() == nil || n.IP.To4() == nil || g.IsUnspecified() {
		return RouteInfo{}, false
	}
	ones, _ := n.Mask.Size()
	if ones == 0 || !n.IP.IsPrivate() || n.IP.IsLoopback() || n.IP.IsMulticast() || n.IP.IsLinkLocalUnicast() {
		return RouteInfo{}, false
	}
	if _, vn, _ := net.ParseCIDR(vpnNet); vn != nil && (vn.Contains(n.IP) || n.Contains(vn.IP)) {
		return RouteInfo{}, false
	}
	if iface != "" && virtualIf(iface) {
		return RouteInfo{}, false
	}
	for _, x := range own {
		if ip := net.ParseIP(x.IP); ip != nil && n.Contains(ip) && ones >= x.Mask {
			return RouteInfo{}, false // a network this device is on: not a route through someone
		}
	}
	return RouteInfo{Dest: n.String(), Via: g.String(), Iface: iface, Metric: metric, Src: src}, true
}

var routeCache struct {
	sync.Mutex
	own, router []RouteInfo
	ownAt       time.Time
	busy        bool
}

// localRoutes: this device's static routes, and the router's when this device hosts the
// ASUS addon. Never blocks: the table is read in the background at most every 5 minutes
// (PowerShell on Windows takes a second or two).
func localRoutes() []RouteInfo {
	routeCache.Lock()
	defer routeCache.Unlock()
	if time.Since(routeCache.ownAt) > 5*time.Minute && !routeCache.busy {
		routeCache.busy = true
		go func() {
			own := []RouteInfo{}
			nets := localNets()
			for _, r := range osRoutes() {
				if x, ok := staticRoute(r.Dest, r.Via, r.Iface, r.Metric, "", nets); ok {
					own = append(own, x)
				}
			}
			routeCache.Lock()
			routeCache.own, routeCache.ownAt, routeCache.busy = own, time.Now(), false
			routeCache.Unlock()
		}()
	}
	return mergeRoutes(routeCache.own, routeCache.router)
}

// noteRouterRoutes: the ASUS addon read the router's static route list.
func noteRouterRoutes(rs []RouteInfo) {
	routeCache.Lock()
	routeCache.router = rs
	routeCache.Unlock()
}

func mergeRoutes(lists ...[]RouteInfo) []RouteInfo {
	seen := map[string]bool{}
	out := []RouteInfo{}
	for _, l := range lists {
		for _, r := range l {
			k := r.Dest + ">" + r.Via
			if !seen[k] {
				seen[k] = true
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dest != out[j].Dest {
			return ipLess(strings.Split(out[i].Dest, "/")[0], strings.Split(out[j].Dest, "/")[0])
		}
		return out[i].Via < out[j].Via
	})
	if len(out) == 0 {
		return nil
	}
	return out
}

// asusStaticRoutes parses the router's nvram sr_rulelist: "<dest>mask>gateway>metric>iface"
// entries ("<192.168.50.0>255.255.255.0>192.168.24.2>1>LAN"). Older firmware leaves the
// interface out; Merlin adds a description in front on some builds.
func asusStaticRoutes(list string, own []ifInfo) []RouteInfo {
	out, _, _ := asusStaticRoutesWhy(list, own)
	return out
}

// RouteSkip: an entry of the router's list that is not used, and why (shown in Settings).
type RouteSkip struct {
	Entry string `json:"entry"`
	Why   string `json:"why"`
}

// asusStaticRoutesWhy: the routes kept, the number of entries in the list, and why each
// entry that was not kept was left out.
func asusStaticRoutesWhy(list string, own []ifInfo) ([]RouteInfo, int, []RouteSkip) {
	out, skip, n := []RouteInfo{}, []RouteSkip{}, 0
	for _, e := range strings.Split(list, "<") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		n++
		f := strings.Split(e, ">")
		why := "not read as destination>mask>gateway"
		// find the first field that is an IPv4 address followed by a mask and a gateway
		for i := 0; i+2 < len(f); i++ {
			d, m, g := net.ParseIP(strings.TrimSpace(f[i])), net.ParseIP(strings.TrimSpace(f[i+1])), strings.TrimSpace(f[i+2])
			if d == nil || m == nil || d.To4() == nil || m.To4() == nil {
				continue
			}
			ones, bits := net.IPMask(m.To4()).Size()
			if bits != 32 {
				why = "the mask " + strings.TrimSpace(f[i+1]) + " is not a network mask"
				break
			}
			metric, iface := 0, ""
			if i+3 < len(f) {
				metric, _ = strconv.Atoi(strings.TrimSpace(f[i+3]))
			}
			if i+4 < len(f) {
				iface = strings.TrimSpace(f[i+4])
			}
			if strings.EqualFold(iface, "WAN") || strings.EqualFold(iface, "MAN") {
				why = "a route on the internet side (" + iface + "), not the home network"
				break
			}
			cidr := (&net.IPNet{IP: d.To4().Mask(net.CIDRMask(ones, 32)), Mask: net.CIDRMask(ones, 32)}).String()
			if r, ok := staticRoute(cidr, g, "", metric, "router", own); ok {
				out = append(out, r)
				why = ""
			} else {
				why = routeSkipWhy(cidr, g, own)
			}
			break
		}
		if why != "" {
			skip = append(skip, RouteSkip{Entry: "<" + e, Why: why})
		}
	}
	return out, n, skip
}

// routeSkipWhy: the reason staticRoute refused a route, in words.
func routeSkipWhy(dest, via string, own []ifInfo) string {
	_, n, err := net.ParseCIDR(dest)
	g := net.ParseIP(via)
	switch {
	case err != nil:
		return "the destination is not a network"
	case g == nil || g.To4() == nil || g.IsUnspecified():
		return "the gateway " + via + " is not an IPv4 address"
	case !n.IP.IsPrivate():
		return dest + " is not a home (private) network"
	}
	if ones, _ := n.Mask.Size(); ones == 0 {
		return "a default route"
	}
	if _, vn, _ := net.ParseCIDR(vpnNet); vn != nil && (vn.Contains(n.IP) || n.Contains(vn.IP)) {
		return "overlaps the cluster's VPN network " + vpnNet
	}
	return dest + " is a network the device is on itself"
}

// RouteCheck: the last read of the ASUS router's static route list, published by the device
// that hosts the ASUS addon (NodeRec.RouterRoutes) so every device's Settings shows it.
type RouteCheck struct {
	At      int64       `json:"checkedAt"`
	Enable  string      `json:"enable"`            // sr_enable_x: "1" when "Enable static routes" is Yes
	Entries int         `json:"entries"`           // rules in the router's list (LAN › Route)
	Count   int         `json:"count"`             // rules used
	Skipped []RouteSkip `json:"skipped,omitempty"` // rules not used, with the reason
	Error   string      `json:"error,omitempty"`
}

// routesTick reads the router's static routes, at most every 10 minutes (from Poll).
var (
	asusRoutesMu    sync.Mutex
	asusRoutesAt    time.Time
	asusRoutesCheck *RouteCheck
)

func lastRouterCheck() *RouteCheck {
	asusRoutesMu.Lock()
	defer asusRoutesMu.Unlock()
	if asusRoutesCheck == nil {
		return nil
	}
	c := *asusRoutesCheck
	return &c
}

func (r *asusConn) routesReadNow() *RouteCheck {
	asusRoutesMu.Lock()
	asusRoutesAt = time.Now()
	asusRoutesMu.Unlock()
	st := &RouteCheck{At: time.Now().Unix()}
	m, err := r.appGet("nvram_get(sr_enable_x)", "nvram_get(sr_rulelist)")
	if err != nil {
		st.Error = err.Error()
		logf("static routes: failed to read ASUS router NVRAM: %v", err)
	} else {
		st.Enable = rawStr(m, "sr_enable_x")
		raw := asusVtsDecode(rawStr(m, "sr_rulelist"))
		parsed, n, skip := asusStaticRoutesWhy(raw, nil)
		st.Entries, st.Skipped = n, skip
		if st.Enable != "1" {
			// the router does not use its list: neither do we, but say what is in it
			noteRouterRoutes(nil)
			logf("static routes: ASUS router static routes are off (sr_enable_x=%q), %d rule(s) in its list", st.Enable, n)
		} else {
			st.Count = len(parsed)
			noteRouterRoutes(parsed)
			logf("static routes: read %d of %d rule(s) from ASUS router (sr_enable_x=1)", len(parsed), n)
		}
		for _, x := range skip {
			logf("static routes: router rule %s not used: %s", x.Entry, x.Why)
		}
	}
	asusRoutesMu.Lock()
	asusRoutesCheck = st
	asusRoutesMu.Unlock()
	return st
}

func (r *asusConn) routesTick() {
	asusRoutesMu.Lock()
	recent := time.Since(asusRoutesAt) < 10*time.Minute
	asusRoutesMu.Unlock()
	if !recent {
		r.routesReadNow()
	}
}

// clusterRoutesLocked: every static route the cluster's devices know (a route two devices
// know is listed twice). Caller holds a.mu.
func (a *App) clusterRoutesLocked() []RouteInfo {
	all := []RouteInfo{}
	for _, rr := range a.recList("node") {
		if n := decode[NodeRec](rr); n != nil {
			all = append(all, n.Routes...)
		}
	}
	return all
}

// routeRank: how good an address of another device is from here. 0: on a network this
// device is on (straight there), 1: a static route leads there, 2: through the default
// gateway, or not a home address.
func routeRank(ip string, own []ifInfo, routes []RouteInfo) int {
	p := net.ParseIP(ip)
	if p == nil {
		return 2
	}
	for _, x := range own {
		if ip2 := net.ParseIP(x.IP); ip2 != nil && x.Mask >= 8 && x.Mask <= 32 {
			m := net.CIDRMask(x.Mask, 32)
			if ip2.Mask(m).Equal(p.Mask(m)) {
				return 0
			}
		}
	}
	for _, r := range routes {
		if _, n, err := net.ParseCIDR(r.Dest); err == nil && n.Contains(p) {
			return 1
		}
	}
	return 2
}

// bestNetsFirst orders another device's home addresses by routeRank, keeping its own order
// (its home adapter first) within the same rank.
func bestNetsFirst(nets []ifInfo, own []ifInfo, routes []RouteInfo) []ifInfo {
	out := append([]ifInfo(nil), nets...)
	sort.SliceStable(out, func(i, j int) bool { return routeRank(out[i].IP, own, routes) < routeRank(out[j].IP, own, routes) })
	return out
}

// GET /api/net/routes: the static routes found, by device, and the networks the VPN passes.
func (a *App) hNetRoutes(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, 200, a.netRoutesJSONLocked())
}

func (a *App) netRoutesJSONLocked() map[string]any {
	devs := []map[string]any{}
	var rs *RouteCheck
	rsFrom := ""
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		if n.RouterRoutes != nil && (rs == nil || n.RouterRoutes.At > rs.At) {
			rs, rsFrom = n.RouterRoutes, rr.ID
		}
		if len(n.Routes) == 0 {
			continue
		}
		devs = append(devs, map[string]any{"id": rr.ID, "name": n.Name, "routes": n.Routes})
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i]["name"].(string) < devs[j]["name"].(string) })
	out := map[string]any{"devices": devs, "vpnNets": a.vpnRoutedNetsLocked()}
	if own := lastRouterCheck(); own != nil && (rs == nil || own.At >= rs.At) {
		rs, rsFrom = own, a.node.NodeID
	}
	if rs != nil {
		out["routerStatus"] = rs
		out["routerFrom"] = rsFrom
	}
	// the device that reads the router: refresh is sent there, so this device does not sign in
	// to the router as well (an ASUS router keeps one sign-in at a time)
	for _, rr := range a.recList("connector") {
		if c := decode[ConnRec](rr); c != nil && c.Type == "asus" {
			out["routerHost"] = a.connectorHost(*c)
			break
		}
	}
	return out
}

// POST /api/net/routes/refresh: re-read this device's OS routes and, when this device hosts
// the ASUS addon, the router's static routes immediately (bypassing the 5/10 minute caches).
func (a *App) hNetRoutesRefresh(w http.ResponseWriter, r *http.Request, c *Ctx) {
	own := []RouteInfo{}
	nets := localNets()
	for _, rt := range osRoutes() {
		if x, ok := staticRoute(rt.Dest, rt.Via, rt.Iface, rt.Metric, "", nets); ok {
			own = append(own, x)
		}
	}
	routeCache.Lock()
	routeCache.own, routeCache.ownAt, routeCache.busy = own, time.Now(), false
	routeCache.Unlock()

	a.mu.Lock()
	var ar *asusConn
	for _, rt := range a.conns {
		rt.mu.Lock()
		if x, ok := rt.c.(*asusConn); ok && ar == nil {
			ar = x
		}
		rt.mu.Unlock()
	}
	a.mu.Unlock()
	if ar != nil {
		ar.routesReadNow()
	}

	a.mu.Lock()
	a.publishSelfLocked()
	out := a.netRoutesJSONLocked()
	a.mu.Unlock()
	writeJSON(w, 200, out)
}

// vpnRoutedNetsLocked: the extra home networks the VPN passes: those the Cluster Master's own
// table routes, and those the router routes (the Cluster Master sends everything else to the
// router, which passes it on). Another device's own route is left out: the Cluster Master
// cannot use it. Caller holds a.mu.
func (a *App) vpnRoutedNetsLocked() []string {
	n := decode[NodeRec](a.recGet("node", a.roleHolder("vpn")))
	out := []string{}
	if n == nil {
		return out
	}
	for _, r := range a.clusterRoutesLocked() {
		if r.Src != "router" && !hasRoute(n.Routes, r) {
			continue
		}
		if !contains(out, r.Dest) {
			out = append(out, r.Dest)
		}
	}
	return out
}

func hasRoute(l []RouteInfo, r RouteInfo) bool {
	for _, x := range l {
		if x.Dest == r.Dest && x.Via == r.Via {
			return true
		}
	}
	return false
}

// parseProcRoutes reads Linux's /proc/net/route: Iface Destination Gateway Flags RefCnt Use
// Metric Mask..., addresses in little-endian hex. Only routes through a gateway (flag 0x2).
func parseProcRoutes(txt string) []RouteInfo {
	hexIP := func(s string) string {
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return ""
		}
		return net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24)).String()
	}
	out := []RouteInfo{}
	for _, l := range strings.Split(txt, "\n") {
		f := strings.Fields(l)
		if len(f) < 8 || f[0] == "Iface" {
			continue
		}
		fl, _ := strconv.ParseUint(f[3], 16, 32)
		if fl&0x2 == 0 || f[1] == "00000000" {
			continue
		}
		d, g, m := hexIP(f[1]), hexIP(f[2]), hexIP(f[7])
		mi := net.ParseIP(m)
		if d == "" || g == "" || mi == nil {
			continue
		}
		ones, bits := net.IPMask(mi.To4()).Size()
		if bits != 32 {
			continue
		}
		metric, _ := strconv.Atoi(f[6])
		out = append(out, RouteInfo{Dest: d + "/" + strconv.Itoa(ones), Via: g, Iface: f[0], Metric: metric})
	}
	return out
}
