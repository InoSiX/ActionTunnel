package main

import "fmt"

// ---------- Saying what the Cluster Master pair is doing with an update (after 1.0.10) ----------
//
// updstagger.go updates the Primary and the Secondary one after the other, and the one that
// restarts says goodbye first (departure.go), so the other takes the Cluster Master role at
// once. All of that happened silently. Everything here is read from the two devices' records,
// so every Cluster Node can tell the apps, not only the pair.

// pairNodesLocked: the Primary's and the Secondary's records; nil outside a pair.
func (a *App) pairNodesLocked() (pid, sid string, p, s *NodeRec) {
	pid, sid = a.primaryLocked(), a.secondaryLocked()
	if pid == "" || sid == "" || pid == sid {
		return "", "", nil, nil
	}
	p, s = decode[NodeRec](a.recGet("node", pid)), decode[NodeRec](a.recGet("node", sid))
	if p == nil || s == nil {
		return "", "", nil, nil
	}
	return pid, sid, p, s
}

// pairUpdateLocked: the line the apps show while the pair is between two releases (site JSON
// "pairUpdate"), or nil. "key" changes with each step, so a hidden banner comes back.
func (a *App) pairUpdateLocked() map[string]any {
	pid, sid, p, s := a.pairNodesLocked()
	if p == nil {
		return nil
	}
	say := func(step, text string) map[string]any {
		return map[string]any{"key": step + " " + p.Version + " " + s.Version, "text": "Updating both Cluster Masters. " + text}
	}
	for _, x := range []struct{ one, other *NodeRec }{{p, s}, {s, p}} {
		v := x.one.Updating
		if v == "" || v == x.one.Version {
			continue
		}
		next := ""
		if newerVersion(v, x.other.Version) {
			next = " " + x.other.Name + " installs it next."
		}
		return say("installing "+x.one.Name, fmt.Sprintf("%s is installing %s and restarts; %s holds the Cluster Master role meanwhile.%s", x.one.Name, v, x.other.Name, next))
	}
	for _, x := range []*NodeRec{p, s} {
		if x.UpdWait != "" {
			return say("waiting "+x.Name, x.UpdWait)
		}
	}
	newer, older, olderID := p, s, sid
	switch {
	case newerVersion(s.Version, p.Version):
		newer, older, olderID = s, p, pid
	case !newerVersion(p.Version, s.Version):
		return nil
	}
	when := "by itself, usually within a few minutes"
	if !a.isOnline(olderID) {
		when = "by itself once it is back online"
	}
	return say("next "+older.Name, fmt.Sprintf("%s runs %s. %s still runs %s and installs %s %s.", newer.Name, newer.Version, older.Name, older.Version, newer.Version, when))
}

// pairNoteLocked: said before an update is installed on this device. "" when the other
// Cluster Master does not follow (no pair, or it runs that release already).
func (a *App) pairNoteLocked(latest string) string {
	pid, sid, p, s := a.pairNodesLocked()
	if p == nil {
		return ""
	}
	other := s
	switch a.node.NodeID {
	case pid:
	case sid:
		other = p
	default:
		return ""
	}
	if !newerVersion(latest, other.Version) {
		return ""
	}
	return fmt.Sprintf("Both Cluster Masters update: %s installs %s right after %s. Each hands the Cluster Master role to the other while it restarts.", other.Name, latest, a.node.Name)
}

// pairDoneLocked: the title and the extra sentence of the "Updated" alert on a Cluster Master
// of a pair: what the other one does now, or that both are done.
func (a *App) pairDoneLocked(ver string) (title, more string) {
	pid, sid, p, s := a.pairNodesLocked()
	if p == nil {
		return "", ""
	}
	other := s
	switch a.node.NodeID {
	case pid:
	case sid:
		other = p
	default:
		return "", ""
	}
	switch {
	case other.Version == ver:
		return "Both Cluster Masters now run " + ver, " " + other.Name + " already runs it."
	case newerVersion(ver, other.Version):
		return "", fmt.Sprintf(" %s, the other Cluster Master, still runs %s; it installs %s next, by itself.", other.Name, other.Version, ver)
	}
	return "", ""
}
