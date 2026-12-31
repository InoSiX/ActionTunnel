package main

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

const masterAskEvery = 30 * time.Second

type masterVis struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Online     bool   `json:"online"`
	SeenAgoSec int    `json:"seenAgoSec"`
	Addr       string `json:"addr,omitempty"`
}

// hPeerMasters (GET /api/peer/masters) tells another device in the cluster whether
// this device can currently reach the defined Cluster Master(s), along with the
// address that answered if any.
func (a *App) hPeerMasters(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	masters := a.definedMastersLocked()
	out := make([]masterVis, 0, len(masters))
	for _, id := range masters {
		mv := masterVis{
			ID:     id,
			Name:   a.nodeNameLocked(id),
			Online: a.isOnline(id),
			Addr:   a.addrs[id],
		}
		if t, ok := a.online[id]; ok {
			mv.SeenAgoSec = int(time.Since(t).Seconds())
		} else {
			mv.SeenAgoSec = -1
		}
		out = append(out, mv)
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"masters": out})
}

// askPeersForMasters queries reachable peers on the local network to check whether
// any of them can still see a defined Cluster Master when this device cannot.
func (a *App) askPeersForMasters() {
	a.mu.Lock()
	defined := a.definedMastersLocked()
	if len(defined) == 0 || a.strand.holding() {
		a.mu.Unlock()
		return
	}
	if !a.masterAskAt.IsZero() && time.Since(a.masterAskAt) < masterAskEvery {
		a.mu.Unlock()
		return
	}
	a.masterAskAt = time.Now()
	logNone := !a.masterNoneLogged
	defSet := map[string]bool{}
	for _, id := range defined {
		defSet[id] = true
	}
	peers := []string{}
	for _, id := range a.onlinePeers() {
		if !defSet[id] {
			peers = append(peers, id)
		}
	}
	a.mu.Unlock()

	if len(peers) == 0 {
		if logNone {
			a.mu.Lock()
			a.masterNoneLogged = true
			a.mu.Unlock()
			logf("Cluster Master: none of the defined Cluster Masters is reachable and no other peer is online; keeping direct LAN connections only")
		}
		return
	}

	sawMaster := false
	for _, pid := range peers {
		resp, err := a.peerDoOpt(pid, "GET", "/api/peer/masters", nil, "", 3*time.Second, false)
		if err != nil {
			continue
		}
		var out struct {
			Masters []masterVis `json:"masters"`
		}
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&out)
		resp.Body.Close()
		if decErr != nil {
			continue
		}
		for _, mv := range out.Masters {
			if !defSet[mv.ID] || !mv.Online {
				continue
			}
			sawMaster = true
			a.mu.Lock()
			pName := a.nodeNameLocked(pid)
			mName := a.nodeNameLocked(mv.ID)
			if mv.Addr != "" && a.addrs[mv.ID] == "" {
				a.addrs[mv.ID] = mv.Addr
			}
			a.mu.Unlock()
			logf("master check: %s can still reach %s (addr=%s); probing directly", pName, mName, mv.Addr)
			if err := a.sendBeat(mv.ID, 0); err == nil {
				a.markReach(mv.ID, true)
				logf("master check: %s answered direct probe", mName)
				return
			}
		}
	}

	if !sawMaster && logNone {
		a.mu.Lock()
		a.masterNoneLogged = true
		a.mu.Unlock()
		logf("master check: no reachable device on the local network sees a Cluster Master; keeping direct LAN connections only")
	}
}
