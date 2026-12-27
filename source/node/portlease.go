package main

// Port leases: the outside ports a device got on the router are its own from then on. It
// remembers them, asks for the same ones first, and announces them, so that the other
// devices do not take them while it is off or the router has forgotten them.

func (a *App) leasesLocked() []int {
	out := []int{}
	for _, p := range []int{a.node.LeasePort, a.node.LeaseWeb} {
		if p > 0 {
			out = append(out, p)
		}
	}
	return out
}

// leasedByOthersLocked: the outside ports other devices hold. When two ended up with the
// same one, the lower device id keeps it.
func (a *App) leasedByOthersLocked() map[int]bool {
	mine := map[int]bool{}
	for _, p := range a.leasesLocked() {
		mine[p] = true
	}
	out := map[int]bool{}
	for _, r := range a.recList("node") {
		if r.ID == a.node.NodeID {
			continue
		}
		n := decode[NodeRec](r)
		if n == nil || !a.atHomeLocked(n) {
			continue // behind another router
		}
		for _, p := range n.Leases {
			if !mine[p] || r.ID < a.node.NodeID {
				out[p] = true
			}
		}
	}
	return out
}

// keepLease saves the outside port just mapped as this device's own (slot: LeasePort or
// LeaseWeb) and tells the other devices.
func (a *App) keepLease(slot *int, port int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if *slot == port {
		return
	}
	*slot = port
	a.saveNode()
	a.publishSelfLocked()
}
