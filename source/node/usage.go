package main

// ---------- what fills a folder or a disk (0.6.6) ----------
//
// GET /api/fs/usage?loc=…        a published folder (or a folder in it): its items by size.
//                                Same access as browsing it; runs on the device that has it.
// GET /api/disk/usage?path=…     any folder of a device, or its volumes when path is empty.
//                                For administrators (users.manage).
// POST /api/disk/delete {path}   delete from a disk outside the published folders: the
//                                master only, never a volume, system or program folder.
//
// The scan stops after a time budget and says so (partial): a huge disk still answers.
// Results are kept for a minute; fresh=1 scans again (after a delete, say).

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type usageItem struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Files int64  `json:"files"`
	Mod   int64  `json:"mod"`
	Err   string `json:"err,omitempty"`
	Other bool   `json:"other,omitempty"` // the files and small folders not listed one by one
}

type usageResult struct {
	Path     string      `json:"path"`
	Total    int64       `json:"total"`
	Files    int64       `json:"files"`
	Dirs     int64       `json:"dirs"`
	Items    []usageItem `json:"items"`
	Partial  bool        `json:"partial,omitempty"`
	Virtual  bool        `json:"virtual,omitempty"` // a kernel file system (/proc, /sys): nothing counted
	VolTotal uint64      `json:"volTotal,omitempty"`
	VolFree  uint64      `json:"volFree,omitempty"`
	Indexed  bool        `json:"indexed,omitempty"` // answered from the live index (0.9.1)
	IndexAt  int64       `json:"indexAt,omitempty"`
	Stored   bool        `json:"stored,omitempty"` // a saved copy: the device is asleep or offline; information only
	Took     int64       `json:"tookMs"`
	At       int64       `json:"at"`
	Why      string      `json:"why,omitempty"`      // why the disk was read and not the index
	Updating bool        `json:"updating,omitempty"` // saved sizes; a check is under way: ask again
}

var usageCache = struct {
	sync.Mutex
	m map[string]*usageResult
}{m: map[string]*usageResult{}}

func usageCacheKey(dir, scope string, noSub bool, exclude []string) string {
	if scope == "" && !noSub && len(exclude) == 0 {
		return dir
	}
	var b strings.Builder
	b.WriteString(dir)
	b.WriteByte('\x00')
	b.WriteString(scope)
	b.WriteByte('\x00')
	if noSub {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	for _, e := range exclude {
		b.WriteByte('\x00')
		b.WriteString(e)
	}
	return b.String()
}

// scanUsage sizes every item directly in dir; skip(rel) leaves out excluded subfolders.
func scanUsage(dir, cacheKey string, skip func(rel string) bool, budget time.Duration, fresh bool) (*usageResult, error) {
	if cacheKey == "" {
		cacheKey = dir
	}
	if !fresh {
		usageCache.Lock()
		if r := usageCache.m[cacheKey]; r != nil && time.Since(time.Unix(r.At, 0)) < time.Minute {
			usageCache.Unlock()
			return r, nil
		}
		usageCache.Unlock()
	}
	t0 := time.Now()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	res := &usageResult{Path: dir, Items: []usageItem{}, At: time.Now().Unix()}
	if t, f, ok := diskSpace(dir); ok {
		res.VolTotal, res.VolFree = t, f
	}
	deadline := t0.Add(budget)
	if virtualFS(dir) {
		ents, res.Virtual = nil, true
	}
	for _, e := range ents {
		if skip != nil && skip(e.Name()) {
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 || e.Type()&fs.ModeIrregular != 0 {
			continue // links and junctions are not followed (nor counted twice)
		}
		if e.IsDir() && virtualFS(filepath.Join(dir, e.Name())) {
			continue // /proc, /sys, /dev: made-up sizes, not disk space
		}
		it := usageItem{Name: e.Name(), Dir: e.IsDir()}
		if fi, err := e.Info(); err == nil {
			it.Mod = fi.ModTime().Unix()
			if !e.IsDir() {
				it.Size, it.Files = fi.Size(), 1
			}
		}
		if e.IsDir() {
			res.Dirs++
			root := filepath.Join(dir, e.Name())
			filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if time.Now().After(deadline) {
					res.Partial = true
					return filepath.SkipAll
				}
				if err != nil {
					if it.Err == "" {
						it.Err = "some items could not be read"
					}
					if d != nil && d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if p != root && skip != nil {
					if rel, e2 := filepath.Rel(dir, p); e2 == nil && skip(filepath.ToSlash(rel)) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
				}
				if d.Type()&fs.ModeSymlink != 0 {
					return nil
				}
				if d.IsDir() {
					if p != root {
						if virtualFS(p) {
							return filepath.SkipDir
						}
						res.Dirs++
					}
					return nil
				}
				if fi, err := d.Info(); err == nil {
					it.Size += fi.Size()
					it.Files++
				}
				return nil
			})
		}
		res.Total += it.Size
		res.Files += it.Files
		res.Items = append(res.Items, it)
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Size > res.Items[j].Size })
	res.Took = time.Since(t0).Milliseconds()
	usageCache.Lock()
	if len(usageCache.m) > 200 {
		usageCache.m = map[string]*usageResult{}
	}
	usageCache.m[cacheKey] = res
	usageCache.Unlock()
	return res, nil
}

