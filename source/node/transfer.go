package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type JobSpec struct {
	Name       string   `json:"name"`
	Src        []string `json:"src"`
	Dst        string   `json:"dst"`
	Mode       string   `json:"mode"`     // copy, move, sync
	Conflict   string   `json:"conflict"` // skip, overwrite, keepboth, newer
	Verify     bool     `json:"verify"`
	BwKB       int      `json:"bwKb"`
	WakeDst    bool     `json:"wake"`
	SleepAfter bool     `json:"sleepAfter"`
	Exec       string   `json:"exec,omitempty"`
	TopOnly    bool     `json:"topOnly,omitempty"` // copy a folder's own files, not its subfolders
	Entries    []string `json:"entries,omitempty"` // mode extract: what to take out of the archive (none = all) (0.6.6)
	Format     string   `json:"format,omitempty"`  // mode compress: zip, tgz, txz, 7z, tar, tbz, store (0.7.0)
	// mode website (0.7.0): Src[0] is the web address; links followed, pages and size at most
	// 0.7.3: a pointer, so "0" (only the page the address opens) is no longer taken as
	// "not given" and replaced by 3 (which saved far more of the site than asked)
	Depth    *int   `json:"depth,omitempty"`
	MaxPages int    `json:"maxPages,omitempty"`
	MaxMB    int    `json:"maxMb,omitempty"`
	Subs     bool   `json:"subs,omitempty"`
	Website  string `json:"website,omitempty"` // the saved website's record
}

type Attn struct {
	Msg     string   `json:"msg"`
	Item    string   `json:"item"`
	Options []string `json:"options"`
}

type Job struct {
	ID string `json:"id"`
	JobSpec
	Owner     string         `json:"owner"`
	Grant     string         `json:"-"` // never sent in API answers; persisted through jobDisk
	Status    string         `json:"status"`
	Total     int64          `json:"total"`
	Done      int64          `json:"done"`
	Files     int            `json:"files"`
	FilesDone int            `json:"filesDone"`
	Skipped   int            `json:"skipped"`
	Reasons   map[string]int `json:"reasons,omitempty"` // why items were skipped, with counts (website backup, 0.7.1)
	SkipLog   []string       `json:"skipLog,omitempty"` // the last skipped items and why
	Speed     float64        `json:"speed"`
	Current   string         `json:"current"`
	Phase     string         `json:"phase,omitempty"` // verifying: the copy is being checked (0.7.0)
	Resumed   bool           `json:"resumed,omitempty"`
	Error     string         `json:"error,omitempty"`
	Attention *Attn          `json:"attention,omitempty"`
	Skip      []string       `json:"-"`
	Created   int64          `json:"created"`
	Started   int64          `json:"started,omitempty"`
	Finished  int64          `json:"finished,omitempty"`
	Order     int64          `json:"order"`
	Woken     []string       `json:"woken,omitempty"`
	Log       []string       `json:"log,omitempty"`
	Source    string         `json:"source,omitempty"` // phone, schedule, connector
	Node      string         `json:"node"`
	NodeName  string         `json:"nodeName"`

	pause, cancel bool
	answer        chan [2]string
}

type JobQueue struct {
	a    *App
	mu   sync.Mutex
	jobs []*Job
	wake chan struct{}
	bw   *limiter
}

func newJobQueue(a *App) *JobQueue {
	q := &JobQueue{a: a, wake: make(chan struct{}, 1), bw: &limiter{}}
	var saved []jobDisk
	if a.vault.Load("jobs.dat", &saved) == nil {
		for _, d := range saved {
			j := d.Job
			if j == nil {
				continue
			}
			j.Grant, j.Skip = d.G, d.Sk
			if j.Status == "running" || j.Status == "waiting" {
				j.Status = "queued" // resumes from the partial file
				j.Resumed = true
			}
			q.jobs = append(q.jobs, j)
		}
	}
	return q
}

func (q *JobQueue) saveNow() {
	q.mu.Lock()
	b := make([]jobDisk, 0, len(q.jobs))
	for _, j := range q.jobs {
		cp := *j
		b = append(b, jobDisk{Job: &cp, G: j.Grant, Sk: j.Skip})
	}
	q.mu.Unlock()
	q.a.vault.Save("jobs.dat", b)
}

// jobDisk is the on-disk form of a job, the only place its grant is written.
type jobDisk struct {
	Job *Job     `json:"job"`
	G   string   `json:"g"`
	Sk  []string `json:"sk,omitempty"`
}

func (q *JobQueue) active() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, j := range q.jobs {
		if j.Status == "running" || j.Status == "waiting" || j.Status == "queued" {
			n++
		}
	}
	return n
}

