package main

// 0.8.5: Master Recovery, part 2.
//
// Lockdown stops everything at once, before the owner has the recovery card at hand. It is
// started from a signed-in account (the master or a user manager) or from the home
// network, never from the internet without an account. It is a record, lockdown/<epoch>,
// so every device obeys it, including ones that were asleep, and nobody can lift it: it
// ends only with the next Master Recovery (a new epoch), which takes the recovery card.
// Someone who starts it with a stolen device therefore hurts only themselves.
//
// While the cluster is locked down, on every device:
//   - every session ends and no new one starts: web, apps, MCP tokens, sign-in codes and
//     links, pairing codes, account requests, push streams, voice and IRC;
//   - remote desktop tunnels are closed, and requests forwarded for a user are refused;
//   - the VPN server, the IRC server and the voice server stop;
//   - web access from the internet counts as off (the recovery page works from the home
//     network or a paired phone);
//   - devices still sync with each other, so the recovery order reaches all of them, but
//     calls between devices are limited to that;
//   - the web interface shows only the lockdown screen and the recovery page.
//
// The local break-glass and the replacement of a lost card are in cardreplace.go.

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type LockdownRec struct {
	Site   string `json:"site"`
	Epoch  int    `json:"epoch"`
	How    string `json:"how"`            // account, home network
	User   string `json:"user,omitempty"` // the account that started it
	Node   string `json:"node"`           // the device it was started on
	NodeNm string `json:"nodeName"`
	IP     string `json:"ip,omitempty"`
	Time   int64  `json:"time"`
}

const lockMsg = "the cluster is in Lockdown: only the recovery card ends it (open /#/recover)"

// lockedLocked: the Lockdown in force, or nil. Caller holds a.mu.
func (a *App) lockedLocked() *LockdownRec {
	if !a.inSite() {
		return nil
	}
	return decode[LockdownRec](a.recGet("lockdown", orderID(a.node.Epoch)))
}

func (a *App) locked() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lockedLocked() != nil
}

// validLockdownRec: the rules for lockdown records. Any device of the cluster may write one
// (unsigned: it only ever takes power away); nobody may remove one. Caller holds a.mu.
func (a *App) validLockdownRec(r, prev *Record) error {
	if r.Del {
		return errors.New("a Lockdown ends only with a Master Recovery")
	}
	e, err := strconv.Atoi(r.ID)
	if err != nil || e < 0 || orderID(e) != r.ID {
		return errors.New("bad lockdown record")
	}
	l := decode[LockdownRec](r)
	if l == nil || l.Site != a.node.SiteID || l.Epoch != e {
		return errors.New("bad lockdown record")
	}
	if prev != nil && !prev.Del && bytes.Equal(prev.Data, r.Data) {
		return nil
	}
	if a.recGet("node", r.Origin) == nil && r.Origin != a.node.NodeID {
		return errors.New("unknown device")
	}
	return nil
}

// applyLockdownLocked ends everything the first time this device sees the Lockdown of its
// epoch. Caller holds a.mu.
func (a *App) applyLockdownLocked() {
	l := a.lockedLocked()
	if l == nil || a.lockApplied == a.node.Epoch+1 {
		return
	}
	a.lockApplied = a.node.Epoch + 1
	a.sessions = map[string]*Session{}
	a.sessionsChanged()
	a.pairs = map[string]pairCode{}
	wui.Lock()
	wui.tickets, wui.sessions = map[string]wuiTicket{}, map[string]wuiTicket{}
	wui.Unlock()
	invites.Lock()
	invites.m = map[string]*invite{}
	invites.Unlock()
	logf("Lockdown (started from the %s on %s%s): everyone signed out; VPN, voice and chat stopped until a Master Recovery",
		l.How, l.NodeNm, map[bool]string{true: " by " + l.User, false: ""}[l.User != ""])
	go func() {
		vpnDown()
		turnDown()
		closeTunnels()
		closeShells()
		a.dropLiveConnections(nil)
		time.Sleep(3 * time.Second) // the alert reaches the phones first
		if a.push != nil {
			a.push.killAll()
		}
	}()
}

// lanCaller: the request comes from the home network, the VPN or this device itself (not
// through the Synology DSM window from outside, unless DSM confirms an administrator).
func lanCaller(r *http.Request) bool {
	ip := net.ParseIP(clientIP(r))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return r.Header.Get("X-AT-Forwarded") == "" || trustedLocal(r)
	}
	return privateIP(ip.String())
}

var lockTries = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

