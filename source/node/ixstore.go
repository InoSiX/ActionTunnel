package main

// ---------- folder index copies on disk (0.9.4) ----------
//
// Each device's index of its shared folders (files.go, liveindex.go) is kept on disk in
// small sealed pieces ("chunks") of up to ixChunkN items, sorted by path, under
// <data>/ix/<device>/. Only a small description of each copy (meta.dat: the chunks and the
// first path in each) stays in memory; search, browsing a sleeping device, Disk usage and
// the duplicate finder read the pieces they need when they are asked, one at a time.
//
// A change touches only the pieces it falls in: those are read, changed and written again
// under new names, then the description is saved and the old pieces removed (so a crash
// leaves the last good copy). Every device keeps its own index this way, and a log of the
// changes it made (ixjournal.go), so the Primary and Secondary Cluster Masters, which keep
// a copy of every device's index, fetch only what changed since the version they hold.
//
// Paths are ordered component by component ("a", "a/x", "a-b"): the order a folder tree is
// read in, so everything below a folder is one run of items.

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ixChunkN = 4096

type ixChunk struct {
	F    string `json:"f"` // the first path in it
	N    int    `json:"n"`
	File string `json:"file"`
}

type ixMeta struct {
	Node  string `json:"node"`
	Base  string `json:"base"` // changes with every full rebuild of the source's index
	Ver   int64  `json:"ver"`  // the source's version this copy is at
	At    int64  `json:"at"`   // when the source last changed
	Count int64  `json:"count"`
	Seq   int64  `json:"seq"` // names new chunk files
	// the shared folders in it (kept for this device's own index: one no longer shared is
	// removed from it)
	Folders []string  `json:"folders,omitempty"`
	Chunks  []ixChunk `json:"chunks"`
}

// ixOp is one change: Del removes P and everything below it; otherwise E is put at P.
type ixOp struct {
	P   string      `json:"p"`
	Del bool        `json:"del,omitempty"`
	E   *IndexEntry `json:"e,omitempty"`
}

type ixStore struct {
	dir   string
	key   []byte
	mu    sync.Mutex
	metas map[string]*ixMeta // replaced whole, never changed in place
	locks map[string]*sync.RWMutex
}

func newIxStore(dataDir string, key []byte) *ixStore {
	s := &ixStore{dir: filepath.Join(dataDir, "ix"), key: key, metas: map[string]*ixMeta{}, locks: map[string]*sync.RWMutex{}}
	ents, _ := os.ReadDir(s.dir)
	for _, e := range ents {
		if !e.IsDir() || strings.Contains(e.Name(), ".") {
			if strings.HasSuffix(e.Name(), ".new") || strings.HasSuffix(e.Name(), ".old") {
				os.RemoveAll(filepath.Join(s.dir, e.Name())) // an interrupted full write
			}
			continue
		}
		var m ixMeta
		if s.readSealed(filepath.Join(s.dir, e.Name(), "meta.dat"), &m) == nil && m.Node == e.Name() {
			s.metas[m.Node] = &m
			s.tidy(&m)
		}
	}
	return s
}

func (s *ixStore) lock(node string) *sync.RWMutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[node]
	if l == nil {
		l = &sync.RWMutex{}
		s.locks[node] = l
	}
	return l
}

// meta: the copy of node, or nil.
func (s *ixStore) meta(node string) *ixMeta {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.metas[node]
}

func (s *ixStore) nodes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.metas))
	for id := range s.metas {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *ixStore) setMeta(m *ixMeta) {
	s.mu.Lock()
	s.metas[m.Node] = m
	s.mu.Unlock()
}

// drop removes the copy of node.
func (s *ixStore) drop(node string) {
	l := s.lock(node)
	l.Lock()
	defer l.Unlock()
	s.mu.Lock()
	delete(s.metas, node)
	s.mu.Unlock()
	os.RemoveAll(filepath.Join(s.dir, node))
}

// tidy removes chunk files the description does not name (left by an interrupted change).
func (s *ixStore) tidy(m *ixMeta) {
	keep := map[string]bool{"meta.dat": true, "meta.dat.bak": true, "journal.log": true}
	for _, c := range m.Chunks {
		keep[c.File] = true
	}
	d := filepath.Join(s.dir, m.Node)
	ents, _ := os.ReadDir(d)
	for _, e := range ents {
		if !keep[e.Name()] {
			os.Remove(filepath.Join(d, e.Name()))
		}
	}
}

// ---- sealed files ----

