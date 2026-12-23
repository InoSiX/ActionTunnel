package main

// Send links from published folders.
//
// The Send picker used to show only the Cluster Master's own drives. It now lists the
// published folders of every device too, as Files locations ("n/<device>/<folder>/<path>").
// A folder on the Cluster Master resolves to an ordinary path. For a folder on another
// device the share records which device and location each file is in, and the Cluster
// Master reads it from that device while the guest downloads. The device only answers its
// Cluster Master, and only for what it publishes (/api/peer/dropfs).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type dropPubItem struct {
	Name    string `json:"name"`
	Path    string `json:"path"` // a Files location; in a walk: relative to the folder walked
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

// dropIsPubLoc: a Files location rather than a path on the Cluster Master.
func dropIsPubLoc(s string) bool { return strings.HasPrefix(s, "n/") }

// dropPubLoc parses a location in a published folder and checks that the user may read it.
func dropPubLoc(c *Ctx, s string) (Loc, error) {
	l, err := parseLoc(s)
	if err != nil || l.Kind != "n" || l.Folder == "" {
		return l, errors.New("choose a shared folder")
	}
	if !c.U.Master && !(c.U.can("files.read", l.ID) && c.U.folderOK(l.ID, l.Folder)) {
		return l, errors.New("path is outside your allowed folders")
	}
	return l, nil
}

// dropPubRoots lists the published folders the user may read, this device's first.
func (a *App) dropPubRoots(c *Ctx) []dropPubItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	self := a.node.NodeID
	var mine, others []dropPubItem
	add := func(list *[]dropPubItem, node, nodeName, folder, note string) {
		if !c.U.Master && !(c.U.can("files.read", node) && c.U.folderOK(node, folder)) {
			return
		}
		*list = append(*list, dropPubItem{Name: folder + " (" + nodeName + note + ")", Path: "n/" + node + "/" + folder, IsDir: true})
	}
	for _, f := range a.node.Folders {
		add(&mine, self, a.node.Name, f.Name, "")
	}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil || rr.ID == self {
			continue
		}
		note := ""
		if !a.isOnline(rr.ID) {
			note = ", offline"
		}
		for _, f := range n.Folders {
			add(&others, rr.ID, n.Name, f, note)
		}
	}
	byName := func(s []dropPubItem) {
		sort.Slice(s, func(i, j int) bool { return strings.ToLower(s[i].Name) < strings.ToLower(s[j].Name) })
	}
	byName(mine)
	byName(others)
	return append(mine, others...)
}

// dropPubStore opens one of this device's published folders and checks l.Path inside it.
func (a *App) dropPubStore(l Loc) (abs string, ls *localStore, err error) {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if l.ID != self {
		return "", nil, errors.New("that folder is on another device")
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		return "", nil, err
	}
	ls, ok := st.(*localStore)
	if !ok {
		return "", nil, errors.New("that folder is not published")
	}
	abs, err = ls.abs(l.Path)
	return abs, ls, err
}

// dropPubListLocal lists a folder inside one of this device's published folders.
func (a *App) dropPubListLocal(l Loc) ([]dropPubItem, error) {
	dir, ls, err := a.dropPubStore(l)
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs, files []dropPubItem
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "$") {
			continue
		}
		sub := path.Join(l.Path, e.Name())
		if _, err := ls.abs(sub); err != nil {
			continue // not published: excluded, or a link leading outside
		}
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil || (info.IsDir() && ls.noSub) {
			continue
		}
		it := dropPubItem{Name: e.Name(), Path: l.Root() + "/" + sub, IsDir: info.IsDir(), Size: info.Size(), ModTime: info.ModTime().Unix()}
		if it.IsDir {
			it.Size = 0
			dirs = append(dirs, it)
		} else {
			files = append(files, it)
		}
	}
	for _, s := range [][]dropPubItem{dirs, files} {
		sort.Slice(s, func(i, j int) bool { return strings.ToLower(s[i].Name) < strings.ToLower(s[j].Name) })
	}
	return append(dirs, files...), nil
}

// dropPubWalkLocal lists the files at l: the file itself, or everything under the folder.
// Paths are relative to l ("" for a single file).
func (a *App) dropPubWalkLocal(l Loc) ([]dropPubItem, error) {
	root, ls, err := a.dropPubStore(l)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, errors.New("cannot access " + path.Base(l.String()))
	}
	if !info.IsDir() {
		return []dropPubItem{{Name: info.Name(), Size: info.Size(), ModTime: info.ModTime().Unix()}}, nil
	}
	var out []dropPubItem
	_ = filepath.WalkDir(root, func(cur string, d fs.DirEntry, err error) error {
		if len(out) >= dropMaxShareFiles {
			return filepath.SkipAll
		}
		if err != nil || cur == root {
			return nil
		}
		rel, rerr := filepath.Rel(root, cur)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		sub := path.Join(l.Path, rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), "$") || ls.noSub || excludedPath(ls.exclude, sub) {
				return filepath.SkipDir
			}
			return nil
		}
		fi, ferr := d.Info()
		if ferr != nil || !fi.Mode().IsRegular() || excludedPath(ls.exclude, sub) {
			return nil
		}
		out = append(out, dropPubItem{Name: d.Name(), Path: rel, Size: fi.Size(), ModTime: fi.ModTime().Unix()})
		return nil
	})
	return out, nil
}

