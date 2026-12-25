package main

// ---------- Cluster Master Content Sharing (File Drop Downloads) ----------
//
// Allows signed-in users to select files or folders on the Cluster Master and generate
// external download links with configurable expiration, maximum number of uses, and
// zero-account tunnel support. Downloads support HTTP Range requests (206 Partial Content)
// for resumable transfers, and session-based use counting so disconnects/resumes do not
// burn extra uses.

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dropMaxShares      = 200
	dropMaxShareFiles  = 5000
	dropMaxSessionHist = 100
)

type DropShareFile struct {
	ID      string `json:"id"`
	RelPath string `json:"relPath"`
	AbsPath string `json:"absPath,omitempty"` // never returned to guest callers
	// a file in a published folder of another device (drop_pubfolders.go): no AbsPath
	Node    string `json:"node,omitempty"`
	Loc     string `json:"loc,omitempty"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

type DropShare struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	CreatedBy  string   `json:"createdBy"`
	TokenHash  string   `json:"tokenHash,omitempty"`
	E2EKey     string   `json:"e2eKey,omitempty"`
	CreatedAt  int64    `json:"createdAt"`
	UpdatedAt  int64    `json:"updatedAt"`
	ExpiresAt  int64    `json:"expiresAt"` // 0 = never expires
	MaxUses    int      `json:"maxUses"`   // 0 = unlimited
	Uses       int      `json:"uses"`
	Sessions   []string `json:"sessions,omitempty"`
	TotalBytes int64    `json:"totalBytes"`
	Tunnel     string   `json:"tunnel,omitempty"`
	Closed     bool     `json:"closed,omitempty"`
	ClosedAt   int64    `json:"closedAt,omitempty"`
	// KeepOpen (after 0.9.9): a link with uses left stays open (with its tunnel) after a guest
	// finishes. Off by default: the first finished download closes the link and its tunnel,
	// because a Cloudflare quick tunnel cannot come back under the same address.
	KeepOpen bool            `json:"keepOpen,omitempty"`
	Files    []DropShareFile `json:"files"`
	// DirectReqs: guests on a tunnel link whose browser can only use Direct Save asking the
	// sender for a Direct link instead (drop_directreq.go).
	DirectReqs []DropDirectReq `json:"directReqs,omitempty"`
	// FromShare: this share is the Direct-link copy made when a request on that share was approved.
	FromShare string `json:"fromShare,omitempty"`
}

func (a *App) dropSharesFile() string { return filepath.Join(a.dir, "drop-shares.json") }

func (a *App) dropSharesLocked() []DropShare {
	var shares []DropShare
	if b, err := os.ReadFile(a.dropSharesFile()); err == nil {
		_ = json.Unmarshal(b, &shares)
	}
	return shares
}

func (a *App) dropSaveSharesLocked(shares []DropShare) error {
	if len(shares) > dropMaxShares {
		sort.Slice(shares, func(i, j int) bool { return shares[i].UpdatedAt > shares[j].UpdatedAt })
		shares = shares[:dropMaxShares]
	}
	b, _ := json.Marshal(shares)
	tmp := a.dropSharesFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.dropSharesFile())
}

func (a *App) dropFindShareByTokenLocked(shares []DropShare, tok string) int {
	if tok == "" {
		return -1
	}
	h := dropHashToken(tok)
	for i := range shares {
		if shares[i].TokenHash != "" && hmac.Equal([]byte(shares[i].TokenHash), []byte(h)) {
			return i
		}
	}
	return -1
}

// dropAllowedRootsForUser returns the allowed filesystem roots on the Cluster Master for
// a non-admin user (published folders they can read + the Cluster Master drop saveDir).
func (a *App) dropAllowedRootsForUser(c *Ctx, cfg DropConfig) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		abs, err := filepath.Abs(filepath.Clean(p))
		if err != nil {
			return
		}
		key := strings.ToLower(abs)
		if !seen[key] {
			seen[key] = true
			roots = append(roots, abs)
		}
	}
	for _, f := range a.node.Folders {
		if c.U.folderOK(a.node.NodeID, f.Name) {
			add(f.Path)
		}
	}
	if cfg.SaveDir != "" {
		add(cfg.SaveDir)
	}
	return roots
}

func dropPathWithinRoots(target string, roots []string) bool {
	abs, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		return false
	}
	for _, r := range roots {
		rel, err := filepath.Rel(r, abs)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// GET /api/drop/browse?path=... lists folders and files on the Cluster Master so users
// can select content to share.
func (a *App) hDropBrowse(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	isAdmin := c.U.Master || c.U.can("devices.config", "*")
	if !isAdmin && !c.U.can("files.read", a.node.NodeID) {
		fail(w, 403, "files.read permission required")
		return
	}
	cfg := a.dropConfig()
	p := strings.TrimSpace(r.URL.Query().Get("path"))

	if p == "" {
		var entries []map[string]any
		for _, it := range a.dropPubRoots(c) {
			entries = append(entries, map[string]any{"name": it.Name, "path": it.Path, "isDir": true})
		}
		if isAdmin {
			if cfg.SaveDir != "" {
				if st, err := os.Stat(cfg.SaveDir); err == nil && st.IsDir() {
					entries = append(entries, map[string]any{
						"name":  "Guest Drop Folder (" + filepath.Base(cfg.SaveDir) + ")",
						"path":  cfg.SaveDir,
						"isDir": true,
					})
				}
			}
			if runtime.GOOS == "windows" {
				for d := 'A'; d <= 'Z'; d++ {
					drv := string(d) + `:\`
					if _, err := os.Stat(drv); err == nil {
						entries = append(entries, map[string]any{"name": drv, "path": drv, "isDir": true})
					}
				}
			} else {
				home, _ := os.UserHomeDir()
				for _, x := range []string{"/", "/volume1", "/mnt", "/media", "/srv", home} {
					if x == "" {
						continue
					}
					if st, err := os.Stat(x); err == nil && st.IsDir() {
						entries = append(entries, map[string]any{"name": x, "path": x, "isDir": true})
					}
				}
			}
		} else if cfg.SaveDir != "" {
			entries = append(entries, map[string]any{"name": filepath.Base(cfg.SaveDir), "path": cfg.SaveDir, "isDir": true})
		}
		writeJSON(w, 200, map[string]any{
			"path":    "",
			"parent":  "",
			"roots":   true,
			"sep":     string(filepath.Separator),
			"entries": entries,
		})
		return
	}

	if dropIsPubLoc(p) {
		a.dropBrowsePub(w, c, p)
		return
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		fail(w, 400, "give a full path")
		return
	}
	if !isAdmin && !dropPathWithinRoots(p, a.dropAllowedRootsForUser(c, cfg)) {
		fail(w, 403, "path is outside your allowed folders")
		return
	}
	if a.othersDiskPath(c, p, false) {
		fail(w, 403, errOthersBackup.Error())
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	type item struct {
		Name    string `json:"name"`
		Path    string `json:"path"`
		IsDir   bool   `json:"isDir"`
		Size    int64  `json:"size"`
		ModTime int64  `json:"modTime"`
	}
	var dirs, files []item
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, "$") {
			continue
		}
		full := filepath.Join(p, name)
		if e.IsDir() && a.othersDiskPath(c, full, false) {
			continue
		}
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		it := item{
			Name:    name,
			Path:    full,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Unix(),
		}
		if it.IsDir {
			it.Size = 0
			dirs = append(dirs, it)
		} else {
			files = append(files, it)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	entries := append(dirs, files...)

	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	} else if !isAdmin && !dropPathWithinRoots(parent, a.dropAllowedRootsForUser(c, cfg)) {
		parent = ""
	}
	writeJSON(w, 200, map[string]any{
		"path":    p,
		"parent":  parent,
		"roots":   false,
		"sep":     string(filepath.Separator),
		"entries": entries,
	})
}

// POST /api/drop/share creates a shareable download link for selected Cluster Master files/folders.
func (a *App) hDropShareCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	isAdmin := c.U.Master || c.U.can("devices.config", "*")
	if !isAdmin && !c.U.can("files.read", a.node.NodeID) {
		fail(w, 403, "files.read permission required")
		return
	}
	var in struct {
		Paths          []string `json:"paths"`
		Title          string   `json:"title"`
		Hours          *float64 `json:"hours"`   // nil -> 72h; 0 -> never expires
		MaxUses        int      `json:"maxUses"` // 0 -> unlimited
		UseTunnel      *bool    `json:"useTunnel"`
		TunnelProvider string   `json:"tunnelProvider"`
		KeepTunnel     bool     `json:"keepTunnel"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&in) != nil || len(in.Paths) == 0 {
		fail(w, 400, "select at least one file or folder to share")
		return
	}

	cfg := a.dropConfig()
	allowed := a.dropAllowedRootsForUser(c, cfg)

	var shareFiles []DropShareFile
	var totalBytes int64
	seenRel := map[string]int{}
	addFile := func(rel, abs string, size, mtime int64, node, loc string) {
		if len(shareFiles) >= dropMaxShareFiles {
			return
		}
		rel = filepath.ToSlash(strings.TrimLeft(rel, "/\\"))
		if rel == "" {
			rel = filepath.Base(abs)
			if abs == "" {
				rel = path.Base(loc)
			}
		}
		if cnt := seenRel[rel]; cnt > 0 {
			ext := filepath.Ext(rel)
			base := strings.TrimSuffix(rel, ext)
			rel = fmt.Sprintf("%s_(%d)%s", base, cnt, ext)
		}
		seenRel[rel]++
		shareFiles = append(shareFiles, DropShareFile{
			ID:      strconv.Itoa(len(shareFiles)),
			RelPath: rel,
			AbsPath: abs,
			Node:    node,
			Loc:     loc,
			Size:    size,
			ModTime: mtime,
		})
		totalBytes += size
	}

	for _, raw := range in.Paths {
		p := strings.TrimSpace(raw)
		published := dropIsPubLoc(p)
		if published {
			l, err := dropPubLoc(c, p)
			if err == nil && a.othersLoc(c, l, true) {
				err = errOthersBackup
			}
			if err != nil {
				fail(w, 403, err.Error())
				return
			}
			a.mu.Lock()
			self := a.node.NodeID
			a.mu.Unlock()
			// walked on the device that holds it, so what it doesn't publish stays out
			items, err := a.dropPubItems(l, "walk")
			if err != nil {
				fail(w, 404, "cannot access "+path.Base(l.String())+": "+err.Error())
				return
			}
			var base string
			if l.ID == self {
				if base, _, err = a.dropPubStore(l); err != nil {
					fail(w, 404, err.Error())
					return
				}
			}
			for _, it := range items {
				rel, abs, node, loc := path.Base(l.String()), base, "", ""
				if it.Path != "" { // a folder: it.Path is inside it
					rel = path.Join(rel, it.Path)
					if base != "" {
						abs = filepath.Join(base, filepath.FromSlash(it.Path))
					}
				}
				if l.ID != self {
					node, loc = l.ID, l.String()
					if it.Path != "" {
						loc += "/" + it.Path
					}
				}
				addFile(rel, abs, it.Size, it.ModTime, node, loc)
			}
			continue
		}
		p = filepath.Clean(p)
		if !filepath.IsAbs(p) {
			fail(w, 400, "all selected paths must be absolute")
			return
		}
		if a.othersDiskPath(c, p, true) {
			fail(w, 403, errOthersBackup.Error())
			return
		}
		if !isAdmin && !dropPathWithinRoots(p, allowed) {
			fail(w, 403, "selected path is outside your allowed folders")
			return
		}
		info, err := os.Stat(p)
		if err != nil {
			fail(w, 404, "cannot access "+filepath.Base(p))
			return
		}
		if !info.IsDir() {
			addFile(filepath.Base(p), p, info.Size(), info.ModTime().Unix(), "", "")
			continue
		}
		baseName := filepath.Base(p)
		_ = filepath.WalkDir(p, func(cur string, d fs.DirEntry, err error) error {
			if err != nil || len(shareFiles) >= dropMaxShareFiles {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), "$") {
					return filepath.SkipDir
				}
				return nil
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(p, cur)
			if err != nil {
				return nil
			}
			addFile(filepath.Join(baseName, rel), cur, fi.Size(), fi.ModTime().Unix(), "", "")
			return nil
		})
	}

	if len(shareFiles) == 0 {
		fail(w, 400, "no files found in the selected content")
		return
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		if len(in.Paths) == 1 {
			title = filepath.Base(filepath.Clean(in.Paths[0]))
		} else {
			title = fmt.Sprintf("%d shared items", len(in.Paths))
		}
	}
	if len(title) > 120 {
		title = title[:120]
	}

	hours := 72.0
	if in.Hours != nil {
		hours = *in.Hours
		if hours < 0 {
			hours = 0
		}
		if hours > 24*365 {
			hours = 24 * 365
		}
	}
	now := time.Now()
	var expiresAt int64
	if hours > 0 {
		expiresAt = now.Add(time.Duration(hours * float64(time.Hour))).Unix()
	}
	maxUses := in.MaxUses
	if maxUses < 0 {
		maxUses = 0
	}

	useTunnel := cfg.TunnelByDefault
	if in.UseTunnel != nil {
		useTunnel = *in.UseTunnel
	}
	provider := cfg.DefaultTunnel
	if strings.TrimSpace(in.TunnelProvider) != "" {
		if norm := normalizeDropTunnelProvider(in.TunnelProvider); norm != "" {
			provider = norm
		}
	}
	if !useTunnel {
		provider = dropTunnelNone
	}

	tok := randHex(24)
	e2eKey := dropGenE2EKey()
	sh := DropShare{
		ID:         randHex(6),
		Title:      title,
		CreatedBy:  c.Name,
		TokenHash:  dropHashToken(tok),
		E2EKey:     e2eKey,
		CreatedAt:  now.Unix(),
		UpdatedAt:  now.Unix(),
		ExpiresAt:  expiresAt,
		MaxUses:    maxUses,
		Tunnel:     provider,
		KeepOpen:   in.KeepTunnel,
		TotalBytes: totalBytes,
		Files:      shareFiles,
	}

	dropMu.Lock()
	shares := a.dropSharesLocked()
	err := a.dropSaveSharesLocked(append(shares, sh))
	dropMu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}

	urlStr, directURL, tunnelURL, tunnelErr := a.dropBuildExternalLink(cfg, tok, e2eKey, provider)
	logf("drop: %s created share link %s (%d files, tunnel=%s)", c.Name, sh.ID, len(shareFiles), provider)

	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"shareId":        sh.ID,
		"url":            urlStr,
		"directUrl":      directURL,
		"tunnelUrl":      tunnelURL,
		"tunnelProvider": provider,
		"tunnelErr":      tunnelErr,
		"e2e":            true,
		"token":          tok,
		"expiresAt":      sh.ExpiresAt,
		"maxUses":        sh.MaxUses,
		"keepOpen":       sh.KeepOpen,
		"fileCount":      len(shareFiles),
		"totalBytes":     totalBytes,
		"warn":           dropLinkWarn(urlStr, tunnelErr),
	})
}

