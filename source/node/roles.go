package main

import (
	"net/http"
	"sort"
)

// ---------- Cluster Master roles (0.7.4) ----------
//
// The Cluster Master holds the relay and, by default, every service the cluster shares.
// The master can move some of them to the secondary Cluster Master (the second device in
// the relay order) to spread the load, e.g. voice and website downloads on an always-on
// NAS while the router keeps forwarding to the primary. Each role falls back to the
// Cluster Master while the secondary is offline. The relay itself always stays with the
// Cluster Master: it is the device the router forwards to.
//
// Default: everything on the primary (the Cluster Master).

var roleNames = map[string]string{
	"vpn":       "VPN server",
	"chat":      "Chat (IRC)",
	"voice":     "Voice server (Mumble)",
	"storage":   "Cloud storage (rclone)",
	"websites":  "Website downloads",
	"clipboard": "Universal clipboard",
	"addons":    "Addons without a chosen device",
}

// primaryLocked: the first device in the relay order (the Primary Cluster Master, 0.7.6). Caller holds a.mu.
func (a *App) primaryLocked() string {
	for _, id := range a.relayOrderFull() {
		if a.recGet("node", id) != nil {
			return id
		}
	}
	return ""
}

// secondaryLocked: the second device in the relay order. 0.8.6: never a laptop (unless
// the master lets laptops) or a device that missed a Master Recovery; then there is none and
// every role stays with the Cluster Master. Caller holds a.mu.
func (a *App) secondaryLocked() string {
	seen := map[string]bool{}
	n := 0
	for _, id := range a.relayOrderFull() {
		if seen[id] || a.recGet("node", id) == nil {
			continue
		}
		if n > 0 && (!a.masterEligible(id) || a.linkedLocked(id)) {
			return "" // 0.8.6: no laptop (or device behind on recoveries, or away PC) as the secondary
		}
		seen[id] = true
		if n++; n == 2 {
			return id
		}
	}
	return ""
}

// roleHolder: the device that runs a shared service now. Caller holds a.mu.
func (a *App) roleHolder(role string) string {
	h := a.relayHolder()
	if a.settings().SvcRoles[role] != "secondary" {
		return h
	}
	if s := a.secondaryLocked(); s != "" && s != h && a.isOnline(s) {
		return a.ownRole(s)
	}
	return h
}

// rolesJSONLocked: every role, where it is set and who runs it now. Caller holds a.mu.
func (a *App) rolesJSONLocked() []map[string]any {
	st := a.settings()
	keys := make([]string, 0, len(roleNames))
	for k := range roleNames {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []map[string]any{}
	for _, k := range keys {
		on := st.SvcRoles[k]
		if on == "" {
			on = "primary"
		}
		out = append(out, map[string]any{"role": k, "name": roleNames[k], "on": on, "holder": a.roleHolder(k)})
	}
	return out
}

func (a *App) hRoles(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"roles": a.rolesJSONLocked(), "primary": a.relayHolder(), "secondary": a.secondaryLocked()})
}
