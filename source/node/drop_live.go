package main

// File Drop live activity (0.9.8).
//
// Two jobs:
//  1. A File Drop transfer (a guest sending files in, or a guest downloading shared content)
//     shows up in the same Transfers button, dock and window as a normal file transfer.
//  2. A zero-account tunnel is kept open for a few minutes after the last guest request of a
//     job or share. Before this the Cloudflare tunnel was closed the moment the last chunk of
//     an upload arrived (the job was "completed", so no job "needed" it): the guest page's last
//     answers (the chunk's reply and /api/drop/complete) never arrived and it reported a failed
//     upload although every byte was saved. The same happened to a single-use share: its use
//     was spent when the page opened, so the next reconcile closed the tunnel mid-download.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	dropTunnelGrace         = 5 * time.Minute         // safety net if a guest closes the tab without the done handshake
	dropBusyStale           = 10 * time.Minute        // a download with no bytes for this long no longer holds a tunnel
	dropHandshakeFlushDelay = 1500 * time.Millisecond // let the done-handshake HTTP 200 flush before tearing down the tunnel
	dropLiveShowFor         = 20 * time.Second        // a send shows as running this long after its last bytes
	dropLiveForgetAt        = 30 * time.Minute
)

type dropLiveEnt struct {
	Key      string
	Kind     string // send (share download) or recv (guest upload)
	RefID    string // share or job id
	Title    string
	Provider string
	Current  string
	Files    int
	Total    int64
	Sizes    map[string]int64
	Got      map[string]int64      // send: bytes of each file covered so far (not the furthest one)
	Spans    map[string][]dropSpan // send: which parts of each file went out
	Hold     time.Time             // keep the tunnel until then: waiting for late bytes or a retry
	Busy     int
	Closed   bool
	Last     time.Time
	Speed    float64
	spAt     time.Time
	spBytes  int64
}

var dropLive = struct {
	sync.Mutex
	m map[string]*dropLiveEnt
}{m: map[string]*dropLiveEnt{}}

func (e *dropLiveEnt) done() int64 {
	var n int64
	for id, v := range e.Got {
		if s, ok := e.Sizes[id]; ok && v > s {
			v = s
		}
		n += v
	}
	return n
}

func (e *dropLiveEnt) filesDone() int {
	n := 0
	for id, s := range e.Sizes {
		if e.Got[id] >= s {
			n++
		}
	}
	return n
}

// dropLiveTouch notes guest activity on a job or share (keeps its tunnel open).
func dropLiveTouch(key, kind, refID, provider string) {
	dropLive.Lock()
	defer dropLive.Unlock()
	e := dropLive.m[key]
	if e == nil {
		e = &dropLiveEnt{Key: key, Kind: kind, RefID: refID, Sizes: map[string]int64{}, Got: map[string]int64{}}
		dropLive.m[key] = e
	}
	if provider != "" {
		e.Provider = provider
	}
	e.Last = time.Now()
	for k, v := range dropLive.m {
		if v.Busy == 0 && time.Since(v.Last) > dropLiveForgetAt {
			delete(dropLive.m, k)
		}
	}
}

// dropSpan is a part of a file, [From, To).
type dropSpan struct{ From, To int64 }

// dropSpanAdd merges [from, to) into the sorted, separate spans and says how much they cover.
func dropSpanAdd(spans []dropSpan, from, to int64) ([]dropSpan, int64) {
	if to > from {
		spans = append(spans, dropSpan{from, to})
		sort.Slice(spans, func(i, k int) bool { return spans[i].From < spans[k].From })
	}
	out := spans[:0]
	var total int64
	for _, sp := range spans {
		if n := len(out); n > 0 && sp.From <= out[n-1].To {
			if sp.To > out[n-1].To {
				total += sp.To - out[n-1].To
				out[n-1].To = sp.To
			}
			continue
		}
		total += sp.To - sp.From
		out = append(out, sp)
	}
	return out, total
}

// dropLiveSend records the part [from, to) of a shared file sent to a guest (plain offsets).
// A file counts as sent only when every part of it went out: a resumed or parallel download
// that fetched the end first is not finished.
func dropLiveSend(key, fileID, name string, from, to int64) {
	dropLive.Lock()
	defer dropLive.Unlock()
	e := dropLive.m[key]
	if e == nil {
		return
	}
	now := time.Now()
	before := e.done()
	if e.Spans == nil {
		e.Spans = map[string][]dropSpan{}
	}
	e.Spans[fileID], e.Got[fileID] = dropSpanAdd(e.Spans[fileID], from, to)
	e.Current = name
	e.Last = now
	e.spBytes += e.done() - before
	if e.spAt.IsZero() {
		e.spAt = now
	} else if dt := now.Sub(e.spAt).Seconds(); dt >= 1 {
		inst := float64(e.spBytes) / dt
		if e.Speed == 0 {
			e.Speed = inst
		} else {
			e.Speed = e.Speed*0.6 + inst*0.4
		}
		e.spAt, e.spBytes = now, 0
	}
}

