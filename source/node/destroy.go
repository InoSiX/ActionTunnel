package main

// ---------- destroy the site (0.6.5) ----------
//
// Run from the relay holder by the site's master. The holder wipes the site
// configuration on every other device first, one at a time, and on itself last, so
// no device is left pointing at a holder that no longer exists. The web interface
// drives the steps and shows each device's state; a device that is asleep can be
// woken from the same dialog, or skipped (it then keeps the old configuration until
// someone uses Leave site on it).
//
//   POST /api/site/destroy {step:"plan"}            the devices to wipe, holder last
//   POST /api/site/destroy {step:"device", id}      wipe one other device
//   POST /api/site/destroy {step:"self", confirm}   wipe the holder; the site is gone
//
// Another device accepts a wipe only from the device it sees as the relay holder
// (POST /api/peer/wipe, signed with the site key and the holder's own key).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (a *App) hSiteDestroy(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Step, ID, Confirm string }
	if !readJSON(w, r, &in) {
		return
	}
	if c.U == nil || !c.U.Master {
		fail(w, 403, "only the cluster's master can destroy the cluster")
		return
	}
	a.mu.Lock()
	holder := a.relayHolder()
	self := a.node.NodeID
	siteName := a.node.SiteName
	a.mu.Unlock()
	if holder != self {
		fail(w, 409, "this device is not the Cluster Master; run Destroy cluster from the Cluster Master")
		return
	}
	switch in.Step {
	case "plan":
		a.mu.Lock()
		devs := []map[string]any{}
		for _, rr := range a.recList("node") {
			n := decode[NodeRec](rr)
			if n == nil || rr.ID == self {
				continue
			}
			devs = append(devs, map[string]any{"id": rr.ID, "name": n.Name, "os": n.OS, "kind": n.Kind, "online": a.isOnline(rr.ID),
				"seen": a.heardLately(rr.ID), "canWake": !n.NoWake})
		}
		a.mu.Unlock()
		writeJSON(w, 200, map[string]any{"holder": self, "holderName": a.nodeNameOf(self), "site": siteName, "devices": devs})
	case "device":
		if in.ID == "" || in.ID == self {
			fail(w, 400, "choose another device")
			return
		}
		a.mu.Lock()
		known := a.recGet("node", in.ID) != nil
		a.mu.Unlock()
		if !known {
			fail(w, 404, "that device is not in the cluster")
			return
		}
		b, _ := json.Marshal(map[string]string{"by": c.Name})
		resp, err := a.peerDo(in.ID, "POST", "/api/peer/wipe", strings.NewReader(string(b)), "", 20*time.Second)
		if err != nil {
			fail(w, 502, a.nodeNameOf(in.ID)+" did not answer: "+err.Error())
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			var e struct{ Error string }
			json.NewDecoder(resp.Body).Decode(&e)
			fail(w, 502, a.nodeNameOf(in.ID)+" refused: "+orDefault(e.Error, resp.Status))
			return
		}
		a.auditLog(c, "site.destroy.device", a.nodeNameOf(in.ID), true)
		// forget it here too, so the holder stops calling it
		a.mu.Lock()
		a.recPut("node", in.ID, a.nodeTombLocked(in.ID), true, "", nil)
		a.mu.Unlock()
		okJSON(w)
	case "self":
		if !strings.EqualFold(strings.TrimSpace(in.Confirm), strings.TrimSpace(siteName)) {
			fail(w, 400, "type the cluster's name to confirm")
			return
		}
		a.auditLog(c, "site.destroy", siteName, true)
		writeJSON(w, 200, map[string]any{"ok": true, "message": "The cluster is destroyed. This device shows a new setup code."})
		go func() {
			time.Sleep(1500 * time.Millisecond)
			a.wipeSite("destroyed by " + c.Name)
		}()
	default:
		fail(w, 400, "unknown step")
	}
}

// hPeerWipe: the relay holder asks this device to forget the site.
func (a *App) hPeerWipe(w http.ResponseWriter, r *http.Request) {
	var in struct{ By string }
	readJSON(w, r, &in)
	from := r.Header.Get("X-AT-From")
	a.mu.Lock()
	holder := a.relayHolder()
	a.mu.Unlock()
	if from == "" || from != holder {
		fail(w, 403, "only the Cluster Master can destroy the cluster")
		return
	}
	okJSON(w)
	go func() {
		time.Sleep(time.Second)
		a.wipeSite("cluster destroyed from " + a.nodeNameOf(from) + " by " + orDefault(in.By, "the master"))
	}()
}

// wipeSite forgets the site and everything that belongs to it on this device: the
// site database, sessions, published folders, transfers, history, notifications and
// the connection settings that only make sense inside the site. The device keeps
// its own name, certificate and port, and shows a new setup code.
func (a *App) wipeSite(why string) {
	vpnDown()
	a.mu.Lock()
	a.leaveLocked()
	a.node.Folders = nil
	a.node.Mode, a.node.UPnP = "direct", true // the install defaults (0.8.8)
	a.node.DDNSDomain, a.node.DDNSProv, a.node.DDNSToken, a.node.DDNSURL, a.node.DDNSUser = "", "", "", "", ""
	a.node.PublicPort = 0
	a.node.Pending = map[string]PendingChange{}
	a.node.WakeMACs = nil
	a.lastHolder = ""
	a.saveNode()
	a.mu.Unlock()
	for _, f := range []string{"jobs.dat", "history.dat", "notes.dat", sessionsFile} {
		os.Remove(filepath.Join(a.dir, f))
		os.Remove(filepath.Join(a.dir, f+".bak")) // 0.8.8: Vault.Save keeps the previous copy
	}
	logf("cluster configuration wiped: %s; restarting", why)
	time.Sleep(500 * time.Millisecond)
	restartSelf() // start clean: nothing of the old site stays in memory
}