func (q *JobQueue) add(j *Job) {
	q.mu.Lock()
	j.Order = time.Now().UnixNano()
	q.jobs = append(q.jobs, j)
	// keep the last 200 finished jobs
	if len(q.jobs) > 300 {
		kept := []*Job{}
		fin := 0
		for i := len(q.jobs) - 1; i >= 0; i-- {
			jj := q.jobs[i]
			if jj.Finished > 0 {
				fin++
				if fin > 200 {
					continue
				}
			}
			kept = append([]*Job{jj}, kept...)
		}
		q.jobs = kept
	}
	q.mu.Unlock()
	q.saveNow()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *JobQueue) get(id string) *Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func (q *JobQueue) run() {
	running := map[string]bool{}
	var rmu sync.Mutex
	tick := time.NewTicker(5 * time.Second)
	for {
		select {
		case <-q.wake:
		case <-tick.C:
		}
		q.mu.Lock()
		cands := []*Job{}
		for _, j := range q.jobs {
			if j.Status == "queued" {
				cands = append(cands, j)
			}
		}
		sort.Slice(cands, func(i, k int) bool { return cands[i].Order < cands[k].Order })
		q.mu.Unlock()
		for _, j := range cands {
			rmu.Lock()
			if len(running) >= 2 || running[j.ID] {
				rmu.Unlock()
				break
			}
			running[j.ID] = true
			rmu.Unlock()
			go func(j *Job) {
				q.exec(j)
				rmu.Lock()
				delete(running, j.ID)
				rmu.Unlock()
				q.saveNow()
				select {
				case q.wake <- struct{}{}:
				default:
				}
			}(j)
		}
	}
}

func (j *Job) logf(f string, v ...any) {
	j.Log = append(j.Log, time.Now().Format("15:04:05 ")+fmt.Sprintf(f, v...))
	if len(j.Log) > 30 {
		j.Log = j.Log[len(j.Log)-30:]
	}
}

func (q *JobQueue) set(j *Job, f func()) {
	q.mu.Lock()
	f()
	q.mu.Unlock()
}

type jobItem struct {
	src  Loc
	rel  string
	size int64
	mod  int64
}

