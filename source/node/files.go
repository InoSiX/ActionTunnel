package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- access checks and routing ----------

func scopeCovers(sc []string, l Loc) bool {
	if len(sc) == 0 {
		return true
	}
	s := l.String()
	for _, x := range sc {
		if p, ok := strings.CutPrefix(x, "fs:"); ok && (s == p || strings.HasPrefix(s, strings.TrimSuffix(p, "/")+"/")) {
			return true
		}
	}
	return false
}

// fsAuthLocked: may the account read this location? Caller holds a.mu (0.7.1).
func (a *App) fsAuthLocked(c *Ctx, l Loc) error { return a.fsAuthL(c, l, false) }

func (a *App) fsAuth(c *Ctx, l Loc, write bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fsAuthL(c, l, write)
}

func (a *App) fsAuthL(c *Ctx, l Loc, write bool) error {
	if !scopeCovers(c.Scope, l) {
		return errors.New("this transfer is not allowed to touch that location")
	}
	if l.Kind == "n" {
		perm := "files.read"
		if write {
			perm = "files.write"
		}
		if !c.U.can(perm, l.ID) && !(write && len(c.Scope) > 0 && c.U.can("files.transfer", l.ID)) {
			return errors.New("your account may not " + map[bool]string{true: "change", false: "browse"}[write] + " files on that device")
		}
		if l.Folder != "" && !c.U.folderOK(l.ID, l.Folder) {
			return errors.New("your account may not open that folder")
		}
		return nil
	}
	if !canSome(c.U, "nas.use") || !c.U.storageOK(l.ID, write) {
		return errors.New("your account may not " + map[bool]string{true: "write to", false: "use"}[write] + " that storage connection")
	}
	return nil
}

// fsRoute forwards the request when the location lives elsewhere; returns true if handled.
func (a *App) fsRoute(w http.ResponseWriter, r *http.Request, c *Ctx, l Loc) bool {
	a.mu.Lock()
	self := a.node.NodeID
	target := ""
	if l.Kind == "n" && l.ID != self {
		target = l.ID
	} else if l.Kind == "s" {
		if s := decode[StorageRec](a.recGet("storage", l.ID)); s != nil {
			if v := a.storageViaLocked(s); v != "" && v != self && a.isOnline(v) {
				target = v
			}
		}
	}
	a.mu.Unlock()
	if target == "" {
		return false
	}
	if c.Proxied {
		fail(w, 400, "that location is not on this device")
		return true
	}
	a.proxy(w, r, c, target)
	return true
}

func (a *App) locFromReq(w http.ResponseWriter, r *http.Request) (Loc, bool) {
	l, err := parseLoc(r.URL.Query().Get("loc"))
	if err != nil {
		fail(w, 400, err.Error())
		return l, false
	}
	return l, true
}

// ---------- roots ----------

func (a *App) hFsRoots(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	nodes := []map[string]any{}
	for _, rr := range a.recList("node") {
		n := decode[NodeRec](rr)
		if n == nil || !c.U.can("files.read", rr.ID) {
			continue
		}
		fs := []string{}
		for _, f := range n.Folders {
			if c.U.folderOK(rr.ID, f) {
				fs = append(fs, f)
			}
		}
		idx := int64(0)
		if ix := a.indexes[rr.ID]; ix != nil {
			idx = ix.At
		}
		nodes = append(nodes, map[string]any{"os": n.OS, "id": rr.ID, "name": n.Name, "kind": n.Kind, "online": a.isOnline(rr.ID), "folders": fs, "sysRoots": n.SysRoots, "indexAt": idx, "wake": n.Wake})
	}
	stores := []map[string]any{}
	if c.U.can("nas.use", a.node.NodeID) {
		for _, rr := range a.recList("storage") {
			if s := decode[StorageRec](rr); s != nil && c.U.storageOK(rr.ID, false) {
				stores = append(stores, map[string]any{"id": rr.ID, "name": s.Name, "type": s.Type, "host": s.Host, "rw": c.U.storageOK(rr.ID, true)})
			}
		}
	}
	for _, st := range stores {
		if e, ok := storageAboutCache.Load(st["id"]); ok {
			ab := e.(*aboutEntry)
			st["free"], st["total"], st["used"] = ab.Free, ab.Total, ab.Used
			if time.Since(ab.at) > 5*time.Minute && st["type"] == "cloud" {
				go a.storageAbout(st["id"].(string))
			}
		} else if st["type"] == "cloud" {
			go a.storageAbout(st["id"].(string)) // for the next look
		}
	}
	writeJSON(w, 200, map[string]any{"nodes": nodes, "storage": stores, "self": a.node.NodeID, "phones": a.phonesFor(c)})
}

