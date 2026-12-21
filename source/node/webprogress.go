package main

// ---------- How far a website backup is (1.0.3) ----------
//
// Before, bytes counted only once a file was finished and the total was always "what is done":
// 100% from the first file on, and a long video showed nothing and a speed near zero until it
// was there. Now bytes count as they arrive, and the total is an estimate: what is done, the
// rest of the files being downloaded (their size is known from the first answer), and the
// average size so far for what is still waiting (counted apart for stream pieces, videos and
// everything else).

import (
	"fmt"
	"io"
	"net/url"
	"path"
	"time"
)

type xferItem struct {
	name  string
	class string
	got   int64
	total int64 // -1: the server did not say
}

type classStat struct {
	waiting int
	files   int
	bytes   int64
}

// xferStats is guarded by mirror.mu.
type xferStats struct {
	live   int64 // bytes received, for the speed
	active []*xferItem
	class  map[string]*classStat
}

func (s *xferStats) of(class string) *classStat {
	if s.class == nil {
		s.class = map[string]*classStat{}
	}
	if s.class[class] == nil {
		s.class[class] = &classStat{}
	}
	return s.class[class]
}

// classOf is called with m.mu held.
func (m *mirror) classOf(u *url.URL) string {
	k := keyOf(u)
	if m.pieces[k] {
		return "piece"
	}
	if kind := videoKind(u); kind == "hls" || kind == "dash" { // a playlist is small; its pieces count
		return "other"
	}
	if _, ok := m.videoIdx[k]; ok || videoKind(u) == "file" {
		return "video"
	}
	return "other"
}

func (m *mirror) beginItem(u *url.URL) *xferItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	it := &xferItem{name: path.Base(u.Path), class: m.classOf(u), total: -1}
	if it.name == "/" || it.name == "." {
		it.name = u.Host
	}
	m.xfer.active = append(m.xfer.active, it)
	return it
}

// endItem takes a finished (or failed) download off the list; it may be called twice.
func (m *mirror) endItem(it *xferItem, saved int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.endItemLocked(it, saved)
}

func (m *mirror) endItemLocked(it *xferItem, saved int64) {
	for i, x := range m.xfer.active {
		if x == it {
			m.xfer.active = append(m.xfer.active[:i], m.xfer.active[i+1:]...)
			if saved > 0 {
				c := m.xfer.of(it.class)
				c.files++
				c.bytes += saved
			}
			return
		}
	}
}

// itemReader counts what a download has received.
type itemReader struct {
	m  *mirror
	it *xferItem
	r  io.Reader
}

func (r *itemReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.m.mu.Lock()
		r.it.got += int64(n)
		r.m.xfer.live += int64(n)
		r.m.mu.Unlock()
	}
	return n, err
}

type itemReadCloser struct {
	itemReader
	c io.Closer
}

func (r *itemReadCloser) Close() error { return r.c.Close() }

// progressLocked: bytes done, the total as far as it can be told, whether that total is an
// estimate, and the largest download under way. Called with m.mu held.
func (m *mirror) progressLocked() (done, total int64, est bool, big *xferItem) {
	done = m.bytes
	avg := func(class string) int64 {
		if c := m.xfer.of(class); c.files > 0 {
			return c.bytes / int64(c.files)
		}
		// none finished yet: one under way tells
		var n, sum int64
		for _, x := range m.xfer.active {
			if x.class == class && max(x.total, x.got) > 0 {
				n++
				sum += max(x.total, x.got)
			}
		}
		if n > 0 {
			return sum / n
		}
		return map[string]int64{"piece": 1 << 20, "other": 60 << 10}[class] // a video: not known
	}
	for _, x := range m.xfer.active {
		done += x.got
		switch {
		case x.total >= 0:
			total += max(0, x.total-x.got)
		default:
			est = true
			total += max(0, avg(x.class)-x.got)
		}
		if big == nil || max(x.total, x.got) > max(big.total, big.got) {
			big = x
		}
	}
	for class, c := range m.xfer.class {
		if c.waiting > 0 {
			est = true
			total += int64(c.waiting) * avg(class)
		}
	}
	total += done
	if m.maxBytes > 0 && total > m.maxBytes {
		total = max(m.maxBytes, done)
	}
	if total <= done && done > 0 { // still at work: not 100% yet
		total, est = done+done/99+1, true
	}
	return
}

// watchProgress keeps the job's numbers up to date until stop closes.
func (m *mirror) watchProgress(stop chan struct{}) {
	const window = 8 // seconds the speed is measured over
	t := time.NewTicker(time.Second)
	defer t.Stop()
	type sample struct {
		at   time.Time
		live int64
	}
	past := []sample{{time.Now(), 0}}
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		m.mu.Lock()
		done, total, est, big := m.progressLocked()
		live := m.xfer.live
		what := ""
		if big != nil && max(big.total, big.got) >= 5<<20 {
			what = fmt.Sprintf("%s (%s", big.name, humanBytes(big.got))
			if big.total > 0 {
				what += " of " + humanBytes(big.total)
			}
			what += ")"
		}
		m.mu.Unlock()
		now := time.Now()
		past = append(past, sample{now, live})
		if len(past) > window+1 {
			past = past[1:]
		}
		speed := float64(live-past[0].live) / now.Sub(past[0].at).Seconds()
		m.q.set(m.j, func() {
			select {
			case <-stop: // the job has its final numbers
				return
			default:
			}
			m.j.Done, m.j.Total, m.j.TotalEst, m.j.Speed = done, total, est, speed
			if what != "" && m.j.Status == "running" {
				m.j.Current = what
			}
		})
	}
}