// exec runs one transfer job on this node.
func (q *JobQueue) exec(j *Job) {
	a := q.a
	q.set(j, func() {
		j.Status, j.Started, j.Error, j.Attention = "waiting", time.Now().Unix(), "", nil
		j.answer = make(chan [2]string, 1)
	})
	auth := func(target, method, p string) string { return j.Grant }
	finish := func(status, msg string) {
		q.set(j, func() {
			j.Status, j.Finished, j.Speed = status, time.Now().Unix(), 0
			if msg != "" {
				j.Error = msg
				j.logf("%s", msg)
			}
		})
		a.afterJob(j)
	}
	// the owner must still exist and hold the right; the grant proves the owner asked
	a.mu.Lock()
	as, u, err := a.verifyAssertion(j.Grant, "*", "*")
	a.mu.Unlock()
	if err != nil || as.U != j.Owner || !canSome(u, "files.transfer") {
		finish("failed", "the transfer's authorisation is no longer valid; start it again")
		return
	}
	gc := &Ctx{U: u, Name: as.U, Scope: as.Sc}
	if j.Mode == "website" {
		q.runWebsite(j, gc, auth, finish)
		return
	}
	// the owner must still be allowed to use every location, within the grant's scope
	for i, x := range append(append([]string{}, j.Src...), j.Dst) {
		l, err := parseLoc(x)
		if err != nil {
			finish("failed", "bad location "+x)
			return
		}
		if err := a.fsAuth(gc, l, i == len(j.Src) || j.Mode == "move"); err != nil {
			finish("failed", err.Error())
			return
		}
	}
	dst, err := parseLoc(j.Dst)
	if err != nil {
		finish("failed", "bad destination")
		return
	}
	srcs := []Loc{}
	for _, s := range j.Src {
		l, err := parseLoc(s)
		if err != nil {
			finish("failed", "bad source "+s)
			return
		}
		srcs = append(srcs, l)
	}
	// wake sleeping endpoints first
	need := map[string]bool{}
	for _, l := range append(srcs, dst) {
		if l.Kind == "n" && l.ID != a.node.NodeID {
			need[l.ID] = true
		}
	}
	for id := range need {
		a.mu.Lock()
		on := a.isOnline(id)
		n := decode[NodeRec](a.recGet("node", id))
		a.mu.Unlock()
		name := id
		if n != nil {
			name = n.Name
		}
		if on {
			continue
		}
		if !j.WakeDst {
			finish("failed", name+" is asleep and the job is not allowed to wake it")
			return
		}
		q.set(j, func() { j.Current = "Waking " + name; j.logf("waking %s", name) })
		if _, err := a.wakeNode(id); err == nil {
			a.trackWake(id, "a transfer ("+j.Name+")")
		}
		if !a.waitOnline(id, 3*time.Minute) {
			finish("failed", name+" did not wake up within 3 minutes")
			return
		}
		q.set(j, func() { j.Woken = append(j.Woken, id); j.logf("%s is awake", name) })
		time.Sleep(3 * time.Second)
	}
	a.hold(true)
	defer a.hold(false)
	// open stores
	stores := map[string]Store{}
	defer func() {
		for _, s := range stores {
			s.Close()
		}
	}()
	open := func(l Loc) (Store, error) {
		if s, ok := stores[l.Root()]; ok {
			return s, nil
		}
		s, err := a.openStore(l, auth)
		if err == nil {
			stores[l.Root()] = s
		}
		return s, err
	}
	dstStore, err := open(dst)
	if err != nil {
		finish("failed", "destination: "+err.Error())
		return
	}
	if j.Mode == "extract" {
		q.execExtract(j, open, srcs[0], dst, dstStore, finish)
		return
	}
	if j.Mode == "compress" {
		q.execCompress(j, open, srcs, dst, dstStore, finish)
		return
	}
	// check sources and build the file list
	q.set(j, func() { j.Current = "Counting the files…" })
	items := []jobItem{}
	var total int64
	for i := 0; i < len(srcs); i++ {
		l := srcs[i]
		if contains(j.Skip, l.String()) {
			continue
		}
		st, err := open(l)
		if err == nil {
			// a separate connection for listing, because some protocols cannot list during a transfer
			var e Entry
			e, err = st.Stat(l.Path)
			if err == nil {
				if e.Dir {
					walkStore(st, l, l.Base(), &items, &total, j.TopOnly)
				} else {
					items = append(items, jobItem{src: l, rel: l.Base(), size: e.Size, mod: e.Mod})
					total += e.Size
				}
				continue
			}
		}
		// path is gone: pause and ask
		q.set(j, func() {
			j.Status = "attention"
			j.Attention = &Attn{Msg: "Path not found: " + l.String() + " was in the job but is not there now.", Item: l.String(), Options: []string{"choose", "skip", "cancel"}}
			j.logf("paused: %s not found", l.String())
		})
		a.raiseFor([]string{j.Owner}, "transfer_attention", "", "Transfer needs attention", j.Name+": a source path is missing.", "warning")
		q.saveNow()
		ans := <-j.answer
		q.set(j, func() { j.Attention, j.Status = nil, "running" })
		switch ans[0] {
		case "skip":
			j.Skip = append(j.Skip, l.String())
		case "choose":
			if nl, err := parseLoc(ans[1]); err == nil && nl.Root() == l.Root() {
				srcs[i] = nl
				j.Src[i] = nl.String()
				i--
			}
		default:
			finish("canceled", "")
			return
		}
	}
	if total > 0 {
		if free, ok := a.freeAt(dst); ok && free < uint64(total) {
			q.set(j, func() {
				j.Status = "attention"
				j.Attention = &Attn{Msg: fmt.Sprintf("Not enough room at the destination: %s needed, %s free.", humanBytes(total), humanBytes(int64(free))), Options: []string{"retry", "cancel"}}
			})
			ans := <-j.answer
			if ans[0] != "retry" {
				finish("canceled", "")
				return
			}
			q.set(j, func() { j.Attention = nil })
		}
	}
	q.set(j, func() {
		j.Status, j.Total, j.Files, j.Current = "running", total, len(items), ""
		j.logf("%d files, %s", len(items), humanBytes(total))
	})
	var doneBefore int64
	for _, it := range items {
		if j.cancel {
			finish("canceled", "")
			return
		}
		for j.pause && !j.cancel {
			q.set(j, func() { j.Status, j.Speed = "paused", 0 })
			time.Sleep(time.Second)
		}
		q.set(j, func() { j.Status, j.Current = "running", it.rel })
		srcStore, err := open(it.src)
		if err != nil {
			finish("failed", err.Error())
			return
		}
		dl := dst.Join(it.rel)
		skipped, err := q.copyOne(j, srcStore, it, dstStore, dl, doneBefore)
		doneBefore += it.size
		if err != nil {
			if j.cancel {
				finish("canceled", "")
				return
			}
			finish("failed", it.rel+": "+err.Error())
			return
		}
		q.set(j, func() {
			j.Done = doneBefore
			j.FilesDone++
			if skipped {
				j.Skipped++
			}
		})
		if j.Mode == "move" && !skipped {
			srcStore.Remove(it.src.Path)
		}
	}
	if j.Mode == "move" {
		for _, l := range srcs {
			if st, err := open(l); err == nil {
				if e, err := st.Stat(l.Path); err == nil && e.Dir {
					removeEmptyDirs(st, l.Path)
				}
			}
		}
	}
	indexDirty.Store(true)
	finish("done", "")
}

func walkStore(st Store, l Loc, rel string, items *[]jobItem, total *int64, topOnly bool) {
	ents, err := st.List(l.Path)
	if err != nil {
		return
	}
	for _, e := range ents {
		cl := l.Join(e.Name)
		if e.Dir {
			if !topOnly {
				walkStore(st, cl, rel+"/"+e.Name, items, total, false)
			}
		} else if !strings.HasSuffix(e.Name, ".atpart") {
			*items = append(*items, jobItem{src: cl, rel: rel + "/" + e.Name, size: e.Size, mod: e.Mod})
			*total += e.Size
		}
	}
}

func removeEmptyDirs(st Store, p string) bool {
	ents, err := st.List(p)
	if err != nil {
		return false
	}
	empty := true
	for _, e := range ents {
		if !e.Dir || !removeEmptyDirs(st, cleanRel(p+"/"+e.Name)) {
			empty = false
		}
	}
	if empty {
		st.Remove(p)
	}
	return empty
}

