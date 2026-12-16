package main

// ---------- keeping the folder index copies current (0.9.4) ----------
//
// Every device keeps its own index on disk (ixstore.go). When its folders change it works
// out what changed against what it saved, saves only that, and adds it to a change log
// (journal.log next to the index, the last ixJournalMax changes). The Primary Cluster
// Master, and the Secondary when one is chosen by hand (diskKeepersLocked), keep a copy of
// every device's index and ask each device for the changes since the version they hold:
//
//   GET /api/peer/index?v=2&base=&ver=   gzip, one JSON value per line: a header
//       {node, base, ver, at, mode}, then the items (mode "full") or the changes ("delta").
//       304 when the copy is current. A copy older than the log, or of another rebuild of
//       the index (base differs), gets the whole index once.
//   GET /api/peer/index?since=           the whole index as before 0.9.4 (older devices).
//   ?node=<id>                           a copy this device keeps of a sleeping device.
//
// Other devices keep no copies; a page that asks one of them about a sleeping device is
// answered by a keeper (ixForward). Nothing is held in memory between requests.

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const ixJournalMax = 500000 // changes kept in the log

type ixBatch struct {
	Ver int64  `json:"ver"`
	Ops []ixOp `json:"ops"`
}

// own index: one refresh at a time; the change log in memory (it is also on disk)
var ownIx struct {
	sync.Mutex
	base    string
	journal []ixBatch
	nOps    int
	loaded  bool
	saved   map[string]int64 // each folder's tree version when it was last saved
}

func (a *App) journalFile() string {
	return filepath.Join(a.ix.dir, a.node.NodeID, "journal.log")
}

