package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

type ifInfo struct {
	Name  string `json:"name"`
	MAC   string `json:"mac"`
	IP    string `json:"ip"`
	Bcast string `json:"broadcast"`
	Mask  int    `json:"mask"`
}

// virtualIf: adapters of containers and virtual machines (Docker on a Synology, Hyper-V,
// VirtualBox, VMware). Their addresses lead nowhere from other devices, so they are not
// published (0.6.3: phones tried the VPN at Docker's 172.17.0.1).
func virtualIf(name string) bool {
	n := strings.ToLower(name)
	for _, p := range []string{"docker", "br-", "veth", "virbr", "lxcbr", "lxdbr", "vmnet", "vboxnet", "vethernet", "virtualbox", "vmware", "hyper-v", "tailscale", "zt", "wg", "tun", "tap", "utun"} {
		if strings.HasPrefix(n, p) || (len(p) > 4 && strings.Contains(n, p)) {
			return true
		}
	}
	return false
}

// ifUsable reports whether a network interface is up, connected (carrier/running),
// non-loopback, has an Ethernet MAC, and is not a virtual adapter.
func ifUsable(i net.Interface) bool {
	return i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0 && i.Flags&net.FlagLoopback == 0 && len(i.HardwareAddr) == 6 && !virtualIf(i.Name)
}

func localNets() []ifInfo {
	var out []ifInfo
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if !ifUsable(i) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			n, ok := ad.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := n.IP.To4()
			if ip4 == nil || len(n.Mask) != 4 || ip4.IsLinkLocalUnicast() {
				continue
			}
			b := make(net.IP, 4)
			for k := 0; k < 4; k++ {
				b[k] = ip4[k] | ^n.Mask[k]
			}
			ones, _ := n.Mask.Size()
			out = append(out, ifInfo{Name: i.Name, MAC: i.HardwareAddr.String(), IP: ip4.String(), Bcast: b.String(), Mask: ones})
		}
	}
	return out
}

// ---------- Wake-on-LAN addresses ----------

// WakeMAC is a physical adapter remembered for waking this device, even after it
// was last seen on another adapter (a PC that is on Wi-Fi today keeps its wired MAC).
type WakeMAC struct {
	MAC   string `json:"mac"`
	Bcast string `json:"broadcast"`
	Name  string `json:"name"`
	Wired bool   `json:"wired"`
}

var (
	virtualAdapter    = regexp.MustCompile(`(?i)vethernet|vmware|virtualbox|hyper-v|loopback|bluetooth|tap|wireguard|tailscale|zerotier|docker|^veth|^br-|^virbr|^wg|^tun|^utun|npcap|vpn`)
	wirelessAdapterRe = regexp.MustCompile(`(?i)wi-?fi|wireless|wlan|^wl`)
)

func wirelessAdapter(name string) bool {
	if fileExists("/sys/class/net/" + name + "/wireless") {
		return true
	}
	return wirelessAdapterRe.MatchString(name)
}

// updateWakeMACs merges the current physical adapters into the remembered list. Caller holds a.mu.
func (a *App) updateWakeMACs() {
	list := append([]WakeMAC{}, a.node.WakeMACs...)
	for _, n := range localNets() {
		if virtualAdapter.MatchString(n.Name) {
			continue
		}
		w := WakeMAC{MAC: n.MAC, Bcast: n.Bcast, Name: n.Name, Wired: !wirelessAdapter(n.Name)}
		found := false
		for i := range list {
			if list[i].MAC == w.MAC {
				list[i], found = w, true
			}
		}
		if !found {
			list = append(list, w)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Wired && !list[j].Wired })
	if len(list) > 6 {
		list = list[:6]
	}
	if !equalJSON(list, a.node.WakeMACs) {
		a.node.WakeMACs = list
		a.saveNode()
	}
}

// ---------- node beacons ----------

type beacon struct {
	AT   int      `json:"at"`
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Port int      `json:"port"`
	Site string   `json:"site"`
	SN   string   `json:"sn,omitempty"` // site name
	TS   int64    `json:"ts"`
	MAC  string   `json:"mac,omitempty"`
	Nets []ifInfo `json:"nets"`
	Ask  bool     `json:"q,omitempty"` // "answer me": just started, woke, moved, or not set up
	from string
	seen time.Time
}

func (a *App) beaconMAC(b beacon) string {
	m := hmac.New(sha256.New, a.node.SiteKey)
	fmt.Fprintf(m, "%s|%s|%d|%s|%d", b.ID, b.Name, b.Port, b.Site, b.TS)
	return hex.EncodeToString(m.Sum(nil))
}

// recordBeaconLocked stores an unpaired LAN beacon, pruning stale entries and evicting
// the oldest entry at cap instead of refusing new devices. Caller holds a.mu.
func (a *App) recordBeaconLocked(b beacon, from string, now time.Time) {
	if a.beacons == nil {
		a.beacons = map[string]beacon{}
	}
	for id, old := range a.beacons {
		if now.Sub(old.seen) >= 30*time.Second {
			delete(a.beacons, id)
		}
	}
	if _, exists := a.beacons[b.ID]; !exists && len(a.beacons) >= 64 {
		oldestID := ""
		var oldestTime time.Time
		for id, old := range a.beacons {
			if oldestID == "" || old.seen.Before(oldestTime) {
				oldestID, oldestTime = id, old.seen
			}
		}
		if oldestID != "" {
			delete(a.beacons, oldestID)
		}
	}
	b.from, b.seen = from, now
	a.beacons[b.ID] = b
}

// discoveryRestart reopens the discovery socket, e.g. after a wake from sleep.
var discoveryRestart = make(chan struct{}, 1)

// discovery keeps the LAN beacon running for the life of the service. The socket is
// reopened when it fails or after a wake: before 0.5 one read error (on Windows a
// UDP read returns WSAECONNRESET after an ICMP "port unreachable", and sleep can
// invalidate the socket) ended discovery until the service restarted, and the
// device then looked asleep to the others.
func (a *App) discovery() {
	for {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: discoveryPort})
		if err != nil {
			logf("discovery: %v; trying again in 10 seconds", err)
			time.Sleep(10 * time.Second)
			continue
		}
		done := make(chan struct{})
		go func() {
			select {
			case <-discoveryRestart:
			case <-done:
			}
			c.Close()
		}()
		a.discoveryOn(c)
		close(done)
		time.Sleep(time.Second)
	}
}