func (a *App) nodeNameOf(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n := decode[NodeRec](a.recGet("node", id)); n != nil {
		return n.Name
	}
	if g, ok := a.goneNamesLocked()[id]; ok {
		return goneLabel(g)
	}
	return id
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// ---------- configurations that clash (0.6.5) ----------

var splitSince time.Time // guarded by a.mu

type conflict struct {
	Level string `json:"level"` // warn, bad
	Text  string `json:"text"`
	Fix   string `json:"fix,omitempty"`
}

// conflictsLocked finds configurations that fight each other: another Action Tunnel
// site on the same network (its relay holder competes for the router's ports and the
// VPN port), devices of this site that do not agree on who holds the relay, two
// devices that want the same port opened on the same router, or the same internet
// name. Caller holds a.mu.
func (a *App) conflictsLocked() []conflict {
	out := []conflict{}
	if !a.inSite() {
		return out
	}
	holder := a.relayHolder()
	hrec := decode[NodeRec](a.recGet("node", holder))
	hport := 0
	if hrec != nil {
		hport = hrec.outsidePort()
	}
	// another site on this network
	for _, s := range a.sitesSeen {
		if s.ID == a.node.SiteID || time.Since(s.Seen) > 3*time.Minute {
			continue
		}
		names := []string{}
		clash := []string{}
		for n, p := range s.Ports {
			names = append(names, n)
			if p == hport {
				clash = append(clash, n)
			}
		}
		sort.Strings(names)
		sn := orDefault(s.Name, "another cluster")
		c := conflict{Level: "warn", Text: "Another Action Tunnel cluster, " + sn + ", runs on this network (" + strings.Join(names, ", ") + "). Its Cluster Master competes with " + nameOf(hrec, "this cluster's") + " for the router's VPN port (UDP " + strconv.Itoa(vpnPort) + ").",
			Fix: "If it is an old cluster, open it on those devices and use Settings › Backup and reset › Destroy cluster (or Leave cluster); otherwise have them join this cluster."}
		if len(clash) > 0 {
			c.Level = "bad"
			c.Text += " " + strings.Join(clash, ", ") + " also uses TCP " + strconv.Itoa(hport) + ", the Cluster Master's port: the router can pass it to only one of them."
		}
		if strings.EqualFold(strings.TrimSpace(s.Name), strings.TrimSpace(a.node.SiteName)) {
			c.Text += " It even has the same name as this cluster."
		}
		out = append(out, c)
	}
	// devices that do not agree on the relay holder
	views := map[string][]string{}
	recs := map[string]*NodeRec{}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		recs[rr.ID] = n
		if n.Holder != "" && (rr.ID == a.node.NodeID || a.isOnline(rr.ID)) {
			views[n.Holder] = append(views[n.Holder], n.Name)
		}
	}
	// a split counts only when it lasts: devices that just started or woke settle within a minute
	if len(views) > 1 {
		if splitSince.IsZero() {
			splitSince = time.Now()
		}
	} else {
		splitSince = time.Time{}
	}
	if len(views) > 1 && time.Since(splitSince) > 2*time.Minute {
		parts := []string{}
		for h, who := range views {
			sort.Strings(who)
			parts = append(parts, strings.Join(who, ", ")+" → "+nameOf(recs[h], h))
		}
		sort.Strings(parts)
		out = append(out, conflict{Level: "bad", Text: "Devices do not agree on the Cluster Master (" + strings.Join(parts, "; ") + "). Connections from away may reach the wrong device.",
			Fix: "Usually settles within a minute. If it stays, choose the preferred Cluster Master in Settings › Cluster › Cluster Masters, and check that the devices can reach each other (Network map)."})
	}
	// 0.8.2: a device the router forwards to answers the internet from another address
	splitIDs := make([]string, 0, len(recs))
	for id := range recs {
		splitIDs = append(splitIDs, id)
	}
	sort.Strings(splitIDs)
	for _, id := range splitIDs {
		n := recs[id]
		if id != holder && n.Mode != "direct" {
			continue
		}
		if c := splitPathConflict(n, id == holder); c != nil {
			out = append(out, *c)
		}
	}
	// two devices wanting the same router port, or the same internet name
	ids := make([]string, 0, len(recs))
	for id := range recs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, x := range ids {
		for _, y := range ids[i+1:] {
			nx, ny := recs[x], recs[y]
			forwarded := func(id string, n *NodeRec) bool { return id == holder || n.Mode == "direct" }
			if nx.PublicIP != "" && nx.PublicIP == ny.PublicIP && nx.outsidePort() == ny.outsidePort() && forwarded(x, nx) && forwarded(y, ny) {
				out = append(out, conflict{Level: "bad", Text: nx.Name + " and " + ny.Name + " both want TCP " + strconv.Itoa(nx.outsidePort()) + " opened on the same router.",
					Fix: "Give one of them another Outside port on the router (Settings › Connection on that device)."})
			}
			if nx.DDNS != "" && strings.EqualFold(nx.DDNS, ny.DDNS) {
				out = append(out, conflict{Level: "warn", Text: nx.Name + " and " + ny.Name + " both keep the internet name " + nx.DDNS + " up to date; each overwrites the other.",
					Fix: "The cluster's name belongs in Settings › Cluster › Connection. Clear the device's own internet name on both."})
			}
		}
	}
	return out
}

func nameOf(n *NodeRec, d string) string {
	if n != nil {
		return n.Name
	}
	return d
}
