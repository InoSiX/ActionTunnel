package main

import (
	"errors"
	"net/http"
	"path"
	"strings"
	"sync"
)

// ---------- user roles ----------
//
// A role (Viewer, Member, Power User, Admin) is the baseline an account is given when it is
// made; single permissions are added on top. The full set is stored in UserRec.Perms, so
// devices on an older version keep reading it.
//
// Accounts made before roles carry no roleMark in Perms. Everything that used to be open to
// every account (chat, voice, ...) stays open to them until they are saved with the role
// editor, so an update takes nothing away. The mark lives inside Perms because an older
// device that re-signs the record (a password change) keeps the map, but drops new fields.

const (
	roleMark = "role.v2"
	roPerm   = "folders.ro" // Perms entry: folders the account may look in but not change
)

// openBefore: what every account could do before roles.
var openBefore = map[string]bool{"chat.use": true, "voice.use": true, "watch.use": true,
	"clip.use": true, "guests.invite": true, "backups.own": true}

var roleBase = func() map[string][]string {
	viewer := []string{"files.read", "metrics.view", "metrics.history", "procs.view", "sched.view", "connectors.view"}
	social := []string{"chat.use", "voice.use", "watch.use", "clip.use", "guests.invite", "backups.own"}
	member := append([]string{"files.read", "files.write", "files.transfer", "files.download", "power.wake"}, social...)
	power := append(append([]string{}, viewer...), social...)
	power = append(power, "files.write", "files.transfer", "files.download", "nas.use", "procs.control",
		"services.view", "services.control", "power.wake", "power.sleep", "power.restart", "power.lock",
		"remote.desktop", "net.diag", "scripts.run", "logs.event", "connectors.control")
	return map[string][]string{"viewer": viewer, "member": member, "power": power}
}()

func (u *UserRec) legacyRole() bool { return len(u.Perms[roleMark]) == 0 }

// backupAll: may see everyone's backups.
func (u *UserRec) backupAll() bool { return u.can("backups.all", "*") }

// grantsAdmin: permissions only the master may newly hand out.
func grantsAdmin(k string) bool {
	return strings.HasPrefix(k, "users.") || strings.HasPrefix(k, "devices.") || k == "backups.all"
}

// cleanPerms keeps the known permissions of a role editor's request, adds the role's
// baseline, and marks the record. old is what the account had: someone who is not the
// master may keep an account's management permissions but not add any.
func cleanPerms(in map[string][]string, role string, roles2, master bool, old map[string][]string) (map[string][]string, error) {
	valid := map[string]bool{roPerm: true}
	for _, p := range permDefs {
		valid[p.Key] = true
	}
	out := map[string][]string{}
	for k, v := range in {
		if valid[k] && len(v) > 0 {
			out[k] = v
		}
	}
	if roles2 {
		for _, p := range defaultRoles()[role] {
			out[p] = []string{"*"}
		}
		out[roleMark] = []string{"*"}
	}
	if !master {
		for k := range out {
			if grantsAdmin(k) && len(old[k]) == 0 {
				return nil, errors.New("only the master can grant user or device management")
			}
		}
	}
	return out, nil
}

// shownPerms: the permissions as the editor and the apps see them.
func (u *UserRec) shownPerms() map[string][]string {
	out := map[string][]string{}
	for _, p := range permDefs {
		if u.Master {
			out[p.Key] = []string{"*"}
		} else if v := u.Perms[p.Key]; len(v) > 0 {
			out[p.Key] = v
		} else if u.Status != "pending" && u.legacyRole() && (openBefore[p.Key] || (p.Key == "backups.all" && (u.Role == "admin" || len(u.Perms["users.manage"]) > 0))) {
			out[p.Key] = []string{"*"}
		}
	}
	if v := u.Perms[roPerm]; len(v) > 0 {
		out[roPerm] = v
	}
	return out
}

// featureGate: the permission a request needs for the features that are not tied to a device.
func featureGate(c *Ctx, r *http.Request) error {
	p, need := r.URL.Path, ""
	has := func(prefix string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }
	switch {
	case has("/api/chat"):
		need = "chat.use"
	case has("/api/mumble"), has("/api/voice"):
		need = "voice.use"
	case has("/api/watch"):
		need = "watch.use"
	case has("/api/clip"):
		need = "clip.use"
	case has("/api/phonebackup") && p != "/api/phonebackup/report", p == "/api/phonebackups":
		if !c.U.can("backups.own", "*") && !c.U.backupAll() {
			return errors.New("your account may not look at backups")
		}
	}
	if need != "" && !c.U.can(need, "*") {
		return errors.New("your account may not use this (" + need + ")")
	}
	if strings.HasSuffix(p, "/guests") && r.Method == http.MethodPost && need != "" && !c.U.can("guests.invite", "*") {
		return errors.New("your account may not invite guests")
	}
	return nil
}

