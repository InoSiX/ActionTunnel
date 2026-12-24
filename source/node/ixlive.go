package main

// ---------- the saved index as this device's live index (1.0.8) ----------
//
// Single items, the items directly in a folder, and replacing one folder's run of items,
// all without holding the index in memory.

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ixRebaseOps: past this many changes in one go, keepers fetch the whole index again.
const ixRebaseOps = 20000

// cursor walks the saved index of one device by seeking; the caller holds its read lock.
type ixCursor struct {
	s    *ixStore
	node string
	cs   []ixChunk
	at   int // the piece in es
	es   []IndexEntry
}

// seek gives the first item at or after p.
func (c *ixCursor) seek(p string) (IndexEntry, bool) {
	if len(c.cs) == 0 {
		return IndexEntry{}, false
	}
	for k := chunkFor(c.cs, p); k < len(c.cs); k++ {
		if k != c.at || c.es == nil {
			es, err := c.s.readChunk(c.node, c.cs[k])
			if err != nil {
				return IndexEntry{}, false
			}
			c.at, c.es = k, es
		}
		if i := sort.Search(len(c.es), func(i int) bool { return ixCmp(c.es[i].P, p) >= 0 }); i < len(c.es) {
			return c.es[i], true
		}
	}
	return IndexEntry{}, false
}

func (s *ixStore) cursor(node string) (*ixCursor, func()) {
	l := s.lock(node)
	l.RLock()
	c := &ixCursor{s: s, node: node}
	if m := s.meta(node); m != nil {
		c.cs = m.Chunks
	}
	return c, l.RUnlock
}

// get: the item at p.
func (s *ixStore) get(node, p string) (IndexEntry, bool) {
	c, done := s.cursor(node)
	defer done()
	e, ok := c.seek(p)
	return e, ok && e.P == p
}

// children calls fn for every item directly in the folder prefix, jumping over what is
// below each, so only the pieces holding them are read.
func (s *ixStore) children(node, prefix string, fn func(name string, e IndexEntry)) {
	c, done := s.cursor(node)
	defer done()
	p := prefix + "/"
	for {
		e, ok := c.seek(p)
		if !ok {
			return
		}
		name, under := strings.CutPrefix(e.P, prefix+"/")
		if !under {
			return
		}
		if i := strings.IndexByte(name, '/'); i >= 0 {
			p = prefix + "/" + name[:i] + "\x01"
			continue
		}
		fn(name, e)
		p = e.P + "\x01" // above everything below e
	}
}

// usageOf answers Disk usage for a folder from the totals on the saved items; ok is false
// when the copy has no totals for it (made before 1.0.8).
func (s *ixStore) usageOf(node, prefix string) (*usageResult, bool) {
	top, ok := s.get(node, prefix)
	if !ok || !top.D || (top.F == 0 && top.N == 0 && top.T != 0) {
		return nil, false
	}
	if root, ok := s.get(node, strings.SplitN(prefix, "/", 2)[0]); !ok || root.Q == "" || root.X {
		return nil, false
	}
	res := &usageResult{Items: []usageItem{}, Total: top.T, Files: top.F, Dirs: top.N, Indexed: true}
	s.children(node, prefix, func(name string, e IndexEntry) {
		it := usageItem{Name: name, Dir: e.D, Mod: e.M, Size: e.S + e.K, Files: 1}
		if e.D {
			it.Size, it.Files = e.T, e.F
		}
		res.Items = append(res.Items, it)
	})
	sort.SliceStable(res.Items, func(i, j int) bool { return res.Items[i].Size > res.Items[j].Size })
	return res, true
}

// ---- a read in progress ----

// spool holds the items of a read in pieces on disk until it is complete.
type ixSpool struct {
	s     *ixStore
	dir   string
	buf   []IndexEntry
	files []string
}

