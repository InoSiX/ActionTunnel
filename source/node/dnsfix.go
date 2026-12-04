package main

// ---------- DNS troubleshooter (0.7.8) ----------
//
// Why a name (by default the site's internet name) does not lead to the site: it is asked
// of this device's own DNS, of the site's Pi-hole and of public resolvers, the answers are
// compared with the site's internet address, each address is tried on the port, and the
// certificate served under the name is checked. Each finding comes with advice.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type dnsAnswer struct {
	Server  string   `json:"server"`
	Label   string   `json:"label"`
	Answers []string `json:"answers"`
	CNAME   string   `json:"cname,omitempty"`
	Ms      int64    `json:"ms"`
	Error   string   `json:"error,omitempty"`
	NX      bool     `json:"nx,omitempty"` // the name does not exist there
}

type dnsConnect struct {
	Addr  string `json:"addr"`
	OK    bool   `json:"ok"`
	Ms    int64  `json:"ms"`
	Error string `json:"error,omitempty"`
}

func resolverFor(server string) *net.Resolver {
	if server == "" {
		return net.DefaultResolver
	}
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, n, server)
	}}
}

func dnsAsk(ctx context.Context, server, label, name string) dnsAnswer {
	out := dnsAnswer{Server: server, Label: label, Answers: []string{}}
	if server == "" {
		out.Server = "system"
	}
	res := resolverFor(server)
	t0 := time.Now()
	ips, err := res.LookupIPAddr(ctx, name)
	out.Ms = time.Since(t0).Milliseconds()
	if err != nil {
		var de *net.DNSError
		if errors.As(err, &de) && de.IsNotFound {
			out.NX = true
			out.Error = "the name does not exist (NXDOMAIN)"
		} else if errors.As(err, &de) && de.IsTimeout {
			out.Error = "no answer (timed out)"
		} else {
			out.Error = err.Error()
		}
		return out
	}
	for _, ip := range ips {
		out.Answers = append(out.Answers, ip.IP.String())
	}
	sort.Strings(out.Answers)
	if cn, err := res.LookupCNAME(ctx, name); err == nil && strings.TrimSuffix(cn, ".") != strings.TrimSuffix(name, ".") {
		out.CNAME = strings.TrimSuffix(cn, ".")
	}
	return out
}

func isPrivateIP(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || strings.HasPrefix(s, "100.64.") || ip.IsUnspecified())
}

// POST /api/tools/dnsfix {name, port}: run on the device it is sent to.
func (a *App) hDNSFix(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name string
		Port int
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	site := a.settings().DDNS
	if site == "" {
		site = a.node.DDNSDomain
	}
	pub := a.pubIP
	port := a.node.Port
	if p := a.outsidePortLocked(); p > 0 {
		port = p
	}
	a.mu.Unlock()
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = site
	}
	// an address pasted whole (https://name:port/path) is fine
	if strings.Contains(name, "://") {
		if u, err := url.Parse(name); err == nil {
			name = u.Host
		}
	}
	if h, p, err := net.SplitHostPort(name); err == nil {
		name = h
		if n, _ := strconv.Atoi(p); n > 0 && in.Port == 0 {
			in.Port = n
		}
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" {
		fail(w, 400, "enter a name: this site has no internet name (DDNS) set")
		return
	}
	if !hostRe.MatchString(name) {
		fail(w, 400, "enter a name like home.example.com")
		return
	}
	if in.Port <= 0 || in.Port > 65535 {
		in.Port = port
	}
	isSite := name == strings.ToLower(site)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	servers := [][2]string{{"", "This device's DNS"}}
	for _, u := range dnsUpstreams() {
		servers = append(servers, [2]string{u, "Local DNS " + u})
	}
	servers = append(servers, [2]string{"1.1.1.1:53", "Cloudflare (public)"}, [2]string{"8.8.8.8:53", "Google (public)"}, [2]string{"9.9.9.9:53", "Quad9 (public)"})
	answers := make([]dnsAnswer, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Add(1)
		go func(i int, s [2]string) {
			defer wg.Done()
			qctx, qc := context.WithTimeout(ctx, 6*time.Second)
			answers[i] = dnsAsk(qctx, s[0], s[1], name)
			qc()
		}(i, s)
	}
	wg.Wait()

	// every address any resolver gave, tried on the port
	addrs := map[string]bool{}
	for _, an := range answers {
		for _, ip := range an.Answers {
			addrs[ip] = true
		}
	}
	keys := make([]string, 0, len(addrs))
	for k := range addrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	conns := make([]dnsConnect, len(keys))
	for i, ip := range keys {
		wg.Add(1)
		go func(i int, ip string) {
			defer wg.Done()
			ad := net.JoinHostPort(ip, strconv.Itoa(in.Port))
			t0 := time.Now()
			cn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", ad)
			conns[i] = dnsConnect{Addr: ad, Ms: time.Since(t0).Milliseconds()}
			if err != nil {
				conns[i].Error = err.Error()
				return
			}
			cn.Close()
			conns[i].OK = true
		}(i, ip)
	}
	wg.Wait()

	out := map[string]any{"name": name, "port": in.Port, "siteName": site, "isSite": isSite, "publicIp": pub, "resolvers": answers, "connect": conns, "device": a.node.Name}
	adv := dnsAdvice(name, in.Port, pub, isSite, answers, conns)
	// the certificate served under the name (the name, as a browser asks for it)
	if len(keys) > 0 {
		hctx, hc := context.WithTimeout(ctx, 10*time.Second)
		hk := a.httpsCheck(hctx, "https://"+net.JoinHostPort(name, strconv.Itoa(in.Port)), name)
		hc()
		if isSite && len(hk.Chain) > 0 && hk.Chain[0].SelfSigned {
			// the apps pin the site's own certificate: self-signed is expected there
			keep := []string{"The site's certificate is its own (self-signed): the apps trust it by its fingerprint, browsers warn once. A certificate from a public authority can be installed in Settings."}
			for _, s := range hk.Advice {
				if !strings.Contains(s, "self-signed") && !strings.Contains(s, "would not trust") && !strings.Contains(s, "No problem") {
					keep = append(keep, s)
				}
			}
			hk.Advice = keep
		}
		out["https"] = hk
		for _, s := range hk.Advice {
			if !strings.Contains(s, "No problem") {
				adv = append(adv, "Certificate: "+s)
			}
		}
	}
	if len(adv) == 0 {
		adv = append(adv, "No problem found: "+name+" leads to the right address everywhere, the port answers and the certificate fits.")
	}
	out["advice"] = adv
	writeJSON(w, 200, out)
}

