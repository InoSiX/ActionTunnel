package main

// Windows Network view (0.9.9): the Cluster Master announces the devices its master
// browser found (namebrowse.go) so they show in File Explorer's Network folder on every
// Windows PC of the home network, Action Tunnel or not.
//
// Windows fills that folder from two protocols, and the Cluster Master speaks both on
// the devices' behalf:
//   - WS-Discovery (UDP 3702): a device with a NetBIOS name (a PC, a NAS, anything with
//     file sharing) is announced as a computer (pub:Computer NAME/Workgroup:WG), the way
//     wsdd does for Samba. Opening it in Explorer opens \\NAME.
//   - SSDP / UPnP (UDP 1900): every other named device (phones, TVs, printers without
//     WSD) is announced as a UPnP basic device with a category (devkind.go: Phones, Home
//     Automation, Network Infrastructure...), opening its web page when it has one.
// Devices that already answer WS-Discovery are left alone (Windows lists them itself),
// and so are devices without a NetBIOS name that already answer SSDP (routers, TVs).
// The descriptions Windows asks for are served over plain HTTP on the device's port
// + 7 (47117), to the home network only. A device keeps the same id whichever device
// is the Cluster Master, so a new Cluster Master takes over the same entries.
// Settings > Tools > Local Network Discovery: on by default. Each device can be left
// out or given another announced name there (AnnPref); a device without a web page
// whose name is only a UUID (cast targets, smart plugs) is left out unless picked.

import (
	"crypto/sha1"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	annGroup    = "239.255.255.250"
	wsdPort     = 3702
	ssdpPort    = 1900
	annMaxAge   = 1800 // SSDP CACHE-CONTROL max-age, seconds
	annBasicDev = "urn:schemas-upnp-org:device:Basic:1"

	nsSOAP = "http://www.w3.org/2003/05/soap-envelope"
	nsWSA  = "http://schemas.xmlsoap.org/ws/2004/08/addressing"
	nsWSD  = "http://schemas.xmlsoap.org/ws/2005/04/discovery"
	nsWSDP = "http://schemas.xmlsoap.org/ws/2006/02/devprof"
	nsWSX  = "http://schemas.xmlsoap.org/ws/2004/09/mex"
	nsPUB  = "http://schemas.microsoft.com/windows/pub/2005/07"
	nsPNPX = "http://schemas.microsoft.com/windows/pnpx/2005/10"

	wsdTo        = "urn:schemas-xmlsoap-org:ws:2005:04:discovery"
	wsaAnonymous = "http://schemas.xmlsoap.org/ws/2004/08/addressing/role/anonymous"
)

// annDev: one device announced for Windows.
type annDev struct {
	UUID     string // without the urn:uuid: / uuid: prefix
	IP       string
	Name     string
	WSD      bool   // a computer over WS-Discovery; false: a UPnP device over SSDP
	Computer string // pub:Computer value, NAME/Workgroup:WG
	URL      string // the device's own web page, for SSDP presentationURL
	Kind     string // devkind.go: what it is, for people
	Category string // Explorer's category (explorerCategory), what Network groups by
	Vendor   string // the maker, "" not known
}

// annStatus: what the Cluster Master announces, for the Network names card.
type annStatus struct {
	On        bool   `json:"on"`
	Off       bool   `json:"off,omitempty"` // turned off in settings
	Computers int    `json:"computers"`
	Devices   int    `json:"devices"`
	Skipped   int    `json:"skipped"` // already show in Windows by themselves
	Err       string `json:"err,omitempty"`
	Rows      []annRow `json:"rows,omitempty"`
}

var announcer struct {
	sync.Mutex
	on        bool
	port      int
	devs      map[string]*annDev // uuid -> device
	skipped   int
	tableAt   time.Time
	probedAt  time.Time
	aliveAt   time.Time
	instance  int64
	msgNum    int64
	errs      []string
	closers   []io.Closer
	senders   map[string]*net.UDPConn // local IP -> socket for that subnet
	recentIDs []string
	noWSD     bool // the WS-Discovery port could not be opened: computers go out over SSDP
	rows      []annRow // every device, for the Local Network Discovery config page
	prefsSig  string
}

func annStatusNow(off bool) annStatus {
	announcer.Lock()
	defer announcer.Unlock()
	st := annStatus{On: announcer.on, Off: off, Skipped: announcer.skipped, Err: strings.Join(announcer.errs, "; ")}
	if announcer.on {
		st.Rows = append([]annRow(nil), announcer.rows...)
	}
	for _, d := range announcer.devs {
		if d.WSD {
			st.Computers++
		} else {
			st.Devices++
		}
	}
	return st
}

