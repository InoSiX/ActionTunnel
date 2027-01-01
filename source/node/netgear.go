package main

// ---------- Netgear router addon (experimental) ----------
//
// Nighthawk and Orbi routers through the SOAP interface Netgear's own Genie app used
// (/soap/server_sa/): the model and firmware, the internet address, CPU and memory, traffic,
// the devices on the network, guest Wi-Fi, blocking a device, firmware check and reboot.
// Written from the behaviour described by community projects; not tried on a real router.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	ngPrefix  = "urn:NETGEAR-ROUTER:service:"
	ngSession = "A7D88AE69687E58D9A00" // any fixed id is accepted; this is the one the apps send
	ngInfo    = "DeviceInfo:1"
	ngConfig  = "DeviceConfig:1"
	ngWLAN    = "WLANConfiguration:1"
	ngWAN     = "WANIPConnection:1"
	ngLink    = "WANEthernetLinkConfig:1"
	ngLAN     = "LANConfigSecurity:1"
	ngParent  = "ParentalControl:1"
)

// ngGuest: the guest network of each band, whose method names differ between models.
var ngGuest = map[string]struct{ get, set []string }{
	"2": {[]string{"GetGuestAccessEnabled", "GetGuestAccessEnabled2"}, []string{"SetGuestAccessEnabled", "SetGuestAccessEnabled2"}},
	"5": {[]string{"Get5GGuestAccessEnabled", "Get5G1GuestAccessEnabled", "Get5GGuestAccessEnabled2"}, []string{"Set5GGuestAccessEnabled", "Set5G1GuestAccessEnabled2", "Set5GGuestAccessEnabled2"}},
}

type netgearConn struct {
	base, user, pass string
	cl               *http.Client
	mu               sync.Mutex
	endpoint         string // the base that answered: Netgear models use different ports
	cookie           string
	signedIn         bool
	loginKind        string
	back             routerBackoff
	trace            routerTrace
	lastErr          string
	online           map[string]bool
}

