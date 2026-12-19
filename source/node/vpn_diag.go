package main

// ---------- VPN name lookups and diagnostics (0.6.2) ----------
//
// Name lookups: clients are told to use the holder's tunnel address (100.88.0.1) as
// their DNS server. Before 0.6.2 they kept the phone network's own DNS server, which
// with "Internet through the holder" on was sent into the tunnel and dialled from
// home: a mobile carrier's resolver (often IPv6, which the tunnel does not carry, or
// a carrier-private 10.x address) does not answer from there, so every name failed
// and the VPN looked connected but reached nothing. The holder now answers those
// lookups itself, through its own resolver (so names on the home network work too).
// The tunnel carries IPv4 only, so AAAA questions get an empty answer: apps then use
// IPv4 at once instead of trying IPv6 addresses they cannot reach.
//
// Diagnostics: the holder keeps counters and the last flows per client address, so
// "connected but nothing works" can be told apart from "nothing arrives".

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type vpnFlow struct {
	At     int64  `json:"at"`
	IP     string `json:"ip"`
	Proto  string `json:"proto"`
	Dst    string `json:"dst"`
	Result string `json:"result"`
}

type vpnCounters struct {
	TCPOK, TCPFail, TCPBlocked int64
	UDP, UDPBlocked            int64
	DNS, DNSFail               int64
	First, Last                int64
}

var vpnDiag struct {
	mu    sync.Mutex
	per   map[string]*vpnCounters
	flows []vpnFlow
	wg    []string // WireGuard's log: handshakes received, answered, refused (0.6.3)
	inits int64    // handshake initiations received since start
	resp  int64    // handshake responses sent
}

// wgLog keeps the last lines of WireGuard's log, without the keep-alive chatter.
func wgLog(f string, v ...any) {
	msg := fmt.Sprintf(f, v...)
	l := strings.ToLower(msg)
	if strings.Contains(l, "keepalive") || strings.Contains(l, "sending keepalive") {
		return
	}
	d := &vpnDiag
	d.mu.Lock()
	defer d.mu.Unlock()
	if strings.Contains(l, "received handshake initiation") {
		d.inits++
	}
	if strings.Contains(l, "sending handshake response") {
		d.resp++
	}
	d.wg = append(d.wg, time.Now().Format("15:04:05")+" "+msg)
	if len(d.wg) > 60 {
		d.wg = d.wg[len(d.wg)-60:]
	}
}

func vpnNote(ip, proto, dst, result string) {
	d := &vpnDiag
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.per == nil {
		d.per = map[string]*vpnCounters{}
	}
	c := d.per[ip]
	if c == nil {
		c = &vpnCounters{First: time.Now().Unix()}
		d.per[ip] = c
	}
	c.Last = time.Now().Unix()
	switch proto + ":" + result {
	case "tcp:ok":
		c.TCPOK++
	case "tcp:blocked":
		c.TCPBlocked++
	case "udp:ok":
		c.UDP++
	case "udp:blocked":
		c.UDPBlocked++
	case "dns:ok":
		c.DNS++
	default:
		if proto == "tcp" {
			c.TCPFail++
		} else if proto == "dns" {
			c.DNSFail++
		}
	}
	// keep every failure, but only a sample of the successes, so the list shows problems
	if result == "ok" && proto != "dns" && len(d.flows) > 0 && d.flows[len(d.flows)-1].Result == "ok" && d.flows[len(d.flows)-1].IP == ip {
		return
	}
	d.flows = append(d.flows, vpnFlow{time.Now().Unix(), ip, proto, dst, result})
	if len(d.flows) > 200 {
		d.flows = d.flows[len(d.flows)-200:]
	}
}

// dnsUpstreams: the holder's own name servers, when it has a resolv.conf (Linux,
// Synology, Pi). Elsewhere (Windows) lookups go through the system resolver.
func dnsUpstreams() []string {
	out := []string{}
	// 0.7.6: the site's own Pi-hole first, so VPN clients are filtered as at home
	if ph, _ := piholeUpstream.Load().(string); ph != "" {
		out = append(out, ph)
	}
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return out
	}
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) >= 2 && f[0] == "nameserver" {
			if ip, err := netip.ParseAddr(f[1]); err == nil && !strings.HasPrefix(f[1], "100.88.") {
				out = append(out, net.JoinHostPort(ip.String(), "53"))
			}
		}
	}
	return out
}