// netAnnounceLoop: only the Cluster Master announces, unless the setting is off.
func (a *App) netAnnounceLoop() {
	time.Sleep(60 * time.Second)
	for {
		a.mu.Lock()
		me := a.routerDutyLocked() // updstagger.go: not during a short stand-in
		off := a.settings().NetAnnounceOff
		prefs := a.settings().NetAnnounceDevs
		port := a.node.Port + 7
		a.mu.Unlock()
		if me && !off {
			if annStart(port) {
				annUpdate(prefs)
			}
		} else {
			// Bye only when turned off: when another device takes over as Cluster
			// Master it announces the same ids, and a late Bye would remove them.
			annStop(off)
		}
		time.Sleep(30 * time.Second)
	}
}

// ---------- local subnets ----------

// annNets: one address of this device per home subnet.
func annNets() []ifInfo {
	seen := map[string]bool{}
	var out []ifInfo
	for _, n := range localNets() {
		_, sub, err := net.ParseCIDR(fmt.Sprintf("%s/%d", n.IP, n.Mask))
		if err != nil || seen[sub.String()] {
			continue
		}
		seen[sub.String()] = true
		out = append(out, n)
	}
	return out
}

func annInSubnet(local string, mask int, remote string) bool {
	_, sub, err := net.ParseCIDR(fmt.Sprintf("%s/%d", local, mask))
	ip := net.ParseIP(remote)
	return err == nil && ip != nil && sub.Contains(ip)
}

// annLocalFor: this device's address on the subnet of remote, "" when none.
func annLocalFor(nets []ifInfo, remote string) string {
	for _, n := range nets {
		if annInSubnet(n.IP, n.Mask, remote) {
			return n.IP
		}
	}
	return ""
}

// ---------- start / stop ----------

func annStart(port int) bool {
	announcer.Lock()
	defer announcer.Unlock()
	if announcer.on {
		return true
	}
	nets := annNets()
	if len(nets) == 0 {
		return false
	}
	announcer.errs = nil
	announcer.port = port
	announcer.instance = time.Now().Unix()
	announcer.msgNum = 0
	announcer.devs = map[string]*annDev{}
	announcer.senders = map[string]*net.UDPConn{}
	announcer.tableAt, announcer.probedAt, announcer.aliveAt = time.Time{}, time.Time{}, time.Time{}
	for _, n := range nets {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(n.IP)})
		if err != nil {
			continue
		}
		if ifc, err := net.InterfaceByName(n.Name); err == nil {
			p := ipv4.NewPacketConn(c)
			p.SetMulticastInterface(ifc)
			p.SetMulticastTTL(1)
		}
		announcer.senders[n.IP] = c
		announcer.closers = append(announcer.closers, c)
	}
	ok := false
	for _, l := range []struct {
		port int
		name string
		fn   func([]byte, *net.UDPAddr)
	}{{wsdPort, "WS-Discovery", wsdHandle}, {ssdpPort, "SSDP", ssdpHandle}} {
		c, err := annListen(nets, l.port)
		if l.port == wsdPort {
			announcer.noWSD = err != nil
		}
		if err != nil {
			announcer.errs = append(announcer.errs, fmt.Sprintf("%s port %d: %v", l.name, l.port, err))
			continue
		}
		ok = true
		announcer.closers = append(announcer.closers, c)
		go annRead(c, l.fn)
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf(":%d", port))
	if err != nil {
		announcer.errs = append(announcer.errs, fmt.Sprintf("description port %d: %v", port, err))
		ok = false
	} else {
		srv := &http.Server{Handler: http.HandlerFunc(annHTTP), ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
		go srv.Serve(ln)
		announcer.closers = append(announcer.closers, srv)
	}
	if !ok {
		for _, c := range announcer.closers {
			c.Close()
		}
		announcer.closers = nil
		log.Printf("Windows network announcements could not start: %s", strings.Join(announcer.errs, "; "))
		return false
	}
	announcer.on = true
	log.Printf("Windows network announcements on (descriptions on port %d)", port)
	return true
}

// annListen: one socket on the multicast group, joined on every home adapter.
func annListen(nets []ifInfo, port int) (*net.UDPConn, error) {
	group := &net.UDPAddr{IP: net.ParseIP(annGroup), Port: port}
	var first *net.Interface
	var rest []*net.Interface
	seen := map[string]bool{}
	for _, n := range localNets() {
		if seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		if ifc, err := net.InterfaceByName(n.Name); err == nil {
			if first == nil {
				first = ifc
			} else {
				rest = append(rest, ifc)
			}
		}
	}
	c, err := net.ListenMulticastUDP("udp4", first, group)
	if err != nil {
		return nil, err
	}
	p := ipv4.NewPacketConn(c)
	for _, ifc := range rest {
		p.JoinGroup(ifc, group)
	}
	c.SetReadBuffer(256 << 10)
	return c, nil
}

