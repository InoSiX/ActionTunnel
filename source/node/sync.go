package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- presence ----------

// isOnline: the node was heard from recently and, if this node tried to reach it,
// it answered. A device that only sends beacons or makes outgoing calls, but cannot
// be reached (a firewall, Windows treating the network as Public, a service still
// starting after a wake), is "seen" but not online. Caller holds a.mu.
func (a *App) isOnline(id string) bool {
	if id == a.node.NodeID {
		return true
	}
	t, ok := a.online[id]
	// Devices sync every 30 seconds and send beacons as often on the
	// LAN. 65 seconds rides out a missed sync without flapping; a device that goes away
	// is marked offline sooner, by the first call to it that fails.
	if _, gone := a.departedLocked(id); gone {
		return false // it said it was shutting down or going to sleep (0.7.4)
	}
	return ok && time.Since(t) < 65*time.Second && !a.notAnswering(id)
}

// isSeen: a sign of life within 45 seconds (beacons and syncs are 30 apart). Caller holds a.mu.
func (a *App) isSeen(id string) bool {
	t, ok := a.online[id]
	return ok && time.Since(t) < 45*time.Second
}

// notAnswering: the last attempt to reach the node failed, within 45 seconds, and
// nothing reached it since. Caller holds a.mu.
func (a *App) notAnswering(id string) bool {
	f, ok := a.unreach[id]
	return ok && time.Since(f) < 45*time.Second
}

// markReach records the result of an attempt to reach a peer. Caller does not hold a.mu.
func (a *App) markReach(id string, ok bool) {
	a.mu.Lock()
	if ok {
		delete(a.unreach, id)
		a.online[id] = time.Now()
	} else if !a.beatGuardsLocked(id) {
		a.unreach[id] = time.Now()
		delete(a.addrs, id)
	} else {
		delete(a.addrs, id) // heartbeat: the heartbeat partner; three missed beats decide (heartbeat.go)
	}
	a.mu.Unlock()
}

// electRelay: the holder is the first online node in the site's relay order. A device that
// comes back (after a wake, a restart or a network drop) takes the relay back only
// once it has been online for a minute, so connections do not move to a PC whose
// network and port mapping are still starting. Caller holds a.mu.
func (a *App) relayHolder() string { return a.ownRole(a.electRelay()) }

const fallbackMasterAfter = 5 * time.Minute