// vpnDNSAnswer answers one DNS query from a client. ok is false when the name could
// not be resolved at all (counted for the diagnostics; the client still gets a reply).
func vpnDNSAnswer(q []byte) (reply []byte, name string, ok bool) {
	var p dnsmessage.Parser
	h, err := p.Start(q)
	if err != nil {
		return nil, "", false
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) == 0 {
		return nil, "", false
	}
	qq := qs[0]
	name = strings.TrimSuffix(qq.Name.String(), ".")
	if qq.Type != dnsmessage.TypeAAAA {
		// forward as is to the holder's resolver: every record type, CNAMEs and TTLs kept
		for _, up := range dnsUpstreams() {
			c, err := net.DialTimeout("udp", up, 2*time.Second)
			if err != nil {
				continue
			}
			c.SetDeadline(time.Now().Add(3 * time.Second))
			buf := make([]byte, 4096)
			if _, err = c.Write(q); err == nil {
				var n int
				if n, err = c.Read(buf); err == nil && n > 12 {
					c.Close()
					rc := dnsmessage.RCode(buf[3] & 0x0f)
					return buf[:n], name, rc == dnsmessage.RCodeSuccess || rc == dnsmessage.RCodeNameError
				}
			}
			c.Close()
		}
	}
	// answer ourselves: A through the system resolver, nothing for other types
	rh := dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true, RCode: dnsmessage.RCodeSuccess}
	b := dnsmessage.NewBuilder(nil, rh)
	b.EnableCompression()
	b.StartQuestions()
	b.Question(qq)
	b.StartAnswers()
	ok = true
	if qq.Type == dnsmessage.TypeA && qq.Class == dnsmessage.ClassINET {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
		cancel()
		if err != nil {
			ok = false
			var de *net.DNSError
			if asDNSErr(err, &de) && de.IsNotFound {
				ok = true
				rh.RCode = dnsmessage.RCodeNameError
				b = dnsmessage.NewBuilder(nil, rh)
				b.StartQuestions()
				b.Question(qq)
				b.StartAnswers()
			}
		}
		for _, ip := range ips {
			if ip.Is4() || ip.Is4In6() {
				b.AResource(dnsmessage.ResourceHeader{Name: qq.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: ip.Unmap().As4()})
			}
		}
	}
	out, err := b.Finish()
	if err != nil {
		return nil, name, false
	}
	return out, name, ok
}

func asDNSErr(err error, de **net.DNSError) bool {
	if e, ok := err.(*net.DNSError); ok {
		*de = e
		return true
	}
	return false
}

var vpnDNSSem = make(chan struct{}, 64)

// serveVPNDNS answers lookups sent to the holder's tunnel address on one UDP flow.
func serveVPNDNS(in net.Conn, client string) {
	defer in.Close()
	buf := make([]byte, 4096)
	for {
		in.SetReadDeadline(time.Now().Add(60 * time.Second))
		n, err := in.Read(buf)
		if err != nil {
			return
		}
		q := append([]byte(nil), buf[:n]...)
		select {
		case vpnDNSSem <- struct{}{}:
		default:
			continue
		}
		go func() {
			defer func() { <-vpnDNSSem }()
			r, name, ok := vpnDNSAnswer(q)
			res := "ok"
			if !ok {
				res = "no answer"
			}
			vpnNote(client, "dns", name, res)
			if r != nil {
				in.Write(r)
			}
		}()
	}
}