// readOnlyFolder: the account may only look in this published folder.
func (u *UserRec) readOnlyFolder(node, folder string) bool {
	if u.Master {
		return false
	}
	for _, f := range u.Perms[roPerm] {
		if f == node+":"+folder || f == "*:"+folder || f == node+":*" || f == "*" {
			return true
		}
	}
	return false
}

// ---------- whose backup is where ----------

type backupRoot struct{ owner, loc string }

// backupRootsLocked: the folders that hold somebody's phone or PC backup. Caller holds a.mu.
// Every file request of a limited account asks, so each record is decoded once (a record is
// never changed in place; a new version is a new pointer).
func (a *App) backupRootsLocked() []backupRoot {
	out := []backupRoot{}
	for _, kind := range []string{"user", "savedjob"} {
		for _, rr := range a.recList(kind) {
			if v, ok := rootsCache.Load(kind + "/" + rr.ID); ok && v.(cachedRoots).rec == rr {
				out = append(out, v.(cachedRoots).roots...)
				continue
			}
			roots := recBackupRoots(rr)
			rootsCache.Store(kind+"/"+rr.ID, cachedRoots{rr, roots})
			out = append(out, roots...)
		}
	}
	return out
}

type cachedRoots struct {
	rec   *Record
	roots []backupRoot
}

var rootsCache sync.Map

func recBackupRoots(rr *Record) []backupRoot {
	out := []backupRoot{}
	add := func(owner, loc string) {
		if l, err := parseLoc(strings.TrimRight(loc, "/")); err == nil {
			out = append(out, backupRoot{strings.ToLower(owner), strings.ToLower(l.String())})
		}
	}
	switch rr.Kind {
	case "user":
		if u := decode[UserRec](rr); u != nil {
			for _, b := range u.PhoneBackups {
				add(rr.ID, b.Dst)
			}
		}
	case "savedjob":
		if j := decode[SavedJobRec](rr); j != nil && strings.HasPrefix(j.Name, "Backup: ") {
			for _, s := range j.Src {
				add(j.Owner, s)
				if l, err := parseLoc(s); err == nil {
					add(j.Owner, path.Join(j.Dst, l.Base()))
				}
			}
		}
	}
	return out
}

// hiddenRootsLocked: the backup folders whose files a listing across devices leaves out.
func (a *App) hiddenRootsLocked(u *UserRec) []string {
	if u.Master || u.backupAll() {
		return nil
	}
	me, mine, out := strings.ToLower(u.Name), map[string]bool{}, []string{}
	roots := a.backupRootsLocked()
	for _, b := range roots {
		if b.owner == me {
			mine[b.loc] = true
		}
	}
	for _, b := range roots {
		if b.owner != me && !mine[b.loc] {
			out = append(out, b.loc)
		}
	}
	return out
}

// underAny: whether the indexed entry p (folder/path) of a device is inside one of roots.
func underAny(roots []string, node, p string) bool {
	if len(roots) == 0 {
		return false
	}
	s := strings.ToLower("n/" + node + "/" + p)
	for _, r := range roots {
		if locUnder(s, r) {
			return true
		}
	}
	return false
}

// ownCopyLocked: a saved website copy follows its website's owner. Caller holds a.mu.
func (a *App) ownCopyLocked(c *Ctx, x *WebCopy) bool {
	if w := decode[WebsiteRec](a.recGet("website", x.Website)); w != nil {
		return ownWebsite(c, w)
	}
	return c.U.Master || c.U.backupAll() || c.U.legacyRole()
}

func locUnder(loc, root string) bool { return loc == root || strings.HasPrefix(loc, root+"/") }

// othersBackupLocked: l is inside another account's backup. With covers, also when l is
// a folder that holds one (copying, zipping, moving or deleting it takes the backup along).
// Caller holds a.mu.
func (a *App) othersBackupLocked(u *UserRec, l Loc, covers bool) bool {
	if u.Master || u.backupAll() {
		return false
	}
	me, s, hit := strings.ToLower(u.Name), strings.ToLower(strings.TrimRight(l.String(), "/")), false
	for _, b := range a.backupRootsLocked() {
		in := locUnder(s, b.loc)
		if in && b.owner == me {
			return false
		}
		if b.owner != me && (in || (covers && locUnder(b.loc, s))) {
			hit = true
		}
	}
	return hit
}

var errOthersBackup = errors.New("that is someone else's backup")

func (a *App) coversOthersBackup(c *Ctx, l Loc) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.othersBackupLocked(c.U, l, true) {
		return errOthersBackup
	}
	return nil
}

// ownWebsite: whether this account may see or change a website backup.
func ownWebsite(c *Ctx, x *WebsiteRec) bool {
	if c.U.Master || c.U.backupAll() || x == nil {
		return true
	}
	if x.Owner == "" { // saved before roles
		return c.U.legacyRole()
	}
	return strings.EqualFold(x.Owner, c.Name)
}
