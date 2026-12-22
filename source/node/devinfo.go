package main

// devinfo.go: what a device on the home network says about itself: who made it, which
// model it is, and where its web page is. The Cluster Master asks, reading only:
//
//   - UPnP: the description a device serves when it announces itself.
//   - mDNS: the service records it publishes (Cast, HomeKit, AirPlay, printers,
//     ESPHome, Shelly...), whose TXT entries often name the maker and model.
//   - its web pages, on the usual ports: the page title, and the small status address
//     a few makes answer without sign-in (Shelly, WLED, Roku).
//
// Nothing is sent outside the home network. The maker's website comes from the table
// below (makerSites) unless the device names its own. A network chip's maker (the MAC
// prefix of an ESP or a Wi-Fi module) is not taken to be the product's maker.

import (
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/dns/dnsmessage"
)

// devInfo: what was learned about one address. Empty fields are unknown.
type devInfo struct {
	Maker       string `json:"maker,omitempty"`
	MakerURL    string `json:"makerUrl,omitempty"`
	Model       string `json:"model,omitempty"`
	ModelNumber string `json:"modelNumber,omitempty"`
	ModelURL    string `json:"modelUrl,omitempty"`
	Web         string `json:"web,omitempty"`   // the device's own web page
	Title       string `json:"title,omitempty"` // that page's title
}

// merge fills the fields d does not have yet, so sources are applied best first.
func (d *devInfo) merge(o devInfo) {
	set := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	set(&d.Maker, o.Maker)
	set(&d.MakerURL, o.MakerURL)
	set(&d.Model, o.Model)
	set(&d.ModelNumber, o.ModelNumber)
	set(&d.ModelURL, o.ModelURL)
	set(&d.Web, o.Web)
	set(&d.Title, o.Title)
}

// devText: a name from the network, made safe to show: one line, no control
// characters, at most 80 runes.
func devText(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimSpace(string(r[:80]))
	}
	return s
}

