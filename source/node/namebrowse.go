package main

// ---------- the network name browser (0.9.3) ----------
//
// The Cluster Master is the cluster's "master browser" for the names of everything on
// the home network, not only Action Tunnel devices. Every five minutes it asks each
// address around it, over UDP only, in three ways:
//
//   - NetBIOS: a node status query (NBSTAT, UDP 137) gives the Windows/Samba computer
//     name and its workgroup.
//   - mDNS: a reverse lookup (x.x.x.x.in-addr.arpa) sent to 224.0.0.251 with a
//     one-shot port, so each Apple, Linux (Avahi), printer or phone answers straight back.
//   - dnsmasq: the router's DNS (dnsmasq on ASUS, OpenWrt, Pi-hole and most home routers)
//     knows the name every DHCP client gave, so each address is looked up on the
//     gateway directly; a dnsmasq leases file on this device is read too, and an ASUS
//     router addon adds its client list (names from its dnsmasq leases and nicknames).
//
// Other devices ask the Cluster Master for its table (GET /api/names); when it does not
// answer they browse themselves. Tools › Devices on this network uses the table.

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type netName struct {
	IP        string `json:"ip"`
	MAC       string `json:"mac,omitempty"`
	Name      string `json:"name"` // the best of the names below
	NetBIOS   string `json:"netbios,omitempty"`
	Workgroup string `json:"workgroup,omitempty"`
	MDNS      string `json:"mdns,omitempty"`
	DHCP      string `json:"dhcp,omitempty"` // dnsmasq leases or the router's client list
	DNS       string `json:"dns,omitempty"`  // the gateway's (or this device's) DNS
	Seen      int64  `json:"seen"`
	// what the device says about itself (devinfo.go), filled in when the table is sent
	Info *devInfo `json:"info,omitempty"`
}

// best: a name a person gave (router nickname, DHCP host name) first, then mDNS, which
// keeps the case, then NetBIOS (always upper case, 15 letters), then plain DNS.
func (n *netName) best() string {
	for _, s := range []string{n.DHCP, n.MDNS, n.NetBIOS, n.DNS} {
		if s != "" {
			return s
		}
	}
	return ""
}

var nameBrowser = struct {
	sync.Mutex
	m       map[string]*netName // by IP
	at      time.Time           // the last browse that changed the table
	fullAt  time.Time           // the last browse of every address
	running chan struct{}
}{m: map[string]*netName{}}

// routerClients: names the ASUS addon's client list gave, by MAC (dnsmasq leases there).
var routerClients sync.Map // mac -> [2]string{ip, name}

func noteRouterClient(mac, ip, name string) {
	mac = strings.ToLower(strings.TrimSpace(mac))
	ip, name = strings.TrimSpace(ip), strings.TrimSpace(name)
	if mac == "" || ip == "" || name == "" || name == "<nil>" || strings.EqualFold(name, mac) {
		return
	}
	routerClients.Store(mac, [2]string{ip, name})
}

// ---- NetBIOS node status (RFC 1002 4.2.17/4.2.18)

var nbstatQ = func() []byte {
	q := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0x20}
	name := make([]byte, 16)
	name[0] = '*'
	for _, c := range name {
		q = append(q, 'A'+c>>4, 'A'+c&0x0f)
	}
	return append(q, 0, 0, 0x21, 0, 1)
}()

type nbInfo struct{ Name, Group string }

// parseNBSTAT reads a node status answer: the first unique name with suffix 00
// (the computer) and the first group name with suffix 00 (the workgroup or domain).
func parseNBSTAT(b []byte) (nbInfo, bool) {
	var out nbInfo
	if len(b) < 12 || binary.BigEndian.Uint16(b[6:8]) == 0 {
		return out, false
	}
	i := 12
	switch {
	case i < len(b) && b[i]&0xc0 == 0xc0:
		i += 2
	default:
		for i < len(b) && b[i] != 0 {
			i += int(b[i]) + 1
		}
		i++
	}
	i += 2 + 2 + 4 + 2 // type, class, ttl, rdlength
	if i >= len(b) {
		return out, false
	}
	n := int(b[i])
	i++
	for k := 0; k < n && i+18 <= len(b); k, i = k+1, i+18 {
		nm := strings.TrimRight(string(b[i:i+15]), " \x00")
		suffix, group := b[i+15], b[i+16]&0x80 != 0
		if suffix != 0 || nm == "" || !printable(nm) {
			continue
		}
		if group && out.Group == "" {
			out.Group = nm
		} else if !group && out.Name == "" {
			out.Name = nm
		}
	}
	return out, out.Name != ""
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func nbstatQuery(ips []string, timeout time.Duration) map[string]nbInfo {
	out := map[string]nbInfo{}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return out
	}
	defer c.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if inf, ok := parseNBSTAT(buf[:n]); ok {
				out[from.IP.String()] = inf
			}
		}
	}()
	for k, ip := range ips {
		q := append([]byte(nil), nbstatQ...)
		binary.BigEndian.PutUint16(q, uint16(k+1))
		c.WriteToUDP(q, &net.UDPAddr{IP: net.ParseIP(ip), Port: 137})
		if k%32 == 31 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	c.SetReadDeadline(time.Now().Add(timeout))
	<-done
	return out
}

