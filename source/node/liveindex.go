package main

// ---------- live folder index (0.9.1; kept on disk since 1.0.8) ----------
//
// Every published folder is read at low priority into this device's saved index
// (ixstore.go: small sealed pieces under <data>/ix/<device>/), with the total size, file and
// folder count on each folder. Nothing of the tree stays in memory. The read pauses while
// the device is busy and goes on where it was. After that the system's change notices keep
// the saved index current (Windows: one recursive ReadDirectoryChangesW): changed paths are collected and applied once a minute, and only the changed
// items are read again. Linux has no notices: what changed is found when the index is looked
// at (ixcheck.go). Every folder is also read again in full once a day, when the processor
// is quiet (half-hourly where Windows notices failed).
//
// So "how big is this folder" reads a few pieces from disk: Disk usage of a published folder
// and the folder sizes in the file list answer from here. Sizes are the space used on disk
// (allocated blocks on Linux, so sparse files count what they really take) and a file with
// several hard links is counted once.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// liveMaxNodes caps one folder's index; past it the folder is marked partial and sizes fall
// back to reading the disk on demand.
var liveMaxNodes int64 = 5000000

// liveApplyEvery: how often collected changes are written to the saved index.
var liveApplyEvery = time.Minute

// liveMaxBranch: a new or moved-in folder with more items than this is left to a full read.
const liveMaxBranch = 100000

type fileID struct{ dev, ino uint64 }

// treeWatcher is a system change-notice source for one tree.
type treeWatcher interface {
	close()
}

type liveTree struct {
	a    *App
	f    Folder
	sig  string
	idle func() bool

	pmu      sync.Mutex
	pending  map[string]struct{}
	overflow bool

	wmu      sync.Mutex    // one read, check or apply at a time
	cmu      sync.Mutex    // one check at a time (ixcheck.go)
	smu      sync.Mutex    // guards the next four
	runDone  chan struct{} // the newest check asked for; closed when it ends
	runPath  string        // what it covers
	chkPath  string        // what the last check covered
	chkAt    time.Time     // when it ran
	chkFrom  atomic.Int64  // changes from this second on are looked at again
	watching atomic.Bool   // change notices are coming in
	w        treeWatcher
	stop     chan struct{}
	rescan   chan bool // "Update index"
	hurry    atomic.Bool
	ver      atomic.Int64 // bumped on every saved change
	lastRead atomic.Int64 // when the last full read finished, in this run
	reading  atomic.Bool
	paused   atomic.Bool
	seen     atomic.Int64 // items met by the read in progress
}

func newLiveTree(a *App, f Folder, idle func() bool) *liveTree {
	return &liveTree{a: a, f: f, sig: ixHash(folderSig(f)), pending: map[string]struct{}{}, stop: make(chan struct{}), rescan: make(chan bool, 1), idle: idle}
}

func ixHash(s string) string {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return strconv.FormatUint(h, 36)
}

// queue records a changed path (slash-separated, relative to the folder). Changes to the
// index's own files are left out: saving the index must not change the index.
func (t *liveTree) queue(rel string) {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	if t.ownFiles(filepath.Join(t.f.Path, filepath.FromSlash(rel))) {
		return
	}
	t.pmu.Lock()
	if len(t.pending) > 50000 {
		t.overflow = true // a burst this large is cheaper to read again in full
	} else {
		t.pending[rel] = struct{}{}
	}
	t.pmu.Unlock()
}