func (s *ixStore) newSpool(node, folder string) (*ixSpool, error) {
	d := filepath.Join(s.dir, node+"."+ixHash(folder)+".new") // removed at start if left over
	os.RemoveAll(d)
	return &ixSpool{s: s, dir: d}, os.MkdirAll(d, 0o700)
}

func (p *ixSpool) add(e IndexEntry) error {
	p.buf = append(p.buf, e)
	if len(p.buf) >= ixChunkN {
		return p.close()
	}
	return nil
}

func (p *ixSpool) close() error {
	if len(p.buf) == 0 {
		return nil
	}
	f := filepath.Join(p.dir, strconv.Itoa(len(p.files))+".dat")
	if err := p.s.writeSealed(f, p.buf); err != nil {
		return err
	}
	p.files = append(p.files, f)
	p.buf = p.buf[:0]
	return nil
}

func (p *ixSpool) reader() (func() (IndexEntry, bool), func() error) {
	var es []IndexEntry
	var err error
	i := 0
	return func() (IndexEntry, bool) {
		for len(es) == 0 {
			if i >= len(p.files) || err != nil {
				return IndexEntry{}, false
			}
			es = nil
			err = p.s.readSealed(p.files[i], &es)
			i++
		}
		e := es[0]
		es = es[1:]
		return e, true
	}, func() error { return err }
}

func (p *ixSpool) remove() { os.RemoveAll(p.dir) }

// ---- writing this device's own index ----

func (a *App) selfID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.node.NodeID
}

// ownMetaLocked makes sure this device has a saved index to change. Caller holds ownIx.
func (a *App) ownMetaLocked() (*ixMeta, error) {
	self := a.selfID()
	if m := a.ix.meta(self); m != nil && m.Base != "" {
		return m, nil
	}
	if err := a.ix.replaceSlice(self, ixNewBase(), 1, time.Now().Unix(), nil); err != nil {
		return nil, err
	}
	os.Remove(a.journalFile())
	ownIx.loaded = false
	return a.ix.meta(self), nil
}

// ixCommit saves changes to this device's index and logs them for the keepers.
func (a *App) ixCommit(ops []ixOp) error {
	ownIx.Lock()
	defer ownIx.Unlock()
	m, err := a.ownMetaLocked()
	if err != nil {
		return err
	}
	a.loadJournalLocked(m.Base)
	nv := m.Ver + 1
	if err := a.ix.apply(m.Node, nv, time.Now().Unix(), ops); err != nil {
		return err
	}
	a.appendJournalLocked(ixBatch{Ver: nv, Ops: ops})
	return nil
}

// ixDropFolder removes one folder from this device's index.
func (a *App) ixDropFolder(name string) {
	if _, ok := a.ix.get(a.selfID(), name); !ok {
		found := false
		a.ix.scan(a.selfID(), name, func(IndexEntry) bool { found = true; return false })
		if !found {
			return
		}
	}
	if err := a.ixCommit([]ixOp{{P: name, Del: true}}); err != nil {
		logf("index: cannot remove %s from the saved index: %v", name, err)
	}
}

