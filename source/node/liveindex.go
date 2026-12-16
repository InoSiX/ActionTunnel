package main

// ---------- live folder index (0.9.1) ----------
//
// Every published folder is read once, at low priority, into a tree that keeps the total
// size of every folder in it. After that the system's change notices keep it current
// (Windows: one recursive ReadDirectoryChangesW; Linux: inotify on each folder); changed
// paths are collected and applied every few seconds, and only the changed items are read
// again. If notices were lost (a burst overflowed the buffer) or cannot be had (too many
// folders for inotify, other systems), the folder is read again in full: at once after an
// overflow, otherwise when the processor is quiet (daily with notices, half-hourly without).
//
// So "how big is this folder" is an instant lookup: Disk usage of a published folder and
// the folder sizes in the file list answer from here. Sizes are the space used on disk
// (allocated blocks on Linux, so sparse files count what they really take) and a file with
// several hard links is counted once.

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// liveMaxNodes caps one folder's tree (about 150 bytes each in memory); past it the folder
// is marked partial and sizes fall back to reading the disk on demand.
var liveMaxNodes int64 = 1500000

type fileID struct{ dev, ino uint64 }

type tnode struct {
	name   string
	parent *tnode
	kids   map[string]*tnode // folders only
	dir    bool
	gone   bool
	size   int64 // a file's own (logical) size
	disk   int64 // what it takes on disk; 0 for a further link to a file already counted
	mod    int64
	id     fileID // set for files with more than one hard link
	// a folder's totals: everything below it (a file: itself)
	tSize, tDisk, tFiles, tDirs int64
}

func (n *tnode) addTotals(c *tnode, sign int64) {
	d := int64(0)
	if c.dir {
		d = 1
	}
	for p := n; p != nil; p = p.parent {
		p.tSize += sign * c.tSize
		p.tDisk += sign * c.tDisk
		p.tFiles += sign * c.tFiles
		p.tDirs += sign * (c.tDirs + d)
	}
}

type liveTree struct {
	mu      sync.RWMutex
	f       Folder
	root    *tnode
	links   map[fileID]*tnode
	nodes   int64
	at      int64 // when the last full read finished
	ver     int64 // bumped on every change
	partial bool
	ready   chan struct{}
	readyOK bool

	pmu      sync.Mutex
	pending  map[string]struct{}
	overflow bool

	watching bool      // change notices are coming in
	tried    time.Time // the last full read that stopped because the device got busy
	w        treeWatcher
	stop     chan struct{}
	rescan   chan bool // true: wait-free request from "Update index"
	idle     func() bool
}

// treeWatcher is a system change-notice source for one tree.
type treeWatcher interface {
	addDir(rel, abs string) bool // false: no more folders can be watched
	close()
}

func newLiveTree(f Folder, idle func() bool) *liveTree {
	return &liveTree{f: f, ready: make(chan struct{}), pending: map[string]struct{}{}, stop: make(chan struct{}), rescan: make(chan bool, 1), idle: idle}
}

// queue records a changed path (slash-separated, relative to the folder).
func (t *liveTree) queue(rel string) {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	t.pmu.Lock()
	if len(t.pending) > 50000 {
		t.overflow = true // a burst this large is cheaper to read again in full
	} else {
		t.pending[rel] = struct{}{}
	}
	t.pmu.Unlock()
}

// lost: the system dropped notices; read the whole folder again.
func (t *liveTree) lost() {
	t.pmu.Lock()
	t.overflow = true
	t.pmu.Unlock()
}

// ---------- reading ----------

type treeScanner struct {
	t       *liveTree
	f       Folder
	n       int64
	max     int64
	partial bool
	owners  map[fileID]*tnode // hard links first met in this read
	known   map[fileID]*tnode // the tree's, for a partial read (read under its lock)
	watch   treeWatcher
	noWatch bool
	gate    func() bool // false: stop, the device is busy
	aborted bool
}

// idleGate lets a long read go on only while the device is quiet: every so many items it
// checks the processor; while it is busy the read waits, and after two busy minutes it
// stops (to be tried again later), so the index never competes with real work.
func idleGate(idle func() bool, every int) func() bool {
	if idle == nil {
		return func() bool { return true }
	}
	n := 0
	return func() bool {
		if n++; n%every != 0 {
			return true
		}
		var since time.Time
		for !idle() {
			if since.IsZero() {
				since = time.Now()
			} else if time.Since(since) > 2*time.Minute {
				return false
			}
			time.Sleep(3 * time.Second)
		}
		return true
	}
}