func (t *liveTree) ownFiles(abs string) bool {
	rel, err := filepath.Rel(t.a.ix.dir, abs)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// lost: the system dropped notices; read the whole folder again.
func (t *liveTree) lost() {
	t.pmu.Lock()
	t.overflow = true
	t.pmu.Unlock()
}

// idleGate lets a long read go on only while the device is quiet: every so many items it
// checks the processor; while it is busy the read waits, and after two busy minutes it
// stops (to be tried again later). Used by the whole-disk index; the folder index waits.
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

// gate pauses the folder read while the device is busy. It keeps its place, and goes on
// when the device is quiet again. False only when the folder is no longer published.
func (t *liveTree) gate() bool {
	if n := t.seen.Add(1); n%2000 != 0 {
		return true
	}
	for {
		select {
		case <-t.stop:
			return false
		default:
		}
		if t.idle == nil || t.hurry.Load() || t.idle() {
			t.paused.Store(false)
			return true
		}
		t.paused.Store(true)
		select {
		case <-t.stop:
			return false
		case <-t.rescan: // "Update index": go on now
			t.hurry.Store(true)
			t.rescan <- true
		case <-time.After(3 * time.Second):
		}
	}
}

// ---------- reading ----------

var errReadStopped = errors.New("stopped")

type treeScanner struct {
	t       *liveTree
	max     int64
	n       int64
	partial bool
	gate    func() bool
	emit    func(IndexEntry) error // items in index order; folders before what is in them
	links   map[fileID]bool
	err     error
}

type dirTot struct{ disk, files, dirs int64 }

// item reads one item (a folder with everything in it) and returns what it adds to the
// folder it is in; ok is false when it is not indexed: links, devices, excluded or
// unpublished subfolders, kernel file systems. hidden: inside a NAS or Windows housekeeping
// folder, which is measured but not listed. at: the folder's place in tots.
func (s *treeScanner) item(abs, rel string, fi fs.FileInfo, hidden bool, tots *[]dirTot) (tot dirTot, ok bool) {
	if s.err != nil || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice) != 0 {
		return tot, false
	}
	t := s.t
	name := fi.Name()
	if !fi.IsDir() && (isThumbFile(name) || isMarksFile(name)) {
		return tot, false
	}
	if fi.IsDir() && (t.f.NoSub || excludedPath(t.f.Exclude, rel) || virtualFS(abs)) {
		return tot, false
	}
	if s.n >= s.max {
		s.partial = true
		return tot, false
	}
	s.n++
	p := t.f.Name + "/" + rel
	if !fi.IsDir() {
		disk, id, multi := statExtra(fi)
		if multi && s.links != nil {
			if s.links[id] {
				disk = 0
			}
			s.links[id] = true
		}
		if !hidden {
			s.send(IndexEntry{P: p, S: fi.Size(), K: disk - fi.Size(), M: fi.ModTime().Unix()})
		}
		return dirTot{disk: disk, files: 1}, true
	}
	hk := !hidden && housekeepingDir(name)
	at := -1
	if !hidden {
		if tots != nil {
			at = len(*tots)
			*tots = append(*tots, dirTot{})
		}
		s.send(IndexEntry{P: p, D: true, H: hk, M: fi.ModTime().Unix()})
	}
	tot = s.dir(abs, rel, hidden || hk, tots)
	if at >= 0 {
		(*tots)[at] = tot
	}
	tot.dirs++
	return tot, true
}

// dir reads what is in a folder, in index order.
func (s *treeScanner) dir(abs, rel string, hidden bool, tots *[]dirTot) (tot dirTot) {
	t := s.t
	ents, err := os.ReadDir(abs) // sorted by name: the index's order
	if err != nil {
		return
	}
	for _, e := range ents {
		if s.err != nil {
			return
		}
		if s.gate != nil && !s.gate() {
			s.err = errReadStopped
			return
		}
		fi, err := e.Info() // Windows: from the folder listing itself, no extra call
		if err != nil {
			continue
		}
		crel := e.Name()
		if rel != "" {
			crel = rel + "/" + e.Name()
		}
		cabs := filepath.Join(abs, e.Name())
		if t.ownFiles(cabs) {
			continue
		}
		if c, ok := s.item(cabs, crel, fi, hidden, tots); ok {
			tot.disk += c.disk
			tot.files += c.files
			tot.dirs += c.dirs
		}
	}
	return
}

func (s *treeScanner) send(e IndexEntry) {
	if s.err == nil {
		s.err = s.emit(e)
	}
}