// loadJournalLocked reads the change log once (records: length, sealed JSON batch).
func (a *App) loadJournalLocked(base string) {
	if ownIx.loaded && ownIx.base == base {
		return
	}
	ownIx.loaded, ownIx.base, ownIx.journal, ownIx.nOps = true, base, nil, 0
	f, err := os.Open(a.journalFile())
	if err != nil {
		return
	}
	defer f.Close()
	rd := bufio.NewReader(f)
	for {
		var n uint32
		if binary.Read(rd, binary.BigEndian, &n) != nil || n > 256<<20 {
			break
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(rd, b); err != nil {
			break
		}
		p, err := unseal(a.ix.key, b)
		if err != nil {
			break
		}
		var rec struct {
			Base string `json:"base"`
			ixBatch
		}
		if json.Unmarshal(p, &rec) != nil || rec.Base != base {
			continue
		}
		ownIx.journal = append(ownIx.journal, rec.ixBatch)
		ownIx.nOps += len(rec.Ops)
	}
}

// appendJournalLocked adds a batch to the log; past ixJournalMax the oldest go.
func (a *App) appendJournalLocked(b ixBatch) {
	ownIx.journal = append(ownIx.journal, b)
	ownIx.nOps += len(b.Ops)
	trimmed := false
	for ownIx.nOps > ixJournalMax && len(ownIx.journal) > 1 {
		ownIx.nOps -= len(ownIx.journal[0].Ops)
		ownIx.journal = ownIx.journal[1:]
		trimmed = true
	}
	rec := func(b ixBatch) []byte {
		p, _ := json.Marshal(struct {
			Base string `json:"base"`
			ixBatch
		}{ownIx.base, b})
		s := seal(a.ix.key, p)
		out := binary.BigEndian.AppendUint32(nil, uint32(len(s)))
		return append(out, s...)
	}
	if trimmed {
		var all []byte
		for _, x := range ownIx.journal {
			all = append(all, rec(x)...)
		}
		if tmp, err := writeTempSynced(filepath.Dir(a.journalFile()), "journal.log.tmp-*", all); err == nil {
			os.Rename(tmp, a.journalFile())
		}
		return
	}
	if f, err := os.OpenFile(a.journalFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Write(rec(b))
		f.Close()
	}
}

// refreshOwnIndex brings this device's saved index in line with its folders and logs the
// changes. A folder whose live tree is still on its first read keeps what was saved (or is
// read here once when nothing was).
func (a *App) refreshOwnIndex() {
	ownIx.Lock()
	defer ownIx.Unlock()
	a.mu.Lock()
	folders := append([]Folder{}, a.node.Folders...)
	id := a.node.NodeID
	a.mu.Unlock()
	live.sync(folders, a.cpuIdle)
	ver := live.version()
	m := a.ix.meta(id)
	if m == nil || m.Base == "" {
		// first time (or an index from before 0.9.4): a new base, written whole
		base := ixNewBase()
		var all []IndexEntry
		for _, f := range folders {
			es, ok := live.flattenFolder(f.Name, 2*time.Second)
			if !ok {
				es = nil
				walkFolderIndex(&es, f)
			}
			all = append(all, es...)
		}
		if err := a.ix.replaceSlice(id, base, 1, time.Now().Unix(), all); err != nil {
			logf("index: cannot save this device's index: %v", err)
			return
		}
		os.Remove(a.journalFile())
		ownIx.loaded = false
		a.loadJournalLocked(base)
		a.saveOwnFolders(folders)
		liveFlatVer.Store(ver)
		return
	}
	a.loadJournalLocked(m.Base)
	var ops []ixOp
	pending := false
	published := map[string]bool{}
	if ownIx.saved == nil {
		ownIx.saved = map[string]int64{}
	}
	saved := map[string]int64{}
	for _, f := range folders {
		published[f.Name] = true
		tv := live.treeVer(f.Name)
		if v, ok := ownIx.saved[f.Name]; ok && v == tv && tv > 0 && contains(m.Folders, f.Name) {
			saved[f.Name] = tv // unchanged since it was saved
			continue
		}
		es, ok := live.flattenFolder(f.Name, 2*time.Second)
		if ok {
			saved[f.Name] = tv
		}
		if !ok {
			if contains(m.Folders, f.Name) {
				pending = true // keeps what was saved until its tree is read
				continue
			}
			es = nil
			walkFolderIndex(&es, f)
		}
		d, err := a.ix.ixDiff(id, f.Name, es)
		if err != nil {
			logf("index: cannot read the saved index of %s: %v", f.Name, err)
			return
		}
		ops = append(ops, d...)
	}
	for _, f := range m.Folders {
		if !published[f] {
			ops = append(ops, ixOp{P: f, Del: true})
		}
	}
	if len(ops) > 0 {
		nv := m.Ver + 1
		if err := a.ix.apply(id, nv, time.Now().Unix(), ops); err != nil {
			logf("index: cannot save the changes to this device's index: %v", err)
			return
		}
		a.appendJournalLocked(ixBatch{Ver: nv, Ops: ops})
	}
	ownIx.saved = saved
	a.saveOwnFolders(folders)
	if pending {
		liveFlatVer.Store(ver - 1) // again once the waiting trees are read
	} else {
		liveFlatVer.Store(ver)
	}
}

// saveOwnFolders records which folders this device's index holds.
func (a *App) saveOwnFolders(folders []Folder) {
	m := a.ix.meta(a.node.NodeID)
	if m == nil {
		return
	}
	names := make([]string, 0, len(folders))
	for _, f := range folders {
		names = append(names, f.Name)
	}
	if strings.Join(names, "\x00") == strings.Join(m.Folders, "\x00") {
		return
	}
	n := *m
	n.Folders = names
	l := a.ix.lock(n.Node)
	l.Lock()
	if a.ix.writeSealed(filepath.Join(a.ix.dir, n.Node, "meta.dat"), &n) == nil {
		a.ix.setMeta(&n)
	}
	l.Unlock()
}

// migrateOldIndexes moves the index files of 0.9.3 and before (whole, sealed) into the
// store, then removes them.
func (a *App) migrateOldIndexes(keeper bool) {
	ents, err := os.ReadDir(a.dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "index-") || !strings.HasSuffix(n, ".dat") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(n, "index-"), ".dat")
		if id != a.node.NodeID && keeper && a.ix.meta(id) == nil {
			var ix FolderIndex
			if a.vault.Load(n, &ix) == nil && ix.Node == id {
				a.ix.replaceSlice(id, "", 0, ix.At, ix.Entries)
			}
		}
		os.Remove(filepath.Join(a.dir, n))
		os.Remove(filepath.Join(a.dir, n+".bak"))
	}
}

func (a *App) ixKeeper() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return contains(a.diskKeepersLocked(), a.node.NodeID)
}

func (a *App) indexLoop() {
	time.Sleep(20 * time.Second)
	migrated := false
	for {
		if a.inSite() {
			keeper := a.ixKeeper()
			if !migrated {
				a.migrateOldIndexes(keeper)
				migrated = true
			}
			indexDirty.Store(false)
			if m := a.ix.meta(a.node.NodeID); m == nil || live.version() != liveFlatVer.Load() {
				a.refreshOwnIndex()
			}
			if keeper {
				peers := a.onlinePeers()
				for _, p := range peers {
					a.fetchIndex(p, "")
				}
				// a sleeping device's index this keeper never received, or an older copy: from
				// the other keeper, so either can show the folders of devices that are asleep
				a.fetchStoredIndexes(peers)
			} else {
				for _, id := range a.ix.nodes() {
					if id != a.node.NodeID {
						a.ix.drop(id) // only the Primary and Secondary keep copies
					}
				}
			}
		}
		time.Sleep(2 * time.Minute)
	}
}

// indexDirty is set when files change through the app, so the index is rebuilt soon.
var indexDirty atomic.Bool

// liveFlatVer: the live index's version when this device's saved index was last written.
var liveFlatVer atomic.Int64