// hVPNDiag: what the holder sees, for the VPN screen's Diagnostics (and for support).
func (a *App) hVPNDiag(w http.ResponseWriter, r *http.Request, c *Ctx) {
	hs, eps := vpnPeerState()
	a.mu.Lock()
	h := a.roleHolder("vpn")
	me := a.node.NodeID
	all := c.U.can("users.manage", "*")
	type pi struct {
		Name, IP, User string
		Handshake      int64
		Allowed        bool
		// where the peer's packets came from, and so where the answers go (0.7.7)
		From string `json:",omitempty"`
	}
	peers := []pi{}
	ips := map[string]bool{}
	for _, p := range a.vpnPeersLocked(false) {
		if p.User != c.Name && !all {
			continue
		}
		peers = append(peers, pi{p.Name, p.IP, p.User, hs[p.Pub], vpnAllowed(a.userRec(p.User)), eps[p.Pub]})
		ips[p.IP] = true
	}
	var hn *NodeRec
	if n := decode[NodeRec](a.recGet("node", h)); n != nil {
		hn = n
	}
	upnp := a.node.UPnP
	a.mu.Unlock()
	out := map[string]any{"device": a.node.Name, "isHolder": h == me, "holder": h, "peers": peers, "time": time.Now().Unix(), "version": version}
	if hn != nil {
		out["holderName"], out["ddns"], out["publicIP"] = hn.Name, hn.DDNS, hn.PublicIP
		nets := []string{}
		for _, x := range hn.Nets {
			nets = append(nets, x.IP)
		}
		out["holderAddrs"] = nets
	}
	if h != me {
		hnName, _ := out["holderName"].(string)
		if hnName == "" {
			hnName = h
		}
		out["note"] = "This device is not the Cluster Master; ask " + hnName + " for its view."
		writeJSON(w, 200, out)
		return
	}
	vpnSrv.mu.Lock()
	out["running"], out["error"], out["upnpWanted"], out["upnpMapped"] = vpnSrv.dev != nil, vpnSrv.err, upnp, vpnSrv.upnp
	if !vpnSrv.since.IsZero() {
		out["since"] = vpnSrv.since.Unix()
	}
	vpnSrv.mu.Unlock()
	out["dnsUpstreams"] = dnsUpstreams()
	// 0.8.2: where internet answers leave from, and where outside connections arrive
	out["outIP"] = outboundIP()
	if ip, via, at := inboundAddr(); ip != "" {
		out["inIP"], out["inVia"], out["inAt"] = ip, via, at.Unix()
	}
	d := &vpnDiag
	d.mu.Lock()
	per := map[string]vpnCounters{}
	flows := []vpnFlow{}
	for ip, cc := range d.per {
		if ips[ip] {
			per[ip] = *cc
		}
	}
	for _, f := range d.flows {
		if ips[f.IP] {
			flows = append(flows, f)
		}
	}
	d.mu.Unlock()
	if len(flows) > 80 {
		flows = flows[len(flows)-80:]
	}
	out["counters"], out["flows"] = per, flows
	d.mu.Lock()
	out["wireguardLog"] = append([]string{}, d.wg...)
	inits, resp := d.inits, d.resp
	d.mu.Unlock()
	out["handshakesReceived"], out["handshakesAnswered"] = inits, resp
	// the router the holder maps its ports on: when its own internet address is a private
	// one, there is a second router in front of it (double NAT) that UPnP cannot reach
	rext, rerr := upnpExternalIP()
	out["routerExternalIP"] = rext
	if rerr != nil {
		out["routerError"] = rerr.Error()
	}
	if m := upnpEntry(vpnPort, "UDP"); m != nil {
		out["routerMapping"] = m
	}
	adv := []string{}
	doubleNAT := false
	if ip := net.ParseIP(rext); ip != nil && (ip.IsPrivate() || strings.HasPrefix(rext, "100.")) {
		doubleNAT = true
		adv = append(adv, fmt.Sprintf("Double NAT: the router %s maps ports on has the address %s on its internet side, so another router is in front of it. "+
			"UPnP opened UDP %d only on the inner one. On the outer router (the one with the internet connection, e.g. your ASUS), forward UDP %d to %s "+
			"(the inner router), or put the inner router in access-point/bridge mode.", out["holderName"], rext, vpnPort, vpnPort, rext))
	}
	if inits == 0 {
		if !doubleNAT {
			adv = append(adv, fmt.Sprintf("No handshake has reached %s since it started (%s). The phone's packets stop before it: the router does not pass UDP %d to it, "+
				"or a firewall drops it (on a Synology: Control Panel › Security › Firewall, allow UDP %d).", out["holderName"], time.Unix(asInt64(out["since"]), 0).Format("15:04"), vpnPort, vpnPort))
		}
	} else if resp == 0 {
		adv = append(adv, "Handshakes arrive but are not answered: the phone's key is not accepted. Switch the VPN off and on in the app to register it again.")
	} else {
		adv = append(adv, fmt.Sprintf("%d handshakes arrived and %d were answered: if the phone still shows none, the answers are lost on the way back (a router or firewall that passes UDP in but not out).", inits, resp))
		// 0.8.2: the commonest cause: two ports on the home network, answers leave by the other one
		if s := splitPathAdviceLive(hn); s != "" {
			adv = append(adv, s)
		}
		for _, p := range peers {
			if p.From != "" && p.Handshake == 0 {
				adv = append(adv, vpnFromAdvice(p.Name, p.From))
			}
		}
	}
	if ub, a2 := a.vpnUDPBufDiag(); ub != nil {
		out["udpBuffers"] = ub
		if a2 != "" {
			adv = append(adv, a2)
		}
	}
	out["advice"] = adv
	// can the holder itself reach the internet and resolve names?
	test := map[string]string{}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	if ips, err := net.DefaultResolver.LookupHost(ctx, "example.com"); err != nil {
		test["dns example.com"] = "failed: " + err.Error()
	} else {
		test["dns example.com"] = strings.Join(ips, ", ")
	}
	cancel()
	for _, dst := range []string{"1.1.1.1:443", "8.8.8.8:53"} {
		t0 := time.Now()
		if cn, err := net.DialTimeout("tcp", dst, 3*time.Second); err != nil {
			test["tcp "+dst] = "failed: " + err.Error()
		} else {
			cn.Close()
			test["tcp "+dst] = "ok in " + time.Since(t0).Round(time.Millisecond).String()
		}
	}
	out["holderTest"] = test
	// 0.7.7: HTTPS: the site's own certificate, and the web pages of the routers this device
	// hosts as addons (where HTTP may be sent on to HTTPS, or the certificate may be wrong)
	hctx, hcancel := context.WithTimeout(r.Context(), 12*time.Second)
	ddns := ""
	if hn != nil {
		ddns = hn.DDNS
	}
	checks := map[string]any{"site": a.siteHTTPSCheck(hctx, ddns)}
	a.mu.Lock()
	routers := map[string]string{}
	for _, rr := range a.recList("connector") {
		if cr := decode[ConnRec](rr); cr != nil && cr.Type == "asus" && cr.Settings["url"] != "" && a.connectorHost(*cr) == me {
			routers[cr.Name] = cr.Settings["url"]
		}
	}
	a.mu.Unlock()
	for n, u := range routers {
		checks["router "+n] = a.httpsCheck(hctx, u, "")
	}
	hcancel()
	out["https"] = checks
	writeJSON(w, 200, out)
}