// full reads the whole folder into the saved index. It reports false when it did not finish
// (the folder is no longer published, or the index could not be written); what was saved
// before then stays. Only what one piece holds is in memory, and three numbers per folder.
func (t *liveTree) full() bool {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	// notices that arrive while reading are applied after it, so nothing is missed
	t.pmu.Lock()
	wasOverflow := t.overflow
	t.overflow = false
	t.pmu.Unlock()
	t.seen.Store(0)
	t.reading.Store(true)
	defer t.reading.Store(false)
	defer t.hurry.Store(false)
	started := time.Now()
	t.chkFrom.Store(started.Unix())
	logf("index: reading %s", t.f.Name)
	var err error
	runLowPriority(func() { err = t.read() })
	if err != nil {
		if err != errReadStopped {
			logf("index: cannot save the index of %s: %v", t.f.Name, err)
		}
		if wasOverflow {
			t.lost()
		}
		return false
	}
	t.lastRead.Store(time.Now().UnixNano())
	t.ver.Add(1)
	logf("index: read %s: %d items in %s", t.f.Name, t.seen.Load(), time.Since(started).Round(time.Second))
	debug.FreeOSMemory()
	return true
}

func (t *liveTree) read() error {
	st := t.a.ix
	self := t.a.selfID()
	raw, err := st.newSpool(self, t.f.Name)
	if err != nil {
		return err
	}
	defer raw.remove()
	var tots []dirTot
	s := &treeScanner{t: t, max: liveMaxNodes, gate: t.gate, emit: raw.add, links: map[fileID]bool{}}
	var root dirTot
	mod := int64(0)
	if fi, err := os.Stat(t.f.Path); err == nil && fi.IsDir() {
		mod = fi.ModTime().Unix()
		root = s.dir(t.f.Path, "", false, &tots)
	} else {
		return fmt.Errorf("the folder %s cannot be opened", t.f.Path)
	}
	if s.err == nil {
		s.err = raw.close()
	}
	if s.err != nil {
		return s.err
	}
	if s.partial {
		logf("index: %s has more than %d items; Disk usage of it reads the disk", t.f.Name, liveMaxNodes)
	}
	// second pass: the folders' totals go on their entries, and the whole takes the place of
	// what was saved of this folder
	head := IndexEntry{P: t.f.Name, D: true, H: true, M: mod, T: root.disk, F: root.files, N: root.dirs, Q: t.sig, X: s.partial}
	next, fail := raw.reader()
	k := 0
	first := true
	select {
	case <-t.stop:
		return errReadStopped
	default:
	}
	return t.a.ixReplaceFolder(t.f.Name, func() (IndexEntry, bool, error) {
		if first {
			first = false
			return head, true, nil
		}
		e, ok := next()
		if !ok {
			return e, false, fail()
		}
		if e.D {
			if k < len(tots) {
				e.T, e.F, e.N = tots[k].disk, tots[k].files, tots[k].dirs
			}
			k++
		}
		return e, true, nil
	})
}

// apply reads the changed paths again and saves what changed, with the totals of the
// folders above.
func (t *liveTree) apply() {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	t.applyLocked()
}

// flush saves the changes waiting now, unless a read is under way (which may be paused).
func (t *liveTree) flush() {
	if t.wmu.TryLock() {
		defer t.wmu.Unlock()
		t.applyLocked()
	}
}

func (t *liveTree) applyLocked() {
	st, self := t.a.ix, t.a.selfID()
	head, ok := st.get(self, t.f.Name)
	if !ok || head.Q != t.sig {
		return // not read yet: the changes wait
	}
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
	sort.Slice(paths, func(i, j int) bool { return ixCmp(paths[i], paths[j]) < 0 }) // parents first
	c := &changes{t: t, st: st, node: self, set: map[string]*IndexEntry{}, dels: map[string]bool{}}
	runLowPriority(func() {
		for _, p := range paths {
			c.refresh(p, 0)
		}
	})
	if ops := c.ops(); len(ops) > 0 {
		if err := t.a.ixCommit(ops); err != nil {
			logf("index: cannot save the changes to %s: %v", t.f.Name, err)
			t.lost()
			return
		}
		t.ver.Add(1)
	}
}

