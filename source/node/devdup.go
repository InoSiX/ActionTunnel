package main

// ---------- one entry per phone app (0.8.3) ----------
//
// Pairing used to add a new entry every time. A phone whose app was installed again (a
// reinstall wipes the app's pairing) left its old entry behind, "not seen lately", for
// good, and test builds made it worse. The app now sends an install ID: a hash of the ID
// Android gives the app's signing key on this phone, and the app's package. It stays the
// same when the same app is installed again, and differs for a second app beside it (a
// test build next to the real one), so:
//
//   - pairing again with the same install ID replaces the old entry;
//   - a phone paired before 0.8.3 reports its install ID on every call (X-AT-HW); its
//     entry learns it once, and other entries of the same install go;
//   - entries from before 0.8.3 that never report one (the app is gone) are marked as old
//     copies of the phone with the same name and owner that does, hidden on Home, and
//     removed together with POST /api/devices/prune.

import (
	"crypto/ed25519"
	"fmt"
	"regexp"
	"net/http"
	"strings"
	"sync"
	"time"
)

var installNoted sync.Map // device ID -> install ID this device has already checked

// hwID accepts the install ID the app sends: 16 to 64 hex characters.
func hwID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 16 || len(s) > 64 {
		return ""
	}
	for _, ch := range s {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return ""
		}
	}
	return s
}

// dropDeviceLocked deletes a phone's entry and ends its sessions. Files still waiting for
// it are handed to repl, the entry that replaces it (best effort: that needs a signer who
// may send files). Caller holds a.mu.
func (a *App) dropDeviceLocked(old, repl, signer string, key ed25519.PrivateKey) error {
	if err := a.recPut("device", old, struct{}{}, true, signer, key); err != nil {
		return err
	}
	for k, s := range a.sessions {
		if s.Device == old {
			a.noteSessionEnd(s, "the phone's entry was replaced or removed")
			delete(a.sessions, k)
		}
	}
	phoneSeen.Delete(old)
	phoneMetrics.Delete(old)
	if repl != "" {
		for _, rr := range a.recList("inbox") {
			if x := decode[InboxRec](rr); x != nil && x.Device == old {
				x.Device = repl
				_ = a.recPut("inbox", rr.ID, x, false, signer, key)
			}
		}
	}
	return nil
}

// replaceInstallLocked removes every other entry of app install hw; keep is its entry now.
// Caller holds a.mu.
func (a *App) replaceInstallLocked(keep, hw, signer string, key ed25519.PrivateKey) int {
	n := 0
	for _, rr := range a.recList("device") {
		if rr.ID == keep {
			continue
		}
		if d := decode[DeviceRec](rr); d != nil && d.HW == hw && a.dropDeviceLocked(rr.ID, keep, signer, key) == nil {
			logf("removed the old entry %s of a phone app that was paired again", rr.ID)
			n++
		}
	}
	return n
}

// noteInstall: a phone tells which app install it is (X-AT-HW). An entry from before 0.8.3
// learns it, and older entries of the same install go. Checked once per phone per run.
// 0.9.2: phone is the phone's DRM ID (X-AT-Phone), learnt the same way.
func (a *App) noteInstall(c *Ctx, hw, phone string) {
	if v, ok := installNoted.Load(c.Dev); ok && v.(string) == hw+"|"+phone {
		return
	}
	installNoted.Store(c.Dev, hw+"|"+phone)
	if c.Sess == nil || c.Sess.Priv == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	d := decode[DeviceRec](a.recGet("device", c.Dev))
	if d == nil || d.Revoked || d.Kind != "android" || (d.HW != "" && d.HW != hw) {
		return
	}
	if d.HW == "" || (phone != "" && d.Phone == "") {
		d.HW = hw
		if phone != "" && d.Phone == "" {
			d.Phone = phone
		}
		if a.sput(c, "device", c.Dev, d, false) != nil {
			return // signing device entries needs devices.pair; an owner without it keeps the entry as it is
		}
	}
	a.replaceInstallLocked(c.Dev, hw, c.Name, c.Sess.Priv)
}

// ---------- one entry per phone (0.9.2) ----------
//
// The install ID changes when the app is signed with another key (a test or older build, a
// build made on another PC) because Android gives each signing key its own ID, so phones
// still got a second entry when another build was installed. A phone is now known by its
// owner (the account that paired it) and its name, as the user suggested, together with
// whether it is the test build (which installs beside the released app and keeps its own
// entry). Pairing again replaces every entry of the same phone. Where the app can read the
// phone's DRM ID it sends a hash of it too: a different ID means a different phone even when
// the names match, the same ID the same phone even when the name was changed. A second phone
// with the same name and owner that is in use keeps its entry, and the new one gets "(2)".

var nameSuffixRe = regexp.MustCompile(`\s+\(\d+\)$`)

// phoneKey: a phone's name and owner as compared, without a "(2)" added here.
func phoneKey(d *DeviceRec) string {
	return strings.ToLower(strings.TrimSpace(d.Owner)) + "|" + strings.ToLower(nameSuffixRe.ReplaceAllString(strings.TrimSpace(d.Name), "")) + "|" + map[bool]string{true: "test"}[d.Test]
}

