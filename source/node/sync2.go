package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// ---------- Delta sync (0.7.4) ----------
//
// Before 0.7.4 every device sent its whole record database to every other device every 30
// seconds, and got the whole database back, changed or not. Now two devices first compare
// one hash of every record's key and version (a few dozen bytes). Only when the hashes
// differ do they swap the list of versions, and then only the records the other side lacks
// or has older travel. A changed setting therefore moves as that one record, once.
//
// Devices on 0.7.3 or older do not know /api/peer/sync2 (404): they still get the full
// exchange, so a mixed cluster keeps working while it updates.

type recVer struct {
	V int64  `json:"v"`
	O string `json:"o"`
}

// newerThan: the record ordering merge() uses.
func (x recVer) newerThan(y recVer) bool { return x.V > y.V || (x.V == y.V && x.O > y.O) }

// digestLocked lists every record's version and a hash over the list. Caller holds a.mu.
func (a *App) digestLocked() (map[string]recVer, string) {
	m := make(map[string]recVer, len(a.db.Recs))
	keys := make([]string, 0, len(a.db.Recs))
	for k, r := range a.db.Recs {
		m[k] = recVer{r.Ver, r.Origin}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k + "\x00" + strconv.FormatInt(m[k].V, 10) + "\x00" + m[k].O + "\n"))
	}
	return m, hex.EncodeToString(h.Sum(nil))
}

// recsNewerLocked: records here that the other side lacks or has older. Caller holds a.mu.
func (a *App) recsNewerLocked(theirs map[string]recVer) []*Record {
	out := []*Record{}
	for k, r := range a.db.Recs {
		if t, ok := theirs[k]; !ok || (recVer{r.Ver, r.Origin}).newerThan(t) {
			out = append(out, r)
		}
	}
	return out
}

// POST /api/peer/sync2
//
//	{"hash": h}                    -> {"same": true} or {"have": digest}
//	{"recs": [...], "have": digest} -> merges, answers {"recs": what the caller lacks}
func (a *App) hPeerSync2(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash string
		Have map[string]recVer
		Recs []*Record
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.syncMarkLocked(r.Header.Get("X-AT-From"), true, time.Now())
	if in.Have == nil {
		mine, h := a.digestLocked()
		if h == in.Hash {
			writeJSON(w, 200, map[string]any{"same": true})
			return
		}
		writeJSON(w, 200, map[string]any{"have": mine})
		return
	}
	if len(in.Recs) > 0 {
		a.mergeFrom(in.Recs, r.Header.Get("X-AT-From"))
	}
	writeJSON(w, 200, map[string]any{"recs": a.recsNewerLocked(in.Have)})
}

var syncStats struct {
	Same, Delta, Full int64
	BytesOut          int64
}

// Two devices that reach each other need only one of them to ask: the one with the lower
// id does the 30-second round. The other still asks when it has a change to send, when the
// first has been quiet (syncHeardFor), and every syncProveEvery to see that it can still
// reach it ("seen, but not answering").
const syncHeardFor, syncProveEvery = 45 * time.Second, 5 * time.Minute

type syncTimes struct{ heard, sent time.Time }

// syncMarkLocked records a sync with id: in = it asked us, out = we reached it. Caller holds a.mu.
func (a *App) syncMarkLocked(id string, in bool, now time.Time) {
	if a.syncAt == nil {
		a.syncAt = map[string]syncTimes{}
	}
	t := a.syncAt[id]
	if in {
		t.heard = now
	} else {
		t.sent = now
	}
	a.syncAt[id] = t
}

// peerSyncsUsLocked: this round with id can be left to id. Caller holds a.mu.
func (a *App) peerSyncsUsLocked(id string, now time.Time) bool {
	t := a.syncAt[id]
	_, unreached := a.unreach[id]
	return a.node.NodeID > id && !unreached && now.Sub(t.heard) < syncHeardFor && now.Sub(t.sent) < syncProveEvery
}

// syncPeer brings one peer and this device level: a hash, then (only if needed) the
// difference. Falls back to the full exchange for older devices.
func (a *App) syncPeer(id string) {
	a.mu.Lock()
	_, h := a.digestLocked()
	a.mu.Unlock()
	b1, _ := json.Marshal(map[string]any{"hash": h})
	resp, err := a.peerDo(id, "POST", "/api/peer/sync2", bytes.NewReader(b1), "", 20*time.Second)
	if err != nil {
		return
	}
	var r1 struct {
		Same bool
		Have map[string]recVer
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		resp.Body.Close()
		a.syncPeerFull(id) // an older device: no /api/peer/sync2 (404, or the web page)
		return
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&r1)
	resp.Body.Close()
	if err != nil || (!r1.Same && r1.Have == nil) {
		a.syncPeerFull(id)
		return
	}
	a.mu.Lock()
	a.syncMarkLocked(id, false, time.Now())
	a.mu.Unlock()
	if r1.Same {
		atomic.AddInt64(&syncStats.Same, 1)
		return
	}
	a.mu.Lock()
	mine, _ := a.digestLocked()
	send := a.recsNewerLocked(r1.Have)
	a.mu.Unlock()
	b2, _ := json.Marshal(map[string]any{"recs": send, "have": mine})
	atomic.AddInt64(&syncStats.Delta, 1)
	atomic.AddInt64(&syncStats.BytesOut, int64(len(b1)+len(b2)))
	resp, err = a.peerDo(id, "POST", "/api/peer/sync2", bytes.NewReader(b2), "", 30*time.Second)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var r2 struct{ Recs []*Record }
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&r2) == nil && len(r2.Recs) > 0 {
		a.mu.Lock()
		a.mergeFrom(r2.Recs, id)
		a.mu.Unlock()
	}
}

// syncPeerFull is the exchange of 0.7.3 and older: everything, both ways.
func (a *App) syncPeerFull(id string) {
	a.mu.Lock()
	recs := make([]*Record, 0, len(a.db.Recs))
	for _, r := range a.db.Recs {
		recs = append(recs, r)
	}
	a.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"recs": recs})
	atomic.AddInt64(&syncStats.Full, 1)
	atomic.AddInt64(&syncStats.BytesOut, int64(len(body)))
	resp, err := a.peerDo(id, "POST", "/api/peer/sync", bytes.NewReader(body), "", 20*time.Second)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var out struct{ Recs []*Record }
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&out) == nil {
		a.mu.Lock()
		a.mergeFrom(out.Recs, id)
		a.mu.Unlock()
	}
}