// copyOne copies a file with resume, conflict handling and an optional hash check.
func (q *JobQueue) copyOne(j *Job, src Store, it jobItem, dst Store, dl Loc, before int64) (bool, error) {
	final := dl.Path
	if e, err := dst.Stat(final); err == nil && !e.Dir {
		switch j.Conflict {
		case "overwrite":
		case "keepboth":
			ext := path.Ext(final)
			stem := strings.TrimSuffix(final, ext)
			for n := 1; n < 1000; n++ {
				cand := fmt.Sprintf("%s (%d)%s", stem, n, ext)
				if _, err := dst.Stat(cand); err != nil {
					final = cand
					break
				}
			}
		case "newer":
			if e.Mod >= it.mod {
				return true, nil
			}
		default: // skip; sync skips identical files
			if j.Mode != "sync" || (e.Size == it.size && e.Mod >= it.mod) {
				return true, nil
			}
		}
	}
	part := final + ".atpart"
	var off int64
	h := sha256.New()
	if pe, err := dst.Stat(part); err == nil && pe.Size > 0 && pe.Size < it.size {
		if ok := samePrefix(src, it.src.Path, dst, part, pe.Size, h); ok {
			off = pe.Size
			q.set(j, func() { j.Resumed = true; j.logf("resuming %s from %s", it.rel, humanBytes(off)) })
		} else {
			h.Reset()
		}
	}
	r, err := src.Open(it.src.Path, off)
	if err != nil {
		return false, err
	}
	defer r.Close()
	w, err := dst.Create(part, off)
	if errors.Is(err, errNoAppend) {
		off = 0
		h.Reset()
		r.Close()
		if r, err = src.Open(it.src.Path, 0); err != nil {
			return false, err
		}
		w, err = dst.Create(part, 0)
	}
	if err != nil {
		return false, err
	}
	buf := make([]byte, 1<<20)
	done := off
	lastT, lastB := time.Now(), done
	for {
		if j.cancel {
			w.Close()
			return false, errors.New("canceled")
		}
		for j.pause && !j.cancel {
			q.set(j, func() { j.Status, j.Speed = "paused", 0 })
			time.Sleep(500 * time.Millisecond)
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			q.limit(j, n)
			if _, werr := w.Write(buf[:n]); werr != nil {
				w.Close()
				return false, werr
			}
			h.Write(buf[:n])
			done += int64(n)
			if dt := time.Since(lastT); dt > time.Second {
				sp := float64(done-lastB) / dt.Seconds()
				q.set(j, func() { j.Status, j.Done, j.Speed = "running", before+done, sp })
				lastT, lastB = time.Now(), done
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			w.Close()
			return false, rerr
		}
	}
	if err := w.Close(); err != nil {
		return false, err
	}
	if j.Verify {
		// 0.7.0: the device holding the copy reads it back itself and sends only the hash;
		// before, the whole file came back over the network, so a large file sat at 100%
		// for as long as the copy itself had taken
		q.set(j, func() { j.Current, j.Phase, j.Speed = it.rel, "verifying", 0 })
		var sum []byte
		if hs, ok := dst.(Hasher); ok {
			sum, err = hs.Hash(part)
		}
		if sum == nil {
			vr, err := dst.Open(part, 0)
			if err != nil {
				return false, err
			}
			vh := sha256.New()
			_, cerr := io.CopyBuffer(vh, vr, buf)
			vr.Close()
			if cerr != nil {
				return false, cerr
			}
			sum = vh.Sum(nil)
		}
		q.set(j, func() { j.Phase = "" })
		if !bytes.Equal(sum, h.Sum(nil)) {
			dst.Remove(part)
			return false, errors.New("the copy does not match the original (hash check failed); it was removed")
		}
	}
	if _, err := dst.Stat(final); err == nil {
		dst.Remove(final)
	}
	if err := dst.Rename(part, final); err != nil {
		return false, err
	}
	return false, nil
}

// samePrefix checks the last chunk of the partial file against the source and
// feeds the partial file through the hash, so the final check still covers it.
func samePrefix(src Store, sp string, dst Store, dp string, size int64, h hash.Hash) bool {
	const tail = 1 << 20
	start := size - tail
	if start < 0 {
		start = 0
	}
	sr, err := src.Open(sp, start)
	if err != nil {
		return false
	}
	a := make([]byte, size-start)
	_, err = io.ReadFull(sr, a)
	sr.Close()
	if err != nil {
		return false
	}
	dr, err := dst.Open(dp, 0)
	if err != nil {
		return false
	}
	defer dr.Close()
	if _, err := io.CopyN(h, dr, start); err != nil {
		return false
	}
	b := make([]byte, size-start)
	if _, err := io.ReadFull(dr, b); err != nil {
		return false
	}
	h.Write(b)
	return bytes.Equal(a, b)
}

// ---------- bandwidth ----------

type limiter struct {
	mu    sync.Mutex
	start time.Time
	n     int64
}

func (l *limiter) wait(kbps int, n int) {
	if kbps <= 0 {
		return
	}
	l.mu.Lock()
	if l.start.IsZero() || time.Since(l.start) > 2*time.Second {
		l.start, l.n = time.Now(), 0
	}
	l.n += int64(n)
	want := time.Duration(float64(l.n) / float64(kbps*1024) * float64(time.Second))
	el := time.Since(l.start)
	l.mu.Unlock()
	if want > el {
		time.Sleep(want - el)
	}
}

var jobLimiters sync.Map

func (q *JobQueue) limit(j *Job, n int) {
	if j.BwKB > 0 {
		v, _ := jobLimiters.LoadOrStore(j.ID, &limiter{})
		v.(*limiter).wait(j.BwKB, n)
	}
	q.a.mu.Lock()
	g := q.a.node.BwLimitKB
	q.a.mu.Unlock()
	q.bw.wait(g, n)
}

func (a *App) freeAt(l Loc) (uint64, bool) {
	if l.Kind != "n" || l.ID != a.node.NodeID {
		return 0, false
	}
	a.mu.Lock()
	base := ""
	for _, f := range a.node.Folders {
		if f.Name == l.Folder {
			base = f.Path
		}
	}
	a.mu.Unlock()
	if base == "" {
		return 0, false
	}
	return diskFree(base)
}

func humanBytes(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB", "TB"} {
		if f < 1024 || u == "TB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1024
	}
	return ""
}

