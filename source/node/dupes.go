package main

// ---------- duplicate files (0.9.2) ----------
//
// Tools › Duplicate files finds files kept more than once, on one device ("local") or on
// every device of the cluster. Three ways to match:
//
//   name   the same file name (case ignored). From the folder indexes every device keeps
//          (files.go, liveindex.go), so it is instant and finds files of sleeping devices too.
//   quick  the same size and the same first 1 MB (SHA-256 of it): the "initial binary".
//   exact  the same size, then the same first 1 MB, then the same SHA-256 of the whole file.
//
// The content matches start from the indexes too: only files that share their size with
// another one are read, and only where they are kept (POST /api/dupes/hash on that device,
// with the account's own authority), so a cluster-wide check reads as little as it can. A
// device that is asleep cannot be read; its files are counted as "not checked".
//
// A check runs in the background on the device the page talks to; the page follows it
// with GET /api/dupes/scan?id= and can stop it with DELETE. Only published folders the
// account may open are searched. Nothing is changed: each copy has buttons to open its
// folder or delete it with the normal file actions.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dupeHeadBytes   = 1 << 20 // the "initial binary" read by a quick match
	dupeMaxGroups   = 1000    // groups shown, biggest waste first
	dupeBatchItems  = 400     // files per hash request to a device
	dupeBatchBytes  = 8 << 30 // bytes per full-hash request to a device
	dupeKeepResults = time.Hour
)

// files that are expected to repeat in every folder and are no duplicates worth showing
var dupeSkipNames = map[string]bool{"desktop.ini": true, "thumbs.db": true, ".ds_store": true, "folder.jpg": true, "albumartsmall.jpg": true, ".nomedia": true, "@eadir": true, "syno_eaname": true}

type dupeFile struct {
	Node   string `json:"node"`
	Device string `json:"device"`
	Folder string `json:"folder"`
	Path   string `json:"path"` // below the folder, starting with "/"
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Mod    int64  `json:"mod,omitempty"`
	Online bool   `json:"online"`
	head   string
	full   string
}

type dupeGroup struct {
	Key   string     `json:"key"`            // the name, or the start of the checksum
	Size  int64      `json:"size,omitempty"` // content matches: the size of each copy
	Hash  string     `json:"hash,omitempty"`
	Waste int64      `json:"waste"` // space the extra copies take (name matches: all but the largest)
	Same  bool       `json:"sameSize,omitempty"`
	Files []dupeFile `json:"files"`
}

type dupeScan struct {
	mu      sync.Mutex
	ID      string `json:"id"`
	Owner   string `json:"-"`
	Scope   string `json:"scope"`
	Node    string `json:"node,omitempty"`
	Match   string `json:"match"`
	MinSize int64  `json:"minSize"`
	// AnySize (0.9.4): name matches also group files whose sizes differ. Off by default: a
	// name such as 1.jpg or index.html is shared by many unrelated files (website copies,
	// camera folders), so by default a name match needs the same size too.
	AnySize   bool        `json:"anySize,omitempty"`
	NameOnly  int         `json:"nameOnly,omitempty"` // same-name sets left out because the sizes differ
	State     string      `json:"state"`              // running, done, failed, stopped
	Phase     string      `json:"phase"`
	Done      int64       `json:"done"`  // bytes read so far
	Total     int64       `json:"total"` // bytes to read (grows when full checks are added)
	Files     int         `json:"files"` // files compared
	Skipped   int         `json:"skipped"`
	SkipNote  string      `json:"skipNote,omitempty"`
	Err       string      `json:"error,omitempty"`
	Groups    []dupeGroup `json:"groups"`
	More      int         `json:"more,omitempty"` // groups left out past dupeMaxGroups
	Waste     int64       `json:"waste"`
	Started   int64       `json:"started"`
	Ended     int64       `json:"ended,omitempty"`
	IndexedAt int64       `json:"indexedAt,omitempty"` // the oldest index used
	stop      chan struct{}
}

var dupeScans = struct {
	sync.Mutex
	m map[string]*dupeScan
}{m: map[string]*dupeScan{}}