func (s *ixStore) writeSealed(file string, v any) error {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gz).Encode(v); err != nil {
		return err
	}
	gz.Close()
	b, err := sealErr(s.key, buf.Bytes())
	if err != nil {
		return err
	}
	tmp, err := writeTempSynced(filepath.Dir(file), filepath.Base(file)+".tmp-*", b)
	if err != nil {
		return err
	}
	if filepath.Base(file) == "meta.dat" {
		if _, err := os.Stat(file); err == nil {
			os.Rename(file, file+".bak")
		}
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (s *ixStore) readSealed(file string, v any) error {
	b, err := os.ReadFile(file)
	if err != nil && filepath.Base(file) == "meta.dat" {
		b, err = os.ReadFile(file + ".bak")
	}
	if err != nil {
		return err
	}
	p, err := unseal(s.key, b)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(p))
	if err != nil {
		return err
	}
	defer gz.Close()
	return json.NewDecoder(gz).Decode(v)
}

// readChunk reads one piece. Pieces read lately stay in memory for a short while
// (ixCacheMax items at most, dropped two minutes after their last use), so typing a search
// does not read the disk on every key; nothing stays once the searching stops. A piece is
// never changed under its name, so a kept one is always right.
func (s *ixStore) readChunk(node string, c ixChunk) ([]IndexEntry, error) {
	key := filepath.Join(s.dir, node, c.File)
	ixCache.Lock()
	if x := ixCache.m[key]; x != nil {
		x.used = time.Now()
		ixCache.Unlock()
		return x.es, nil
	}
	ixCache.Unlock()
	var es []IndexEntry
	if err := s.readSealed(filepath.Join(s.dir, node, c.File), &es); err != nil {
		return nil, err
	}
	ixCache.Lock()
	defer ixCache.Unlock()
	if ixCache.m == nil {
		ixCache.m = map[string]*ixCached{}
		go ixCacheJanitor()
	}
	// Two readers can miss on the same piece at once: count it only once, or the total
	// creeps up until it no longer matches what is kept.
	if x := ixCache.m[key]; x != nil {
		ixCache.n -= len(x.es)
		delete(ixCache.m, key)
	}
	for ixCache.n+len(es) > ixCacheMax && len(ixCache.m) > 0 {
		// The first entry counts as the oldest until an older one turns up. Windows' clock
		// is coarse, so a piece used this very tick is not "before" now.
		old, at := "", time.Time{}
		for k, x := range ixCache.m {
			if at.IsZero() || x.used.Before(at) {
				old, at = k, x.used
			}
		}
		ixCache.n -= len(ixCache.m[old].es)
		delete(ixCache.m, old)
	}
	ixCache.m[key] = &ixCached{es: es, used: time.Now()}
	ixCache.n += len(es)
	return es, nil
}

const ixCacheMax = 300000

type ixCached struct {
	es   []IndexEntry
	used time.Time
}

var ixCache struct {
	sync.Mutex
	m map[string]*ixCached
	n int
}

func ixCacheJanitor() {
	for {
		time.Sleep(30 * time.Second)
		ixCache.Lock()
		for k, x := range ixCache.m {
			if time.Since(x.used) > 2*time.Minute {
				ixCache.n -= len(x.es)
				delete(ixCache.m, k)
			}
		}
		ixCache.Unlock()
	}
}

// ---- order ----

// ixCmp orders paths component by component: '/' sorts before every other character.
func ixCmp(a, b string) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		x, y := a[i], b[i]
		if x == y {
			continue
		}
		if x == '/' {
			x = 0
		}
		if y == '/' {
			y = 0
		}
		if x < y {
			return -1
		}
		return 1
	}
	return len(a) - len(b)
}

func ixUnder(p, prefix string) bool {
	return prefix == "" || p == prefix || (len(p) > len(prefix) && p[len(prefix)] == '/' && strings.HasPrefix(p, prefix))
}

// chunkFor: the chunk p belongs in (the last whose first path is not after p).
func chunkFor(cs []ixChunk, p string) int {
	k := sort.Search(len(cs), func(i int) bool { return ixCmp(cs[i].F, p) > 0 })
	return max(0, k-1)
}

// ---- reading ----

// scan calls fn for every item at or below prefix ("" = all), in order, until fn says stop.
func (s *ixStore) scan(node, prefix string, fn func(e IndexEntry) bool) error {
	if s == nil {
		return errors.New("no index")
	}
	l := s.lock(node)
	l.RLock()
	defer l.RUnlock()
	m := s.meta(node)
	if m == nil {
		return errors.New("no saved index of that device")
	}
	start := 0
	if prefix != "" {
		start = chunkFor(m.Chunks, prefix)
	}
	for _, c := range m.Chunks[start:] {
		if prefix != "" && ixCmp(c.F, prefix) > 0 && !ixUnder(c.F, prefix) {
			return nil
		}
		es, err := s.readChunk(node, c)
		if err != nil {
			return err
		}
		for _, e := range es {
			if prefix != "" {
				if !ixUnder(e.P, prefix) {
					if ixCmp(e.P, prefix) > 0 {
						return nil
					}
					continue
				}
			}
			if !fn(e) {
				return nil
			}
		}
	}
	return nil
}