// afterJob: notify the owner and put woken devices back to sleep.
func (a *App) afterJob(j *Job) {
	jobLimiters.Delete(j.ID)
	switch j.Status {
	case "done":
		a.raiseFor([]string{j.Owner}, "transfer_done", "", "Transfer finished", fmt.Sprintf("%s: %d files, %s.", j.Name, j.FilesDone, humanBytes(j.Total)), "info")
	case "failed":
		a.raiseFor([]string{j.Owner}, "transfer_failed", "", "Transfer failed", j.Name+": "+j.Error, "warning")
	}
	if j.SleepAfter && len(j.Woken) > 0 && j.Status == "done" {
		for _, id := range j.Woken {
			// only if no other job still needs it
			busy := false
			a.jobs.mu.Lock()
			for _, o := range a.jobs.jobs {
				if o != j && (o.Status == "running" || o.Status == "queued") && strings.Contains(strings.Join(append(o.Src, o.Dst), " "), "n/"+id+"/") {
					busy = true
				}
			}
			a.jobs.mu.Unlock()
			if busy {
				continue
			}
			b, _ := json.Marshal(map[string]any{"action": "sleep", "delay": 30})
			if resp, err := a.peerDo(id, "POST", "/api/power", bytes.NewReader(b), j.Grant, 20*time.Second); err == nil {
				resp.Body.Close()
				j.logf("put %s back to sleep", id)
			}
		}
	}
}

// ---------- creating jobs ----------

func (a *App) makeGrant(c *Ctx, spec JobSpec, days int, bind string) (string, error) {
	if c.Sess == nil || c.Sess.Priv == nil {
		return "", errors.New("sign in again on this device to start transfers")
	}
	sc := []string{"fs:" + spec.Dst}
	nodes := map[string]bool{}
	for _, s := range append(append([]string{}, spec.Src...), spec.Dst) {
		sc = append(sc, "fs:"+s)
		if l, err := parseLoc(s); err == nil && l.Kind == "n" {
			nodes[l.ID] = true
		}
	}
	for n := range nodes {
		sc = append(sc, "power:"+n)
	}
	return signAssertion(c.Sess.Priv, assertion{U: c.Name, N: "*", E: time.Now().AddDate(0, 0, days).Unix(), M: "*", P: "*", D: c.Dev, J: bind, Sc: sc}), nil
}

func validSpec(s *JobSpec) error {
	if len(s.Src) == 0 || s.Dst == "" {
		return errors.New("choose what to copy and where")
	}
	if s.Mode == "website" {
		u, err := url.Parse(strings.TrimSpace(s.Src[0]))
		if len(s.Src) != 1 || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("enter the website's address, starting with https:// or http://")
		}
		if _, err := parseLoc(s.Dst); err != nil {
			return err
		}
		if s.Name == "" {
			s.Name = "Website " + u.Host
		}
		if s.Depth == nil {
			d := 3
			s.Depth = &d
		}
		if s.MaxPages == 0 {
			s.MaxPages = 500
		}
		if s.MaxMB == 0 {
			s.MaxMB = 4096
		}
		s.Conflict = "overwrite"
		return nil
	}
	for _, x := range append(append([]string{}, s.Src...), s.Dst) {
		if _, err := parseLoc(x); err != nil {
			return err
		}
	}
	if s.Mode == "" {
		s.Mode = "copy"
	}
	if s.Mode == "extract" {
		if len(s.Src) != 1 {
			return errors.New("extract one archive at a time")
		}
		if l, _ := parseLoc(s.Src[0]); arcKind(l.Path) == "" {
			return errors.New("not an archive Action Tunnel can open")
		}
		if s.Name == "" {
			l, _ := parseLoc(s.Src[0])
			s.Name = "Extract " + l.Base()
		}
	}
	if s.Mode == "compress" { // Dst is the archive file to make (0.7.0)
		f, ok := arcFormats[s.Format]
		if !ok {
			return errors.New("choose the archive's format")
		}
		l, _ := parseLoc(s.Dst)
		if l.Path == "" || !strings.HasSuffix(strings.ToLower(l.Path), f.ext) {
			return errors.New("the archive's name must end in " + f.ext)
		}
		r0, _ := parseLoc(s.Src[0])
		for _, x := range s.Src[1:] {
			if l2, _ := parseLoc(x); l2.Kind != r0.Kind || l2.ID != r0.ID {
				return errors.New("pack files from one device at a time")
			}
		}
		if s.Name == "" {
			s.Name = "Pack " + l.Base()
		}
		if s.Conflict == "" {
			s.Conflict = "keepboth"
		}
	} else if s.Mode != "copy" && s.Mode != "move" && s.Mode != "sync" && s.Mode != "extract" && s.Mode != "website" {
		return errors.New("unknown transfer mode")
	}
	if s.Conflict == "" {
		s.Conflict = "skip"
	}
	if s.Name == "" {
		l, _ := parseLoc(s.Src[0])
		s.Name = l.Base()
		if len(s.Src) > 1 {
			s.Name += fmt.Sprintf(" + %d more", len(s.Src)-1)
		}
	}
	return nil
}