func newNetgear(s map[string]string) *netgearConn {
	user := s["user"]
	if user == "" {
		user = "admin"
	}
	return &netgearConn{base: normalizeURL(s["url"]), user: user, pass: s["pass"],
		cl: &http.Client{Timeout: 10 * time.Second, Transport: connTransport(s),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (r *netgearConn) Reset() {
	r.mu.Lock()
	r.signedIn, r.cookie = false, ""
	r.back.clear()
	r.mu.Unlock()
}

func (r *netgearConn) secrets() []string {
	h := ""
	if u, err := url.Parse(r.base); err == nil {
		h = u.Hostname()
	}
	return []string{r.pass, r.user, h}
}

// candidates: the address as typed and, when it names no port, the ports Netgear uses.
func (r *netgearConn) candidates() []string {
	u, err := url.Parse(r.base)
	if err != nil || u.Port() != "" {
		return []string{r.base}
	}
	h := u.Hostname()
	out := []string{u.Scheme + "://" + u.Host}
	add := func(s string) {
		for _, o := range out {
			if o == s {
				return
			}
		}
		out = append(out, s)
	}
	add("http://" + net.JoinHostPort(h, "5000"))
	if u.Scheme == "https" {
		add("https://" + net.JoinHostPort(h, "5555"))
	}
	return out
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// post sends one SOAP call to base. The answer is parsed; code is its ResponseCode.
func (r *netgearConn) post(base, service, method string, params [][2]string) (n *xmlNode, code string, status int, hdr http.Header, body []byte, err error) {
	var p strings.Builder
	for _, kv := range params {
		fmt.Fprintf(&p, "<%s>%s</%s>", kv[0], xmlEsc(kv[1]), kv[0])
	}
	msg := `<?xml version="1.0" encoding="utf-8" standalone="no"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/"><SOAP-ENV:Header><SessionID>` + ngSession +
		`</SessionID></SOAP-ENV:Header><SOAP-ENV:Body><M1:` + method + ` xmlns:M1="` + ngPrefix + service + `">` + p.String() + `</M1:` + method + `></SOAP-ENV:Body></SOAP-ENV:Envelope>`
	req, err := http.NewRequest("POST", base+"/soap/server_sa/", strings.NewReader(msg))
	if err != nil {
		return nil, "", 0, nil, nil, explainNetErr(err, "the router")
	}
	req.Header.Set("SOAPAction", ngPrefix+service+"#"+method)
	req.Header.Set("Content-Type", "multipart/form-data")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "ActionTunnel")
	if r.cookie != "" {
		req.Header.Set("Cookie", r.cookie)
	}
	resp, err := r.cl.Do(req)
	if err != nil {
		return nil, "", 0, nil, nil, explainNetErr(err, "the router")
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", resp.StatusCode, resp.Header, body, explainNetErr(err, "the router")
	}
	n, perr := parseXMLTree(string(body))
	if perr == nil {
		code = strings.TrimLeft(n.get("ResponseCode"), "0")
		if code == "" && n.find("ResponseCode") != nil {
			code = "0"
		}
	}
	return n, code, resp.StatusCode, resp.Header, body, nil
}

// ngOK: 0 and 1 mean done; 2 and 3 are answers still in progress.
func ngOK(status int, code string) bool {
	return status == 200 && (code == "0" || code == "1" || code == "2" || code == "3")
}

// send is post with the call noted for the diagnostics.
func (r *netgearConn) send(base, service, method string, params [][2]string) (*xmlNode, string, int, http.Header, error) {
	start := time.Now()
	n, code, status, hdr, body, err := r.post(base, service, method, params)
	note := err
	if err == nil && !ngOK(status, code) {
		note = fmt.Errorf("answer %d, response code %q", status, code)
	}
	if method == "SOAPLogin" || method == "Authenticate" {
		body = nil
	}
	r.trace.add(strings.TrimSuffix(service, ":1")+"."+method, status, start, body, note, r.secrets()...)
	return n, code, status, hdr, err
}

// login signs in (the newer SOAPLogin, else the older Authenticate). Call with r.mu held.
func (r *netgearConn) login() error {
	if r.signedIn {
		return nil
	}
	if r.pass == "" {
		return errors.New("enter the router's password in the addon's settings")
	}
	if err := r.back.wait(); err != nil {
		return err
	}
	var netErr error
	refused, answered := false, false
	for _, base := range r.candidates() {
		r.cookie = ""
		_, code, status, hdr, err := r.send(base, ngConfig, "SOAPLogin", [][2]string{{"Username", r.user}, {"Password", r.pass}})
		if err != nil {
			netErr = err
			continue
		}
		if ngOK(status, code) {
			var ck []string
			for _, c := range (&http.Response{Header: hdr}).Cookies() {
				ck = append(ck, c.Name+"="+c.Value)
			}
			r.cookie, r.endpoint, r.signedIn, r.loginKind = strings.Join(ck, "; "), base, true, "SOAPLogin"
			return nil
		}
		if code == "" && status != 401 {
			continue // something else answers on this port
		}
		answered = true
		refused = refused || code == "401" || status == 401
		// older models: sign-in is tied to this device's address, no cookie
		_, code, status, _, err = r.send(base, ngParent, "Authenticate", [][2]string{{"NewUsername", r.user}, {"NewPassword", r.pass}})
		if err == nil && ngOK(status, code) {
			if _, code, status, _, err = r.send(base, ngInfo, "GetInfo", nil); err == nil && ngOK(status, code) {
				r.endpoint, r.signedIn, r.loginKind = base, true, "Authenticate"
				return nil
			}
		}
		break
	}
	switch {
	case refused:
		return r.back.failed(errors.New("the router refused the password (Netgear's app sign-in takes the admin password)"))
	case answered:
		return r.back.failed(errors.New("the router did not accept the sign-in; use Diagnostics to report it"))
	case netErr != nil:
		return netErr
	}
	return errors.New("this address does not answer like a Netgear router (no app interface found)")
}

// call makes one SOAP call, signing in first and once more when the session ran out.
func (r *netgearConn) call(service, method string, params ...[2]string) (*xmlNode, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.callLocked(service, method, params)
}

func (r *netgearConn) callLocked(service, method string, params [][2]string) (*xmlNode, error) {
	for try := 0; ; try++ {
		if err := r.login(); err != nil {
			return nil, err
		}
		n, code, status, _, err := r.send(r.endpoint, service, method, params)
		if err != nil {
			return nil, err
		}
		if (status == 401 || code == "401") && try == 0 {
			r.signedIn = false
			continue
		}
		if !ngOK(status, code) {
			return nil, fmt.Errorf("the router did not do %s (code %s): this model may not have it", method, orDash(code))
		}
		return n, nil
	}
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

// change runs calls that alter settings between ConfigurationStarted and ConfigurationFinished.
func (r *netgearConn) change(service, method string, params ...[2]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.callLocked(ngConfig, "ConfigurationStarted", [][2]string{{"NewSessionID", ngSession}}); err != nil {
		return err
	}
	_, err := r.callLocked(service, method, params)
	if method == "Reboot" && err == nil {
		r.signedIn = false
		return nil
	}
	if _, ferr := r.callLocked(ngConfig, "ConfigurationFinished", [][2]string{{"NewStatus", "ChangesApplied"}}); err == nil {
		err = ferr
	}
	return err
}

func (r *netgearConn) clients() ([]routerClient, error) {
	conn := func(t string) (string, bool) {
		switch strings.ToLower(t) {
		case "wired":
			return "Wired", false
		case "":
			return "–", false
		case "wireless":
			return "Wi-Fi", true
		}
		return "Wi-Fi " + t, true
	}
	add := func(out []routerClient, name, ip, mac, kind, allow string) []routerClient {
		k := macKey(mac)
		if k == "" {
			return out
		}
		if name == "<unknown>" || name == "--" {
			name = ""
		}
		c := routerClient{Name: name, IP: ip, MAC: k, Blocked: strings.EqualFold(allow, "Block")}
		c.Conn, c.WiFi = conn(kind)
		return append(out, c)
	}
	var out []routerClient
	if n, err := r.call(ngInfo, "GetAttachDevice2"); err == nil {
		if list := n.find("NewAttachDevice"); list != nil {
			for _, d := range list.Kids {
				out = add(out, d.get("Name"), d.get("IP"), d.get("MAC"), d.get("ConnectionType"), d.get("AllowOrBlock"))
			}
			if len(list.Kids) > 0 {
				return out, nil
			}
		}
	}
	n, err := r.call(ngInfo, "GetAttachDevice")
	if err != nil {
		return nil, err
	}
	// "count@1;ip;name;mac;type;rate;signal;allow@2;…"
	for _, e := range strings.Split(n.get("NewAttachDevice"), "@") {
		f := strings.Split(e, ";")
		if len(f) < 4 {
			continue
		}
		for len(f) < 8 {
			f = append(f, "")
		}
		out = add(out, f[2], f[1], f[3], f[4], f[7])
	}
	return out, nil
}

// guest reads one band's guest network; ok is false when the model has no such method.
func (r *netgearConn) guest(band string) (on, ok bool, idx int) {
	for i, m := range ngGuest[band].get {
		if n, err := r.call(ngWLAN, m); err == nil {
			if x := n.find("NewGuestAccessEnabled"); x != nil {
				return x.Text == "1", true, i
			}
		}
	}
	return false, false, 0
}

func (r *netgearConn) setGuest(band string, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	var err error
	for _, m := range ngGuest[band].set {
		if err = r.change(ngWLAN, m, [2]string{"NewGuestAccessEnabled", v}); err == nil {
			if now, ok, _ := r.guest(band); ok && now == on {
				return nil
			}
		}
	}
	if err == nil {
		err = errors.New("the router accepted the change but the guest network did not change")
	}
	return err
}

func (r *netgearConn) View() (v *ConnView, err error) {
	defer func() {
		r.mu.Lock()
		if err != nil {
			r.lastErr = scrubText(err.Error(), r.secrets()...)
		} else {
			r.lastErr = ""
		}
		r.mu.Unlock()
	}()
	info, err := r.call(ngInfo, "GetInfo")
	if err != nil {
		return nil, err
	}
	model, fw := info.get("ModelName"), info.get("Firmwareversion")
	cl, err := r.clients()
	if err != nil {
		return nil, err
	}
	tiles := []map[string]any{{"label": "Model", "value": model}}
	raw := map[string]any{"kind": "netgear", "model": model, "firmware": fw, "webui": true}
	if n, err := r.call(ngWAN, "GetInfo"); err == nil {
		wan := n.get("NewExternalIPAddress")
		if wan == "" || wan == "0.0.0.0" {
			wan = "not connected"
		}
		raw["wan"] = wan
		tiles = append(tiles, map[string]any{"label": "Internet", "value": wan})
	}
	if n, err := r.call(ngInfo, "GetSystemInfo"); err == nil {
		cpu, mem := anyNum(n.get("NewCPUUtilization")), anyNum(n.get("NewMemoryUtilization"))
		raw["cpu"], raw["mem"] = cpu, mem
		tiles = append(tiles, map[string]any{"label": "CPU", "value": pctTile(cpu)}, map[string]any{"label": "Memory", "value": pctTile(mem)})
	}
	if n, err := r.call(ngConfig, "GetTrafficMeterStatistics"); err == nil {
		// megabytes; shown as the router gives them
		if d, u := n.get("NewTodayDownload"), n.get("NewTodayUpload"); d != "" && u != "" {
			tiles = append(tiles, map[string]any{"label": "Down today", "value": d + " MB"}, map[string]any{"label": "Up today", "value": u + " MB"})
		}
	}
	online := 0
	for _, c := range cl {
		if !c.Blocked {
			online++
		}
	}
	tiles = append(tiles, map[string]any{"label": "Devices online", "value": fmt.Sprint(online)})
	actions := []map[string]any{{"id": "webui", "label": "Open router page"}, {"id": "checkFirmware", "label": "Check for firmware"}}
	for _, b := range []string{"2", "5"} {
		on, ok, _ := r.guest(b)
		if !ok {
			continue
		}
		name := map[string]string{"2": "2.4 GHz", "5": "5 GHz"}[b]
		state := "Off"
		if on {
			state = "On"
			actions = append(actions, dangerAction("guest"+b+"Off", "Turn "+name+" guest Wi-Fi off", "Turn the "+name+" guest Wi-Fi off? Everyone on it loses the connection. (Experimental addon: check the router afterwards.)"))
		} else {
			actions = append(actions, dangerAction("guest"+b+"On", "Turn "+name+" guest Wi-Fi on", "Turn the "+name+" guest Wi-Fi on? Anyone with its password, or anyone at all if it has none, can join. (Experimental addon: check the router afterwards.)"))
		}
		tiles = append(tiles, map[string]any{"label": "Guest " + name, "value": state})
	}
	actions = append(actions, dangerAction("reboot", "Reboot router",
		"Reboot the router? The whole network and the internet are down for several minutes, for everyone, including calls, downloads and this connection if you are away from home. This addon is experimental: if the router does not come back, you need to be there to unplug it."))
	items, columns := clientRows(cl)
	return &ConnView{Status: "connected", Version: strings.Trim(model+" · firmware "+fw, " ·"), Tiles: tiles, Columns: columns, Items: items, Raw: raw,
		Actions: actions,
		ItemActions: []map[string]any{
			dangerAction("block", "Block from the network", "Block this device? It loses the network and the internet until it is unblocked. Do not block the device you are using now, or one you cannot reach: a wrong pick can lock you out. Blocking also turns the router's access control on, which applies any devices blocked earlier."),
			{"id": "unblock", "label": "Unblock"}}}, nil
}

func (r *netgearConn) Action(action string, items []string, args map[string]string) error {
	if err := checkConfirm(action, args); err != nil {
		return err
	}
	switch action {
	case "reboot":
		return r.change(ngConfig, "Reboot")
	case "block":
		mac, err := blockTarget(items)
		if err != nil {
			return err
		}
		n, err := r.call(ngConfig, "GetBlockDeviceEnableStatus")
		if err != nil {
			return err
		}
		if n.get("NewBlockDeviceEnable") == "0" {
			if err := r.change(ngConfig, "SetBlockDeviceEnable", [2]string{"NewBlockDeviceEnable", "1"}); err != nil {
				return err
			}
		}
		return r.change(ngConfig, "SetBlockDeviceByMAC", [2]string{"NewAllowOrBlock", "Block"}, [2]string{"NewMACAddress", mac})
	case "unblock":
		if len(items) != 1 || macKey(items[0]) == "" {
			return errors.New("pick one device")
		}
		return r.change(ngConfig, "SetBlockDeviceByMAC", [2]string{"NewAllowOrBlock", "Allow"}, [2]string{"NewMACAddress", macKey(items[0])})
	case "guest2On", "guest2Off", "guest5On", "guest5Off":
		return r.setGuest(action[5:6], strings.HasSuffix(action, "On"))
	case "checkFirmware":
		n, err := r.call(ngConfig, "CheckNewFirmware")
		if err != nil {
			return err
		}
		if v := n.get("NewVersion"); v != "" && v != n.get("CurrentVersion") {
			return fmt.Errorf("firmware %s is available (this router has %s). Action Tunnel does not install it: use the router's own page", v, n.get("CurrentVersion"))
		}
		return nil
	case "webui":
		return errors.New("open the router page from the addon's window")
	}
	return fmt.Errorf("unknown action %q", action)
}

func (r *netgearConn) Poll() ([]connEvent, error) {
	cl, err := r.clients()
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now, ev := joined(r.online, cl)
	r.online = now
	return ev, nil
}

// ngScan: the read-only calls of the diagnostic scan. Nothing here changes the router or
// asks for Wi-Fi passwords.
var ngScan = [][2]string{
	{ngInfo, "GetInfo"}, {ngInfo, "GetSupportFeatureListXML"}, {ngInfo, "GetAttachDevice"}, {ngInfo, "GetAttachDevice2"}, {ngInfo, "GetSystemInfo"},
	{ngConfig, "GetTrafficMeterEnabled"}, {ngConfig, "GetTrafficMeterStatistics"}, {ngConfig, "GetBlockDeviceEnableStatus"}, {ngConfig, "GetInfo"},
	{ngWAN, "GetInfo"}, {ngLink, "GetEthernetLinkStatus"}, {ngLAN, "GetInfo"}, {ngWLAN, "GetInfo"},
	{ngWLAN, "GetGuestAccessEnabled"}, {ngWLAN, "Get5GGuestAccessEnabled"}, {ngWLAN, "Get5G1GuestAccessEnabled"},
}

// Detail: the diagnostics report (item "diag", tab "scan" to also scan the router).
func (r *netgearConn) Detail(item, tab string) (any, error) {
	if item != "diag" {
		return nil, errors.New("nothing to show")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rep := newRouterReport("netgear", r.base, &r.trace)
	rep.LastError = r.lastErr
	if tab == "scan" {
		deadline := time.Now().Add(40 * time.Second)
		// what a Netgear router tells anyone on the network, without signing in
		if u, err := url.Parse(r.base); err == nil {
			rep.Scan = append(rep.Scan, routerPage(r.cl, u.Scheme+"://"+u.Host+"/currentsetting.htm", "currentsetting.htm", true, r.secrets()))
		}
		if err := r.login(); err != nil {
			rep.ScanNote = "not signed in, so the router was not scanned: " + scrubText(err.Error(), r.secrets()...)
		} else {
			for _, s := range ngScan {
				if time.Now().After(deadline) {
					rep.ScanNote = "the scan ran out of time; the rest was skipped"
					break
				}
				start := time.Now()
				_, code, status, _, body, err := r.post(r.endpoint, s[0], s[1], nil)
				if err == nil && !ngOK(status, code) {
					err = fmt.Errorf("response code %q", code)
				}
				var t routerTrace
				rep.Scan = append(rep.Scan, t.add(strings.TrimSuffix(s[0], ":1")+"."+s[1], status, start, body, err, r.secrets()...))
			}
		}
	}
	rep.Router["signedIn"], rep.Router["signIn"] = r.signedIn, r.loginKind
	if u, err := url.Parse(r.endpoint); err == nil && r.endpoint != "" {
		rep.Router["answeredOn"] = u.Scheme + " port " + u.Port()
	}
	return rep, nil
}

// routerPage fetches a page of the router's that needs no sign-in, for the scan. keyValue
// pages (Netgear's currentsetting.htm) are read as name=value lines.
func routerPage(cl *http.Client, link, name string, keyValue bool, secrets []string) routerCall {
	start := time.Now()
	var t routerTrace
	resp, err := cl.Get(link)
	if err != nil {
		return t.add("GET "+name, 0, start, nil, err, secrets...)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	c := t.add("GET "+name, resp.StatusCode, start, b, err, secrets...)
	if keyValue && resp.StatusCode == 200 {
		m := map[string]any{}
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
				m[k] = v
			}
		}
		if len(m) > 0 {
			c.Answer = scrubValue("", m)
		}
	}
	return c
}
