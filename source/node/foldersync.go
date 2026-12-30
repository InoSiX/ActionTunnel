package main

// Folder sync (0.7.5): two or more folders on different devices (or storages) kept the same,
// both ways. The newest change wins ("last modified is the master"):
//
//   - a file changed in one place is copied to the others;
//   - changed in several places since the last round: the one modified last wins, and the
//     versions it replaces are kept in that folder's .at-sync-trash/<date>/ (nothing is lost);
//   - deleted in one place and unchanged elsewhere: moved to .at-sync-trash in the others too
//     (when "mirror deletions" is on), so a deletion can still be undone by hand;
//   - new in several places at once: the newest wins, the others go to the trash folder.
//
// Each sync remembers, per file and folder, the size and time it last saw, so it can tell a
// change from a copy it made itself (copies get the time of writing, not the original's). The
// memory is kept on the device that runs the syncs, the "storage" role holder (normally the
// Cluster Master). A new holder starts without it: its first round only copies (newest wins)
// and deletes nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type FolderSyncRec struct {
	Name    string   `json:"name"`
	Locs    []string `json:"locs"`
	Every   int      `json:"every"`   // minutes between rounds
	Deletes bool     `json:"deletes"` // mirror deletions
	Paused  bool     `json:"paused,omitempty"`
	// 0.7.8: only the files directly in the folders, not their subfolders (off: subfolders too)
	Flat  bool   `json:"flat,omitempty"`
	Owner string `json:"owner"`
	Grant string `json:"grant"`
}

type fsyncSeen struct {
	S int64 `json:"s"`
	M int64 `json:"m"`
}

type fsyncStatus struct {
	Running  bool     `json:"running"`
	Current  string   `json:"current,omitempty"`
	Last     int64    `json:"last"`
	Took     float64  `json:"took"`
	Copied   int      `json:"copied"`
	Bytes    int64    `json:"bytes"`
	Deleted  int      `json:"deleted"`
	Conflict int      `json:"conflicts"`
	Errors   int      `json:"errors,omitempty"`
	Files    int      `json:"files"`
	Error    string   `json:"error,omitempty"`
	Log      []string `json:"log,omitempty"`
	Runner   string   `json:"runner,omitempty"`
}

const fsyncTrash = ".at-sync-trash"

var fsync = struct {
	sync.Mutex
	st   map[string]*fsyncStatus
	kick chan string
}{st: map[string]*fsyncStatus{}, kick: make(chan string, 8)}

var folderSyncIDRe = regexp.MustCompile(`^fs-[0-9a-f]{12}$`)

func (a *App) validFolderSyncIDLocked(id string) bool {
	if folderSyncIDRe.MatchString(id) {
		return true
	}
	return validSafeID(id) && a.recGet("foldersync", id) != nil
}

func (a *App) fsyncStateFile(id string) string {
	if !validSafeID(id) {
		return ""
	}
	return filepath.Join(a.dir, "foldersync", id+".json")
}

// ---------- API ----------

func (a *App) hFolderSyncs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	out := []map[string]any{}
	for _, rr := range a.recList("foldersync") {
		s := decode[FolderSyncRec](rr)
		if s == nil {
			continue
		}
		ok := c.U.Master || s.Owner == c.Name
		for _, x := range s.Locs {
			if l, err := parseLoc(x); err != nil || a.fsAuthLocked(c, l) != nil {
				ok = ok && c.U.Master
			}
		}
		if !ok {
			continue
		}
		out = append(out, map[string]any{"id": rr.ID, "name": s.Name, "locs": s.Locs, "every": s.Every, "deletes": s.Deletes, "paused": s.Paused, "subfolders": !s.Flat, "owner": s.Owner})
	}
	runner := a.roleHolder("storage")
	a.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	fsync.Lock()
	for _, x := range out {
		if st := fsync.st[x["id"].(string)]; st != nil {
			cp := *st
			x["status"] = cp
		}
	}
	fsync.Unlock()
	writeJSON(w, 200, map[string]any{"syncs": out, "runner": runner})
}