func dnsAdvice(name string, port int, pub string, isSite bool, ans []dnsAnswer, conns []dnsConnect) []string {
	adv := []string{}
	var sys dnsAnswer
	pubAns := map[string]bool{}
	publicOK, publicNX, localFail := 0, 0, []string{}
	for _, a := range ans {
		if a.Server == "system" {
			sys = a
		}
		if strings.Contains(a.Label, "public") {
			if a.NX {
				publicNX++
			} else if a.Error == "" {
				publicOK++
				for _, ip := range a.Answers {
					pubAns[ip] = true
				}
			}
		} else if a.Error != "" && !a.NX {
			localFail = append(localFail, a.Label+": "+a.Error)
		}
	}
	switch {
	case publicNX > 0 && publicOK == 0:
		adv = append(adv, name+" does not exist on the internet (the public resolvers say NXDOMAIN). Check the spelling, and that the name is still registered with your DDNS provider (free DuckDNS/No-IP names expire when not confirmed).")
	case publicOK == 0:
		adv = append(adv, "The public resolvers did not answer for "+name+": this device may not reach the internet's DNS (a firewall blocking port 53), or the name's DNS servers are down.")
	}
	if len(localFail) > 0 {
		adv = append(adv, "Local DNS problem: "+strings.Join(localFail, "; ")+". Devices using that DNS server cannot find names; if it is the Pi-hole, check that it runs (Tools › Pi-hole) or set the router's DNS back to the provider's.")
	}
	if isSite && pub != "" && publicOK > 0 && !pubAns[pub] {
		got := []string{}
		for ip := range pubAns {
			got = append(got, ip)
		}
		sort.Strings(got)
		adv = append(adv, fmt.Sprintf("The internet name points to %s, but the site's internet address is now %s: the DDNS record is out of date. Check the DDNS token in Admin › Settings, or the router's DDNS client. Records can take a few minutes to spread.", strings.Join(got, ", "), pub))
	}
	for ip := range pubAns {
		if isPrivateIP(ip) {
			adv = append(adv, "On the internet the name points to "+ip+", a home-network address: it can only work at home. The DDNS client sent the device's own address instead of the router's internet address (on DuckDNS, leave the IP empty so the provider fills it in).")
			break
		}
	}
	if sys.Error == "" && len(sys.Answers) > 0 && publicOK > 0 {
		same := true
		for _, ip := range sys.Answers {
			if !pubAns[ip] {
				same = false
			}
		}
		if !same {
			adv = append(adv, "This device's DNS gives "+strings.Join(sys.Answers, ", ")+" for the name, the internet gives something else. That is fine when it is a deliberate home-network record (Pi-hole local DNS, the router's hostname list, a hosts file) pointing at the right device; otherwise remove the old record.")
		}
	} else if sys.NX && publicOK > 0 {
		adv = append(adv, "The name exists on the internet but this device's DNS says it does not: its DNS server blocks it (Pi-hole block list, or the router's DNS rebind protection when the answer is a home address). Allow the name there.")
	}
	hasV6 := false
	for ip := range pubAns {
		if strings.Contains(ip, ":") {
			hasV6 = true
		}
	}
	ok4, fail6 := false, false
	for _, c := range conns {
		h, _, _ := net.SplitHostPort(c.Addr)
		if c.OK && !strings.Contains(h, ":") {
			ok4 = true
		}
		if !c.OK && strings.Contains(h, ":") {
			fail6 = true
		}
	}
	if hasV6 && fail6 && ok4 {
		adv = append(adv, "The name also has an IPv6 address (AAAA) that does not answer on port "+strconv.Itoa(port)+". Phones on IPv6 networks try it first and can stall: remove the AAAA record from the DDNS, or allow the port for IPv6 on the router.")
	}
	for _, c := range conns {
		h, _, _ := net.SplitHostPort(c.Addr)
		if !c.OK && pubAns[h] && !strings.Contains(h, ":") {
			if isSite && h == pub {
				adv = append(adv, fmt.Sprintf("%s does not answer on port %d from inside the home. Many routers cannot loop back to their own internet address (NAT loopback / hairpin): away from home it may still work. Check the port forward (TCP %d to the Cluster Master) and use the port check from a phone on mobile data.", c.Addr, port, port))
			} else {
				adv = append(adv, fmt.Sprintf("%s does not answer (%s): the port is not forwarded to it, or a firewall blocks it.", c.Addr, c.Error))
			}
		}
	}
	return adv
}