func annRead(c *net.UDPConn, fn func([]byte, *net.UDPAddr)) {
	buf := make([]byte, 65536)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		b := append([]byte(nil), buf[:n]...)
		go fn(b, from)
	}
}

func annStop(sendBye bool) {
	announcer.Lock()
	if !announcer.on {
		announcer.Unlock()
		return
	}
	devs := announcer.devs
	announcer.Unlock()
	if sendBye {
		for _, d := range devs {
			annBye(d)
		}
	}
	announcer.Lock()
	for _, c := range announcer.closers {
		c.Close()
	}
	announcer.closers, announcer.senders, announcer.devs = nil, nil, map[string]*annDev{}
	announcer.on, announcer.skipped = false, 0
	announcer.Unlock()
	log.Printf("Windows network announcements off")
}

// ---------- choosing what to announce ----------

func annUUID(kind, key string) string {
	h := sha1.Sum([]byte("actiontunnel-netannounce|" + kind + "|" + strings.ToLower(key)))
	h[6] = h[6]&0x0f | 0x50 // version 5
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// annPlan: the devices to announce from the name table. self: this device's addresses;
// wsdIPs / ssdpIPs: addresses that already answer WS-Discovery / SSDP themselves.
// noWSD: this device cannot use the WS-Discovery port, so computers go out over SSDP too.
func annPlan(names []netName, self, wsdIPs, ssdpIPs map[string]bool, nets []ifInfo, noWSD bool) (map[string]*annDev, int) {
	rows := annRows(names, self, wsdIPs, ssdpIPs, nets, noWSD, nil, nil)
	return annPlanOf(rows, noWSD), annSkipped(rows)
}

// AnnPref: a person's choice for one device on Local Network Discovery.
type AnnPref struct {
	Off  *bool  `json:"off,omitempty"`  // nil: the default (see annDefaultOn)
	Name string `json:"name,omitempty"` // announced name; "": the name found
}

// annRow: one device Local Network Discovery can announce, for its config page.
type annRow struct {
	Key       string `json:"key"` // MAC, or IP without one: the AnnPref key
	IP        string `json:"ip"`
	MAC       string `json:"mac,omitempty"`
	Name      string `json:"name"`      // the name found
	Announced string `json:"announced"` // the name it is announced under
	DefName   string `json:"defName"`   // the name it is announced under without a choice
	Web       string `json:"web,omitempty"`
	Computer  bool   `json:"computer,omitempty"` // a file-sharing computer (WS-Discovery)
	UUIDName  bool   `json:"uuidName,omitempty"`
	On        bool   `json:"on"`               // announced
	Default   bool   `json:"default"`          // what On is without a choice
	Chosen    bool   `json:"chosen,omitempty"` // a person chose On
	Self      bool   `json:"self,omitempty"`   // shows in Windows by itself: never announced
	Kind      string `json:"kind"`             // devkind.go: smart plug, light dimmer, TV…
	Vendor    string `json:"vendor,omitempty"` // the maker, from the MAC or the router
	netbios   string
	workgroup string
}

var uuidRE = regexp.MustCompile(`(?i)[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}`)

// annDefaultOn: devices are announced unless they have no web page and their name is
// a UUID, which says nothing to a person (Chromecasts, smart speakers, plugs).
func annDefaultOn(web string, uuidName bool) bool { return web != "" || !uuidName }

func annKey(e netName) string {
	if e.MAC != "" {
		return strings.ToLower(e.MAC)
	}
	return e.IP
}

// annRows: every named device on the home subnets, with what it is announced as.
// web is each address's web page ("" none; nil: not looked at, counted as none for
// the default only when the name is a UUID).
func annRows(names []netName, self, wsdIPs, ssdpIPs map[string]bool, nets []ifInfo, noWSD bool, web map[string]string, prefs map[string]AnnPref) []annRow {
	var out []annRow
	for _, e := range names {
		if e.Name == "" || self[e.IP] || annLocalFor(nets, e.IP) == "" {
			continue
		}
		r := annRow{Key: annKey(e), IP: e.IP, MAC: e.MAC, Name: e.Name, Web: web[e.IP], UUIDName: uuidRE.MatchString(e.Name),
			netbios: strings.TrimSpace(e.NetBIOS), workgroup: strings.TrimSpace(e.Workgroup)}
		r.Computer = r.netbios != "" && !noWSD
		r.Vendor = devVendor(e.MAC)
		r.Kind = devKind(r.Name, r.Vendor, r.netbios != "")
		switch {
		case wsdIPs[e.IP]:
			r.Self = true
		case !r.Computer && ssdpIPs[e.IP]:
			r.Self = true
		}
		r.Default = annDefaultOn(r.Web, r.UUIDName)
		r.On = r.Default && !r.Self
		r.Announced = r.Name
		if r.Computer {
			r.Announced = strings.ToUpper(r.netbios)
		}
		r.DefName = r.Announced
		if p, ok := prefs[r.Key]; ok {
			if p.Off != nil && !r.Self {
				r.On, r.Chosen = !*p.Off, true
			}
			if n := strings.TrimSpace(p.Name); n != "" {
				r.Announced = n
			}
		}
		out = append(out, r)
	}
	return out
}

func annSkipped(rows []annRow) int {
	n := 0
	for _, r := range rows {
		if r.Self {
			n++
		}
	}
	return n
}

// annPlanOf: the devices to announce, from the rows that are on.
func annPlanOf(rows []annRow, noWSD bool) map[string]*annDev {
	out := map[string]*annDev{}
	for _, r := range rows {
		if !r.On || r.Self {
			continue
		}
		if r.Computer {
			wg := r.workgroup
			if wg == "" {
				wg = "WORKGROUP"
			}
			// the computer name stays the NetBIOS name so \\NAME still opens it in
			// Explorer; a chosen name is its friendly name (description)
			d := &annDev{UUID: annUUID("wsd", r.Key), IP: r.IP, Name: r.Announced, WSD: true,
				Computer: strings.ToUpper(r.netbios) + "/Workgroup:" + strings.ToUpper(wg),
				Kind:     r.Kind, Category: explorerCategory(r.Kind), Vendor: r.Vendor}
			out[d.UUID] = d
			continue
		}
		d := &annDev{UUID: annUUID("ssdp", r.Key), IP: r.IP, Name: r.Announced, URL: r.Web,
			Kind: r.Kind, Category: explorerCategory(r.Kind), Vendor: r.Vendor}
		out[d.UUID] = d
	}
	return out
}

// annWebPage: http(s)://ip/ when the device answers on port 80 or 443.
func annWebPage(ip string) string {
	for _, p := range []struct {
		port   int
		scheme string
	}{{80, "http"}, {443, "https"}} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, fmt.Sprint(p.port)), 500*time.Millisecond)
		if err == nil {
			c.Close()
			return p.scheme + "://" + ip + "/"
		}
	}
	return ""
}