func (a *App) hFolderSyncSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		FolderSyncRec
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	locs := []string{}
	seen := map[string]bool{}
	for _, x := range in.Locs {
		x = strings.Trim(strings.TrimSpace(x), "/")
		if x == "" || seen[x] {
			continue
		}
		l, err := parseLoc(x)
		if err != nil || (l.Kind == "n" && l.Folder == "") {
			fail(w, 400, "choose a folder for every place: "+x)
			return
		}
		if err := a.fsAuth(c, l, true); err != nil {
			fail(w, 403, err.Error())
			return
		}
		seen[x] = true
		locs = append(locs, x)
	}
	if len(locs) < 2 {
		fail(w, 400, "choose at least two folders to keep the same")
		return
	}
	for i := range locs {
		for j := range locs {
			if i != j && strings.HasPrefix(locs[i]+"/", locs[j]+"/") {
				fail(w, 400, "one folder is inside another: "+a.locName(locs[i]))
				return
			}
		}
	}
	if in.Name == "" {
		in.Name = path.Base(locs[0])
	}
	if in.Every < 1 {
		in.Every = 15
	}
	if in.Every > 7*24*60 {
		in.Every = 7 * 24 * 60
	}
	if in.ID == "" {
		in.ID = "fs-" + randHex(6)
	} else {
		a.mu.Lock()
		ok := a.validFolderSyncIDLocked(in.ID)
		a.mu.Unlock()
		if !ok {
			fail(w, 400, "invalid folder sync id")
			return
		}
	}
	spec := JobSpec{Src: locs, Dst: locs[0]}
	grant, err := a.makeGrant(c, spec, 365, "foldersync:"+in.ID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	rec := FolderSyncRec{Name: in.Name, Locs: locs, Every: in.Every, Deletes: in.Deletes, Flat: in.Flat, Owner: c.Name, Grant: grant}
	a.mu.Lock()
	old := decode[FolderSyncRec](a.recGet("foldersync", in.ID))
	if old != nil && old.Owner != c.Name && !c.U.Master {
		a.mu.Unlock()
		fail(w, 403, "only "+old.Owner+" or the master may change this sync")
		return
	}
	// 0.7.8: pausing has its own button (POST /api/foldersync/pause); editing keeps it
	if old != nil {
		rec.Paused = old.Paused
	}
	err = a.sput(c, "foldersync", in.ID, rec, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.auditLog(c, "folder sync", in.Name+": "+strings.Join(locs, " ⇄ "), true)
	select {
	case fsync.kick <- in.ID:
	default:
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hFolderSyncDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	if !validSafeID(id) {
		fail(w, 400, "invalid folder sync id")
		return
	}
	a.mu.Lock()
	s := decode[FolderSyncRec](a.recGet("foldersync", id))
	if s == nil || (s.Owner != c.Name && !c.U.Master) {
		a.mu.Unlock()
		fail(w, 403, "only its owner or the master may remove this sync")
		return
	}
	err := a.sput(c, "foldersync", id, struct{}{}, true)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if sf := a.fsyncStateFile(id); sf != "" {
		os.Remove(sf)
	}
	a.auditLog(c, "folder sync removed", s.Name, true)
	okJSON(w)
}

// POST /api/foldersync/pause?id=&on=1|0 (0.7.8): pause or resume a sync from its row.
func (a *App) hFolderSyncPause(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id, on := r.URL.Query().Get("id"), r.URL.Query().Get("on") == "1"
	a.mu.Lock()
	s := decode[FolderSyncRec](a.recGet("foldersync", id))
	if s == nil || (s.Owner != c.Name && !c.U.Master) {
		a.mu.Unlock()
		fail(w, 403, "only its owner or the master may pause this sync")
		return
	}
	s.Paused = on
	err := a.sput(c, "foldersync", id, *s, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	act := "folder sync resumed"
	if on {
		act = "folder sync paused"
	}
	a.auditLog(c, act, s.Name, true)
	okJSON(w)
}

// POST /api/foldersync/run?id= : a round now, on the device that runs the syncs.
func (a *App) hFolderSyncRun(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id := r.URL.Query().Get("id")
	a.mu.Lock()
	s := decode[FolderSyncRec](a.recGet("foldersync", id))
	a.mu.Unlock()
	if s == nil {
		fail(w, 404, "sync not found")
		return
	}
	select {
	case fsync.kick <- id:
	default:
		fail(w, 429, "sync queue is busy; try again in a moment")
		return
	}
	okJSON(w)
}

// ---------- the loop ----------

func (a *App) folderSyncLoop() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		now := ""
		select {
		case <-tick.C:
		case now = <-fsync.kick:
		}
		a.mu.Lock()
		if a.roleHolder("storage") != a.node.NodeID {
			a.mu.Unlock()
			continue
		}
		type item struct {
			id string
			s  FolderSyncRec
		}
		due := []item{}
		for _, rr := range a.recList("foldersync") {
			s := decode[FolderSyncRec](rr)
			if s == nil || (s.Paused && rr.ID != now) {
				continue
			}
			fsync.Lock()
			st := fsync.st[rr.ID]
			busy := st != nil && st.Running
			last := int64(0)
			if st != nil {
				last = st.Last
			}
			if !busy && (rr.ID == now || time.Since(time.Unix(last, 0)) >= time.Duration(s.Every)*time.Minute) {
				if st == nil {
					st = &fsyncStatus{}
					fsync.st[rr.ID] = st
				}
				st.Running = true
				due = append(due, item{rr.ID, *s})
			}
			fsync.Unlock()
		}
		a.mu.Unlock()
		for _, x := range due {
			go a.folderSyncRound(x.id, x.s)
		}
	}
}

func (a *App) fsyncSet(id string, f func(st *fsyncStatus)) {
	fsync.Lock()
	defer fsync.Unlock()
	st := fsync.st[id]
	if st == nil {
		st = &fsyncStatus{}
		fsync.st[id] = st
	}
	f(st)
}

type fsyncPlace struct {
	loc   string
	st    Store
	files map[string]Entry
	name  string
}

// folderSyncRound: one pass over every place of a sync.
func (a *App) folderSyncRound(id string, s FolderSyncRec) {
	t0 := time.Now()
	logs := []string{}
	logf := func(f string, v ...any) {
		m := fmt.Sprintf(f, v...)
		if len(logs) < 200 {
			logs = append(logs, time.Now().Format("15:04:05")+" "+m)
		}
		log.Printf("folder sync %s: %s", s.Name, m)
	}
	a.fsyncSet(id, func(st *fsyncStatus) { st.Running, st.Current, st.Error = true, "Listing the folders", "" })
	res := fsyncStatus{}
	var err error
	defer func() {
		a.fsyncSet(id, func(st *fsyncStatus) {
			*st = res
			st.Running, st.Current, st.Last, st.Took, st.Log, st.Runner = false, "", time.Now().Unix(), time.Since(t0).Seconds(), logs, a.node.NodeID
			if err != nil {
				st.Error = err.Error()
			}
		})
	}()
	auth := func(target, method, p string) string { return s.Grant }
	a.mu.Lock()
	_, _, verr := a.verifyAssertion(s.Grant, "*", "*")
	a.mu.Unlock()
	if verr != nil {
		err = errors.New("the permission saved with this sync is no longer valid: open it and save it again")
		return
	}
	places := []*fsyncPlace{}
	defer func() {
		for _, p := range places {
			p.st.Close()
		}
	}()
	for _, x := range s.Locs {
		l, e := parseLoc(x)
		if e != nil {
			err = e
			return
		}
		if l.Kind == "n" && l.ID != a.node.NodeID {
			a.mu.Lock()
			on := a.isOnline(l.ID)
			a.mu.Unlock()
			nm := a.nodeNameOf(l.ID)
			if !on {
				err = fmt.Errorf("%s is asleep or offline: waiting for it (nothing changes until every place can be reached)", nm)
				return
			}
		}
		st, e := a.openStore(l, auth)
		if e != nil {
			err = fmt.Errorf("%s: %v", a.locName(x), e)
			return
		}
		places = append(places, &fsyncPlace{loc: x, st: st, files: map[string]Entry{}, name: a.locName(x)})
	}
	depth := 0
	if s.Flat {
		depth = fsyncFlat
	}
	var walkWg sync.WaitGroup
	var walkErrMu sync.Mutex
	var walkErr error
	for _, p := range places {
		p := p
		walkWg.Add(1)
		go func() {
			defer walkWg.Done()
			l, _ := parseLoc(p.loc)
			if e := fsyncWalk(p.st, l.Path, "", p.files, depth); e != nil {
				walkErrMu.Lock()
				if walkErr == nil {
					walkErr = fmt.Errorf("%s: %v", p.name, e)
				}
				walkErrMu.Unlock()
			}
		}()
	}
	walkWg.Wait()
	if walkErr != nil {
		err = walkErr
		return
	}
	// what was seen last time, per file and place
	prev := map[string]map[string]fsyncSeen{}
	sf := a.fsyncStateFile(id)
	if sf != "" {
		if b, e := os.ReadFile(sf); e == nil {
			json.Unmarshal(b, &prev)
		}
	}
	if s.Flat {
		// files in subfolders are not looked at, so they must not count as deleted either
		for k := range prev {
			if strings.Contains(k, "/") {
				delete(prev, k)
			}
		}
	}
	next, r2 := fsyncReconcile(places, prev, s.Deletes, func(m string) { a.fsyncSet(id, func(st *fsyncStatus) { st.Current = m }) }, logf)
	res = r2
	res.Files = len(next)
	if sf != "" {
		os.MkdirAll(filepath.Dir(sf), 0o700)
		if b, e := json.Marshal(next); e == nil {
			tmp := sf + ".tmp"
			if os.WriteFile(tmp, b, 0o600) == nil {
				os.Rename(tmp, sf)
			}
		}
	}
	if res.Copied+res.Deleted > 0 {
		logf("round done: %d copied (%s), %d removed, %d conflicts", res.Copied, humanBytes(res.Bytes), res.Deleted, res.Conflict)
	}
}

// fsyncReconcile compares every place with what was seen last round and makes them the same.
// It returns what is seen now, for the next round.
func fsyncReconcile(places []*fsyncPlace, prev map[string]map[string]fsyncSeen, deletes bool, progress func(string), logf func(string, ...any)) (map[string]map[string]fsyncSeen, fsyncStatus) {
	res := fsyncStatus{}
	rels := map[string]bool{}
	for _, p := range places {
		for k := range p.files {
			rels[k] = true
		}
	}
	for k := range prev {
		rels[k] = true
	}
	keys := make([]string, 0, len(rels))
	for k := range rels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	next := map[string]map[string]fsyncSeen{}
	day := time.Now().Format("2006-01-02")
	for i, rel := range keys {
		if i%50 == 0 {
			progress(fmt.Sprintf("Comparing %d of %d", i+1, len(keys)))
		}
		was := prev[rel]
		changed := []*fsyncPlace{}
		var deleted, present []*fsyncPlace
		for _, p := range places {
			e, ok := p.files[rel]
			w, had := was[p.loc]
			switch {
			case ok && (!had || w.S != e.Size || w.M != e.Mod):
				changed = append(changed, p)
				present = append(present, p)
			case ok:
				present = append(present, p)
			case had:
				deleted = append(deleted, p)
			}
		}
		seen := map[string]fsyncSeen{}
		switch {
		case len(changed) > 0:
			// the newest change wins
			win := changed[0]
			for _, p := range changed[1:] {
				if p.files[rel].Mod > win.files[rel].Mod {
					win = p
				}
			}
			we := win.files[rel]
			differ := false
			for _, p := range changed {
				if e := p.files[rel]; e.Size != we.Size || e.Mod-we.Mod > 2 || we.Mod-e.Mod > 2 {
					differ = true
				}
			}
			if differ {
				res.Conflict++
				logf("%s changed in %d places: keeping the newest, from %s", rel, len(changed), win.name)
			}
			seen[win.loc] = fsyncSeen{we.Size, we.Mod}
			for _, p := range places {
				if p == win {
					continue
				}
				// the same file already (same size, time within 2 s: a copy that kept its time)
				if e, ok := p.files[rel]; ok && e.Size == we.Size && e.Mod-we.Mod <= 2 && we.Mod-e.Mod <= 2 {
					seen[p.loc] = fsyncSeen{e.Size, e.Mod}
					continue
				}
				progress("Copying " + rel + " to " + p.name)
				if _, ok := p.files[rel]; ok && differ {
					if e2 := fsyncTrashMove(p, rel, day); e2 != nil { // the version that lost: kept
						res.Errors++
						logf("could not keep the older %s on %s: %v", rel, p.name, e2)
						continue
					}
				}
				n, e2 := fsyncCopy(win, p, rel)
				if e2 != nil {
					res.Errors++
					logf("could not copy %s to %s: %v", rel, p.name, e2)
					if w, had := was[p.loc]; had {
						seen[p.loc] = w
					}
					continue
				}
				res.Copied++
				res.Bytes += n
				if ne, e3 := p.st.Stat(fsyncFull(p, rel)); e3 == nil {
					seen[p.loc] = fsyncSeen{ne.Size, ne.Mod}
				}
			}
		case len(deleted) > 0 && len(present) > 0:
			if !deletes {
				// deletions are not mirrored: the file comes back where it was removed
				src := present[0]
				for _, p := range deleted {
					if n, e2 := fsyncCopy(src, p, rel); e2 == nil {
						res.Copied++
						res.Bytes += n
						if ne, e3 := p.st.Stat(fsyncFull(p, rel)); e3 == nil {
							seen[p.loc] = fsyncSeen{ne.Size, ne.Mod}
						}
					}
				}
				for _, p := range present {
					e := p.files[rel]
					seen[p.loc] = fsyncSeen{e.Size, e.Mod}
				}
				break
			}
			for _, p := range present {
				progress("Removing " + rel + " from " + p.name)
				if e2 := fsyncTrashMove(p, rel, day); e2 != nil {
					res.Errors++
					logf("could not remove %s from %s: %v", rel, p.name, e2)
					e := p.files[rel]
					seen[p.loc] = fsyncSeen{e.Size, e.Mod}
					continue
				}
				res.Deleted++
			}
			logf("%s was deleted on %s: removed from the others (kept in %s)", rel, deleted[0].name, fsyncTrash)
		default:
			for _, p := range present {
				e := p.files[rel]
				seen[p.loc] = fsyncSeen{e.Size, e.Mod}
			}
		}
		if len(seen) > 0 {
			next[rel] = seen
		}
	}
	return next, res
}

func fsyncFull(p *fsyncPlace, rel string) string {
	l, _ := parseLoc(p.loc)
	return strings.TrimPrefix(path.Join(l.Path, rel), "/")
}

// fsyncWalk lists every file below dir (paths relative to the sync's folder).
// fsyncFlat as the starting depth: the walk reads the folder itself and none below it
const fsyncFlat = 1000

func fsyncWalk(st Store, base, rel string, out map[string]Entry, depth int) error {
	if depth > fsyncFlat {
		return nil
	}
	if depth > 64 && depth < fsyncFlat {
		return nil
	}
	l, err := st.List(strings.TrimPrefix(path.Join(base, rel), "/"))
	if err != nil {
		// a folder that cannot be read must not look empty: its files would count as deleted
		return err
	}
	for _, e := range l {
		if e.Name == fsyncTrash || strings.HasSuffix(e.Name, ".at-sync.part") || strings.HasSuffix(e.Name, ".at-sync.old") || isThumbFile(e.Name) || isMarksFile(e.Name) || e.Name == "desktop.ini" || e.Name == ".DS_Store" || e.Name == "Thumbs.db" {
			continue
		}
		r := strings.TrimPrefix(path.Join(rel, e.Name), "/")
		if e.Dir {
			if err := fsyncWalk(st, base, r, out, depth+1); err != nil {
				return err
			}
			continue
		}
		out[r] = e
	}
	return nil
}

// fsyncCopy writes rel from src to dst through a partial file, then puts it in place.
func fsyncCopy(src, dst *fsyncPlace, rel string) (int64, error) {
	from, to := fsyncFull(src, rel), fsyncFull(dst, rel)
	if d := path.Dir(to); d != "." && d != "/" {
		fsyncMkdirs(dst.st, d)
	}
	rd, err := src.st.Open(from, 0)
	if err != nil {
		return 0, err
	}
	defer rd.Close()
	part := to + ".at-sync.part"
	wr, err := dst.st.Create(part, 0)
	if err != nil {
		return 0, err
	}
	n, err := io.CopyBuffer(wr, rd, make([]byte, 1<<20))
	if e := wr.Close(); err == nil {
		err = e
	}
	if err != nil {
		dst.st.Remove(part)
		return n, err
	}
	if want := src.files[rel].Size; n != want {
		dst.st.Remove(part)
		return n, fmt.Errorf("copied %d of %d bytes (the file changed while it was copied)", n, want)
	}
	if _, e := dst.st.Stat(to); e == nil {
		// Move the existing file aside so a failed rename cannot lose it.
		bak := to + ".at-sync.old"
		dst.st.Remove(bak)
		if e := dst.st.Rename(to, bak); e != nil {
			dst.st.Remove(part)
			return n, e
		}
		if err := dst.st.Rename(part, to); err != nil {
			dst.st.Rename(bak, to)
			dst.st.Remove(part)
			return n, err
		}
		dst.st.Remove(bak)
		return n, nil
	}
	if err := dst.st.Rename(part, to); err != nil {
		dst.st.Remove(part)
		return n, err
	}
	return n, nil
}

func fsyncMkdirs(st Store, d string) {
	parts := strings.Split(strings.Trim(d, "/"), "/")
	for i := range parts {
		st.Mkdir(strings.Join(parts[:i+1], "/"))
	}
}

// fsyncTrashMove puts rel into the place's .at-sync-trash/<day>/ folder (deleted or replaced versions).
func fsyncTrashMove(p *fsyncPlace, rel, day string) error {
	l, _ := parseLoc(p.loc)
	to := strings.TrimPrefix(path.Join(l.Path, fsyncTrash, day, rel), "/")
	fsyncMkdirs(p.st, path.Dir(to))
	if _, e := p.st.Stat(to); e == nil {
		to += "." + time.Now().Format("150405")
	}
	return p.st.Rename(fsyncFull(p, rel), to)
}

// locName: "Device › Folder › sub" for messages. Takes a.mu.
func (a *App) locName(loc string) string {
	l, err := parseLoc(loc)
	if err != nil {
		return loc
	}
	name := l.ID
	if l.Kind == "n" {
		name = a.nodeNameOf(l.ID)
	} else {
		a.mu.Lock()
		if s := decode[StorageRec](a.recGet("storage", l.ID)); s != nil && s.Name != "" {
			name = s.Name
		}
		a.mu.Unlock()
	}
	parts := []string{name}
	if l.Folder != "" {
		parts = append(parts, l.Folder)
	}
	if l.Path != "" {
		parts = append(parts, strings.Split(l.Path, "/")...)
	}
	return strings.Join(parts, " › ")
}
