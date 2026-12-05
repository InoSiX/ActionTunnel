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
func (a *App) noteInstall(c *Ctx, hw string) {
	if v, ok := installNoted.Load(c.Dev); ok && v.(string) == hw {
		return
	}
	installNoted.Store(c.Dev, hw)
	if c.Sess == nil || c.Sess.Priv == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	d := decode[DeviceRec](a.recGet("device", c.Dev))
	if d == nil || d.Revoked || d.Kind != "android" || (d.HW != "" && d.HW != hw) {
		return
	}
	if d.HW == "" {
		d.HW = hw
		if a.sput(c, "device", c.Dev, d, false) != nil {
			return // signing device entries needs devices.pair; an owner without it keeps the entry as it is
		}
	}
	a.replaceInstallLocked(c.Dev, hw, c.Name, c.Sess.Priv)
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
		k := strings.ToLower(d.Owner) + "|" + strings.ToLower(strings.TrimSpace(d.Name))
		groups[k] = append(groups[k], e)
	}
	out := map[string]string{}
	for _, g := range groups {
		best := ""
		var bestAt int64
		for _, e := range g {
			if e.d.HW != "" && newest[e.d.HW].id == e.id && (best == "" || e.d.Created > bestAt) {
				best, bestAt = e.id, e.d.Created
			}
		}
		for _, e := range g {
			if e.d.HW != "" {
				if n := newest[e.d.HW]; n.id != e.id {
					out[e.id] = n.id
				}
			} else if best != "" && !phoneOnline(e.id) {
				out[e.id] = best
			}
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