// chooseExec picks the node that moves the bytes: one that holds an endpoint and is awake.
func (a *App) chooseExec(s JobSpec) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	self := a.node.NodeID
	// a website is downloaded by the Cluster Master (0.7.0) unless the job says which device
	if s.Mode == "website" {
		if r := a.roleHolder("websites"); r != "" && (r == self || a.isOnline(r)) {
			return r
		}
		return self
	}
	// extracting: the device that holds the archive reads it and sends the files (0.6.6);
	// packing: the device that holds the files makes the archive (0.7.0)
	if s.Mode == "extract" || s.Mode == "compress" {
		if l, err := parseLoc(s.Src[0]); err == nil && l.Kind == "n" && (l.ID == self || a.isOnline(l.ID)) {
			return l.ID
		}
	}
	ids := []string{}
	for _, x := range append(append([]string{}, s.Src...), s.Dst) {
		if l, err := parseLoc(x); err == nil && l.Kind == "n" {
			if l.ID == self {
				return self
			}
			ids = append(ids, l.ID)
		}
	}
	if a.node.Kind == "agent" {
		return self // the always-on agent can wait for sleeping PCs
	}
	for _, id := range ids {
		if a.isOnline(id) {
			return id
		}
	}
	return self
}

// startJob creates a job on the right node. grant authorises it on every endpoint.
func (a *App) startJob(spec JobSpec, owner, grant, source string) (*Job, error) {
	if err := validSpec(&spec); err != nil {
		return nil, err
	}
	exec := spec.Exec
	if exec == "" {
		exec = a.chooseExec(spec)
	}
	a.mu.Lock()
	self, selfName := a.node.NodeID, a.node.Name
	a.mu.Unlock()
	id := "j-" + randHex(6)
	if exec != self {
		// the job's ID is chosen here (0.7.0): when the answer is lost (a slow or busy device
		// past the time limit) the job may still have been created there; running it here as
		// well made two copies of one transfer, one of them stuck at "0 B of 0 B"
		b, _ := json.Marshal(map[string]any{"spec": spec, "owner": owner, "grant": grant, "source": source, "id": id})
		resp, err := a.peerDo(exec, "POST", "/api/peer/jobcreate", bytes.NewReader(b), "", 20*time.Second)
		if err != nil {
			if j := a.peerJob(exec, id); j != nil {
				return j, nil
			}
			// that node went away: run it here instead
			exec = self
		} else {
			defer resp.Body.Close()
			var j Job
			if resp.StatusCode != 200 {
				var e struct{ Error string }
				json.NewDecoder(resp.Body).Decode(&e)
				return nil, errors.New(e.Error)
			}
			json.NewDecoder(resp.Body).Decode(&j)
			return &j, nil
		}
	}
	j := &Job{ID: id, JobSpec: spec, Owner: owner, Grant: grant, Status: "queued", Created: time.Now().Unix(), Source: source, Node: self, NodeName: selfName}
	a.jobs.add(j)
	return a.jobs.snapshot(j), nil
}

// peerJob asks a device for one of its jobs by ID (nil when it does not have it or does not answer).
func (a *App) peerJob(node, id string) *Job {
	resp, err := a.peerDo(node, "GET", "/api/peer/jobs", nil, "", 8*time.Second)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var out struct{ Jobs []*Job }
	json.NewDecoder(resp.Body).Decode(&out)
	for _, j := range out.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

var jobIDRe = regexp.MustCompile(`^j-[0-9a-f]{12}$`)

// snapshot copies a job under the queue lock, for answers sent while it runs.
func (q *JobQueue) snapshot(j *Job) *Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	cp := *j
	cp.Log = append([]string{}, j.Log...)
	return &cp
}