func (s *treeScanner) dir(abs, rel string, nd *tnode) {
	if s.watch != nil && !s.noWatch && !s.watch.addDir(rel, abs) {
		s.noWatch = true
	}
	ents, err := os.ReadDir(abs)
	if err != nil {
		return
	}
	for _, e := range ents {
		if s.aborted {
			return
		}
		if s.gate != nil && !s.gate() {
			s.aborted = true
			return
		}
		if s.n >= s.max {
			s.partial = true
			return
		}
		fi, err := e.Info() // Windows: from the folder listing itself, no extra call
		if err != nil {
			continue
		}
		if c := s.entry(abs, rel, e.Name(), fi); c != nil {
			c.parent = nd
			nd.kids[c.name] = c
			nd.tSize += c.tSize
			nd.tDisk += c.tDisk
			nd.tFiles += c.tFiles
			nd.tDirs += c.tDirs
			if c.dir {
				nd.tDirs++
			}
		}
	}
}

// entry makes the node for one item (a folder with everything in it), or nil when it is not
// indexed: links, devices, excluded or unpublished subfolders, kernel file systems.
func (s *treeScanner) entry(parentAbs, parentRel, name string, fi fs.FileInfo) *tnode {
	if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice) != 0 {
		return nil
	}
	rel := name
	if parentRel != "" {
		rel = parentRel + "/" + name
	}
	abs := filepath.Join(parentAbs, name)
	s.n++
	if fi.IsDir() {
		if s.f.NoSub || excludedPath(s.f.Exclude, rel) || virtualFS(abs) {
			s.n--
			return nil
		}
		nd := &tnode{name: name, dir: true, kids: map[string]*tnode{}, mod: fi.ModTime().Unix()}
		s.dir(abs, rel, nd)
		return nd
	}
	disk, id, multi := statExtra(fi)
	nd := &tnode{name: name, size: fi.Size(), disk: disk, mod: fi.ModTime().Unix()}
	if multi {
		nd.id = id
		if o := s.owners[id]; o != nil && !o.gone {
			nd.disk = 0
		} else if o := s.known[id]; o != nil && !o.gone {
			nd.disk = 0
		} else {
			s.owners[id] = nd
		}
	}
	nd.tSize, nd.tDisk, nd.tFiles = nd.size, nd.disk, 1
	return nd
}

// full reads the whole folder into a new tree and puts it in place. gated: only while the
// device is quiet (false for "Update index", which was asked for). It reports false when it
// stopped because the device got busy; the old tree then stays.
func (t *liveTree) full(gated bool) bool {
	// notices that arrive while reading are applied after it, so nothing is missed
	t.pmu.Lock()
	wasOverflow := t.overflow
	t.overflow = false
	t.pmu.Unlock()
	s := &treeScanner{t: t, f: t.f, max: liveMaxNodes, owners: map[fileID]*tnode{}, watch: t.w}
	if gated {
		s.gate = idleGate(t.idle, 2000)
	}
	root := &tnode{dir: true, kids: map[string]*tnode{}}
	if fi, err := os.Stat(t.f.Path); err == nil && fi.IsDir() {
		root.mod = fi.ModTime().Unix()
		runLowPriority(func() { s.dir(t.f.Path, "", root) })
	}
	if s.aborted {
		t.mu.Lock()
		t.tried = time.Now()
		t.mu.Unlock()
		if wasOverflow {
			t.lost()
		}
		return false
	}
	t.mu.Lock()
	prevNodes := t.nodes
	if t.root != nil {
		markGone(t.root)
	}
	t.root, t.links, t.nodes, t.partial = root, s.owners, s.n, s.partial
	t.at = time.Now().Unix()
	t.ver++
	if s.noWatch && t.watching {
		t.watching = false
		logf("index: %s has too many folders to watch for changes; it is read again when the processor is quiet", t.f.Name)
	}
	first := !t.readyOK
	t.readyOK = true
	t.mu.Unlock()
	if first {
		close(t.ready)
	}
	maybeFreeOSMemory(int(prevNodes), 100000)
	return true
}

func markGone(n *tnode) {
	n.gone = true
	for _, c := range n.kids {
		markGone(c)
	}
}