// changes collects one round of edits on top of the saved index.
type changes struct {
	t    *liveTree
	st   *ixStore
	node string
	set  map[string]*IndexEntry // new or changed items
	dels map[string]bool        // removed, with everything below
	done []string               // folders read whole in this round
}

// get: an item as it is after the changes so far.
func (c *changes) get(p string) (IndexEntry, bool) {
	if e := c.set[p]; e != nil {
		return *e, true
	}
	if ixDeleted(p, c.dels) {
		return IndexEntry{}, false
	}
	return c.st.get(c.node, p)
}

// add puts a difference on every folder above p, up to the published folder itself.
func (c *changes) add(p string, d dirTot) {
	for {
		k := strings.LastIndexByte(p, '/')
		if k < 0 {
			return
		}
		p = p[:k]
		if e, ok := c.get(p); ok {
			e.T, e.F, e.N = e.T+d.disk, e.F+d.files, e.N+d.dirs
			c.set[p] = &e
		}
	}
}

// refresh brings one item (and, for a new folder, everything in it) up to date.
func (c *changes) refresh(rel string, depth int) {
	t := c.t
	if rel == "" || depth > 64 || excludedPath(t.f.Exclude, rel) {
		return
	}
	for _, d := range c.done {
		if ixUnder(rel, d) {
			return
		}
	}
	parts := strings.Split(rel, "/")
	if t.f.NoSub && len(parts) > 1 {
		return
	}
	// inside a housekeeping folder: it is measured again as a whole
	for i := 0; i < len(parts)-1; i++ {
		if housekeepingDir(parts[i]) {
			rel, parts = strings.Join(parts[:i+1], "/"), parts[:i+1]
			break
		}
	}
	parentRel, name := "", rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		parentRel, name = rel[:i], rel[i+1:]
	}
	p := t.f.Name + "/" + rel
	if parentRel != "" {
		if par, ok := c.get(t.f.Name + "/" + parentRel); !ok || !par.D {
			c.refresh(parentRel, depth+1) // a folder the index does not have yet
			return
		}
	}
	abs := filepath.Join(t.f.Path, filepath.FromSlash(rel))
	fi, err := os.Lstat(abs)
	old, had := c.get(p)
	if err == nil && had && old.D && fi.IsDir() && !old.H {
		// a folder already known: only its date; what is inside reports its own changes
		if m := fi.ModTime().Unix(); m != old.M {
			old.M = m
			c.set[p] = &old
		}
		return
	}
	var diff dirTot
	if had {
		if old.D {
			diff = dirTot{-old.T, -old.F, -old.N - 1}
		} else {
			diff = dirTot{disk: -(old.S + old.K), files: -1}
		}
	}
	var add []IndexEntry
	var tots []dirTot
	if err == nil && fi.Name() == name {
		s := &treeScanner{t: t, max: liveMaxBranch, emit: func(e IndexEntry) error { add = append(add, e); return nil }}
		got, ok := s.item(abs, rel, fi, false, &tots)
		if s.partial {
			t.lost()
			return
		}
		if ok {
			diff.disk, diff.files, diff.dirs = diff.disk+got.disk, diff.files+got.files, diff.dirs+got.dirs
		}
	}
	if had && len(add) == 1 && !add[0].D && !old.D {
		if old.S+old.K == 0 && old.S == add[0].S && old.S > 0 {
			add[0].K, diff.disk = old.K, 0 // a further link to a file already counted
		}
		if add[0] == old {
			return
		}
	}
	if had && old.D {
		c.dels[p] = true
		for q := range c.set {
			if ixUnder(q, p) {
				delete(c.set, q)
			}
		}
	} else if had && len(add) == 0 {
		c.dels[p] = true
		delete(c.set, p)
	}
	k := 0
	for i := range add {
		e := add[i]
		if e.D && k < len(tots) {
			e.T, e.F, e.N = tots[k].disk, tots[k].files, tots[k].dirs
			k++
		}
		c.set[e.P] = &e
	}
	if len(add) > 0 && add[0].D {
		c.done = append(c.done, rel)
	}
	if diff != (dirTot{}) {
		c.add(p, diff)
	}
}