// ---- reverse lookups (mDNS one-shot, and plain DNS on the gateway)

func arpaName(ip string) string {
	v := net.ParseIP(ip).To4()
	if v == nil {
		return ""
	}
	return strconv.Itoa(int(v[3])) + "." + strconv.Itoa(int(v[2])) + "." + strconv.Itoa(int(v[1])) + "." + strconv.Itoa(int(v[0])) + ".in-addr.arpa."
}

func arpaIP(name string) string {
	f := strings.Split(strings.TrimSuffix(strings.ToLower(name), ".in-addr.arpa."), ".")
	if len(f) != 4 {
		return ""
	}
	ip := net.ParseIP(f[3] + "." + f[2] + "." + f[1] + "." + f[0])
	if ip == nil {
		return ""
	}
	return ip.String()
}

func ptrQuery(id uint16, ip string, unicastBit bool) []byte {
	n, err := dnsmessage.NewName(arpaName(ip))
	if err != nil {
		return nil
	}
	cls := dnsmessage.ClassINET
	if unicastBit {
		cls |= 0x8000
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: !unicastBit})
	b.StartQuestions()
	b.Question(dnsmessage.Question{Name: n, Type: dnsmessage.TypePTR, Class: cls})
	m, _ := b.Finish()
	return m
}

// parsePTRAnswers: the in-addr.arpa PTR records of a DNS or mDNS answer, by IP.
func parsePTRAnswers(b []byte) map[string]string {
	out := map[string]string{}
	var p dnsmessage.Parser
	if _, err := p.Start(b); err != nil {
		return out
	}
	p.SkipAllQuestions()
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			break
		}
		if h.Type != dnsmessage.TypePTR {
			p.SkipAnswer()
			continue
		}
		rr, err := p.PTRResource()
		if err != nil {
			break
		}
		if ip := arpaIP(h.Name.String()); ip != "" {
			out[ip] = cleanHost(rr.PTR.String())
		}
	}
	return out
}

// cleanHost: "nas.local." -> "nas", "pc.lan." -> "pc"; a name that is only the
// address spelled out (some routers answer 192-168-1-5) is no name at all.
func cleanHost(s string) string {
	s = strings.TrimSuffix(s, ".")
	for _, suf := range []string{".local", ".lan", ".home", ".localdomain", ".home.arpa", ".router.asus.com"} {
		if strings.HasSuffix(strings.ToLower(s), suf) {
			s = s[:len(s)-len(suf)]
			break
		}
	}
	if s == "" || strings.Count(s, "-") == 3 && net.ParseIP(strings.ReplaceAll(s, "-", ".")) != nil || net.ParseIP(s) != nil {
		return ""
	}
	return s
}

func ptrSweep(server *net.UDPAddr, ips []string, unicastBit bool, timeout time.Duration) map[string]string {
	out := map[string]string{}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return out
	}
	defer c.Close()
	want := map[string]bool{}
	for _, ip := range ips {
		want[ip] = true
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 9000)
		for {
			n, _, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			for ip, h := range parsePTRAnswers(buf[:n]) {
				if want[ip] && h != "" && out[ip] == "" {
					out[ip] = h
				}
			}
		}
	}()
	for k, ip := range ips {
		if m := ptrQuery(uint16(k+1), ip, unicastBit); m != nil {
			c.WriteToUDP(m, server)
		}
		if k%32 == 31 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	c.SetReadDeadline(time.Now().Add(timeout))
	<-done
	return out
}

// dnsmasqLeases reads a dnsmasq leases file on this device (a Pi or Linux box that is
// the DHCP server): "expiry mac ip hostname client-id".
func dnsmasqLeases() map[string][2]string {
	out := map[string][2]string{}
	for _, p := range []string{"/var/lib/misc/dnsmasq.leases", "/var/lib/dnsmasq/dnsmasq.leases", "/tmp/dnsmasq.leases", "/etc/pihole/dhcp.leases"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			x := strings.Fields(sc.Text())
			if len(x) >= 4 && x[3] != "*" && net.ParseIP(x[2]) != nil {
				out[x[2]] = [2]string{strings.ToLower(x[1]), x[3]}
			}
		}
		f.Close()
	}
	return out
}

// ---- one browse

