package main

// File Drop jobs, after 1.0.1:
//   - Send jobs: every guest who opens a Send link (one per guest session) is a job, next to
//     the Receive jobs (guest uploads), with what was sent, how fast, and when it finished.
//   - Each job keeps the address of the person at the other end (RemoteIP).
//   - Completed and incomplete jobs can be cleared from the list in one go.
//   - The save folder is always a published shared folder, so received files can be opened
//     in Files (a single-pane window from a completed job).

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const dropSendSyncEvery = 2 * time.Second

// How sure a Send job's arrival is, weakest first. "sent": every byte left this device, nothing
// more is known yet. "assumed": that, and dropSendAckWait went by. "received": the guest's page
// says it holds every file. "saved": the page wrote every file to disk itself.
const (
	dropProofSent     = "sent"
	dropProofAssumed  = "assumed"
	dropProofReceived = "received"
	dropProofSaved    = "saved"
)

var dropProofRank = map[string]int{dropProofSent: 1, dropProofAssumed: 2, dropProofReceived: 3, dropProofSaved: 4}

func (a *App) dropSendJobsFile() string { return filepath.Join(a.dir, "drop-sendjobs.json") }

// dropGuestIP: the address of the guest. A tunnel client (cloudflared, ssh for localhost.run) and
// a reverse proxy on this device reach the drop port from loopback and say who the guest is in
// a header; only then are those headers believed.
func dropGuestIP(r *http.Request) string {
	ip := clientIP(r)
	if p := net.ParseIP(ip); p == nil || !p.IsLoopback() {
		return ip
	}
	for _, h := range []string{"Cf-Connecting-Ip", "True-Client-Ip", "X-Real-Ip"} {
		if v := strings.TrimSpace(r.Header.Get(h)); v != "" && net.ParseIP(v) != nil {
			return v
		}
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if v := strings.TrimSpace(strings.Split(xff, ",")[0]); net.ParseIP(v) != nil {
			return v
		}
	}
	return ip
}

func (a *App) dropSendJobsLocked() []DropJob {
	var jobs []DropJob
	if b, err := os.ReadFile(a.dropSendJobsFile()); err == nil {
		_ = json.Unmarshal(b, &jobs)
	}
	now := time.Now().Unix()
	for i := range jobs {
		jobs[i].Kind = "send"
		if jobs[i].Status == "transferring" && now-jobs[i].UpdatedAt > dropStaleTransferSec {
			if _, _, busy, ok := dropLiveSendSnapshot("send:" + jobs[i].ShareID + ":" + jobs[i].Session); !ok || busy == 0 {
				jobs[i].Status = "disconnected"
				jobs[i].RateBps = 0
				if jobs[i].TotalBytes > 0 && jobs[i].ReceivedBytes >= jobs[i].TotalBytes {
					jobs[i].Status = "completed" // every byte went out; the guest page never said so
					jobs[i].Proof = dropProofSent
				}
			}
		}
		// also after a restart, which forgets the running wait
		if jobs[i].Proof == dropProofSent && now-jobs[i].UpdatedAt > int64(dropSendAckWait/time.Second)+60 {
			jobs[i].Proof = dropProofAssumed
		}
	}
	return jobs
}

func (a *App) dropSaveSendJobsLocked(jobs []DropJob) error {
	if len(jobs) > dropMaxJobs {
		sort.Slice(jobs, func(i, j int) bool { return jobs[i].UpdatedAt > jobs[j].UpdatedAt })
		jobs = jobs[:dropMaxJobs]
	}
	b, _ := json.Marshal(jobs)
	tmp := a.dropSendJobsFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.dropSendJobsFile())
}

// dropShareDir: the folder a share's files have in common.
func dropShareDir(sh *DropShare) string {
	dir := ""
	for _, f := range sh.Files {
		d := filepath.Dir(f.AbsPath)
		if f.AbsPath == "" {
			continue
		}
		if dir == "" {
			dir = d
			continue
		}
		for dir != "" && !dropPathWithinRoots(d, []string{dir}) {
			up := filepath.Dir(dir)
			if up == dir {
				dir = ""
				break
			}
			dir = up
		}
	}
	return dir
}

// dropSendJobOpenLocked notes a guest opening a Send link: its job is made the first time.
// Call with dropMu held.
func (a *App) dropSendJobOpenLocked(sh *DropShare, sid, ip string) {
	if sh == nil || sid == "" {
		return
	}
	jobs := a.dropSendJobsLocked()
	now := time.Now().Unix()
	for i := range jobs {
		if jobs[i].ShareID == sh.ID && jobs[i].Session == sid {
			if ip != "" && jobs[i].RemoteIP != ip {
				jobs[i].RemoteIP = ip
				_ = a.dropSaveSendJobsLocked(jobs)
			}
			return
		}
	}
	files := make([]DropFile, 0, len(sh.Files))
	for _, f := range sh.Files {
		files = append(files, DropFile{Name: f.RelPath, Size: f.Size, Fingerprint: f.ID, Status: "pending", UpdatedAt: now})
	}
	title := sh.Title
	if title == "" {
		title = "Shared content"
	}
	jobs = append(jobs, DropJob{
		ID:             "s" + randHex(8),
		Kind:           "send",
		Title:          title,
		CreatedBy:      sh.CreatedBy,
		Status:         "awaiting",
		TunnelProvider: dropTunOf(sh.Tunnel),
		CreatedAt:      now,
		UpdatedAt:      now,
		TotalBytes:     sh.TotalBytes,
		Files:          files,
		RemoteIP:       ip,
		ShareID:        sh.ID,
		Session:        sid,
		OpenDir:        dropShareDir(sh),
	})
	_ = a.dropSaveSendJobsLocked(jobs)
}