// definedMastersLocked returns the existing devices explicitly listed in RelayOrder.
// Caller holds a.mu.
func (a *App) definedMastersLocked() []string {
	out := []string{}
	seen := map[string]bool{}
	for _, id := range a.settings().RelayOrder {
		if id == "" || seen[id] || a.recGet("node", id) == nil {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// electRelay is the election itself; relayHolder leaves out a cut-off self (cutoff.go).
func (a *App) electRelay() string {
	if a.upSince == nil {
		a.upSince = map[string]time.Time{}
	}
	order := a.relayOrderFull()
	// the listed Cluster Masters in the order they may take the role: a listed laptop or a
	// device behind on recoveries comes after the other listed ones
	listed := map[string]bool{}
	for _, id := range a.definedMastersLocked() {
		listed[id] = true
	}
	defined := []string{}
	for _, id := range order {
		if listed[id] {
			defined = append(defined, id)
			listed[id] = false
		}
	}
	for _, id := range order {
		if a.isOnline(id) {
			if _, ok := a.upSince[id]; !ok {
				a.upSince[id] = time.Now()
			}
		} else {
			if _, ok := a.upSince[id]; ok && id != a.lastHolder {
				a.noteUpReset(id) // 0.8.7: it was waiting to take the relay back
			}
			delete(a.upSince, id)
		}
	}
	cur := a.lastHolder
	// Right after waking from sleep, onResume shifts every peer's online timestamp
	// back until sync answers; give the previous holder 25 seconds to answer before
	// claiming Cluster Master (VPN/voice/chat) on this device.
	if cur != "" && cur != a.node.NodeID && a.recGet("node", cur) != nil && !a.isOnline(cur) && !a.resumedAt.IsZero() && time.Since(a.resumedAt) < 25*time.Second {
		return cur
	}
	// Keep the current Cluster Master reserved during a planned restart grace window
	// so a fast update restart does not trigger a failover.
	if cur != "" && cur != a.node.NodeID && a.recGet("node", cur) != nil && !a.isOnline(cur) && a.restartingGraceLocked(cur) {
		return cur
	}
	// When Cluster Masters are explicitly configured, only those devices are eligible
	// by default. If AllowOtherMaster is enabled, unlisted devices may step in only
	// after all defined masters have been continuously unavailable for 5 minutes.
	if len(defined) > 0 {
		for _, id := range defined {
			if !a.isOnline(id) {
				continue
			}
			a.allMastersDownSince = time.Time{}
			a.masterNoneLogged = false
			settleFor := time.Minute
			if a.restartedRecentlyLocked(id) {
				settleFor = 15 * time.Second
			}
			if id == cur || cur == "" || !a.isOnline(cur) || id == a.node.NodeID && cur == a.node.NodeID || time.Since(a.upSince[id]) >= settleFor {
				return id
			}
		}
		// A defined master is online but still inside its settle window; keep cur if defined.
		for _, id := range defined {
			if a.isOnline(id) {
				if cur != "" {
					return cur
				}
				return id
			}
		}
		// None of the defined Cluster Masters is online right now.
		if a.allMastersDownSince.IsZero() {
			a.allMastersDownSince = time.Now()
		}
		if !a.settings().AllowOtherMaster || time.Since(a.allMastersDownSince) < fallbackMasterAfter {
			return ""
		}
	} else {
		a.allMastersDownSince = time.Time{}
		a.masterNoneLogged = false
	}
	for _, id := range order {
		if a.recGet("node", id) == nil || !a.isOnline(id) {
			continue
		}
		settleFor := time.Minute
		if a.restartedRecentlyLocked(id) {
			settleFor = 15 * time.Second
		}
		if id == cur || cur == "" || !a.isOnline(cur) || id == a.node.NodeID && cur == a.node.NodeID || time.Since(a.upSince[id]) >= settleFor {
			return id
		}
	}
	for _, id := range order { // nobody has settled yet: the first one online
		if a.recGet("node", id) != nil && a.isOnline(id) {
			return id
		}
	}
	return a.node.NodeID
}

// relayRank: the position in the relay order; lower holds the relay first. Caller holds a.mu.
func (a *App) relayRank(id string) int {
	for i, x := range a.relayOrderFull() {
		if x == id {
			return i
		}
	}
	return 1 << 20
}

// relayOrderFull: the order the master chose, then always-on agents, then every
// other device. 0.8.6: laptops (unless the master lets them) and devices that missed a
// Master Recovery come after all the others (portable.go). Caller holds a.mu.
func (a *App) relayOrderFull() []string {
	st := a.settings()
	order := append([]string{}, st.RelayOrder...)
	for _, r := range a.recList("node") {
		if n := decode[NodeRec](r); n != nil && n.Kind == "agent" {
			order = append(order, r.ID)
		}
	}
	rest := []string{}
	for _, r := range a.recList("node") {
		rest = append(rest, r.ID)
	}
	// 0.8.7: among the devices not placed by hand, a NAS or server before a desktop
	sort.SliceStable(rest, func(i, j int) bool { return a.typeRank(rest[i]) < a.typeRank(rest[j]) })
	order = append(order, rest...)
	first, last := make([]string, 0, len(order)), []string{}
	for _, id := range order {
		if a.masterEligible(id) {
			first = append(first, id)
		} else {
			last = append(last, id)
		}
	}
	return append(first, last...)
}

// outsidePortLocked: the router's outside port for this device, when it is not the
// device's own port: set by hand (Settings > Connection), or picked by UPnP because
// another device already had the same one. 0 means the same port. Caller holds a.mu.
func (a *App) outsidePortLocked() int {
	if a.node.PublicPort > 0 && a.node.PublicPort < 65536 {
		return a.node.PublicPort
	}
	netState.Lock()
	defer netState.Unlock()
	if netState.mapped && netState.port != a.node.Port {
		return netState.port
	}
	return 0
}

// upnpStatus: "ok" when this device mapped its port, the router's error when that
// failed, "" when it did not try.
func upnpStatus() string {
	netState.Lock()
	defer netState.Unlock()
	if netState.mapped {
		return "ok"
	}
	return netState.mapErr
}

func (a *App) publicAddrs() []string {
	out := []string{}
	port := a.node.Port
	if p := a.outsidePortLocked(); p > 0 {
		port = p
	}
	if a.node.DDNSDomain != "" {
		out = append(out, net.JoinHostPort(a.node.DDNSDomain, strconv.Itoa(port)))
	}
	if a.pubIP != "" && a.node.DDNSDomain == "" { // the name, when there is one (0.6.2)
		out = append(out, net.JoinHostPort(a.pubIP, strconv.Itoa(port)))
	}
	return out
}

// publishSelfLocked writes this node's record (addresses, MACs, folders, capabilities) to the site.
func (a *App) publishSelfLocked() {
	if !a.inSite() {
		return
	}
	folders, roots := []string{}, []string(nil)
	for _, f := range a.node.Folders {
		folders = append(folders, f.Name)
		if p := filepath.Clean(f.Path); p == "/" || (len(p) <= 3 && len(p) >= 2 && p[1] == ':') {
			roots = append(roots, f.Name)
		}
	}
	a.updateWakeMACs()
	a.ensureVPNKeyLocked()
	prev := decode[NodeRec](a.recGet("node", a.node.NodeID))
	n := NodeRec{WakeMACs: a.node.WakeMACs, Pending: a.pendingList(), Name: a.node.Name, Kind: a.node.Kind, OS: osName(), Arch: runtime.GOARCH, Version: version, Nets: homeFirst(localNets()), Port: a.node.Port,
		CertFP: a.certFP, NextFP: a.node.NextFP, PubKey: a.myPubKey(), NextPub: a.node.NextPub, PublicIP: a.pubIP, DDNS: a.node.DDNSDomain, Folders: folders, Caps: caps(a.node.Kind), Mode: a.node.Mode, Wake: "unknown",
		Desc: a.node.Desc, WebUI: a.webUI(), PawnIO: pawnIOState(), NetWarn: a.netWarning(), VPNPub: a.node.VPN.Pub, VPNTCP: true, NoWake: a.node.NoWake}
	n.PubPort, n.UPnP = a.outsidePortLocked(), upnpStatus()
	n.Leases = a.leasesLocked()
	n.Type, n.TypeSet = a.selfTypeLocked()
	// 0.8.7: Portable follows the device type, so devices still on 0.8.6 stop ranking a NAS
	// with a notebook board as a laptop once the NAS is updated
	n.Laptop, n.Portable, n.Epoch = a.node.Laptop, n.Type == "laptop", a.node.Epoch
	n.SysRoots = roots
	if osName() != "synology" {
		st := vncState()
		n.VNC = &st
	}
	n.Monitors = monitorCount(prev)
	n.RTC, _ = a.rtcPiReady()
	n.ListenIPs = a.node.ListenIPs
	n.Linked = a.linkedIDs()
	n.Holder = a.lastHolder // the settled view only, never the guess of the first seconds
	n.Updating, _ = updatingNow()
	n.UpdWait, _ = updWaitingNow()
	netState.Lock()
	n.DoubleNAT = netState.doubleNAT
	netState.Unlock()
	n.OutIP = outboundIP()
	n.InIP, _, _ = inboundAddr()
	n.Routes, n.VPNIP, n.RouterRoutes = localRoutes(), nicFor("vpn"), lastRouterCheck()
	if prev != nil {
		n.Wake, n.WakeWhy = prev.Wake, prev.WakeWhy
	}
	if wk, wy := a.met.getWakeSafe(); wk != "" {
		n.Wake, n.WakeWhy = wk, wy
	}
	if prev != nil && equalJSON(prev, n) {
		return
	}
	a.recPut("node", a.node.NodeID, n, false, "", nil)
}

var leaving atomic.Bool

func (a *App) onDBChange() {
	a.applyLockdownLocked() // 0.8.5
	// If this node was removed from the site by another node, leave. The check is
	// repeated under the lock, because a re-adopted node publishes a fresh record
	// right after merging the old tombstone.
	if a.inSite() {
		if r := a.db.Recs[rkey("node", a.node.NodeID)]; r != nil && r.Del && r.Origin != a.node.NodeID && leaving.CompareAndSwap(false, true) {
			go func() {
				defer leaving.Store(false)
				time.Sleep(time.Second)
				a.mu.Lock()
				defer a.mu.Unlock()
				r := a.db.Recs[rkey("node", a.node.NodeID)]
				if !a.inSite() || r == nil || !r.Del || r.Origin == a.node.NodeID {
					return
				}
				logf("this node was removed from the cluster")
				a.rememberFormerLocked("removed", "", time.Now().Unix())
				a.leaveLocked()
			}()
		}
	}
}

// ---------- replication ----------

func (a *App) syncLoop() {
	t := time.NewTicker(30 * time.Second)
	// 0.8.4: sync soon after starting, so a device that was off applies a Master Recovery
	// (and every other change) within seconds instead of at the first 30-second tick
	first := time.After(3 * time.Second)
	for {
		periodic := false
		select {
		case <-first:
		case <-t.C:
			periodic = true
		case <-a.syncNow:
			time.Sleep(500 * time.Millisecond)
		}
		a.mu.Lock()
		if !a.inSite() {
			a.mu.Unlock()
			continue
		}
		a.publishSelfLocked()
		peers := []string{}
		for _, r := range a.recList("node") {
			// an away PC brings and fetches changes itself; sending them too would double
			// what it pays for on a metered network
			if r.ID != a.node.NodeID && !(a.linkedLocked(r.ID) && time.Since(a.online[r.ID]) < 45*time.Second) &&
				!(periodic && a.peerSyncsUsLocked(r.ID, time.Now())) {
				peers = append(peers, r.ID)
			}
		}
		if a.rebuilding.Load() {
			// 0.8.8: the database was damaged and is being got again. Once it knows other
			// devices, it is complete enough: the usual sync brings the rest
			if len(peers) > 0 {
				a.rebuilding.Store(false)
				a.bootPeers = nil
				logf("the cluster database was got again from the other devices (%d records)", len(a.db.Recs))
			} else {
				for id := range a.bootPeers {
					peers = append(peers, id)
				}
			}
		}
		a.mu.Unlock()
		for _, id := range peers {
			go a.syncPeer(id) // 0.7.4: only what differs (sync2.go)
		}
	}
}

func (a *App) hPeerSync(w http.ResponseWriter, r *http.Request) {
	var in struct{ Recs []*Record }
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	a.mu.Lock()
	a.mergeFrom(in.Recs, r.Header.Get("X-AT-From"))
	recs := make([]*Record, 0, len(a.db.Recs))
	for _, rr := range a.db.Recs {
		recs = append(recs, rr)
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"recs": recs})
}

// ---------- site views ----------

func (a *App) hSite(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	nodes := []map[string]any{}
	twins := a.staleTwins()
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		var woke, lastWake *PowerLogEntry
		if canSeePower(c, rr.ID) {
			woke = a.lastWokeLocked(rr.ID)
		}
		if canSeePower(c, rr.ID) || c.U.can("metrics.view", rr.ID) {
			lastWake = a.lastWakeLocked(rr.ID)
		}
		nodes = append(nodes, map[string]any{"woke": woke, "lastWake": lastWake, "staleOf": twins[rr.ID], "noWake": n.NoWake, "vpnPub": n.VPNPub != "", "id": rr.ID, "name": n.Name, "kind": n.Kind, "os": n.OS, "version": n.Version, "nets": n.Nets, "port": n.Port,
			"folders": n.Folders, "caps": n.Caps, "desc": n.Desc, "webUi": n.WebUI, "pawnio": n.PawnIO, "vnc": n.VNC, "monitors": n.Monitors, "rtc": n.RTC, "wake": n.Wake, "wakeWhy": n.WakeWhy, "online": a.isOnline(rr.ID) && !a.strand.refusedBy(rr.ID), "refused": a.strand.refusedBy(rr.ID), "self": rr.ID == a.node.NodeID,
			"relay": a.relayHolder() == rr.ID, "publicIp": n.PublicIP, "ddns": a.ddnsForLocked(n), "ownDdns": n.DDNS, "pubPort": n.outsidePort(), "ext": a.announcesOutsideLocked(rr.ID, n), "front": a.frontDoorAddrLocked(rr.ID), "upnp": n.UPnP, "updating": n.Updating, "updWait": n.UpdWait, "doubleNat": n.DoubleNAT, "laptop": n.Laptop, "portable": n.Portable, "type": n.Type, "typeSet": n.TypeSet, "epoch": n.Epoch, "atHome": a.atHomeLocked(n), "link": a.linkedLocked(rr.ID), "waking": wakeState(rr.ID), "wakeAvg": a.wakeAvgLocked(rr.ID), "wakeTimes": a.wakeTimesLocked(rr.ID), "mode": n.Mode, "fp": n.CertFP, "nextFp": n.NextFP, "lastSeen": unixOr0(a.online[rr.ID]), "seen": a.isSeen(rr.ID), "answering": rr.ID == a.node.NodeID || !a.notAnswering(rr.ID), "wakeMacs": n.WakeMACs, "pending": n.Pending, "off": a.offStateIf(rr.ID)})
	}
	wake := []map[string]any{}
	for _, rr := range a.recList("wakedev") {
		if d := decode[WakeDevRec](rr); d != nil {
			wake = append(wake, map[string]any{"id": rr.ID, "name": d.Name, "mac": d.MAC, "ip": d.IP, "broadcast": d.Broadcast})
		}
	}
	devs := []map[string]any{}
	staleDev := a.staleDevicesLocked() // old copies of a phone whose app was installed again (0.8.3)
	for _, rr := range a.recList("device") {
		if d := decode[DeviceRec](rr); d != nil && !d.Revoked {
			e := map[string]any{"id": rr.ID, "name": d.Name, "kind": d.Kind, "owner": d.Owner, "created": d.Created, "expires": d.Expires, "staleOf": staleDev[rr.ID]}
			if v, ok := phoneSeen.Load(rr.ID); ok {
				pi := v.(phoneInfo)
				e["lastSeen"], e["appVersion"], e["ip"], e["via"] = pi.At, pi.App, pi.IP, pi.Via
				e["online"] = time.Since(time.Unix(pi.At, 0)) < 2*time.Minute
			}
			if v, ok := phoneMetrics.Load(rr.ID); ok && (c.U.Master || d.Owner == c.Name || c.U.can("devices.pair", a.node.NodeID)) {
				pr := v.(phoneReport)
				e["metrics"], e["metricsAt"] = pr.Data, pr.At
				if pr.At > 0 && (e["lastSeen"] == nil || e["lastSeen"].(int64) < pr.At) {
					e["lastSeen"] = pr.At
					e["online"] = time.Since(time.Unix(pr.At, 0)) < 2*time.Minute
				}
			}
			devs = append(devs, e)
		}
	}
	sess := []map[string]any{}
	for k, s := range a.sessions {
		if (s.Kind == "web" || s.Kind == portableKind || s.Kind == pagesKind) && (s.User == c.Name || c.U.can("devices.pair", a.node.NodeID)) {
			sess = append(sess, map[string]any{"id": sessID(k), "user": s.User, "ip": s.IP, "agent": s.Agent, "created": s.Created.Unix(), "expires": s.Exp.Unix(), "current": c.Sess == s})
		}
	}
	stores := []map[string]any{}
	for _, rr := range a.recList("storage") {
		if s := decode[StorageRec](rr); s != nil && (c.U.storageOK(rr.ID, false) || c.U.can("nas.edit", a.node.NodeID)) {
			opts := map[string]string{}
			for k, v := range s.Opts {
				if !strings.Contains(strings.ToLower(k), "token") && !strings.Contains(strings.ToLower(k), "secret") {
					opts[k] = v
				}
			}
			stores = append(stores, map[string]any{"id": rr.ID, "name": s.Name, "type": s.Type, "host": s.Host, "port": s.Port, "share": s.Share, "user": s.User,
				"via": s.Via, "opts": opts, "access": map[bool]string{true: "rw", false: "r"}[c.U.storageOK(rr.ID, true)]})
		}
	}
	labels := map[string]string{}
	for _, rr := range a.recList("label") {
		var l string
		json.Unmarshal(rr.Data, &l)
		labels[rr.ID] = l
	}
	unpaired := []map[string]any{}
	for id, b := range a.beacons {
		if time.Since(b.seen) < 30*time.Second {
			unpaired = append(unpaired, map[string]any{"id": id, "name": b.Name, "ip": b.from, "port": b.Port})
		}
	}
	st := a.settings()
	out := map[string]any{"site": a.node.SiteName, "siteId": a.node.SiteID, "self": a.node.NodeID, "nodes": nodes, "wakeDevices": wake, "devices": devs, "latest": latestVersion(),
		"webSessions": sess, "storage": stores, "labels": labels, "unpaired": unpaired, "relay": a.relayHolder(), "svcRoles": a.rolesJSONLocked(), "secondary": a.secondaryLocked(), "primary": a.primaryLocked(), "permDefs": permDefs, "relayChange": a.relayChangeJSON(), "holdBack": a.holdBackJSON(), "secReady": a.secondaryReadyLocked(), "beat": a.beatJSONLocked(), "pairUpdate": a.pairUpdateLocked(), "gone": a.goneNamesLocked(), "tunnels": a.localActiveTunnels()}
	if since, why, clock, ok := a.strand.stranded(); ok {
		out["stranded"] = a.strandedJSONLocked(since, why, clock)
		out["relayChange"], out["holdBack"], out["pairUpdate"] = nil, nil, nil // nothing of an old copy to act on
	}
	out["pcBackupDir"] = st.PCBackupDir
	if c.U.Master || canSome(c.U, "devices.pair") {
		out["rejoins"] = a.rejoinViewLocked()
		out["knocks"] = a.knocksJSONLocked()
	}
	if c.U.can("devices.config", a.node.NodeID) {
		safe := *st
		safe.PushKey = ""
		safe.DDNSToken = map[bool]string{true: "set", false: ""}[st.DDNSToken != ""]
		safe.DDNSKey = map[bool]string{true: "set", false: ""}[st.DDNSKey != ""]
		safe.UpdateToken = map[bool]string{true: "set", false: ""}[st.UpdateToken != ""]
		if safe.SMTP != nil {
			sm := map[string]string{}
			for k, v := range safe.SMTP {
				if k != "pass" {
					sm[k] = v
				}
			}
			safe.SMTP = sm
		}
		sm := map[string]any{}
		b, _ := json.Marshal(safe)
		json.Unmarshal(b, &sm)
		if c.U.Master {
			sm["pushKeyShown"] = st.PushKey
		}
		sm["updateTokenInfo"] = tokenInfo(st.UpdateToken)
		sm["playExclude"] = st.playExclude()
		out["settings"] = sm
	}
	if c.U.can("devices.config", "*") || c.U.Master {
		out["conflicts"] = a.conflictsLocked()
	}
	writeJSON(w, 200, out)
}

func (a *App) hSiteSettings(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in map[string]json.RawMessage
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	cur, _ := json.Marshal(st)
	var m map[string]json.RawMessage
	json.Unmarshal(cur, &m)
	for k, v := range in {
		if k == "pushKey" || (k == "roles" && !c.U.Master) {
			continue
		}
		if k == "ddnsToken" || k == "ddnsKey" {
			var t string
			json.Unmarshal(v, &t)
			if t == "set" || t == "" {
				continue // unchanged
			}
		}
		if k == "updateToken" {
			var t string
			json.Unmarshal(v, &t)
			if t == "set" {
				continue // unchanged
			}
			v, _ = json.Marshal(cleanToken(t)) // only the token, whatever else was pasted
		}
		switch k {
		case "webInternet", "sessionHours", "lockoutN", "auditDays", "pairAnyone", "updateUrl", "updateToken", "vpnOff", "mumbleOff", "voiceTunnel":
			if !c.U.Master && !c.U.can("users.manage", "*") {
				continue // security settings: master or user managers only
			}
		case "pcBackupDir": // where everyone's PC backups go: those who may see them all
			if !c.U.Master && !c.U.backupAll() {
				continue
			}
			var d string
			if json.Unmarshal(v, &d) != nil {
				fail(w, 400, "bad backup location")
				return
			}
			if l, err := parseLoc(d); d != "" && (err != nil || (l.Kind == "n" && l.Folder == "")) {
				fail(w, 400, "bad backup location")
				return
			}
		case "playExclude": // null puts the built-in list back
			var l *[]string
			if json.Unmarshal(v, &l) != nil {
				fail(w, 400, "bad list of programs")
				return
			}
			if l != nil {
				c := cleanPlayExclude(*l)
				v, _ = json.Marshal(c)
			}
		case "laptopMaster":
			if !c.U.Master {
				continue // 0.8.6: who may hold the cluster's front door: the master only
			}
		}
		if k == "smtp" {
			var nv map[string]string
			json.Unmarshal(v, &nv)
			if nv == nil {
				nv = map[string]string{}
			}
			if nv["pass"] == "" && st.SMTP != nil && st.SMTP["pass"] != "" {
				if sameSMTPServer(st.SMTP, nv) {
					nv["pass"] = st.SMTP["pass"]
				} else if strings.TrimSpace(nv["host"]) != "" {
					fail(w, 400, "enter the password again for the new mail server")
					return
				}
			}
			v, _ = json.Marshal(nv)
		}
		m[k] = v
	}
	if name, ok := in["siteName"]; ok {
		var s string
		json.Unmarshal(name, &s)
		if s = strings.TrimSpace(s); s != "" && len(s) < 60 {
			a.node.SiteName = s
			a.saveNode()
		}
	}
	b, _ := json.Marshal(m)
	var ns SiteSettings
	if json.Unmarshal(b, &ns) != nil {
		fail(w, 400, "bad settings")
		return
	}
	if ns.PushKey == "" {
		ns.PushKey = randHex(32)
	}
	clamp := func(v *int, lo, hi int) {
		if *v < lo {
			*v = lo
		}
		if *v > hi {
			*v = hi
		}
	}
	clamp(&ns.SessionHours, 1, 720)
	clamp(&ns.LockoutN, 3, 20)
	clamp(&ns.AuditDays, 30, 3650)
	if err := a.sput(c, "settings", "site", ns, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "site.settings", "", true)
	okJSON(w)
}

func sameSMTPServer(old, nv map[string]string) bool {
	return strings.EqualFold(strings.TrimSpace(old["host"]), strings.TrimSpace(nv["host"])) &&
		strings.TrimSpace(old["port"]) == strings.TrimSpace(nv["port"]) &&
		strings.TrimSpace(old["user"]) == strings.TrimSpace(nv["user"])
}

func (a *App) hWakeDevAdd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, Name, MAC, IP, Broadcast string }
	if !readJSON(w, r, &in) {
		return
	}
	hw, err := net.ParseMAC(strings.TrimSpace(in.MAC))
	in.Name = strings.TrimSpace(in.Name)
	if err != nil || len(hw) != 6 || in.Name == "" || len(in.Name) > 40 {
		fail(w, 400, "enter a name and a MAC address like 00:11:22:33:44:55")
		return
	}
	for _, s := range []string{in.IP, in.Broadcast} {
		if s != "" && net.ParseIP(strings.TrimSpace(s)) == nil {
			fail(w, 400, "the IP or broadcast address is not valid")
			return
		}
	}
	if in.ID == "" {
		in.ID = "w-" + randHex(6)
	}
	a.mu.Lock()
	err = a.sput(c, "wakedev", in.ID, WakeDevRec{Name: in.Name, MAC: hw.String(), IP: strings.TrimSpace(in.IP), Broadcast: strings.TrimSpace(in.Broadcast)}, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

func (a *App) hWakeDevDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.delSigned(w, c, "wakedev", r.URL.Query().Get("id"))
}

