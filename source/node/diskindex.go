package main

// ---------- whole-disk index (0.9.1) ----------
//
// Every device measures its whole disks once, and again when someone looks at a measurement
// more than a day old; only while it is quiet: the read runs
// at the lowest priority, waits while the processor is busy and stops after two busy
// minutes (to be tried again later). What it keeps is folders only, each with its total
// size and file count (folders under 1 MB are counted in their parent), so it stays small.
//
// The Primary Cluster Master, and the Secondary when one is chosen by hand in the relay
// order (not when it is picked automatically), keep a copy of every device's disk index, so
// administrators can see what fills a disk while that device is asleep or offline. Those
// copies are information only: nothing can be deleted from them. Other devices keep none,
// and a device that stops being the Primary or Secondary drops its copies.
//
// GET /api/peer/diskindex?since=   this device's disk index (gzip JSON), for the keepers.

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DiskDir struct {
	P string `json:"p"` // below the volume root, "/"-separated; "" is the root
	S int64  `json:"s"` // bytes on disk, everything below
	F int64  `json:"f"` // files, everything below
	M int64  `json:"m,omitempty"`
}

type DiskVol struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Label   string    `json:"label,omitempty"`
	Total   uint64    `json:"total"`
	Free    uint64    `json:"free"`
	Partial bool      `json:"partial,omitempty"`
	Dirs    []DiskDir `json:"dirs"`
}

type DiskIndex struct {
	Node string    `json:"node"`
	At   int64     `json:"at"`
	Sep  string    `json:"sep"`
	Vols []DiskVol `json:"vols"`
}

var diskIdx = struct {
	sync.Mutex
	own    *DiskIndex
	copies map[string]*DiskIndex
}{copies: map[string]*DiskIndex{}}

const (
	diskKeepMin  = 1 << 20 // folders smaller than this are counted in their parent
	diskKeepMax  = 300000  // folders kept per volume at most (the biggest)
	maxDiskIndex = 256 << 20
)

// scanVolume measures one volume, staying on it (other disks mounted inside are their own
// volumes; kernel file systems and links are skipped).
func scanVolume(root string, gate func() bool) (dirs []DiskDir, partial, aborted bool) {
	rfi, err := os.Stat(root)
	if err != nil {
		return nil, false, false
	}
	rdev := devOf(rfi)
	seen := map[fileID]bool{}
	var walk func(abs, rel string, mod int64) (int64, int64)
	walk = func(abs, rel string, mod int64) (size, files int64) {
		ents, err := os.ReadDir(abs)
		if err != nil {
			partial = true
		}
		for _, e := range ents {
			if aborted {
				return
			}
			if !gate() {
				aborted = true
				return
			}
			fi, err := e.Info()
			if err != nil || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice) != 0 {
				continue
			}
			cabs := filepath.Join(abs, e.Name())
			if fi.IsDir() {
				if devOf(fi) != rdev || virtualFS(cabs) {
					continue
				}
				crel := e.Name()
				if rel != "" {
					crel = rel + "/" + e.Name()
				}
				s, f := walk(cabs, crel, fi.ModTime().Unix())
				size += s
				files += f
				continue
			}
			disk, id, multi := statExtra(fi)
			if multi {
				if seen[id] {
					disk = 0
				}
				seen[id] = true
			}
			size += disk
			files++
		}
		if rel == "" || size >= diskKeepMin {
			dirs = append(dirs, DiskDir{P: rel, S: size, F: files, M: mod})
		}
		return
	}
	walk(root, "", rfi.ModTime().Unix())
	if len(dirs) > diskKeepMax {
		// the biggest: a folder is never smaller than one inside it, so parents stay
		sort.Slice(dirs, func(i, j int) bool { return dirs[i].S > dirs[j].S })
		dirs = dirs[:diskKeepMax]
		partial = true
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].P < dirs[j].P })
	return
}

