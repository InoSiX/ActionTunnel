package main

// Synology DSM folder permission & share helper.
//
// DSM 7 runs third-party packages as an unprivileged system internal user
// ("ActionTunnel"), so the agent itself cannot invoke synoshare or synoacltool.
// Action Tunnel supports two zero-click paths on a Synology NAS:
//   1. Built-in root helper (`actiontunnel -dsm-helper -data <dir>`), launched
//      once via DSM Task Scheduler (root, Boot-up), listening on a locked-down
//      Unix domain socket (<dataDir>/dsm-helper.sock, mode 0600, owned by
//      ActionTunnel) with a strict allowlist of share/ACL operations.
//   2. Linked Synology NAS addon (DSM Web API via SYNO.Core.Share and
//      SYNO.Core.Share.Permission for user_group_type="system").

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	dsmHelperSockName = "dsm-helper.sock"
	dsmDefaultBin     = "/var/packages/ActionTunnel/target/bin/actiontunnel"
	dsmDefaultVar     = "/var/packages/ActionTunnel/var"
	dsmACLPerms       = "user:ActionTunnel:allow:rwxpdDaARWc--:fd--"
)

type dsmHelperReq struct {
	Op      string `json:"op"`                // "ping", "grant_perm", "create_share", "udp_buffers"
	Path    string `json:"path,omitempty"`    // target folder path (/volumeX/...)
	Inherit bool   `json:"inherit,omitempty"` // also enforce ACL inheritance on subfolders
	Name    string `json:"name,omitempty"`    // share name for create_share
	VolPath string `json:"volPath,omitempty"` // volume path (/volumeN) for create_share
	Desc    string `json:"desc,omitempty"`    // optional share description
	RWUsers string `json:"rwUsers,omitempty"` // optional comma-separated RW users for synoshare
	// "pihole_check", "pihole_up" (pisetup.go)
	Pass     string `json:"pass,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Bind     string `json:"bind,omitempty"`
}

type dsmHelperResp struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	Error   string `json:"error,omitempty"`

	Listeners []piListener `json:"listeners,omitempty"` // "pihole_check": on port 53
}

func dsmHelperSocketPath(dataDir string) string {
	if dataDir == "" {
		dataDir = dsmDefaultVar
	}
	return filepath.Join(dataDir, dsmHelperSockName)
}

func dsmHelperTaskCommand(dataDir string) string {
	dir := dataDir
	if dir == "" || strings.Contains(dir, "/@appdata/ActionTunnel") {
		dir = dsmDefaultVar
	}
	return fmt.Sprintf("%s -dsm-helper -data %s", dsmDefaultBin, dir)
}

func validateDSMVolumePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("folder path is required")
	}
	if strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("invalid characters in folder path")
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if !strings.HasPrefix(clean, "/volume") || strings.Contains(clean, "..") {
		return "", errors.New("path must be inside a Synology volume (for example /volume1/MyShare)")
	}
	// Reject bare "/volume" without a volume identifier
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	if len(parts) < 2 || len(parts[0]) <= len("volume") || parts[1] == "" {
		return "", errors.New("path must point to a shared folder inside a Synology volume (for example /volume1/MyShare)")
	}
	return clean, nil
}

func validateDSMVolumeRoot(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || strings.ContainsAny(p, "\x00\r\n") {
		return "", errors.New("volume path is required (for example /volume1)")
	}
	clean := strings.TrimRight(filepath.ToSlash(filepath.Clean(p)), "/")
	if !strings.HasPrefix(clean, "/volume") || strings.Contains(clean, "..") {
		return "", errors.New("volume path must be a Synology volume (for example /volume1)")
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	if len(parts) != 1 || len(parts[0]) <= len("volume") {
		return "", errors.New("volume path must be a top-level volume (for example /volume1)")
	}
	return clean, nil
}

func validateDSMShareName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 32 {
		return "", errors.New("share name must be 1 to 32 characters")
	}
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") || strings.Contains(name, "..") {
		return "", errors.New("invalid share name")
	}
	if strings.ContainsAny(name, "/\\:*?\"<>|\x00\r\n") {
		return "", errors.New("share name contains disallowed characters")
	}
	return name, nil
}

// dsmAddon returns the Synology NAS connector managing this NAS, if one is linked.
func (a *App) dsmAddon() (ConnRec, bool) {
	a.mu.Lock()
	var recs []ConnRec
	for _, rr := range a.recList("connector") {
		if c := decode[ConnRec](rr); c != nil {
			recs = append(recs, *c)
		}
	}
	a.mu.Unlock()
	return dsmConnFor(recs, localNames())
}

// dsmFolderGrantInfo reports whether this node can grant DSM folder permissions
// right now (via the root helper or a linked Synology NAS addon).
func (a *App) dsmFolderGrantInfo() (hasHelper, hasAddon bool, taskCmd string) {
	if osName() != "synology" && !isDSM() {
		return false, false, ""
	}
	hasHelper = dsmHelperReachable(a.baseDir())
	helperSeen(a.dir, hasHelper)
	_, hasAddon = a.dsmAddon()
	taskCmd = dsmHelperTaskCommand(a.baseDir())
	return hasHelper, hasAddon, taskCmd
}

func (a *App) hDSMHelperStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	hasHelper, hasAddon, taskCmd := a.dsmFolderGrantInfo()
	writeJSON(w, 200, map[string]any{
		"os":            osName(),
		"isDSM":         osName() == "synology" || isDSM(),
		"helperRunning": hasHelper,
		"hasDSMAddon":   hasAddon,
		"canGrant":      hasHelper || hasAddon,
		"taskCommand":   taskCmd,
		"socketPath":    dsmHelperSocketPath(a.baseDir()),
	})
}

func (a *App) hDSMFolderGrant(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Folder  string `json:"folder"`
		Path    string `json:"path"`
		Inherit bool   `json:"inherit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	targetPath := strings.TrimSpace(in.Path)
	shareName := strings.TrimSpace(in.Folder)
	if shareName != "" {
		a.mu.Lock()
		for _, f := range a.node.Folders {
			if f.Name == shareName {
				if targetPath == "" {
					targetPath = f.Path
				}
				break
			}
		}
		a.mu.Unlock()
	}
	cleanPath, err := validateDSMVolumePath(targetPath)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	via, err := a.dsmGrantFolder(cleanPath, shareName, in.Inherit)
	if err != nil {
		a.auditLog(c, "dsm.grant_perm", cleanPath+" ("+orDefault(via, "none")+"): "+err.Error(), false)
		code := 400
		if via == "helper" {
			code = 500
		}
		fail(w, code, err.Error())
		return
	}
	a.auditLog(c, "dsm.grant_perm", cleanPath+" ("+via+")", true)
	writeJSON(w, 200, map[string]any{"ok": true, "via": via, "path": cleanPath})
}

