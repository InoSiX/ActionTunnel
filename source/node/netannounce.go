package main

// Windows Network view (0.9.9): what File Explorer's Network folder shows on every
// Windows PC of the home network. Every Action Tunnel device announces itself
// (selfannounce.go). The Cluster Master stands in for the devices its master browser
// found (namebrowse.go) that say nothing themselves.
//
// Windows fills that folder from two protocols:
//   - WS-Discovery (UDP 3702): a computer (a device serving file shares, or for a
//     stand-in one with a NetBIOS name) is announced as pub:Computer NAME/Workgroup:WG,
//     the way wsdd does for Samba. Opening it in Explorer opens \\NAME.
//   - SSDP / UPnP (UDP 1900): every other named device (phones, TVs, printers without
//     WSD) is announced as a UPnP basic device with a category (devkind.go: Phones, Home
//     Automation, Network Infrastructure...), opening its web page when it has one.
// Windows shows the Cluster Master's MAC and IP for them, as it serves the descriptions,
// so each has a details page here with its own (devinfo.go says maker and model).
// Devices that already answer WS-Discovery are left alone (Windows lists them itself),
// so are Action Tunnel devices, and devices without a NetBIOS name that already answer
// SSDP (routers, TVs).
// The descriptions Windows asks for are served over plain HTTP on the device's port
// + 7 (47117), to the home network only. A device keeps the same id whichever device
// is the Cluster Master, so a new Cluster Master takes over the same entries.
// Settings > Tools > Local Network Discovery: self-announcing and standing in are
// each on by default. Each device can be left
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
	URL      string // the device's own web page, linked from its details page
	Kind     string // devkind.go: what it is, for people
	Category string // Explorer's category (explorerCategory), what Network groups by
	Vendor   string // the maker, "" not known
	Chip     string // the network chip's maker, when that is all the MAC says
	MAC      string
	MakerURL string
	Model    string // the model the device names, "" not known
	Number   string // its model number
	ModelURL string
	Rev      int64 // when this entry last changed: Windows reads it again
	Own      bool  // this device's own entry, not a stand-in
}