func dropLiveBusy(key string, d int) {
	dropLive.Lock()
	if e := dropLive.m[key]; e != nil {
		e.Busy += d
		if e.Busy < 0 {
			e.Busy = 0
		}
		e.Last = time.Now()
	}
	dropLive.Unlock()
}

// dropLiveHold keeps this session's tunnel open until then.
func dropLiveHold(key string, until time.Time) {
	dropLive.Lock()
	if e := dropLive.m[key]; e != nil {
		e.Hold = until
	}
	dropLive.Unlock()
}

// dropLiveClose ends the post-transfer tunnel grace hold for a live session immediately
// after the guest webpage confirms completion ("I'm done, can close job").
func dropLiveClose(key string) {
	dropLive.Lock()
	if e := dropLive.m[key]; e != nil {
		e.Closed = true
		if e.Busy == 0 {
			delete(dropLive.m, key)
		}
	}
	dropLive.Unlock()
}

// dropLiveCloseRef ends the post-transfer tunnel grace hold for every idle live session
// belonging to the given job or share.
func dropLiveCloseRef(kind, refID string) {
	dropLive.Lock()
	for k, e := range dropLive.m {
		if e.Kind == kind && e.RefID == refID {
			e.Closed = true
			if e.Busy == 0 {
				delete(dropLive.m, k)
			}
		}
	}
	dropLive.Unlock()
}

// dropLiveSendSnapshot returns the recorded bytes/rate/busy state for a share download
// session without refreshing Last (so polling does not hold the tunnel open).
func dropLiveSendSnapshot(key string) (got map[string]int64, speed float64, busy int, ok bool) {
	dropLive.Lock()
	defer dropLive.Unlock()
	e := dropLive.m[key]
	if e == nil {
		return nil, 0, 0, false
	}
	got = make(map[string]int64, len(e.Got))
	for id, v := range e.Got {
		got[id] = v
	}
	sp := e.Speed
	if time.Since(e.Last) > 5*time.Second {
		sp = 0
	}
	return got, sp, e.Busy, true
}

// dropLiveProviders: tunnels that had guest traffic in the last few minutes (or a download running).
func dropLiveProviders() map[string]bool {
	out := map[string]bool{}
	dropLive.Lock()
	for _, e := range dropLive.m {
		if e.Provider != "" && e.Provider != dropTunnelNone && ((e.Busy > 0 && time.Since(e.Last) < dropBusyStale) || (!e.Closed && (time.Since(e.Last) < dropTunnelGrace || time.Now().Before(e.Hold)))) {
			out[e.Provider] = true
		}
	}
	dropLive.Unlock()
	return out
}

// dropCountingWriter counts the bytes of a shared file as http.ServeContent sends them.
type dropCountingWriter struct {
	http.ResponseWriter
	key, fileID, name string
	off, n            int64
	code              int
	skip, started     bool
	lastAt            time.Time
}

func (cw *dropCountingWriter) WriteHeader(code int) {
	cw.code = code
	cw.ResponseWriter.WriteHeader(code)
}

// start reads from the reply where its bytes belong. An error page, or several ranges in one
// reply, is not counted.
func (cw *dropCountingWriter) start() {
	cw.started = true
	switch cw.code {
	case 0, http.StatusOK:
	case http.StatusPartialContent:
		var from int64
		if _, err := fmt.Sscanf(cw.Header().Get("Content-Range"), "bytes %d-", &from); err != nil {
			cw.skip = true
		}
		cw.off = from
	default:
		cw.skip = true
	}
}

func (cw *dropCountingWriter) Write(b []byte) (int, error) {
	if !cw.started {
		cw.start()
	}
	n, err := cw.ResponseWriter.Write(b)
	if !cw.skip {
		cw.n += int64(n)
		if time.Since(cw.lastAt) > 500*time.Millisecond {
			cw.lastAt = time.Now()
			dropLiveSend(cw.key, cw.fileID, cw.name, cw.off, cw.off+cw.n)
		}
	}
	return n, err
}