// devLink: an http or https address a device gave, "" for anything else.
func devLink(s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || len(s) > 300 || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// ---------- makers ----------

// chipMakers: they make network chips and modules that go into other firms' products,
// so their MAC prefix does not say who made the device. Matched against the start of
// the lower-case maker name.
var chipMakers = []string{"espressif", "tuya", "azurewave", "murata", "realtek", "mediatek", "ralink",
	"texas instruments", "quectel", "universal global scientific", "liteon", "lite-on", "hon hai",
	"ampak", "broadcom", "qualcomm", "silicon lab", "hi-flying", "gaoshengda", "cybertan", "wistron",
	"nordic", "microchip", "cloud network", "china dragon", "fn-link", "chongqing fugui"}

func isChipMaker(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, c := range chipMakers {
		if strings.HasPrefix(v, c) {
			return true
		}
	}
	return false
}

// makerSites: official websites, matched against the start of the lower-case maker
// name, ending at a word.
var makerSites = map[string]string{
	"amazon": "https://www.amazon.com/devices", "amcrest": "https://amcrest.com", "apple": "https://www.apple.com",
	"arlo": "https://www.arlo.com", "arris": "https://www.commscope.com", "asrock": "https://www.asrock.com",
	"asus": "https://www.asus.com", "asustek": "https://www.asus.com", "aqara": "https://www.aqara.com",
	"axis": "https://www.axis.com", "belkin": "https://www.belkin.com", "bose": "https://www.bose.com",
	"brother": "https://global.brother", "canon": "https://global.canon", "chamberlain": "https://www.chamberlain.com",
	"cisco": "https://www.cisco.com", "d-link": "https://www.dlink.com", "dahua": "https://www.dahuasecurity.com",
	"dell": "https://www.dell.com", "denon": "https://www.denon.com", "dreame": "https://www.dreametech.com",
	"ecobee": "https://www.ecobee.com", "ecovacs": "https://www.ecovacs.com", "eero": "https://eero.com",
	"elgato": "https://www.elgato.com", "emporia": "https://www.emporiaenergy.com", "epson": "https://epson.com",
	"seiko epson": "https://epson.com", "eufy": "https://www.eufy.com", "gigabyte": "https://www.gigabyte.com",
	"giga-byte": "https://www.gigabyte.com", "google": "https://store.google.com", "govee": "https://www.govee.com",
	"hewlett packard": "https://www.hp.com", "hp": "https://www.hp.com", "hikvision": "https://www.hikvision.com",
	"hangzhou hikvision": "https://www.hikvision.com", "hisense": "https://global.hisense.com",
	"htc": "https://www.htc.com", "irobot": "https://www.irobot.com", "lenovo": "https://www.lenovo.com",
	"leviton": "https://www.leviton.com", "lg": "https://www.lg.com", "lifx": "https://www.lifx.com",
	"linksys": "https://www.linksys.com", "logitech": "https://www.logitech.com", "lutron": "https://www.lutron.com",
	"marantz": "https://www.marantz.com", "meross": "https://www.meross.com", "microsoft": "https://www.microsoft.com",
	"micro-star": "https://www.msi.com", "mikrotik": "https://mikrotik.com", "routerboard": "https://mikrotik.com",
	"miele": "https://www.miele.com", "motorola": "https://www.motorola.com", "nanoleaf": "https://nanoleaf.me",
	"nest labs": "https://store.google.com", "netgear": "https://www.netgear.com", "nintendo": "https://www.nintendo.com",
	"nvidia": "https://www.nvidia.com", "onkyo": "https://onkyo.com", "oneplus": "https://www.oneplus.com",
	"panasonic": "https://www.panasonic.com", "philips": "https://www.philips.com", "signify": "https://www.philips-hue.com",
	"prusa": "https://www.prusa3d.com", "qnap": "https://www.qnap.com", "rachio": "https://rachio.com",
	"rain bird": "https://www.rainbird.com", "raspberry pi": "https://www.raspberrypi.com",
	"reolink": "https://reolink.com", "resideo": "https://www.resideo.com", "ring": "https://ring.com",
	"roborock": "https://global.roborock.com", "roku": "https://www.roku.com", "samsung": "https://www.samsung.com",
	"sengled": "https://us.sengled.com", "shelly": "https://www.shelly.com", "allterco": "https://www.shelly.com",
	"simplisafe": "https://simplisafe.com", "sonos": "https://www.sonos.com", "sony": "https://www.sony.com",
	"supermicro": "https://www.supermicro.com", "switchbot": "https://www.switch-bot.com",
	"synology": "https://www.synology.com", "tcl": "https://www.tcl.com", "tesla": "https://www.tesla.com",
	"tp-link": "https://www.tp-link.com", "kasa": "https://www.kasasmart.com", "tenda": "https://www.tendacn.com",
	"ubiquiti": "https://www.ui.com", "vivint": "https://www.vivint.com", "vizio": "https://www.vizio.com",
	"wallbox": "https://wallbox.com", "western digital": "https://www.westerndigital.com",
	"whirlpool": "https://www.whirlpool.com", "wiz": "https://www.wizconnected.com", "wled": "https://kno.wled.ge",
	"wyze": "https://www.wyze.com", "xerox": "https://www.xerox.com", "xiaomi": "https://www.mi.com",
	"beijing xiaomi": "https://www.mi.com", "yamaha": "https://www.yamaha.com",
}

// makerSite: the website for a maker's name, "" when not listed.
func makerSite(maker string) string {
	m := strings.ToLower(strings.TrimSpace(maker))
	best, site := 0, ""
	for k, u := range makerSites {
		if len(k) > best && strings.HasPrefix(m, k) && (len(m) == len(k) || !isModelByte(m[len(k)])) {
			best, site = len(k), u
		}
	}
	return site
}

func isModelByte(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

// devMakerFor: the product's maker and website, from what the device said and its MAC.
// chip is the network chip's maker when that is all the MAC says.
func devMakerFor(in devInfo, mac string) (maker, site, chip string) {
	v := devVendor(mac)
	maker = in.Maker
	if maker == "" && v != "" {
		if isChipMaker(v) {
			chip = v
		} else {
			maker = v
		}
	}
	site = in.MakerURL
	if site == "" {
		site = makerSite(maker)
	}
	return maker, site, chip
}

// ---------- UPnP descriptions ----------

func parseUPnPDesc(b []byte, base *url.URL) devInfo {
	var x struct {
		Device struct {
			Manufacturer    string `xml:"manufacturer"`
			ManufacturerURL string `xml:"manufacturerURL"`
			ModelName       string `xml:"modelName"`
			ModelNumber     string `xml:"modelNumber"`
			ModelURL        string `xml:"modelURL"`
			PresentationURL string `xml:"presentationURL"`
		} `xml:"device"`
	}
	if xml.Unmarshal(b, &x) != nil {
		return devInfo{}
	}
	d := x.Device
	out := devInfo{Maker: devText(d.Manufacturer), MakerURL: devLink(d.ManufacturerURL), Model: devText(d.ModelName),
		ModelNumber: devText(d.ModelNumber), ModelURL: devLink(d.ModelURL)}
	if p := strings.TrimSpace(d.PresentationURL); p != "" && base != nil {
		if u, err := base.Parse(p); err == nil && u.Hostname() == base.Hostname() {
			out.Web = devLink(u.String())
		}
	}
	return out
}

// ---------- mDNS service records ----------

var mdnsInfoTypes = []string{"_googlecast._tcp", "_hap._tcp", "_airplay._tcp", "_raop._tcp", "_ipp._tcp", "_ipps._tcp",
	"_printer._tcp", "_pdl-datastream._tcp", "_device-info._tcp", "_esphomelib._tcp", "_shelly._tcp", "_http._tcp",
	"_sonos._tcp", "_amzn-wplay._tcp", "_androidtvremote2._tcp", "_wled._tcp", "_octoprint._tcp", "_hue._tcp", "_workstation._tcp"}

type mdnsSvc struct {
	ip, instance, kind string // kind: _ipp._tcp
	port               int
	txt                map[string]string
}

// parseMDNSServices: the service instances in one mDNS answer from ip.
func parseMDNSServices(b []byte, ip string, out map[string]*mdnsSvc) {
	var p dnsmessage.Parser
	if _, err := p.Start(b); err != nil || p.SkipAllQuestions() != nil {
		return
	}
	get := func(name string) *mdnsSvc {
		name = strings.TrimSuffix(name, ".local.")
		for _, k := range mdnsInfoTypes {
			if inst, ok := strings.CutSuffix(name, "."+k); ok && inst != "" {
				s := out[ip+"|"+name]
				if s == nil {
					s = &mdnsSvc{ip: ip, instance: inst, kind: k}
					out[ip+"|"+name] = s
				}
				return s
			}
		}
		return nil
	}
	var all []dnsmessage.Resource
	for _, section := range []func() ([]dnsmessage.Resource, error){p.AllAnswers, p.AllAuthorities, p.AllAdditionals} {
		rs, err := section()
		if err != nil {
			break
		}
		all = append(all, rs...)
	}
	for _, r := range all {
		switch body := r.Body.(type) {
		case *dnsmessage.PTRResource:
			get(body.PTR.String())
		case *dnsmessage.SRVResource:
			if s := get(r.Header.Name.String()); s != nil {
				s.port = int(body.Port)
			}
		case *dnsmessage.TXTResource:
			if s := get(r.Header.Name.String()); s != nil {
				if s.txt == nil {
					s.txt = map[string]string{}
				}
				for _, t := range body.TXT {
					if k, v, ok := strings.Cut(t, "="); ok {
						s.txt[strings.ToLower(k)] = v
					}
				}
			}
		}
	}
}

// mdnsServices asks the home network for the service types above, then asks each
// device directly for the TXT records its first answer left out.
func mdnsServices(timeout time.Duration) map[string][]*mdnsSvc {
	found := map[string]*mdnsSvc{}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer c.Close()
	read := func(d time.Duration) {
		c.SetReadDeadline(time.Now().Add(d))
		buf := make([]byte, 9000)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			parseMDNSServices(buf[:n], from.IP.String(), found)
		}
	}
	group := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	query := func(to *net.UDPAddr, typ dnsmessage.Type, names ...string) {
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
		b.StartQuestions()
		for _, s := range names {
			if n, err := dnsmessage.NewName(s); err == nil {
				b.Question(dnsmessage.Question{Name: n, Type: typ, Class: dnsmessage.ClassINET | 0x8000})
			}
		}
		if m, err := b.Finish(); err == nil {
			c.WriteToUDP(m, to)
		}
	}
	// a few types a packet, so one busy device's answer still fits
	for i := 0; i < len(mdnsInfoTypes); i += 4 {
		var names []string
		for _, t := range mdnsInfoTypes[i:min(i+4, len(mdnsInfoTypes))] {
			names = append(names, t+".local.")
		}
		query(group, dnsmessage.TypePTR, names...)
		time.Sleep(20 * time.Millisecond)
	}
	read(timeout)
	for _, s := range found {
		if s.txt == nil {
			full := s.instance + "." + s.kind + ".local."
			to := &net.UDPAddr{IP: net.ParseIP(s.ip), Port: 5353}
			query(to, dnsmessage.TypeTXT, full)
			query(to, dnsmessage.TypeSRV, full)
		}
	}
	read(timeout / 2)
	out := map[string][]*mdnsSvc{}
	for _, s := range found {
		out[s.ip] = append(out[s.ip], s)
	}
	for _, l := range out {
		sort.Slice(l, func(i, j int) bool { return l[i].kind+l[i].instance < l[j].kind+l[j].instance })
	}
	return out
}

// mdnsFacts: maker, model and web page from a device's service records.
func mdnsFacts(ip string, svcs []*mdnsSvc) devInfo {
	var out devInfo
	for _, s := range svcs {
		t := func(k string) string { return devText(s.txt[k]) }
		var d devInfo
		switch s.kind {
		case "_googlecast._tcp":
			d.Model = t("md")
		case "_hap._tcp":
			d.Model = t("md")
		case "_airplay._tcp":
			d.Maker, d.Model = t("manufacturer"), t("model")
		case "_ipp._tcp", "_ipps._tcp", "_printer._tcp", "_pdl-datastream._tcp":
			d.Maker, d.Model = t("usb_mfg"), t("usb_mdl")
			if d.Model == "" {
				d.Model = t("ty")
			}
			d.Web = devWebOn(ip, s.txt["adminurl"])
		case "_device-info._tcp":
			d.Model = t("model")
		case "_esphomelib._tcp":
			if m, n, ok := strings.Cut(t("project_name"), "."); ok {
				d.Maker, d.Model = m, n
			} else {
				d.Model = t("board")
			}
		case "_shelly._tcp":
			d.Maker, d.Model = "Shelly", t("app")
		case "_sonos._tcp":
			d.Maker = "Sonos"
		case "_wled._tcp":
			d.Maker, d.Model = "WLED", "WLED light controller"
		case "_hue._tcp":
			d.Maker, d.ModelNumber = "Philips Hue", t("modelid")
		}
		out.merge(d)
	}
	return out
}

// devWebOn: a web address a device gave, only when it is on that device itself (by
// address or by its own .local name, which is swapped for the address).
func devWebOn(ip, raw string) string {
	u, err := url.Parse(devLink(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	if h := u.Hostname(); h != ip && !strings.HasSuffix(strings.TrimSuffix(strings.ToLower(h), "."), ".local") {
		return ""
	}
	if p := u.Port(); p != "" {
		u.Host = net.JoinHostPort(ip, p)
	} else {
		u.Host = ip
	}
	return u.String()
}

// ---------- web pages ----------

// devWebPorts: where home devices serve their pages, the usual ones first. 9100 is
// never asked: a printer would print the request.
var devWebPorts = []int{80, 443, 8080, 8123, 8000, 8443, 5000, 5001, 81, 8888, 9000, 3000}

var devHTTP = &http.Client{
	Timeout:       3 * time.Second,
	CheckRedirect: upnpNoRedirect,
	// home devices use self-signed certificates; only public pages are read
	Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true},
}

func devGet(u string) (*http.Response, []byte, bool) {
	resp, err := devHTTP.Get(u)
	if err != nil {
		return nil, nil, false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp, b, true
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func pageTitle(b []byte) string {
	m := titleRE.FindSubmatch(b)
	if m == nil {
		return ""
	}
	t := devText(html.UnescapeString(string(m[1])))
	low := strings.ToLower(t)
	for _, dull := range []string{"index", "home", "login", "log in", "sign in", "document", "untitled", "welcome"} {
		if low == dull {
			return ""
		}
	}
	for _, err := range []string{"40", "50", "30", "not found", "forbidden", "unauthorized", "moved", "redirect", "bad request", "error"} {
		if strings.HasPrefix(low, err) {
			return ""
		}
	}
	return t
}

// titleFacts: pages whose title names the product.
var titleFacts = []struct {
	re           *regexp.Regexp
	maker, model string
}{
	{regexp.MustCompile(`(?i)synology|diskstation`), "Synology", ""},
	{regexp.MustCompile(`(?i)\bqnap\b|\bqts\b`), "QNAP", ""},
	{regexp.MustCompile(`(?i)tasmota`), "", "Tasmota device"},
	{regexp.MustCompile(`(?i)\bwled\b`), "WLED", "WLED light controller"},
	{regexp.MustCompile(`(?i)home assistant`), "", "Home Assistant"},
	{regexp.MustCompile(`(?i)octoprint`), "", "OctoPrint"},
	{regexp.MustCompile(`(?i)pi-?hole`), "", "Pi-hole"},
	{regexp.MustCompile(`(?i)homebridge`), "", "Homebridge"},
}

// parseShelly reads Shelly's /shelly (both generations).
func parseShelly(b []byte) (devInfo, bool) {
	var x struct {
		MAC, Type, Model, App string
		Gen                   int
	}
	if json.Unmarshal(b, &x) != nil || x.MAC == "" || (x.Type == "" && x.Model == "") {
		return devInfo{}, false
	}
	d := devInfo{Maker: "Shelly", Model: devText(x.App), ModelNumber: devText(x.Model)}
	if d.ModelNumber == "" {
		d.ModelNumber = devText(x.Type)
	}
	return d, true
}

// parseWLED reads WLED's /json/info.
func parseWLED(b []byte) (devInfo, bool) {
	var x struct{ Brand, Product, Ver string }
	if json.Unmarshal(b, &x) != nil || x.Brand != "WLED" || x.Ver == "" {
		return devInfo{}, false
	}
	return devInfo{Maker: "WLED", Model: devText(x.Product)}, true
}

// parseRoku reads Roku's /query/device-info.
func parseRoku(b []byte) (devInfo, bool) {
	var x struct {
		XMLName xml.Name `xml:"device-info"`
		Vendor  string   `xml:"vendor-name"`
		Model   string   `xml:"model-name"`
		Number  string   `xml:"model-number"`
	}
	if xml.Unmarshal(b, &x) != nil || x.Model == "" {
		return devInfo{}, false
	}
	return devInfo{Maker: devText(x.Vendor), Model: devText(x.Model), ModelNumber: devText(x.Number)}, true
}

// webFacts: the device's web page (the first port that speaks HTTP) and what it and
// the status addresses say.
func webFacts(ip string) devInfo {
	var open []bool = make([]bool, len(devWebPorts)+1)
	var wg sync.WaitGroup
	for i, p := range append(append([]int(nil), devWebPorts...), 8060) {
		wg.Add(1)
		go func(i, p int) {
			defer wg.Done()
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(p)), 700*time.Millisecond); err == nil {
				c.Close()
				open[i] = true
			}
		}(i, p)
	}
	wg.Wait()
	var out devInfo
	if open[len(devWebPorts)] {
		if _, b, ok := devGet("http://" + net.JoinHostPort(ip, "8060") + "/query/device-info"); ok {
			if d, ok := parseRoku(b); ok {
				out.merge(d)
			}
		}
	}
	for i, p := range devWebPorts {
		if !open[i] {
			continue
		}
		schemes := []string{"http", "https"}
		if p == 443 || p == 8443 || p == 5001 {
			schemes = []string{"https"}
		}
		for _, s := range schemes {
			host := ip
			if !(s == "http" && p == 80 || s == "https" && p == 443) {
				host = net.JoinHostPort(ip, strconv.Itoa(p))
			}
			base := s + "://" + host + "/"
			resp, body, ok := devGet(base)
			// a plain request to an HTTPS port answers 400
			if !ok || s == "http" && len(schemes) > 1 && resp.StatusCode == 400 {
				continue
			}
			// follow one redirect on the same device, for the title
			if loc, err := resp.Location(); err == nil && loc.Hostname() == ip {
				if _, b, ok := devGet(loc.String()); ok {
					body = b
				}
			}
			// an API that only answers "not found" is not a web page
			if resp.StatusCode >= 400 && resp.StatusCode != 401 && pageTitle(body) == "" {
				break
			}
			out.Web, out.Title = base, pageTitle(body)
			for _, t := range titleFacts {
				if out.Title != "" && t.re.MatchString(out.Title) {
					out.merge(devInfo{Maker: t.maker, Model: t.model})
				}
			}
			if s == "http" && p == 80 {
				if _, b, ok := devGet(base + "shelly"); ok {
					if d, ok := parseShelly(b); ok {
						out.merge(d)
					}
				}
				if _, b, ok := devGet(base + "json/info"); ok {
					if d, ok := parseWLED(b); ok {
						out.merge(d)
					}
				}
			}
			return out
		}
	}
	return out
}

// ---------- the cache ----------

// devCache: each address's facts, asked again after six hours, or at once when the
// address went to another device.
var devCache = struct {
	sync.Mutex
	m map[string]devSeen
}{m: map[string]devSeen{}}

type devSeen struct {
	info devInfo
	mac  string
	at   time.Time
}

// devFactsCached: what is already known about an address, without asking.
func devFactsCached(ip, mac string) (devInfo, bool) {
	devCache.Lock()
	defer devCache.Unlock()
	c, ok := devCache.m[ip]
	if !ok || !strings.EqualFold(c.mac, mac) {
		return devInfo{}, false
	}
	return c.info, true
}

var devGather sync.Mutex // one round of asking at a time

// devFacts: what each of these devices (IP -> MAC) says about itself, by IP.
func devFacts(devs map[string]string) map[string]devInfo {
	devGather.Lock()
	defer devGather.Unlock()
	out := map[string]devInfo{}
	var todo []string
	for ip, mac := range devs {
		if d, ok := devFactsCached(ip, mac); ok {
			devCache.Lock()
			fresh := time.Since(devCache.m[ip].at) < 6*time.Hour
			devCache.Unlock()
			if fresh {
				out[ip] = d
				continue
			}
		}
		todo = append(todo, ip)
	}
	if len(todo) == 0 {
		return out
	}
	var svcs map[string][]*mdnsSvc
	upnp := map[string]devInfo{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); svcs = mdnsServices(2 * time.Second) }()
	go func() {
		defer wg.Done()
		var keys []string
		found := ssdpSearch("upnp:rootdevice", 3*time.Second)
		for k := range found {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ip, loc, _ := strings.Cut(k, "|")
			// our own announcements describe other devices
			if strings.Contains(found[k].Get("Server"), "ActionTunnel") {
				continue
			}
			u, _, ok := upnpValidLocation(ip, loc)
			if _, want := devs[ip]; !ok || !want {
				continue
			}
			if resp, b, ok := devGet(u.String()); ok && resp.StatusCode == 200 {
				d := upnp[ip]
				d.merge(parseUPnPDesc(b, u))
				upnp[ip] = d
			}
		}
	}()
	web := map[string]devInfo{}
	sem := make(chan struct{}, 8)
	for _, ip := range todo {
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			sem <- struct{}{}
			d := webFacts(ip)
			<-sem
			mu.Lock()
			web[ip] = d
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	devCache.Lock()
	defer devCache.Unlock()
	for _, ip := range todo {
		// the device's own description first, then its service records, then its page
		d := upnp[ip]
		d.merge(mdnsFacts(ip, svcs[ip]))
		d.merge(web[ip])
		// a device that answers nothing this time (asleep) keeps what it said before
		if old, ok := devCache.m[ip]; ok && d == (devInfo{}) && strings.EqualFold(old.mac, devs[ip]) {
			d = old.info
		}
		devCache.m[ip] = devSeen{d, devs[ip], time.Now()}
		out[ip] = d
	}
	return out
}

// devDescribe: what to show for a device: what it said, its maker from the MAC when it
// said none, and a person's corrections from Local Network Discovery over both.
func devDescribe(in devInfo, mac string, p AnnPref) (out devInfo, chip string) {
	out = in
	maker, model, web := devText(p.Maker), devText(p.Model), devLink(p.Web)
	if maker != "" {
		out.Maker, out.MakerURL, out.ModelURL = maker, "", ""
	}
	if model != "" {
		out.Model, out.ModelNumber, out.ModelURL = model, "", ""
	}
	if web != "" {
		out.Web = web
	}
	out.Maker, out.MakerURL, chip = devMakerFor(out, mac)
	return out, chip
}