func (a *App) hNodeRemove(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	rr := a.recGet("node", in.ID)
	if rr == nil {
		fail(w, 404, "node not found")
		return
	}
	if in.ID == a.node.NodeID {
		fail(w, 400, "use Settings > Backup and reset > Leave cluster on this device instead")
		return
	}
	name := a.nodeTombLocked(in.ID)
	if err := a.sput(c, "node", in.ID, name, true); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.rotateSiteKeyLocked()
	a.pruneRelayOrderLocked(c, in.ID)
	go a.auditLog(c, "node.remove", name.Name+" ("+in.ID+")", true)
	okJSON(w)
}

func (a *App) hLabel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ MAC, Label string }
	if !readJSON(w, r, &in) {
		return
	}
	hw, err := net.ParseMAC(in.MAC)
	if err != nil {
		fail(w, 400, "bad MAC address")
		return
	}
	a.mu.Lock()
	err = a.sput(c, "label", hw.String(), strings.TrimSpace(in.Label), strings.TrimSpace(in.Label) == "")
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// leaveLocked removes this node from its site and returns to setup state.
func (a *App) leaveLocked() {
	a.node.SiteID, a.node.SiteKey, a.node.SiteRoot, a.node.SiteName, a.node.Epoch = "", nil, "", "", 0
	a.node.CutOff, a.node.LastSync = nil, 0
	a.strand.reset()
	a.db = SiteDB{Recs: map[string]*Record{}}
	a.saveDB()
	a.saveNode()
	a.endAllSessionsLocked("this device left the cluster")
	a.setupCode = randDigits(8)
	os.WriteFile(filepath.Join(a.dir, "setup-code.txt"), []byte(a.setupCode+"\n"), 0o600)
	logf("left the cluster; new setup code %s", a.setupCode)
	go a.unmapIfMapped() // a device that left must not keep the router port pointed at itself
}