// annWebCache: each address's web page, looked at again after six hours (devices
// rarely gain or lose one).
var annWebCache = struct {
	sync.Mutex
	m map[string]annWebSeen
}{m: map[string]annWebSeen{}}

type annWebSeen struct {
	url string
	at  time.Time
}

func annWebPages(ips []string) map[string]string {
	out := map[string]string{}
	var todo []string
	annWebCache.Lock()
	for _, ip := range ips {
		if c, ok := annWebCache.m[ip]; ok && time.Since(c.at) < 6*time.Hour {
			out[ip] = c.url
		} else {
			todo = append(todo, ip)
		}
	}
	annWebCache.Unlock()
	sem := make(chan struct{}, 16)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ip := range todo {
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			sem <- struct{}{}
			u := annWebPage(ip)
			<-sem
			mu.Lock()
			out[ip] = u
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	annWebCache.Lock()
	for _, ip := range todo {
		annWebCache.m[ip] = annWebSeen{out[ip], time.Now()}
	}
	annWebCache.Unlock()
	return out
}

func annPrefsSig(p map[string]AnnPref) string {
	b, _ := json.Marshal(p) // map keys come out sorted
	return string(b)
}

// annUpdate: after each browse, a change on the config page (and every 10 minutes)
// work out the devices again and announce the changes; SSDP entries are announced
// again before they expire.
func annUpdate(prefs map[string]AnnPref) {
	_, at := nameTable()
	sig := annPrefsSig(prefs)
	announcer.Lock()
	due := !at.Equal(announcer.tableAt) || time.Since(announcer.probedAt) > 10*time.Minute || sig != announcer.prefsSig
	announcer.Unlock()
	if due && !at.IsZero() {
		var wsdIPs, ssdpIPs map[string]bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); wsdIPs = wsdProbe(3 * time.Second) }()
		go func() {
			defer wg.Done()
			ssdpIPs = map[string]bool{}
			for k := range ssdpSearch("upnp:rootdevice", 3*time.Second) {
				ip, _, _ := strings.Cut(k, "|")
				ssdpIPs[ip] = true
			}
		}()
		wg.Wait()
		names, _ := nameTable()
		self := map[string]bool{}
		for _, n := range localNets() {
			self[n.IP] = true
		}
		announcer.Lock()
		noWSD := announcer.noWSD
		announcer.Unlock()
		nets := annNets()
		var ips []string
		for _, e := range names {
			if e.Name != "" && !self[e.IP] && annLocalFor(nets, e.IP) != "" {
				ips = append(ips, e.IP)
			}
		}
		rows := annRows(names, self, wsdIPs, ssdpIPs, nets, noWSD, annWebPages(ips), prefs)
		plan, skipped := annPlanOf(rows, noWSD), annSkipped(rows)
		announcer.Lock()
		if !announcer.on {
			announcer.Unlock()
			return
		}
		old := announcer.devs
		var gone, added []*annDev
		for id, d := range old {
			if plan[id] == nil {
				gone = append(gone, d)
			}
		}
		for id, d := range plan {
			if o := old[id]; o == nil || *o != *d {
				added = append(added, d)
			}
		}
		announcer.devs, announcer.skipped, announcer.rows = plan, skipped, rows
		announcer.tableAt, announcer.probedAt, announcer.prefsSig = at, time.Now(), sig
		announcer.Unlock()
		for _, d := range gone {
			annBye(d)
		}
		for _, d := range added {
			annHello(d)
		}
	}
	announcer.Lock()
	refresh := time.Since(announcer.aliveAt) > 10*time.Minute
	if refresh {
		announcer.aliveAt = time.Now()
	}
	var ssdp []*annDev
	for _, d := range announcer.devs {
		if !d.WSD {
			ssdp = append(ssdp, d)
		}
	}
	announcer.Unlock()
	if refresh {
		for _, d := range ssdp {
			ssdpNotify(d, true)
		}
	}
}