var dropSendSynced = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// dropSendJobSync copies a guest download's live progress into its Send job (at most every
// couple of seconds unless final). proof is "" for plain progress, else what is now known about
// the arrival; it only ever gets stronger.
func (a *App) dropSendJobSync(shareID, sid string, final bool, proof string) {
	done := proof == dropProofReceived || proof == dropProofSaved // the guest's page has it all
	if shareID == "" || sid == "" {
		return
	}
	key := "send:" + shareID + ":" + sid
	dropSendSynced.Lock()
	if !final && time.Since(dropSendSynced.m[key]) < dropSendSyncEvery {
		dropSendSynced.Unlock()
		return
	}
	dropSendSynced.m[key] = time.Now()
	for k, t := range dropSendSynced.m {
		if time.Since(t) > dropLiveForgetAt {
			delete(dropSendSynced.m, k)
		}
	}
	dropSendSynced.Unlock()
	got, speed, busy, ok := dropLiveSendSnapshot(key)

	dropMu.Lock()
	defer dropMu.Unlock()
	jobs := a.dropSendJobsLocked()
	for i := range jobs {
		j := &jobs[i]
		if j.ShareID != shareID || j.Session != sid {
			continue
		}
		if j.Status == "completed" {
			if dropProofRank[proof] > dropProofRank[j.Proof] {
				j.Proof = proof
				_ = a.dropSaveSendJobsLocked(jobs)
			}
			return
		}
		now := time.Now().Unix()
		var total int64
		all := len(j.Files) > 0
		for k := range j.Files {
			f := &j.Files[k]
			if ok && got[f.Fingerprint] > f.Received {
				f.Received = got[f.Fingerprint]
			}
			if done {
				f.Received, f.Have = f.Size, f.Size
			}
			if f.Received > f.Size {
				f.Received = f.Size
			}
			if f.Received >= f.Size && (f.Size > 0 || done) {
				f.Status = "completed"
			} else if f.Received > 0 {
				f.Status = "uploading"
			}
			if f.Status != "completed" {
				all = false
			}
			total += f.Received
		}
		if total > j.ReceivedBytes || done {
			j.UpdatedAt = now
		}
		j.ReceivedBytes = total
		j.RateBps = int64(speed)
		if done {
			j.HaveBytes = total
		}
		switch {
		case all && (busy == 0 || done):
			j.Status = "completed"
			j.Proof = dropProofSent
			if dropProofRank[proof] > dropProofRank[j.Proof] {
				j.Proof = proof
			}
			j.RateBps = 0
			j.UpdatedAt = now
		case total > 0 || busy > 0:
			j.Status = "transferring"
		}
		_ = a.dropSaveSendJobsLocked(jobs)
		return
	}
}

// dropSendJobHave notes what the guest's page says it holds of each file (by file id).
func (a *App) dropSendJobHave(shareID, sid string, have map[string]int64) {
	if sid == "" {
		return
	}
	dropMu.Lock()
	defer dropMu.Unlock()
	jobs := a.dropSendJobsLocked()
	for i := range jobs {
		j := &jobs[i]
		if j.ShareID != shareID || j.Session != sid {
			continue
		}
		var total int64
		changed := false
		for k := range j.Files {
			f := &j.Files[k]
			if v, ok := have[f.Fingerprint]; ok {
				v = max(0, min(v, f.Size))
				changed = changed || v != f.Have
				f.Have = v
			}
			total += f.Have
		}
		if !changed {
			return
		}
		j.HaveBytes = total
		if j.Status != "completed" {
			j.UpdatedAt = time.Now().Unix()
		}
		_ = a.dropSaveSendJobsLocked(jobs)
		return
	}
}

// ---------- the save folder is a published shared folder ----------

// dropFolderForLocked: the published folder of this device that holds path, and path relative to
// it (slash-separated). Call with a.mu held.
func (a *App) dropFolderForLocked(path string) (name, rel string, ok bool) {
	path = filepath.Clean(path)
	best := -1
	for _, f := range a.node.Folders {
		base := filepath.Clean(f.Path)
		if !dropPathWithinRoots(path, []string{base}) {
			continue
		}
		r, err := filepath.Rel(base, path)
		if err != nil || strings.HasPrefix(r, "..") {
			continue
		}
		r = filepath.ToSlash(r)
		if r == "." {
			r = ""
		}
		if (f.NoSub && r != "") || (r != "" && excludedPath(f.Exclude, r)) {
			continue
		}
		if len(base) > best {
			best, name, rel, ok = len(base), f.Name, r, true
		}
	}
	return
}