// vpnFromAdvice explains the address a peer's handshakes came from when none completes:
// a private sender means the packets were rewritten on the way in (the router or another
// box in front of the holder), so the answers go back to that box, not to the phone.
func vpnFromAdvice(name, from string) string {
	ap, err := netip.ParseAddrPort(from)
	if err != nil {
		return fmt.Sprintf("%s's handshakes come from %s.", name, from)
	}
	ip := ap.Addr().Unmap()
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	switch {
	case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast():
		return fmt.Sprintf("%s's handshakes reach this device from %s, a home-network address, not the phone's internet address. "+
			"Something in front of it rewrites the sender (the router's NAT loopback or 'masquerade' on the forwarding rule, a second router, a proxy or a UDP relay), "+
			"and the answers go back to %s, which drops them. Forward UDP %d straight to this device without rewriting the sender.", name, from, from, vpnPort)
	case cgnat.Contains(ip):
		return fmt.Sprintf("%s's handshakes come from %s, a carrier-grade NAT address: they did not arrive over the internet the usual way, so the answers cannot find their way back.", name, from)
	}
	return fmt.Sprintf("%s's handshakes come from %s and the answers are sent there. If that is not the phone's mobile network (compare its public address, e.g. on a what-is-my-IP page with the VPN off), "+
		"the packets are relayed or rewritten on the way in. If it is, the answers leave this device and are dropped by the router on the way out, "+
		"or by the mobile network (try the phone on another Wi-Fi to tell which).", name, from)
}

func asInt64(v any) int64 {
	if n, ok := v.(int64); ok {
		return n
	}
	return 0
}