// GET /api/peer/dropfs?op=list|walk|read&loc=…: the Cluster Master reads this device's
// published folders for a Send link.
func (a *App) hPeerDropFS(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	master := a.relayHolder()
	a.mu.Unlock()
	if master == "" || r.Header.Get("X-AT-From") != master {
		fail(w, 403, "only the Cluster Master may ask this")
		return
	}
	q := r.URL.Query()
	l, err := parseLoc(q.Get("loc"))
	if err != nil || l.Kind != "n" || l.Folder == "" {
		fail(w, 400, "bad location")
		return
	}
	switch q.Get("op") {
	case "list", "walk":
		var items []dropPubItem
		if q.Get("op") == "list" {
			items, err = a.dropPubListLocal(l)
		} else {
			items, err = a.dropPubWalkLocal(l)
		}
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	case "read":
		p, _, err := a.dropPubStore(l)
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		f, err := os.Open(p)
		if err != nil {
			fail(w, 404, "file is no longer available")
			return
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			fail(w, 404, "not a file")
			return
		}
		off, _ := strconv.ParseInt(q.Get("off"), 10, 64)
		off = max(0, min(off, fi.Size()))
		n := fi.Size() - off
		if want, err := strconv.ParseInt(q.Get("len"), 10, 64); err == nil && want >= 0 && want < n {
			n = want
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
		w.Header().Set("X-AT-Size", strconv.FormatInt(fi.Size(), 10))
		w.Header().Set("X-AT-Mtime", strconv.FormatInt(fi.ModTime().Unix(), 10))
		_, _ = io.Copy(w, io.NewSectionReader(f, off, n))
	default:
		fail(w, 400, "unknown request")
	}
}

// dropPeerGet asks another device about its published folders.
func (a *App) dropPeerGet(node, op, loc string, extra url.Values, timeout time.Duration) (*http.Response, error) {
	q := url.Values{"op": {op}, "loc": {loc}}
	for k, v := range extra {
		q[k] = v
	}
	resp, err := a.peerDo(node, "GET", "/api/peer/dropfs?"+q.Encode(), nil, "", timeout)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 200 {
		return resp, nil
	}
	defer resp.Body.Close()
	var e struct{ Error string }
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
	if e.Error == "" {
		e.Error = fmt.Sprintf("it answered %d (update Action Tunnel on that device)", resp.StatusCode)
	}
	return nil, errors.New(e.Error)
}

// dropPubItems lists or walks a location on whichever device holds it.
func (a *App) dropPubItems(l Loc, op string) ([]dropPubItem, error) {
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if l.ID == self {
		if op == "list" {
			return a.dropPubListLocal(l)
		}
		return a.dropPubWalkLocal(l)
	}
	resp, err := a.dropPeerGet(l.ID, op, l.String(), nil, 2*time.Minute)
	if err != nil {
		return nil, errors.New("that device did not answer: " + err.Error())
	}
	defer resp.Body.Close()
	var out struct{ Items []dropPubItem }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return nil, errors.New("that device sent an unreadable answer")
	}
	return out.Items, nil
}

// dropSource is a shared file being served: on this device, or on another one.
type dropSource interface {
	io.ReadSeeker
	io.ReaderAt
	io.Closer
}

type dropRemoteFile struct {
	a         *App
	node, loc string
	size      int64
	mtime     int64
	pos       int64
	body      io.ReadCloser
}

// dropOpenShareFile opens a shared file and returns its current size and time.
func (a *App) dropOpenShareFile(f *DropShareFile) (dropSource, int64, time.Time, error) {
	if f.Node == "" {
		fh, err := os.Open(f.AbsPath)
		if err != nil {
			return nil, 0, time.Time{}, err
		}
		fi, err := fh.Stat()
		if err != nil || fi.IsDir() {
			fh.Close()
			return nil, 0, time.Time{}, errors.New("not a file")
		}
		return fh, fi.Size(), fi.ModTime(), nil
	}
	rf := &dropRemoteFile{a: a, node: f.Node, loc: f.Loc}
	body, err := rf.open(0, 0)
	if err != nil {
		return nil, 0, time.Time{}, err
	}
	body.Close()
	return rf, rf.size, time.Unix(rf.mtime, 0), nil
}

// open asks for n bytes from off (n < 0: to the end) and notes the file's size and time.
func (f *dropRemoteFile) open(off, n int64) (io.ReadCloser, error) {
	q := url.Values{"off": {strconv.FormatInt(off, 10)}}
	timeout := time.Duration(0) // a guest on a slow line may take hours
	if n >= 0 {
		q.Set("len", strconv.FormatInt(n, 10))
		timeout = 5 * time.Minute
	}
	resp, err := f.a.dropPeerGet(f.node, "read", f.loc, q, timeout)
	if err != nil {
		return nil, err
	}
	f.size, _ = strconv.ParseInt(resp.Header.Get("X-AT-Size"), 10, 64)
	f.mtime, _ = strconv.ParseInt(resp.Header.Get("X-AT-Mtime"), 10, 64)
	return resp.Body, nil
}

func (f *dropRemoteFile) Read(p []byte) (int, error) {
	if f.pos >= f.size {
		return 0, io.EOF
	}
	if f.body == nil {
		body, err := f.open(f.pos, -1)
		if err != nil {
			return 0, err
		}
		f.body = body
	}
	n, err := f.body.Read(p)
	f.pos += int64(n)
	return n, err
}

func (f *dropRemoteFile) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		off += f.pos
	case io.SeekEnd:
		off += f.size
	}
	if off < 0 {
		return 0, errors.New("negative position")
	}
	if off != f.pos {
		f.Close()
		f.pos = off
	}
	return off, nil
}

func (f *dropRemoteFile) ReadAt(p []byte, off int64) (int, error) {
	if off >= f.size {
		return 0, io.EOF
	}
	body, err := f.open(off, int64(len(p)))
	if err != nil {
		return 0, err
	}
	defer body.Close()
	n, err := io.ReadFull(body, p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}

func (f *dropRemoteFile) Close() error {
	if f.body != nil {
		f.body.Close()
		f.body = nil
	}
	return nil
}