// fetchIndex brings the copy of id up to date, asking id itself (via "" ) or, for a
// sleeping device, another keeper (via = that keeper). It reports whether it got an answer.
func (a *App) fetchIndex(id, via string) bool {
	m := a.ix.meta(id)
	q := url.Values{"v": {"2"}}
	if m != nil {
		q.Set("base", m.Base)
		q.Set("ver", strconv.FormatInt(m.Ver, 10))
		q.Set("since", strconv.FormatInt(m.At, 10))
	}
	target := id
	if via != "" {
		target = via
		q.Set("node", id)
	}
	resp, err := a.peerDo(target, "GET", "/api/peer/index?"+q.Encode(), nil, "", 10*time.Minute)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 {
		return true
	}
	if resp.StatusCode != 200 {
		return false
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return false
	}
	defer gz.Close()
	if resp.Header.Get("Content-Type") != "application/x-at-index2" {
		// a device from before 0.9.4: the whole index in one piece
		var ix FolderIndex
		if json.NewDecoder(io.LimitReader(gz, maxPeerIndexBytes)).Decode(&ix) != nil || ix.Node != id {
			return false
		}
		if m != nil && m.Base == "" && ix.At <= m.At {
			return true
		}
		return a.ix.replaceSlice(id, "", 0, ix.At, ix.Entries) == nil
	}
	d := json.NewDecoder(gz)
	var h struct {
		Node, Base, Mode string
		Ver, At          int64
	}
	if d.Decode(&h) != nil || h.Node != id {
		return false
	}
	if h.Mode == "delta" {
		if m == nil || h.Base != m.Base {
			return false
		}
		var ops []ixOp
		for {
			var op ixOp
			if err := d.Decode(&op); err != nil {
				if err != io.EOF {
					return false
				}
				break
			}
			ops = append(ops, op)
		}
		return a.ix.apply(id, h.Ver, h.At, ops) == nil
	}
	bad := false
	err = a.ix.replaceAll(id, h.Base, h.Ver, h.At, func() (IndexEntry, bool) {
		var e IndexEntry
		if err := d.Decode(&e); err != nil {
			bad = err != io.EOF
			return e, false
		}
		return e, true
	})
	if err == nil && !bad {
		if m2 := a.ix.meta(id); m2 != nil {
			logf("index: received the whole index of %s (%d items)", a.nodeNameSafe(id), m2.Count)
		}
	}
	return err == nil && !bad
}

// fetchStoredIndexes asks the other online keepers for their copies of devices that are not
// online, when this device has none or an older one.
func (a *App) fetchStoredIndexes(peers []string) {
	online := map[string]bool{}
	for _, p := range peers {
		online[p] = true
	}
	a.mu.Lock()
	var want []string
	for _, r := range a.recList("node") {
		if r.ID != a.node.NodeID && !online[r.ID] {
			want = append(want, r.ID)
		}
	}
	keepers := a.diskKeepersLocked()
	a.mu.Unlock()
	for _, id := range want {
		for _, p := range keepers {
			if p != a.node.NodeID && online[p] && a.fetchIndex(id, p) {
				break
			}
		}
	}
}

// hIndexRefresh: "Update index" on a device (0.6.3).
func (a *App) hIndexRefresh(w http.ResponseWriter, r *http.Request, c *Ctx) {
	live.rescanAll()
	a.refreshOwnIndex()
	indexDirty.Store(false)
	// the keepers fetch it now, before this device may go back to sleep
	a.mu.Lock()
	keepers := a.diskKeepersLocked()
	self := a.node.NodeID
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range keepers {
		if p == self {
			continue
		}
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if resp, err := a.peerDo(p, "POST", "/api/peer/indexkick", strings.NewReader(`{"from":"`+self+`"}`), "", 5*time.Minute); err == nil {
				resp.Body.Close()
			}
		}(p)
	}
	wg.Wait()
	m := a.ix.meta(self)
	if m == nil {
		fail(w, 500, "the index could not be saved")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "at": m.At, "entries": m.Count})
}

func (a *App) hPeerIndexKick(w http.ResponseWriter, r *http.Request) {
	var in struct{ From string }
	if !readJSON(w, r, &in) {
		return
	}
	if a.ixKeeper() {
		a.fetchIndex(in.From, "")
	}
	okJSON(w)
}