func (a *App) hLeave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Reset bool }
	readJSON(w, r, &in)
	a.auditLog(c, "node.leave", "", true)
	a.mu.Lock()
	if rr := a.recGet("node", a.node.NodeID); rr != nil {
		a.recPut("node", rr.ID, a.nodeTombLocked(rr.ID), true, "", nil) // a node may always remove itself
	}
	a.mu.Unlock()
	// give the removal a moment to reach the peers
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	time.Sleep(2 * time.Second)
	a.mu.Lock()
	a.node.Former = nil // left by choice: no offer to rejoin
	a.leaveLocked()
	if in.Reset {
		a.node.Folders = nil
		a.node.Mode, a.node.UPnP = "direct", true // the install defaults (0.8.8)
		a.saveNode()
		for _, f := range []string{"jobs.dat", "history.dat", "notes.dat"} {
			os.Remove(filepath.Join(a.dir, f))
			os.Remove(filepath.Join(a.dir, f+".bak")) // 0.8.8: Vault.Save keeps the previous copy
		}
	}
	a.mu.Unlock()
	okJSON(w)
}

// ---------- config export / import ----------

func (a *App) hExport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Passphrase string }
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Passphrase) < 10 {
		fail(w, 400, "choose a passphrase of at least 10 characters")
		return
	}
	a.mu.Lock()
	b, _ := json.Marshal(map[string]any{"node": a.node, "db": a.db, "version": version, "exported": time.Now().Unix()})
	name := a.node.Name
	a.mu.Unlock()
	sealed := sealWithPass(in.Passphrase, b)
	a.auditLog(c, "config.export", "", true)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ActionTunnel-%s-%s.atbackup"`, safeName(name), time.Now().Format("2006-01-02")))
	w.Write(sealed)
}