func (a *App) hPeerJobCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Spec   JobSpec
		Owner  string
		Grant  string
		Source string
		ID     string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.ID != "" && jobIDRe.MatchString(in.ID) {
		if old := a.jobs.get(in.ID); old != nil { // asked again after a lost answer
			writeJSON(w, 200, a.jobs.snapshot(old))
			return
		}
	} else {
		in.ID = "j-" + randHex(6)
	}
	a.mu.Lock()
	as, _, err := a.verifyAssertion(in.Grant, "*", "*")
	a.mu.Unlock()
	if err != nil || as.U != in.Owner {
		fail(w, 403, "the transfer's authorisation is not valid")
		return
	}
	plocs := append(append([]string{}, in.Spec.Src...), in.Spec.Dst)
	if in.Spec.Mode == "website" {
		plocs = []string{in.Spec.Dst}
	}
	for _, x := range plocs {
		l, err := parseLoc(x)
		if err != nil || !scopeCovers(as.Sc, l) {
			fail(w, 403, "the transfer's authorisation does not cover "+x)
			return
		}
	}
	in.Spec.Exec = ""
	a.mu.Lock()
	self, selfName := a.node.NodeID, a.node.Name
	a.mu.Unlock()
	if err := validSpec(&in.Spec); err != nil {
		fail(w, 400, err.Error())
		return
	}
	j := &Job{ID: in.ID, JobSpec: in.Spec, Owner: in.Owner, Grant: in.Grant, Status: "queued", Created: time.Now().Unix(), Source: in.Source, Node: self, NodeName: selfName}
	a.jobs.add(j)
	writeJSON(w, 200, a.jobs.snapshot(j))
}

func (a *App) hJobCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var spec JobSpec
	if !readJSON(w, r, &spec) {
		return
	}
	if err := validSpec(&spec); err != nil {
		fail(w, 400, err.Error())
		return
	}
	locs := append(append([]string{}, spec.Src...), spec.Dst)
	if spec.Mode == "website" { // only the destination is a location
		locs = []string{spec.Dst}
	}
	for i, x := range locs {
		l, _ := parseLoc(x)
		if err := a.fsAuth(c, l, i == len(locs)-1 || spec.Mode == "move"); err != nil {
			fail(w, 403, err.Error())
			return
		}
	}
	grant, err := a.makeGrant(c, spec, 30, "job")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	j, err := a.startJob(spec, c.Name, grant, "user")
	a.auditLog(c, "transfer.start", fmt.Sprintf("%s → %s", strings.Join(spec.Src, ", "), spec.Dst), err == nil)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, j)
}

func (a *App) jobView(c *Ctx) []*Job {
	a.jobs.mu.Lock()
	defer a.jobs.mu.Unlock()
	out := []*Job{}
	for _, j := range a.jobs.jobs {
		if c == nil || j.Owner == c.Name || c.U.Master || c.U.can("users.manage", "*") {
			cp := *j
			cp.Log = append([]string{}, j.Log...)
			out = append(out, &cp)
		}
	}
	return out
}

func (a *App) hPeerJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"jobs": a.jobView(nil)})
}

// allJobs: this device's transfers and every online peer's, asked at the same time
// (0.6.2: one after the other, a slow device made the Transfers list miss the
// phone's timeout and stay empty while the activity indicator showed a transfer).
func (a *App) allJobs(c *Ctx, timeout time.Duration) []*Job {
	all := a.jobView(c)
	peers := a.onlinePeers()
	res := make([][]*Job, len(peers))
	var wg sync.WaitGroup
	for i, id := range peers {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			resp, err := a.peerDo(id, "GET", "/api/peer/jobs", nil, "", timeout)
			if err != nil {
				return
			}
			var out struct{ Jobs []*Job }
			json.NewDecoder(resp.Body).Decode(&out)
			resp.Body.Close()
			res[i] = out.Jobs
		}(i, id)
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, j := range all {
		seen[j.ID] = true
	}
	for _, l := range res {
		for _, j := range l {
			if seen[j.ID] {
				continue
			}
			if j.Owner == c.Name || c.U.Master || c.U.can("users.manage", "*") {
				seen[j.ID] = true
				all = append(all, j)
			}
		}
	}
	return all
}

func (a *App) hJobs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	all := a.jobView(c)
	if r.URL.Query().Get("local") != "1" {
		all = a.allJobs(c, 5*time.Second)
	}
	sort.Slice(all, func(i, k int) bool {
		ai, ak := all[i].Finished == 0, all[k].Finished == 0
		if ai != ak {
			return ai
		}
		if ai {
			return all[i].Order < all[k].Order
		}
		return all[i].Finished > all[k].Finished
	})
	writeJSON(w, 200, map[string]any{"jobs": all})
}