// ---------- sending ----------

// annSend: a datagram from this device's address on the subnet of dev (or to), so the
// addresses inside it are ones the receiver can reach.
func annSend(subnetOf string, b []byte, to *net.UDPAddr) {
	announcer.Lock()
	var c *net.UDPConn
	for _, n := range annNets() {
		if annInSubnet(n.IP, n.Mask, subnetOf) {
			c = announcer.senders[n.IP]
			break
		}
	}
	announcer.Unlock()
	if c != nil {
		c.WriteToUDP(b, to)
	}
}

func annGroupAddr(port int) *net.UDPAddr {
	return &net.UDPAddr{IP: net.ParseIP(annGroup), Port: port}
}

func annHello(d *annDev) {
	if d.WSD {
		local := annLocalFor(annNets(), d.IP)
		if local == "" {
			return
		}
		b := []byte(wsdHello(d, annXAddr(local, d), annNextSeq()))
		for i := 0; i < 2; i++ {
			annSend(d.IP, b, annGroupAddr(wsdPort))
			time.Sleep(50 * time.Millisecond)
		}
		return
	}
	ssdpNotify(d, true)
}

func annBye(d *annDev) {
	if d.WSD {
		annSend(d.IP, []byte(wsdBye(d, annNextSeq())), annGroupAddr(wsdPort))
		return
	}
	ssdpNotify(d, false)
}

type annSeq struct{ Instance, Num int64 }

func annNextSeq() annSeq {
	announcer.Lock()
	defer announcer.Unlock()
	announcer.msgNum++
	return annSeq{announcer.instance, announcer.msgNum}
}

func annXAddr(local string, d *annDev) string {
	announcer.Lock()
	port := announcer.port
	announcer.Unlock()
	return fmt.Sprintf("http://%s:%d/wsd/%s", local, port, d.UUID)
}

func annLocation(local string, d *annDev) string {
	announcer.Lock()
	port := announcer.port
	announcer.Unlock()
	return fmt.Sprintf("http://%s:%d/ssdp/%s.xml", local, port, d.UUID)
}

// annSeen: true the second time a message id arrives (repeats, several adapters).
func annSeen(id string) bool {
	if id == "" {
		return false
	}
	announcer.Lock()
	defer announcer.Unlock()
	for _, x := range announcer.recentIDs {
		if x == id {
			return true
		}
	}
	announcer.recentIDs = append(announcer.recentIDs, id)
	if len(announcer.recentIDs) > 64 {
		announcer.recentIDs = announcer.recentIDs[len(announcer.recentIDs)-64:]
	}
	return false
}

