package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var hostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-:]{0,252}$`)

func runCmd(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	hideWindow(c)
	out, err := c.CombinedOutput()
	return decodeConsole(out), err
}

func (a *App) hPing(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Host  string
		Count int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !hostRe.MatchString(in.Host) {
		fail(w, 400, "enter a host name or IP address")
		return
	}
	if in.Count <= 0 || in.Count > 100 {
		in.Count = 4
	}
	out, err := runCmd(time.Duration(in.Count*3+5)*time.Second, "ping", append(pingArgs(in.Count), in.Host)...)
	writeJSON(w, 200, map[string]any{"ok": err == nil, "output": out})
}

func (a *App) hTrace(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Host string }
	if !readJSON(w, r, &in) {
		return
	}
	if !hostRe.MatchString(in.Host) {
		fail(w, 400, "enter a host name or IP address")
		return
	}
	name, args := traceCmd(in.Host)
	out, err := runCmd(90*time.Second, name, args...)
	if err != nil && out == "" {
		out = err.Error()
	}
	writeJSON(w, 200, map[string]any{"ok": err == nil, "output": out})
}

func (a *App) hDNS(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Name, Type, Server string }
	if !readJSON(w, r, &in) {
		return
	}
	if !hostRe.MatchString(in.Name) || (in.Server != "" && !hostRe.MatchString(in.Server)) {
		fail(w, 400, "enter a name or an IP address")
		return
	}
	res := net.DefaultResolver
	if in.Server != "" {
		srv := in.Server
		if _, _, err := net.SplitHostPort(srv); err != nil {
			srv = net.JoinHostPort(srv, "53")
		}
		res = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, n, srv)
		}}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	start := time.Now()
	var out []string
	var err error
	switch strings.ToUpper(in.Type) {
	case "", "A", "AAAA":
		if net.ParseIP(in.Name) != nil {
			out, err = res.LookupAddr(ctx, in.Name)
		} else {
			var ips []net.IPAddr
			ips, err = res.LookupIPAddr(ctx, in.Name)
			for _, ip := range ips {
				is4 := ip.IP.To4() != nil
				if in.Type == "" || (in.Type == "A") == is4 {
					out = append(out, ip.String())
				}
			}
		}
	case "PTR":
		out, err = res.LookupAddr(ctx, in.Name)
	case "MX":
		var mx []*net.MX
		mx, err = res.LookupMX(ctx, in.Name)
		for _, m := range mx {
			out = append(out, fmt.Sprintf("%d %s", m.Pref, m.Host))
		}
	case "TXT":
		out, err = res.LookupTXT(ctx, in.Name)
	case "NS":
		var ns []*net.NS
		ns, err = res.LookupNS(ctx, in.Name)
		for _, n := range ns {
			out = append(out, n.Host)
		}
	case "CNAME":
		var cn string
		cn, err = res.LookupCNAME(ctx, in.Name)
		out = []string{cn}
	case "SRV":
		var srv []*net.SRV
		_, srv, err = res.LookupSRV(ctx, "", "", in.Name)
		for _, s := range srv {
			out = append(out, fmt.Sprintf("%d %d %d %s", s.Priority, s.Weight, s.Port, s.Target))
		}
	default:
		fail(w, 400, "unsupported record type")
		return
	}
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "results": out, "ms": time.Since(start).Milliseconds(), "server": in.Server})
}

func (a *App) hPort(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Host string
		Port int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !hostRe.MatchString(in.Host) || in.Port < 1 || in.Port > 65535 {
		fail(w, 400, "enter a host and a port between 1 and 65535")
		return
	}
	start := time.Now()
	cn, err := net.DialTimeout("tcp", net.JoinHostPort(in.Host, strconv.Itoa(in.Port)), 4*time.Second)
	if err != nil {
		writeJSON(w, 200, map[string]any{"open": false, "detail": err.Error()})
		return
	}
	cn.Close()
	writeJSON(w, 200, map[string]any{"open": true, "ms": time.Since(start).Milliseconds(), "service": wellKnown[in.Port]})
}

var wellKnown = map[int]string{21: "FTP", 22: "SSH/SFTP", 23: "Telnet", 25: "SMTP", 53: "DNS", 80: "HTTP", 110: "POP3", 139: "NetBIOS", 143: "IMAP", 443: "HTTPS",
	445: "SMB", 548: "AFP", 993: "IMAPS", 1433: "SQL Server", 1883: "MQTT", 2049: "NFS", 3306: "MySQL", 3389: "Remote Desktop", 5000: "Synology DSM",
	5001: "Synology DSM (HTTPS)", 5005: "WebDAV", 5006: "WebDAV (HTTPS)", 5432: "PostgreSQL", 5900: "VNC", 8080: "HTTP alt / qBittorrent", 8443: "HTTPS alt",
	32400: "Plex", 8096: "Jellyfin", 47110: "Action Tunnel", 51820: "WireGuard"}

func (a *App) hPortScan(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Host string }
	if !readJSON(w, r, &in) {
		return
	}
	if !hostRe.MatchString(in.Host) {
		fail(w, 400, "enter a host")
		return
	}
	type res struct {
		Port    int    `json:"port"`
		Service string `json:"service"`
	}
	out := []res{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for p, s := range wellKnown {
		wg.Add(1)
		go func(p int, s string) {
			defer wg.Done()
			if cn, err := net.DialTimeout("tcp", net.JoinHostPort(in.Host, strconv.Itoa(p)), 1500*time.Millisecond); err == nil {
				cn.Close()
				mu.Lock()
				out = append(out, res{p, s})
				mu.Unlock()
			}
		}(p, s)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	writeJSON(w, 200, map[string]any{"open": out, "checked": len(wellKnown)})
}

func (a *App) hLanScan(w http.ResponseWriter, r *http.Request, c *Ctx) {
	// a quick sweep fills the neighbour table, which then gives the MAC addresses
	probeSubnets(map[int]string{80: "", 443: "", 445: "", 22: "", 135: "", 139: "", 62078: "", 8008: ""}, 300*time.Millisecond)
	// 0.9.3: names from the Cluster Master's name browser (NetBIOS, mDNS, dnsmasq) first
	nmCh := make(chan map[string]netName, 1)
	go func() { nmCh <- a.namesByIP(12 * time.Second) }()
	arp := arpTable()
	md := mdnsQuery(1500 * time.Millisecond)
	known := <-nmCh
	a.mu.Lock()
	prefs := a.settings().NetAnnounceDevs
	labels := map[string]string{}
	for _, rr := range a.recList("label") {
		var l string
		json.Unmarshal(rr.Data, &l)
		labels[rr.ID] = l
	}
	nodes := map[string]string{}
	for _, rr := range a.recList("node") {
		if n := decode[NodeRec](rr); n != nil {
			for _, x := range n.Nets {
				nodes[x.MAC] = n.Name + map[bool]string{true: " · node", false: " · node · asleep"}[a.isOnline(rr.ID)]
				if n.Kind == "agent" {
					nodes[x.MAC] = n.Name + " · agent"
				}
			}
		}
	}
	a.mu.Unlock()
	gw := defaultGateway()
	self := map[string]bool{}
	for _, n := range localNets() {
		self[n.IP] = true
		arp[n.IP] = n.MAC
	}
	type dev struct {
		IP     string `json:"ip"`
		MAC    string `json:"mac"`
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Label  string `json:"label"`
		Vendor string `json:"vendor"`
		Type   string `json:"type"`           // devkind.go: what it is (smart plug, TV…); Kind is its role here
		Chip   string `json:"chip,omitempty"` // the network chip's maker, when that is all the MAC says
		Model  string `json:"model,omitempty"`
		Web    string `json:"web,omitempty"` // its web page
		// 0.9.3: what each way of asking called it
		NetBIOS   string `json:"netbios,omitempty"`
		Workgroup string `json:"workgroup,omitempty"`
		MDNS      string `json:"mdns,omitempty"`
		DHCP      string `json:"dhcp,omitempty"`
		DNS       string `json:"dns,omitempty"`
	}
	out := []dev{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for ip, mac := range arp {
		wg.Add(1)
		go func(ip, mac string) {
			defer wg.Done()
			d := dev{IP: ip, MAC: mac, Label: labels[mac]}
			var facts devInfo
			if k, ok := known[ip]; ok && (k.MAC == "" || k.MAC == mac) {
				d.Name, d.NetBIOS, d.Workgroup, d.MDNS, d.DHCP, d.DNS = k.Name, k.NetBIOS, k.Workgroup, k.MDNS, k.DHCP, k.DNS
				if k.Info != nil {
					facts = *k.Info
				}
			}
			if f := md[ip]; f != nil && d.Name == "" {
				d.Name = f.Name
			}
			if d.Name == "" {
				ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
				if n, err := net.DefaultResolver.LookupAddr(ctx, ip); err == nil && len(n) > 0 {
					d.Name = strings.TrimSuffix(n[0], ".")
				}
				cancel()
			}
			nm := d.Label
			if nm == "" {
				nm = d.Name
			}
			info, chip := devDescribe(facts, mac, prefs[annKey(netName{IP: ip, MAC: mac})])
			d.Vendor, d.Chip, d.Model, d.Web = info.Maker, chip, info.Model, info.Web
			d.Type = devKindOf(nm, mac, info, d.NetBIOS != "")
			switch {
			case ip == gw:
				d.Kind = "Gateway"
			case nodes[mac] != "":
				d.Kind = nodes[mac]
			case self[ip]:
				d.Kind = "This device"
			}
			mu.Lock()
			out = append(out, d)
			mu.Unlock()
		}(ip, mac)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	writeJSON(w, 200, map[string]any{"devices": out})
}

var vendors = map[string]string{"00:11:32": "Synology", "90:09:d0": "Synology", "00:08:9b": "QNAP", "24:5e:be": "QNAP", "b8:27:eb": "Raspberry Pi",
	"dc:a6:32": "Raspberry Pi", "e4:5f:01": "Raspberry Pi", "d8:3a:dd": "Raspberry Pi", "2c:cf:67": "Raspberry Pi", "00:1a:11": "Google", "f4:f5:d8": "Google",
	"3c:22:fb": "Apple", "a4:83:e7": "Apple", "f0:18:98": "Apple", "00:50:56": "VMware", "08:00:27": "VirtualBox", "00:15:5d": "Hyper-V",
	"b0:be:76": "TP-Link", "50:c7:bf": "TP-Link", "00:24:01": "D-Link", "c8:3a:35": "Tenda", "00:1d:7e": "Cisco", "a0:63:91": "Netgear",
	"04:d9:f5": "ASUS", "2c:fd:a1": "ASUS", "d8:bb:c1": "Micro-Star (MSI)", "70:85:c2": "ASRock", "18:c0:4d": "Gigabyte", "a8:a1:59": "ASRock",
	"74:d4:35": "Gigabyte", "00:e0:4c": "Realtek", "3c:7c:3f": "ASUS", "b4:2e:99": "Gigabyte", "1c:69:7a": "Elitegroup", "fc:ec:da": "Ubiquiti",
	"24:a4:3c": "Ubiquiti", "74:83:c2": "Ubiquiti", "e0:63:da": "Ubiquiti", "44:d9:e7": "Ubiquiti", "a4:91:b1": "Technicolor", "e8:48:b8": "Samsung",
	"8c:79:f5": "Samsung", "40:4e:36": "HTC", "00:04:4b": "NVIDIA", "48:b0:2d": "NVIDIA", "ac:1f:6b": "Supermicro", "00:25:90": "Supermicro"}

func macVendor(mac string) string {
	if len(mac) < 8 {
		return ""
	}
	return vendors[strings.ToLower(mac[:8])]
}

// speedTest is one run between two devices, shown live: latency first, then the
// download from the other device and the upload to it, each with the rate so far.
type speedTest struct {
	mu        sync.Mutex
	Phase     string    `json:"phase"` // latency, download, upload, done, error
	Latency   float64   `json:"latencyMs"`
	Bytes     int64     `json:"bytes"`
	Total     int64     `json:"total"`
	Mbps      float64   `json:"mbps"` // current phase, so far
	Down      float64   `json:"down"`
	Up        float64   `json:"up"`
	Error     string    `json:"error,omitempty"`
	Target    string    `json:"target"`
	Route     []hopStep `json:"route,omitempty"` // 0.7.4: the way the bytes take
	Started   time.Time `json:"-"`
	phaseFrom time.Time
}

var speedTests sync.Map // id -> *speedTest

type countWriter struct {
	t *speedTest
}

func (c countWriter) Write(p []byte) (int, error) {
	c.t.mu.Lock()
	c.t.Bytes += int64(len(p))
	if el := time.Since(c.t.phaseFrom).Seconds(); el > 0.2 {
		c.t.Mbps = float64(c.t.Bytes) * 8 / el / 1e6
	}
	c.t.mu.Unlock()
	return len(p), nil
}

type countReader struct {
	n, max int64
	t      *speedTest
}

func (c *countReader) Read(p []byte) (int, error) {
	if c.n >= c.max {
		return 0, io.EOF
	}
	if int64(len(p)) > c.max-c.n {
		p = p[:c.max-c.n]
	}
	c.n += int64(len(p))
	countWriter{c.t}.Write(p)
	return len(p), nil
}

var speedRunning atomic.Bool

func (a *App) hSpeed(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Target string
		MB     int
		Up     bool // measure the upload too
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !speedRunning.CompareAndSwap(false, true) {
		fail(w, 429, "a speed test is already running")
		return
	}
	if in.MB <= 0 || in.MB > 2000 {
		in.MB = 200
	}
	t := &speedTest{Phase: "latency", Target: in.Target, Started: time.Now(), Total: int64(in.MB) << 20}
	id := randHex(6)
	speedTests.Store(id, t)
	go func() {
		defer speedRunning.Store(false)
		defer time.AfterFunc(10*time.Minute, func() { speedTests.Delete(id) })
		set := func(f func()) { t.mu.Lock(); f(); t.mu.Unlock() }
		// latency: the best of five round trips
		best := 0.0
		for i := 0; i < 5; i++ {
			t0 := time.Now()
			resp, err := a.peerDo(in.Target, "GET", "/api/peer/speed?mb=0", nil, "", 10*time.Second)
			if err != nil {
				set(func() { t.Phase, t.Error = "error", "the other device does not answer: "+err.Error() })
				return
			}
			resp.Body.Close()
			if ms := float64(time.Since(t0).Microseconds()) / 1000; best == 0 || ms < best {
				best = ms
			}
		}
		rt := a.routeTo(in.Target)
		set(func() { t.Latency, t.Phase, t.Bytes, t.phaseFrom, t.Route = best, "download", 0, time.Now(), rt })
		resp, err := a.peerDo(in.Target, "GET", fmt.Sprintf("/api/peer/speed?mb=%d", in.MB), nil, "", 5*time.Minute)
		if err != nil {
			set(func() { t.Phase, t.Error = "error", err.Error() })
			return
		}
		_, err = io.Copy(countWriter{t}, resp.Body)
		resp.Body.Close()
		set(func() { t.Down = float64(t.Bytes) * 8 / time.Since(t.phaseFrom).Seconds() / 1e6; t.Mbps = t.Down })
		if err != nil {
			set(func() { t.Phase, t.Error = "error", "the transfer broke off: "+err.Error() })
			return
		}
		if in.Up {
			set(func() { t.Phase, t.Bytes, t.phaseFrom = "upload", 0, time.Now() })
			resp, err := a.peerDo(in.Target, "POST", "/api/peer/speed", &countReader{max: int64(in.MB) << 20, t: t}, "", 5*time.Minute)
			if err == nil {
				resp.Body.Close()
			}
			if err != nil || resp.StatusCode != 200 {
				msg := "the other device runs an older version and cannot measure the upload"
				if err != nil {
					msg = err.Error()
				}
				set(func() { t.Error = msg })
			} else {
				set(func() { t.Up = float64(t.Bytes) * 8 / time.Since(t.phaseFrom).Seconds() / 1e6 })
			}
		}
		set(func() { t.Phase = "done" })
	}()
	writeJSON(w, 200, map[string]any{"id": id})
}

func (a *App) hSpeedStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	v, ok := speedTests.Load(r.URL.Query().Get("id"))
	if !ok {
		fail(w, 404, "no such speed test")
		return
	}
	t := v.(*speedTest)
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]any{"phase": t.Phase, "latencyMs": t.Latency, "bytes": t.Bytes, "total": t.Total, "mbps": t.Mbps, "down": t.Down, "up": t.Up, "error": t.Error,
		"seconds": time.Since(t.Started).Seconds(), "route": t.Route, "target": t.Target, "from": a.node.NodeID}
	writeJSON(w, 200, out)
}

func (a *App) hPeerSpeed(w http.ResponseWriter, r *http.Request) {
	mb, _ := strconv.Atoi(r.URL.Query().Get("mb"))
	if mb < 0 || mb > 2000 {
		mb = 200
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(mb<<20))
	buf := make([]byte, 1<<20)
	for i := 0; i < mb; i++ {
		if _, err := w.Write(buf); err != nil {
			return
		}
	}
}

// hPeerSpeedUp takes the upload half of a speed test.
func (a *App) hPeerSpeedUp(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, io.LimitReader(r.Body, 2100<<20))
	okJSON(w)
}

func (a *App) hConnections(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"connections": connections()})
}

func (a *App) hAdapters(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"adapters": adapterDetails(), "gateway": defaultGateway()})
}

var revertMu sync.Mutex
var reverts = map[string]chan struct{}{}

func (a *App) hAdapterAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name   string
		Action string // renew, flushdns, disable, enable, keep
		Revert int
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Action == "keep" {
		revertMu.Lock()
		if ch, ok := reverts[in.Name]; ok {
			close(ch)
			delete(reverts, in.Name)
		}
		revertMu.Unlock()
		okJSON(w)
		return
	}
	err := adapterAction(in.Name, in.Action)
	a.auditLog(c, "adapter."+in.Action, in.Name, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if in.Action == "disable" {
		if in.Revert <= 0 {
			in.Revert = 60
		}
		ch := make(chan struct{})
		revertMu.Lock()
		if old, ok := reverts[in.Name]; ok {
			close(old)
		}
		reverts[in.Name] = ch
		revertMu.Unlock()
		go func() {
			t := time.NewTimer(time.Duration(in.Revert) * time.Second)
			defer t.Stop()
			select {
			case <-ch:
			case <-t.C:
				logf("safety timer: re-enabling adapter %s", in.Name)
				adapterAction(in.Name, "enable")
				revertMu.Lock()
				if reverts[in.Name] == ch {
					delete(reverts, in.Name)
				}
				revertMu.Unlock()
			}
		}()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "revertIn": in.Revert})
}

// ---------- saved scripts ----------

type ScriptParam struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Default string `json:"default"`
}

type ScriptRec struct {
	Name    string        `json:"name"`
	Shell   string        `json:"shell"` // powershell, cmd, sh
	Body    string        `json:"body"`
	RunAs   string        `json:"runAs"` // system, user
	Params  []ScriptParam `json:"params"`
	Nodes   []string      `json:"nodes"`
	Timeout int           `json:"timeout"`
	Author  string        `json:"author"`
	Desc    string        `json:"desc"`
}

func (a *App) hScripts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !c.U.can("scripts.run", "*") && !c.U.can("scripts.edit", "*") && !c.U.Master {
		ok := false
		for _, rr := range a.recList("node") {
			if c.U.can("scripts.run", rr.ID) {
				ok = true
			}
		}
		if !ok {
			writeJSON(w, 200, map[string]any{"scripts": []any{}})
			return
		}
	}
	out := []map[string]any{}
	edit := c.U.can("scripts.edit", a.node.NodeID)
	for _, rr := range a.recList("script") {
		if s := decode[ScriptRec](rr); s != nil {
			if !edit {
				s.Body = ""
			}
			out = append(out, map[string]any{"id": rr.ID, "script": s})
		}
	}
	writeJSON(w, 200, map[string]any{"scripts": out})
}

func (a *App) hScriptSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		ScriptRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == "" || in.Body == "" {
		fail(w, 400, "enter a name and the script")
		return
	}
	if in.Shell == "" {
		in.Shell = "powershell"
	}
	if in.RunAs == "" {
		in.RunAs = "system"
	}
	if len(in.Nodes) == 0 {
		in.Nodes = []string{"*"}
	}
	in.Author = c.Name
	if in.ID == "" {
		in.ID = "sc-" + randHex(6)
	}
	a.mu.Lock()
	err := a.sput(c, "script", in.ID, in.ScriptRec, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "script.save", in.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hScriptDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.delSigned(w, c, "script", r.URL.Query().Get("id"))
}

var paramName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,30}$`)

