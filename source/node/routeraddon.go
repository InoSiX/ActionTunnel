package main

// ---------- shared by the Netgear and TP-Link router addons ----------
//
// Both are experimental: written from the behaviour community projects describe and tested
// against simulated routers only. That is why they carry extra warnings (a word typed before
// anything that can cut the network off) and diagnostics a user can send back (routerdiag.go).

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// routerLoginWait: a refused sign-in is not tried again for this long, so a wrong password
// (the addon page asks every few seconds) cannot lock the router's sign-in.
const routerLoginWait = 2 * time.Minute

type routerBackoff struct {
	until time.Time
	err   error
}

func (b *routerBackoff) failed(err error) error {
	b.until, b.err = time.Now().Add(routerLoginWait), err
	return err
}

func (b *routerBackoff) wait() error {
	if b.err != nil && time.Now().Before(b.until) {
		return fmt.Errorf("%v (not trying again for a moment, so the router does not lock sign-in: Refresh tries now)", b.err)
	}
	return nil
}

func (b *routerBackoff) clear() { b.err = nil }

// routerClient is one device on the router's list.
type routerClient struct {
	Name, IP, MAC, Conn string
	WiFi, Blocked       bool
}

// macKey: a MAC in one form (AA:BB:CC:DD:EE:FF), "" when it is not one.
func macKey(s string) string {
	h, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(h) != 6 {
		return ""
	}
	return strings.ToUpper(h.String())
}

// routerOwnMACs: the network adapters of the device that runs the addon.
var routerOwnMACs = func() map[string]bool {
	out := map[string]bool{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if k := macKey(i.HardwareAddr.String()); k != "" {
			out[k] = true
		}
	}
	return out
}

// confirmWords: actions that can cut the network or a device off only run when this word was
// typed. Checked here, on the device that talks to the router, so no screen or rule skips it.
var confirmWords = map[string]string{"reboot": "REBOOT", "block": "BLOCK", "wifiOff": "OFF"}

func checkConfirm(action string, args map[string]string) error {
	w := confirmWords[action]
	if w != "" && !strings.EqualFold(strings.TrimSpace(args["confirm"]), w) {
		return fmt.Errorf("type %s to confirm: nothing was changed", w)
	}
	return nil
}

func dangerAction(id, label, warning string) map[string]any {
	a := map[string]any{"id": id, "label": label, "confirm": warning, "danger": true}
	if w := confirmWords[id]; w != "" {
		a["fields"] = []map[string]any{{"key": "confirm", "label": "Type " + w + " to confirm", "type": "text"}}
	}
	return a
}

// blockTarget checks the one device a block is asked for, and refuses the addon's own host.
func blockTarget(items []string) (string, error) {
	if len(items) != 1 {
		return "", errors.New("pick one device")
	}
	k := macKey(items[0])
	if k == "" {
		return "", errors.New("that device has no usable MAC address")
	}
	if routerOwnMACs()[k] {
		return "", errors.New("this is the device that runs the addon: blocking it would cut Action Tunnel off from the router, so it is refused")
	}
	return k, nil
}

func clientRows(cl []routerClient) (items []map[string]any, columns []map[string]any) {
	sort.Slice(cl, func(i, j int) bool { return strings.ToLower(cl[i].Name) < strings.ToLower(cl[j].Name) })
	own := routerOwnMACs()
	for _, c := range cl {
		name := c.Name
		if name == "" {
			name = c.MAC
		}
		state, actions := "Online", []string{"block"}
		if c.Blocked {
			state, actions = "Blocked", []string{"unblock"}
		} else if own[c.MAC] {
			actions = []string{}
		}
		items = append(items, map[string]any{"id": c.MAC, "actions": actions,
			"raw":   map[string]any{"online": !c.Blocked},
			"cells": map[string]any{"name": name, "ip": c.IP, "mac": c.MAC, "conn": c.Conn, "state": state}})
	}
	if items == nil {
		items = []map[string]any{}
	}
	columns = []map[string]any{{"key": "name", "label": "Device"}, {"key": "ip", "label": "IP address"}, {"key": "mac", "label": "MAC"}, {"key": "conn", "label": "Connection"}, {"key": "state", "label": "State"}}
	return items, columns
}

// joined: devices that appeared since the last look, for the addon's rules.
func joined(prev map[string]bool, cl []routerClient) (map[string]bool, []connEvent) {
	now := map[string]bool{}
	ev := []connEvent{}
	for _, c := range cl {
		if c.Blocked {
			continue
		}
		now[c.MAC] = true
		noteRouterClient(c.MAC, c.IP, c.Name)
		if prev != nil && !prev[c.MAC] {
			n := c.Name
			if n == "" {
				n = c.MAC
			}
			ev = append(ev, connEvent{Type: "joined", Name: n, Detail: c.MAC})
		}
	}
	return now, ev
}

func pctTile(v float64) string { return strconv.Itoa(int(v+0.5)) + "%" }