// ---------- list ----------

func (a *App) hFsList(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	// a sleeping node: answer from the saved index
	if l.Kind == "n" && !c.Proxied {
		a.mu.Lock()
		off := l.ID != a.node.NodeID && !a.isOnline(l.ID)
		ix := a.indexes[l.ID]
		a.mu.Unlock()
		if off {
			if ix == nil {
				fail(w, 409, "that device is asleep and no saved index exists yet; wake it to browse")
				return
			}
			ents := ix.list(l.Folder, l.Path)
			writeJSON(w, 200, map[string]any{"entries": ents, "path": "/" + l.Path, "cached": true, "indexAt": ix.At})
			return
		}
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	if r.URL.Query().Get("stat") == "1" {
		e, err := st.Stat(l.Path)
		if err != nil {
			fail(w, 404, "not found")
			return
		}
		writeJSON(w, 200, map[string]any{"entry": e})
		return
	}
	ents, err := st.List(l.Path)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sortEntries(ents)
	// 0.7.6: a fingerprint of this one folder (not its subfolders): a pane showing it asks for
	// only this every few seconds and reloads when it changes
	hs := sha256.New()
	for _, e := range ents {
		fmt.Fprintf(hs, "%s|%d|%d|%v\n", e.Name, e.Size, e.Mod, e.Dir)
	}
	stamp := hex.EncodeToString(hs.Sum(nil))[:16]
	if r.URL.Query().Get("stamp") == "1" {
		writeJSON(w, 200, map[string]any{"stamp": stamp})
		return
	}
	// 0.9.1: each folder's total size, from the live index (blank until it is read)
	if l.Kind == "n" && l.ID == a.node.NodeID {
		if sizes := live.dirSizes(l.Folder, l.Path); sizes != nil {
			for i := range ents {
				if ents[i].Dir {
					ents[i].Tree = sizes[ents[i].Name]
				}
			}
		}
	}
	out := map[string]any{"entries": ents, "path": "/" + l.Path, "stamp": stamp}
	if l.Kind == "n" && a.ffmpegPath() != "" {
		out["vthumbs"] = true // 0.9.3: this device can make video thumbnails (it has ffmpeg)
	}
	if l.Kind == "n" && a.folderIsSysRoot(l.Folder) {
		out["sysRoot"] = true // the whole system disk: the page warns before changes (0.7.1)
	}
	writeJSON(w, 200, out)
}

// folderIsSysRoot: a shared folder that is the root of the system disk (/ or C:\).
func (a *App) folderIsSysRoot(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.node.Folders {
		if f.Name == name {
			p := filepath.Clean(f.Path)
			return p == "/" || (len(p) <= 3 && len(p) >= 2 && p[1] == ':')
		}
	}
	return false
}

func sortEntries(e []Entry) {
	sort.Slice(e, func(i, j int) bool {
		if e[i].Dir != e[j].Dir {
			return e[i].Dir
		}
		return strings.ToLower(e[i].Name) < strings.ToLower(e[j].Name)
	})
}

// ---------- read (download, resumable) ----------

const (
	previewNoDownloadCap int64 = 2 << 20
	maxPeerIndexBytes    int64 = 160 << 20
)

func isPreviewableType(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".txt", ".md", ".log", ".json", ".xml", ".yaml", ".yml", ".ini", ".conf", ".cfg",
		".csv", ".toml", ".sh", ".py", ".go", ".js", ".ts", ".css", ".html", ".htm", ".sql",
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".ico", ".svg", ".avif":
		return true
	}
	ct := mime.TypeByExtension(ext)
	return strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "text/") ||
		ct == "application/json" || ct == "application/xml" || ct == "application/javascript"
}

func parseOff(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	off, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || off < 0 {
		return 0, errors.New("invalid offset")
	}
	return off, nil
}