// browseTargets: every address of the /24 (or smaller) around each home-network adapter.
func browseTargets() ([]string, map[string]bool) {
	seen, self := map[string]bool{}, map[string]bool{}
	ips := []string{}
	for _, n := range localNets() {
		ip := net.ParseIP(n.IP).To4()
		if ip == nil {
			continue
		}
		self[n.IP] = true
		mask := n.Mask
		if mask < 24 {
			mask = 24
		}
		size := 1 << (32 - mask)
		base := binary.BigEndian.Uint32(ip) &^ uint32(size-1)
		for i := 1; i < size-1; i++ {
			v := make(net.IP, 4)
			binary.BigEndian.PutUint32(v, base+uint32(i))
			if s := v.String(); !seen[s] {
				seen[s] = true
				ips = append(ips, s)
			}
		}
	}
	return ips, self
}

// browseNames asks the given addresses (every home address when nil) for their names.
func browseNames(ips []string) map[string]*netName {
	if ips == nil {
		ips, _ = browseTargets()
	}
	var nb map[string]nbInfo
	var md, gw, lo map[string]string
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); nb = nbstatQuery(ips, 2*time.Second) }()
	go func() {
		defer wg.Done()
		md = ptrSweep(&net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}, ips, true, 2*time.Second)
	}()
	go func() {
		defer wg.Done()
		if g := net.ParseIP(defaultGateway()); g != nil {
			gw = ptrSweep(&net.UDPAddr{IP: g, Port: 53}, ips, false, 2*time.Second)
		}
		// a dnsmasq (or Pi-hole) on this device answers on 127.0.0.1
		if _, err := os.Stat("/etc/dnsmasq.conf"); err == nil {
			lo = ptrSweep(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53}, ips, false, 1500*time.Millisecond)
		}
	}()
	wg.Wait()
	arp := arpTable()
	for _, n := range localNets() {
		arp[n.IP] = n.MAC
	}
	leases := dnsmasqLeases()
	now := time.Now().Unix()
	out := map[string]*netName{}
	get := func(ip string) *netName {
		e := out[ip]
		if e == nil {
			e = &netName{IP: ip, MAC: arp[ip], Seen: now}
			out[ip] = e
		}
		return e
	}
	for ip, v := range nb {
		e := get(ip)
		e.NetBIOS, e.Workgroup = v.Name, v.Group
	}
	for ip, h := range md {
		get(ip).MDNS = h
	}
	for _, m := range []map[string]string{gw, lo} {
		for ip, h := range m {
			if e := get(ip); e.DNS == "" {
				e.DNS = h
			}
		}
	}
	for ip, l := range leases {
		if _, live := arp[ip]; live || out[ip] != nil {
			e := get(ip)
			e.DHCP = l[1]
			if e.MAC == "" {
				e.MAC = l[0]
			}
		}
	}
	routerClients.Range(func(k, v any) bool {
		c := v.([2]string)
		if _, live := arp[c[0]]; live || out[c[0]] != nil {
			e := get(c[0])
			e.DHCP = c[1]
			if e.MAC == "" {
				e.MAC = k.(string)
			}
		}
		return true
	})
	for _, e := range out {
		e.Name = e.best()
	}
	return out
}

// refreshNames runs one full browse (or waits for the one already running) and merges
// it into the table. Names not heard again are kept for a week, so a sleeping PC keeps
// its name.
func refreshNames() { refreshNamesOf(nil) }

// newAddresses: addresses in the ARP table that the name table does not know yet, the
// devices that joined the home network since the last browse.
func newAddresses() []string {
	all, self := browseTargets()
	home := map[string]bool{}
	for _, ip := range all {
		home[ip] = true
	}
	nameBrowser.Lock()
	defer nameBrowser.Unlock()
	var out []string
	for ip := range arpTable() {
		if home[ip] && !self[ip] && nameBrowser.m[ip] == nil {
			out = append(out, ip)
		}
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i], out[j]) })
	return out
}

// refreshNamesOf: a browse of only these addresses (nil: all of them).
func refreshNamesOf(only []string) {
	nameBrowser.Lock()
	if ch := nameBrowser.running; ch != nil {
		nameBrowser.Unlock()
		<-ch
		return
	}
	ch := make(chan struct{})
	nameBrowser.running = ch
	nameBrowser.Unlock()
	fresh := browseNames(only)
	nameBrowser.Lock()
	cut := time.Now().Add(-7 * 24 * time.Hour).Unix()
	for ip, e := range nameBrowser.m {
		if e.Seen < cut {
			delete(nameBrowser.m, ip)
		}
	}
	for ip, e := range fresh {
		if old := nameBrowser.m[ip]; old != nil && old.MAC != "" && e.MAC != "" && old.MAC != e.MAC {
			delete(nameBrowser.m, ip) // the address went to another device
		}
		nameBrowser.m[ip] = e
	}
	if only == nil {
		nameBrowser.at, nameBrowser.fullAt = time.Now(), time.Now()
	} else if len(fresh) > 0 {
		nameBrowser.at = time.Now() // new names: the announcer looks again
	}
	nameBrowser.running = nil
	nameBrowser.Unlock()
	close(ch)
}

