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
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
)

// vtsStop: set once a write to the router's rule list read back wrong. From then on this
// process never writes the list again (a restart, after a person checked the router, clears it).
var vtsStop atomic.Bool

// vtsDecode turns the list as the router's appGet sends it back into plain text. ASUS writes
// "<" and ">" as "&#60" and "&#62" WITHOUT a closing ";" (its own pages undo it with
// .replace(/&#62/g, ">")), so a general HTML decoder reads "&#62443" as one character and
// eats the port numbers behind every ">": that is how 0.9.1 wrecked the other rules.
// Only these two are decoded; anything else left as "&#" makes the list unreadable.
func vtsDecode(s string) string {
	return strings.NewReplacer("&#60;", "<", "&#62;", ">", "&#60", "<", "&#62", ">").Replace(s)
}

const fdRuleName = "ActionTunnel"

type vtsRule []string // name, outside port, address, inside port, protocol[, source]

func parseVtsRules(s string) []vtsRule {
	var out []vtsRule
	for _, e := range strings.Split(vtsDecode(s), "<") {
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
// may: whether a rule of the front door that leads to another device may be pointed here
// (with the hand-off, only when that device's front door no longer answers at home).
func fdVtsPlan(list string, ext int, ip string, port, fields int, may func(to string) bool) (string, bool, error) {
	rules := parseVtsRules(list)
	if len(rules) > 0 {
		fields = len(rules[0])
	}
	sp, se := strconv.Itoa(port), strconv.Itoa(ext)
	for i, r := range rules {
		if !r.covers(ext) || !r.tcp() {
			continue
		}
		in := r.inside()
		if r.get(2) == ip && in == sp {
			return list, false, nil
		}
		if r.get(0) != fdRuleName && (r.get(1) != se || in != sp) {
			return "", false, fmt.Errorf("the router's port forwarding sends outside port %d to %s:%s for something else", ext, r.get(2), in)
		}
		if may != nil && !may(net.JoinHostPort(r.get(2), in)) {
			return "", false, fmt.Errorf("the router's port forward for outside port %d leads to %s, whose front door still answers; it hands the port over by itself", ext, r.get(2))
		}
		r = append(vtsRule{}, r...)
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

// fdVtsRemove: the list without Action Tunnel's own rule for ext leading to ip:port
// (changed false when there is none). A rule made by hand stays.
func fdVtsRemove(list string, ext int, ip string, port int) (string, bool) {
	rules := parseVtsRules(list)
	out := rules[:0:0]
	changed := false
	for _, r := range rules {
		if r.get(0) == fdRuleName && r.covers(ext) && r.tcp() && r.get(2) == ip && r.inside() == strconv.Itoa(port) {
			changed = true
			continue
		}
		out = append(out, r)
	}
	if !changed {
		return list, false
	}
	return formatVtsRules(out), true
}

func (r vtsRule) tcp() bool { p := strings.ToUpper(r.get(4)); return p == "TCP" || p == "BOTH" || p == "" }

func (r vtsRule) inside() string {
	if in := r.get(3); in != "" {
		return in
	}
	return r.get(1)
}

// fdVtsOthers: the rules that are not Action Tunnel's, as text, to check that a change
// left them exactly as they were.
func fdVtsOthers(list string) string {
	var keep []vtsRule
	for _, r := range parseVtsRules(list) {
		if r.get(0) != fdRuleName {
			keep = append(keep, r)
		}
	}
	return formatVtsRules(keep)
}

// fdVtsReadable: the list reads back to itself exactly and every rule looks like a real
// rule (ports, an IPv4 address, a protocol), so writing it changes nothing else. Anything
// odd (another field order, an encoding not known here) means the list is left alone.
func fdVtsReadable(list string) bool {
	plain := vtsDecode(list)
	if strings.Contains(plain, "&#") {
		return false
	}
	rules := parseVtsRules(list)
	if formatVtsRules(rules) != strings.TrimSpace(plain) {
		return false
	}
	for _, r := range rules {
		if (len(r) != 5 && len(r) != 6) || len(r) != len(rules[0]) || !vtsPorts(r.get(1), false) ||
			net.ParseIP(r.get(2)).To4() == nil || !vtsPorts(r.get(3), true) {
			return false
		}
		switch strings.ToUpper(r.get(4)) {
		case "TCP", "UDP", "BOTH", "OTHER":
		default:
			return false
		}
	}
	return true
}

// vtsPorts: a port, a range "a:b" or a list "a,b" (empty allowed for the inside port).
func vtsPorts(s string, empty bool) bool {
	if s == "" {
		return empty
	}
	for _, part := range strings.Split(s, ",") {
		for _, p := range strings.Split(part, ":") {
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err != nil || n < 1 || n > 65535 {
				return false
			}
		}
	}
	return true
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

// asusVts: the router's Virtual Server settings, through the ASUS router addon's sign-in.
type asusVts struct {
	r      *asusConn
	ip     string // this device on the home network
	list   string
	enable string
	fields int
}

func (a *App) asusVtsRead(connID string) (*asusVts, error) {
	r, err := a.asusRouter(connID)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(r.base)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("the ASUS router addon has no usable router address")
	}
	ip := nicFor("internet") // 0.9.3: the adapter picked for the internet
	if ip == "" {
		if g, err := findIGD(); err == nil && g.local != "" {
			ip = g.local
		} else {
			ip = localIPToward(u.Hostname())
		}
	}
	if ip == "" {
		return nil, errors.New("could not tell this device's address on the home network")
	}
	v := &asusVts{r: r, ip: ip, fields: 5}
	if err := v.reload(); err != nil {
		return nil, err
	}
	return v, nil
}

func (v *asusVts) reload() error {
	nv, err := v.r.appGet("nvram_get(vts_rulelist)", "nvram_get(vts_enable_x)", "nvram_get(buildno)")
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
	v.list, v.enable = str("vts_rulelist"), str("vts_enable_x")
	if b, _ := strconv.Atoi(strings.SplitN(str("buildno"), ".", 2)[0]); b >= 388 {
		v.fields = 6
	}
	return nil
}

// write saves a new rule list the way the router's page does, then reads it back: the
// other rules must be exactly as they were.
func (v *asusVts) write(list string, enable bool) error {
	if vtsStop.Load() {
		return errors.New("an earlier change to the router's port forwarding read back wrong, so Action Tunnel no longer changes it; check WAN › Virtual Server on the router, then restart Action Tunnel")
	}
	if !fdVtsReadable(list) {
		return errors.New("the new port forwarding list did not check out; the router was left alone")
	}
	before := fdVtsOthers(v.list)
	form := url.Values{"action_mode": {"apply"}, "rc_service": {"restart_firewall"}, "vts_rulelist": {list}}
	if enable {
		form.Set("vts_enable_x", "1")
	}
	if _, err := v.r.req("POST", "/applyapp.cgi", form); err != nil {
		return fmt.Errorf("the router did not take the port forward: %v", err)
	}
	if err := v.reload(); err != nil {
		return err
	}
	if !fdVtsReadable(v.list) || fdVtsOthers(v.list) != before {
		vtsStop.Store(true)
		return errors.New("the router's other port forwards read back changed; check WAN › Virtual Server on the router")
	}
	return nil
}

// asusForward makes the router forward outside port ext to this device's port. It changes
// only Action Tunnel's own rule (or one made by hand that already leads to a front door
// port), and never switches Virtual Server on over other rules that are off with it.
func (a *App) asusForward(connID string, ext, port int) error {
	v, err := a.asusVtsRead(connID)
	if err != nil {
		return err
	}
	if !fdVtsReadable(v.list) {
		return errors.New("the router's port forwarding list is in a form Action Tunnel does not know; it was left alone")
	}
	a.mu.Lock()
	_, sec := a.frontDoorRolesLocked(a.frontDoorCfgLocked())
	a.mu.Unlock()
	var may func(string) bool
	if sec != "" {
		may = func(to string) bool { // with the hand-off: only from a device whose front door is gone
			if h, _, err := net.SplitHostPort(to); err == nil && ownAddr(h) {
				return true // 0.9.9: this device's other adapter (Dual NIC functions moved)
			}
			return a.frontDoorStealable(to)
		}
	}
	list, changed, err := fdVtsPlan(v.list, ext, v.ip, port, v.fields, may)
	if err != nil {
		return err
	}
	on := v.enable == "1"
	if !on && fdVtsOthers(v.list) != "" {
		return errors.New("Virtual Server is turned off on the router and holds other rules: turning it on would switch those back on too. Turn it on (WAN › Virtual Server) or remove them first")
	}
	if !changed && on {
		return nil
	}
	err = v.write(list, !on)
	a.routerRulesChanged() // also when it read back wrong: the router may have applied it
	if err != nil {
		return err
	}
	if _, again, _ := fdVtsPlan(v.list, ext, v.ip, port, v.fields, nil); again {
		vtsStop.Store(true)
		return errors.New("the router answered but did not keep the port forward")
	}
	logf("front door: the router now forwards outside port %d to %s:%d (Virtual Server rule)", ext, v.ip, port)
	return nil
}

// asusUnforward removes Action Tunnel's rule for ext when it leads to this device (the
// front door turned off, or the port handed to another device). Nothing else changes.
func (a *App) asusUnforward(connID string, ext, port int) error {
	v, err := a.asusVtsRead(connID)
	if err != nil {
		return err
	}
	list, changed := fdVtsRemove(v.list, ext, v.ip, port)
	if !changed {
		return nil
	}
	if !fdVtsReadable(v.list) {
		return errors.New("the router's port forwarding list is in a form Action Tunnel does not know; it was left alone")
	}
	err = v.write(list, false)
	a.routerRulesChanged()
	if err != nil {
		return err
	}
	logf("front door: removed the router's port forward of outside port %d to this device", ext)
	return nil
}