func (t *liveTree) find(rel string) *tnode {
	n := t.root
	if rel == "" {
		return n
	}
	for _, part := range strings.Split(rel, "/") {
		if n == nil || n.kids == nil {
			return nil
		}
		n = n.kids[part]
	}
	return n
}

// apply reads the changed paths again.
func (t *liveTree) apply() {
	t.pmu.Lock()
	paths := make([]string, 0, len(t.pending))
	for p := range t.pending {
		paths = append(paths, p)
	}
	t.pending = map[string]struct{}{}
	t.pmu.Unlock()
	if len(paths) == 0 {
		return
	}
	sort.Strings(paths) // parents first: a new folder is read once, with what is in it
	runLowPriority(func() {
		for _, p := range paths {
			t.refresh(p, 0)
		}
	})
}

// refresh brings one item (and, for a new folder, everything in it) up to date.
func (t *liveTree) refresh(rel string, depth int) {
	if rel == "" || depth > 64 {
		return
	}
	parentRel, name := "", rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		parentRel, name = rel[:i], rel[i+1:]
	}
	if t.f.NoSub && parentRel != "" {
		return
	}
	if excludedPath(t.f.Exclude, rel) {
		return
	}
	t.mu.RLock()
	parent := t.find(parentRel)
	var old *tnode
	if parent != nil {
		old = parent.kids[name]
	}
	t.mu.RUnlock()
	if parent == nil || !parent.dir {
		// inside a folder the tree does not have yet: read that folder instead
		if parentRel != "" {
			t.refresh(parentRel, depth+1)
		}
		return
	}
	parentAbs := filepath.Join(t.f.Path, filepath.FromSlash(parentRel))
	fi, err := os.Lstat(filepath.Join(parentAbs, name))
	if err == nil && old != nil && old.dir && fi.IsDir() {
		// a folder already known: only its date; what is inside reports its own changes
		t.mu.Lock()
		if !old.gone {
			old.mod = fi.ModTime().Unix()
			t.ver++
		}
		t.mu.Unlock()
		return
	}
	var nd *tnode
	var s *treeScanner
	if err == nil {
		// read under the read lock: the tree's hard links are looked up while reading, and
		// the folder sizes stay answerable meanwhile
		t.mu.RLock()
		s = &treeScanner{t: t, f: t.f, max: liveMaxNodes - t.nodes, owners: map[fileID]*tnode{}, known: t.links, watch: t.w}
		nd = s.entry(parentAbs, parentRel, name, fi)
		t.mu.RUnlock()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if parent.gone {
		return
	}
	if cur := parent.kids[name]; cur != nil {
		parent.addTotals(cur, -1)
		delete(parent.kids, name)
		markGone(cur)
		t.nodes -= cur.tFiles + cur.tDirs
		if cur.dir {
			t.nodes-- // the folder itself
		}
	}
	if nd != nil {
		nd.parent = parent
		parent.kids[name] = nd
		parent.addTotals(nd, 1)
		t.nodes += nd.tFiles + nd.tDirs
		if nd.dir {
			t.nodes++
		}
		for id, o := range s.owners {
			if cur := t.links[id]; cur == nil || cur.gone {
				t.links[id] = o
			}
		}
		if s.partial {
			t.partial = true
		}
	}
	t.ver++
}

// ---------- the loop of one folder ----------

func (t *liveTree) run() {
	w := startTreeWatch(t)
	t.mu.Lock()
	t.w, t.watching = w, w != nil
	t.mu.Unlock()
	t.full(true)
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.stop:
			if t.w != nil {
				t.w.close()
			}
			return
		case <-t.rescan:
			t.full(false)
		case <-tick.C:
			t.mu.RLock()
			age, watching, ready := time.Since(time.Unix(t.at, 0)), t.watching, t.readyOK
			cool := time.Since(t.tried) < 10*time.Minute // a read stopped for a busy device lately
			t.mu.RUnlock()
			t.pmu.Lock()
			ov, pend := t.overflow, len(t.pending) > 0
			t.pmu.Unlock()
			if !ready || ov {
				if !cool {
					t.full(true)
				}
				continue
			}
			if pend {
				t.apply() // a few items: read at once, at low priority
				continue
			}
			// the safety net: changes notices cannot see (a file that grew without being
			// closed, changes while Action Tunnel was not running are caught by the first read)
			due, must := 24*time.Hour, 26*time.Hour
			if !watching {
				due, must = 30*time.Minute, 2*time.Hour
			}
			if !cool && (age > must || (age > due && (t.idle == nil || t.idle()))) {
				t.full(true)
			}
		}
	}
}