func (cw *dropCountingWriter) Flush() {
	if f, ok := cw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// dropActivityJobs lists the File Drop transfers running on this Cluster Master as Jobs, so the
// Transfers button, dock and window show them like any other transfer.
func (a *App) dropActivityJobs() []*Job {
	a.mu.Lock()
	self, selfName := a.node.NodeID, a.node.Name
	a.mu.Unlock()
	out := []*Job{}
	now := time.Now()
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	dropMu.Unlock()
	for _, j := range jobs {
		if j.Status != "transferring" || now.Unix()-j.UpdatedAt > dropStaleTransferSec {
			continue
		}
		fd, cur := 0, ""
		for _, f := range j.Files {
			if f.Status == "completed" {
				fd++
			} else if cur == "" && f.Status == "uploading" {
				cur = f.Name
			}
		}
		name := j.Title
		if name == "" {
			name = "File Drop"
		}
		out = append(out, &Job{
			ID:        "drop-recv-" + j.ID,
			JobSpec:   JobSpec{Name: "File Drop: receiving " + name, Mode: "filedrop"},
			Owner:     j.CreatedBy,
			Status:    "running",
			Total:     j.TotalBytes,
			Done:      j.ReceivedBytes,
			Files:     len(j.Files),
			FilesDone: fd,
			Speed:     float64(j.RateBps),
			Current:   cur,
			Created:   j.CreatedAt,
			Started:   j.CreatedAt,
			Order:     j.CreatedAt,
			Source:    "filedrop",
			Node:      self,
			NodeName:  selfName,
			Path:      "Receive" + dropViaText(j.TunnelProvider),
		})
	}
	dropLive.Lock()
	for _, e := range dropLive.m {
		if e.Kind != "send" || (e.Busy == 0 && now.Sub(e.Last) > dropLiveShowFor) {
			continue
		}
		d := e.done()
		if e.Total > 0 && d >= e.Total && e.Busy == 0 {
			continue
		}
		sp := e.Speed
		if now.Sub(e.Last) > 5*time.Second {
			sp = 0
		}
		name := e.Title
		if name == "" {
			name = "Shared content"
		}
		out = append(out, &Job{
			ID:        "drop-send-" + e.Key,
			JobSpec:   JobSpec{Name: "File Drop: sending " + name, Mode: "filedrop"},
			Status:    "running",
			Total:     e.Total,
			Done:      d,
			Files:     e.Files,
			FilesDone: e.filesDone(),
			Speed:     sp,
			Current:   e.Current,
			Started:   e.Last.Unix(),
			Order:     e.Last.Unix(),
			Source:    "filedrop",
			Node:      self,
			NodeName:  selfName,
			Path:      "Send" + dropViaText(e.Provider),
		})
	}
	dropLive.Unlock()
	sort.Slice(out, func(i, k int) bool { return out[i].Order < out[k].Order })
	return out
}

func dropViaText(p string) string {
	switch p {
	case dropTunnelCloudflare:
		return " via Cloudflare tunnel"
	case dropTunnelLocalhostRun:
		return " via localhost.run tunnel"
	}
	return " via direct link"
}

// GET /api/peer/dropactivity: the Cluster Master's File Drop transfers, for a device whose own
// web UI shows the Transfers button.
func (a *App) hPeerDropActivity(w http.ResponseWriter, r *http.Request) {
	if !a.isDropMaster() {
		writeJSON(w, 200, map[string]any{"jobs": []*Job{}})
		return
	}
	writeJSON(w, 200, map[string]any{"jobs": a.dropActivityJobs()})
}

// dropActivityFor: File Drop transfers this user may see (anyone who may use File Drop).
func (a *App) dropActivityFor(c *Ctx) []*Job {
	a.mu.Lock()
	in := a.inSite()
	master := a.relayHolder()
	self := a.node.NodeID
	a.mu.Unlock()
	if c == nil || c.U == nil {
		return nil
	}
	mid := master
	if mid == "" {
		mid = self
	}
	if !c.U.Master && !c.U.can("files.transfer", mid) && !c.U.can("files.transfer", "*") {
		return nil
	}
	if !in || master == "" || master == self {
		return a.dropActivityJobs()
	}
	resp, err := a.peerDo(master, "GET", "/api/peer/dropactivity", nil, "", 2*time.Second)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var out struct{ Jobs []*Job }
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil
	}
	return out.Jobs
}

// dropTunOf: the tunnel a job or share uses ("" = direct link; normalize alone maps "" to Cloudflare).
func dropTunOf(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if p := normalizeDropTunnelProvider(raw); p != dropTunnelNone {
		return p
	}
	return ""
}