// dropLocFor: the Files location ("n/<device>/<folder>/<path>") of a folder on this device, or
// "" when no published folder holds it.
func (a *App) dropLocFor(path string) string {
	if path == "" {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	name, rel, ok := a.dropFolderForLocked(path)
	if !ok {
		return ""
	}
	return strings.TrimSuffix("n/"+a.node.NodeID+"/"+name+"/"+rel, "/")
}

// dropEnsurePublished publishes the save folder (as "File Drop") when no published folder holds
// it yet, so what guests send can be browsed in Files.
func (a *App) dropEnsurePublished(dir string, c *Ctx) (loc string, published bool) {
	if dir == "" {
		return "", false
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", false
	}
	a.mu.Lock()
	if name, rel, ok := a.dropFolderForLocked(dir); ok {
		self := a.node.NodeID
		a.mu.Unlock()
		return strings.TrimSuffix("n/"+self+"/"+name+"/"+rel, "/"), false
	}
	name := "File Drop"
	for n := 2; ; n++ {
		taken := false
		for _, f := range a.node.Folders {
			if strings.EqualFold(f.Name, name) {
				taken = true
				break
			}
		}
		if !taken {
			break
		}
		name = "File Drop " + itoa(n)
	}
	a.node.Folders = append(a.node.Folders, Folder{Name: name, Path: filepath.Clean(dir)})
	a.saveNode()
	a.publishSelfLocked()
	self := a.node.NodeID
	a.mu.Unlock()
	if c != nil {
		a.auditLog(c, "folder.publish", name+" = "+dir+" (File Drop save folder)", true)
	}
	logf("drop: published the save folder %s as %q", dir, name)
	if a.ix != nil {
		dropBg(a.refreshOwnIndex)
	}
	return "n/" + self + "/" + name, true
}

// dropResolveLoc: the folder on this device that a Files location names (it must be in one of
// this device's published folders).
func (a *App) dropResolveLoc(s string) (string, error) {
	l, err := parseLoc(s)
	if err != nil || l.Kind != "n" || l.Folder == "" {
		return "", errors.New("choose a folder in one of the Cluster Master's shared folders")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if l.ID != a.node.NodeID {
		return "", errors.New("the save folder has to be on the Cluster Master (" + a.node.Name + ")")
	}
	for _, f := range a.node.Folders {
		if f.Name != l.Folder {
			continue
		}
		if f.NoSub && l.Path != "" {
			return "", errors.New(f.Name + " is published without its subfolders: choose " + f.Name + " itself")
		}
		if l.Path != "" && excludedPath(f.Exclude, l.Path) {
			return "", errors.New("that folder is not published")
		}
		return filepath.Join(f.Path, filepath.FromSlash(l.Path)), nil
	}
	return "", errors.New("shared folder not found: " + l.Folder)
}

// ---------- clearing jobs ----------

// POST /api/drop/jobs/clear {which: "completed" | "incomplete"}: removes the caller's jobs (an
// admin: everyone's) from the list. Files already received stay on disk. A job that is
// transferring right now is kept; a cleared incomplete Receive job's link stops working.
func (a *App) hDropJobsClear(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		Which string `json:"which"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Which != "completed" && in.Which != "incomplete" {
		fail(w, 400, "which must be completed or incomplete")
		return
	}
	admin := c.U.Master || c.U.can("devices.config", "*")
	n, kept := 0, 0
	keep := func(j DropJob) bool {
		if (j.Status == "completed") != (in.Which == "completed") {
			return true
		}
		if !admin && j.CreatedBy != c.Name {
			return true
		}
		if j.Status == "transferring" {
			kept++
			return true
		}
		n++
		return false
	}
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	out := []DropJob{}
	for _, j := range jobs {
		if keep(j) {
			out = append(out, j)
		}
	}
	_ = a.dropSaveJobsLocked(out)
	sjobs := a.dropSendJobsLocked()
	sout := []DropJob{}
	for _, j := range sjobs {
		if keep(j) {
			sout = append(sout, j)
		}
	}
	_ = a.dropSaveSendJobsLocked(sout)
	dropMu.Unlock()
	a.reconcileDropTunnels()
	writeJSON(w, 200, map[string]any{"ok": true, "cleared": n, "kept": kept})
}

func dropKindOf(j DropJob) string {
	if j.Kind == "send" {
		return "send"
	}
	return "receive"
}

// dropJobOpenLoc: where a job's files are, as a Files location ("" if not in a published folder).
func (a *App) dropJobOpenLoc(j DropJob, cfg DropConfig, saveLoc string) string {
	if j.Kind == "send" {
		return a.dropLocFor(j.OpenDir)
	}
	if j.SaveSubdir == "" {
		return saveLoc
	}
	if saveLoc != "" {
		if st, err := os.Stat(filepath.Join(cfg.SaveDir, j.SaveSubdir)); err == nil && st.IsDir() {
			return saveLoc + "/" + j.SaveSubdir
		}
		return saveLoc
	}
	return a.dropLocFor(filepath.Join(cfg.SaveDir, j.SaveSubdir))
}