// dsmGrantFolder gives the ActionTunnel package user read/write on cleanPath (a checked
// /volumeN/... path): through the root Task Scheduler helper when it runs, else through the
// linked Synology NAS addon. via says which one was used ("" when neither is set up).
func (a *App) dsmGrantFolder(cleanPath, shareName string, inherit bool) (via string, err error) {
	// 1. Prefer the local root Task Scheduler helper if running.
	if dsmHelperReachable(a.baseDir()) {
		resp, err := dsmHelperCall(a.baseDir(), dsmHelperReq{
			Op:      "grant_perm",
			Path:    cleanPath,
			Inherit: inherit,
		})
		if err != nil {
			return "helper", errors.New("DSM root helper failed: " + err.Error())
		}
		if !resp.OK {
			return "helper", errors.New(orDefault(resp.Error, "DSM root helper refused the permission change"))
		}
		return "helper", nil
	}
	// 2. Fall back to the linked Synology NAS addon (DSM Web API).
	rec, ok := a.dsmAddon()
	if !ok {
		return "", errors.New("No DSM permission bridge is set up yet. Link the Synology NAS addon (Addons › Add › Synology NAS) or add the root Task Scheduler helper in Settings › Shared folders.")
	}
	if err := newSyno(rec.Settings).GrantSharePermission(cleanPath, shareName, "ActionTunnel"); err != nil {
		return "dsm_api", err
	}
	return "dsm_api", nil
}

