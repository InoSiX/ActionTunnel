package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---------- automatic backups ----------
//
// Settings > Backup writes the same encrypted file as "Export" on a schedule, into a
// folder on this device (for example a NAS share, a second disk or a synced folder),
// and keeps the newest few. The passphrase is kept in this device's vault so backups
// run unattended; it is never sent back to a browser.

type BackupConf struct {
	Dir     string `json:"dir"`
	Hours   int    `json:"hours"` // 0 = off
	Keep    int    `json:"keep"`
	Pass    string `json:"pass"`
	Last    int64  `json:"last"`
	LastErr string `json:"lastErr"`
	File    string `json:"file"`
}

func (a *App) loadBackupConf() BackupConf {
	var b BackupConf
	a.vault.Load("backup.dat", &b)
	if b.Keep <= 0 {
		b.Keep = 10
	}
	return b
}

// backupBytes is the encrypted backup of this device's settings and the site. Caller does not hold a.mu.
func (a *App) backupBytes(pass string) ([]byte, string) {
	a.mu.Lock()
	b, _ := json.Marshal(map[string]any{"node": a.node, "db": a.db, "version": version, "exported": time.Now().Unix()})
	name := a.node.Name
	a.mu.Unlock()
	return sealWithPass(pass, b), fmt.Sprintf("ActionTunnel-%s-%s.atbackup", safeName(name), time.Now().Format("2006-01-02-1504"))
}

func (a *App) runBackup() (string, error) {
	bc := a.loadBackupConf()
	if bc.Dir == "" || bc.Pass == "" {
		return "", errors.New("choose a folder and a passphrase first")
	}
	err := os.MkdirAll(bc.Dir, 0o700)
	file := ""
	if err == nil {
		data, name := a.backupBytes(bc.Pass)
		file = filepath.Join(bc.Dir, name)
		var tmp string
		if tmp, err = writeTempSynced(bc.Dir, name+".tmp-*", data); err == nil {
			if err = os.Rename(tmp, file); err != nil {
				os.Remove(tmp)
			}
		}
	}
	bc.Last = time.Now().Unix()
	bc.LastErr, bc.File = "", file
	if err != nil {
		bc.LastErr, bc.File = err.Error(), ""
	} else {
		// keep the newest few
		m, _ := filepath.Glob(filepath.Join(bc.Dir, "ActionTunnel-*.atbackup"))
		sort.Strings(m)
		mine := []string{}
		a.mu.Lock()
		prefix := "ActionTunnel-" + safeName(a.node.Name) + "-"
		a.mu.Unlock()
		for _, f := range m {
			if strings.HasPrefix(filepath.Base(f), prefix) {
				mine = append(mine, f)
			}
		}
		for len(mine) > bc.Keep {
			os.Remove(mine[0])
			mine = mine[1:]
		}
	}
	a.vault.Save("backup.dat", bc)
	if err != nil {
		a.raise("backup_failed", "", "Backup failed", a.node.Name+" could not write its backup to "+bc.Dir+": "+err.Error(), "warning")
		return "", err
	}
	logf("backup written to %s", file)
	return file, nil
}

func (a *App) backupLoop() {
	time.Sleep(2 * time.Minute)
	for {
		bc := a.loadBackupConf()
		a.mu.Lock()
		in := a.inSite()
		a.mu.Unlock()
		if in && bc.Hours > 0 && bc.Dir != "" && bc.Pass != "" && time.Since(time.Unix(bc.Last, 0)) >= time.Duration(bc.Hours)*time.Hour {
			a.runBackup()
		}
		time.Sleep(10 * time.Minute)
	}
}

func (a *App) hBackupGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	bc := a.loadBackupConf()
	files := []map[string]any{}
	if bc.Dir != "" {
		m, _ := filepath.Glob(filepath.Join(bc.Dir, "ActionTunnel-*.atbackup"))
		sort.Sort(sort.Reverse(sort.StringSlice(m)))
		for _, f := range m {
			if st, err := os.Stat(f); err == nil {
				files = append(files, map[string]any{"name": filepath.Base(f), "size": st.Size(), "time": st.ModTime().Unix()})
			}
		}
	}
	writeJSON(w, 200, map[string]any{"dir": bc.Dir, "hours": bc.Hours, "keep": bc.Keep, "passSet": bc.Pass != "", "last": bc.Last, "lastError": bc.LastErr,
		"files": files, "suggest": suggestBackupDir(a.dir)})
}

func suggestBackupDir(dataDir string) string {
	if isDSM() {
		return "/volume1/ActionTunnel-backup"
	}
	return filepath.Join(dataDir, "backups")
}