// ---- writing ----

func ixNewBase() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// replaceAll writes a whole new copy of node from next (items in order).
func (s *ixStore) replaceAll(node, base string, ver, at int64, next func() (IndexEntry, bool)) error {
	l := s.lock(node)
	l.Lock()
	defer l.Unlock()
	nd := filepath.Join(s.dir, node+".new")
	os.RemoveAll(nd)
	if err := os.MkdirAll(nd, 0o700); err != nil {
		return err
	}
	m := &ixMeta{Node: node, Base: base, Ver: ver, At: at}
	tag := ixNewBase()[:6] // names never used before, so a piece kept in memory is never stale
	buf := make([]IndexEntry, 0, ixChunkN)
	last := ""
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		m.Seq++
		c := ixChunk{F: buf[0].P, N: len(buf), File: "c" + strconv.FormatInt(m.Seq, 10) + "-" + tag + ".dat"}
		if err := s.writeSealed(filepath.Join(nd, c.File), buf); err != nil {
			return err
		}
		m.Chunks = append(m.Chunks, c)
		m.Count += int64(len(buf))
		buf = buf[:0]
		return nil
	}
	for {
		e, ok := next()
		if !ok {
			break
		}
		if last != "" && ixCmp(e.P, last) <= 0 {
			continue // out of order or repeated: never from a well-formed source
		}
		last = e.P
		buf = append(buf, e)
		if len(buf) == ixChunkN {
			if err := flush(); err != nil {
				os.RemoveAll(nd)
				return err
			}
		}
	}
	if err := flush(); err != nil {
		os.RemoveAll(nd)
		return err
	}
	if err := s.writeSealed(filepath.Join(nd, "meta.dat"), m); err != nil {
		os.RemoveAll(nd)
		return err
	}
	cur := filepath.Join(s.dir, node)
	old := filepath.Join(s.dir, node+".old")
	os.RemoveAll(old)
	if _, err := os.Stat(cur); err == nil {
		if err := os.Rename(cur, old); err != nil {
			os.RemoveAll(nd)
			return err
		}
	}
	if err := os.Rename(nd, cur); err != nil {
		os.Rename(old, cur)
		return err
	}
	// the change log belongs to the device itself; a full write of its own index keeps it
	if b, err := os.ReadFile(filepath.Join(old, "journal.log")); err == nil {
		os.WriteFile(filepath.Join(cur, "journal.log"), b, 0o600)
	}
	os.RemoveAll(old)
	s.setMeta(m)
	return nil
}

// replaceSlice: replaceAll from a slice (sorted here).
func (s *ixStore) replaceSlice(node, base string, ver, at int64, es []IndexEntry) error {
	sort.SliceStable(es, func(i, j int) bool { return ixCmp(es[i].P, es[j].P) < 0 })
	k := 0
	return s.replaceAll(node, base, ver, at, func() (IndexEntry, bool) {
		if k >= len(es) {
			return IndexEntry{}, false
		}
		k++
		return es[k-1], true
	})
}