func (a *App) discoveryOn(c *net.UDPConn) {
	stop := make(chan struct{})
	defer close(stop)
	heard := make(chan struct{}, 1) // a device of this cluster was heard
	go a.announce(c, stop, heard)
	answered := map[string]time.Time{}
	// answer sends this device's beacon straight back, at most every 2 seconds to one address
	answer := func(to *net.UDPAddr) {
		now := time.Now()
		if now.Sub(answered[to.IP.String()]) < 2*time.Second {
			return
		}
		if len(answered) >= 64 {
			clear(answered)
		}
		answered[to.IP.String()] = now
		b, _ := a.ownBeacon(false)
		msg, _ := json.Marshal(b)
		c.WriteToUDP(msg, &net.UDPAddr{IP: to.IP, Port: discoveryPort})
	}
	buf := make([]byte, 8192)
	errs := 0
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// transient (connection reset by an ICMP reply): carry on; many in a row: reopen
			if errs++; errs > 20 {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		errs = 0
		var b beacon
		if json.Unmarshal(buf[:n], &b) != nil || b.AT != 2 || b.ID == "" || len(b.ID) > 64 || len(b.Name) > 64 {
			continue
		}
		reply := false
		a.mu.Lock()
		if b.ID == a.node.NodeID {
			a.mu.Unlock()
			continue
		}
		switch {
		case b.Site != "" && b.Site != a.node.SiteID && (len(a.sitesSeen) < 16 || a.sitesSeen[b.Site] != nil):
			// another site on this network: remember it, so a device that is not set up
			// can join it, and a device that is can warn about two sites fighting over
			// the router's ports (0.6.5)
			s := a.sitesSeen[b.Site]
			if s == nil {
				s = &siteSeen{ID: b.Site, Nodes: map[string]string{}}
				a.sitesSeen[b.Site] = s
			}
			if b.SN != "" && len(b.SN) <= 60 {
				s.Name = b.SN
			}
			if len(s.Nodes) < 16 {
				s.Nodes[b.Name] = net.JoinHostPort(from.IP.String(), strconv.Itoa(b.Port))
			}
			if s.Ports == nil {
				s.Ports = map[string]int{}
			}
			if len(s.Ports) < 16 {
				s.Ports[b.Name] = b.Port
			}
			s.Seen = time.Now()
		case b.Site == "":
			a.recordBeaconLocked(b, from.IP.String(), time.Now())
			if b.Ask && a.inSite() {
				a.mu.Unlock()
				answer(from)
				continue
			}
		case a.inSite() && b.Site == a.node.SiteID && hmac.Equal([]byte(b.MAC), []byte(a.beaconMAC(b))) && time.Since(time.Unix(b.TS, 0)).Abs() < 2*time.Minute:
			select {
			case heard <- struct{}{}:
			default:
			}
			reply = b.Ask
			if a.recGet("node", b.ID) != nil {
				a.online[b.ID] = time.Now()
				a.addrs[b.ID] = net.JoinHostPort(from.IP.String(), strconv.Itoa(b.Port))
			} else if r := a.db.Recs[rkey("node", b.ID)]; r == nil {
				// new member we have not synced with yet
				select {
				case a.syncNow <- struct{}{}:
				default:
				}
				a.addrs[b.ID] = net.JoinHostPort(from.IP.String(), strconv.Itoa(b.Port))
				if a.rebuilding.Load() { // 0.8.8: a source for the damaged database
					if a.bootPeers == nil {
						a.bootPeers = map[string]bool{}
					}
					if len(a.bootPeers) < 32 {
						a.bootPeers[b.ID] = true
					}
				}
			}
		}
		a.mu.Unlock()
		if reply {
			answer(from)
		}
	}
}

// Beacons: a device that starts, wakes or moves announces itself quickly until it hears its
// cluster, then only every beaconSteady. Devices sync every 30 seconds besides.
const (
	beaconSteady = 30 * time.Second
	beaconAlone  = 5 * time.Second // not set up yet: looking for a cluster to join
)

// announceAgain starts the quick announcing over (the network changed).
var announceAgain = make(chan struct{}, 1)

// beaconWait: how long after the n-th quick beacon the next one follows. Alone on a
// network, the waits grow to beaconSteady.
func beaconWait(n int, inSite, answered bool) time.Duration {
	switch {
	case !inSite:
		return beaconAlone
	case answered || n >= 5:
		return beaconSteady
	}
	return time.Second << n // 1, 2, 4, 8, 16
}

// ownBeacon: this device's beacon; ask wants an answer.
func (a *App) ownBeacon(ask bool) (beacon, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := beacon{AT: 2, ID: a.node.NodeID, Name: a.node.Name, Port: a.node.Port, Site: a.node.SiteID, SN: a.node.SiteName, TS: time.Now().Unix(), Nets: localNets(), Ask: ask}
	in := a.inSite()
	if in {
		b.MAC = a.beaconMAC(b)
	}
	return b, in
}

func (a *App) announce(c *net.UDPConn, stop, heard <-chan struct{}) {
	n, answered := 0, false
	for {
		b, in := a.ownBeacon(false)
		wait := beaconWait(n, in, answered)
		b.Ask = !in || wait < beaconSteady
		msg, _ := json.Marshal(b)
		for _, x := range b.Nets {
			c.WriteToUDP(msg, &net.UDPAddr{IP: net.ParseIP(x.Bcast), Port: discoveryPort})
		}
		if len(b.Nets) > 0 {
			n++
		}
		t := time.NewTimer(wait)
	waiting:
		for {
			select {
			case <-stop:
				t.Stop()
				return
			case <-announceAgain:
				n, answered = 0, false
				break waiting
			case <-heard:
				answered = true // the next one follows at the steady pace
			case <-t.C:
				break waiting
			}
		}
		t.Stop()
	}
}

// ---------- NAS and service discovery ----------

type Found struct {
	IP       string   `json:"ip"`
	Name     string   `json:"name"`
	Services []string `json:"services"`
	Ports    []int    `json:"ports"`
	Server   string   `json:"server,omitempty"`
}

var probePorts = map[int]string{445: "smb", 21: "ftp", 22: "sftp", 2049: "nfs", 5005: "webdav", 5006: "webdavs", 80: "http", 443: "https", 8080: "http-alt", 548: "afp"}

var mdnsTypes = map[string]string{"_smb._tcp.local.": "smb", "_ftp._tcp.local.": "ftp", "_sftp-ssh._tcp.local.": "sftp", "_ssh._tcp.local.": "sftp",
	"_webdav._tcp.local.": "webdav", "_webdavs._tcp.local.": "webdavs", "_nfs._tcp.local.": "nfs", "_afpovertcp._tcp.local.": "afp",
	"_device-info._tcp.local.": "", "_qbittorrent._tcp.local.": "qbittorrent"}

func mdnsQuery(timeout time.Duration) map[string]*Found {
	out := map[string]*Found{}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return out
	}
	defer c.Close()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	b.StartQuestions()
	for t := range mdnsTypes {
		b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(t), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET | 0x8000})
	}
	msg, _ := b.Finish()
	c.WriteToUDP(msg, &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353})
	c.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			break
		}
		var p dnsmessage.Parser
		if _, err := p.Start(buf[:n]); err != nil {
			continue
		}
		p.SkipAllQuestions()
		ip := from.IP.String()
		f := out[ip]
		if f == nil {
			f = &Found{IP: ip}
			out[ip] = f
		}
		for {
			h, err := p.AnswerHeader()
			if err != nil {
				break
			}
			if h.Type == dnsmessage.TypePTR {
				rr, err := p.PTRResource()
				if err != nil {
					break
				}
				svc := mdnsTypes[h.Name.String()]
				inst := strings.TrimSuffix(rr.PTR.String(), "."+h.Name.String())
				if inst != "" && f.Name == "" {
					f.Name = inst
				}
				if svc != "" && !contains(f.Services, svc) {
					f.Services = append(f.Services, svc)
				}
			} else {
				p.SkipAnswer()
			}
		}
	}
	return out
}

