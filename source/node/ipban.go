package main

// 0.9.2: an internet address that gets the web sign-in wrong three times is blocked for
// twelve hours on every device of the cluster, and the administrators get an alert.
//
// Only addresses outside the home network are blocked: home network, VPN (100.64/10) and
// the device itself keep the older five-minute lockout, so a mistyped password at home can
// never shut out the master. Paired phones and PCs are not counted and not blocked: they
// sign in with their pairing, not through the web page. An administrator lifts a block in
// Settings › Connection.
//
// A block is a record (kind "ipban", id = the address) that any device of the cluster may
// write unsigned, like "webscheme": devices are trusted peers, and a forged record can only
// block an address for twelve hours. Devices before 0.9.2 refuse the kind and keep their
// own five-minute lockout.

import (
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	webBanTries = 3
	webBanFor   = 12 * time.Hour
)

type ipBanRec struct {
	Until int64  `json:"until"`
	At    int64  `json:"at"`
	Tries int    `json:"tries"`
	User  string `json:"user,omitempty"` // the last user name tried
	Node  string `json:"node,omitempty"` // the device that saw the attempts
	Why   string `json:"why,omitempty"`  // 0.9.9: "flood" when the flood guard blocked it (floodguard.go)
}

type webFail struct {
	n     int
	first time.Time
}

// bannable: an internet address (not home network, VPN or this device).
func bannable(ip string) bool {
	return net.ParseIP(ip) != nil && !privateIP(ip)
}

// ipBannedLocked returns when the block on ip ends, or the zero time. Caller holds a.mu.
func (a *App) ipBannedLocked(ip string) time.Time {
	if !bannable(ip) {
		return time.Time{}
	}
	b := decode[ipBanRec](a.recGet("ipban", ip))
	if b == nil {
		return time.Time{}
	}
	if u := time.Unix(b.Until, 0); time.Now().Before(u) {
		return u
	}
	return time.Time{}
}

func banMsg(until time.Time) string {
	h := int(time.Until(until).Hours()) + 1
	return fmt.Sprintf("this address is blocked for %d more hour(s) after %d failed sign-ins; an administrator can lift the block", h, webBanTries)
}

// webBlockLocked answers 403 and returns true when ip is blocked. Caller holds a.mu.
func (a *App) webBlockLocked(w http.ResponseWriter, ip string) bool {
	if u := a.ipBannedLocked(ip); !u.IsZero() {
		fail(w, 403, banMsg(u))
		return true
	}
	return false
}

// noteWebFailLocked counts a failed web sign-in from an internet address and blocks it on
// the third within twelve hours. Caller holds a.mu.
func (a *App) noteWebFailLocked(ip, user, what string) {
	if !bannable(ip) {
		return
	}
	if a.webFails == nil {
		a.webFails = map[string]*webFail{}
	}
	now := time.Now()
	f := a.webFails[ip]
	if f == nil || now.Sub(f.first) > webBanFor {
		f = &webFail{first: now}
		a.webFails[ip] = f
	}
	f.n++
	if f.n < webBanTries {
		return
	}
	delete(a.webFails, ip)
	until := now.Add(webBanFor)
	rec := ipBanRec{Until: until.Unix(), At: now.Unix(), Tries: f.n, User: trimLower(user), Node: a.node.Name}
	if err := a.recPut("ipban", ip, rec, false, "", nil); err != nil {
		logf("ipban %s: %v", ip, err)
	}
	body := fmt.Sprintf("%s is blocked on every device for 12 hours after %d failed %s from the internet (last user name tried: %q, on %s). Lift the block in Settings › Cluster › Connection if it was you.", ip, f.n, what, trimLower(user), a.node.Name)
	go a.raise("login_failed", "", "Internet address blocked", body, "warning")
	go a.auditLog(&Ctx{Name: "system", IP: ip}, "ipban", fmt.Sprintf("%s for 12 h (%s)", ip, trimLower(user)), true)
}

// validIPBan: written unsigned by a device of the cluster, or signed by a user manager.
func (a *App) validIPBan(r, prev *Record) error {
	if net.ParseIP(r.ID) == nil {
		return fmt.Errorf("bad address")
	}
	if r.Sig != "" {
		su, err := a.signerOf(r)
		if err != nil {
			return err
		}
		if !canSome(su, "users.manage") {
			return fmt.Errorf("signer may not change blocked addresses")
		}
		return nil
	}
	if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
		return fmt.Errorf("unknown device")
	}
	if r.Del {
		return nil
	}
	b := decode[ipBanRec](r)
	if b == nil || len(r.Data) > 1024 || b.Until > time.Now().Add(webBanFor+time.Hour).Unix() {
		return fmt.Errorf("bad block record")
	}
	return nil
}

// pruneIPBansLocked forgets old failure counts and removes this device's expired blocks.
// Caller holds a.mu.
func (a *App) pruneIPBansLocked(now time.Time) {
	for k, f := range a.webFails {
		if now.Sub(f.first) > webBanFor {
			delete(a.webFails, k)
		}
	}
	for _, r := range a.recList("ipban") {
		if r.Origin != a.node.NodeID {
			continue
		}
		if b := decode[ipBanRec](r); b == nil || now.Unix() > b.Until+3600 {
			a.recPut("ipban", r.ID, ipBanRec{}, true, "", nil)
		}
	}
}

// GET /api/ipbans: the blocked internet addresses.
func (a *App) hIPBans(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	now := time.Now().Unix()
	for _, rr := range a.recList("ipban") {
		if b := decode[ipBanRec](rr); b != nil && b.Until > now {
			out = append(out, map[string]any{"ip": rr.ID, "until": b.Until, "at": b.At, "tries": b.Tries, "user": b.User, "node": b.Node, "why": b.Why})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["at"].(int64) > out[j]["at"].(int64) })
	writeJSON(w, 200, map[string]any{"bans": out, "tries": webBanTries, "hours": int(webBanFor.Hours())})
}

// POST /api/ipbans/lift {ip}: lifts a block ("*" lifts every block).
func (a *App) hIPBanLift(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ IP string }
	if !readJSON(w, r, &in) {
		return
	}
	ip := strings.TrimSpace(in.IP)
	a.mu.Lock()
	n := 0
	for _, rr := range a.recList("ipban") {
		if ip == "*" || rr.ID == ip {
			if a.recPut("ipban", rr.ID, ipBanRec{}, true, "", nil) == nil {
				n++
			}
			delete(a.webFails, rr.ID)
			delete(a.fails, rr.ID)
		}
	}
	a.mu.Unlock()
	if n == 0 && ip != "*" {
		fail(w, 404, "that address is not blocked")
		return
	}
	go a.auditLog(c, "ipban.lift", ip, true)
	writeJSON(w, 200, map[string]any{"ok": true, "lifted": n})
}
