package main

// PC backup folders are browsed on Backups › Windows PCs only. The Files tab asks for its
// listings with files=1, which leaves them out for everyone; who may read them is decided
// by userroles.go as before. This file also closes the ways around that check that walk a
// whole tree or go by a path on the disk.

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// pcSourcePrefix names the folders a PC publishes for its backup.
const pcSourcePrefix = "Backup · "

// pcDestsLocked: the folders PC backups are saved in, without the ones inside another of
// them. Caller holds a.mu.
func (a *App) pcDestsLocked() []backupRoot {
	all := []backupRoot{}
	for _, b := range a.backupRootsLocked() {
		if b.dest != "" {
			all = append(all, b)
		}
	}
	// outer folders first, so the ones inside them are dropped
	sort.Slice(all, func(i, j int) bool { return all[i].loc < all[j].loc })
	out := []backupRoot{}
next:
	for _, b := range all {
		for _, o := range out {
			if locUnder(b.loc, o.loc) {
				continue next
			}
		}
		out = append(out, b)
	}
	return out
}

// inPCDest: whether loc (lower case or not) is a PC backup folder or inside one.
func inPCDest(dests []backupRoot, loc string) bool {
	s := strings.ToLower(strings.TrimRight(loc, "/"))
	for _, d := range dests {
		if locUnder(s, d.loc) {
			return true
		}
	}
	return false
}

// fileTreeHidden: which entries a walk under l leaves out: other people's backups, and for
// the Files tab (files=1) every PC backup folder.
func (a *App) fileTreeHidden(c *Ctx, l Loc, files bool) func(rel string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	var roots, dests []backupRoot
	if c.U != nil && !c.U.Master && !c.U.backupAll() {
		roots = a.backupRootsLocked()
	}
	if files {
		dests = a.pcDestsLocked()
	}
	return func(rel string) bool {
		x := l
		x.Path = cleanRel(rel)
		s := x.String()
		return (roots != nil && othersBackup(roots, c.U.Name, s, false)) || inPCDest(dests, s)
	}
}

// filesListing drops PC backup folders from a listing the Files tab asked for.
func (a *App) filesListing(r *http.Request, l Loc, ents []Entry) []Entry {
	if r.URL.Query().Get("files") != "1" {
		return ents
	}
	a.mu.Lock()
	dests := a.pcDestsLocked()
	a.mu.Unlock()
	out := ents[:0:0]
	for _, e := range ents {
		// only the folders themselves: a pane already inside one still shows its content
		s, hide := strings.ToLower(l.Join(e.Name).String()), false
		for _, d := range dests {
			hide = hide || (e.Dir && s == d.loc)
		}
		if !hide {
			out = append(out, e)
		}
	}
	return out
}

// visibleUsage leaves other people's backup folders out of a disk usage answer. The
// answer may be cached, so it is copied.
func (a *App) visibleUsage(c *Ctx, l Loc, res usageResult) usageResult {
	hidden := a.fileTreeHidden(c, l, false)
	items := []usageItem{}
	for _, it := range res.Items {
		if it.Other || !it.Dir || !hidden(l.Path+"/"+it.Name) {
			items = append(items, it)
		}
	}
	res.Items = items
	return res
}

// othersDiskPath: a path on this device's disk that is (with covers, or holds) another
// account's backup, seen through any published folder it lies in.
func (a *App) othersDiskPath(c *Ctx, p string, covers bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c.U == nil || c.U.Master || c.U.backupAll() {
		return false
	}
	abs := strings.ToLower(filepath.Clean(p))
	for _, f := range a.node.Folders {
		rel, err := filepath.Rel(strings.ToLower(filepath.Clean(f.Path)), abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}
		if rel == "." {
			rel = ""
		}
		l := Loc{Kind: "n", ID: a.node.NodeID, Folder: f.Name, Path: cleanRel(filepath.ToSlash(rel))}
		if a.othersBackupLocked(c.U, l, covers) {
			return true
		}
	}
	return false
}

func (a *App) othersLoc(c *Ctx, l Loc, covers bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return c.U != nil && a.othersBackupLocked(c.U, l, covers)
}

// hPCBackupFolders lists the PC backup folders this account may look into.
func (a *App) hPCBackupFolders(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, d := range a.pcDestsLocked() {
		l, err := parseLoc(d.dest)
		if err != nil || a.fsAuthL(c, l, false) != nil {
			continue
		}
		owner := d.owner
		if u := a.userRec(d.owner); u != nil {
			owner = u.Name
		}
		out = append(out, map[string]any{"name": strings.TrimPrefix(l.Base(), pcSourcePrefix), "loc": d.dest,
			"owner": owner, "mine": strings.EqualFold(d.owner, c.Name)})
	}
	writeJSON(w, 200, map[string]any{"folders": out})
}