// ssdpSearch sends an M-SEARCH out of every home-network adapter and collects the
// answers. A socket left to the OS goes out only the adapter with the lowest metric,
// which on a PC with WSL, Hyper-V or Docker is often a virtual switch with no router
// on it, so each LAN address gets its own socket, plus one default socket as before.
func ssdpSearch(st string, timeout time.Duration) map[string]http.Header {
	out := map[string]http.Header{}
	req := []byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + st + "\r\n\r\n")
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	var conns []*net.UDPConn
	if c, err := net.ListenUDP("udp4", &net.UDPAddr{}); err == nil {
		conns = append(conns, c)
	}
	seen := map[string]bool{}
	for _, n := range localNets() {
		if seen[n.IP] {
			continue
		}
		seen[n.IP] = true
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(n.IP)})
		if err != nil {
			continue
		}
		if ifc, err := net.InterfaceByName(n.Name); err == nil {
			ipv4.NewPacketConn(c).SetMulticastInterface(ifc)
		}
		conns = append(conns, c)
	}
	if len(conns) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	deadline := time.Now().Add(100*time.Millisecond + timeout)
	for _, c := range conns {
		wg.Add(1)
		go func(c *net.UDPConn) {
			defer wg.Done()
			defer c.Close()
			c.WriteToUDP(req, dst)
			time.Sleep(100 * time.Millisecond)
			c.WriteToUDP(req, dst)
			c.SetReadDeadline(deadline)
			buf := make([]byte, 4096)
			for {
				n, from, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				h := http.Header{}
				for _, l := range strings.Split(string(buf[:n]), "\r\n")[1:] {
					if k, v, ok := strings.Cut(l, ":"); ok {
						h.Add(strings.TrimSpace(k), strings.TrimSpace(v))
					}
				}
				mu.Lock()
				out[from.IP.String()+"|"+h.Get("Location")] = h
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()
	return out
}

func probeSubnets(ports map[int]string, timeout time.Duration) map[string][]int {
	res := map[string][]int{}
	var mu sync.Mutex
	sem := make(chan struct{}, 256)
	var wg sync.WaitGroup
	for _, n := range localNets() {
		ip := net.ParseIP(n.IP).To4()
		mask := n.Mask
		if mask < 22 {
			mask = 24 // probe only the /24 around this device on large networks
		}
		size := 1 << (32 - mask)
		base := (uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])) &^ uint32(size-1)
		for i := 1; i < size-1; i++ {
			v := base + uint32(i)
			t := net.IPv4(byte(v>>24), byte(v>>16), byte(v>>8), byte(v)).String()
			for p := range ports {
				wg.Add(1)
				sem <- struct{}{}
				go func(t string, p int) {
					defer wg.Done()
					defer func() { <-sem }()
					c, err := net.DialTimeout("tcp", net.JoinHostPort(t, strconv.Itoa(p)), timeout)
					if err == nil {
						c.Close()
						mu.Lock()
						res[t] = append(res[t], p)
						mu.Unlock()
					}
				}(t, p)
			}
		}
	}
	wg.Wait()
	return res
}

func (a *App) hDiscover(w http.ResponseWriter, r *http.Request, c *Ctx) {
	deep := r.URL.Query().Get("probe") != "0"
	var md map[string]*Found
	var ss map[string]http.Header
	var pr map[string][]int
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); md = mdnsQuery(2500 * time.Millisecond) }()
	go func() { defer wg.Done(); ss = ssdpSearch("ssdp:all", 2500*time.Millisecond) }()
	if deep {
		wg.Add(1)
		go func() { defer wg.Done(); pr = probeSubnets(probePorts, 400*time.Millisecond) }()
	}
	wg.Wait()
	all := map[string]*Found{}
	for ip, f := range md {
		if len(f.Services) > 0 {
			all[ip] = f
		}
	}
	for ip, ports := range pr {
		f := all[ip]
		if f == nil {
			f = &Found{IP: ip}
			all[ip] = f
		}
		sort.Ints(ports)
		f.Ports = ports
		for _, p := range ports {
			if s := probePorts[p]; s != "" && !contains(f.Services, s) {
				f.Services = append(f.Services, s)
			}
		}
	}
	for k, h := range ss {
		ip, _, _ := strings.Cut(k, "|")
		if f := all[ip]; f != nil && f.Server == "" {
			f.Server = h.Get("Server")
		}
	}
	out := []*Found{}
	for ip, f := range all {
		if f.Name == "" {
			ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
			if n, err := net.DefaultResolver.LookupAddr(ctx, ip); err == nil && len(n) > 0 {
				f.Name = strings.TrimSuffix(n[0], ".")
			}
			cancel()
		}
		sort.Strings(f.Services)
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	writeJSON(w, 200, map[string]any{"found": out})
}

func ipLess(a, b string) bool {
	x, y := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if x == nil || y == nil {
		return a < b
	}
	return bytes.Compare(x, y) < 0
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// ---------- UPnP Internet Gateway Device ----------

type igd struct {
	control string
	svc     string
	local   string
}

var lastGatewayIP atomic.Value // string; updated when findIGD finds the router

// cachedGatewayIP returns the last discovered UPnP router IP without blocking on SSDP.
func cachedGatewayIP() string {
	v, _ := lastGatewayIP.Load().(string)
	return v
}

var igdCache struct {
	sync.Mutex
	g   *igd
	at  time.Time
	err error
}

var (
	upnpSvcRe    = regexp.MustCompile(`^urn:[A-Za-z0-9:._-]+$`)
	upnpActionRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func upnpNoRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func upnpValidLocation(fromIP, rawLoc string) (*url.URL, net.IP, bool) {
	srcIP := net.ParseIP(fromIP)
	if srcIP == nil || !srcIP.IsPrivate() {
		return nil, nil, false
	}
	u, err := url.Parse(rawLoc)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil, false
	}
	locIP := net.ParseIP(u.Hostname())
	if locIP == nil || !locIP.Equal(srcIP) {
		return nil, nil, false
	}
	return u, srcIP, true
}

func upnpResolveControl(locU *url.URL, urlBase, cu string, srcIP net.IP) (string, bool) {
	bu := locU
	if urlBase != "" {
		if u, err := url.Parse(urlBase); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			if ip := net.ParseIP(u.Hostname()); ip != nil && ip.Equal(srcIP) {
				bu = u
			}
		}
	}
	cuu, err := url.Parse(cu)
	if err != nil {
		return "", false
	}
	ctrl := bu.ResolveReference(cuu)
	if (ctrl.Scheme != "http" && ctrl.Scheme != "https") || ctrl.Host == "" {
		return "", false
	}
	ctrlIP := net.ParseIP(ctrl.Hostname())
	if ctrlIP == nil || !ctrlIP.Equal(srcIP) {
		return "", false
	}
	return ctrl.String(), true
}