func (a *App) hPeerIndex(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	node := q.Get("node")
	own := node == "" || node == a.node.NodeID
	if own {
		node = a.node.NodeID
		if a.ix.meta(node) == nil || live.version() != liveFlatVer.Load() {
			a.refreshOwnIndex()
		}
	}
	m := a.ix.meta(node)
	if m == nil {
		if own {
			fail(w, 503, "the index is not ready yet")
		} else {
			w.WriteHeader(304)
		}
		return
	}
	if q.Get("v") != "2" {
		// before 0.9.4: the whole index as one JSON value, written as it is read
		if since, _ := strconv.ParseInt(q.Get("since"), 10, 64); since >= m.At {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		h, _ := json.Marshal(map[string]any{"node": m.Node, "at": m.At})
		gz.Write(h[:len(h)-1])
		io.WriteString(gz, `,"entries":[`)
		first := true
		enc := json.NewEncoder(gz)
		a.ix.scan(node, "", func(e IndexEntry) bool {
			if !first {
				io.WriteString(gz, ",")
			}
			first = false
			enc.Encode(e)
			return true
		})
		io.WriteString(gz, "]}")
		return
	}
	base := q.Get("base")
	ver, _ := strconv.ParseInt(q.Get("ver"), 10, 64)
	if base == m.Base && ver == m.Ver {
		w.WriteHeader(304)
		return
	}
	var delta []ixBatch
	if own && base == m.Base && base != "" && ver < m.Ver {
		ownIx.Lock()
		a.loadJournalLocked(m.Base)
		if len(ownIx.journal) > 0 && ownIx.journal[0].Ver <= ver+1 && ownIx.journal[len(ownIx.journal)-1].Ver == m.Ver {
			for _, b := range ownIx.journal {
				if b.Ver > ver {
					delta = append(delta, b)
				}
			}
		}
		ownIx.Unlock()
	}
	w.Header().Set("Content-Type", "application/x-at-index2")
	gz := gzip.NewWriter(w)
	defer gz.Close()
	enc := json.NewEncoder(gz)
	mode := "full"
	if delta != nil {
		mode = "delta"
	}
	enc.Encode(map[string]any{"node": m.Node, "base": m.Base, "ver": m.Ver, "at": m.At, "mode": mode})
	if delta != nil {
		for _, b := range delta {
			for _, op := range b.Ops {
				enc.Encode(op)
			}
		}
		return
	}
	a.ix.scan(node, "", func(e IndexEntry) bool { return enc.Encode(e) == nil })
}

// ---- answering about a sleeping device's folders ----

// ixKeeperFor: the keeper to ask about node's saved index, "" when this device answers
// itself (it holds a copy, or no keeper can be reached).
func (a *App) ixKeeperFor(node string) string {
	if a.ix.meta(node) != nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.onlineKeeperLocked()
}

// onlineKeeperLocked: a keeper other than this device that answers now, the Cluster Master
// first. Caller holds a.mu.
func (a *App) onlineKeeperLocked() string {
	self := a.node.NodeID
	ks := a.diskKeepersLocked()
	if contains(ks, self) {
		return ""
	}
	if h := a.relayHolder(); h != self && contains(ks, h) && a.isOnline(h) {
		return h
	}
	for _, k := range ks {
		if k != self && a.isOnline(k) {
			return k
		}
	}
	return ""
}

// ixForward hands a request about saved indexes to a keeper when this device is not one;
// the keeper sees ixc=1 and answers from its copies. It reports whether it did.
func (a *App) ixForward(w http.ResponseWriter, r *http.Request, c *Ctx, keeper string) bool {
	if keeper == "" || r.URL.Query().Get("ixc") == "1" || r.URL.Query().Get("local") != "" {
		return false
	}
	q := r.URL.Query()
	q.Set("ixc", "1")
	r.URL.RawQuery = q.Encode()
	a.proxy(w, r, c, keeper)
	return true
}

// fromCopy: a request a keeper should answer from its saved copy.
func fromCopy(r *http.Request, c *Ctx) bool {
	return !c.Proxied || r.URL.Query().Get("ixc") == "1"
}

var errNoIndex = errors.New("that device is asleep and no saved index exists yet; wake it to browse")

// walkFolderIndex reads one shared folder into out, in order (used until its live tree is
// ready, when nothing of it was saved yet).
func walkFolderIndex(out *[]IndexEntry, f Folder) {
	base := f.Path
	n := int64(0)
	filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || n >= liveMaxNodes {
			if d != nil && d.IsDir() && p != base {
				return filepath.SkipDir
			}
			return nil
		}
		if p == base {
			return nil
		}
		if d.IsDir() && (f.NoSub || housekeepingDir(d.Name())) {
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		if excludedPath(f.Exclude, filepath.ToSlash(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := IndexEntry{P: f.Name + "/" + filepath.ToSlash(rel), S: fi.Size(), M: fi.ModTime().Unix(), D: d.IsDir()}
		if e.D {
			e.S = 0
		}
		*out = append(*out, e)
		n++
		return nil
	})
}

// cpuIdle: the processor has been under 25% for the last sample.
func (a *App) cpuIdle() bool {
	if a.met == nil {
		return true
	}
	a.met.mu.Lock()
	defer a.met.mu.Unlock()
	return a.met.cpu < 25
}