func (a *App) hImport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Passphrase, Data string }
	if !readJSON(w, r, &in) {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		fail(w, 400, "bad file")
		return
	}
	pl, err := unsealWithPass(in.Passphrase, raw)
	if err != nil {
		fail(w, 400, "wrong passphrase or damaged file")
		return
	}
	var b struct {
		Node NodeConf
		DB   SiteDB
	}
	if json.Unmarshal(pl, &b) != nil {
		fail(w, 400, "bad file")
		return
	}
	a.mu.Lock()
	if b.Node.SiteID == a.node.SiteID {
		// same site: restore this node's own settings and merge the database
		id, port := a.node.NodeID, a.node.Port
		a.node = b.Node
		a.node.NodeID, a.node.Port = id, port
		recs := []*Record{}
		for _, rr := range b.DB.Recs {
			recs = append(recs, rr)
		}
		a.merge(recs)
		a.saveNode()
	} else {
		a.mu.Unlock()
		fail(w, 400, "this backup belongs to a different cluster; leave the current cluster first")
		return
	}
	a.mu.Unlock()
	a.auditLog(c, "config.import", "", true)
	okJSON(w)
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
}

// ---------- audit log ----------

type auditEntry struct {
	T      int64  `json:"t"`
	User   string `json:"user"`
	Device string `json:"device,omitempty"`
	IP     string `json:"ip,omitempty"`
	Node   string `json:"node"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
	OK     bool   `json:"ok"`
}

var auditMu = make(chan struct{}, 1)

func (a *App) auditLog(c *Ctx, action, detail string, ok bool) {
	if c == nil {
		c = &Ctx{Name: "system"}
	}
	e := auditEntry{T: time.Now().Unix(), User: c.Name, Device: c.Dev, IP: c.IP, Node: a.node.Name, Action: action, Detail: detail, OK: ok}
	b, _ := json.Marshal(e)
	auditMu <- struct{}{}
	defer func() { <-auditMu }()
	f, err := os.OpenFile(filepath.Join(a.dir, "audit.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
}

func (a *App) readAudit(limit int, q string) []auditEntry {
	f, err := os.Open(filepath.Join(a.dir, "audit.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	out := []auditEntry{}
	sc := bufio.NewScanner(f)
	q = strings.ToLower(q)
	for sc.Scan() {
		if q != "" && !strings.Contains(strings.ToLower(sc.Text()), q) {
			continue
		}
		var e auditEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (a *App) hPeerAudit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"entries": a.readAudit(500, r.URL.Query().Get("q"))})
}

func (a *App) hAudit(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query().Get("q")
	all := a.readAudit(500, q)
	for _, id := range a.onlinePeers() {
		resp, err := a.peerDo(id, "GET", "/api/peer/audit?q="+urlQ(q), nil, "", 8*time.Second)
		if err != nil {
			continue
		}
		var out struct{ Entries []auditEntry }
		json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		all = append(all, out.Entries...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].T > all[j].T })
	if len(all) > 1000 {
		all = all[:1000]
	}
	if r.URL.Query().Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="audit-log.csv"`)
		fmt.Fprintln(w, "time,user,device,ip,node,action,detail,result")
		for _, e := range all {
			fmt.Fprintf(w, "%s,%q,%q,%q,%q,%q,%q,%v\n", time.Unix(e.T, 0).Format(time.RFC3339), e.User, e.Device, e.IP, e.Node, e.Action, e.Detail, e.OK)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"entries": all})
}