func annDevsSorted(wsd bool) []*annDev {
	announcer.Lock()
	defer announcer.Unlock()
	var out []*annDev
	for _, d := range announcer.devs {
		if d.WSD == wsd {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	return out
}

func annDev1(uuid string) *annDev {
	announcer.Lock()
	defer announcer.Unlock()
	return announcer.devs[uuid]
}

// ---------- WS-Discovery ----------

func xesc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func wsdEnvelope(action, to, relatesTo string, seq *annSeq, body string) string {
	var h strings.Builder
	fmt.Fprintf(&h, `<wsa:To>%s</wsa:To><wsa:Action>%s</wsa:Action><wsa:MessageID>urn:uuid:%s</wsa:MessageID>`, xesc(to), xesc(action), randUUID())
	if relatesTo != "" {
		fmt.Fprintf(&h, `<wsa:RelatesTo>%s</wsa:RelatesTo>`, xesc(relatesTo))
	}
	if seq != nil {
		fmt.Fprintf(&h, `<wsd:AppSequence InstanceId="%d" SequenceId="urn:uuid:%s" MessageNumber="%d"/>`, seq.Instance, annUUID("seq", "1"), seq.Num)
	}
	return `<?xml version="1.0" encoding="utf-8"?>` +
		`<soap:Envelope xmlns:soap="` + nsSOAP + `" xmlns:wsa="` + nsWSA + `" xmlns:wsd="` + nsWSD + `" xmlns:wsx="` + nsWSX + `" xmlns:wsdp="` + nsWSDP + `" xmlns:pnpx="` + nsPNPX + `" xmlns:pub="` + nsPUB + `">` +
		`<soap:Header>` + h.String() + `</soap:Header><soap:Body>` + body + `</soap:Body></soap:Envelope>`
}

func randUUID() string { return annUUID("msg", randHex(16)) }

func wsdEPR(d *annDev) string {
	return `<wsa:EndpointReference><wsa:Address>urn:uuid:` + d.UUID + `</wsa:Address></wsa:EndpointReference>`
}

func wsdMatchBody(d *annDev, xaddr string) string {
	return wsdEPR(d) + `<wsd:Types>wsdp:Device pub:Computer</wsd:Types><wsd:XAddrs>` + xesc(xaddr) + `</wsd:XAddrs><wsd:MetadataVersion>1</wsd:MetadataVersion>`
}

func wsdHello(d *annDev, xaddr string, seq annSeq) string {
	return wsdEnvelope(nsWSD+"/Hello", wsdTo, "", &seq, `<wsd:Hello>`+wsdMatchBody(d, xaddr)+`</wsd:Hello>`)
}

func wsdBye(d *annDev, seq annSeq) string {
	return wsdEnvelope(nsWSD+"/Bye", wsdTo, "", &seq, `<wsd:Bye>`+wsdEPR(d)+`</wsd:Bye>`)
}

func wsdProbeMatch(d *annDev, xaddr, relatesTo string, seq annSeq) string {
	return wsdEnvelope(nsWSD+"/ProbeMatches", wsaAnonymous, relatesTo, &seq, `<wsd:ProbeMatches><wsd:ProbeMatch>`+wsdMatchBody(d, xaddr)+`</wsd:ProbeMatch></wsd:ProbeMatches>`)
}

func wsdResolveMatch(d *annDev, xaddr, relatesTo string, seq annSeq) string {
	return wsdEnvelope(nsWSD+"/ResolveMatches", wsaAnonymous, relatesTo, &seq, `<wsd:ResolveMatches><wsd:ResolveMatch>`+wsdMatchBody(d, xaddr)+`</wsd:ResolveMatch></wsd:ResolveMatches>`)
}

func wsdGetResponse(d *annDev, relatesTo string) string {
	body := `<wsx:Metadata>` +
		`<wsx:MetadataSection Dialect="` + nsWSDP + `/ThisDevice"><wsdp:ThisDevice><wsdp:FriendlyName>` + xesc(d.Name) + `</wsdp:FriendlyName><wsdp:FirmwareVersion>` + version + `</wsdp:FirmwareVersion><wsdp:SerialNumber>` + d.UUID + `</wsdp:SerialNumber></wsdp:ThisDevice></wsx:MetadataSection>` +
		`<wsx:MetadataSection Dialect="` + nsWSDP + `/ThisModel"><wsdp:ThisModel><wsdp:Manufacturer>` + xesc(annMaker(d)) + `</wsdp:Manufacturer><wsdp:ModelName>` + xesc(annModel(d)) + `</wsdp:ModelName><pnpx:DeviceCategory>` + xesc(wsdCategory(d)) + `</pnpx:DeviceCategory></wsdp:ThisModel></wsx:MetadataSection>` +
		`<wsx:MetadataSection Dialect="` + nsWSDP + `/Relationship"><wsdp:Relationship Type="` + nsWSDP + `/host"><wsdp:Host>` + wsdEPR(d) +
		`<wsdp:Types>pub:Computer</wsdp:Types><wsdp:ServiceId>urn:uuid:` + d.UUID + `</wsdp:ServiceId><pub:Computer>` + xesc(d.Computer) + `</pub:Computer></wsdp:Host></wsdp:Relationship></wsx:MetadataSection>` +
		`</wsx:Metadata>`
	return wsdEnvelope("http://schemas.xmlsoap.org/ws/2004/09/transfer/GetResponse", wsaAnonymous, relatesTo, nil, body)
}

func wsdProbeMsg() string {
	return wsdEnvelope(nsWSD+"/Probe", wsdTo, "", nil, `<wsd:Probe><wsd:Types>wsdp:Device</wsd:Types></wsd:Probe>`)
}

// wsdMsg: the parts of a SOAP message the announcer looks at.
type wsdMsg struct {
	Action, MessageID, Types string
	Addresses                []string
	BodyKind                 string // local name of the first element of the body
}

func parseWSD(b []byte) (wsdMsg, bool) {
	var m wsdMsg
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	var path []string
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return m, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
			text.Reset()
			if len(path) == 3 && path[1] == "Body" && m.BodyKind == "" {
				m.BodyKind = t.Name.Local
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			v := strings.TrimSpace(text.String())
			if len(path) == 3 && path[1] == "Header" {
				switch t.Name.Local {
				case "Action":
					m.Action = v
				case "MessageID":
					m.MessageID = v
				}
			}
			if len(path) >= 3 && path[1] == "Body" {
				switch t.Name.Local {
				case "Types":
					m.Types = v
				case "Address":
					m.Addresses = append(m.Addresses, v)
				}
			}
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
			text.Reset()
		}
	}
	return m, m.Action != "" || m.BodyKind != ""
}

// wsdTypesMatch: a probe for no type, a device or a computer matches the announced ones.
func wsdTypesMatch(types string) bool {
	f := strings.Fields(types)
	if len(f) == 0 {
		return true
	}
	for _, t := range f {
		if i := strings.LastIndexAny(t, ":/"); i >= 0 {
			t = t[i+1:]
		}
		if t != "Device" && t != "Computer" {
			return false // every type in a probe must match
		}
	}
	return true
}

func wsdHandle(b []byte, from *net.UDPAddr) {
	m, ok := parseWSD(b)
	if !ok || annSeen(m.MessageID) {
		return
	}
	local := annLocalFor(annNets(), from.IP.String())
	if local == "" {
		return
	}
	switch {
	case m.BodyKind == "Probe" || strings.HasSuffix(m.Action, "/Probe"):
		if !wsdTypesMatch(m.Types) {
			return
		}
		for _, d := range annDevsSorted(true) {
			annSend(from.IP.String(), []byte(wsdProbeMatch(d, annXAddr(local, d), m.MessageID, annNextSeq())), from)
			time.Sleep(5 * time.Millisecond)
		}
	case m.BodyKind == "Resolve" || strings.HasSuffix(m.Action, "/Resolve"):
		for _, a := range m.Addresses {
			if d := annDev1(strings.TrimPrefix(a, "urn:uuid:")); d != nil && d.WSD {
				annSend(from.IP.String(), []byte(wsdResolveMatch(d, annXAddr(local, d), m.MessageID, annNextSeq())), from)
			}
		}
	}
}

// wsdProbe: the addresses that answer a WS-Discovery probe by themselves.
func wsdProbe(timeout time.Duration) map[string]bool {
	out := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range annNets() {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(n.IP)})
		if err != nil {
			continue
		}
		if ifc, err := net.InterfaceByName(n.Name); err == nil {
			ipv4.NewPacketConn(c).SetMulticastInterface(ifc)
		}
		wg.Add(1)
		go func(c *net.UDPConn) {
			defer wg.Done()
			defer c.Close()
			msg := []byte(wsdProbeMsg())
			c.WriteToUDP(msg, annGroupAddr(wsdPort))
			time.Sleep(150 * time.Millisecond)
			c.WriteToUDP(msg, annGroupAddr(wsdPort))
			c.SetReadDeadline(time.Now().Add(timeout))
			buf := make([]byte, 65536)
			for {
				k, from, err := c.ReadFromUDP(buf)
				if err != nil {
					return
				}
				if m, ok := parseWSD(buf[:k]); ok && m.BodyKind == "ProbeMatches" {
					mu.Lock()
					out[from.IP.String()] = true
					mu.Unlock()
				}
			}
		}(c)
	}
	wg.Wait()
	return out
}