// ixReplaceFolder puts the items from next (in order, the folder's own first) in the place
// of everything saved of that folder. Only the pieces being read and written are in memory.
func (a *App) ixReplaceFolder(name string, next func() (IndexEntry, bool, error)) error {
	ownIx.Lock()
	defer ownIx.Unlock()
	old, err := a.ownMetaLocked()
	if err != nil {
		return err
	}
	a.loadJournalLocked(old.Base)
	s, node := a.ix, old.Node
	// the pieces that hold the folder now: cs[lo:hi]
	cs := old.Chunks
	lo, hi := 0, 0
	if len(cs) > 0 {
		lo = chunkFor(cs, name)
		hi = lo + 1
		for hi < len(cs) && ixCmp(cs[hi].F, name+"\x01") < 0 {
			hi++
		}
	}
	m := *old
	m.Ver, m.At = old.Ver+1, time.Now().Unix()
	tag := ixNewBase()[:6]
	var made, out []ixChunk
	ok := false
	defer func() {
		if !ok {
			for _, c := range made {
				os.Remove(filepath.Join(s.dir, node, c.File))
			}
		}
	}()
	buf := make([]IndexEntry, 0, ixChunkN)
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		m.Seq++
		c := ixChunk{F: buf[0].P, N: len(buf), File: "c" + strconv.FormatInt(m.Seq, 10) + "-" + tag + ".dat"}
		made = append(made, c)
		if err := s.writeSealed(filepath.Join(s.dir, node, c.File), buf); err != nil {
			return err
		}
		buf = buf[:0]
		return nil
	}
	put := func(e IndexEntry) error {
		buf = append(buf, e)
		if len(buf) == ixChunkN {
			return flush()
		}
		return nil
	}
	// the old pieces, one at a time: what comes before the folder is kept, its old items are
	// compared with the new ones, what comes after waits for the end
	var es, after []IndexEntry
	k := lo
	peek := func() (IndexEntry, bool, error) {
		for len(es) == 0 {
			if k >= hi {
				return IndexEntry{}, false, nil
			}
			es = nil
			if err := s.readSealed(filepath.Join(s.dir, node, cs[k].File), &es); err != nil {
				return IndexEntry{}, false, err
			}
			k++
		}
		return es[0], true, nil
	}
	var ops []ixOp
	rebase := false
	note := func(op ixOp) {
		if rebase {
			return
		}
		if ops = append(ops, op); len(ops) > ixRebaseOps {
			ops, rebase = nil, true
		}
	}
	for {
		e, has, err := peek()
		if err != nil {
			return err
		}
		if !has || ixCmp(e.P, name) >= 0 {
			break
		}
		if err := put(e); err != nil {
			return err
		}
		es = es[1:]
	}
	gone := "" // a removed folder: one change covers what was in it
	oldBefore := func(p string) error {
		for {
			e, has, err := peek()
			if err != nil || !has || !ixUnder(e.P, name) || (p != "" && ixCmp(e.P, p) >= 0) {
				return err
			}
			if gone == "" || !ixUnder(e.P, gone) {
				note(ixOp{P: e.P, Del: true})
				gone = e.P
			}
			es = es[1:]
		}
	}
	for {
		e, has, err := next()
		if err != nil {
			return err
		}
		if !has {
			break
		}
		if err := oldBefore(e.P); err != nil {
			return err
		}
		o, had, err := peek()
		if err != nil {
			return err
		}
		if had && o.P == e.P {
			es = es[1:]
			if o != e {
				x := e
				note(ixOp{P: e.P, E: &x})
			}
		} else {
			x := e
			note(ixOp{P: e.P, E: &x})
		}
		if err := put(e); err != nil {
			return err
		}
	}
	if err := oldBefore(""); err != nil {
		return err
	}
	for {
		e, has, err := peek()
		if err != nil {
			return err
		}
		if !has {
			break
		}
		after = append(after, e)
		es = es[1:]
	}
	for _, e := range after {
		if err := put(e); err != nil {
			return err
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if !rebase && len(ops) == 0 && len(cs) > 0 {
		return nil // nothing changed
	}
	out = append(out, cs[:lo]...)
	out = append(out, made...)
	out = append(out, cs[hi:]...)
	m.Chunks, m.Count = out, 0
	for _, c := range out {
		m.Count += int64(c.N)
	}
	if rebase {
		m.Base = ixNewBase()
	}
	l := s.lock(node)
	l.Lock()
	defer l.Unlock()
	if err := s.writeSealed(filepath.Join(s.dir, node, "meta.dat"), &m); err != nil {
		return err
	}
	ok = true
	s.setMeta(&m)
	for _, c := range cs[lo:hi] {
		os.Remove(filepath.Join(s.dir, node, c.File))
	}
	if rebase {
		os.Remove(a.journalFile())
		ownIx.loaded = false
	} else {
		a.appendJournalLocked(ixBatch{Ver: m.Ver, Ops: ops})
	}
	return nil
}