func (a *App) execScript(id string, params map[string]string) (string, error) {
	a.mu.Lock()
	s := decode[ScriptRec](a.recGet("script", id))
	self := a.node.NodeID
	a.mu.Unlock()
	if s == nil {
		return "", errors.New("script not found")
	}
	if !contains(s.Nodes, "*") && !contains(s.Nodes, self) {
		return "", errors.New("this script is not allowed on this device")
	}
	env := map[string]string{}
	for _, p := range s.Params {
		v, ok := params[p.Name]
		if !ok {
			v = p.Default
		}
		if paramName.MatchString(p.Name) {
			env["AT_"+strings.ToUpper(p.Name)] = v
		}
	}
	timeout := time.Duration(s.Timeout) * time.Second
	if timeout <= 0 || timeout > 30*time.Minute {
		timeout = 2 * time.Minute
	}
	if s.RunAs == "user" && runtime.GOOS == "windows" {
		return a.helper.call(HelperCmd{Type: "script", Shell: s.Shell, Body: s.Body, Env: env}, timeout+10*time.Second)
	}
	return runScript(s.Shell, s.Body, env, timeout)
}

func (a *App) hScriptRun(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID     string
		Params map[string]string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(c.Scope) > 0 && !scopeHas(c.Scope, "script:"+in.ID) {
		fail(w, 403, "this schedule is not allowed to run that script")
		return
	}
	start := time.Now()
	out, err := a.execScript(in.ID, in.Params)
	a.auditLog(c, "script.run", in.ID, err == nil)
	res := map[string]any{"ok": err == nil, "output": out, "ms": time.Since(start).Milliseconds()}
	if err != nil {
		res["error"] = err.Error()
	}
	writeJSON(w, 200, res)
}