func (a *App) hDropShareDelete(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		fail(w, 400, "missing id")
		return
	}
	dropMu.Lock()
	shares := a.dropSharesLocked()
	out := shares[:0]
	found := false
	for _, s := range shares {
		if s.ID == id {
			if s.CreatedBy != c.Name && !c.U.Master && !c.U.can("devices.config", "*") {
				dropMu.Unlock()
				fail(w, 403, "not allowed to delete another user's share")
				return
			}
			found = true
			continue
		}
		out = append(out, s)
	}
	if !found {
		dropMu.Unlock()
		fail(w, 404, "share not found")
		return
	}
	_ = a.dropSaveSharesLocked(out)
	dropMu.Unlock()
	a.reconcileDropTunnels()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// hDropShareVerify handles POST /api/drop/verify when the token belongs to a DropShare.
func (a *App) hDropShareVerify(w http.ResponseWriter, r *http.Request, tok, sessionID string) bool {
	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := a.dropFindShareByTokenLocked(shares, tok)
	if idx < 0 {
		dropMu.Unlock()
		return false
	}
	sh := &shares[idx]
	now := time.Now().Unix()
	if sh.Closed {
		dropMu.Unlock()
		fail(w, 410, "This share link has been completed and closed.")
		return true
	}
	if sh.ExpiresAt > 0 && now > sh.ExpiresAt {
		dropMu.Unlock()
		fail(w, 410, "This share link has expired.")
		return true
	}

	// Session-based use tracking: reconnecting/resuming with the same sessionId does not
	// consume an additional use.
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		if ck, err := r.Cookie("at_drop_sid"); err == nil {
			sid = strings.TrimSpace(ck.Value)
		}
	}
	knownSession := false
	if sid != "" {
		for _, s := range sh.Sessions {
			if s == sid {
				knownSession = true
				break
			}
		}
	}
	if !knownSession {
		if sh.MaxUses > 0 && sh.Uses >= sh.MaxUses {
			dropMu.Unlock()
			fail(w, 410, "This share link has reached its maximum number of uses.")
			return true
		}
		sid = randHex(12)
		sh.Uses++
		sh.Sessions = append(sh.Sessions, sid)
		if len(sh.Sessions) > dropMaxSessionHist {
			sh.Sessions = sh.Sessions[len(sh.Sessions)-dropMaxSessionHist:]
		}
		sh.UpdatedAt = now
		_ = a.dropSaveSharesLocked(shares)
	}

	filesOut := make([]map[string]any, 0, len(sh.Files))
	for _, f := range sh.Files {
		filesOut = append(filesOut, map[string]any{
			"id":      f.ID,
			"name":    f.RelPath,
			"size":    f.Size,
			"modTime": f.ModTime,
		})
	}
	a.dropSendJobOpenLocked(sh, sid, dropGuestIP(r))
	dropLiveTouch("send:"+sh.ID+":"+sid, "send", sh.ID, dropTunOf(sh.Tunnel))
	dropLive.Lock()
	if e := dropLive.m["send:"+sh.ID+":"+sid]; e != nil {
		e.Title, e.Files, e.Total = sh.Title, len(sh.Files), sh.TotalBytes
		for _, f := range sh.Files {
			e.Sizes[f.ID] = f.Size
		}
	}
	dropLive.Unlock()
	title := sh.Title
	shareID := sh.ID
	expiresAt := sh.ExpiresAt
	maxUses := sh.MaxUses
	uses := sh.Uses
	totalBytes := sh.TotalBytes
	hasE2E := sh.E2EKey != ""
	tunnel := sh.Tunnel
	keepOpen := sh.KeepOpen
	streams := a.dropConfigLocked().DlStreams
	dropMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "at_drop_tok",
		Value:    tok,
		Path:     "/api/drop/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "at_drop_sid",
		Value:    sid,
		Path:     "/api/drop/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	encrypted := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	writeJSON(w, 200, map[string]any{
		"ok":              true,
		"mode":            "share",
		"shareId":         shareID,
		"title":           title,
		"encrypted":       encrypted,
		"e2e":             hasE2E,
		"expiresAt":       expiresAt,
		"tunnelProvider":  tunnel,
		"tunnelExpiresAt": dropTunnelExpiresAt(tunnel),
		"maxUses":         maxUses,
		"uses":            uses,
		"sessionId":       sid,
		"totalBytes":      totalBytes,
		"files":           filesOut,
		"keepOpen":        keepOpen,
		"streams":         streams,
	})
	return true
}