// flush applies the changes waiting now (after a delete through the app, say).
func (t *liveTree) flush() {
	select {
	case <-t.ready:
	default:
		return
	}
	t.apply()
}

// ---------- all published folders ----------

type liveIndexes struct {
	mu    sync.Mutex
	trees map[string]*liveTree // by folder name
	sigs  map[string]string
}

var live = &liveIndexes{trees: map[string]*liveTree{}, sigs: map[string]string{}}

func folderSig(f Folder) string {
	return f.Path + "\x00" + strings.Join(f.Exclude, "\x00") + "\x00" + map[bool]string{true: "1", false: "0"}[f.NoSub]
}

// sync starts a tree for every published folder and ends those no longer published.
func (l *liveIndexes) sync(folders []Folder, idle func() bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	want := map[string]Folder{}
	for _, f := range folders {
		want[f.Name] = f
	}
	for name, t := range l.trees {
		if f, ok := want[name]; !ok || folderSig(f) != l.sigs[name] {
			close(t.stop)
			delete(l.trees, name)
			delete(l.sigs, name)
		}
	}
	for name, f := range want {
		if l.trees[name] == nil {
			t := newLiveTree(f, idle)
			l.trees[name], l.sigs[name] = t, folderSig(f)
			go t.run()
		}
	}
}

func (l *liveIndexes) get(name string) *liveTree {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.trees[name]
}

func (l *liveIndexes) all() []*liveTree {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]*liveTree, 0, len(l.trees))
	for _, t := range l.trees {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].f.Name < out[j].f.Name })
	return out
}

// version changes whenever any tree changes.
func (l *liveIndexes) version() int64 {
	v := int64(0)
	for _, t := range l.all() {
		t.mu.RLock()
		v += t.ver
		t.mu.RUnlock()
	}
	return v
}

// rescanAll reads every folder again and waits (the "Update index" button).
func (l *liveIndexes) rescanAll() {
	ts := l.all()
	var wg sync.WaitGroup
	for _, t := range ts {
		wg.Add(1)
		go func(t *liveTree) {
			defer wg.Done()
			<-t.ready
			t.mu.RLock()
			before := t.at
			t.mu.RUnlock()
			select {
			case t.rescan <- true:
			default:
			}
			for i := 0; i < 3600; i++ {
				t.mu.RLock()
				done := t.at != before
				t.mu.RUnlock()
				if done {
					return
				}
				select {
				case <-t.stop:
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
		}(t)
	}
	wg.Wait()
}

// usage answers Disk usage for a folder (rel) of a published folder from its tree; nil when
// the tree is not ready or not complete.
func (l *liveIndexes) usage(folder, rel string, fresh bool) *usageResult {
	t := l.get(folder)
	if t == nil {
		return nil
	}
	if fresh {
		t.flush()
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.readyOK || t.partial {
		return nil
	}
	n := t.find(cleanRel(rel))
	if n == nil || !n.dir {
		return nil
	}
	res := &usageResult{Items: make([]usageItem, 0, len(n.kids)), At: time.Now().Unix(), Total: n.tDisk, Files: n.tFiles, Dirs: n.tDirs, Indexed: true, IndexAt: t.at}
	for _, c := range n.kids {
		res.Items = append(res.Items, usageItem{Name: c.name, Dir: c.dir, Size: c.tDisk, Files: c.tFiles, Mod: c.mod})
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Size > res.Items[j].Size })
	return res
}

// dirSizes gives the total size of each folder directly in rel (for the file list).
func (l *liveIndexes) dirSizes(folder, rel string) map[string]int64 {
	t := l.get(folder)
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.readyOK || t.partial {
		return nil
	}
	n := t.find(cleanRel(rel))
	if n == nil || !n.dir {
		return nil
	}
	out := map[string]int64{}
	for _, c := range n.kids {
		if c.dir {
			out[c.name] = c.tDisk
		}
	}
	return out
}

// flatten writes the trees as the flat index other devices keep (to browse this one while
// it sleeps, and for the title bar search). 0.9.3: max is shared out between the folders
// (smallest first, what a small one leaves goes to the bigger ones), so one big folder no
// longer crowds the others out of the index, and NAS housekeeping folders (@eaDir thumbnails,
// recycle bins, snapshots) are left out of it. A tree not ready within wait is named in
// missing; the caller fills it from elsewhere. ok is false when no tree is ready at all.
func (l *liveIndexes) flatten(node string, max int, wait time.Duration) (ix *FolderIndex, missing []string, ok bool) {
	ix = &FolderIndex{Node: node, At: time.Now().Unix()}
	deadline := time.After(wait)
	type ready struct {
		t *liveTree
		n int64
	}
	var rs []ready
	ts := l.all()
	for _, t := range ts {
		select {
		case <-t.ready:
		case <-deadline:
			missing = append(missing, t.f.Name)
			continue
		}
		t.mu.RLock()
		rs = append(rs, ready{t, t.nodes})
		t.mu.RUnlock()
	}
	if len(rs) == 0 && len(ts) > 0 {
		return nil, missing, false
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].n < rs[j].n })
	left := max
	for k, r := range rs {
		t := r.t
		limit := len(ix.Entries) + left/(len(rs)-k)
		start := len(ix.Entries)
		t.mu.RLock()
		var walk func(n *tnode, rel string)
		walk = func(n *tnode, rel string) {
			names := make([]string, 0, len(n.kids))
			for k := range n.kids {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				if len(ix.Entries) >= limit {
					return
				}
				c := n.kids[k]
				if c.dir && housekeepingDir(c.name) {
					continue
				}
				p := rel + "/" + c.name
				e := IndexEntry{P: p, S: c.size, M: c.mod, D: c.dir}
				if c.dir {
					e.S, e.T = 0, c.tDisk
					if t.partial {
						e.T = 0
					}
				}
				ix.Entries = append(ix.Entries, e)
				if c.dir {
					walk(c, p)
				}
			}
		}
		if t.root != nil {
			walk(t.root, t.f.Name)
		}
		t.mu.RUnlock()
		left -= len(ix.Entries) - start
	}
	return ix, missing, true
}

