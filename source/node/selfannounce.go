package main

// Every Action Tunnel device announces itself (netannounce.go's Windows Network view
// and mdnsresp.go's DNS-SD), with its own name, type, MAC, IP and web page, so nothing
// about it is guessed by another device over NetBIOS. The Cluster Master only stands in
// for the devices that say nothing themselves.
//
// A Windows PC whose own discovery service is running is left to it, so it does not show twice. Linux and DSM announce even beside wsdd.
// One that serves file shares is announced as a computer, any other as a UPnP device with its web page.
// A self-announcing device answers the SSDP search annSelfST, which is how the Cluster
// Master knows to leave it alone; a device on an older version does not.

import (
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	annSelfST     = "urn:actiontunnel:device:self:1"
	annSelfHeader = "X-AT-IPS" // every home address of the answering device
)

// selfInfo: what this device says about itself.
type selfInfo struct {
	ID        string // node id: the announced id, stable across addresses
	Name      string // the device's name in Action Tunnel
	Host      string // the system's computer name, what \\NAME opens
	Workgroup string
	Kind      string
	MAC, IP   string
	Web       string
	SMB       bool // serves file shares
}

// selfNativeWSD: Windows' own discovery (Function Discovery Resource Publication) is
// running, so Windows announces this PC itself. A probe cannot tell: the service does
// not answer one sent from its own PC to the network.
func selfNativeWSD() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	c := exec.Command("sc", "query", "FDResPub")
	hideWindow(c)
	out, err := c.Output()
	return err == nil && strings.Contains(string(out), "RUNNING")
}

func annDevIDs() map[string]bool {
	announcer.Lock()
	defer announcer.Unlock()
	own := map[string]bool{}
	for id := range announcer.devs {
		own[id] = true
	}
	return own
}

func annOwnIPs() map[string]bool {
	self := map[string]bool{}
	for _, n := range localNets() {
		self[n.IP] = true
	}
	return self
}

var smbWorkgroupFile = "/etc/samba/smb.conf"

func smbWorkgroup(conf string) string {
	for _, l := range strings.Split(conf, "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "workgroup") {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	return "WORKGROUP"
}

// selfDescribe fills in the system's side of info; false: no home network.
func selfDescribe(info selfInfo, webPort int) (selfInfo, bool) {
	nets := annNets()
	if len(nets) == 0 {
		return info, false
	}
	info.IP, info.MAC = nets[0].IP, nets[0].MAC
	info.Web = "https://" + net.JoinHostPort(info.IP, strconv.Itoa(webPort))
	info.Host, _ = os.Hostname()
	info.Host, _, _ = strings.Cut(info.Host, ".")
	if info.Host == "" {
		info.Host = info.Name
	}
	if info.Name == "" {
		info.Name = info.Host
	}
	conf, _ := os.ReadFile(smbWorkgroupFile)
	info.Workgroup = smbWorkgroup(string(conf))
	info.Kind = KindComputer
	if runtime.GOOS == "linux" && isDSM() {
		info.Kind = KindNAS
	}
	if c, err := net.DialTimeout("tcp4", net.JoinHostPort(info.IP, "445"), time.Second); err == nil {
		c.Close()
		info.SMB = true
	}
	return info, true
}

// selfPref: the choice made for this device on Local Network Discovery, which is keyed
// by whichever of its MACs (or addresses) the Cluster Master saw.
func selfPref(prefs map[string]AnnPref, nets []ifInfo) AnnPref {
	var keys []string
	for _, n := range nets {
		keys = append(keys, strings.ToLower(n.MAC), n.IP)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if p, ok := prefs[k]; ok && k != "" {
			return p
		}
	}
	return AnnPref{}
}

// selfDev: this device's own announcement. noWSD: the WS-Discovery port is not to be had.
func selfDev(info selfInfo, p AnnPref, noWSD bool) *annDev {
	facts, chip := devDescribe(devInfo{Web: info.Web}, info.MAC, p)
	d := &annDev{Own: true, UUID: annUUID("self", info.ID), IP: info.IP, MAC: info.MAC,
		Name: info.Name, URL: facts.Web, Kind: info.Kind, Category: explorerCategory(info.Kind),
		Vendor: facts.Maker, Chip: chip, MakerURL: facts.MakerURL, Model: facts.Model,
		Number: facts.ModelNumber, ModelURL: facts.ModelURL}
	if n := strings.TrimSpace(p.Name); n != "" {
		d.Name = n
	}
	if info.SMB && !noWSD {
		d.WSD = true
		d.Computer = strings.ToUpper(info.Host) + "/Workgroup:" + strings.ToUpper(info.Workgroup)
	}
	return d
}

// selfRow: this device's line on the Cluster Master's config page.
func selfRow(info selfInfo, p AnnPref, native bool) annRow {
	d := selfDev(info, p, false)
	r := annRow{Key: strings.ToLower(info.MAC), IP: info.IP, MAC: info.MAC, Name: info.Name,
		Announced: d.Name, DefName: info.Name, Web: d.URL, Computer: info.SMB, Default: true,
		App: !native, Self: native, On: !native, Kind: info.Kind, Vendor: d.Vendor, Chip: d.Chip,
		MakerURL: d.MakerURL, Model: d.Model, Number: d.Number, ModelURL: d.ModelURL}
	if r.Key == "" {
		r.Key = info.IP
	}
	if p.Off != nil && !native {
		r.On, r.Chosen = !*p.Off, true
	}
	return r
}

// annMarkApps: rows of devices that announce themselves (apps: their addresses). The
// Cluster Master never stands in for them; their tick and name stay editable, as the
// device itself follows them.
func annMarkApps(rows []annRow, apps map[string]bool, prefs map[string]AnnPref) {
	for i := range rows {
		r := &rows[i]
		if !apps[r.IP] {
			continue
		}
		p := prefs[r.Key]
		r.App, r.Self, r.Default, r.On = true, false, true, true
		if p.Off != nil {
			r.On, r.Chosen = !*p.Off, true
		}
		r.DefName = r.Name
		r.Announced = r.Name
		if n := strings.TrimSpace(p.Name); n != "" {
			r.Announced = n
		}
	}
}

// annSelfAnnouncers: the addresses of the Action Tunnel devices announcing themselves.
func annSelfAnnouncers(timeout time.Duration) map[string]bool {
	out := map[string]bool{}
	for k, h := range ssdpSearch(annSelfST, timeout) {
		if h.Get("St") != annSelfST {
			continue
		}
		ip, _, _ := strings.Cut(k, "|")
		out[ip] = true
		for _, x := range strings.Split(h.Get(annSelfHeader), ",") {
			if net.ParseIP(x) != nil {
				out[x] = true
			}
		}
	}
	return out
}