func upnpDialHost(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func findIGD() (*igd, error) {
	igdCache.Lock()
	defer igdCache.Unlock()
	if igdCache.g != nil && time.Since(igdCache.at) < 30*time.Minute {
		return igdCache.g, nil
	}
	res := ssdpSearch("urn:schemas-upnp-org:device:InternetGatewayDevice:1", 3*time.Second)
	for k, h := range ssdpSearch("urn:schemas-upnp-org:service:WANIPConnection:1", 2*time.Second) {
		res[k] = h
	}
	for k, h := range res {
		fromIP, _, _ := strings.Cut(k, "|")
		loc := h.Get("Location")
		locU, srcIP, ok := upnpValidLocation(fromIP, loc)
		if !ok {
			continue
		}
		cl := &http.Client{Timeout: 4 * time.Second, CheckRedirect: upnpNoRedirect}
		req, err := http.NewRequest("GET", locU.String(), nil)
		if err != nil {
			continue
		}
		resp, err := cl.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			continue
		}
		var d struct {
			URLBase string `xml:"URLBase"`
		}
		xml.Unmarshal(body, &d)
		// walk every <service>
		dec := xml.NewDecoder(bytes.NewReader(body))
		var st, cu string
		var cur string
		for {
			t, err := dec.Token()
			if err != nil {
				break
			}
			switch e := t.(type) {
			case xml.StartElement:
				cur = e.Name.Local
				if cur == "service" {
					st, cu = "", ""
				}
			case xml.CharData:
				if cur == "serviceType" {
					st = strings.TrimSpace(string(e))
				} else if cur == "controlURL" {
					cu = strings.TrimSpace(string(e))
				}
			case xml.EndElement:
				cur = ""
				if e.Name.Local == "service" && (strings.Contains(st, "WANIPConnection") || strings.Contains(st, "WANPPPConnection")) && cu != "" {
					if !upnpSvcRe.MatchString(st) {
						continue
					}
					ctrl, ok := upnpResolveControl(locU, d.URLBase, cu, srcIP)
					if !ok {
						continue
					}
					g := &igd{control: ctrl, svc: st}
					if c, err := net.DialTimeout("udp", upnpDialHost(locU), time.Second); err == nil {
						g.local = c.LocalAddr().(*net.UDPAddr).IP.String()
						c.Close()
					}
					igdCache.g, igdCache.at = g, time.Now()
					if u, err := url.Parse(g.control); err == nil {
						if h := u.Hostname(); h != "" {
							lastGatewayIP.Store(h)
						}
					}
					return g, nil
				}
			}
		}
	}
	return nil, errors.New("no router with UPnP port mapping was found")
}

func (g *igd) soap(action string, args [][2]string) (map[string]string, error) {
	return g.soapAs("", action, args)
}

// soapAs: the request sent from this device's address src (0.9.3: a Cluster Master with two
// adapters maps ports to the one picked for that function; routers that check the sender
// only map ports to the address asking). Back to the usual address when src cannot reach it.
func (g *igd) soapAs(src, action string, args [][2]string) (map[string]string, error) {
	if src != "" && src != g.local {
		if ip := net.ParseIP(src); ip != nil {
			out, err := g.soapVia(&http.Client{Timeout: 6 * time.Second, CheckRedirect: upnpNoRedirect, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
				DialContext: (&net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.TCPAddr{IP: ip}}).DialContext}}, action, args)
			if err == nil || out != nil && len(out) > 0 {
				return out, err
			}
		}
	}
	return g.soapVia(&http.Client{Timeout: 6 * time.Second, CheckRedirect: upnpNoRedirect}, action, args)
}

func (g *igd) soapVia(cl *http.Client, action string, args [][2]string) (map[string]string, error) {
	if !upnpSvcRe.MatchString(g.svc) || !upnpActionRe.MatchString(action) {
		return nil, errors.New("invalid UPnP service or action")
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	b.WriteString(`<u:` + action + ` xmlns:u="`)
	xml.EscapeText(&b, []byte(g.svc))
	b.WriteString(`">`)
	for _, kv := range args {
		b.WriteString("<" + kv[0] + ">")
		xml.EscapeText(&b, []byte(kv[1]))
		b.WriteString("</" + kv[0] + ">")
	}
	b.WriteString(`</u:` + action + `></s:Body></s:Envelope>`)
	req, err := http.NewRequest("POST", g.control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+g.svc+`#`+action+`"`)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	out := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(body))
	cur := ""
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			cur = e.Name.Local
		case xml.CharData:
			if cur != "" {
				out[cur] += string(e)
			}
		case xml.EndElement:
			cur = ""
		}
	}
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("router refused %s: %s %s", action, out["errorCode"], out["errorDescription"])
	}
	return out, nil
}

// resetGateway forgets the router found earlier, so the next mapping looks again.
func resetGateway() {
	igdCache.Lock()
	igdCache.g, igdCache.err, igdCache.at = nil, nil, time.Time{}
	igdCache.Unlock()
}

// upnpMap maps the same outside port to this device's port. The router is asked for a
// one-hour lease, so the mapping is kept: upnpKeepLoop asks again every 20 minutes until
// upnpUnmap. Before 0.9.4 the VPN (UDP 47112), voice and remote screen mappings were
// added once and never renewed, so they lapsed an hour after the start and the VPN
// stopped working away from home.
func upnpMap(port int, proto, desc string) error {
	err := upnpAdd(port, proto, desc)
	if err == nil {
		upnpKeepAdd(port, proto, desc)
	}
	return err
}

// upnpKeepAdd has a mapping renewed until upnpUnmap.
func upnpKeepAdd(port int, proto, desc string) {
	upnpKeep.Lock()
	defer upnpKeep.Unlock()
	if upnpKeep.m == nil {
		upnpKeep.m = map[string]upnpKept{}
		go upnpKeepLoop()
	}
	upnpKeep.m[upnpKeepKey(port, proto)] = upnpKept{port, proto, desc}
}

type upnpKept struct {
	port        int
	proto, desc string
}

var upnpKeep = struct {
	sync.Mutex
	m map[string]upnpKept
}{}

// upnpKeepEvery: how often kept mappings are asked for again (nanoseconds; atomic so a
// test can shorten it while the loop runs).
var upnpKeepEvery atomic.Int64

func init() { upnpKeepEvery.Store(int64(20 * time.Minute)) }

func upnpKeepKey(port int, proto string) string { return proto + "/" + strconv.Itoa(port) }