// annStatus: what the Cluster Master announces, for the Network names card.
type annStatus struct {
	On        bool     `json:"on"`
	Off       bool     `json:"off,omitempty"` // turned off in settings
	Computers int      `json:"computers"`
	Devices   int      `json:"devices"`
	Skipped   int      `json:"skipped"` // already show in Windows by themselves
	Err       string   `json:"err,omitempty"`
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
	noWSD     bool     // the WS-Discovery port could not be opened: computers go out over SSDP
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

// netAnnounceLoop: every device announces itself; the Cluster Master also stands in
// for the others. Each has its own setting.
func (a *App) netAnnounceLoop() {
	time.Sleep(60 * time.Second)
	for {
		a.mu.Lock()
		me := a.routerDutyLocked() // updstagger.go: not during a short stand-in
		standIn := !a.settings().NetAnnounceOff
		selfOn := !a.settings().NetSelfAnnounceOff
		prefs := a.settings().NetAnnounceDevs
		port := a.node.Port + 7
		web := a.node.Port
		info := selfInfo{ID: a.node.NodeID, Name: a.node.Name}
		a.mu.Unlock()
		netAnnounceStep(annCfg{holder: me, standIn: standIn, selfOn: selfOn, prefs: prefs, port: port}, info, web)
		time.Sleep(30 * time.Second)
	}
}

// annCfg: what this device announces right now.
type annCfg struct {
	holder, standIn, selfOn bool
	prefs                   map[string]AnnPref
	port                    int
	info                    selfInfo // this device, when selfOn and on a home network
	native                  bool     // the system already answers WS-Discovery for it
}

func netAnnounceStep(c annCfg, info selfInfo, webPort int) {
	var pref AnnPref
	if c.selfOn {
		var ok bool
		if c.info, ok = selfDescribe(info, webPort); !ok {
			c.selfOn = false
		}
		pref = selfPref(c.prefs, localNets())
	}
	shown := c.selfOn && (pref.Off == nil || !*pref.Off)
	if shown {
		name := selfDev(c.info, pref, true).Name
		mdnsPublish(mdnsPubOf(c.info, name, webPort))
		// only Windows is left to speak for itself. On Linux and DSM Action Tunnel
		// announces as well: a NAS that relied on DSM's went missing
		c.native = selfNativeWSD()
	} else {
		mdnsUnpublish()
	}
	if (c.holder && (c.standIn || c.selfOn)) || (shown && !c.native) {
		if annStart(c.port) {
			annUpdate(c)
		}
		return
	}
	// nothing left to announce. A Cluster Master that took over announces the same
	// stand-in ids, and a late Bye from here would remove them.
	announcer.Lock()
	var bye []*annDev
	for _, d := range announcer.devs {
		if d.Own || !c.standIn {
			bye = append(bye, d)
		}
	}
	announcer.Unlock()
	for _, d := range bye {
		annBye(d)
	}
	annStop(false)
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
	// corrections to what was found out about the device; "": as found
	Maker string `json:"maker,omitempty"`
	Model string `json:"model,omitempty"`
	Web   string `json:"web,omitempty"` // its web page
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
	App       bool   `json:"app,omitempty"`    // an Action Tunnel device: announces itself
	Kind      string `json:"kind"`             // devkind.go: smart plug, light dimmer, TV…
	Vendor    string `json:"vendor,omitempty"` // the maker, from the device or its MAC
	Chip      string `json:"chip,omitempty"`   // the network chip's maker, when that is all the MAC says
	MakerURL  string `json:"makerUrl,omitempty"`
	Model     string `json:"model,omitempty"`
	Number    string `json:"modelNumber,omitempty"`
	ModelURL  string `json:"modelUrl,omitempty"`
	netbios     string
	workgroup   string
	hasHostName bool // has mDNS or DNS name (preferred when deduplicating dual-NIC NetBIOS hosts)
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
// facts is what each address said about itself (devinfo.go); nil: not asked.
func annRows(names []netName, self, wsdIPs, ssdpIPs map[string]bool, nets []ifInfo, noWSD bool, facts map[string]devInfo, prefs map[string]AnnPref) []annRow {
	var out []annRow
	for _, e := range names {
		if e.Name == "" || self[e.IP] || annLocalFor(nets, e.IP) == "" {
			continue
		}
		info, chip := devDescribe(facts[e.IP], e.MAC, prefs[annKey(e)])
		r := annRow{Key: annKey(e), IP: e.IP, MAC: e.MAC, Name: e.Name, Web: info.Web, UUIDName: uuidRE.MatchString(e.Name),
			Vendor: info.Maker, Chip: chip, MakerURL: info.MakerURL, Model: info.Model, Number: info.ModelNumber, ModelURL: info.ModelURL,
			netbios: strings.TrimSpace(e.NetBIOS), workgroup: strings.TrimSpace(e.Workgroup),
			hasHostName: strings.TrimSpace(e.MDNS) != "" || strings.TrimSpace(e.DNS) != ""}
		r.Computer = r.netbios != "" && !noWSD
		r.Kind = devKindOf(r.Name, e.MAC, info, r.netbios != "")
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
	bestWSD := map[string]annRow{}
	wsdUUID := map[string]string{}
	for _, r := range rows {
		if !r.On || r.Self || r.App {
			continue
		}
		if r.Computer {
			wg := r.workgroup
			if wg == "" {
				wg = "WORKGROUP"
			}
			comp := strings.ToUpper(r.netbios) + "/Workgroup:" + strings.ToUpper(wg)
			if prev, ok := bestWSD[comp]; ok && !annBetterWSD(r, prev) {
				continue
			}
			if oldID, ok := wsdUUID[comp]; ok {
				delete(out, oldID)
			}
			// the computer name stays the NetBIOS name so \\NAME still opens it in
			// Explorer; a chosen name is its friendly name (description)
			d := &annDev{UUID: annUUID("wsd", r.Key), IP: r.IP, Name: r.Announced, WSD: true,
				Computer: comp,
				Kind:     r.Kind, Category: explorerCategory(r.Kind), URL: r.Web}
			annDetails(d, r)
			out[d.UUID] = d
			bestWSD[comp] = r
			wsdUUID[comp] = d.UUID
			continue
		}
		d := &annDev{UUID: annUUID("ssdp", r.Key), IP: r.IP, Name: r.Announced, URL: r.Web,
			Kind: r.Kind, Category: explorerCategory(r.Kind)}
		annDetails(d, r)
		out[d.UUID] = d
	}
	return out
}

// annBetterWSD picks which NIC to announce when two interfaces share the same
// NetBIOS name and workgroup: prefer one with mDNS/DNS, then the lower IP.
func annBetterWSD(cand, cur annRow) bool {
	if cand.hasHostName != cur.hasHostName {
		return cand.hasHostName
	}
	return ipLess(cand.IP, cur.IP)
}

// annDetails copies what was found out about a device into its announcement.
func annDetails(d *annDev, r annRow) {
	d.MAC, d.Vendor, d.Chip, d.MakerURL = r.MAC, r.Vendor, r.Chip, r.MakerURL
	d.Model, d.Number, d.ModelURL = r.Model, r.Number, r.ModelURL
}

// annChanges: the entries to take back (gone, or changed) and to announce (new, or
// changed), stamping each plan entry with when it last changed.
func annChanges(old, plan map[string]*annDev, now int64) (gone, added []*annDev) {
	for id, d := range old {
		if plan[id] == nil {
			gone = append(gone, d)
		}
	}
	for id, d := range plan {
		if o := old[id]; o != nil {
			d.Rev = o.Rev
			if *o == *d {
				continue
			}
			if !d.WSD {
				gone = append(gone, o) // SSDP has no version: leave, then come back
			}
		}
		d.Rev = now
		added = append(added, d)
	}
	return gone, added
}

func annPrefsSig(p map[string]AnnPref) string {
	b, _ := json.Marshal(p) // map keys come out sorted
	return string(b)
}

// annUpdate: after each browse, a change on the config page (and every 10 minutes)
// work out the devices again and announce the changes; SSDP entries are announced
// again before they expire.
func annUpdate(c annCfg) {
	var at time.Time
	if c.holder {
		_, at = nameTable()
	}
	prefs := c.prefs
	mine, _ := json.Marshal([]any{c.holder, c.standIn, c.selfOn, c.native, c.info})
	sig := annPrefsSig(prefs) + string(mine)
	announcer.Lock()
	due := !at.Equal(announcer.tableAt) || time.Since(announcer.probedAt) > 10*time.Minute || sig != announcer.prefsSig
	announcer.Unlock()
	if due && (!c.holder || !at.IsZero()) {
		own := annDevIDs()
		announcer.Lock()
		noWSD := announcer.noWSD
		announcer.Unlock()
		plan := map[string]*annDev{}
		var rows []annRow
		skipped := 0
		if c.holder {
			var wsdIPs, ssdpIPs, apps map[string]bool
			var wg sync.WaitGroup
			wg.Add(3)
			go func() { defer wg.Done(); wsdIPs = wsdProbeExcluding(3*time.Second, own) }()
			go func() { defer wg.Done(); apps = annSelfAnnouncers(3 * time.Second) }()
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
			self := annOwnIPs()
			nets := annNets()
			facts := devFacts(namedDevices(names, self, nets))
			rows = annRows(names, self, wsdIPs, ssdpIPs, nets, noWSD, facts, prefs)
			annMarkApps(rows, apps, prefs)
			if c.standIn {
				plan, skipped = annPlanOf(rows, noWSD), annSkipped(rows)
			} else {
				kept := rows[:0]
				for _, r := range rows {
					if r.App {
						kept = append(kept, r)
					}
				}
				rows = kept
			}
		}
		if c.selfOn {
			p := selfPref(prefs, localNets())
			if c.holder {
				rows = append([]annRow{selfRow(c.info, p, c.native)}, rows...)
			}
			if !c.native && (p.Off == nil || !*p.Off) {
				d := selfDev(c.info, p, noWSD)
				plan[d.UUID] = d
			}
		}
		announcer.Lock()
		if !announcer.on {
			announcer.Unlock()
			return
		}
		gone, added := annChanges(announcer.devs, plan, time.Now().Unix())
		announcer.devs, announcer.skipped, announcer.rows = plan, skipped, rows
		announcer.tableAt, announcer.probedAt, announcer.prefsSig = at, time.Now(), sig
		announcer.Unlock()
		for _, d := range gone {
			// standing in passed to another Cluster Master: it uses the same ids
			if d.Own || c.holder || !c.standIn {
				annBye(d)
			}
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

// namedDevices: the other devices on the home subnets that have a name, IP -> MAC.
func namedDevices(names []netName, self map[string]bool, nets []ifInfo) map[string]string {
	out := map[string]string{}
	for _, e := range names {
		if e.Name != "" && !self[e.IP] && annLocalFor(nets, e.IP) != "" {
			out[e.IP] = e.MAC
		}
	}
	return out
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

func annOwnDev() *annDev {
	announcer.Lock()
	defer announcer.Unlock()
	for _, d := range announcer.devs {
		if d.Own {
			return d
		}
	}
	return nil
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
	return wsdEPR(d) + `<wsd:Types>wsdp:Device pub:Computer</wsd:Types><wsd:XAddrs>` + xesc(xaddr) + `</wsd:XAddrs><wsd:MetadataVersion>` + fmt.Sprint(max(d.Rev, 1)) + `</wsd:MetadataVersion>`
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

// wsdGetResponse: info is the address of the device's details page. The elements of
// ThisModel and ThisDevice are in the order the Devices Profile gives them.
func wsdGetResponse(d *annDev, relatesTo, info string) string {
	el := func(name, v string) string {
		if v == "" {
			return ""
		}
		return `<wsdp:` + name + `>` + xesc(v) + `</wsdp:` + name + `>`
	}
	body := `<wsx:Metadata>` +
		`<wsx:MetadataSection Dialect="` + nsWSDP + `/ThisDevice"><wsdp:ThisDevice>` + el("FriendlyName", d.Name) + el("SerialNumber", annSerial(d)) + `</wsdp:ThisDevice></wsx:MetadataSection>` +
		`<wsx:MetadataSection Dialect="` + nsWSDP + `/ThisModel"><wsdp:ThisModel>` + el("Manufacturer", annMaker(d)) + el("ManufacturerUrl", d.MakerURL) +
		el("ModelName", annModel(d)) + el("ModelNumber", annNumber(d)) + el("ModelUrl", d.ModelURL) + el("PresentationUrl", info) +
		`<pnpx:DeviceCategory>` + xesc(wsdCategory(d)) + `</pnpx:DeviceCategory></wsdp:ThisModel></wsx:MetadataSection>` +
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
	return wsdProbeExcluding(timeout, nil)
}

func wsdIsOwnProbeMatch(m wsdMsg, own map[string]bool) bool {
	if len(own) == 0 || len(m.Addresses) == 0 {
		return false
	}
	for _, a := range m.Addresses {
		if !own[strings.TrimPrefix(a, "urn:uuid:")] {
			return false
		}
	}
	return true
}

// wsdProbeExcluding is like wsdProbe, ignoring ProbeMatches whose endpoint
// references all belong to own (this announcer's own announced devices).
func wsdProbeExcluding(timeout time.Duration, own map[string]bool) map[string]bool {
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
				if m, ok := parseWSD(buf[:k]); ok && m.BodyKind == "ProbeMatches" && !wsdIsOwnProbeMatch(m, own) {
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
	if st == annSelfST {
		if d := annOwnDev(); d != nil {
			var ips []string
			for ip := range annOwnIPs() {
				ips = append(ips, ip)
			}
			sort.Strings(ips)
			annSend(from.IP.String(), []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=%d\r\nDATE: %s\r\nEXT:\r\nSERVER: %s\r\nST: %s\r\nUSN: uuid:%s::%s\r\n%s: %s\r\n\r\n",
				annMaxAge, date, ssdpServer(), annSelfST, d.UUID, annSelfST, annSelfHeader, strings.Join(ips, ","))), from)
		}
		return
	}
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

// annMaker, annModel, annNumber, annSerial: what Windows shows in a device's
// properties. It takes "MAC address" and "IP address" from whoever serves the
// description (the Cluster Master), so the device's own go in Serial number and, when
// it names no model number, Model number.
func annMaker(d *annDev) string {
	switch {
	case d.Vendor != "":
		return d.Vendor
	case d.Chip != "":
		return "Unknown (" + d.Chip + " chip)"
	}
	return "Unknown"
}

func annModel(d *annDev) string {
	switch {
	case d.Model != "":
		return d.Model
	case d.Kind != "" && d.Kind != KindDevice:
		return d.Kind
	}
	return "Seen on the network"
}

func annNumber(d *annDev) string {
	if d.Number != "" {
		return d.Number
	}
	return d.IP
}

func annSerial(d *annDev) string { return strings.ToUpper(d.MAC) }

func annInfoPath(d *annDev) string { return "/info/" + d.UUID }

// annInfoURL: the details page as an address on the device's subnet, "" when none.
func annInfoURL(d *annDev) string {
	local := annLocalFor(annNets(), d.IP)
	if local == "" {
		return ""
	}
	announcer.Lock()
	port := announcer.port
	announcer.Unlock()
	return fmt.Sprintf("http://%s:%d%s", local, port, annInfoPath(d))
}

// annInfoPage: what Windows' "Device webpage" opens: the device's own details, which
// Windows' properties cannot all hold.
func annInfoPage(d *annDev) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + xesc(d.Name) + `</title>` +
		`<style>:root{color-scheme:light dark}body{font:15px/1.5 system-ui,sans-serif;max-width:34rem;margin:2rem auto;padding:0 1rem}` +
		`h1{font-size:1.3rem;overflow-wrap:anywhere}dt{opacity:.65;font-size:.85rem;margin-top:.7rem}dd{margin:0;overflow-wrap:anywhere}` +
		`.open{display:inline-block;margin-top:1.4rem;padding:.5rem 1rem;border:1px solid;border-radius:6px;text-decoration:none}</style></head><body>`)
	b.WriteString(`<h1>` + xesc(d.Name) + `</h1><dl>`)
	row := func(label, v, link string) {
		if v == "" {
			return
		}
		h := xesc(v)
		if link = devLink(link); link != "" {
			h = `<a href="` + xesc(link) + `" rel="noreferrer">` + h + `</a>`
		}
		b.WriteString(`<dt>` + label + `</dt><dd>` + h + `</dd>`)
	}
	kind := d.Kind
	if kind == KindDevice {
		kind = ""
	}
	row("Type", kind, "")
	row("Manufacturer", d.Vendor, d.MakerURL)
	row("Network chip", d.Chip, "")
	row("Model", d.Model, d.ModelURL)
	row("Model number", d.Number, "")
	row("IP address", d.IP, "")
	row("MAC address", annSerial(d), "")
	b.WriteString(`</dl>`)
	if u := devLink(d.URL); u != "" {
		b.WriteString(`<a class="open" href="` + xesc(u) + `" rel="noreferrer">Open the device's web page</a>`)
	}
	b.WriteString(`</body></html>`)
	return b.String()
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
	el := func(name, v string) {
		if v != "" {
			b.WriteString(`<` + name + `>` + xesc(v) + `</` + name + `>`)
		}
	}
	el("deviceType", annBasicDev)
	el("friendlyName", d.Name)
	el("manufacturer", annMaker(d))
	el("manufacturerURL", d.MakerURL)
	if d.Own {
		el("modelDescription", "Announced by Action Tunnel at "+d.IP)
	} else {
		el("modelDescription", "Found by Action Tunnel's master browser at "+d.IP)
	}
	el("modelName", annModel(d))
	el("modelNumber", annNumber(d))
	el("modelURL", d.ModelURL)
	el("serialNumber", annSerial(d))
	el("UDN", "uuid:"+d.UUID)
	// PnP-X extension: pnpx is the category File Explorer › Network groups the device
	// under, df the dotted one for Devices and Printers
	if d.Category != "" {
		fmt.Fprintf(&b, `<pnpx:X_deviceCategory xmlns:pnpx="http://schemas.microsoft.com/windows/pnpx/2005/11">%s</pnpx:X_deviceCategory>`, xesc(d.Category))
		fmt.Fprintf(&b, `<df:X_deviceCategory xmlns:df="http://schemas.microsoft.com/windows/2008/09/devicefoundation">%s</df:X_deviceCategory>`, xesc(kindCategory(d.Kind)))
	}
	// relative to the description's own address
	el("presentationURL", annInfoPath(d))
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
	case strings.HasPrefix(r.URL.Path, "/info/") && r.Method == http.MethodGet:
		d := annDev1(strings.TrimPrefix(r.URL.Path, "/info/"))
		if d == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		io.WriteString(w, annInfoPage(d))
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
		io.WriteString(w, wsdGetResponse(d, m.MessageID, annInfoURL(d)))
	default:
		http.NotFound(w, r)
	}
}