func nameTable() ([]netName, time.Time) {
	nameBrowser.Lock()
	defer nameBrowser.Unlock()
	out := make([]netName, 0, len(nameBrowser.m))
	for _, e := range nameBrowser.m {
		if e.Name != "" {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	return out, nameBrowser.at
}

// Local Network Discovery timing (0.9.10). Asking all 254 addresses every five minutes
// was more than needed: most devices on a home network never change their name. Now the
// Cluster Master asks every address every 30 minutes, and every five minutes asks only
// the addresses that newly appeared in its ARP table, so a new device still shows up
// within five minutes.
const (
	nameFullEvery = 30 * time.Minute
	nameNewEvery  = 5 * time.Minute
)

// nameBrowseLoop: only the Cluster Master browses on its own.
func (a *App) nameBrowseLoop() {
	time.Sleep(45 * time.Second)
	for {
		a.mu.Lock()
		me := a.routerDutyLocked() // updstagger.go: not during a short stand-in
		a.mu.Unlock()
		if me {
			nameBrowser.Lock()
			full := time.Since(nameBrowser.fullAt) >= nameFullEvery
			nameBrowser.Unlock()
			if full {
				refreshNames()
			} else if ips := newAddresses(); len(ips) > 0 {
				refreshNamesOf(ips)
			}
			// ask new devices about themselves, also with announcing off
			names, _ := nameTable()
			self := map[string]bool{}
			for _, n := range localNets() {
				self[n.IP] = true
			}
			devFacts(namedDevices(names, self, annNets()))
		}
		time.Sleep(nameNewEvery)
	}
}

type namesView struct {
	Names   []netName `json:"names"`
	At      int64     `json:"at"`
	By      string    `json:"by"`              // the device that browsed
	Local   bool      `json:"local,omitempty"` // the Cluster Master did not answer
	Browser string    `json:"browser"`         // the master browser's name
	// Announce (0.9.9): what the Cluster Master shows in Windows' Network view
	Announce *annStatus `json:"announce,omitempty"`
}

func (a *App) localNamesView(refresh bool) namesView {
	_, at := nameTable()
	nameBrowser.Lock()
	fullAt := nameBrowser.fullAt
	nameBrowser.Unlock()
	if refresh || at.IsZero() || time.Since(fullAt) > nameFullEvery+5*time.Minute {
		refreshNames()
	}
	l, at := nameTable()
	a.mu.Lock()
	self := a.node.NodeID
	off := a.settings().NetAnnounceOff && a.settings().NetSelfAnnounceOff
	prefs := a.settings().NetAnnounceDevs
	a.mu.Unlock()
	for i, e := range l {
		facts, _ := devFactsCached(e.IP, e.MAC)
		info, _ := devDescribe(facts, e.MAC, prefs[annKey(e)])
		l[i].Info = &info
	}
	st := annStatusNow(off)
	return namesView{Names: l, At: at.Unix(), By: self, Announce: &st}
}

// namesFromMaster: the Cluster Master's table, or this device's own browse when it
// does not answer.
func (a *App) namesFromMaster(refresh bool) namesView {
	a.mu.Lock()
	holder, self := a.relayHolder(), a.node.NodeID
	hname := nameOrID(nil, holder, a)
	a.mu.Unlock()
	if holder != "" && holder != self {
		p := "/api/peer/names"
		if refresh {
			p += "?refresh=1"
		}
		if resp, err := a.peerDo(holder, "GET", p, nil, "", 20*time.Second); err == nil {
			var v namesView
			ok := resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&v) == nil
			resp.Body.Close()
			if ok {
				v.Browser = hname
				return v
			}
		}
		v := a.localNamesView(refresh)
		v.Local, v.Browser = true, hname
		return v
	}
	v := a.localNamesView(refresh)
	v.Browser = hname
	return v
}

func (a *App) hPeerNames(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.localNamesView(r.URL.Query().Get("refresh") == "1"))
}

func (a *App) hNames(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, a.namesFromMaster(r.URL.Query().Get("refresh") == "1"))
}

// namesByIP: the master browser's names for the LAN scan, waiting at most a few seconds.
func (a *App) namesByIP(wait time.Duration) map[string]netName {
	ch := make(chan namesView, 1)
	go func() { ch <- a.namesFromMaster(false) }()
	out := map[string]netName{}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	select {
	case v := <-ch:
		for _, e := range v.Names {
			out[e.IP] = e
		}
	case <-ctx.Done():
	}
	return out
}