func (a *App) hFsUsage(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	// a sleeping device (0.9.1): from the index other devices keep of its folders
	if l.Kind == "n" && fromCopy(r, c) {
		a.mu.Lock()
		off := l.ID != a.node.NodeID && !a.isOnline(l.ID)
		a.mu.Unlock()
		if off {
			if a.ixForward(w, r, c, a.ixKeeperFor(l.ID)) {
				return
			}
			m := a.ix.meta(l.ID)
			if m == nil {
				fail(w, 409, "that device is asleep and no saved index exists yet; wake it to measure")
				return
			}
			p := l.Folder
			if rel := cleanRel(l.Path); rel != "" {
				p += "/" + rel
			}
			if res, ok := a.ix.usageOf(l.ID, p); ok {
				res.Path, res.Stored, res.At, res.IndexAt = "/"+cleanRel(l.Path), true, m.At, m.At
				writeJSON(w, 200, a.visibleUsage(c, l, *res))
				return
			}
			writeJSON(w, 200, a.visibleUsage(c, l, *ixUsage(m.At, l.Folder, l.Path, func(prefix string, fn func(IndexEntry) bool) { a.ix.scan(l.ID, prefix, fn) })))
			return
		}
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	// 0.9.1: answered at once from the live index of the published folder
	if l.Kind == "n" && l.ID == a.node.NodeID {
		if res := live.usage(l.Folder, l.Path, r.URL.Query().Get("fresh") == "1"); res != nil {
			res.Path = "/" + cleanRel(l.Path)
			if f := a.folderByName(l.Folder); f != nil {
				if t, fr, ok := diskSpace(filepath.Join(f.Path, filepath.FromSlash(cleanRel(l.Path)))); ok {
					res.VolTotal, res.VolFree = t, fr
				}
			}
			writeJSON(w, 200, a.visibleUsage(c, l, *res))
			return
		}
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	ls, isLocal := st.(*localStore)
	if !isLocal {
		fail(w, 400, "disk usage works for folders published by a device, not for storage connections")
		return
	}
	dir, err := ls.abs(l.Path)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	base := cleanRel(l.Path)
	skip := func(rel string) bool {
		full := cleanRel(base + "/" + rel)
		if ls.noSub && strings.Contains(full, "/") {
			return true
		}
		return excludedPath(ls.exclude, full)
	}
	key := usageCacheKey(dir, l.Root()+"/"+base, ls.noSub, ls.exclude)
	res, err := scanUsage(dir, key, skip, 25*time.Second, r.URL.Query().Get("fresh") == "1")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	out := *res
	if l.Kind == "n" && l.ID == a.node.NodeID {
		out.Why = live.why(l.Folder)
	}
	out.Path = "/" + base // never the device's own path to someone who only sees the folder
	writeJSON(w, 200, a.visibleUsage(c, l, out))
}

func (a *App) hDiskUsage(w http.ResponseWriter, r *http.Request, c *Ctx) {
	// 0.9.1: another device's disks, from the copy this device keeps (it is asleep)
	if of := r.URL.Query().Get("of"); of != "" && of != a.node.NodeID {
		a.diskUsageStored(w, r, c, of)
		return
	}
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	fresh := r.URL.Query().Get("fresh") == "1"
	// 0.9.1: at once from this device's own disk index (measured once while quiet);
	// "Measure again" reads the disk now
	diskIdx.Lock()
	own := diskIdx.own
	diskIdx.Unlock()
	if own != nil && p != "" && !fresh {
		if res, parent, ok := own.usage(p); ok {
			if t, f, ok := diskSpace(p); ok {
				res.VolTotal, res.VolFree = t, f
			}
			// shown at once; the page then asks for this folder as it is now
			res.Updating = time.Since(time.Unix(own.At, 0)) > 10*time.Minute
			if time.Since(time.Unix(own.At, 0)) > 24*time.Hour {
				select {
				case diskRemeasure <- struct{}{}:
				default:
				}
			}
			out := map[string]any{"usage": res, "sep": string(filepath.Separator)}
			if parent != "" {
				out["parent"] = parent
			}
			writeJSON(w, 200, out)
			return
		}
	}
	if p == "" { // the volumes
		vols := []map[string]any{}
		for _, d := range diskList() {
			root := d.Name
			if runtime.GOOS == "windows" {
				root += `\`
			}
			vols = append(vols, map[string]any{"name": d.Name, "path": root, "label": d.Label, "total": d.Total, "free": d.Free})
		}
		writeJSON(w, 200, map[string]any{"volumes": vols})
		return
	}
	p = filepath.Clean(p)
	res, err := scanUsage(p, usageCacheKey(p, "disk", false, nil), nil, 30*time.Second, fresh)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	out := *res
	if parent := filepath.Dir(p); parent != p {
		writeJSON(w, 200, map[string]any{"usage": out, "parent": parent, "sep": string(filepath.Separator)})
		return
	}
	writeJSON(w, 200, map[string]any{"usage": out, "sep": string(filepath.Separator)})
}

// protectedPath: folders deleting would break the device or Action Tunnel.
func (a *App) protectedPath(p string) error {
	p = filepath.Clean(p)
	if filepath.Dir(p) == p || len(strings.Trim(filepath.ToSlash(p), "/")) == 0 {
		return errors.New("a whole volume cannot be deleted from here")
	}
	low := strings.ToLower(filepath.ToSlash(p))
	under := func(x string) bool {
		x = strings.ToLower(filepath.ToSlash(filepath.Clean(x)))
		return x != "" && x != "." && (low == x || strings.HasPrefix(x+"/", low+"/") || strings.HasPrefix(low, x+"/"))
	}
	for _, x := range []string{a.dir, a.exeDir} {
		if under(x) {
			return errors.New("that holds Action Tunnel itself")
		}
	}
	sys := []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc", "/root", "/run", "/sbin", "/sys", "/usr", "/var/lib", "/var/packages", "/usr/syno"}
	if runtime.GOOS == "windows" {
		for _, k := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "ProgramW6432"} {
			if v := os.Getenv(k); v != "" {
				sys = append(sys, v)
			}
		}
	}
	for _, x := range sys {
		x = strings.ToLower(filepath.ToSlash(filepath.Clean(x)))
		if low == x || strings.HasPrefix(low, x+"/") || strings.HasPrefix(x+"/", low+"/") {
			return errors.New("that is a system folder")
		}
	}
	return nil
}

func (a *App) hDiskDelete(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Path string }
	if !readJSON(w, r, &in) {
		return
	}
	if c.U == nil || !c.U.Master {
		fail(w, 403, "only the cluster's master can delete outside the published folders")
		return
	}
	p := filepath.Clean(strings.TrimSpace(in.Path))
	if !filepath.IsAbs(p) {
		fail(w, 400, "give the full path")
		return
	}
	if err := a.protectedPath(p); err != nil {
		fail(w, 403, "not deleted: "+err.Error())
		return
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		fail(w, 400, "cannot resolve parent folder")
		return
	}
	realPath := filepath.Join(realParent, filepath.Base(p))
	if err := a.protectedPath(realPath); err != nil {
		fail(w, 403, "not deleted: "+err.Error())
		return
	}
	if fi, lerr := os.Lstat(realPath); lerr == nil && fi.Mode()&os.ModeSymlink == 0 {
		if resolved, rerr := filepath.EvalSymlinks(realPath); rerr == nil {
			if err := a.protectedPath(resolved); err != nil {
				fail(w, 403, "not deleted: "+err.Error())
				return
			}
		}
	}
	err = os.RemoveAll(realPath)
	a.auditLog(c, "disk.delete", p, err == nil)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	usageCache.Lock()
	usageCache.m = map[string]*usageResult{}
	usageCache.Unlock()
	indexDirty.Store(true)
	okJSON(w)
}