func (a *App) hFsRead(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	previewLimited := false
	if len(c.Scope) == 0 {
		a.mu.Lock()
		dl := c.U.can("files.download", a.node.NodeID) || c.U.can("files.download", l.ID)
		a.mu.Unlock()
		if !dl {
			if r.URL.Query().Get("preview") != "1" || !isPreviewableType(l.Base()) {
				fail(w, 403, "your account may not download files")
				return
			}
			previewLimited = true
		}
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	off, err := parseOff(r.URL.Query().Get("off"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	name := l.Base()
	if ls, ok := st.(*localStore); ok {
		p, err := ls.abs(l.Path)
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		f, err := os.Open(p)
		if err != nil {
			fail(w, 404, "cannot open the file")
			return
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || fi.IsDir() {
			fail(w, 400, "not a file")
			return
		}
		if off > fi.Size() {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fi.Size()))
			fail(w, 416, "offset past end of file")
			return
		}
		lim := fi.Size()
		if previewLimited && lim > previewNoDownloadCap {
			lim = previewNoDownloadCap
		}
		if previewLimited && off > lim {
			fail(w, 403, "preview is limited to 2 MB without download permission")
			return
		}
		setDownloadHeaders(w, r, name)
		if off > 0 {
			if _, err := f.Seek(off, io.SeekStart); err != nil {
				fail(w, 500, "cannot seek file")
				return
			}
			n := lim - off
			w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
			io.Copy(w, io.LimitReader(f, n))
			return
		}
		http.ServeContent(w, r, "", fi.ModTime(), io.NewSectionReader(f, 0, lim))
		return
	}
	e, err := st.Stat(l.Path)
	if err != nil || e.Dir {
		fail(w, 404, "not a file")
		return
	}
	if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") && strings.HasSuffix(rg, "-") {
		roff, rerr := parseOff(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
		if rerr != nil {
			fail(w, 400, "invalid range")
			return
		}
		off = roff
	}
	if off > e.Size || (r.Header.Get("Range") != "" && e.Size > 0 && off >= e.Size) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", e.Size))
		fail(w, 416, "offset past end of file")
		return
	}
	lim := e.Size
	if previewLimited && lim > previewNoDownloadCap {
		lim = previewNoDownloadCap
	}
	if previewLimited && (off > lim || (r.Header.Get("Range") != "" && lim > 0 && off >= lim)) {
		fail(w, 403, "preview is limited to 2 MB without download permission")
		return
	}
	rd, err := st.Open(l.Path, off)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rd.Close()
	setDownloadHeaders(w, r, name)
	w.Header().Set("Accept-Ranges", "bytes")
	n := lim - off
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	if off > 0 && r.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, lim-1, lim))
		w.WriteHeader(206)
	}
	io.CopyBuffer(w, io.LimitReader(rd, n), make([]byte, 512<<10))
}

func setDownloadHeaders(w http.ResponseWriter, r *http.Request, name string) {
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" || r.URL.Query().Get("preview") != "1" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	disp := "attachment"
	if r.URL.Query().Get("preview") == "1" {
		disp = "inline"
		// a web page or SVG from a shared folder must not run scripts as the signed-in user;
		// a PDF may be shown in the app's own viewer window (a frame of this page)
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if strings.Contains(ct, "html") || strings.Contains(ct, "svg") || strings.Contains(ct, "xml") {
			w.Header().Set("Content-Security-Policy", "sandbox; frame-ancestors 'self'")
		} else {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		}
	}
	w.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+urlEscape(name))
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// ---------- write (upload, resumable) ----------