// upnpKeptList: the mappings being kept alive.
func upnpKeptList() []upnpKept {
	upnpKeep.Lock()
	defer upnpKeep.Unlock()
	out := make([]upnpKept, 0, len(upnpKeep.m))
	for _, k := range upnpKeep.m {
		out = append(out, k)
	}
	return out
}

// upnpKeepLoop renews the kept mappings (also after a router restart, which drops them).
func upnpKeepLoop() {
	failing := map[string]string{} // mapping -> the error already logged
	for {
		time.Sleep(time.Duration(upnpKeepEvery.Load()))
		if !upnpTimed.Load() {
			continue // the mappings stay until removed or the router forgets them
		}
		for _, k := range upnpKeptList() {
			err := upnpAdd(k.port, k.proto, k.desc)
			if err != nil {
				resetGateway() // the router may have restarted with its UPnP on another port: look again
				err = upnpAdd(k.port, k.proto, k.desc)
			}
			key := upnpKeepKey(k.port, k.proto)
			if err == nil {
				if failing[key] != "" {
					logf("UPnP: renewed %s %d (%s) again", k.proto, k.port, k.desc)
					delete(failing, key)
				}
			} else if failing[key] != err.Error() {
				failing[key] = err.Error()
				logf("UPnP: could not renew %s %d (%s): %v", k.proto, k.port, k.desc, err)
			}
		}
	}
}

// upnpEnsure asks the router whether the outside port still leads to this device and maps
// it again when it does not (gone after a router restart, or never made). Reports whether
// it had to map. A forward set by hand on the router's page does not show over UPnP, and
// such a router refuses the mapping: that error is returned and changes nothing.
func upnpEnsure(port int, proto, desc string) (bool, error) {
	g, err := findIGD()
	if err != nil {
		resetGateway()
		if g, err = findIGD(); err != nil {
			return false, err
		}
	}
	m, err := g.soap("GetSpecificPortMappingEntry", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(port)}, {"NewProtocol", proto}})
	if err == nil && m["NewInternalClient"] == g.client(upnpRole(desc)) && m["NewInternalPort"] == strconv.Itoa(port) && m["NewEnabled"] != "0" {
		return false, nil
	}
	if err != nil && !strings.Contains(err.Error(), "router refused") {
		resetGateway() // no answer at all: the router may have restarted; look again
	}
	return true, upnpMap(port, proto, desc)
}

func upnpAdd(port int, proto, desc string) error {
	g, err := findIGD()
	if err != nil {
		return err
	}
	cl := g.client(upnpRole(desc))
	g.dropOwnStale(port, proto, cl)
	return addLasting(func(lease string) error {
		_, err := g.soapAs(cl, "AddPortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(port)}, {"NewProtocol", proto},
			{"NewInternalPort", strconv.Itoa(port)}, {"NewInternalClient", cl}, {"NewEnabled", "1"}, {"NewPortMappingDescription", desc}, {"NewLeaseDuration", lease}})
		return err
	})
}

// upnpTimed: this router only gives mappings that expire, so they have to be renewed.
var upnpTimed atomic.Bool

// addLasting asks for a mapping that does not expire, so nothing has to ask again until
// there is reason to (start, wake, another network or Cluster Master, the router's rules
// saved, a failed connection). A router that refuses gets a one-hour one, kept up.
func addLasting(add func(lease string) error) error {
	err := add("0")
	if err != nil && add("3600") == nil {
		upnpTimed.Store(true)
		return nil
	}
	return err
}

// ---------- 0.9.3: functions split between the adapters of a Cluster Master ----------
//
// A Cluster Master with two network adapters (a NAS with LAN 1 and LAN 2) can pick the
// adapter for each function under Settings › Connection: "internet" (what the router
// forwards from outside: the device's port, the front door, relayed web pages, the remote
// screen relay), "vpn" (47112, UDP and TCP), "voice" (TCP 64738) and "home" (the address the
// cluster's devices try first). Unset: the adapter the router is reached through.

var nicPick = struct {
	sync.RWMutex
	m   map[string]string
	set bool // set once at start; later changes move the router's mappings (nicRolesChanged)
}{}

// nicRoleNames: the functions an adapter can be picked for.
var nicRoleNames = map[string]bool{"internet": true, "vpn": true, "voice": true, "home": true}

func setNicRoles(m map[string]string) {
	c := map[string]string{}
	for k, v := range m {
		if nicRoleNames[k] && net.ParseIP(v) != nil {
			c[k] = v
		}
	}
	nicPick.Lock()
	changed := nicPick.set && !maps.Equal(nicPick.m, c)
	nicPick.m, nicPick.set = c, true
	nicPick.Unlock()
	if changed {
		go nicRolesChanged()
	}
}

// nicRolesChanged (0.9.9): a Cluster Master's functions moved to another adapter (Settings ›
// Connection › Dual NIC (Split Functions)). The router follows at once instead of at the next
// round: the UPnP mappings are made again for the adapter now picked (the old one's are
// dropped), and the front door maps its port again, which also points Action Tunnel's ASUS
// Virtual Server rule at the new address. A forward set by hand on the router stays as it is.
func nicRolesChanged() {
	logf("network adapters by function changed: updating the router's port mappings")
	for _, k := range upnpKeptList() {
		if err := upnpAdd(k.port, k.proto, k.desc); err != nil {
			logf("UPnP: could not move %s %d (%s) to the adapter picked: %v", k.proto, k.port, k.desc, err)
		}
	}
	fdWakeUp()
}

// nicFor: the address picked for a function, when it is still one of this device's ("" otherwise).
func nicFor(role string) string {
	nicPick.RLock()
	ip := nicPick.m[role]
	nicPick.RUnlock()
	if ip == "" {
		return ""
	}
	for _, n := range localNets() {
		if n.IP == ip {
			return ip
		}
	}
	return ""
}

// upnpRole: the function a port mapping serves, by its description.
func upnpRole(desc string) string {
	d := strings.ToLower(desc)
	switch {
	case strings.Contains(d, "vpn"):
		return "vpn"
	case strings.Contains(d, "voice"):
		return "voice"
	}
	return "internet"
}

func upnpRoleOfPort(port int, proto string) string {
	switch {
	case port == vpnPort:
		return "vpn"
	case port == mumblePort && proto == "TCP":
		return "voice"
	}
	return "internet"
}

// dropOwnStale: the router maps the outside port to another adapter of this device (the
// adapter picked before): that mapping goes, so the new one can be added. Reports whether
// one went.
func (g *igd) dropOwnStale(ext int, proto, cl string) bool {
	m, err := g.soap("GetSpecificPortMappingEntry", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto}})
	if err != nil || m["NewInternalClient"] == "" || m["NewInternalClient"] == cl || !ownAddr(m["NewInternalClient"]) {
		return false
	}
	_, err = g.soapAs(m["NewInternalClient"], "DeletePortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto}})
	return err == nil
}

func ownAddr(ip string) bool {
	for _, n := range localNets() {
		if n.IP == ip {
			return true
		}
	}
	return false
}