func (a *App) onlinePeers() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []string{}
	for _, r := range a.recList("node") {
		if r.ID != a.node.NodeID && a.isOnline(r.ID) {
			out = append(out, r.ID)
		}
	}
	return out
}

// ---------- housekeeping ----------

func (a *App) housekeeping() {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-a.stopCh:
			return
		}
		now := time.Now()
		a.mu.Lock()
		removed := false
		for k, v := range a.sessions {
			if now.After(v.Exp) {
				a.noteSessionEnd(v, "its time ran out")
				delete(a.sessions, k)
				removed = true
			}
		}
		if removed {
			a.sessionsChanged()
		}
		for k, v := range a.pairs {
			if now.After(v.Exp) {
				delete(a.pairs, k)
			}
		}
		for k, v := range a.fails {
			if now.After(v.until) && (v.n == 0 || now.Sub(v.last) > 30*time.Minute) {
				delete(a.fails, k)
			}
		}
		for k, v := range a.beacons {
			if now.Sub(v.seen) >= 30*time.Second {
				delete(a.beacons, k)
			}
		}
		a.pruneSQUseLocked()
		a.pruneIPBansLocked(now)
		days := a.settings().AuditDays
		a.mu.Unlock()
		if a.helper != nil {
			a.helper.prune()
		}
		pruneDSMCache()
		pruneClipSkip()
		pruneIRCFails()
		pruneGuestFails()
		a.pruneAudit(days)
	}
}