// apply makes the changes in ops to the copy of node and moves it to version ver; only the
// chunks the changes fall in are written again.
func (s *ixStore) apply(node string, ver, at int64, ops []ixOp) error {
	l := s.lock(node)
	l.Lock()
	defer l.Unlock()
	old := s.meta(node)
	if old == nil {
		return errors.New("no saved index of that device")
	}
	m := *old
	m.Ver, m.At = ver, at
	m.Chunks = append([]ixChunk{}, old.Chunks...)
	if len(ops) == 0 {
		if err := s.writeSealed(filepath.Join(s.dir, node, "meta.dat"), &m); err != nil {
			return err
		}
		s.setMeta(&m)
		return nil
	}
	cs := m.Chunks
	tag := ixNewBase()[:6]
	// which chunks each change touches
	touched := make([]bool, max(1, len(cs)))
	opAt := make([]int, len(ops))
	for i, op := range ops {
		k := 0
		if len(cs) > 0 {
			k = chunkFor(cs, op.P)
		}
		opAt[i] = k
		touched[k] = true
		if op.Del && len(cs) > 0 {
			ub := op.P + "\x01" // above everything below op.P (ixCmp maps '/' to 0)
			for j := k + 1; j < len(cs) && ixCmp(cs[j].F, ub) < 0; j++ {
				touched[j] = true
			}
		}
	}
	var out []ixChunk
	var gone []string
	for i := 0; i < len(touched); {
		if !touched[i] {
			out = append(out, cs[i])
			i++
			continue
		}
		j := i
		for j < len(touched) && touched[j] {
			j++
		}
		// the run i..j-1: read it, change it, cut it again
		var es []IndexEntry
		for k := i; k < j && k < len(cs); k++ {
			var x []IndexEntry // read past the cache: a change must not fill memory
			if err := s.readSealed(filepath.Join(s.dir, node, cs[k].File), &x); err != nil {
				return err
			}
			es = append(es, x...)
			gone = append(gone, cs[k].File)
		}
		dels := map[string]bool{}
		puts := map[string]IndexEntry{}
		for n, op := range ops {
			if opAt[n] < i || opAt[n] >= j {
				continue
			}
			if op.Del {
				dels[op.P] = true
				for p := range puts {
					if ixUnder(p, op.P) {
						delete(puts, p)
					}
				}
			} else if op.E != nil {
				e := *op.E
				e.P = op.P
				puts[op.P] = e
			}
		}
		kept := es[:0]
		for _, e := range es {
			if _, put := puts[e.P]; put || ixDeleted(e.P, dels) {
				continue
			}
			kept = append(kept, e)
		}
		add := make([]IndexEntry, 0, len(puts))
		for _, e := range puts {
			add = append(add, e)
		}
		sort.Slice(add, func(a, b int) bool { return ixCmp(add[a].P, add[b].P) < 0 })
		merged := make([]IndexEntry, 0, len(kept)+len(add))
		a, b := 0, 0
		for a < len(kept) || b < len(add) {
			if b >= len(add) || (a < len(kept) && ixCmp(kept[a].P, add[b].P) < 0) {
				merged = append(merged, kept[a])
				a++
			} else {
				merged = append(merged, add[b])
				b++
			}
		}
		for len(merged) > 0 {
			n := min(len(merged), ixChunkN)
			if len(merged) > ixChunkN && len(merged) < 2*ixChunkN {
				n = len(merged) / 2 // two even pieces rather than a full one and a scrap
			}
			m.Seq++
			c := ixChunk{F: merged[0].P, N: n, File: "c" + strconv.FormatInt(m.Seq, 10) + "-" + tag + ".dat"}
			if err := s.writeSealed(filepath.Join(s.dir, node, c.File), merged[:n]); err != nil {
				return err
			}
			out = append(out, c)
			merged = merged[n:]
		}
		i = j
	}
	m.Chunks = out
	m.Count = 0
	for _, c := range out {
		m.Count += int64(c.N)
	}
	if err := s.writeSealed(filepath.Join(s.dir, node, "meta.dat"), &m); err != nil {
		return err
	}
	s.setMeta(&m)
	for _, f := range gone {
		os.Remove(filepath.Join(s.dir, node, f))
	}
	return nil
}

// ixDeleted: p or a folder above it is in dels.
func ixDeleted(p string, dels map[string]bool) bool {
	if len(dels) == 0 {
		return false
	}
	for {
		if dels[p] {
			return true
		}
		k := strings.LastIndexByte(p, '/')
		if k < 0 {
			return false
		}
		p = p[:k]
	}
}

// ixDiff gives the changes that turn the items at or below prefix in the copy of node into
// cur (in order). A folder that is gone is one change for it and everything below.
func (s *ixStore) ixDiff(node, prefix string, cur []IndexEntry) ([]ixOp, error) {
	var ops []ixOp
	j := 0
	gone := ""
	err := s.scan(node, prefix, func(e IndexEntry) bool {
		if gone != "" && ixUnder(e.P, gone) {
			return true
		}
		gone = ""
		for j < len(cur) && ixCmp(cur[j].P, e.P) < 0 {
			x := cur[j]
			ops = append(ops, ixOp{P: x.P, E: &x})
			j++
		}
		if j < len(cur) && cur[j].P == e.P {
			if x := cur[j]; x != e {
				ops = append(ops, ixOp{P: x.P, E: &x})
			}
			j++
			return true
		}
		ops = append(ops, ixOp{P: e.P, Del: true})
		if e.D {
			gone = e.P
		}
		return true
	})
	if err != nil && s.meta(node) != nil {
		return nil, err
	}
	for ; j < len(cur); j++ {
		x := cur[j]
		ops = append(ops, ixOp{P: x.P, E: &x})
	}
	return ops, nil
}