// homeFirst: this device's addresses with the one picked for the cluster's traffic first
// (devices try them in this order).
func homeFirst(nets []ifInfo) []ifInfo {
	ip := nicFor("home")
	if ip == "" {
		return nets
	}
	out := make([]ifInfo, 0, len(nets))
	for _, n := range nets {
		if n.IP == ip {
			out = append(out, n)
		}
	}
	for _, n := range nets {
		if n.IP != ip {
			out = append(out, n)
		}
	}
	return out
}

// client: the home address a mapping leads to: the adapter picked for the function, else
// the one the router is reached through.
func (g *igd) client(role string) string {
	if ip := nicFor(role); ip != "" {
		return ip
	}
	if role != "internet" {
		if ip := nicFor("internet"); ip != "" {
			return ip
		}
	}
	return g.local
}

// upnpMapFree maps an outside port to this device's port. The outside port is the
// same number when the router has it free; when another device of the site already
// holds it (several PCs behind one router all listen on 47110), the next free one of
// the ten after it is used (0.6.2). Before, the second device's mapping simply failed,
// and its dynamic DNS name led to the first device. prefer is the port used last time.
//
// 0.8.8: avoid lists outside ports that lead elsewhere (another device's announced port,
// the cluster's service ports that are often forwarded by hand), and check, when set,
// tells whether a mapped port really reaches this device: false means it answers as
// another device (a forward set by hand on the router wins over the UPnP one), so the
// mapping is removed and the next port tried. 0.9.1: prefer is skipped by avoid too, so a
// device that once took the Cluster Master's outside port lets it go.
func upnpMapFree(internal int, proto, desc string, prefer int, avoid map[int]bool, check func(ext int) bool, mine func(ext int) bool) (int, error) {
	return upnpMapFreeFrom(internal, internal, proto, desc, prefer, avoid, check, mine)
}

// upnpCandidates: the outside ports to ask for, in order: prefer, then up to 64 above first.
func upnpCandidates(first, prefer int, avoid map[int]bool) []int {
	cands := []int{}
	if prefer > 0 && !avoid[prefer] {
		cands = append(cands, prefer)
	}
	for i := 0; len(cands) < 11 && i < 64; i++ {
		if p := first + i; p < 65536 && p != prefer && !avoid[p] {
			cands = append(cands, p)
		}
	}
	return cands
}

// upnpMapFreeFrom is upnpMapFree looking for an outside port from first upwards.
func upnpMapFreeFrom(first, internal int, proto, desc string, prefer int, avoid map[int]bool, check func(ext int) bool, mine func(ext int) bool) (int, error) {
	g, err := findIGD()
	if err != nil {
		return 0, err
	}
	cands := upnpCandidates(first, prefer, avoid)
	var last error
	taken := []string{}
	cl := g.client(upnpRole(desc))
	for _, ext := range cands {
		if avoid[ext] {
			continue
		}
		if m, err := g.soap("GetSpecificPortMappingEntry", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto}}); err == nil && m["NewInternalClient"] != "" {
			if m["NewInternalPort"] == strconv.Itoa(internal) && m["NewInternalClient"] != cl && g.dropOwnStale(ext, proto, cl) {
				// this device's own mapping to the adapter picked before: replaced below
			} else if m["NewInternalClient"] != cl || m["NewInternalPort"] != strconv.Itoa(internal) {
				taken = append(taken, fmt.Sprintf("%d (%s)", ext, m["NewInternalClient"]))
				continue
			}
		}
		add := func(lease string) error {
			_, err := g.soapAs(cl, "AddPortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto},
				{"NewInternalPort", strconv.Itoa(internal)}, {"NewInternalClient", cl}, {"NewEnabled", "1"}, {"NewPortMappingDescription", desc}, {"NewLeaseDuration", lease}})
			return err
		}
		err := addLasting(add)
		if err == nil && check != nil && !check(ext) {
			g.soapAs(cl, "DeletePortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto}})
			taken = append(taken, fmt.Sprintf("%d (forwarded to another device)", ext))
			last = errors.New("every free outside port leads to another device")
			continue
		}
		if err == nil {
			return ext, nil
		}
		last = err
		if !strings.Contains(err.Error(), "718") && !strings.Contains(strings.ToLower(err.Error()), "conflict") {
			break // not a port clash: another port will not help
		}
		// The router refuses a mapping over a forward set by hand. When that forward
		// already leads here (this device answers on it), the port is open as it is.
		if ext == internal && mine != nil && mine(ext) {
			return ext, nil
		}
		taken = append(taken, strconv.Itoa(ext))
	}
	if last == nil {
		last = errors.New("the router has no free port")
	}
	if len(taken) > 0 {
		return 0, fmt.Errorf("%v (outside ports already used by other Cluster Nodes: %s)", last, strings.Join(taken, ", "))
	}
	return 0, last
}

// upnpMapExact maps exactly outside port ext to this device's port internal (no other port).
func upnpMapExact(ext, internal int, proto, desc string) error {
	g, err := findIGD()
	if err != nil {
		return err
	}
	cl := g.client(upnpRole(desc))
	add := func(lease string) error {
		_, err := g.soapAs(cl, "AddPortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(ext)}, {"NewProtocol", proto},
			{"NewInternalPort", strconv.Itoa(internal)}, {"NewInternalClient", cl}, {"NewEnabled", "1"}, {"NewPortMappingDescription", desc}, {"NewLeaseDuration", lease}})
		return err
	}
	g.dropOwnStale(ext, proto, cl)
	if err = add("3600"); err != nil {
		err = add("0") // some routers only accept permanent leases
	}
	if err != nil {
		if strings.Contains(err.Error(), "718") {
			return fmt.Errorf("the router has outside port %d in use (718)", ext)
		}
		return err
	}
	return nil
}

// upnpEntry: the router's mapping of an outside port, for diagnostics (0.6.3).
func upnpEntry(port int, proto string) map[string]string {
	g, err := findIGD()
	if err != nil {
		return nil
	}
	m, err := g.soap("GetSpecificPortMappingEntry", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(port)}, {"NewProtocol", proto}})
	if err != nil {
		return map[string]string{"error": err.Error()}
	}
	return map[string]string{"to": m["NewInternalClient"] + ":" + m["NewInternalPort"], "enabled": m["NewEnabled"], "desc": m["NewPortMappingDescription"], "thisDevice": g.client(upnpRoleOfPort(port, proto))}
}

func upnpUnmap(port int, proto string) error {
	upnpKeep.Lock()
	delete(upnpKeep.m, upnpKeepKey(port, proto))
	upnpKeep.Unlock()
	g, err := findIGD()
	if err != nil {
		return err
	}
	_, err = g.soapAs(g.client(upnpRoleOfPort(port, proto)), "DeletePortMapping", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(port)}, {"NewProtocol", proto}})
	return err
}

func upnpExternalIP() (string, error) {
	g, err := findIGD()
	if err != nil {
		return "", err
	}
	out, err := g.soap("GetExternalIPAddress", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out["NewExternalIPAddress"]), nil
}