func (c *changes) ops() []ixOp {
	ops := make([]ixOp, 0, len(c.dels)+len(c.set))
	for p := range c.dels {
		ops = append(ops, ixOp{P: p, Del: true})
	}
	for p, e := range c.set {
		ops = append(ops, ixOp{P: p, E: e})
	}
	return ops
}

// ---------- the loop of one folder ----------

func (t *liveTree) run() {
	w := startTreeWatch(t)
	t.wmu.Lock()
	t.w = w
	t.watching.Store(w != nil)
	t.wmu.Unlock()
	defer func() {
		if t.w != nil {
			t.w.close()
		}
	}()
	// what was saved of another path or other exclusions must not be shown
	if e, ok := t.a.ix.get(t.a.selfID(), t.f.Name); ok && e.Q != "" && e.Q != t.sig {
		t.a.ixDropFolder(t.f.Name)
	}
	t.full()
	tick := time.NewTicker(min(3*time.Second, liveApplyEvery))
	defer tick.Stop()
	var tried, applied time.Time
	for {
		select {
		case <-t.stop:
			return
		case <-t.rescan:
			t.hurry.Store(true)
			tried = time.Now()
			t.full()
		case <-tick.C:
			last := t.lastRead.Load()
			age := time.Since(time.Unix(0, last))
			t.pmu.Lock()
			ov, pend := t.overflow, len(t.pending) > 0
			t.pmu.Unlock()
			// the safety net: changes notices cannot see (a file that grew without being
			// closed; changes while Action Tunnel was not running are caught by the first read)
			due := 24 * time.Hour
			if t.w != nil && !t.watching.Load() {
				due = 30 * time.Minute
			}
			again := last == 0 || (ov && age > time.Hour) || (age > due && (t.idle == nil || t.idle()))
			if again && time.Since(tried) > 10*time.Minute {
				tried = time.Now()
				t.full()
				continue
			}
			if pend && time.Since(applied) >= liveApplyEvery {
				applied = time.Now()
				t.apply()
			}
		}
	}
}

// ---------- all published folders ----------

type liveIndexes struct {
	mu    sync.Mutex
	a     *App
	trees map[string]*liveTree // by folder name
}

var live = &liveIndexes{trees: map[string]*liveTree{}}

func folderSig(f Folder) string {
	return f.Path + "\x00" + strings.Join(f.Exclude, "\x00") + "\x00" + map[bool]string{true: "1", false: "0"}[f.NoSub]
}

