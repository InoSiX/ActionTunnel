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

// perDevice: permissions that are asked about one device at a time, so an account can have
// them on some devices only, also when its role includes them.
func perDevice(k string) bool {
	area, _, _ := strings.Cut(k, ".")
	switch area {
	case "files", "metrics", "procs", "services", "power", "remote":
		return true
	}
	return false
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
			// a chosen list of devices narrows what the role gives; nothing chosen means all
			if !perDevice(p) || len(out[p]) == 0 {
				out[p] = []string{"*"}
			}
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

// dest is set (the location as written) for a folder PC backups are saved in.
type backupRoot struct{ owner, loc, dest string }

// pcBackupFolder is a PC's name as its backup folder (the web UI's pcbFolder).
func pcBackupFolder(name string) string {
	if s := strings.TrimRight(safeName(name), ". "); s != "" {
		return s
	}
	return "_"
}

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
	put := func(owner, loc string, dest bool) {
		if l, err := parseLoc(strings.TrimRight(loc, "/")); err == nil {
			b := backupRoot{owner: strings.ToLower(owner), loc: strings.ToLower(l.String())}
			if dest {
				b.dest = l.String()
			}
			out = append(out, b)
		}
	}
	add := func(owner, loc string) { put(owner, loc, false) }
	switch rr.Kind {
	case "user":
		if u := decode[UserRec](rr); u != nil {
			for _, b := range u.PhoneBackups {
				add(rr.ID, b.Dst)
			}
			for _, d := range u.PCBackups {
				put(rr.ID, d, true)
			}
		}
	case "savedjob":
		if j := decode[SavedJobRec](rr); j != nil && strings.HasPrefix(j.Name, "Backup: ") {
			for _, s := range j.Src {
				add(j.Owner, s)
				if l, err := parseLoc(s); err == nil {
					put(j.Owner, path.Join(j.Dst, l.Base()), true)
				}
			}
		}
	}
	return out
}

// hiddenBackupsLocked: which indexed entries (folder/path of a device) a listing across
// devices leaves out for this account: other people's backups.
func (a *App) hiddenBackupsLocked(u *UserRec) func(node, p string) bool {
	if u.Master || u.backupAll() {
		return func(string, string) bool { return false }
	}
	roots := a.backupRootsLocked()
	return func(node, p string) bool {
		return othersBackup(roots, u.Name, "n/"+node+"/"+p, false)
	}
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
	return othersBackup(a.backupRootsLocked(), u.Name, l.String(), covers)
}

func othersBackup(roots []backupRoot, user, loc string, covers bool) bool {
	me, s, hit := strings.ToLower(user), strings.ToLower(strings.TrimRight(loc, "/")), false
	for _, b := range roots {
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

// hideOthersBackups drops other people's backup folders from the listing of l.
func (a *App) hideOthersBackups(c *Ctx, l Loc, ents []Entry) []Entry {
	if c.U == nil || c.U.Master || c.U.backupAll() {
		return ents
	}
	a.mu.Lock()
	roots := a.backupRootsLocked()
	a.mu.Unlock()
	out := ents[:0:0]
	for _, e := range ents {
		if !e.Dir || !othersBackup(roots, c.U.Name, l.Join(e.Name).String(), false) {
			out = append(out, e)
		}
	}
	return out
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

// claimPCBackup keeps a PC backup's folder (<save folder>/<PC name>) to its account. It is
// written on the account, so the folder stays private after the job is deleted. A job whose
// destination is not named after one of its source PCs (made before this) claims nothing.
// Caller holds a.mu.
func (a *App) claimPCBackup(c *Ctx, j JobSpec) error {
	dst, err := parseLoc(j.Dst)
	if err != nil || !strings.HasPrefix(j.Name, "Backup: ") || dst.Path == "" {
		return nil
	}
	named := false
	for _, s := range j.Src {
		if l, err := parseLoc(s); err == nil && l.Kind == "n" {
			if n := decode[NodeRec](a.recGet("node", l.ID)); n != nil && strings.EqualFold(pcBackupFolder(n.Name), dst.Base()) {
				named = true
			}
		}
	}
	if !named {
		return nil
	}
	// also for admins: two accounts in one folder would see each other's files
	if othersBackup(a.backupRootsLocked(), c.Name, dst.String(), true) {
		return errors.New("another account already backs up into that folder; choose another save folder")
	}
	u := a.userRec(c.Name)
	if u == nil {
		return errors.New("user not found")
	}
	for _, d := range u.PCBackups {
		if strings.EqualFold(d, dst.String()) {
			return nil
		}
	}
	return a.selfUpdate(c, func(u *UserRec) { u.PCBackups = append(u.PCBackups, dst.String()) })
}