func upnpList() []map[string]string {
	g, err := findIGD()
	if err != nil {
		return nil
	}
	out := []map[string]string{}
	for i := 0; i < 64; i++ {
		m, err := g.soap("GetGenericPortMappingEntry", [][2]string{{"NewPortMappingIndex", strconv.Itoa(i)}})
		if err != nil {
			break
		}
		out = append(out, map[string]string{"external": m["NewExternalPort"], "protocol": m["NewProtocol"], "internal": m["NewInternalClient"] + ":" + m["NewInternalPort"], "desc": m["NewPortMappingDescription"]})
	}
	return out
}

// ---------- reachability loop: port mapping, public IP, dynamic DNS ----------

var netState struct {
	sync.Mutex
	mapped    bool
	port      int
	mapErr    string
	ddnsErr   string
	lastIP    string
	checkedAt time.Time
	resetAt   time.Time
	doubleNAT bool // the router's internet side has a private address (0.6.3)
	listed    bool // the router showed our mapping since it was made
}

// netChangeLoop (0.7.5): a PC that moves to another network (a phone's hotspot, another
// Wi-Fi) tells the cluster at once. Before, its record kept the home addresses and home's
// public address for up to 10 minutes, and the map drew it at home.
func (a *App) netChangeLoop() {
	sig := func() string {
		var b strings.Builder
		for _, n := range localNets() {
			b.WriteString(n.IP + "/" + strconv.Itoa(n.Mask) + " ")
		}
		return b.String()
	}
	last := sig()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.stopCh:
			return
		}
		now := sig()
		if now == last {
			continue
		}
		last = now
		log.Printf("network changed: %s", strings.TrimSpace(now))
		select {
		case announceAgain <- struct{}{}:
		default:
		}
		a.mu.Lock()
		a.publishSelfLocked()
		a.mu.Unlock()
		if strings.TrimSpace(now) == "" {
			// Interfaces are transiently down (sleep/wake); do not tear down UPnP yet.
			continue
		}
		select {
		case a.netKick <- true: // forget the old public address and look again
		default:
		}
	}
}

// mappingLost: the router showed this device's port mapping before and no longer does. An
// ASUS drops every UPnP mapping when its port forwarding rules are applied (the front door
// does that when the Cluster Master changes) or when it restarts. A forward made by hand is
// never listed, so it is never reported lost.
func mappingLost() bool {
	netState.Lock()
	mapped, port, listed := netState.mapped, netState.port, netState.listed
	netState.Unlock()
	if !mapped {
		return false
	}
	g, err := findIGD()
	if err != nil {
		return false
	}
	m, err := g.soap("GetSpecificPortMappingEntry", [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(port)}, {"NewProtocol", "TCP"}})
	if err != nil && len(m) == 0 {
		resetGateway() // no answer: a restarted router may listen elsewhere; look again next time
	}
	netState.Lock()
	defer netState.Unlock()
	if err == nil {
		netState.listed = true
		return false
	}
	if !listed || !strings.Contains(err.Error(), "714") {
		return false
	}
	netState.listed = false
	return true
}

func (a *App) netLoop() {
	timer := time.NewTimer(10 * time.Second)
	reset, ask := false, true // ask: the router is asked for this device's port
	for {
		select {
		case <-timer.C:
		case r := <-a.netKick:
			reset, ask = reset || r, true
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		a.netOnce(reset, ask)
		if ask {
			mappingLost() // notes that the router lists it
		}
		reset, ask = false, false
		// only the public address is looked at from here on (dynamic DNS follows it)
		timer.Reset(10 * time.Minute)
	}
}

// netOnce maps the router port, finds the public address and updates dynamic DNS.
// With reset, it starts over from the saved settings: the old mapping is removed and
// earlier errors and the cached public address are forgotten, instead of repeating
// the last attempt.
func (a *App) netOnce(reset, ask bool) {
	a.mu.Lock()
	mode, upnp, port, inSite := a.node.Mode, a.node.UPnP, a.node.Port, a.inSite()
	holder := a.routerDutyLocked() // updstagger.go: a Secondary on short duty leaves the router alone
	// away from home the router is somebody else's: no UPnP there, the link reaches this PC
	// (awaylink.go)
	away := false
	if inSite {
		a.publishSelfLocked() // the adapters as they are now, not as at the last sync
		away = a.awayLocked()
	}
	masterPorts := a.clusterOutsidePortsLocked()
	lookup := a.node.PublicIPURL
	if reset {
		a.pubIP = ""
		a.addrs = map[string]string{}
		a.unreach = map[string]time.Time{}
	}
	a.mu.Unlock()
	if reset {
		netState.Lock()
		was, wasPort := netState.mapped, netState.port
		netState.mapped, netState.mapErr, netState.ddnsErr, netState.lastIP = false, "", "", ""
		netState.Unlock()
		if was {
			upnpUnmap(wasPort, "TCP")
		}
		resetGateway()
		netState.Lock()
		netState.resetAt = time.Now()
		netState.Unlock()
	}
	if !inSite || a.strand.holding() { // cut off: the router is not this device's to set
		a.unmapIfMapped()
		return
	}
	want := !away && upnp && (mode == "direct" || (mode == "relay" && holder))
	netState.Lock()
	// a mapping that failed or was never made is reason to ask again, as is one that expires
	ask = ask || !netState.mapped || upnpTimed.Load()
	netState.Unlock()
	if want && ask {
		netState.Lock()
		oldPort, had := netState.port, netState.mapped
		netState.Unlock()
		a.mu.Lock()
		prefer := a.node.PublicPort
		if prefer == 0 {
			prefer = a.node.LeasePort
		}
		if prefer == 0 && !had {
			if self := decode[NodeRec](a.recGet("node", a.node.NodeID)); self != nil && self.PubPort > 0 {
				prefer = self.PubPort
			}
		}
		a.mu.Unlock()
		if prefer == 0 && had {
			prefer = oldPort
		}
		avoid, check, mine := a.outsidePortGuards(port)
		for p := range masterPorts {
			avoid[p] = true
		}
		ext, err := upnpMapFree(port, "TCP", "Action Tunnel", prefer, avoid, check, mine)
		if err == nil && had && oldPort != ext {
			upnpUnmap(oldPort, "TCP")
		}
		if err == nil {
			a.keepLease(&a.node.LeasePort, ext)
		}
		netState.Lock()
		changed := false
		if err == nil {
			changed = !netState.mapped || netState.port != ext
			netState.mapped = true
			netState.port = ext
			netState.mapErr = ""
		} else {
			if !had {
				changed = netState.mapped || netState.port != port
				netState.mapped = false
				netState.port = port
			}
			netState.mapErr = err.Error()
		}
		netState.Unlock()
		if changed {
			if err == nil && ext != port {
				logf("UPnP: outside port %d was taken; mapped %d to this device's port %d", port, ext, port)
			}
			a.mu.Lock()
			a.publishSelfLocked()
			a.mu.Unlock()
		}
	} else if want {
		// mapped and nothing says otherwise: leave the router alone
	} else if away {
		netState.Lock() // forgotten, without asking the router here anything
		netState.mapped, netState.mapErr = false, ""
		netState.Unlock()
	} else {
		a.unmapIfMapped()
	}
	ip := ""
	if mode == "direct" || mode == "relay" {
		if !away {
			ip, _ = upnpExternalIP()
		} else if lookup == "" && a.node.DDNSDomain != "" {
			lookup = "https://api.ipify.org" // its own internet name still needs the address
		}
		dn := false
		if x := net.ParseIP(ip); x != nil && x.IsPrivate() {
			dn, ip = true, "" // not the public address: look it up below
		}
		netState.Lock()
		netState.doubleNAT = dn
		netState.Unlock()
		if ip == "" && lookup == "" && dn {
			lookup = "https://api.ipify.org" // behind two routers the inner one does not know the public address
		}
		if ip == "" && lookup != "" {
			if resp, err := (&http.Client{Timeout: 6 * time.Second}).Get(lookup); err == nil {
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 100))
				resp.Body.Close()
				if net.ParseIP(strings.TrimSpace(string(b))) != nil {
					ip = strings.TrimSpace(string(b))
				}
			}
		}
	}
	a.mu.Lock()
	old := a.pubIP
	a.pubIP = ip
	if ip != old {
		a.publishSelfLocked()
	}
	a.mu.Unlock()
	if ip != "" && (ip != old || reset) {
		if old != "" && ip != old {
			if !ask {
				go a.remapPorts() // a new public address: the router has likely restarted
			}
			a.raise("ip_changed", "", "Public IP changed", fmt.Sprintf("%s now reaches the internet as %s (was %s).", a.node.Name, ip, old), "info")
		}
		a.updateDDNS(ip)
	}
	netState.Lock()
	netState.checkedAt = time.Now()
	netState.Unlock()
}