// housekeepingDir: folders a NAS or Windows keeps for itself in shared folders (Synology's
// @eaDir holds several thumbnails for every photo and video). The file list hides them;
// the index and search leave them out (their sizes still count in folder sizes).
func housekeepingDir(name string) bool {
	switch name {
	case "@eaDir", "#recycle", "#snapshot", ".@__thumb", "@Recycle", "@Recently-Snapshot", "$RECYCLE.BIN", "System Volume Information":
		return true
	}
	return false
}

// usage answers Disk usage for a folder of a sleeping device from its saved index
// (information only: as of when it was saved).
func (ix *FolderIndex) usage(folder, p string) *usageResult {
	prefix := folder + "/"
	if p = cleanRel(p); p != "" {
		prefix += p + "/"
	}
	res := &usageResult{Path: "/" + p, Items: []usageItem{}, At: ix.At, Indexed: true, IndexAt: ix.At, Stored: true}
	pos := map[string]int{}
	sums := map[string]int64{} // files below each child, for indexes from before folder totals
	for _, e := range ix.Entries {
		rest, ok := strings.CutPrefix(e.P, prefix)
		if !ok || rest == "" {
			continue
		}
		top, below, deeper := strings.Cut(rest, "/")
		i, seen := pos[top]
		if !seen {
			i = len(res.Items)
			pos[top] = i
			res.Items = append(res.Items, usageItem{Name: top})
		}
		it := &res.Items[i]
		if !deeper {
			it.Dir, it.Mod = e.D, e.M
			if e.D {
				it.Size = e.T
				res.Dirs++
			} else {
				it.Size, it.Files = e.S, 1
			}
			continue
		}
		_ = below
		if e.D {
			res.Dirs++
		} else {
			it.Files++
			sums[top] += e.S
		}
	}
	for i := range res.Items {
		it := &res.Items[i]
		if it.Dir && it.Size == 0 {
			it.Size = sums[it.Name]
		}
		res.Total += it.Size
		res.Files += it.Files
	}
	sort.Slice(res.Items, func(i, j int) bool { return res.Items[i].Size > res.Items[j].Size })
	return res
}

// folderByName: a published folder of this device.
func (a *App) folderByName(name string) *Folder {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.node.Folders {
		if f.Name == name {
			f := f
			return &f
		}
	}
	return nil
}