func (a *App) hFsWrite(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, true); err != nil {
		fail(w, 403, err.Error())
		return
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	if l.Path == "" {
		fail(w, 400, "no file name")
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	off, err := parseOff(r.URL.Query().Get("off"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if off > 0 {
		if e, err := st.Stat(l.Path); err != nil || e.Size != off {
			cur := int64(0)
			if err == nil {
				cur = e.Size
			}
			writeJSON(w, 409, map[string]any{"error": "the partial file has a different size", "size": cur})
			return
		}
	}
	wr, err := st.Create(l.Path, off)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	n, err := io.CopyBuffer(wr, r.Body, make([]byte, 512<<10))
	if cerr := wr.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	indexDirty.Store(true)
	if len(c.Scope) == 0 {
		a.auditLog(c, "file.upload", l.String(), true)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "written": n, "size": off + n})
}

// ---------- operations ----------

func (a *App) hFsOp(w http.ResponseWriter, r *http.Request, c *Ctx) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var in struct{ Op, Loc, To, Name string }
	if json.Unmarshal(body, &in) != nil {
		fail(w, 400, "bad request")
		return
	}
	l, err := parseLoc(in.Loc)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := a.fsAuth(c, l, true); err != nil {
		fail(w, 403, err.Error())
		return
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	r.ContentLength = int64(len(body))
	if a.fsRoute(w, r, c, l) {
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	switch in.Op {
	case "sha256": // a transfer checking its copy (0.7.0): only the hash goes back
		hs, ok := st.(Hasher)
		if !ok {
			fail(w, 400, "this storage cannot hash files")
			return
		}
		sum, err := hs.Hash(l.Path)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"sha256": hex.EncodeToString(sum)})
		return
	case "mkdir":
		p := l.Path
		if in.Name != "" {
			p = cleanRel(p + "/" + path.Base("/"+in.Name))
		}
		err = st.Mkdir(p)
	case "delete":
		if l.Path == "" {
			err = errors.New("the top folder cannot be deleted")
		} else {
			err = st.Remove(l.Path)
		}
	case "rename":
		to := in.Name
		if to == "" {
			if tl, e := parseLoc(in.To); e == nil && tl.Root() == l.Root() {
				to = tl.Path
			}
		} else {
			to = cleanRel(path.Dir("/"+l.Path) + "/" + path.Base("/"+to))
		}
		if to == "" {
			err = errors.New("missing new name")
		} else {
			dstLoc := l
			dstLoc.Path = to
			if aerr := a.fsAuth(c, dstLoc, true); aerr != nil {
				fail(w, 403, aerr.Error())
				return
			}
			err = st.Rename(l.Path, to)
		}
	default:
		err = errors.New("unknown operation")
	}
	indexDirty.Store(true)
	if len(c.Scope) == 0 {
		a.auditLog(c, "file."+in.Op, l.String()+" "+in.Name, err == nil)
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

func (a *App) hFsSearch(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" {
		fail(w, 400, "enter something to search for")
		return
	}
	if l.Kind == "n" {
		a.mu.Lock()
		off := l.ID != a.node.NodeID && !a.isOnline(l.ID)
		ix := a.indexes[l.ID]
		a.mu.Unlock()
		if off && ix != nil {
			writeJSON(w, 200, map[string]any{"results": ix.search(l.Folder, l.Path, q), "cached": true})
			return
		}
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	type hit struct {
		Path string `json:"path"`
		Entry
	}
	out := []hit{}
	end := time.Now().Add(20 * time.Second)
	var walk func(p string, depth int)
	walk = func(p string, depth int) {
		if depth > 10 || len(out) >= 300 || time.Now().After(end) {
			return
		}
		ents, err := st.List(p)
		if err != nil {
			return
		}
		for _, e := range ents {
			cp := cleanRel(p + "/" + e.Name)
			if strings.Contains(strings.ToLower(e.Name), q) {
				out = append(out, hit{"/" + cp, e})
			}
			if e.Dir {
				walk(cp, depth+1)
			}
		}
	}
	walk(l.Path, 0)
	writeJSON(w, 200, map[string]any{"results": out})
}

// ---------- folder index (browse a sleeping PC) ----------

type IndexEntry struct {
	P string `json:"p"` // folder/relative/path
	S int64  `json:"s"`
	M int64  `json:"m"`
	D bool   `json:"d,omitempty"`
	T int64  `json:"t,omitempty"` // a folder's total size (0.9.1)
}

type FolderIndex struct {
	Node    string       `json:"node"`
	At      int64        `json:"at"`
	Entries []IndexEntry `json:"entries"`
}

func (ix *FolderIndex) list(folder, p string) []Entry {
	out := []Entry{}
	prefix := folder + "/"
	if p != "" {
		prefix += p + "/"
	}
	for _, e := range ix.Entries {
		if folder == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(e.P, prefix); ok && rest != "" && !strings.Contains(rest, "/") {
			out = append(out, Entry{Name: rest, Dir: e.D, Size: e.S, Mod: e.M, Tree: e.T})
		}
	}
	sortEntries(out)
	return out
}

func (ix *FolderIndex) search(folder, p, q string) []map[string]any {
	out := []map[string]any{}
	prefix := folder + "/"
	if p != "" {
		prefix += p + "/"
	}
	for _, e := range ix.Entries {
		if rest, ok := strings.CutPrefix(e.P, prefix); ok && strings.Contains(strings.ToLower(path.Base(rest)), q) {
			out = append(out, map[string]any{"path": "/" + strings.TrimPrefix(e.P, folder+"/"), "name": path.Base(rest), "dir": e.D, "size": e.S, "mod": e.M})
			if len(out) >= 300 {
				break
			}
		}
	}
	return out
}

// indexMaxEntries caps the flat index of one device (shared out between its folders).
const indexMaxEntries = 400000

var buildIndexMu sync.Mutex

// buildIndex gives this device's index of its published folders. 0.9.1: written from the
// live index (liveindex.go), which keeps itself current. 0.9.3: a folder whose live tree is
// still on its first read (a busy NAS can take long) comes from the last index made, or is
// read here when that has none, instead of the whole index waiting for it; before this a
// folder published later never reached the index (and the search) while any tree was busy.
func (a *App) buildIndex() *FolderIndex {
	buildIndexMu.Lock()
	defer buildIndexMu.Unlock()
	a.mu.Lock()
	folders := append([]Folder{}, a.node.Folders...)
	id := a.node.NodeID
	old := a.indexes[id]
	a.mu.Unlock()
	live.sync(folders, a.cpuIdle)
	ver := live.version()
	ix, missing, ok := live.flatten(id, indexMaxEntries, 2*time.Second)
	if !ok {
		ix, missing = &FolderIndex{Node: id, At: time.Now().Unix()}, nil
		for _, f := range folders {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		want := map[string]bool{}
		for _, m := range missing {
			want[m] = true
		}
		had := map[string]bool{}
		if old != nil {
			for _, e := range old.Entries {
				if f, _, _ := strings.Cut(e.P, "/"); want[f] {
					ix.Entries = append(ix.Entries, e)
					had[f] = true
				}
			}
		}
		for _, f := range folders {
			if want[f.Name] && !had[f.Name] {
				walkFolderIndex(ix, f, len(ix.Entries)+indexMaxEntries/max(1, len(folders)))
			}
		}
	}
	if len(missing) == 0 {
		liveFlatVer.Store(ver)
	} else {
		// written again once the missing trees are read (their version then changes)
		liveFlatVer.Store(ver - 1)
	}
	a.vault.Save("index-"+id+".dat", ix) // browsable while asleep, also after a restart
	maybeFreeOSMemory(len(ix.Entries), 50000)
	return ix
}

// walkFolderIndex reads one published folder into ix (used until its live tree is ready).
func walkFolderIndex(ix *FolderIndex, f Folder, limit int) {
	base := f.Path
	filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(ix.Entries) >= limit {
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
		ix.Entries = append(ix.Entries, IndexEntry{P: f.Name + "/" + filepath.ToSlash(rel), S: fi.Size(), M: fi.ModTime().Unix(), D: d.IsDir()})
		return nil
	})
}

func (a *App) indexLoop() {
	// load saved peer indexes
	if ents, err := os.ReadDir(a.dir); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), "index-") {
				var ix FolderIndex
				if a.vault.Load(e.Name(), &ix) == nil {
					a.mu.Lock()
					a.indexes[ix.Node] = &ix
					a.mu.Unlock()
				}
			}
		}
	}
	time.Sleep(20 * time.Second)
	for {
		if a.inSite() {
			a.mu.Lock()
			own := a.indexes[a.node.NodeID]
			a.mu.Unlock()
			// 0.9.1: the live index keeps itself current at low priority; this only writes it
			// out for the other devices when it changed
			a.mu.Lock()
			folders := append([]Folder{}, a.node.Folders...)
			a.mu.Unlock()
			live.sync(folders, a.cpuIdle)
			indexDirty.Store(false)
			if own == nil || live.version() != liveFlatVer.Load() {
				ix := a.buildIndex()
				a.mu.Lock()
				a.indexes[ix.Node] = ix
				a.mu.Unlock()
			}
			peers := a.onlinePeers()
			for _, p := range peers {
				a.fetchIndex(p)
			}
			// a sleeping device's index that this device never received, or an older copy:
			// taken from another device that kept one (0.6.3), so whichever device holds the
			// relay next can still show the folders of devices that are asleep
			a.fetchStoredIndexes(peers)
		}
		time.Sleep(2 * time.Minute)
	}
}