// outsidePortGuards (0.8.8): with UPnP on for every device, several devices behind one
// router ask for outside ports at once, and the router may also forward some by hand
// (e.g. 47110-47112 to the Cluster Master). avoid holds the outside ports other devices
// at home announce, and this device's port + 1..4 (discovery, VPN, web interface relay,
// remote screen relay), which the Cluster Master uses. check asks the public address
// whether a port answers as this device; when the router cannot loop back (no answer),
// the port is kept.
func (a *App) outsidePortGuards(port int) (map[int]bool, func(int) bool, func(int) bool) {
	avoid := map[int]bool{}
	a.mu.Lock()
	for p := range a.reservedServicePortsLocked() {
		avoid[p] = true
	}
	for p := range a.leasedByOthersLocked() {
		avoid[p] = true
	}
	me := a.node.NodeID
	for _, r := range a.recList("node") {
		if r.ID == me {
			continue
		}
		if n := decode[NodeRec](r); n != nil && a.atHomeLocked(n) && a.announcesOutsideLocked(r.ID, n) {
			avoid[n.outsidePort()] = true
		}
	}
	a.mu.Unlock()
	ip, _ := upnpExternalIP()
	if x := net.ParseIP(ip); x == nil || x.IsPrivate() {
		return avoid, nil, nil
	}
	// answers: who replies on the public address's port ext; "" when nobody can be told.
	answers := func(ext int) string {
		cl := insecureClient(3 * time.Second)
		resp, err := cl.Get("https://" + net.JoinHostPort(ip, strconv.Itoa(ext)) + "/api/status")
		if err != nil {
			return "" // no loopback on this router: nothing to tell
		}
		defer resp.Body.Close()
		var st struct{ Node string }
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&st) != nil {
			return ""
		}
		return st.Node
	}
	check := func(ext int) bool {
		if node := answers(ext); node != "" && node != me {
			logf("UPnP: outside port %d answers as another device (forwarded by hand?); trying the next one", ext)
			return false
		}
		return true
	}
	return avoid, check, func(ext int) bool { return answers(ext) == me }
}

// unmapIfMapped removes this node's router port mapping, if it made one.
func (a *App) unmapIfMapped() {
	netState.Lock()
	was, port := netState.mapped, netState.port
	netState.mapped = false
	netState.Unlock()
	if was {
		upnpUnmap(port, "TCP")
	}
}

// hReachReset: Settings > Connection > "Check again with the current settings".
func (a *App) hReachReset(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.netOnce(true, true)
	go a.auditLog(c, "reach.reset", "", true)
	a.hReach(w, r, c)
}

func (a *App) updateDDNS(ip string) {
	a.mu.Lock()
	prov, dom, user, tok, u := a.node.DDNSProv, a.node.DDNSDomain, a.node.DDNSUser, a.node.DDNSToken, a.node.DDNSURL
	// the site's name is kept up to date by whichever device holds the relay (0.6.3)
	if st := a.settings(); dom == "" && st.DDNS != "" && a.relayHolder() == a.node.NodeID {
		prov, dom, user, tok, u = st.DDNSProv, st.DDNS, st.DDNSUser, st.DDNSToken, st.DDNSURL
	}
	a.mu.Unlock()
	if prov == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := ddnsUpdate(ctx, prov, dom, user, tok, u, ip)
	netState.Lock()
	defer netState.Unlock()
	netState.ddnsErr = ""
	if err != nil {
		netState.ddnsErr = ddnsProvName(prov) + ": " + err.Error()
	}
}

func (a *App) hReach(w http.ResponseWriter, r *http.Request, c *Ctx) {
	ext, extErr := upnpExternalIP()
	netState.Lock()
	mapped, mapErr, ddnsErr, checked, resetAt := netState.mapped, netState.mapErr, netState.ddnsErr, netState.checkedAt, netState.resetAt
	netState.Unlock()
	a.mu.Lock()
	out := map[string]any{"mode": a.node.Mode, "upnp": a.node.UPnP, "port": a.node.Port, "publicIp": a.pubIP, "routerIp": ext, "mapped": mapped,
		"mapError": mapErr, "ddns": a.node.DDNSDomain, "ddnsError": ddnsErr, "relayHolder": a.relayHolder(), "self": a.node.NodeID, "checked": unixOr0(checked), "reset": unixOr0(resetAt), "netWarning": a.netWarning()}
	a.mu.Unlock()
	if extErr != nil {
		out["routerError"] = extErr.Error()
	}
	// a private address on the router's internet side: another router is in front (0.6.3)
	if ip := net.ParseIP(ext); ip != nil && ip.IsPrivate() {
		out["doubleNat"] = true
		w, _ := out["netWarning"].(string)
		if w != "" {
			w += " "
		}
		out["netWarning"] = w + "Double NAT: this device's router reaches the internet through another router (its internet-side address is " + ext +
			"). Port mappings made by UPnP only open the inner router; forward the ports on the outer router to " + ext + " as well, or set the inner router to access-point mode."
	}
	out["mappings"] = upnpList()
	writeJSON(w, 200, out)
}