// buildDiskIndex measures every disk of this device; nil when it stopped for a busy device.
func (a *App) buildDiskIndex() *DiskIndex {
	a.mu.Lock()
	id := a.node.NodeID
	a.mu.Unlock()
	ix := &DiskIndex{Node: id, Sep: string(filepath.Separator)}
	gate := idleGate(a.cpuIdle, 2000)
	stopped := false
	runLowPriority(func() {
		for _, d := range diskList() {
			root := d.Name
			if runtime.GOOS == "windows" {
				root += `\`
			}
			dirs, partial, aborted := scanVolume(root, gate)
			if aborted {
				stopped = true
				return
			}
			ix.Vols = append(ix.Vols, DiskVol{Name: d.Name, Path: root, Label: d.Label, Total: d.Total, Free: d.Free, Partial: partial, Dirs: dirs})
		}
	})
	if stopped {
		return nil
	}
	ix.At = time.Now().Unix()
	return ix
}

// diskKeepersLocked: the devices that keep copies: the Primary Cluster Master, and the
// Secondary only when it was chosen by hand. Caller holds a.mu.
func (a *App) diskKeepersLocked() []string {
	out := []string{}
	if p := a.primaryLocked(); p != "" {
		out = append(out, p)
	}
	if mh := a.masterHostsLocked(); len(mh) == 2 && mh[1] == a.secondaryLocked() && !contains(out, mh[1]) {
		out = append(out, mh[1])
	}
	return out
}

func (a *App) diskIndexLoop() {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if ents, err := os.ReadDir(a.dir); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), "diskindex-") {
				var ix DiskIndex
				if a.vault.Load(e.Name(), &ix) == nil && ix.Node != "" {
					diskIdx.Lock()
					if ix.Node == self {
						diskIdx.own = &ix
					} else {
						diskIdx.copies[ix.Node] = &ix
					}
					diskIdx.Unlock()
				}
			}
		}
	}
	time.Sleep(10 * time.Minute) // never while the device is starting up
	var tried time.Time
	asked := false // someone looked at an old measurement
	for {
		if a.inSite() {
			diskIdx.Lock()
			own := diskIdx.own
			diskIdx.Unlock()
			if (own == nil || asked) && time.Since(tried) > 30*time.Minute && a.cpuIdle() {
				tried = time.Now()
				if ix := a.buildDiskIndex(); ix != nil {
					asked = false
					diskIdx.Lock()
					diskIdx.own = ix
					diskIdx.Unlock()
					a.vault.Save("diskindex-"+ix.Node+".dat", ix)
				}
			}
			a.mu.Lock()
			keeper := contains(a.diskKeepersLocked(), a.node.NodeID)
			a.mu.Unlock()
			if keeper {
				for _, p := range a.onlinePeers() {
					if !a.linked(p) {
						a.fetchDiskIndex(p)
					}
				}
			} else {
				a.dropDiskCopies()
			}
		}
		select {
		case <-time.After(10 * time.Minute):
		case <-diskRemeasure:
			asked = true
		}
	}
}

// diskRemeasure: an old measurement was looked at.
var diskRemeasure = make(chan struct{}, 1)

func (a *App) fetchDiskIndex(id string) {
	diskIdx.Lock()
	since := int64(0)
	if ix := diskIdx.copies[id]; ix != nil {
		since = ix.At
	}
	diskIdx.Unlock()
	resp, err := a.peerDo(id, "GET", "/api/peer/diskindex?since="+strconv.FormatInt(since, 10), nil, "", 2*time.Minute)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return
	}
	defer gz.Close()
	var ix DiskIndex
	if json.NewDecoder(io.LimitReader(gz, maxDiskIndex)).Decode(&ix) != nil || ix.Node != id {
		return
	}
	diskIdx.Lock()
	diskIdx.copies[id] = &ix
	diskIdx.Unlock()
	a.vault.Save("diskindex-"+id+".dat", &ix)
}

// dropDiskCopies: this device no longer keeps other devices' disk indexes.
func (a *App) dropDiskCopies() {
	diskIdx.Lock()
	ids := []string{}
	for id := range diskIdx.copies {
		ids = append(ids, id)
	}
	diskIdx.copies = map[string]*DiskIndex{}
	diskIdx.Unlock()
	for _, id := range ids {
		os.Remove(filepath.Join(a.dir, "diskindex-"+id+".dat"))
	}
}

func (a *App) hPeerDiskIndex(w http.ResponseWriter, r *http.Request) {
	diskIdx.Lock()
	ix := diskIdx.own
	diskIdx.Unlock()
	if since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64); ix == nil || since >= ix.At {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	gz := gzip.NewWriter(w)
	json.NewEncoder(gz).Encode(ix)
	gz.Close()
}

// ---------- answering from an index ----------

func (ix *DiskIndex) norm(p string) string {
	if ix.Sep == `\` {
		return strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	}
	return p
}

// volumesJSON: the volumes as /api/disk/usage lists them.
func (ix *DiskIndex) volumesJSON() []map[string]any {
	vols := []map[string]any{}
	for _, v := range ix.Vols {
		vols = append(vols, map[string]any{"name": v.Name, "path": v.Path, "label": v.Label, "total": v.Total, "free": v.Free})
	}
	return vols
}

// usage: the folders in p by size, and one item for the files and small folders not kept
// one by one. parent is "" at a volume's root.
func (ix *DiskIndex) usage(p string) (res *usageResult, parent string, ok bool) {
	sep := ix.Sep
	np := strings.TrimRight(ix.norm(p), sep)
	var vol *DiskVol
	best := -1
	for i := range ix.Vols {
		vp := strings.TrimRight(ix.norm(ix.Vols[i].Path), sep)
		if (np == vp || strings.HasPrefix(np+sep, vp+sep)) && len(vp) > best {
			vol, best = &ix.Vols[i], len(vp)
		}
	}
	if vol == nil {
		return nil, "", false
	}
	rel := strings.ReplaceAll(strings.Trim(np[best:], sep), sep, "/")
	fold := func(x string) string {
		if sep == `\` {
			return strings.ToLower(x)
		}
		return x
	}
	frel := fold(rel)
	var here *DiskDir
	kids := []DiskDir{}
	for i := range vol.Dirs {
		d := &vol.Dirs[i]
		fp := fold(d.P)
		if fp == frel {
			here = d
			continue
		}
		rest, in := fp, frel == ""
		if !in {
			rest, in = strings.CutPrefix(fp, frel+"/")
		}
		if in && rest != "" && !strings.Contains(rest, "/") {
			kids = append(kids, *d)
		}
	}
	if here == nil {
		return nil, "", false
	}
	res = &usageResult{Path: p, Items: []usageItem{}, Total: here.S, Files: here.F, Indexed: true, IndexAt: ix.At, At: ix.At,
		VolTotal: vol.Total, VolFree: vol.Free, Partial: vol.Partial}
	restS, restF := here.S, here.F
	for _, k := range kids {
		name := k.P[strings.LastIndexByte(k.P, '/')+1:]
		res.Items = append(res.Items, usageItem{Name: name, Dir: true, Size: k.S, Files: k.F, Mod: k.M})
		res.Dirs++
		restS -= k.S
		restF -= k.F
	}
	if restS > 0 || restF > 0 {
		res.Items = append(res.Items, usageItem{Name: "Files and small folders", Size: max(restS, 0), Files: max(restF, 0), Other: true})
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Size > res.Items[j].Size })
	if rel != "" {
		up := "" // from the saved name, which keeps its letter case
		if i := strings.LastIndexByte(here.P, '/'); i >= 0 {
			up = here.P[:i]
		}
		parent = vol.Path
		if up != "" {
			parent = strings.TrimRight(vol.Path, sep) + sep + strings.ReplaceAll(up, "/", sep)
		}
	}
	return res, parent, true
}

// diskUsageStored answers /api/disk/usage for a device that is asleep or offline, from the
// copy this device keeps, or from a keeper that has one. Information only.
func (a *App) diskUsageStored(w http.ResponseWriter, r *http.Request, c *Ctx, target string) {
	a.mu.Lock()
	allowed := c.U.can("users.manage", target)
	keepers := a.diskKeepersLocked()
	self := a.node.NodeID
	a.mu.Unlock()
	if !allowed {
		fail(w, 403, "your account does not have permission for this (users.manage)")
		return
	}
	diskIdx.Lock()
	ix := diskIdx.copies[target]
	diskIdx.Unlock()
	if ix != nil {
		a.writeStoredDiskUsage(w, r, ix)
		return
	}
	if !c.Proxied {
		for _, k := range keepers {
			a.mu.Lock()
			on := k != self && a.isOnline(k)
			a.mu.Unlock()
			if on {
				q := r.URL.Query()
				q.Set("of", target)
				q.Del("node")
				r.URL.RawQuery = q.Encode()
				a.proxy(w, r, c, k)
				return
			}
		}
	}
	fail(w, 409, "that device is asleep or offline, and no saved measurement of its disks exists yet (it is measured while the device is awake and quiet)")
}

func (a *App) writeStoredDiskUsage(w http.ResponseWriter, r *http.Request, ix *DiskIndex) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		writeJSON(w, 200, map[string]any{"volumes": ix.volumesJSON(), "stored": true, "indexAt": ix.At, "sep": ix.Sep})
		return
	}
	res, parent, ok := ix.usage(p)
	if !ok {
		fail(w, 404, "that folder is not in the saved measurement (folders under 1 MB are counted in their parent)")
		return
	}
	res.Stored = true
	out := map[string]any{"usage": res, "sep": ix.Sep, "stored": true}
	if parent != "" {
		out["parent"] = parent
	}
	writeJSON(w, 200, out)
}