// indexDirty is set when files change through the app, so the index is rebuilt soon.
var indexDirty atomic.Bool

// liveFlatVer: the live index's version when the flat index was last written from it.
var liveFlatVer atomic.Int64

func (a *App) fetchIndex(id string) {
	a.mu.Lock()
	since := int64(0)
	if ix := a.indexes[id]; ix != nil {
		since = ix.At
	}
	a.mu.Unlock()
	resp, err := a.peerDo(id, "GET", "/api/peer/index?since="+strconv.FormatInt(since, 10), nil, "", 2*time.Minute)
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
	var ix FolderIndex
	if json.NewDecoder(io.LimitReader(gz, maxPeerIndexBytes)).Decode(&ix) != nil || ix.Node != id {
		return
	}
	a.mu.Lock()
	a.indexes[id] = &ix
	a.mu.Unlock()
	a.vault.Save("index-"+id+".dat", &ix)
	maybeFreeOSMemory(len(ix.Entries), 50000)
}

// indexNow: "Update index" was pressed; rebuild without waiting for an idle moment.
var indexNow atomic.Bool

// cpuIdle: the processor has been under 25% for the last sample.
func (a *App) cpuIdle() bool {
	if a.met == nil {
		return true
	}
	a.met.mu.Lock()
	defer a.met.mu.Unlock()
	return a.met.cpu < 25
}