func (a *App) hDupeStart(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.Proxied && a.dupeForward(w, r, c) {
		return
	}
	var in struct {
		Scope   string `json:"scope"` // local, cluster
		Node    string `json:"node"`  // local: which device (default: this one)
		Match   string `json:"match"` // name, quick, exact
		MinSize int64  `json:"minSize"`
		AnySize bool   `json:"anySize"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Scope != "cluster" {
		in.Scope = "local"
	}
	if in.Match != "quick" && in.Match != "exact" {
		in.Match = "name"
	}
	a.mu.Lock()
	if in.Scope == "local" && in.Node == "" {
		in.Node = a.node.NodeID
	}
	if in.Scope == "cluster" {
		in.Node = ""
	}
	a.mu.Unlock()
	s := &dupeScan{ID: randHex(8), Owner: c.Name, Scope: in.Scope, Node: in.Node, Match: in.Match, MinSize: max(in.MinSize, 0), AnySize: in.AnySize && in.Match == "name", State: "running", Phase: "Reading the folder indexes", Started: time.Now().Unix(), Groups: []dupeGroup{}, stop: make(chan struct{})}
	dupeScans.Lock()
	for id, o := range dupeScans.m { // forget old results, and an earlier check of this account still running
		o.mu.Lock()
		old := o.Ended > 0 && time.Since(time.Unix(o.Ended, 0)) > dupeKeepResults
		mine := o.Owner == c.Name
		o.mu.Unlock()
		if mine {
			o.mu.Lock()
			if o.State == "running" {
				o.State, o.Phase, o.Ended = "stopped", "Stopped by a new check", time.Now().Unix()
				close(o.stop)
			}
			o.mu.Unlock()
		}
		if old {
			delete(dupeScans.m, id)
		}
	}
	dupeScans.m[s.ID] = s
	dupeScans.Unlock()
	go a.runDupeScan(s, c)
	writeJSON(w, 200, map[string]any{"id": s.ID})
}

func dupeScanFor(w http.ResponseWriter, r *http.Request, c *Ctx) *dupeScan {
	dupeScans.Lock()
	s := dupeScans.m[r.URL.Query().Get("id")]
	dupeScans.Unlock()
	if s == nil || (s.Owner != c.Name && !c.U.Master) {
		fail(w, 404, "that check is no longer kept; start it again")
		return nil
	}
	return s
}

func (a *App) hDupeStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.Proxied && a.dupeForward(w, r, c) {
		return
	}
	s := dupeScanFor(w, r, c)
	if s == nil {
		return
	}
	s.mu.Lock()
	b, err := json.Marshal(s)
	s.mu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func (a *App) hDupeStop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !c.Proxied && a.dupeForward(w, r, c) {
		return
	}
	s := dupeScanFor(w, r, c)
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.State == "running" {
		s.State, s.Phase, s.Ended = "stopped", "Stopped", time.Now().Unix()
		close(s.stop)
	}
	s.mu.Unlock()
	okJSON(w)
}

func (s *dupeScan) stopped() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

func (s *dupeScan) set(f func(s *dupeScan)) {
	s.mu.Lock()
	f(s)
	s.mu.Unlock()
}

// dupeCandidates: the files of the indexes this check may look at.
func (a *App) dupeCandidates(c *Ctx, onlyNode string, minSize int64) (files []dupeFile, oldest int64) {
	type src struct {
		id, name string
		online   bool
		at       int64
		folders  map[string]bool
	}
	var srcs []src
	a.mu.Lock()
	for _, rr := range a.recList("node") {
		if onlyNode != "" && rr.ID != onlyNode {
			continue
		}
		m := a.ix.meta(rr.ID)
		if m == nil || !c.U.can("files.read", rr.ID) {
			continue
		}
		n := decode[NodeRec](rr)
		if n == nil {
			continue
		}
		ok := map[string]bool{}
		for _, f := range n.Folders {
			if c.U.folderOK(rr.ID, f) && scopeCovers(c.Scope, Loc{Kind: "n", ID: rr.ID, Folder: f}) {
				ok[f] = true
			}
		}
		if len(ok) > 0 {
			srcs = append(srcs, src{rr.ID, n.Name, rr.ID == a.node.NodeID || a.isOnline(rr.ID), m.At, ok})
		}
	}
	hidden := a.hiddenRootsLocked(c.U)
	a.mu.Unlock()
	for _, s := range srcs {
		if oldest == 0 || s.at < oldest {
			oldest = s.at
		}
		for f := range s.folders {
			a.ix.scan(s.id, f, func(e IndexEntry) bool {
				if e.D || e.S < max(minSize, 1) {
					return true
				}
				folder, rest, ok := strings.Cut(e.P, "/")
				if !ok || rest == "" {
					return true
				}
				if underAny(hidden, s.id, e.P) {
					return true
				}
				name := path.Base(rest)
				if dupeSkipNames[strings.ToLower(name)] || isThumbFile(name) || isMarksFile(name) || strings.Contains("/"+rest, "/@eaDir/") || strings.Contains("/"+rest, "/#recycle/") {
					return true
				}
				files = append(files, dupeFile{Node: s.id, Device: s.name, Folder: folder, Path: "/" + rest, Name: name, Size: e.S, Mod: e.M, Online: s.online})
				return true
			})
		}
	}
	return files, oldest
}

// groupBy keeps the groups of two or more files that share a key ("" = no key: left out).
func groupBy(files []dupeFile, key func(f *dupeFile) string) map[string][]dupeFile {
	g := map[string][]dupeFile{}
	for i := range files {
		if k := key(&files[i]); k != "" {
			g[k] = append(g[k], files[i])
		}
	}
	for k, v := range g {
		if len(v) < 2 {
			delete(g, k)
		}
	}
	return g
}

func (a *App) runDupeScan(s *dupeScan, c *Ctx) {
	files, oldest := a.dupeCandidates(c, s.Node, s.MinSize)
	s.set(func(s *dupeScan) { s.IndexedAt = oldest })
	var groups []dupeGroup
	if s.Match == "name" {
		byName := groupBy(files, func(f *dupeFile) string { return strings.ToLower(f.Name) })
		if !s.AnySize {
			// same name and same size: a name shared by files of different sizes is split by
			// size, and a set with no two of one size is left out (and counted)
			split, left := map[string][]dupeFile{}, 0
			for k, v := range byName {
				sz := groupBy(v, func(f *dupeFile) string { return strconv.FormatInt(f.Size, 10) })
				if len(sz) == 0 {
					left++
				}
				for n, w := range sz {
					split[k+"\x00"+n] = w
				}
			}
			byName = split
			s.set(func(s *dupeScan) { s.NameOnly = left })
		}
		for k, v := range byName {
			g := dupeGroup{Key: v[0].Name, Files: v, Same: true}
			var total, big int64
			for _, f := range v {
				total += f.Size
				big = max(big, f.Size)
				if f.Size != v[0].Size {
					g.Same = false
				}
			}
			if g.Same {
				g.Size = v[0].Size
			}
			g.Waste = total - big
			_ = k
			groups = append(groups, g)
		}
		s.set(func(s *dupeScan) { s.Files = len(files) })
	} else {
		var err error
		groups, err = a.dupeContent(s, c, files)
		if err != nil {
			s.set(func(s *dupeScan) {
				if s.State == "running" {
					s.State, s.Err, s.Phase, s.Ended = "failed", err.Error(), "Failed", time.Now().Unix()
				}
			})
			return
		}
	}
	if s.stopped() {
		return
	}
	for i := range groups {
		sort.Slice(groups[i].Files, func(x, y int) bool {
			fx, fy := groups[i].Files[x], groups[i].Files[y]
			if fx.Device != fy.Device {
				return fx.Device < fy.Device
			}
			return fx.Folder+fx.Path < fy.Folder+fy.Path
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Waste != groups[j].Waste {
			return groups[i].Waste > groups[j].Waste
		}
		return groups[i].Key < groups[j].Key
	})
	var waste int64
	for _, g := range groups {
		waste += g.Waste
	}
	more := 0
	if len(groups) > dupeMaxGroups {
		more = len(groups) - dupeMaxGroups
		groups = groups[:dupeMaxGroups]
	}
	s.set(func(s *dupeScan) {
		if s.State != "running" {
			return
		}
		s.Groups, s.More, s.Waste, s.State, s.Phase, s.Ended = groups, more, waste, "done", "Done", time.Now().Unix()
	})
}

// dupeContent: files of the same size, then the same first 1 MB, then (exact) the same
// whole-file checksum.
func (a *App) dupeContent(s *dupeScan, c *Ctx, files []dupeFile) ([]dupeGroup, error) {
	bySize := groupBy(files, func(f *dupeFile) string { return strconv.FormatInt(f.Size, 10) })
	var cand []*dupeFile
	var skipped []string
	nSkip := 0
	var total int64
	for _, v := range bySize {
		for i := range v {
			f := &v[i]
			if !f.Online {
				nSkip++
				if len(skipped) < 3 && !containsStr(skipped, f.Device) {
					skipped = append(skipped, f.Device)
				}
				continue
			}
			cand = append(cand, f)
			total += min(f.Size, dupeHeadBytes)
		}
	}
	s.set(func(s *dupeScan) {
		s.Files, s.Skipped, s.Total = len(cand), nSkip, total
		if nSkip > 0 {
			s.SkipNote = strings.Join(skipped, ", ") + " asleep or offline"
		}
		s.Phase = "Reading the first 1 MB of files of the same size"
	})
	if err := a.dupeHash(s, c, cand, false); err != nil {
		return nil, err
	}
	key := func(f *dupeFile) string {
		if f.head == "" {
			return ""
		}
		return strconv.FormatInt(f.Size, 10) + ":" + f.head
	}
	var heads []dupeFile
	for _, f := range cand {
		heads = append(heads, *f)
	}
	byHead := groupBy(heads, key)
	if s.Match == "exact" {
		var more []*dupeFile
		var add int64
		for _, v := range byHead {
			for i := range v {
				if v[i].Size > dupeHeadBytes {
					more = append(more, &v[i])
					add += v[i].Size
				} else {
					v[i].full = v[i].head // read whole already
				}
			}
		}
		s.set(func(s *dupeScan) { s.Total += add; s.Phase = "Reading whole files that start alike" })
		if err := a.dupeHash(s, c, more, true); err != nil {
			return nil, err
		}
		var fulls []dupeFile
		for _, v := range byHead {
			fulls = append(fulls, v...)
		}
		byHead = groupBy(fulls, func(f *dupeFile) string {
			if f.full == "" {
				return ""
			}
			return strconv.FormatInt(f.Size, 10) + ":" + f.full
		})
	}
	var out []dupeGroup
	for _, v := range byHead {
		h := v[0].head
		if s.Match == "exact" {
			h = v[0].full
		}
		out = append(out, dupeGroup{Key: h[:12], Hash: h, Size: v[0].Size, Same: true, Waste: v[0].Size * int64(len(v)-1), Files: v})
	}
	return out, nil
}

type dupeHashItem struct {
	Folder string `json:"f"`
	Path   string `json:"p"`
	Size   int64  `json:"s"`
}

type dupeHashResult struct {
	Hash string `json:"h,omitempty"`
	Err  string `json:"e,omitempty"`
}

// dupeHash fills head (or full) for the files, asking each device for its own, in batches.
func (a *App) dupeHash(s *dupeScan, c *Ctx, files []*dupeFile, full bool) error {
	byNode := map[string][]*dupeFile{}
	for _, f := range files {
		byNode[f.Node] = append(byNode[f.Node], f)
	}
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	nodes := make([]string, 0, len(byNode))
	for n := range byNode {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	for _, node := range nodes {
		list := byNode[node]
		for len(list) > 0 {
			if s.stopped() {
				return errors.New("stopped")
			}
			n, bytesIn := 0, int64(0)
			for n < len(list) && n < dupeBatchItems && (n == 0 || !full || bytesIn+list[n].Size <= dupeBatchBytes) {
				bytesIn += list[n].Size
				n++
			}
			batch := list[:n]
			list = list[n:]
			items := make([]dupeHashItem, len(batch))
			var want int64
			for i, f := range batch {
				items[i] = dupeHashItem{Folder: f.Folder, Path: f.Path, Size: f.Size}
				if full {
					want += f.Size
				} else {
					want += min(f.Size, dupeHeadBytes)
				}
			}
			var res []dupeHashResult
			var err error
			if node == self {
				res = a.dupeHashLocal(c, items, full, s.stop, func(n int64) { s.set(func(s *dupeScan) { s.Done += n }) })
			} else {
				res, err = a.dupeHashRemote(c, node, items, full)
				if err == nil {
					s.set(func(s *dupeScan) { s.Done += want })
				}
			}
			if err != nil || len(res) != len(batch) {
				s.set(func(s *dupeScan) {
					s.Skipped += len(batch)
					s.Done += want
					note := batch[0].Device + " did not answer"
					if err != nil && strings.Contains(err.Error(), "older version") {
						note = batch[0].Device + " needs the newest Action Tunnel"
					}
					if !strings.Contains(s.SkipNote, note) {
						s.SkipNote = strings.TrimPrefix(s.SkipNote+", "+note, ", ")
					}
				})
				continue
			}
			for i, f := range batch {
				if full {
					f.full = res[i].Hash
				} else {
					f.head = res[i].Hash
				}
			}
		}
	}
	return nil
}

func (a *App) dupeHashRemote(c *Ctx, node string, items []dupeHashItem, full bool) ([]dupeHashResult, error) {
	body, _ := json.Marshal(map[string]any{"items": items, "full": full})
	as, err := a.userAssert(c, node, "POST", "/api/dupes/hash")
	if err != nil {
		return nil, err
	}
	timeout := 10 * time.Minute
	if full {
		timeout = 2 * time.Hour
	}
	resp, err := a.peerDo(node, "POST", "/api/dupes/hash", bytes.NewReader(body), as, timeout)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode == 405 {
		return nil, errors.New("older version")
	}
	if resp.StatusCode != 200 {
		return nil, errors.New(resp.Status)
	}
	var out struct {
		Results []dupeHashResult `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// hDupeHash: the checksums of files kept on this device (asked by the device that runs a check).
func (a *App) hDupeHash(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Items []dupeHashItem `json:"items"`
		Full  bool           `json:"full"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > dupeBatchItems*2 {
		fail(w, 400, "too many files at once")
		return
	}
	stop := make(chan struct{})
	go func() { <-r.Context().Done(); close(stop) }()
	writeJSON(w, 200, map[string]any{"results": a.dupeHashLocal(c, in.Items, in.Full, stop, nil)})
}

func (a *App) dupeHashLocal(c *Ctx, items []dupeHashItem, full bool, stop <-chan struct{}, progress func(int64)) []dupeHashResult {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	out := make([]dupeHashResult, len(items))
	stores := map[string]Store{}
	defer func() {
		for _, st := range stores {
			if st != nil {
				st.Close()
			}
		}
	}()
	buf := make([]byte, 512<<10)
	for i, it := range items {
		select {
		case <-stop:
			out[i].Err = "stopped"
			continue
		default:
		}
		l := Loc{Kind: "n", ID: self, Folder: it.Folder, Path: cleanRel(it.Path)}
		st, seen := stores[it.Folder]
		if !seen {
			if err := a.fsAuth(c, Loc{Kind: "n", ID: self, Folder: it.Folder}, false); err == nil {
				st, _ = a.openStore(Loc{Kind: "n", ID: self, Folder: it.Folder}, nil)
			}
			stores[it.Folder] = st
		}
		if st == nil {
			out[i].Err = "not allowed"
			continue
		}
		if !scopeCovers(c.Scope, l) {
			out[i].Err = "not allowed"
			continue
		}
		rd, err := st.Open(l.Path, 0)
		if err != nil {
			out[i].Err = "could not open"
			continue
		}
		h := sha256.New()
		var src io.Reader = rd
		if !full {
			src = io.LimitReader(rd, dupeHeadBytes)
		}
		n, err := io.CopyBuffer(h, &stopReader{r: src, stop: stop}, buf)
		rd.Close()
		if progress != nil {
			progress(n)
		}
		if err != nil {
			out[i].Err = "could not read"
			continue
		}
		out[i].Hash = hex.EncodeToString(h.Sum(nil))
	}
	return out
}

// stopReader ends a long read when the check is stopped or the asker went away.
type stopReader struct {
	r    io.Reader
	stop <-chan struct{}
}

func (s *stopReader) Read(p []byte) (int, error) {
	select {
	case <-s.stop:
		return 0, errors.New("stopped")
	default:
	}
	return s.r.Read(p)
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// dupeForward (0.9.4): only the Primary and Secondary Cluster Masters keep every device's
// index, so a check started on another device runs on one of them.
func (a *App) dupeForward(w http.ResponseWriter, r *http.Request, c *Ctx) bool {
	a.mu.Lock()
	k := a.onlineKeeperLocked()
	a.mu.Unlock()
	return a.ixForward(w, r, c, k)
}