func (a *App) hBackupSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Dir   string
		Hours int
		Keep  int
		Pass  string
		Now   bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	bc := a.loadBackupConf()
	in.Dir = strings.TrimSpace(in.Dir)
	if in.Dir != "" && !filepath.IsAbs(in.Dir) {
		fail(w, 400, "enter a full folder path on this device, for example "+suggestBackupDir(a.dir))
		return
	}
	if in.Pass != "" && len(in.Pass) < 10 {
		fail(w, 400, "choose a passphrase of at least 10 characters")
		return
	}
	if in.Hours < 0 || in.Hours > 24*31 || in.Keep < 0 || in.Keep > 365 {
		fail(w, 400, "check the schedule and the number of copies")
		return
	}
	bc.Dir, bc.Hours = in.Dir, in.Hours
	if in.Keep > 0 {
		bc.Keep = in.Keep
	}
	if in.Pass != "" {
		bc.Pass = in.Pass
	}
	a.vault.Save("backup.dat", bc)
	go a.auditLog(c, "backup.settings", in.Dir, true)
	if in.Now {
		f, err := a.runBackup()
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "file": f})
		return
	}
	okJSON(w)
}

// hBackupFile downloads one of the stored backups.
func (a *App) hBackupFile(w http.ResponseWriter, r *http.Request, c *Ctx) {
	bc := a.loadBackupConf()
	name := filepath.Base(r.URL.Query().Get("name"))
	if bc.Dir == "" || !strings.HasPrefix(name, "ActionTunnel-") || !strings.HasSuffix(name, ".atbackup") {
		fail(w, 404, "no such backup")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, filepath.Join(bc.Dir, name))
}

// hSetupRestore sets this device up from a backup file: the site, its users and
// this device's settings come back. Use it when the site's other devices are gone
// (for example after reinstalling the only PC); if they still run, join instead.
func (a *App) hSetupRestore(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-AT") != "1" {
		fail(w, 403, "missing request header")
		return
	}
	var in struct{ Passphrase, Data, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	if a.inSite() {
		a.mu.Unlock()
		fail(w, 409, "this device is already set up")
		return
	}
	if err := a.checkSetupCode(r, in.Code); err != nil {
		a.mu.Unlock()
		fail(w, 403, err.Error())
		return
	}
	a.mu.Unlock()
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		fail(w, 400, "that is not an Action Tunnel backup file")
		return
	}
	pl, err := unsealWithPass(in.Passphrase, raw)
	if err != nil {
		fail(w, 400, "wrong passphrase, or the file is damaged")
		return
	}
	var b struct {
		Node NodeConf
		DB   SiteDB
	}
	if json.Unmarshal(pl, &b) != nil || b.Node.SiteID == "" || len(b.Node.SiteKey) != 32 {
		fail(w, 400, "the backup does not contain a cluster")
		return
	}
	a.mu.Lock()
	keep := a.node
	a.node = b.Node
	// this device keeps its own identity and network listener; the old entry of the
	// device that made the backup shows as offline and can be removed in Admin > Devices
	a.node.NodeID, a.node.Port, a.node.NextFP, a.node.NextPub, a.node.Pending, a.node.WakeMACs = keep.NodeID, keep.Port, "", "", nil, nil
	if b.Node.NodeID != keep.NodeID {
		a.node.Name = keep.Name
		a.node.Folders = nil // folders are paths on the old device
	}
	a.db = SiteDB{Recs: map[string]*Record{}}
	recs := []*Record{}
	for _, rr := range b.DB.Recs {
		recs = append(recs, rr)
	}
	a.merge(recs)
	a.saveDB()
	a.finishSetupLocked()
	site := a.node.SiteName
	a.mu.Unlock()
	logf("cluster %s restored from a backup", site)
	select {
	case a.syncNow <- struct{}{}:
	default:
	}
	writeJSON(w, 200, map[string]any{"ok": true, "site": site, "from": b.Node.Name})
}

// ---------- PawnIO ----------

const pawnIOURL = "https://github.com/namazso/PawnIO.Setup/releases/latest/download/PawnIO_setup.exe"

// hPawnIOInstall asks the tray app on this PC to download PawnIO's official
// installer and start it. Windows shows its administrator prompt with the
// publisher's name on this PC's screen; someone there confirms it.
func (a *App) hPawnIOInstall(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if pawnIOState() == "" {
		fail(w, 400, "PawnIO is only needed on Windows")
		return
	}
	if pawnIOState() == "ok" {
		writeJSON(w, 200, map[string]any{"ok": true, "message": "PawnIO is already installed. If temperatures are still missing, restart the Action Tunnel service."})
		return
	}
	if !a.helper.connected() {
		fail(w, 409, "The Action Tunnel tray app is not running on this PC, so nothing can be shown on its screen. Install PawnIO from pawnio.eu on the PC instead.")
		return
	}
	a.helper.add(HelperCmd{Type: "install-pawnio", Exe: pawnIOURL})
	go a.auditLog(c, "pawnio.install", "", true)
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "message": "The PawnIO installer is downloading on " + name + ". Someone at that PC confirms the Windows prompt and the installer. Temperatures appear within a minute after it finishes."})
}