func (a *App) hDSMShareCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Name    string `json:"name"`
		VolPath string `json:"volPath"`
		Desc    string `json:"desc"`
		Publish bool   `json:"publish"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name, err := validateDSMShareName(in.Name)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	volPath, err := validateDSMVolumeRoot(in.VolPath)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	fullPath := volPath + "/" + name
	via := ""
	if dsmHelperReachable(a.baseDir()) {
		resp, err := dsmHelperCall(a.baseDir(), dsmHelperReq{
			Op:      "create_share",
			Name:    name,
			VolPath: volPath,
			Desc:    strings.TrimSpace(in.Desc),
		})
		if err != nil {
			fail(w, 500, "DSM root helper failed: "+err.Error())
			return
		}
		if !resp.OK {
			fail(w, 400, orDefault(resp.Error, "DSM root helper could not create the shared folder"))
			return
		}
		via = "helper"
	} else {
		rec, ok := a.dsmAddon()
		if !ok {
			fail(w, 400, "Link the Synology NAS addon (Addons › Add › Synology NAS) or enable the root Task Scheduler helper in Settings › Shared folders to create DSM shared folders.")
			return
		}
		if err := newSyno(rec.Settings).CreateShare(name, volPath, strings.TrimSpace(in.Desc), "ActionTunnel"); err != nil {
			a.auditLog(c, "dsm.create_share", fullPath+" (dsm_api): "+err.Error(), false)
			fail(w, 400, err.Error())
			return
		}
		via = "dsm_api"
	}
	if in.Publish {
		a.mu.Lock()
		exists := false
		for _, f := range a.node.Folders {
			if strings.EqualFold(f.Name, name) {
				exists = true
				break
			}
		}
		if !exists {
			if _, statErr := os.Stat(fullPath); statErr == nil {
				a.node.Folders = append(a.node.Folders, Folder{Name: name, Path: fullPath})
				a.saveNode()
				a.publishSelfLocked()
			}
		}
		a.mu.Unlock()
		go a.refreshOwnIndex()
	}
	a.auditLog(c, "dsm.create_share", fullPath+" ("+via+")", true)
	writeJSON(w, 200, map[string]any{"ok": true, "via": via, "name": name, "path": fullPath})
}

// dsmAutoGrant (after 1.0.1): a thumbnail could not read a file because DSM leaves the
// ActionTunnel user out of that shared folder. It gives that user access to the whole share
// in the background, as Files' "Give access" does (root helper, else the Synology NAS addon),
// at most once every 10 minutes per share. It returns what the tile should say, or "" when
// no permission bridge is set up.
func (a *App) dsmAutoGrant(absPath string) string {
	if !isDSM() {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(filepath.ToSlash(filepath.Clean(absPath)), "/"), "/")
	if len(parts) < 3 {
		return ""
	}
	root, err := validateDSMVolumePath("/" + parts[0] + "/" + parts[1])
	if err != nil {
		return ""
	}
	hasHelper, hasAddon, _ := a.dsmFolderGrantInfo()
	if !hasHelper && !hasAddon {
		return ""
	}
	share := parts[1]
	dsmAutoGrants.Lock()
	g := dsmAutoGrants.m[root]
	if g == nil || (!g.running && time.Since(g.at) > 10*time.Minute) {
		g = &dsmAutoGrant{at: time.Now(), running: true}
		dsmAutoGrants.m[root] = g
		go func() {
			via, err := a.dsmGrantFolder(root, share, true)
			dsmAutoGrants.Lock()
			g.running, g.err = false, err
			dsmAutoGrants.Unlock()
			if err != nil {
				logf("thumbs: could not give ActionTunnel access to %s (%s): %v", root, orDefault(via, "none"), err)
				a.auditLog(nil, "dsm.grant_perm", root+" (thumbnails, "+orDefault(via, "none")+"): "+err.Error(), false)
				return
			}
			logf("thumbs: gave ActionTunnel access to %s (%s)", root, via)
			a.auditLog(nil, "dsm.grant_perm", root+" (thumbnails, "+via+")", true)
		}()
	}
	running, gerr := g.running, g.err
	dsmAutoGrants.Unlock()
	switch {
	case running:
		return "giving Action Tunnel access to the shared folder " + share + "; look again in a moment"
	case gerr != nil:
		return "Action Tunnel could not get access to " + share + ": " + gerr.Error()
	}
	return "Action Tunnel was given access to " + share + ", but still cannot read this file; look again in a moment"
}

type dsmAutoGrant struct {
	at      time.Time
	running bool
	err     error
}

var dsmAutoGrants = struct {
	sync.Mutex
	m map[string]*dsmAutoGrant
}{m: map[string]*dsmAutoGrant{}}