func (a *App) runScriptOn(node, id string, params map[string]string, grant string) (string, error) {
	if node == "" || node == a.node.NodeID {
		return a.execScript(id, params)
	}
	b, _ := json.Marshal(map[string]any{"id": id, "params": params})
	resp, err := a.peerDo(node, "POST", "/api/scripts/run", bytes.NewReader(b), grant, 35*time.Minute)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		OK     bool
		Output string
		Error  string
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if !out.OK {
		return out.Output, errors.New(out.Error)
	}
	return out.Output, nil
}

// ---------- logs and updates ----------

func (a *App) hEventLog(w http.ResponseWriter, r *http.Request, c *Ctx) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 {
		hours = 24
	}
	lvl := r.URL.Query().Get("level")
	if lvl == "" {
		lvl = "warning"
	}
	ev, err := eventLog(hours, lvl, r.URL.Query().Get("q"), 300)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"events": ev})
}

var updCache struct {
	sync.Mutex
	v   map[string]any
	at  time.Time
	run bool
}

func (a *App) hUpdates(w http.ResponseWriter, r *http.Request, c *Ctx) {
	updCache.Lock()
	v, at := updCache.v, updCache.at
	if (v == nil || time.Since(at) > 6*time.Hour || r.URL.Query().Get("refresh") == "1") && !updCache.run {
		updCache.run = true
		go func() {
			res := updateStatus()
			updCache.Lock()
			updCache.v, updCache.at, updCache.run = res, time.Now(), false
			updCache.Unlock()
		}()
	}
	updCache.Unlock()
	if v == nil {
		writeJSON(w, 200, map[string]any{"checking": true})
		return
	}
	out := map[string]any{"checkedAt": at.Unix()}
	for k, x := range v {
		out[k] = x
	}
	writeJSON(w, 200, out)
}