// sync starts a tree for every published folder and ends those no longer published.
func (l *liveIndexes) sync(a *App, folders []Folder, idle func() bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.a = a
	want := map[string]Folder{}
	for _, f := range folders {
		want[f.Name] = f
	}
	for name, t := range l.trees {
		if f, ok := want[name]; !ok || ixHash(folderSig(f)) != t.sig || t.a != a {
			close(t.stop)
			delete(l.trees, name)
		}
	}
	for name, f := range want {
		if l.trees[name] == nil {
			t := newLiveTree(a, f, idle)
			l.trees[name] = t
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

// rescanAll reads every folder again and waits (the "Update index" button).
func (l *liveIndexes) rescanAll() {
	var wg sync.WaitGroup
	for _, t := range l.all() {
		wg.Add(1)
		go func(t *liveTree) {
			defer wg.Done()
			// a read already under way is hurried along, then one more is made
			before := time.Now().UnixNano()
			t.hurry.Store(true)
			select {
			case t.rescan <- true:
			default:
			}
			for i := 0; i < 7200; i++ {
				if t.lastRead.Load() > before && !t.reading.Load() {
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

// saved gives the tree and the folder's own entry when it has a complete saved index.
func (l *liveIndexes) saved(folder string) (*liveTree, IndexEntry, bool) {
	t := l.get(folder)
	if t == nil {
		return nil, IndexEntry{}, false
	}
	e, ok := t.a.ix.get(t.a.selfID(), folder)
	return t, e, ok && e.Q == t.sig && !e.X
}

// why says, in a sentence for Disk usage, why a folder is measured by reading the disk.
func (l *liveIndexes) why(folder string) string {
	t := l.get(folder)
	if t == nil {
		return ""
	}
	if e, ok := t.a.ix.get(t.a.selfID(), folder); ok && e.Q == t.sig && e.X {
		return fmt.Sprintf("it has more than %d files and folders, too many to index", liveMaxNodes)
	}
	switch {
	case t.paused.Load():
		return fmt.Sprintf("its index is still being built (%d items so far) and is paused while the device is busy", t.seen.Load())
	case t.reading.Load():
		return fmt.Sprintf("its index is still being built (%d items so far)", t.seen.Load())
	}
	return "its index has not been built yet"
}

// usage answers Disk usage for a folder (rel) of a published folder from the saved index;
// nil when that is not complete.
func (l *liveIndexes) usage(folder, rel string, fresh bool) *usageResult {
	t, _, ok := l.saved(folder)
	if !ok {
		return nil
	}
	// the saved sizes are answered at once; only "Measure again" and a delete (fresh) wait
	// a moment for the check
	done := t.refresh(rel, fresh)
	if fresh {
		if done != nil {
			select {
			case <-done:
				done = nil
			case <-time.After(2 * time.Second):
			}
		}
		t.flush()
	}
	p := folder
	if rel = cleanRel(rel); rel != "" {
		p += "/" + rel
	}
	res, ok := t.a.ix.usageOf(t.a.selfID(), p)
	if !ok {
		return nil
	}
	res.At = time.Now().Unix()
	res.Updating = unfinished(done)
	if m := t.a.ix.meta(t.a.selfID()); m != nil {
		res.IndexAt = m.At
	}
	return res
}

// dirSizes gives the total size of each folder directly in rel (for the file list), as
// saved; updating: a check is under way and may change them.
func (l *liveIndexes) dirSizes(folder, rel string) (sizes map[string]int64, updating bool) {
	t, _, ok := l.saved(folder)
	if !ok {
		return nil, false
	}
	p := folder
	if rel = cleanRel(rel); rel != "" {
		p += "/" + rel
	}
	done := t.refresh(rel, false)
	out := map[string]int64{}
	t.a.ix.children(t.a.selfID(), p, func(name string, e IndexEntry) {
		if e.D {
			out[name] = e.T
		}
	})
	return out, unfinished(done)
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
	return ixUsage(ix.At, folder, p, func(prefix string, fn func(IndexEntry) bool) {
		for _, e := range ix.Entries {
			if ixUnder(e.P, prefix) && !fn(e) {
				return
			}
		}
	})
}

// ixUsage answers Disk usage for a folder from saved index items (scan: those at or below a path).
func ixUsage(at int64, folder, p string, scan func(prefix string, fn func(IndexEntry) bool)) *usageResult {
	prefix := folder + "/"
	if p = cleanRel(p); p != "" {
		prefix += p + "/"
	}
	res := &usageResult{Path: "/" + p, Items: []usageItem{}, At: at, Indexed: true, IndexAt: at, Stored: true}
	pos := map[string]int{}
	sums := map[string]int64{} // files below each child, for indexes from before folder totals
	scan(strings.TrimSuffix(prefix, "/"), func(e IndexEntry) bool {
		rest, ok := strings.CutPrefix(e.P, prefix)
		if !ok || rest == "" {
			return true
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
			return true
		}
		_ = below
		if e.D {
			res.Dirs++
		} else {
			it.Files++
			sums[top] += e.S
		}
		return true
	})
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
