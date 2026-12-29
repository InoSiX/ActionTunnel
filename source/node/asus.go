package main

// ---------- ASUS router addon (0.7.0) ----------
//
// A stock ASUS router (ASUSWRT and ASUSWRT-Merlin) through its own web interface: the same
// sign-in and "appGet.cgi" calls the ASUS Router app makes. Model and firmware, uptime, CPU
// and memory, the internet address and traffic, the devices it sees (wired and Wi-Fi), and
// Reboot / Restart Wi-Fi. The router's whole web interface opens in a window through the
// device that hosts the addon (Open router page).
//
// ASUS routers allow one administrator session at a time: signing in here can end a
// session open in a browser, and the other way round. The addon signs in again by itself.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const asusUA = "asusrouter-Android-DUTUtil-1.0.0.245"

var asusUptimeRe = regexp.MustCompile(`\((\d+) secs`)

type asusConn struct {
	base, user, pass string
	cl               *http.Client
	mu               sync.Mutex
	token            string
	lastRx, lastTx   uint64
	lastAt           time.Time
	cpuPrev          map[string][2]float64
	online           map[string]bool
	bk               asusBackupState // 0.9.2: settings and port forwarding backups
	use              asusUsageCache
}

func newAsus(s map[string]string) *asusConn {
	jar, _ := cookiejar.New(nil)
	return &asusConn{base: normalizeURL(s["url"]), user: s["user"], pass: s["pass"],
		cl: &http.Client{Jar: jar, Timeout: 12 * time.Second, Transport: connTransport(s),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Reset forgets the sign-in, so the next call signs in again (the Refresh button, 0.7.1).
func (r *asusConn) Reset() {
	r.mu.Lock()
	r.token, r.cpuPrev = "", nil
	r.mu.Unlock()
}

func (r *asusConn) login() error {
	if r.user == "" || r.pass == "" {
		return errors.New("enter the router's user name and password in the addon's settings")
	}
	t, err := asusLogin(r.cl, r.base, r.user, r.pass, asusUA)
	if err != nil {
		return err
	}
	r.token = t
	return nil
}

// asusLogin signs in to an ASUS router's web interface and returns its session token
// (asus_token). ua is the User-Agent: the app's for the addon, the browser's own when the
// router page is opened signed in (0.7.8), so the router sees an ordinary web sign-in.
func asusLogin(cl *http.Client, base, user, pass, ua string) (string, error) {
	form := url.Values{"login_authorization": {base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))}}
	req, err := http.NewRequest("POST", base+"/login.cgi", strings.NewReader(form.Encode()))
	if err != nil {
		return "", explainNetErr(err, "the router")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", base+"/Main_Login.asp")
	resp, err := cl.Do(req)
	if err != nil {
		return "", explainNetErr(err, "the router")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var j struct {
		Token  string `json:"asus_token"`
		Status string `json:"error_status"`
	}
	json.Unmarshal(b, &j)
	if j.Token == "" {
		for _, c := range resp.Cookies() {
			if c.Name == "asus_token" {
				j.Token = c.Value
			}
		}
	}
	if j.Token == "" {
		switch j.Status {
		case "3":
			return "", errors.New("the router refused the user name or password")
		case "7", "10":
			return "", errors.New("the router locked sign-in after too many tries; wait a few minutes")
		}
		if resp.StatusCode == 404 {
			return "", errors.New("this address does not look like an ASUS router's web interface")
		}
		return "", fmt.Errorf("the router did not accept the sign-in (answer %d)", resp.StatusCode)
	}
	return j.Token, nil
}

func (r *asusConn) req(method, p string, form url.Values) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for try := 0; try < 2; try++ {
		if r.token == "" {
			if err := r.login(); err != nil {
				return nil, err
			}
		}
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequest(method, r.base+p, body)
		if err != nil {
			return nil, explainNetErr(err, "the router")
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("User-Agent", asusUA)
		req.Header.Set("Referer", r.base+"/index.asp")
		req.AddCookie(&http.Cookie{Name: "asus_token", Value: r.token})
		resp, err := r.cl.Do(req)
		if err != nil {
			return nil, explainNetErr(err, "the router")
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		// signed out (another session took over, or the token expired): sign in again once
		if resp.StatusCode == 401 || resp.StatusCode == 403 || (resp.StatusCode >= 300 && resp.StatusCode < 400) ||
			strings.Contains(string(b), "error_status") || strings.Contains(string(b), "Main_Login.asp") {
			r.token = ""
			continue
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("the router answered %d", resp.StatusCode)
		}
		return b, nil
	}
	return nil, errors.New("the router keeps signing this addon out (is someone signed in to its web page? ASUS routers allow one session at a time)")
}

// appGet runs the router's "hooks" and returns their answers by name. Some firmware
// sends answers that are not valid JSON (unquoted hex numbers, trailing commas, a hook whose
// answer breaks the whole object): the answer is repaired where it can be, and otherwise each
// hook is asked on its own so one unreadable answer only loses that item (0.7.1).
func (r *asusConn) appGet(hooks ...string) (map[string]json.RawMessage, error) {
	b, err := r.req("GET", "/appGet.cgi?hook="+url.QueryEscape(strings.Join(hooks, ";")), nil)
	if err != nil {
		return nil, err
	}
	out, perr := asusParse(b)
	if perr == nil || len(hooks) == 1 {
		if perr != nil {
			return nil, perr
		}
		return out, nil
	}
	out = map[string]json.RawMessage{}
	var bad []string
	for _, h := range hooks {
		b, err := r.req("GET", "/appGet.cgi?hook="+url.QueryEscape(h), nil)
		if err != nil {
			return nil, err
		}
		one, err := asusParse(b)
		if err != nil {
			bad = append(bad, h)
			log.Printf("asus: %s: %v", h, err)
			continue
		}
		for k, v := range one {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the router's answer could not be read (%s): %v", strings.Join(bad, ", "), perr)
	}
	return out, nil
}

var (
	asusHex      = regexp.MustCompile(`:\s*(0x[0-9a-fA-F]+)\s*([,}])`)
	asusTrailing = regexp.MustCompile(`,\s*([}\]])`)
	// GT-AX6000 firmware writes `{"memory_usage":"mem_total":"1048576",...}`: the object's
	// opening brace is missing after the hook's name (one hook per answer when it happens)
	asusNoBrace = regexp.MustCompile(`^\{\s*("\w+"\s*:\s*)("\w+"\s*:)`)
)

// asusParse reads an appGet answer, repairing the usual firmware mistakes.
func asusParse(b []byte) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	err := json.Unmarshal(b, &out)
	if err == nil {
		return out, nil
	}
	fixed := asusHex.ReplaceAll(b, []byte(`:"$1"$2`))
	fixed = asusTrailing.ReplaceAll(fixed, []byte("$1"))
	t := strings.TrimSpace(string(fixed))
	if !strings.HasPrefix(t, "{") { // a bare `"key":value` list without braces
		t = "{" + strings.TrimSuffix(t, ",") + "}"
	}
	if asusNoBrace.MatchString(t) && strings.HasSuffix(t, "}") {
		t = asusNoBrace.ReplaceAllString(t, "{$1{$2") + "}"
	}
	out = map[string]json.RawMessage{}
	if json.Unmarshal([]byte(t), &out) == nil {
		return out, nil
	}
	msg := err.Error()
	if se, ok := err.(*json.SyntaxError); ok {
		lo, hi := int(se.Offset)-40, int(se.Offset)+20
		lo, hi = max(lo, 0), min(hi, len(b))
		msg += " near «" + strings.ReplaceAll(string(b[lo:hi]), "\n", " ") + "»"
	}
	return nil, errors.New("the router's answer could not be read: " + msg)
}

func rawStr(m map[string]json.RawMessage, k string) string {
	var s string
	if json.Unmarshal(m[k], &s) == nil {
		return s
	}
	return strings.Trim(string(m[k]), `"`)
}

func anyNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		x = strings.TrimSpace(x)
		if strings.HasPrefix(x, "0x") {
			n, _ := strconv.ParseUint(x[2:], 16, 64)
			return float64(n)
		}
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func (r *asusConn) View() (*ConnView, error) {
	// someone is looking: a good moment for the copies kept of the router's settings
	defer func() {
		go r.backupTick()
		go r.routesTick()
	}()
	m, err := r.appGet("nvram_get(productid)", "nvram_get(firmver)", "nvram_get(buildno)", "nvram_get(extendno)", "nvram_get(lan_ipaddr)",
		"nvram_get(wan0_ipaddr)", "nvram_get(wan0_state_t)", "uptime()", "memory_usage()", "cpu_usage()", "netdev(appobj)", "get_clientlist()")
	if err != nil {
		return nil, err
	}
	model, fw := rawStr(m, "productid"), strings.Trim(rawStr(m, "firmver")+"."+rawStr(m, "buildno")+"_"+rawStr(m, "extendno"), "._")
	// uptime: "Thu, 01 Jan 1970 …(12345 secs since boot)"
	up := 0.0
	if x := asusUptimeRe.FindStringSubmatch(string(m["uptime"])); x != nil {
		up, _ = strconv.ParseFloat(x[1], 64)
	}
	var mem map[string]any
	json.Unmarshal(m["memory_usage"], &mem)
	memPct := 0.0
	if t := anyNum(mem["mem_total"]); t > 0 {
		memPct = 100 * anyNum(mem["mem_used"]) / t
	}
	var cpu map[string]any
	json.Unmarshal(m["cpu_usage"], &cpu)
	var nd map[string]any
	json.Unmarshal(m["netdev"], &nd)
	rx, tx := uint64(anyNum(nd["INTERNET_rx"])), uint64(anyNum(nd["INTERNET_tx"]))
	r.mu.Lock()
	cpuPct, n := 0.0, 0.0
	if r.cpuPrev == nil {
		r.cpuPrev = map[string][2]float64{}
	}
	for i := 1; i <= 16; i++ {
		k := strconv.Itoa(i)
		tot, use := anyNum(cpu["cpu"+k+"_total"]), anyNum(cpu["cpu"+k+"_usage"])
		if tot == 0 {
			continue
		}
		if p, ok := r.cpuPrev[k]; ok && tot > p[0] {
			cpuPct += 100 * (use - p[1]) / (tot - p[0])
			n++
		}
		r.cpuPrev[k] = [2]float64{tot, use}
	}
	if n > 0 {
		cpuPct /= n
	}
	var down, upr float64
	if !r.lastAt.IsZero() && rx >= r.lastRx && tx >= r.lastTx {
		dt := time.Since(r.lastAt).Seconds()
		if dt > 0.5 {
			down, upr = float64(rx-r.lastRx)/dt, float64(tx-r.lastTx)/dt
		}
	}
	r.lastRx, r.lastTx, r.lastAt = rx, tx, time.Now()
	r.mu.Unlock()

	var cl map[string]json.RawMessage
	json.Unmarshal(m["get_clientlist"], &cl)
	type client struct {
		Name, Nick, IP, MAC, IsOnline, IsWL, RSSI, Vendor string
	}
	use := r.usage()
	items := []map[string]any{}
	onlineN := 0
	for mac, raw := range cl {
		if !strings.Contains(mac, ":") {
			continue
		}
		var c map[string]any
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		s := func(k string) string { return strings.TrimSpace(fmt.Sprint(c[k])) }
		name := s("nickName")
		if name == "" || name == "<nil>" {
			name = s("name")
		}
		if name == "" || name == "<nil>" {
			name = mac
		}
		on := s("isOnline") == "1"
		if on {
			onlineN++
		}
		conn := map[string]string{"0": "Wired", "1": "Wi-Fi 2.4 GHz", "2": "Wi-Fi 5 GHz", "3": "Wi-Fi 5 GHz-2", "4": "Wi-Fi 6 GHz"}[s("isWL")]
		if conn == "" {
			conn = "–"
		}
		ip := s("ip")
		if ip == "<nil>" {
			ip = ""
		}
		state := "Offline"
		if on {
			state = "Online"
		}
		raw := map[string]any{"online": on, "rssi": s("rssi")}
		cells := map[string]any{"name": name, "ip": ip, "mac": mac, "conn": conn, "state": state}
		if u, ok := use[strings.ToUpper(mac)]; ok {
			raw["down"], raw["up"] = u.Down, u.Up
			cells["usage"] = "↓ " + humanBytes(int64(u.Down)) + "  ↑ " + humanBytes(int64(u.Up))
		}
		items = append(items, map[string]any{"id": mac, "actions": []string{}, "raw": raw, "cells": cells})
	}
	sort.Slice(items, func(i, j int) bool {
		oi, oj := items[i]["raw"].(map[string]any)["online"].(bool), items[j]["raw"].(map[string]any)["online"].(bool)
		if oi != oj {
			return oi
		}
		return fmt.Sprint(items[i]["cells"].(map[string]any)["name"]) < fmt.Sprint(items[j]["cells"].(map[string]any)["name"])
	})
	wan := rawStr(m, "wan0_ipaddr")
	if wan == "" || wan == "0.0.0.0" {
		wan = "not connected"
	}
	tiles := []map[string]any{{"label": "Model", "value": model}, {"label": "Internet", "value": wan},
		{"label": "Download", "value": humanBytes(int64(down)) + "/s"}, {"label": "Upload", "value": humanBytes(int64(upr)) + "/s"},
		{"label": "CPU", "value": fmt.Sprintf("%.0f%%", cpuPct)}, {"label": "Memory", "value": fmt.Sprintf("%.0f%%", memPct)},
		{"label": "Devices online", "value": strconv.Itoa(onlineN)}, {"label": "Up for", "value": humanDur(up)}}
	columns := []map[string]any{{"key": "name", "label": "Device"}, {"key": "ip", "label": "IP address"}, {"key": "mac", "label": "MAC"}, {"key": "conn", "label": "Connection"}, {"key": "state", "label": "State"}}
	if len(use) > 0 {
		columns = append(columns, map[string]any{"key": "usage", "label": "Used in 24 h"})
	}
	return &ConnView{Status: "connected", Version: strings.TrimSpace(model + " · firmware " + fw), Tiles: tiles,
		Raw:     map[string]any{"kind": "asus", "model": model, "firmware": fw, "wan": wan, "lan": rawStr(m, "lan_ipaddr"), "rx": down, "tx": upr, "cpu": cpuPct, "mem": memPct, "uptime": up, "webui": true},
		Columns: columns,
		Items:   items,
		Actions: []map[string]any{{"id": "webui", "label": "Open router page"}, {"id": "backups", "label": "Backups"},
			{"id": "restartWifi", "label": "Restart Wi-Fi", "confirm": "Restart the router's Wi-Fi? Wireless devices drop off for a minute."},
			{"id": "reboot", "label": "Reboot router", "confirm": "Reboot the router? The network and the internet are down for about two minutes.", "danger": true}},
	}, nil
}

func (r *asusConn) Action(action string, items []string, args map[string]string) error {
	if done, err := r.backupAction(action, items, args); done {
		return err
	}
	switch action {
	case "reboot":
		_, err := r.req("POST", "/apply.cgi", url.Values{"action_mode": {"reboot"}, "current_page": {"Main_Login.asp"}, "next_page": {"Main_Login.asp"}})
		return err
	case "restartWifi":
		_, err := r.req("POST", "/apply.cgi", url.Values{"action_mode": {"apply"}, "rc_service": {"restart_wireless"}})
		return err
	case "webui":
		return errors.New("open the router page from the addon's window")
	}
	return fmt.Errorf("unknown action %q", action)
}

// Poll: devices that join or leave are events, for the addon's rules ("a device joins").
func (r *asusConn) Poll() ([]connEvent, error) {
	m, err := r.appGet("get_clientlist()")
	if err != nil {
		return nil, err
	}
	go r.backupTick()
	go r.routesTick() // 0.9.10: the router's static routes (routes.go)
	var cl map[string]json.RawMessage
	json.Unmarshal(m["get_clientlist"], &cl)
	now := map[string]bool{}
	names := map[string]string{}
	for mac, raw := range cl {
		var c map[string]any
		if !strings.Contains(mac, ":") || json.Unmarshal(raw, &c) != nil {
			continue
		}
		now[mac] = fmt.Sprint(c["isOnline"]) == "1"
		n := strings.TrimSpace(fmt.Sprint(c["nickName"]))
		if n == "" || n == "<nil>" {
			n = strings.TrimSpace(fmt.Sprint(c["name"]))
		}
		if n == "" || n == "<nil>" {
			n = mac
		}
		names[mac] = n
		noteRouterClient(mac, fmt.Sprint(c["ip"]), n)
		noteRouterVendor(mac, fmt.Sprint(c["vendor"]))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ev := []connEvent{}
	if r.online != nil {
		for mac, on := range now {
			if on && !r.online[mac] {
				ev = append(ev, connEvent{Type: "joined", Name: names[mac], Detail: mac})
			}
		}
	}
	r.online = now
	return ev, nil
}