func (a *App) hAppLog(w http.ResponseWriter, r *http.Request, c *Ctx) {
	logMu.Lock()
	l := append([]string{}, a.logBuf...)
	logMu.Unlock()
	writeJSON(w, 200, map[string]any{"lines": l})
}

var _ = filepath.Join

// hopStep is one leg of the way between two devices (0.7.4).
type hopStep struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"` // home network, VPN, internet, through the Cluster Master
	Addr string `json:"addr,omitempty"`
}

// routeTo describes how this device reaches another one right now: directly (on the
// home network, the VPN or the internet), or through the Cluster Master.
func (a *App) routeTo(id string) []hopStep {
	a.mu.Lock()
	self, addr, holder := a.node.Name, a.addrs[id], a.relayHolder()
	a.mu.Unlock()
	far := a.nodeNameSafe(id)
	if t, ok := hopNeed.Load(id); ok && time.Since(t.(time.Time)) < 2*time.Minute {
		a.mu.Lock()
		haddr := a.addrs[holder]
		a.mu.Unlock()
		hn := a.nodeNameSafe(holder)
		return []hopStep{{From: self, To: hn + " (Cluster Master)", Kind: addrKind(haddr), Addr: haddr},
			{From: hn, To: far, Kind: "passed on by the Cluster Master (end-to-end encrypted)"}}
	}
	return []hopStep{{From: self, To: far, Kind: "direct, " + addrKind(addr), Addr: addr}}
}

func addrKind(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		h = addr
	}
	ip := net.ParseIP(h)
	switch {
	case ip == nil && h != "":
		return "internet (" + h + ")"
	case ip == nil:
		return "unknown"
	case ip.IsLoopback():
		return "this machine"
	case strings.HasPrefix(h, "100.88."):
		return "Action Tunnel VPN"
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return "home network"
	}
	return "internet"
}
