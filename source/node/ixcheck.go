package main

// ---------- finding what changed, when the index is looked at ----------
//
// Where the system gives no change notices (Linux), nothing is watched and nothing runs on
// a timer. A folder's date changes when an item in it is added, removed or renamed, so
// looking at a folder compares the dates saved below it with the disk and reads only what
// differs. A file that only grows in place is left to the daily read.

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// checkAgainAfter: a folder just checked is not checked again at once.
var checkAgainAfter = 5 * time.Second

// refresh starts a check of what is below rel where one is due, without waiting for it.
// The channel closes when it ends; nil: there is nothing to wait for. force: the person
// asked, or just changed something there.
func (t *liveTree) refresh(rel string, force bool) <-chan struct{} {
	if t.watching.Load() {
		return nil
	}
	rel = cleanRel(rel)
	p := t.f.Name
	if rel != "" {
		p += "/" + rel
	}
	t.smu.Lock()
	defer t.smu.Unlock()
	if !force {
		if unfinished(t.runDone) && ixUnder(p, t.runPath) {
			return t.runDone
		}
		if !t.chkAt.IsZero() && time.Since(t.chkAt) < checkAgainAfter && ixUnder(p, t.chkPath) {
			return nil
		}
	}
	done := make(chan struct{})
	t.runDone, t.runPath = done, p
	go func() {
		defer close(done)
		t.check(rel)
	}()
	return done
}

// unfinished: there is a check, and it has not ended.
func unfinished(done <-chan struct{}) bool {
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

func (t *liveTree) stopped() bool {
	select {
	case <-t.stop:
		return true
	default:
		return false
	}
}

func (t *liveTree) check(rel string) {
	t.cmu.Lock()
	defer t.cmu.Unlock()
	p := t.f.Name
	if rel != "" {
		p += "/" + rel
	}
	if t.stopped() || !t.wmu.TryLock() {
		return // a full read is under way
	}
	defer t.wmu.Unlock()
	node := t.a.selfID()
	abs := func(p string) string {
		return filepath.Join(t.f.Path, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(p, t.f.Name), "/")))
	}
	// saved dates have whole seconds: what changed in the second of the last look, or
	// since, is read again
	from, started := t.chkFrom.Load()-1, time.Now()
	type folder struct {
		p string
		m int64
		h bool // measured as a whole
	}
	var dirs []folder // only for this check: the scan's callback must not read the index
	t.a.ix.scan(node, p, func(e IndexEntry) bool {
		if e.D {
			dirs = append(dirs, folder{e.P, e.M, e.H && e.P != t.f.Name})
		}
		return !t.stopped()
	})
	for _, d := range dirs {
		if t.stopped() {
			return
		}
		dir := abs(d.p)
		fi, err := os.Lstat(dir)
		if d.p == t.f.Name {
			fi, err = os.Stat(dir) // a published folder may itself be a link
		}
		if err != nil || !fi.IsDir() {
			continue // gone: the folder it was in shows that
		}
		if m := fi.ModTime().Unix(); m == d.m && m < from {
			continue
		}
		sub := strings.TrimPrefix(strings.TrimPrefix(d.p, t.f.Name), "/")
		if d.h {
			t.queue(sub)
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		saved := map[string]IndexEntry{}
		t.a.ix.children(node, d.p, func(name string, e IndexEntry) { saved[name] = e })
		add := func(name string) { t.queue(strings.TrimPrefix(sub+"/"+name, "/")) }
		for _, ent := range ents {
			old, had := saved[ent.Name()]
			delete(saved, ent.Name())
			switch {
			case !had || old.D != ent.IsDir():
				add(ent.Name())
			case !old.D:
				if i, err := ent.Info(); err == nil && (i.Size() != old.S || i.ModTime().Unix() != old.M) {
					add(ent.Name())
				}
			}
		}
		for name := range saved {
			add(name)
		}
		if sub != "" {
			t.queue(sub) // its own date
		}
	}
	t.applyLocked()
	t.smu.Lock()
	t.chkPath, t.chkAt = p, started
	t.smu.Unlock()
	if rel == "" {
		t.chkFrom.Store(started.Unix())
	}
}