// ---------- SSDP ----------

func ssdpServer() string {
	return runtime.GOOS + "/1.0 UPnP/1.0 ActionTunnel/" + version
}

// ssdpTargets: NT/ST values and their USN for one device.
func ssdpTargets(d *annDev) [][2]string {
	u := "uuid:" + d.UUID
	return [][2]string{{"upnp:rootdevice", u + "::upnp:rootdevice"}, {u, u}, {annBasicDev, u + "::" + annBasicDev}}
}

func ssdpNotify(d *annDev, alive bool) {
	local := annLocalFor(annNets(), d.IP)
	if local == "" {
		return
	}
	for _, t := range ssdpTargets(d) {
		var b strings.Builder
		b.WriteString("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\n")
		if alive {
			fmt.Fprintf(&b, "CACHE-CONTROL: max-age=%d\r\nLOCATION: %s\r\nSERVER: %s\r\nNTS: ssdp:alive\r\n", annMaxAge, annLocation(local, d), ssdpServer())
		} else {
			b.WriteString("NTS: ssdp:byebye\r\n")
		}
		fmt.Fprintf(&b, "NT: %s\r\nUSN: %s\r\n\r\n", t[0], t[1])
		annSend(d.IP, []byte(b.String()), annGroupAddr(ssdpPort))
	}
}