func (a *App) pruneAudit(days int) {
	p := filepath.Join(a.dir, "audit.log")
	auditMu <- struct{}{}
	defer func() { <-auditMu }()
	st, err := os.Stat(p)
	if err != nil || st.Size() < 1<<20 {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	cut := time.Now().AddDate(0, 0, -days).Unix()
	var keep bytes.Buffer
	for _, l := range bytes.Split(b, []byte("\n")) {
		var e auditEntry
		if json.Unmarshal(l, &e) == nil && e.T >= cut {
			keep.Write(append(l, '\n'))
		}
	}
	os.WriteFile(p, keep.Bytes(), 0o600)
}

func urlQ(s string) string {
	return strings.NewReplacer("%", "%25", "&", "%26", "#", "%23", " ", "%20", "+", "%2B", "?", "%3F").Replace(s)
}

func unixOr0(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// phoneSeen: device ID -> when a phone last called this device (0.6.3, shown on Home).
var phoneSeen sync.Map

type phoneInfo struct {
	At      int64
	App, IP string
	Via     string
}

// reservedServicePortsLocked returns the outside ports reserved for Cluster Master
// services (Discovery, VPN, Web UI relay, Remote Screen, File Drop, ACME, Voice, Front Door).
// Regular cluster nodes must never acquire these ports via UPnP so there are no port
// collisions or confusion when Primary/Secondary Cluster Master hands off. Holds a.mu.
func (a *App) reservedServicePortsLocked() map[int]bool {
	out := map[int]bool{}
	base := a.node.Port
	if base <= 0 {
		base = 47110
	}
	for i := 1; i <= 8; i++ {
		if base+i < 65536 {
			out[base+i] = true
		}
	}
	s := a.settings()
	out[discoveryPort] = true
	out[s.outPort("vpn", vpnPort)] = true
	out[s.outPort("voice", 64738)] = true
	dropMu.Lock()
	dp := a.dropConfigLocked().Port
	dropMu.Unlock()
	if dp > 0 && dp < 65536 {
		out[dp] = true
	}
	if fd := a.frontDoorCfgLocked(); fd.On {
		if fp := fd.outPort(); fp > 0 && fp < 65536 {
			out[fp] = true
		}
	}
	return out
}

// clusterOutsidePortsLocked (0.8.7): outside TCP ports this device must not ask the
// router for. A hand-made forward on the router does not show in its UPnP list, so a
// mapping on the Cluster Master's ports could look free and then either never get the
// traffic or take it away from the Cluster Master. Holds a.mu.
func (a *App) clusterOutsidePortsLocked() map[int]bool {
	out := map[int]bool{}
	for p := range a.leasedByOthersLocked() {
		out[p] = true
	}
	self := a.node.NodeID
	holder := a.relayHolder()
	primary := a.primaryLocked()
	secondary := a.secondaryLocked()
	for _, rr := range a.recList("node") {
		if rr.ID == self {
			continue
		}
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		// the acting master and the Primary never give way to a standby's ports: theirs are
		// often the same numbers, and the router forwards them to the master
		roleNode := rr.ID == holder || (holder != self && self != primary &&
			((primary != "" && rr.ID == primary) || (secondary != "" && rr.ID == secondary)))
		if roleNode || n.PubPort > 0 {
			out[n.outsidePort()] = true
		}
		if roleNode {
			base := n.Port
			if base <= 0 {
				base = 47110
			}
			out[base] = true
			if holder != self {
				for i := 1; i <= 8; i++ {
					if base+i < 65536 {
						out[base+i] = true
					}
				}
			}
		}
	}
	if holder != self {
		for p := range a.reservedServicePortsLocked() {
			out[p] = true
		}
	}
	return out
}