func (a *App) hJobAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var in struct{ ID, Node, Action, Path string }
	if json.Unmarshal(body, &in) != nil {
		fail(w, 400, "bad request")
		return
	}
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	if in.Node != "" && in.Node != self {
		if c.Proxied {
			fail(w, 400, "not here")
			return
		}
		as, err := a.userAssert(c, in.Node, "POST", "/api/jobs/action")
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		resp, err := a.peerDo(in.Node, "POST", "/api/jobs/action", bytes.NewReader(body), as, 20*time.Second)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
		return
	}
	j := a.jobs.get(in.ID)
	if j == nil {
		fail(w, 404, "job not found")
		return
	}
	if j.Owner != c.Name && !c.U.Master && !c.U.can("users.manage", "*") {
		fail(w, 403, "this is someone else's transfer")
		return
	}
	q := a.jobs
	switch in.Action {
	case "pause":
		q.set(j, func() { j.pause = true; j.Status = "paused" })
	case "resume":
		q.set(j, func() {
			j.pause = false
			if j.Status == "paused" && j.Started == 0 {
				j.Status = "queued"
			} else if j.Status == "paused" {
				j.Status = "running"
			}
		})
	case "cancel":
		q.set(j, func() {
			j.cancel = true
			if j.Status == "queued" || j.Status == "paused" && j.Started == 0 {
				j.Status, j.Finished = "canceled", time.Now().Unix()
			}
		})
		if j.answer != nil && j.Status == "attention" {
			select {
			case j.answer <- [2]string{"cancel", ""}:
			default:
			}
		}
	case "skip", "choose", "retry":
		if j.Status != "attention" || j.answer == nil {
			fail(w, 400, "the job is not waiting for an answer")
			return
		}
		select {
		case j.answer <- [2]string{in.Action, in.Path}:
		default:
			fail(w, 409, "the job already has an answer")
			return
		}
	case "rerun":
		if j.Finished == 0 {
			fail(w, 400, "the job is still running")
			return
		}
		q.set(j, func() {
			j.Status, j.Finished, j.Started, j.Error, j.cancel, j.pause, j.Done, j.FilesDone, j.Skipped = "queued", 0, 0, "", false, false, 0, 0, 0
		})
		select {
		case q.wake <- struct{}{}:
		default:
		}
	case "remove":
		if j.Finished == 0 {
			fail(w, 400, "cancel the job first")
			return
		}
		q.mu.Lock()
		kept := []*Job{}
		for _, x := range q.jobs {
			if x != j {
				kept = append(kept, x)
			}
		}
		q.jobs = kept
		q.mu.Unlock()
	case "up", "down":
		q.mu.Lock()
		qs := []*Job{}
		for _, x := range q.jobs {
			if x.Status == "queued" {
				qs = append(qs, x)
			}
		}
		sort.Slice(qs, func(i, k int) bool { return qs[i].Order < qs[k].Order })
		for i, x := range qs {
			if x == j {
				k := i - 1
				if in.Action == "down" {
					k = i + 1
				}
				if k >= 0 && k < len(qs) {
					qs[i].Order, qs[k].Order = qs[k].Order, qs[i].Order
				}
				break
			}
		}
		q.mu.Unlock()
	default:
		fail(w, 400, "unknown action")
		return
	}
	q.saveNow()
	a.auditLog(c, "transfer."+in.Action, j.Name, true)
	okJSON(w)
}

// ---------- saved jobs ----------

type SavedJobRec struct {
	JobSpec
	Owner string `json:"owner"`
	Grant string `json:"grant"`
}

func (a *App) hSavedJobs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, rr := range a.recList("savedjob") {
		if s := decode[SavedJobRec](rr); s != nil && (s.Owner == c.Name || c.U.Master) {
			out = append(out, map[string]any{"id": rr.ID, "spec": s.JobSpec, "owner": s.Owner})
		}
	}
	writeJSON(w, 200, map[string]any{"jobs": out})
}

func (a *App) hSavedJobSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID string
		JobSpec
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := validSpec(&in.JobSpec); err != nil {
		fail(w, 400, err.Error())
		return
	}
	for _, x := range append(append([]string{}, in.Src...), in.Dst) {
		l, _ := parseLoc(x)
		if err := a.fsAuth(c, l, x == in.Dst); err != nil {
			fail(w, 403, err.Error())
			return
		}
	}
	if in.ID == "" {
		in.ID = "sj-" + randHex(6)
	}
	grant, err := a.makeGrant(c, in.JobSpec, 365, "savedjob:"+in.ID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	err = a.sput(c, "savedjob", in.ID, SavedJobRec{JobSpec: in.JobSpec, Owner: c.Name, Grant: grant}, false)
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": in.ID})
}

func (a *App) hSavedJobDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rr := a.recGet("savedjob", r.URL.Query().Get("id"))
	if s := decode[SavedJobRec](rr); s != nil && (s.Owner == c.Name || c.U.Master) {
		if err := a.sput(c, "savedjob", rr.ID, struct{}{}, true); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	okJSON(w)
}

func (a *App) runSaved(id, source string) (*Job, error) {
	a.mu.Lock()
	s := decode[SavedJobRec](a.recGet("savedjob", id))
	a.mu.Unlock()
	if s == nil {
		return nil, errors.New("saved job not found")
	}
	return a.startJob(s.JobSpec, s.Owner, s.Grant, source)
}

func (a *App) hSavedJobRun(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	j, err := a.runSaved(in.ID, "user")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, j)
}

func hexHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

var _ = os.Getpid
var _ = http.StatusOK
