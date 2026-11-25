package main

// ---------- which disk is that? (0.6.8) ----------
//
// qBittorrent tells its free space but not the disk's size. When it saves to a path this
// device cannot see (qBittorrent in Docker, or on another device of the site), the disk
// is found by its free space among the disks every device of the site reports.

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

var siteDiskMatch func(free int64) uint64

type peerDisks struct {
	at    time.Time
	disks []Disk
}

var (
	peerDiskMu    sync.Mutex
	peerDiskCache = map[string]peerDisks{}
)

func (a *App) hPeerDisks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"disks": diskList()})
}

// matchDisk: the size of the disk whose free space is (nearly) free bytes, or 0.
func (a *App) matchDisk(free int64) uint64 {
	if free <= 0 {
		return 0
	}
	near := func(d Disk) bool {
		diff := int64(d.Free) - free
		if diff < 0 {
			diff = -diff
		}
		// free space moves while torrents download: allow 1 % or 2 GB
		return d.Total > uint64(free) && (diff < 2<<30 || float64(diff) < 0.01*float64(free))
	}
	best := func(ds []Disk) uint64 {
		var tot uint64
		bestDiff := int64(-1)
		for _, d := range ds {
			if !near(d) {
				continue
			}
			diff := int64(d.Free) - free
			if diff < 0 {
				diff = -diff
			}
			if bestDiff < 0 || diff < bestDiff {
				bestDiff, tot = diff, d.Total
			}
		}
		return tot
	}
	if t := best(diskList()); t > 0 {
		return t
	}
	for _, id := range a.onlinePeers() {
		peerDiskMu.Lock()
		c, ok := peerDiskCache[id]
		peerDiskMu.Unlock()
		if !ok || time.Since(c.at) > 2*time.Minute {
			resp, err := a.peerDo(id, "GET", "/api/peer/disks", nil, "", 5*time.Second)
			if err != nil {
				continue
			}
			var out struct{ Disks []Disk }
			json.NewDecoder(resp.Body).Decode(&out)
			resp.Body.Close()
			c = peerDisks{time.Now(), out.Disks}
			peerDiskMu.Lock()
			peerDiskCache[id] = c
			peerDiskMu.Unlock()
		}
		if t := best(c.disks); t > 0 {
			return t
		}
	}
	return 0
}
