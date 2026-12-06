package main

import "sync"

// ---------- 0.8.6: portable devices stay out of the Cluster Master roles ----------
//
// Laptops are the devices most often lost or stolen. A stolen laptop that holds the relay,
// the VPN server or a secondary role is a stolen copy of the cluster's front door, so a
// laptop holds them only when no stationary device (NAS, Pi, desktop) is on, unless the
// master lets laptops be the Cluster Master (Settings › Connection › The whole cluster).
// A device counts as a laptop when it is marked as one (Settings › Connection) or when its
// firmware says it is portable (the SMBIOS chassis type: laptop, notebook, tablet,
// convertible and the like).

// portableChassis: the SMBIOS chassis types of portable computers.
func portableChassis(t int) bool {
	switch t & 0x7f {
	case 8, 9, 10, 11, 14, 30, 31, 32:
		// portable, laptop, notebook, hand held, sub notebook, tablet, convertible, detachable
		return true
	}
	return false
}

// smbiosChassis finds the chassis type (structure type 3, byte 5) in a raw SMBIOS table. 0: none.
func smbiosChassis(t []byte) int {
	for i := 0; i+4 <= len(t); {
		typ, ln := t[i], int(t[i+1])
		if ln < 4 || i+ln > len(t) {
			return 0
		}
		if typ == 3 && ln > 5 {
			return int(t[i+5])
		}
		if typ == 127 { // end of table
			return 0
		}
		// the strings after the formatted part end with two zero bytes
		j := i + ln
		for j+1 < len(t) && !(t[j] == 0 && t[j+1] == 0) {
			j++
		}
		i = j + 2
	}
	return 0
}

var portableOnce = sync.OnceValue(detectPortable)

// isPortable: this device's firmware says it is a laptop or tablet (read once).
func isPortable() bool { return portableOnce() }

// laptopNode: the device is a laptop, by its device type (0.8.7), or for a device that does
// not publish one, marked by hand or by its firmware. Caller holds a.mu.
func (a *App) laptopNode(id string) bool {
	return a.nodeType(id) == "laptop"
}

// ---------- 0.8.7: device type ----------
//
// Each device has a type: NAS, server, desktop or laptop. It is detected (a Synology is a NAS;
// a portable chassis with a battery is a laptop; anything else a desktop) unless it was set by
// hand in Settings › Connection, which always wins. Laptops stay out of the Cluster Master
// roles; among the devices not placed in the relay order by hand, a NAS or server comes first.

var deviceTypes = map[string]string{"nas": "NAS", "server": "Server", "desktop": "Desktop", "laptop": "Laptop"}

// autoDeviceType: the type this device detects for itself.
func autoDeviceType(laptopMark bool) string {
	switch {
	case osName() == "synology":
		return "nas"
	case laptopMark || isPortable():
		return "laptop"
	}
	return "desktop"
}

// selfTypeLocked: this device's type, and whether it was set by hand. Caller holds a.mu.
func (a *App) selfTypeLocked() (string, bool) {
	if _, ok := deviceTypes[a.node.DeviceType]; ok {
		return a.node.DeviceType, true
	}
	return autoDeviceType(a.node.Laptop), false
}

// nodeType: a device's type; for a device before 0.8.7, from its laptop flags. Caller holds a.mu.
func (a *App) nodeType(id string) string {
	if id == a.node.NodeID {
		t, _ := a.selfTypeLocked()
		return t
	}
	n := decode[NodeRec](a.recGet("node", id))
	switch {
	case n == nil:
		return ""
	case deviceTypes[n.Type] != "":
		return n.Type
	case n.Laptop || n.Portable:
		return "laptop"
	case n.OS == "synology":
		return "nas"
	}
	return "desktop"
}

// typeRank: always-on devices first. Caller holds a.mu.
func (a *App) typeRank(id string) int {
	switch a.nodeType(id) {
	case "nas", "server":
		return 0
	case "laptop":
		return 2
	}
	return 1
}

// masterEligible: the device may hold the relay or a Cluster Master role in the usual order:
// it is not a laptop (or the master lets laptops), and it has applied every Master Recovery
// this device has. Others come last, so they take over only when nobody else is on (and a
// device that missed a recovery never wins over this one, which is always online to itself).
// Caller holds a.mu.
func (a *App) masterEligible(id string) bool {
	if id != a.node.NodeID {
		n := decode[NodeRec](a.recGet("node", id))
		if n == nil || n.Epoch < a.node.Epoch {
			return false
		}
	}
	return a.settings().LaptopMaster || !a.laptopNode(id)
}
