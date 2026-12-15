package main

// 0.9.2: power buttons for a Synology NAS. DSM 7 runs the package as its own user, which
// may not restart or shut the NAS down, so the NAS never offered "power" and its Power
// buttons tile stayed hidden on Home even when chosen. The NAS now offers restart and
// shut down and carries them out through DSM itself, with the DSM administrator account
// of the Synology NAS addon (Addons), the same way the addon's own buttons do.

import (
	"errors"
	"net"
	"net/url"
	"os"
	"runtime"
	"strings"
)

// dsmPowerOnly: a NAS that must ask DSM to restart or shut it down (not root).
func dsmPowerOnly() bool {
	return runtime.GOOS == "linux" && osName() == "synology" && os.Geteuid() != 0
}

// dsmConnFor picks the Synology addon that manages this NAS: the one whose DSM address is
// this device (an address of its own, its name or localhost), else the only Synology addon.
func dsmConnFor(recs []ConnRec, mine map[string]bool) (ConnRec, bool) {
	var syn []ConnRec
	for _, r := range recs {
		if r.Type != "synology" || r.Settings["url"] == "" {
			continue
		}
		syn = append(syn, r)
		if u, err := url.Parse(normalizeURL(r.Settings["url"])); err == nil && mine[strings.ToLower(u.Hostname())] {
			return r, true
		}
	}
	if len(syn) == 1 {
		return syn[0], true
	}
	return ConnRec{}, false
}

func localNames() map[string]bool {
	m := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	if h, err := os.Hostname(); err == nil {
		h = strings.ToLower(h)
		m[h] = true
		m[h+".local"] = true
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ip, _, err := net.ParseCIDR(a.String()); err == nil {
				m[ip.String()] = true
			}
		}
	}
	return m
}

var errDSMNoAddon = errors.New("DSM lets Action Tunnel restart or shut down this NAS only through a DSM administrator account: add the Synology NAS addon (Addons › Add › Synology NAS) with one, then try again")

// dsmPower restarts or shuts the NAS down through DSM's Web API.
func (a *App) dsmPower(action string) error {
	act := map[string]string{"restart": "reboot", "shutdown": "shutdown"}[action]
	if act == "" {
		return errors.New("DSM can only restart or shut down this NAS")
	}
	a.mu.Lock()
	var recs []ConnRec
	for _, rr := range a.recList("connector") {
		if c := decode[ConnRec](rr); c != nil {
			recs = append(recs, *c)
		}
	}
	a.mu.Unlock()
	r, ok := dsmConnFor(recs, localNames())
	if !ok {
		return errDSMNoAddon
	}
	return newSyno(r.Settings).Action(act, nil, nil)
}
