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

// nodeRoleRankLocked returns priority for port lease conflicts: Primary (2) > Secondary (1) > regular node (0).
func (a *App) nodeRoleRankLocked(id string) int {
	switch id {
	case a.primaryLocked(), a.relayHolder():
		if id != "" {
			return 2
		}
	case a.secondaryLocked():
		if id != "" {
			return 1
		}
	}
	return 0
}

// leasedByOthersLocked: the outside ports other devices hold. When two ended up with the
// same one, Primary beats Secondary, Secondary beats regular nodes, and otherwise the
// lower device id keeps it.
func (a *App) leasedByOthersLocked() map[int]bool {
	mine := map[int]bool{}
	for _, p := range a.leasesLocked() {
		mine[p] = true
	}
	myRank := a.nodeRoleRankLocked(a.node.NodeID)
	out := map[int]bool{}
	for _, r := range a.recList("node") {
		if r.ID == a.node.NodeID {
			continue
		}
		n := decode[NodeRec](r)
		if n == nil || !a.atHomeLocked(n) {
			continue // behind another router
		}
		otherRank := a.nodeRoleRankLocked(r.ID)
		for _, p := range n.Leases {
			if !mine[p] || otherRank > myRank || (otherRank == myRank && r.ID < a.node.NodeID) {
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