// samePhoneLocked lists the entries that n (about to be stored) replaces, and the name n
// gets. Caller holds a.mu.
func (a *App) samePhoneLocked(n *DeviceRec) ([]string, string) {
	key := phoneKey(n)
	same, used := []string{}, map[string]bool{}
	for _, rr := range a.recList("device") {
		d := decode[DeviceRec](rr)
		if d == nil || d.Kind != "android" {
			continue
		}
		switch {
		case n.HW != "" && d.HW == n.HW: // the same app install (0.8.3)
		case d.Test != n.Test || !strings.EqualFold(strings.TrimSpace(d.Owner), strings.TrimSpace(n.Owner)):
			continue
		case n.Phone != "" && d.Phone == n.Phone: // the same phone, renamed perhaps
		case phoneKey(d) != key:
			continue
		case n.Phone != "" && d.Phone != "": // same name, another phone
			used[strings.ToLower(strings.TrimSpace(d.Name))] = true
			continue
		case phoneOnline(rr.ID) && !a.devRevoked(rr.ID, d):
			// in use right now, so not an app that was just removed: another phone
			used[strings.ToLower(strings.TrimSpace(d.Name))] = true
			continue
		}
		same = append(same, rr.ID)
	}
	name := n.Name
	if len(used) > 0 {
		base := nameSuffixRe.ReplaceAllString(strings.TrimSpace(n.Name), "")
		for i := 2; used[strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
	}
	return same, name
}

// phoneOnline: the phone called this device in the last two minutes.
func phoneOnline(id string) bool {
	if v, ok := phoneSeen.Load(id); ok && time.Since(time.Unix(v.(phoneInfo).At, 0)) < 2*time.Minute {
		return true
	}
	return false
}

// staleDevicesLocked maps each phone entry that looks left behind to the entry that took
// its place: an older entry of the same app install, or an entry from before 0.8.3 (no
// install ID) of a phone with the same name and owner whose app now reports one. Caller
// holds a.mu.
func (a *App) staleDevicesLocked() map[string]string {
	type ent struct {
		id string
		d  *DeviceRec
	}
	newest := map[string]ent{} // install ID -> its newest entry
	groups := map[string][]ent{}
	for _, rr := range a.recList("device") {
		d := decode[DeviceRec](rr)
		if d == nil || d.Revoked || d.Kind != "android" {
			continue
		}
		e := ent{rr.ID, d}
		if d.HW != "" {
			if cur, ok := newest[d.HW]; !ok || d.Created > cur.d.Created {
				newest[d.HW] = e
			}
		}
		// 0.9.2: the same phone (name and owner), whatever build paired it; a "(2)" given to a
		// second phone of the same name keeps it apart here
		k := strings.ToLower(strings.TrimSpace(d.Owner)) + "|" + strings.ToLower(strings.TrimSpace(d.Name)) + "|" + map[bool]string{true: "test"}[d.Test]
		groups[k] = append(groups[k], e)
	}
	out := map[string]string{}
	for _, g := range groups {
		// the entry the phone uses now: the one heard from last, else the newest
		best := ""
		var bestAt, bestSeen int64
		for _, e := range g {
			seen := int64(0)
			if v, ok := phoneSeen.Load(e.id); ok {
				seen = v.(phoneInfo).At
			}
			if best == "" || seen > bestSeen || (seen == bestSeen && e.d.Created > bestAt) {
				best, bestAt, bestSeen = e.id, e.d.Created, seen
			}
		}
		for _, e := range g {
			if e.d.HW != "" {
				if n := newest[e.d.HW]; n.id != e.id {
					out[e.id] = n.id
					continue
				}
			}
			// another phone with the same name: a different DRM ID, or in use right now
			b := decode[DeviceRec](a.recGet("device", best))
			if e.id == best || phoneOnline(e.id) || (b != nil && b.Phone != "" && e.d.Phone != "" && b.Phone != e.d.Phone) {
				continue
			}
			out[e.id] = best
		}
	}
	return out
}

// POST /api/devices/prune: remove every old copy of a phone (see staleDevicesLocked).
func (a *App) hDevicePrune(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.U.can("devices.pair", a.node.NodeID) {
		fail(w, 403, "no permission")
		return
	}
	if c.Sess == nil || c.Sess.Priv == nil {
		fail(w, 400, "sign in again on this device to make this change")
		return
	}
	a.mu.Lock()
	n := 0
	names := []string{}
	for old, repl := range a.staleDevicesLocked() {
		d := decode[DeviceRec](a.recGet("device", old))
		if a.dropDeviceLocked(old, repl, c.Name, c.Sess.Priv) == nil {
			n++
			if d != nil {
				names = append(names, d.Name)
			}
		}
	}
	a.mu.Unlock()
	if n > 0 {
		go a.auditLog(c, "device.prune", strings.Join(names, ", "), true)
		select {
		case a.syncNow <- struct{}{}:
		default:
		}
	}
	writeJSON(w, 200, map[string]any{"removed": n})
}
