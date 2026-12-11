package main

// ---------- Front door: the router's own port forward when UPnP is refused (0.8.9) ----------
//
// ASUS routers refuse UPnP for outside ports their firmware ever reserved for itself (443
// after AiCloud or web access from the internet, even once those are off): ConflictInMapping
// with no mapping to be seen. A forward set on the router's Virtual Server page works at once,
// so the Cluster Master sets that rule itself, through the ASUS router addon's sign-in, the
// way the router's web page saves it. The rule is Action Tunnel's ("ActionTunnel"), or one
// set by hand that already leads to a front door port: when the master role moves, the new
// master points it at itself. A rule for that outside port leading elsewhere is left alone.

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/url"
	"strconv"
	"strings"
)

const fdRuleName = "ActionTunnel"

type vtsRule []string // name, outside port, address, inside port, protocol[, source]

func parseVtsRules(s string) []vtsRule {
	var out []vtsRule
	for _, e := range strings.Split(html.UnescapeString(s), "<") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, vtsRule(strings.Split(e, ">")))
		}
	}
	return out
}

func formatVtsRules(rs []vtsRule) string {
	var b strings.Builder
	for _, r := range rs {
		b.WriteString("<" + strings.Join(r, ">"))
	}
	return b.String()
}

func (r vtsRule) get(i int) string {
	if i < len(r) {
		return r[i]
	}
	return ""
}

// covers: the rule's outside port (a number, a range "a:b" or a list "a,b") includes ext.
func (r vtsRule) covers(ext int) bool {
	for _, part := range strings.Split(r.get(1), ",") {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(part), ":")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		if ext >= a && ext <= b {
			return true
		}
	}
	return false
}

// fdVtsPlan works out the router's new rule list: changed false when it already leads here.
// fields: how many fields a rule has on this firmware (6 on 388 and later, 5 before).
func fdVtsPlan(list string, ext int, ip string, port, fields int) (string, bool, error) {
	rules := parseVtsRules(list)
	if len(rules) > 0 {
		fields = len(rules[0])
	}
	sp, se := strconv.Itoa(port), strconv.Itoa(ext)
	tcp := func(r vtsRule) bool { p := strings.ToUpper(r.get(4)); return p == "TCP" || p == "BOTH" || p == "" }
	for i, r := range rules {
		if !r.covers(ext) || !tcp(r) {
			continue
		}
		in := r.get(3)
		if in == "" {
			in = r.get(1)
		}
		if r.get(2) == ip && in == sp {
			return list, false, nil
		}
		if r.get(0) != fdRuleName && (r.get(1) != se || in != sp) {
			return "", false, fmt.Errorf("the router's port forwarding sends outside port %d to %s:%s for something else", ext, r.get(2), in)
		}
		for len(r) < 5 {
			r = append(r, "")
		}
		r[1], r[2], r[3], r[4] = se, ip, sp, "TCP"
		rules[i] = r
		return formatVtsRules(rules), true, nil
	}
	r := vtsRule{fdRuleName, se, ip, sp, "TCP"}
	if fields >= 6 {
		r = append(r, "")
		for len(r) < fields {
			r = append(r, "")
		}
	}
	return formatVtsRules(append(rules, r)), true, nil
}

// localIPToward: this device's address on the way to host (the router).
func localIPToward(host string) string {
	c, err := net.Dial("udp", net.JoinHostPort(host, "80"))
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// asusForward makes the router forward outside port ext to this device's port.
func (a *App) asusForward(connID string, ext, port int) error {
	r, err := a.asusRouter(connID)
	if err != nil {
		return err
	}
	u, err := url.Parse(r.base)
	if err != nil || u.Hostname() == "" {
		return errors.New("the ASUS router addon has no usable router address")
	}
	ip := ""
	if g, err := findIGD(); err == nil && g.local != "" {
		ip = g.local
	} else {
		ip = localIPToward(u.Hostname())
	}
	if ip == "" {
		return errors.New("could not tell this device's address on the home network")
	}
	nv, err := r.appGet("nvram_get(vts_rulelist)", "nvram_get(vts_enable_x)", "nvram_get(buildno)")
	if err != nil {
		return err
	}
	str := func(k string) string {
		var s string
		if raw, ok := nv[k]; ok {
			if json.Unmarshal(raw, &s) != nil {
				s = strings.Trim(string(raw), `"`)
			}
		}
		return s
	}
	fields := 5
	if b, _ := strconv.Atoi(strings.SplitN(str("buildno"), ".", 2)[0]); b >= 388 {
		fields = 6
	}
	list, changed, err := fdVtsPlan(str("vts_rulelist"), ext, ip, port, fields)
	if err != nil {
		return err
	}
	if !changed && str("vts_enable_x") == "1" {
		return nil
	}
	form := url.Values{"action_mode": {"apply"}, "rc_service": {"restart_firewall"}, "vts_enable_x": {"1"}, "vts_rulelist": {list}}
	if _, err := r.req("POST", "/applyapp.cgi", form); err != nil {
		return fmt.Errorf("the router did not take the port forward: %v", err)
	}
	// read back: some firmware answers success and keeps the old list
	nv, err = r.appGet("nvram_get(vts_rulelist)")
	if err != nil {
		return err
	}
	if _, again, _ := fdVtsPlan(str("vts_rulelist"), ext, ip, port, fields); again {
		return errors.New("the router answered but did not keep the port forward")
	}
	logf("front door: the router now forwards outside port %d to %s:%d (Virtual Server rule)", ext, ip, port)
	return nil
}