// fetchStoredIndexes asks online devices for their stored copies of the indexes of
// devices that are not online, when this device has none or an older one.
func (a *App) fetchStoredIndexes(peers []string) {
	online := map[string]bool{}
	for _, p := range peers {
		online[p] = true
	}
	a.mu.Lock()
	want := map[string]int64{}
	for _, r := range a.recList("node") {
		if r.ID == a.node.NodeID || online[r.ID] {
			continue
		}
		at := int64(0)
		if ix := a.indexes[r.ID]; ix != nil {
			at = ix.At
		}
		want[r.ID] = at
	}
	a.mu.Unlock()
	for id, at := range want {
		for _, p := range peers {
			resp, err := a.peerDo(p, "GET", "/api/peer/index?node="+id+"&since="+strconv.FormatInt(at, 10), nil, "", time.Minute)
			if err != nil {
				continue
			}
			ok := false
			if resp.StatusCode == 200 {
				if gz, err := gzip.NewReader(resp.Body); err == nil {
					var ix FolderIndex
					if json.NewDecoder(io.LimitReader(gz, maxPeerIndexBytes)).Decode(&ix) == nil && ix.Node == id && ix.At > at {
						a.mu.Lock()
						a.indexes[id] = &ix
						a.mu.Unlock()
						a.vault.Save("index-"+id+".dat", &ix)
						maybeFreeOSMemory(len(ix.Entries), 50000)
						ok = true
					}
					gz.Close()
				}
			}
			resp.Body.Close()
			if ok {
				break
			}
		}
	}
}

// hIndexRefresh: "Update index" on a device (0.6.3).
func (a *App) hIndexRefresh(w http.ResponseWriter, r *http.Request, c *Ctx) {
	live.rescanAll()
	ix := a.buildIndex()
	a.mu.Lock()
	a.indexes[ix.Node] = ix
	a.mu.Unlock()
	indexDirty.Store(false)
	// every other device fetches it now, before this one may go back to sleep
	var wg sync.WaitGroup
	for _, p := range a.onlinePeers() {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if resp, err := a.peerDo(p, "POST", "/api/peer/indexkick", strings.NewReader(`{"from":"`+ix.Node+`"}`), "", 2*time.Minute); err == nil {
				resp.Body.Close()
			}
		}(p)
	}
	wg.Wait()
	writeJSON(w, 200, map[string]any{"ok": true, "at": ix.At, "entries": len(ix.Entries)})
}

func (a *App) hPeerIndexKick(w http.ResponseWriter, r *http.Request) {
	var in struct{ From string }
	if !readJSON(w, r, &in) {
		return
	}
	a.fetchIndex(in.From)
	okJSON(w)
}

func (a *App) hPeerIndex(w http.ResponseWriter, r *http.Request) {
	// another device's index this device keeps a copy of (0.6.3)
	if other := r.URL.Query().Get("node"); other != "" && other != a.node.NodeID {
		a.mu.Lock()
		ix := a.indexes[other]
		a.mu.Unlock()
		if since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64); ix == nil || since >= ix.At {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		gz := gzip.NewWriter(w)
		json.NewEncoder(gz).Encode(ix)
		gz.Close()
		return
	}
	a.mu.Lock()
	ix := a.indexes[a.node.NodeID]
	a.mu.Unlock()
	if ix == nil || live.version() != liveFlatVer.Load() {
		ix = a.buildIndex()
		a.mu.Lock()
		a.indexes[ix.Node] = ix
		a.mu.Unlock()
	}
	if since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64); since >= ix.At {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	gz := gzip.NewWriter(w)
	json.NewEncoder(gz).Encode(ix)
	gz.Close()
}

// ---------- published folders and the folder picker ----------

func (a *App) hBrowse(w http.ResponseWriter, r *http.Request, c *Ctx) {
	type dir struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	p := r.URL.Query().Get("path")
	out := []dir{}
	if p == "" {
		for _, d := range rootDirs() {
			out = append(out, dir{d, d})
		}
		writeJSON(w, 200, map[string]any{"path": "", "parent": "", "dirs": out})
		return
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		fail(w, 400, "not a full path")
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		fail(w, 400, browseErr(p, err))
		return
	}
	for _, e := range ents {
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(p, e.Name())); err == nil {
				isDir = fi.IsDir()
			}
		}
		if isDir && !strings.HasPrefix(e.Name(), "$") {
			out = append(out, dir{e.Name(), filepath.Join(p, e.Name())})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	writeJSON(w, 200, map[string]any{"path": p, "parent": parent, "dirs": out})
}

