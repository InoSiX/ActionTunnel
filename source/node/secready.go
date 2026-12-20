package main

import (
	"fmt"
	"strings"
	"time"
)

// ---------- Secondary Cluster Master readiness (0.9.2) ----------
//
// The apps show whether the Secondary Cluster Master (the device that takes over when the
// Cluster Master goes off) could take over right now, and what stands in the way: it is off
// or not answering, runs another version, missed a Master Recovery, counts as a laptop,
// sees another Cluster Master, has no VPN key yet, has settings waiting for a restart, or
// cannot be reached from the internet. Shown under Settings › Connection › The whole cluster
// and in the cluster status of the side menu (site JSON "secReady").

type readyCheck struct {
	Level string `json:"level"` // ok, warn (takes over, with a limit) or bad (cannot take over)
	Text  string `json:"text"`
}

// secondaryReadyLocked: the readiness of the Secondary Cluster Master; nil with one device.
// Caller holds a.mu.
func (a *App) secondaryReadyLocked() map[string]any {
	nodes := a.recList("node")
	if len(nodes) < 2 {
		return nil
	}
	name := func(id string) string {
		if n := decode[NodeRec](a.recGet("node", id)); n != nil && n.Name != "" {
			return n.Name
		}
		return id
	}
	holder := a.relayHolder()
	sec := a.secondaryLocked()
	st := a.settings()
	chosen := ""
	if len(st.RelayOrder) > 1 && a.recGet("node", st.RelayOrder[1]) != nil {
		chosen = st.RelayOrder[1]
	}
	out := map[string]any{"holder": holder, "holderName": name(holder), "chosen": chosen, "t": time.Now().Unix()}
	checks := []readyCheck{}
	add := func(level, text string) { checks = append(checks, readyCheck{level, text}) }

	// the device chosen by hand is not the one that would take over
	if chosen != "" && chosen != sec && !a.masterEligible(chosen) {
		k, why := a.holdBackReasonLocked(chosen, holder)
		if k == "laptop" || k == "epoch" {
			why = strings.Replace(why, "laptops hold the role only when no other device is on", "a laptop is never the Secondary Cluster Master", 1)
			add("bad", name(chosen)+" is chosen as the fallback but cannot be the Secondary: "+why+".")
			if f := holdBackFix[k]; f != "" {
				add("bad", f)
			}
		}
	}
	if sec == "" {
		out["level"] = "bad"
		if len(checks) == 0 {
			add("bad", "No device can take over: the only other devices are laptops (or missed a Master Recovery). Choose a NAS, server or desktop as the fallback Cluster Master.")
		}
		out["checks"] = checks
		return out
	}
	n := decode[NodeRec](a.recGet("node", sec))
	out["id"], out["name"] = sec, name(sec)
	if sec == holder {
		// the primary is off and the secondary holds the role now
		add("ok", name(sec)+" holds the Cluster Master role now, in place of "+name(a.primaryLocked())+".")
		out["holding"] = true
	}

	// 1. on and answering
	switch {
	case sec == a.node.NodeID:
		add("ok", "Online (this device)")
	case !a.isOnline(sec):
		why := "offline"
		if s, gone := a.departedLocked(sec); gone {
			why = s
		} else if t, ok := a.online[sec]; ok {
			why = "offline, last heard from " + time.Since(t).Round(time.Second).String() + " ago"
		}
		if a.notAnswering(sec) {
			why = "not answering calls"
		}
		add("bad", "It is "+why+", so it cannot take over now.")
	default:
		add("ok", "Online and answering")
	}
	if l, t := a.beatCheckLocked(); l != "" { // heartbeat: this device beats with the partner
		add(l, t)
	}

	// 2. version
	if n != nil {
		hv := ""
		if h := decode[NodeRec](a.recGet("node", holder)); h != nil {
			hv = h.Version
		}
		switch {
		case n.Updating != "":
			add("warn", "Installing version "+n.Updating+" right now")
		case n.UpdWait != "":
			add("warn", n.UpdWait)
		case hv != "" && newerVersion(hv, n.Version):
			add("warn", fmt.Sprintf("Runs version %s; the Cluster Master runs %s. Update it so both behave the same after a takeover.", n.Version, hv))
		case n.Version != "":
			add("ok", "Same version as the Cluster Master ("+n.Version+")")
		}
		// 3. Master Recovery (an ineligible device is never the secondary, so this is a confirmation)
		if a.node.Epoch > 0 {
			add("ok", fmt.Sprintf("Has applied Master Recovery %d", a.node.Epoch))
		}
		// 4. it agrees on who holds the role
		if sec != holder && n.Holder != "" && n.Holder != holder && a.isOnline(sec) {
			add("warn", "It sees "+name(n.Holder)+" as the Cluster Master, not "+name(holder)+" (the devices disagree for now; this clears within a minute when the network is healthy).")
		}
		// 5. VPN: the holder serves it with its own key
		if !st.VPNOff && n.VPNPub == "" {
			add("warn", "Has no VPN key yet: phones and PCs on the VPN lose it while this device holds the role. Restarting Action Tunnel on it makes one.")
		}
		// 6. from the internet
		switch {
		case n.DoubleNAT:
			add("warn", "Behind two routers: away from home, phones reach it only if the outer router forwards its ports too.")
		case n.UPnP == "ok" || n.PubPort > 0:
			add("ok", "The router passes its ports in from the internet (UPnP or an outside port)")
		default:
			why := ""
			if n.UPnP != "" {
				why = " (UPnP: " + n.UPnP + ")"
			}
			add("warn", fmt.Sprintf("The router does not pass its ports in%s: away from home, phones reach the cluster through it only if the router forwards port %d (and UDP %d for the VPN) to it too. At home everything works.", why, nodePort(n), vpnPort))
		}
		// 7. settings waiting for a restart
		if len(n.Pending) > 0 {
			add("warn", fmt.Sprintf("%d setting change(s) wait for a restart of %s", len(n.Pending), name(sec)))
		}
	}
	level := "ok"
	for _, c := range checks {
		if c.Level == "bad" {
			level = "bad"
			break
		}
		if c.Level == "warn" {
			level = "warn"
		}
	}
	out["level"], out["checks"] = level, checks
	return out
}

func nodePort(n *NodeRec) int {
	if n.Port > 0 {
		return n.Port
	}
	return 47110
}