// lockRate: at most three Lockdown attempts from one address without an account in ten minutes.
func lockRate(ip string) bool {
	lockTries.Lock()
	defer lockTries.Unlock()
	keep := lockTries.m[ip][:0]
	for _, t := range lockTries.m[ip] {
		if time.Since(t) < 10*time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 3 {
		lockTries.m[ip] = keep
		return false
	}
	lockTries.m[ip] = append(keep, time.Now())
	return true
}

// POST /api/lockdown: lock the whole cluster down.
func (a *App) hLockdown(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	ip := clientIP(r)
	a.mu.Lock()
	if !a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "this device is not set up yet")
		return
	}
	if l := a.lockedLocked(); l != nil {
		a.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "already": true, "since": l.Time})
		return
	}
	hasCard := a.recov().Pub != nil
	a.mu.Unlock()
	how, user := "", ""
	if c, _, _ := a.authenticate(r); c != nil {
		if !c.U.Master && !c.U.can("users.manage", "*") {
			fail(w, 403, "only the master or a user manager can lock the cluster down; from the home network it works without signing in")
			return
		}
		how, user = "account", c.Name
	} else if lanCaller(r) {
		if !hasCard {
			fail(w, 409, "set up a recovery card first; until then the master can lock down from a signed-in session")
			return
		}
		if !lockRate(ip) {
			fail(w, 429, "too many attempts; wait ten minutes")
			return
		}
		how = "home network"
	} else {
		fail(w, 403, "from the internet, Lockdown needs a signed-in account (the master or a user manager); it works without one from your home network or the VPN")
		return
	}
	a.mu.Lock()
	rec := LockdownRec{Site: a.node.SiteID, Epoch: a.node.Epoch, How: how, User: user, Node: a.node.NodeID, NodeNm: a.node.Name, IP: ip, Time: time.Now().Unix()}
	err := a.recPut("lockdown", orderID(a.node.Epoch), rec, false, "", nil)
	name := a.node.Name
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	by := "from the home network (" + ip + ")"
	if user != "" {
		by = "by " + user + " from " + ip
	}
	go a.auditLog(&Ctx{Name: user, IP: ip}, "lockdown", how, true)
	go a.raise("lockdown", "", "Cluster in Lockdown", "The cluster was locked down on "+name+" "+by+". Everyone was signed out and the VPN, voice and chat stopped. Only a Master Recovery with the recovery card ends it: open /#/recover on a device you keep.", "critical")
	writeJSON(w, 200, map[string]any{"ok": true, "message": "The cluster is in Lockdown. Everyone was signed out. To end it, run a Master Recovery with your recovery card."})
}

// unlessLocked refuses sign-ins and pairing while the cluster is locked down.
func (a *App) unlessLocked(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.locked() {
			fail(w, 423, lockMsg)
			return
		}
		h(w, r)
	}
}

// lockPeerPaths: the only calls between devices while the cluster is locked down.
var lockPeerPaths = map[string]bool{"/api/peer/sync": true, "/api/peer/sync2": true, "/api/peer/bye": true, "/api/peer/heartbeat": true}

// lockStatusLocked: what the sign-in screen shows about a Lockdown. Caller holds a.mu.
func (a *App) lockStatusLocked() map[string]any {
	l := a.lockedLocked()
	if l == nil {
		return nil
	}
	return map[string]any{"at": l.Time, "how": l.How, "user": l.User, "on": l.NodeNm}
}

// ---------- remote desktop tunnels, closed by a Lockdown ----------

var tunnels sync.Map // *trackedConn -> struct{}

type trackedConn struct{ net.Conn }

func (t *trackedConn) Close() error {
	tunnels.Delete(t)
	return t.Conn.Close()
}

func track(c net.Conn) net.Conn {
	t := &trackedConn{c}
	tunnels.Store(t, struct{}{})
	return t
}

func closeTunnels() {
	tunnels.Range(func(k, _ any) bool {
		k.(*trackedConn).Close()
		return true
	})
}

// ---------- 0.8.6: voice and chat sockets, closed by a recovery or a Lockdown ----------
//
// Every connection to the voice server (TCP 64738) and the IRC server (6697) is kept here
// from the moment it is accepted, signed in or not, joined to a channel or not: a recovery
// closes them all, so nobody stays connected on a password or ticket from before it.

var liveSocks sync.Map // net.Conn -> struct{}

// trackLive keeps c until it is closed; the caller must call the returned func when done.
func trackLive(c net.Conn) func() {
	liveSocks.Store(c, struct{}{})
	return func() { liveSocks.Delete(c) }
}

// closeLive closes every voice and chat connection; it returns how many there were.
func closeLive() int {
	n := 0
	liveSocks.Range(func(k, _ any) bool {
		k.(net.Conn).Close()
		liveSocks.Delete(k)
		n++
		return true
	})
	return n
}

func (h *PushHub) killAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.kill()
	}
}