// GET /api/drop/file?id=<fileId> serves a shared file with full HTTP Range support
// for resumable transfers.
func (a *App) hDropFileDownload(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts")
		return
	}
	tok := strings.TrimSpace(r.Header.Get("X-Drop-Token"))
	if tok == "" {
		if ck, err := r.Cookie("at_drop_tok"); err == nil {
			tok = strings.TrimSpace(ck.Value)
		}
	}
	fileID := strings.TrimSpace(r.URL.Query().Get("id"))
	if tok == "" || fileID == "" {
		fail(w, 400, "missing token or file id")
		return
	}

	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := a.dropFindShareByTokenLocked(shares, tok)
	if idx < 0 {
		dropMu.Unlock()
		dropRecordFail(ip)
		fail(w, 404, "share link is invalid or expired")
		return
	}
	sh := shares[idx]
	if sh.Closed {
		dropMu.Unlock()
		fail(w, 410, "This share link has been completed and closed.")
		return
	}
	if sh.ExpiresAt > 0 && time.Now().Unix() > sh.ExpiresAt {
		dropMu.Unlock()
		fail(w, 410, "share link has expired")
		return
	}
	sid := ""
	if ck, err := r.Cookie("at_drop_sid"); err == nil {
		sid = strings.TrimSpace(ck.Value)
	}
	liveKey := "send:" + sh.ID + ":" + sid
	maxBusy := a.dropConfigLocked().DlStreams + 2 // a little slack for retries still closing
	dropLiveTouch(liveKey, "send", sh.ID, dropTunOf(sh.Tunnel))
	dropLive.Lock()
	busy := 0
	if e := dropLive.m[liveKey]; e != nil {
		if len(e.Sizes) == 0 {
			e.Title, e.Files, e.Total = sh.Title, len(sh.Files), sh.TotalBytes
			for _, f := range sh.Files {
				e.Sizes[f.ID] = f.Size
			}
		}
		busy = e.Busy
	}
	dropLive.Unlock()
	if busy >= maxBusy {
		// after 0.9.9: one guest may not open more parallel downloads than the master allows
		dropMu.Unlock()
		w.Header().Set("Retry-After", "1")
		fail(w, 503, "too many parallel downloads")
		return
	}
	dropLiveBusy(liveKey, 1)
	// after 1.0.1: the guest's Send job follows the download (runs after Busy drops again)
	reachedEnd := false
	defer func() {
		a.dropSendJobSync(sh.ID, sid, reachedEnd, "")
		a.dropArmSendClose(sh.ID, sid)
	}()
	defer dropLiveBusy(liveKey, -1)
	var target *DropShareFile
	for i := range sh.Files {
		if sh.Files[i].ID == fileID {
			f := sh.Files[i]
			target = &f
			break
		}
	}
	dropMu.Unlock()

	if target == nil {
		fail(w, 404, "file not found in share")
		return
	}
	f, size, modTime, err := a.dropOpenShareFile(target)
	if err != nil {
		if target.Node != "" {
			logf("drop: share %s: %s: %v", sh.ID, target.Loc, err)
		}
		fail(w, 404, "file is no longer available")
		return
	}
	defer f.Close()

	name := filepath.Base(target.RelPath)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if r.Header.Get("X-Drop-E2E") == "1" && sh.E2EKey != "" {
		sz := size
		start := int64(0)
		end := sz - 1
		if rng := strings.TrimSpace(r.Header.Get("Range")); strings.HasPrefix(rng, "bytes=") {
			parts := strings.SplitN(strings.TrimPrefix(rng, "bytes="), "-", 2)
			if len(parts) == 2 {
				if s, err := strconv.ParseInt(parts[0], 10, 64); err == nil && s >= 0 {
					start = s
				}
				if parts[1] != "" {
					if e, err := strconv.ParseInt(parts[1], 10, 64); err == nil && e >= start {
						end = e
					}
				}
			}
		}
		if sz == 0 {
			sealed, err := dropEncryptGCM(sh.E2EKey, []byte{})
			if err != nil {
				fail(w, 500, "encryption failed")
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("X-Drop-E2E", "1")
			w.Header().Set("X-Drop-Plain-Range", "bytes 0-0/0")
			w.Header().Set("Content-Length", strconv.Itoa(len(sealed)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(sealed)
			return
		}
		if start >= sz {
			fail(w, 416, "range not satisfiable")
			return
		}
		if end >= sz {
			end = sz - 1
		}
		if end-start+1 > dropMaxChunkBytes {
			end = start + dropMaxChunkBytes - 1
		}
		plain := make([]byte, end-start+1)
		if _, err := io.ReadFull(io.NewSectionReader(f, start, int64(len(plain))), plain); err != nil {
			fail(w, 500, "read failed")
			return
		}
		sealed, err := dropEncryptGCM(sh.E2EKey, plain)
		if err != nil {
			fail(w, 500, "encryption failed")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Drop-E2E", "1")
		w.Header().Set("X-Drop-Plain-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, sz))
		w.Header().Set("Content-Length", strconv.Itoa(len(sealed)))
		w.WriteHeader(http.StatusPartialContent)
		if _, err := w.Write(sealed); err == nil {
			dropLiveSend(liveKey, target.ID, name, start, end+1)
		}
		reachedEnd = end+1 >= sz
		return
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(name, `"`, "_")))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream") // never sniffed
	cw := &dropCountingWriter{ResponseWriter: w, key: liveKey, fileID: target.ID, name: name}
	http.ServeContent(cw, r, name, modTime, f)
	dropLiveSend(liveKey, target.ID, name, cw.off, cw.off+cw.n)
	reachedEnd = cw.off+cw.n >= size
}

// POST /api/drop/share/status returns live download progress for the caller's share
// session (used so Direct Save can also report progress and completion on the webpage).
// Does not refresh dropLive.Last, so polling never keeps an idle tunnel alive.
func (a *App) hDropShareStatus(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts")
		return
	}
	var in struct {
		Token     string `json:"token"`
		SessionID string `json:"sessionId"`
		// what the page itself holds of each file (not sent for a Direct Save, which it cannot see)
		Have map[string]int64 `json:"have"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in)
	tok := strings.TrimSpace(in.Token)
	if tok == "" {
		tok = strings.TrimSpace(r.Header.Get("X-Drop-Token"))
	}
	if tok == "" {
		if ck, err := r.Cookie("at_drop_tok"); err == nil {
			tok = strings.TrimSpace(ck.Value)
		}
	}
	if tok == "" {
		fail(w, 400, "missing token")
		return
	}
	sid := strings.TrimSpace(in.SessionID)
	if sid == "" {
		if ck, err := r.Cookie("at_drop_sid"); err == nil {
			sid = strings.TrimSpace(ck.Value)
		}
	}

	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := a.dropFindShareByTokenLocked(shares, tok)
	if idx < 0 {
		dropMu.Unlock()
		dropRecordFail(ip)
		fail(w, 404, "share link is invalid or closed")
		return
	}
	sh := shares[idx]
	dropMu.Unlock()

	if len(in.Have) > 0 {
		a.dropSendJobHave(sh.ID, sid, in.Have)
	}
	liveKey := "send:" + sh.ID + ":" + sid
	got, speed, busy, _ := dropLiveSendSnapshot(liveKey)
	filesOut := make([]map[string]any, 0, len(sh.Files))
	for _, f := range sh.Files {
		rec := int64(0)
		if got != nil {
			rec = got[f.ID]
		}
		if rec > f.Size {
			rec = f.Size
		}
		filesOut = append(filesOut, map[string]any{
			"id":        f.ID,
			"received":  rec,
			"size":      f.Size,
			"completed": rec >= f.Size && busy == 0 && (f.Size > 0 || got != nil),
		})
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"shareId": sh.ID,
		"closed":  sh.Closed,
		"rateBps": int64(speed),
		"busy":    busy > 0,
		"files":   filesOut,
	})
}

// hDropShareComplete handles POST /api/drop/complete when the token belongs to a DropShare:
// the guest page reporting that it has every file. proof "saved" means it wrote them to disk
// itself, so the link may close at once. Anything else ("received": the page holds the bytes and
// has handed them to the browser) leaves the link open for dropSendAckWait, so a save that
// fails or is cancelled can be done again.
func (a *App) hDropShareComplete(w http.ResponseWriter, r *http.Request, tok, shareID, sessionID, proof string) bool {
	dropMu.Lock()
	shares := a.dropSharesLocked()
	idx := a.dropFindShareByTokenLocked(shares, tok)
	if idx < 0 {
		dropMu.Unlock()
		return false
	}
	sh := &shares[idx]
	if shareID != "" && sh.ID != shareID {
		dropMu.Unlock()
		fail(w, 404, "invalid share session")
		return true
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		if ck, err := r.Cookie("at_drop_sid"); err == nil {
			sid = strings.TrimSpace(ck.Value)
		}
	}
	if proof != dropProofSaved {
		proof = dropProofReceived
	}
	prov := dropTunOf(sh.Tunnel)
	key := "send:" + sh.ID + ":" + sid
	exhausted := sh.MaxUses > 0 && sh.Uses >= sh.MaxUses
	closedNow := false
	if proof == dropProofSaved {
		dropLiveClose(key)
		if (prov != "" && !sh.KeepOpen) || exhausted {
			dropRetireShare(sh)
			closedNow = true
			_ = a.dropSaveSharesLocked(shares)
		}
	} else {
		// the page has it all, whatever this device still knows it sent: the wait starts now
		dropLiveTouch(key, "send", sh.ID, prov)
		for _, f := range sh.Files {
			dropLiveSend(key, f.ID, f.RelPath, 0, f.Size)
		}
		dropLive.Lock()
		if e := dropLive.m[key]; e != nil {
			for _, f := range sh.Files {
				e.Sizes[f.ID] = f.Size
			}
		}
		dropLive.Unlock()
	}
	maxUses := sh.MaxUses
	uses := sh.Uses
	id := sh.ID
	dropMu.Unlock()
	a.dropSendJobSync(id, sid, true, proof)
	if !closedNow {
		a.dropArmSendClose(id, sid)
	}

	usesRemaining := -1
	if maxUses > 0 {
		usesRemaining = maxUses - uses
		if usesRemaining < 0 || closedNow {
			usesRemaining = 0
		}
	} else if closedNow {
		usesRemaining = 0
	}

	stillNeeded := false
	if prov != "" {
		stillNeeded = a.activeDropTunnelProviders()[prov]
	}
	tunnelClosing := prov != "" && !stillNeeded
	if closedNow {
		logf("drop: share %s saved by the guest and closed (tunnelClosing=%v)", id, tunnelClosing)
	} else {
		logf("drop: share %s: guest has every file (%s, usesRemaining=%d)", id, proof, usesRemaining)
	}
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"mode":          "share",
		"closed":        closedNow,
		"usesRemaining": usesRemaining,
		"tunnelClosing": tunnelClosing,
	})
	if tunnelClosing || closedNow {
		a.reconcileDropTunnelsSoon(dropHandshakeFlushDelay)
	}
	return true
}

// POST /api/drop/mkdir {path, name}: New folder in the Send dialog's browser (0.9.8), inside
// the folders this user may browse there.
func (a *App) hDropMkdir(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	isAdmin := c.U.Master || c.U.can("devices.config", "*")
	if !isAdmin && !c.U.can("files.write", a.node.NodeID) {
		fail(w, 403, "files.write permission required")
		return
	}
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	p := filepath.Clean(strings.TrimSpace(in.Path))
	if strings.TrimSpace(in.Path) == "" || !filepath.IsAbs(p) {
		fail(w, 400, "open a folder first")
		return
	}
	if !isAdmin && !dropPathWithinRoots(p, a.dropAllowedRootsForUser(c, a.dropConfig())) {
		fail(w, 403, "path is outside your allowed folders")
		return
	}
	if a.othersDiskPath(c, p, false) {
		fail(w, 403, errOthersBackup.Error())
		return
	}
	n, err := mkdirName(in.Name)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	full := filepath.Join(p, n)
	if err := os.Mkdir(full, 0o755); err != nil {
		if os.IsExist(err) {
			fail(w, 409, "a folder with that name is already there")
			return
		}
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": full})
}

// dropBrowsePub is hDropBrowse inside a published folder.
func (a *App) dropBrowsePub(w http.ResponseWriter, c *Ctx, p string) {
	l, err := dropPubLoc(c, p)
	if err == nil && a.othersLoc(c, l, false) {
		err = errOthersBackup
	}
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	items, err := a.dropPubItems(l, "list")
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	shown := items[:0:0]
	for _, it := range items {
		if x, err := parseLoc(it.Path); err != nil || !a.othersLoc(c, x, false) {
			shown = append(shown, it)
		}
	}
	items = shown
	a.mu.Lock()
	name := a.node.Name
	if n := decode[NodeRec](a.recGet("node", l.ID)); l.ID != a.node.NodeID && n != nil {
		name = n.Name
	}
	a.mu.Unlock()
	parent := ""
	if l.Path != "" {
		up := l
		up.Path = cleanRel(path.Dir(l.Path))
		parent = up.String()
	}
	if items == nil {
		items = []dropPubItem{}
	}
	writeJSON(w, 200, map[string]any{
		"path":      l.String(),
		"label":     strings.TrimSuffix(name+" / "+l.Folder+" / "+l.Path, " / "),
		"parent":    parent,
		"roots":     false,
		"published": true,
		"sep":       "/",
		"entries":   items,
	})
}

// dropRetireShare closes a Send link. Call with dropMu held, then save the shares.
func dropRetireShare(sh *DropShare) {
	sh.Closed = true
	sh.ClosedAt = time.Now().Unix()
	sh.UpdatedAt = sh.ClosedAt
	sh.TokenHash = "" // retire the token so the closed link cannot be reused
	dropLiveCloseRef("send", sh.ID)
}

// dropSendAckWait: how long after the last byte a finished download is assumed to have arrived
// when nothing can prove it (a Direct Save, a phone browser, a closed tab). The padding covers
// bytes still on their way through a tunnel and a save that has to be done again.
var dropSendAckWait = 15 * time.Minute

var dropSendClosing sync.Map // live key -> the wait is already running

// dropSendAllOut reports whether this guest session has been sent every byte of the share and
// has no download running, and when it last did anything.
func dropSendAllOut(sh *DropShare, key string) (bool, time.Time) {
	dropLive.Lock()
	defer dropLive.Unlock()
	e := dropLive.m[key]
	if e == nil || e.Busy > 0 || len(sh.Files) == 0 {
		return false, time.Time{}
	}
	for _, f := range sh.Files {
		if e.Got[f.ID] < f.Size {
			return false, time.Time{}
		}
	}
	return true, e.Last
}

// dropShareNeedsClose: a link to close once a download is done: a tunnel link that is not
// kept open, or one with no uses left.
func dropShareNeedsClose(sh *DropShare) bool {
	exhausted := sh.MaxUses > 0 && sh.Uses >= sh.MaxUses
	return !sh.Closed && ((!sh.KeepOpen && dropTunOf(sh.Tunnel) != "") || exhausted)
}

// dropArmSendClose starts the padded wait once every byte went out: after it the download is
// taken as arrived, and a link that only waited for that closes.
func (a *App) dropArmSendClose(shareID, sid string) {
	key := "send:" + shareID + ":" + sid
	dropMu.Lock()
	shares := a.dropSharesLocked()
	dropMu.Unlock()
	for i := range shares {
		if shares[i].ID != shareID || shares[i].Closed {
			continue
		}
		if all, _ := dropSendAllOut(&shares[i], key); !all {
			return
		}
		a.dropSendWait(shareID, sid, dropSendAckWait)
		return
	}
}

func (a *App) dropSendWait(shareID, sid string, d time.Duration) {
	key := "send:" + shareID + ":" + sid
	if _, waiting := dropSendClosing.LoadOrStore(key, true); waiting {
		return
	}
	wait := dropSendAckWait
	dropLiveHold(key, time.Now().Add(d+time.Second))
	time.AfterFunc(d, func() {
		dropSendClosing.Delete(key)
		a.dropCloseUnacked(shareID, sid, wait)
	})
}

func (a *App) dropCloseUnacked(shareID, sid string, wait time.Duration) {
	key := "send:" + shareID + ":" + sid
	dropMu.Lock()
	shares := a.dropSharesLocked()
	closed, assumed := false, false
	var again time.Duration
	for i := range shares {
		sh := &shares[i]
		if sh.ID != shareID || sh.Closed {
			continue
		}
		all, last := dropSendAllOut(sh, key)
		if last.IsZero() {
			break // downloading again: the finished request starts the wait over
		}
		if !all {
			break
		}
		if left := wait - time.Since(last); left > 0 {
			again = left
			break
		}
		assumed = true
		if !dropShareNeedsClose(sh) {
			break
		}
		// someone else on the same link is still downloading: look again later
		dropLive.Lock()
		others := false
		for k, e := range dropLive.m {
			if k != key && e.Kind == "send" && e.RefID == shareID && !e.Closed && (e.Busy > 0 || time.Since(e.Last) < wait) {
				others = true
			}
		}
		dropLive.Unlock()
		if others {
			again = wait
			break
		}
		dropRetireShare(sh)
		_ = a.dropSaveSharesLocked(shares)
		closed = true
	}
	dropMu.Unlock()
	if again > 0 {
		a.dropSendWait(shareID, sid, again)
	}
	if assumed {
		a.dropSendJobSync(shareID, sid, true, dropProofAssumed)
	}
	if !closed {
		return
	}
	logf("drop: share %s sent in full, no confirmation from the page: closed", shareID)
	a.reconcileDropTunnels()
}
