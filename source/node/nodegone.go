package main

// ---------- names of removed devices (0.9.2) ----------
//
// A device's record went away whole when it was removed from the cluster (or revoked by a
// Master Recovery), so the places that still pointed at it (a folder sync, an alert, a log
// line) could only show its 16-character ID, which looks like gibberish ("SiX-ROG" became
// "3f9ac0e1b2d4e5f6"). The removal record now keeps the device's name, Master Recovery
// orders already list the names of the devices they revoke, and those places say
// "SiX-ROG (removed)". A removal made before this version kept no name; it shows as
// "Removed device".

import "encoding/json"

// nodeGone is the data of a node's removal record.
type nodeGone struct {
	Name string `json:"name,omitempty"`
}

// nodeTombLocked: the removal record's data for node id (its name while it is still known).
// Caller holds a.mu.
func (a *App) nodeTombLocked(id string) nodeGone {
	if n := decode[NodeRec](a.recGet("node", id)); n != nil && n.Name != "" {
		return nodeGone{n.Name}
	}
	return nodeGone{a.goneNamesLocked()[id]}
}

// goneNamesLocked maps every removed device this cluster knows of to its last name ("" when
// its removal kept none). Caller holds a.mu.
func (a *App) goneNamesLocked() map[string]string {
	out := map[string]string{}
	for _, r := range a.db.Recs {
		if r.Kind != "node" || !r.Del {
			continue
		}
		var g nodeGone
		if len(r.Data) > 0 {
			_ = json.Unmarshal(r.Data, &g)
		}
		if g.Name != "" || out[r.ID] == "" {
			out[r.ID] = g.Name
		}
	}
	if st := a.recov(); st != nil {
		for _, o := range st.Orders {
			if o == nil {
				continue
			}
			for _, n := range o.RevokedNodes {
				if n.ID == "" || a.recGet("node", n.ID) != nil {
					continue // listed again under a key it had next; or set up again since
				}
				if out[n.ID] == "" {
					out[n.ID] = n.Name
				}
			}
		}
	}
	return out
}

// goneLabel: how a removed device is named in messages.
func goneLabel(name string) string {
	if name == "" {
		return "Removed device"
	}
	return name + " (removed)"
}