// parseMSearch: the ST of an M-SEARCH, ok false for anything else.
func parseMSearch(b []byte) (st string, ok bool) {
	lines := strings.Split(string(b), "\r\n")
	if len(lines) < 2 || !strings.HasPrefix(strings.ToUpper(lines[0]), "M-SEARCH ") {
		return "", false
	}
	man := false
	for _, l := range lines[1:] {
		k, v, found := strings.Cut(l, ":")
		if !found {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(k)) {
		case "ST":
			st = strings.TrimSpace(v)
		case "MAN":
			man = strings.Contains(v, "ssdp:discover")
		}
	}
	return st, man && st != ""
}

func ssdpHandle(b []byte, from *net.UDPAddr) {
	st, ok := parseMSearch(b)
	if !ok {
		return
	}
	local := annLocalFor(annNets(), from.IP.String())
	if local == "" {
		return
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	for _, d := range annDevsSorted(false) {
		for _, t := range ssdpTargets(d) {
			if st != "ssdp:all" && !strings.EqualFold(st, t[0]) {
				continue
			}
			resp := fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=%d\r\nDATE: %s\r\nEXT:\r\nLOCATION: %s\r\nSERVER: %s\r\nST: %s\r\nUSN: %s\r\n\r\n",
				annMaxAge, date, annLocation(local, d), ssdpServer(), t[0], t[1])
			annSend(from.IP.String(), []byte(resp), from)
			time.Sleep(2 * time.Millisecond)
		}
	}
}

// annMaker / annModel: the maker and model Windows shows in a device's properties.
func annMaker(d *annDev) string {
	if d.Vendor != "" {
		return d.Vendor
	}
	return "Action Tunnel"
}

func annModel(d *annDev) string {
	if d.Kind != "" && d.Kind != KindDevice {
		return d.Kind
	}
	return "Seen on the network"
}

// wsdCategory: computers keep "Computers", as Windows' own publication sends; a NAS or
// printer that answers NetBIOS gets its own category.
func wsdCategory(d *annDev) string {
	if d.Category == "" || d.Kind == KindComputer {
		return "Computers"
	}
	return d.Category
}

func ssdpDescription(d *annDev) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><device>`)
	fmt.Fprintf(&b, `<deviceType>%s</deviceType><friendlyName>%s</friendlyName><manufacturer>%s</manufacturer>`, annBasicDev, xesc(d.Name), xesc(annMaker(d)))
	fmt.Fprintf(&b, `<modelDescription>%s</modelDescription><modelName>%s</modelName><modelNumber>%s</modelNumber><UDN>uuid:%s</UDN>`,
		xesc("Found by Action Tunnel's master browser at "+d.IP), xesc(annModel(d)), xesc(d.IP), d.UUID)
	// PnP-X extension: pnpx is the category File Explorer › Network groups the device
	// under, df the dotted one for Devices and Printers
	if d.Category != "" {
		fmt.Fprintf(&b, `<pnpx:X_deviceCategory xmlns:pnpx="http://schemas.microsoft.com/windows/pnpx/2005/11">%s</pnpx:X_deviceCategory>`, xesc(d.Category))
		fmt.Fprintf(&b, `<df:X_deviceCategory xmlns:df="http://schemas.microsoft.com/windows/2008/09/devicefoundation">%s</df:X_deviceCategory>`, xesc(kindCategory(d.Kind)))
	}
	if d.URL != "" {
		fmt.Fprintf(&b, `<presentationURL>%s</presentationURL>`, xesc(d.URL))
	}
	b.WriteString(`</device></root>`)
	return b.String()
}

// ---------- descriptions over HTTP (home network only) ----------

func annHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if annLocalFor(annNets(), host) == "" {
		http.Error(w, "home network only", http.StatusForbidden)
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/ssdp/") && strings.HasSuffix(r.URL.Path, ".xml") && r.Method == http.MethodGet:
		d := annDev1(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/ssdp/"), ".xml"))
		if d == nil || d.WSD {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
		io.WriteString(w, ssdpDescription(d))
	case strings.HasPrefix(r.URL.Path, "/wsd/") && r.Method == http.MethodPost:
		d := annDev1(strings.TrimPrefix(r.URL.Path, "/wsd/"))
		if d == nil || !d.WSD {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		m, ok := parseWSD(b)
		if !ok || !strings.HasSuffix(m.Action, "/transfer/Get") {
			http.Error(w, "unsupported", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		io.WriteString(w, wsdGetResponse(d, m.MessageID))
	default:
		http.NotFound(w, r)
	}
}
