package main

import (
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
	if c.U != nil && a.othersBackupLocked(c.U, l, false) {
		return errOthersBackup
	}
	if l.Kind == "n" {
		if write && l.Folder != "" && c.U.readOnlyFolder(l.ID, l.Folder) {
			return errors.New("your account may only look in that folder")
		}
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
			// the Files tab does not show what a PC publishes for its backup
			if r.URL.Query().Get("files") == "1" && strings.HasPrefix(f, pcSourcePrefix) {
				continue
			}
			if c.U.folderOK(rr.ID, f) {
				fs = append(fs, f)
			}
		}
		idx := int64(0)
		if m := a.ix.meta(rr.ID); m != nil {
			idx = m.At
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
				fail(w, 409, errNoIndex.Error())
				return
			}
			ents := a.filesListing(r, l, a.hideOthersBackups(c, l, a.ixList(l.ID, l.Folder, l.Path)))
			writeJSON(w, 200, map[string]any{"entries": ents, "path": "/" + l.Path, "cached": true, "indexAt": m.At})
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
		var fae *folderAccessError
		if errors.As(err, &fae) {
			hasHelper, hasAddon, taskCmd := a.dsmFolderGrantInfo()
			payload := map[string]any{
				"error":  fae.Msg,
				"reason": fae.Reason,
				"path":   fae.Path,
				"os":     osName(),
			}
			if fae.Reason == "no_permission" && (osName() == "synology" || isDSM()) {
				payload["hasHelper"] = hasHelper
				payload["hasDSMAddon"] = hasAddon
				payload["canGrant"] = hasHelper || hasAddon
				payload["helperCmd"] = taskCmd
			}
			writeJSON(w, 400, payload)
			return
		}
		fail(w, 400, err.Error())
		return
	}
	ents = a.filesListing(r, l, a.hideOthersBackups(c, l, ents))
	sortEntries(ents)
	// 0.7.6: a fingerprint of this one folder (not its subfolders): a pane showing it asks for
	// only this every few seconds and reloads when it changes
	hs := sha256.New()
	for _, e := range ents {
		if e.Dir && housekeepingDir(e.Name) {
			continue // after 0.9.9: a NAS writing its own thumbnails (@eaDir) is no change to show
		}
		fmt.Fprintf(hs, "%s|%d|%d|%v\n", e.Name, e.Size, e.Mod, e.Dir)
	}
	stamp := hex.EncodeToString(hs.Sum(nil))[:16]
	if r.URL.Query().Get("stamp") == "1" {
		writeJSON(w, 200, map[string]any{"stamp": stamp})
		return
	}
	// 0.9.1: each folder's total size, from the live index (blank until it is read)
	updating := false
	if l.Kind == "n" && l.ID == a.node.NodeID {
		var sizes map[string]int64
		if sizes, updating = live.dirSizes(l.Folder, l.Path); sizes != nil {
			for i := range ents {
				if ents[i].Dir {
					ents[i].Tree = sizes[ents[i].Name]
				}
			}
		}
	}
	out := map[string]any{"entries": ents, "path": "/" + l.Path, "stamp": stamp}
	if updating {
		out["updating"] = true // the folder sizes are being checked: ask again
	}
	// after 0.9.9: the folder's real path on this device, for "Copy folder path" (Duplicate
	// files). Only for accounts that may configure the device, as they see the paths anyway.
	if ls, ok := st.(*localStore); ok && l.Kind == "n" {
		a.mu.Lock()
		conf := c.U.can("devices.config", a.node.NodeID)
		a.mu.Unlock()
		if conf {
			if p, err := ls.abs(l.Path); err == nil {
				out["abs"] = p
			}
		}
	}
	if l.Kind == "n" {
		hasVid := false
		for _, e := range ents {
			if !e.Dir && isVideoThumb(e.Name) {
				hasVid = true
				break
			}
		}
		if ff := a.ffmpegPath(); ff != "" && hasVid && isDSM() && ff != a.ownFfmpeg() && a.fetchOwnFfmpeg() {
			// after 1.0.1: DSM's own ffmpeg has no H.264/HEVC decoder and no picture output, so
			// it makes no thumbnails; a full one is fetched into the data folder first
			out["ffmpegState"] = "installing"
		} else if ff != "" {
			depKnownSet("ffmpeg", true)
			out["vthumbs"] = true // 0.9.3: this device can make video thumbnails (it has ffmpeg)
			if j := depJobGet("ffmpeg"); ff != a.ownFfmpeg() && j.State == "error" && j.Error != "" {
				out["ffmpegError"] = j.Error
			}
		} else {
			for _, e := range ents {
				if !e.Dir && isVideoThumb(e.Name) {
					out["ffmpegState"] = a.ensureDep("ffmpeg", c)
					if out["ffmpegState"] == "missing" {
						// after 1.0.1: say why, so the page does not just show no thumbnails
						if j := depJobGet("ffmpeg"); j.State == "error" && j.Error != "" {
							out["ffmpegError"] = j.Error
						} else if _, err := ffmpegDownload(); err != nil {
							out["ffmpegError"] = err.Error()
						}
					}
					break
				}
			}
		}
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
	// "bytes=N-" and "bytes=N-M": an iPhone asks for "bytes=0-1" first and plays nothing without a 206
	end := int64(-1)
	if rg, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
		if from, to, ok := strings.Cut(rg, "-"); ok && from != "" && !strings.Contains(rg, ",") {
			roff, rerr := parseOff(from)
			if rerr == nil && to != "" {
				end, rerr = parseOff(to)
			}
			if rerr != nil || (to != "" && end < roff) {
				fail(w, 400, "invalid range")
				return
			}
			off = roff
		}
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
	last := lim - 1
	if end >= 0 && end < last {
		last = end
	}
	n := last + 1 - off
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	if (off > 0 || end >= 0) && r.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, last, lim))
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
		if cerr := a.coversOthersBackup(c, l); cerr != nil {
			fail(w, 403, cerr.Error())
			return
		}
		if l.Path == "" {
			err = errors.New("the top folder cannot be deleted")
		} else {
			err = st.Remove(l.Path)
		}
	case "rename":
		if cerr := a.coversOthersBackup(c, l); cerr != nil {
			fail(w, 403, cerr.Error())
			return
		}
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
	if l.Kind == "n" && fromCopy(r, c) {
		a.mu.Lock()
		off := l.ID != a.node.NodeID && !a.isOnline(l.ID)
		a.mu.Unlock()
		if off && a.ixForward(w, r, c, a.ixKeeperFor(l.ID)) {
			return
		}
		if off && a.ix.meta(l.ID) != nil {
			hidden, found := a.fileTreeHidden(c, l, r.URL.Query().Get("files") == "1"), []map[string]any{}
			for _, h := range a.ixSearch(l.ID, l.Folder, l.Path, q) {
				if p, _ := h["path"].(string); !hidden(p) {
					found = append(found, h)
				}
			}
			writeJSON(w, 200, map[string]any{"results": found, "cached": true})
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
	hidden := a.fileTreeHidden(c, l, r.URL.Query().Get("files") == "1")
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
			if hidden(cp) {
				continue
			}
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
	T int64  `json:"t,omitempty"` // a folder's total size on disk (0.9.1)
	// 1.0.8: what Disk usage needs, so it is answered from the saved copy
	K int64  `json:"k,omitempty"` // a file: space on disk minus size
	F int64  `json:"f,omitempty"` // a folder: files below it
	N int64  `json:"n,omitempty"` // a folder: folders below it
	H bool   `json:"h,omitempty"` // not listed or searched: housekeeping, or the published folder itself
	Q string `json:"q,omitempty"` // a published folder: the settings it was read with
	X bool   `json:"x,omitempty"` // a published folder: too big, not all of it is here
}

type FolderIndex struct {
	Node    string       `json:"node"`
	At      int64        `json:"at"`
	Entries []IndexEntry `json:"entries"`
}

// ixList: what a folder of a sleeping device held, from the saved copy of its index.
func (a *App) ixList(node, folder, p string) []Entry {
	out := []Entry{}
	prefix := folder
	if p != "" {
		prefix += "/" + p
	}
	a.ix.scan(node, prefix, func(e IndexEntry) bool {
		if rest, ok := strings.CutPrefix(e.P, prefix+"/"); ok && rest != "" && !e.H && !strings.Contains(rest, "/") {
			out = append(out, Entry{Name: rest, Dir: e.D, Size: e.S, Mod: e.M, Tree: e.T})
		}
		return true
	})
	sortEntries(out)
	return out
}

// ixSearch: names below a folder of a sleeping device that hold q.
func (a *App) ixSearch(node, folder, p, q string) []map[string]any {
	out := []map[string]any{}
	prefix := folder
	if p != "" {
		prefix += "/" + p
	}
	a.ix.scan(node, prefix, func(e IndexEntry) bool {
		if e.H || e.P == prefix || !strings.Contains(strings.ToLower(path.Base(e.P)), q) {
			return true
		}
		out = append(out, map[string]any{"path": "/" + strings.TrimPrefix(e.P, folder+"/"), "name": path.Base(e.P), "dir": e.D, "size": e.S, "mod": e.M})
		return len(out) < 300
	})
	return out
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
	go a.refreshOwnIndex()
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
	go a.refreshOwnIndex()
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