func (a *App) hFolderAdd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name, Path string
		Subfolders *bool // nil = include subfolders
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name, in.Path = strings.TrimSpace(in.Name), strings.TrimSpace(in.Path)
	// a drive root picked in an app: "C:" is "C:\", and its default name "C:" becomes "C drive" (0.6.2)
	if len(in.Path) == 2 && in.Path[1] == ':' {
		in.Path += `\`
	}
	if len(in.Name) == 2 && in.Name[1] == ':' {
		in.Name = in.Name[:1] + " drive"
	}
	in.Name = strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, in.Name), " .")
	fi, err := os.Stat(in.Path)
	switch {
	case in.Name == "" || len(in.Name) > 40:
		fail(w, 400, "enter a name for the folder, up to 40 characters")
		return
	case err != nil || !filepath.IsAbs(in.Path):
		fail(w, 400, "the folder "+in.Path+" was not found on this device")
		return
	case !fi.IsDir():
		fail(w, 400, in.Path+" is a file, not a folder")
		return
	}
	a.mu.Lock()
	for _, f := range a.node.Folders {
		if strings.EqualFold(f.Name, in.Name) {
			a.mu.Unlock()
			fail(w, 409, "a folder with that name is already published")
			return
		}
	}
	a.node.Folders = append(a.node.Folders, Folder{Name: in.Name, Path: filepath.Clean(in.Path), NoSub: in.Subfolders != nil && !*in.Subfolders})
	a.saveNode()
	a.publishSelfLocked()
	a.mu.Unlock()
	a.auditLog(c, "folder.publish", in.Name+" = "+in.Path, true)
	go func() {
		ix := a.buildIndex()
		a.mu.Lock()
		a.indexes[ix.Node] = ix
		a.mu.Unlock()
	}()
	okJSON(w)
}

// hFolderEdit changes a published folder's settings: its path on this device, whether
// subfolders are included, and which subfolders do not inherit the publishing. The name
// stays: user access in Admin › Users refers to it.
func (a *App) hFolderEdit(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name, Path string
		Subfolders *bool    // nil = unchanged
		Exclude    []string // nil = unchanged
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Path = strings.TrimSpace(in.Path)
	if in.Path != "" {
		fi, err := os.Stat(in.Path)
		if err != nil || !fi.IsDir() || !filepath.IsAbs(in.Path) {
			fail(w, 400, "enter the full path of a folder that exists on this device")
			return
		}
		in.Path = filepath.Clean(in.Path)
	}
	var excl []string
	if in.Exclude != nil {
		var err error
		if excl, err = cleanExcludes(in.Exclude); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	a.mu.Lock()
	i := -1
	for j, f := range a.node.Folders {
		if f.Name == in.Name {
			i = j
		}
	}
	if i < 0 {
		a.mu.Unlock()
		fail(w, 404, "that folder is not published on this device")
		return
	}
	f := a.node.Folders[i]
	if in.Path != "" && in.Path != f.Path {
		f.Path = in.Path
		if in.Exclude == nil {
			excl, in.Exclude = nil, []string{} // exclusions belonged to the old folder
		}
	}
	if in.Subfolders != nil {
		f.NoSub = !*in.Subfolders
	}
	if in.Exclude != nil {
		f.Exclude = excl
	}
	if len(f.Exclude) == 0 {
		f.Exclude = nil
	}
	a.node.Folders[i] = f
	a.saveNode()
	a.publishSelfLocked()
	a.mu.Unlock()
	detail := f.Name + " = " + f.Path
	if f.NoSub {
		detail += ", top level only"
	} else if len(f.Exclude) > 0 {
		detail += ", excluding " + strings.Join(f.Exclude, ", ")
	}
	a.auditLog(c, "folder.edit", detail, true)
	go func() {
		ix := a.buildIndex()
		a.mu.Lock()
		a.indexes[ix.Node] = ix
		a.mu.Unlock()
	}()
	writeJSON(w, 200, f)
}

func (a *App) hFolderDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	name := r.URL.Query().Get("name")
	a.mu.Lock()
	kept := []Folder{}
	for _, f := range a.node.Folders {
		if f.Name != name {
			kept = append(kept, f)
		}
	}
	a.node.Folders = kept
	a.saveNode()
	a.publishSelfLocked()
	a.mu.Unlock()
	a.auditLog(c, "folder.unpublish", name, true)
	okJSON(w)
}

func (a *App) hShares(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, smbShares())
}

// ---------- storage connections ----------

var secretOpts = []string{"token", "key", "keyPass", "secret_access_key", "client_secret"}

func (a *App) hStorageSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		StorageRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	s := in.StorageRec
	s.Name = strings.TrimSpace(s.Name)
	valid := map[string]bool{"smb": true, "ftp": true, "ftps": true, "sftp": true, "webdav": true, "webdavs": true, "cloud": true, "path": true, "nfs": true}
	if s.Name == "" || !valid[s.Type] {
		fail(w, 400, "enter a name and choose a type")
		return
	}
	if s.Type != "cloud" && s.Type != "path" && s.Type != "nfs" && strings.TrimSpace(s.Host) == "" {
		fail(w, 400, "enter the server name or address")
		return
	}
	if s.Opts == nil {
		s.Opts = map[string]string{}
	}
	if err := validateStorageFields(&s); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id := in.ID
	if id == "" {
		id = "st-" + randHex(6)
	} else if old := decode[StorageRec](a.recGet("storage", id)); old != nil && sameServer(old, &s) {
		if s.Pass == "" {
			s.Pass = old.Pass
		}
		for _, k := range append(secretOpts, "hostkey") {
			if s.Opts[k] == "" && old.Opts[k] != "" {
				s.Opts[k] = old.Opts[k]
			}
		}
	}
	if err := a.sput(c, "storage", id, s, false); err != nil {
		fail(w, 400, err.Error())
		return
	}
	go a.auditLog(c, "storage.save", s.Name, true)
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

// sameServer: saved passwords and keys are only reused for the same server and account,
// so changing the address cannot send a stored password somewhere else.
func sameServer(o, n *StorageRec) bool {
	return o.Type == n.Type && strings.EqualFold(o.Host, n.Host) && o.Port == n.Port && o.User == n.User && o.Opts["provider"] == n.Opts["provider"]
}

func (a *App) hStorageDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if a.delSigned(w, c, "storage", id) {
		a.auditLog(c, "storage.delete", id, true)
	}
}

func (a *App) hStorageTest(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		StorageRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	s := in.StorageRec
	a.mu.Lock()
	if in.ID != "" {
		if old := decode[StorageRec](a.recGet("storage", in.ID)); old != nil {
			if s.Type == "" {
				s = *old
			} else if sameServer(old, &s) {
				if s.Pass == "" {
					s.Pass = old.Pass
				}
				if s.Opts == nil {
					s.Opts = map[string]string{}
				}
				for k, v := range old.Opts {
					if s.Opts[k] == "" {
						s.Opts[k] = v
					}
				}
			}
		}
	}
	rc := a.rclonePath()
	a.mu.Unlock()
	if storageMasterOnly(&s) && !c.U.Master {
		fail(w, 403, "only the master can use mounted-path or custom cloud storage")
		return
	}
	if s.Opts == nil {
		s.Opts = map[string]string{}
	}
	if err := validateStorageFields(&s); err != nil {
		fail(w, 400, err.Error())
		return
	}
	start := time.Now()
	s.Opts["folders"] = "" // the test lists every folder, for choosing which the site may use
	st, err := openBackend(&s, rc)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	defer st.Close()
	ents, err := st.List("")
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	names, dirs := []string{}, []string{}
	for i, e := range ents {
		if i < 8 {
			names = append(names, e.Name)
		}
		if e.Dir && len(dirs) < 1000 {
			dirs = append(dirs, e.Name)
		}
	}
	sort.Strings(dirs)
	writeJSON(w, 200, map[string]any{"ok": true, "ms": time.Since(start).Milliseconds(), "count": len(ents), "sample": names, "dirs": dirs, "hostkey": s.Opts["seenHostkey"], "providers": cloudProviders})
}

// browseErr explains why a folder cannot be opened (0.6.2). On a Synology the
// package runs as its own DSM user, which sees only the shared folders it was given.
func browseErr(p string, err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return p + " does not exist (any more) on this device"
	case errors.Is(err, os.ErrPermission):
		if isDSM() {
			share := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 3)
			name := p
			if len(share) >= 2 {
				name = share[1]
			}
			return "DSM does not let Action Tunnel into " + p + ". In DSM: Control Panel › Shared Folder › " + name +
				" › Edit › Permissions › choose \"System internal user\" in the list › tick Read/Write for ActionTunnel › Save. Then try again."
		}
		if runtime.GOOS == "windows" {
			return "Windows does not let the Action Tunnel service into " + p + " (access denied). Folders of other accounts or protected system folders cannot be shared."
		}
		return "no permission to open " + p + " (the Action Tunnel service runs as user " + currentUser() + ")"
	}
	return "cannot open " + p + ": " + err.Error()
}

func currentUser() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "actiontunnel"
}
