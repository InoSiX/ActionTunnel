package main

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// ---------- relay holder changes ----------

type relayChange struct {
	From, To string
	FromName string
	ToName   string
	Why      string
	T        time.Time
}

// relayChangeJSON is shown by clients as a banner for ten minutes. Caller holds a.mu.
func (a *App) relayChangeJSON() any {
	c := a.relayChg
	if c.To == "" || time.Since(c.T) > 10*time.Minute {
		return nil
	}
	return map[string]any{"from": c.From, "to": c.To, "fromName": c.FromName, "toName": c.ToName, "why": c.Why, "time": c.T.Unix()}
}

// pruneRelayOrderLocked drops a removed device from the relay order, so the order
// the user sees matches the devices that can hold the relay. Caller holds a.mu.
func (a *App) pruneRelayOrderLocked(c *Ctx, id string) {
	st := a.settings()
	if !contains(st.RelayOrder, id) {
		return
	}
	keep := []string{}
	for _, x := range st.RelayOrder {
		if x != id {
			keep = append(keep, x)
		}
	}
	st.RelayOrder = keep
	if err := a.sput(c, "settings", "site", st, false); err != nil {
		logf("relay order not updated after removing %s: %v", id, err)
	}
}

// holderWatch notices when the relay holder moves to another device: because the
// holder went offline, was removed, left, or the relay order was changed. Every
// signed-in user is warned, because phones outside the home network reach the site
// through the holder: they reconnect by themselves, but a port forwarded by hand on
// the router still points at the old device.
func (a *App) holderWatch() {
	time.Sleep(20 * time.Second) // let presence settle after start
	for {
		a.mu.Lock()
		if !a.inSite() {
			a.lastHolder = ""
			a.mu.Unlock()
			time.Sleep(5 * time.Second)
			continue
		}
		h := a.relayHolder()
		prev := a.lastHolder
		// A new holder must hold for 20 seconds before it counts, so a missed sync or a
		// brief network hiccup does not send warnings back and forth.
		if h != a.candHolder {
			a.candHolder, a.candSince = h, time.Now()
		}
		stable := time.Since(a.candSince) >= 20*time.Second
		switch {
		case prev == "" && !stable:
			a.mu.Unlock() // the first reading also waits until presence has settled
			time.Sleep(5 * time.Second)
			continue
		case stable || a.recGet("node", prev) == nil:
			a.lastHolder = h
		default:
			h = prev
		}
		changed := prev != "" && prev != h
		var why, fromName, toName, toIP string
		if changed {
			nameOf := func(id string) string {
				if n := decode[NodeRec](a.recGet("node", id)); n != nil {
					return n.Name
				}
				return "a removed device"
			}
			fromName, toName = nameOf(prev), nameOf(h)
			switch {
			case a.recGet("node", prev) == nil:
				why = fromName + " was removed from the site"
			case a.isSeen(prev) && a.notAnswering(prev):
				why = fromName + " stopped answering"
			case !a.isOnline(prev):
				why = fromName + " went offline"
			default:
				why = "the relay order was changed"
			}
			if n := decode[NodeRec](a.recGet("node", h)); n != nil {
				toIP = firstLANIP(n)
			}
			a.relayChg = relayChange{From: prev, To: h, FromName: fromName, ToName: toName, Why: why, T: time.Now()}
		}
		self := h == a.node.NodeID
		users := []string{}
		if changed && self {
			for _, r := range a.recList("user") {
				if u := decode[UserRec](r); u != nil && u.Status == "active" {
					users = append(users, r.ID)
				}
			}
		}
		mode, upnp := a.node.Mode, a.node.UPnP
		a.mu.Unlock()
		if changed {
			logf("relay holder changed: %s -> %s (%s)", fromName, toName, why)
			select { // the new holder maps the router port now, not in ten minutes
			case a.netKick <- false:
			default:
			}
		}
		// Only the new holder announces it, so each user is warned once.
		if changed && self {
			body := fmt.Sprintf("%s now relays connections for the site, because %s. Phones and PCs outside the home network reconnect through it by themselves and may lose the connection for a moment.", toName, why)
			if mode == "relay" && !upnp {
				body += fmt.Sprintf(" If your router forwards port %d by hand, point that rule at %s", a.node.Port, toName)
				if toIP != "" {
					body += " (" + toIP + ")"
				}
				body += "."
			}
			a.raiseFor(users, "relay_changed", "", "Relay holder changed", body, "warn")
		}
		time.Sleep(5 * time.Second)
	}
}

// resumeWatch notices a sleep or hibernation: the clock jumps. After a wake the
// network adapters come back with new state, so cached peer addresses, port
// mappings and the public address are refreshed at once.
func (a *App) resumeWatch() {
	last := time.Now()
	for {
		time.Sleep(5 * time.Second)
		now := time.Now()
		gap := now.Sub(last)
		last = now
		if gap < 45*time.Second {
			continue
		}
		logf("woke up after %s; refreshing addresses and connections", gap.Round(time.Second))
		a.mu.Lock()
		a.addrs = map[string]string{}
		a.unreach = map[string]time.Time{}
		a.mu.Unlock()
		go func() {
			// adapters may need a few seconds for an address after resume
			for i := 0; i < 6; i++ {
				time.Sleep(5 * time.Second)
				select {
				case a.syncNow <- struct{}{}:
				default:
				}
			}
			select {
			case a.netKick <- false:
			default:
			}
		}()
	}
}

// notAnsweringHint explains why a device is seen but cannot be reached.
func (a *App) notAnsweringHint(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.isSeen(id) {
		return ""
	}
	n := decode[NodeRec](a.recGet("node", id))
	if n == nil {
		return ""
	}
	hint := fmt.Sprintf(". %s is sending signs of life but does not accept connections on port %d", n.Name, n.Port)
	if strings.Contains(strings.ToLower(n.OS), "windows") {
		hint += ". On that PC, check that Windows treats the network as Private (Settings > Network & internet > your network > Private), and that no other firewall blocks Action Tunnel"
	}
	return hint
}

// firstLANIP is used in messages. Caller holds a.mu.
func firstLANIP(n *NodeRec) string {
	for _, x := range n.Nets {
		if ip := net.ParseIP(x.IP); ip != nil && ip.IsPrivate() {
			return x.IP
		}
	}
	return ""
}
