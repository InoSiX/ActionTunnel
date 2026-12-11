package main

// Browsing a phone's files from a PC (0.7.4, open question 25).
//
// A phone cannot be called: it calls the cluster. So a request to list a folder or read a
// file waits at the device that received it (the "home" node), is copied to the other
// devices, and is handed to the phone the next time it asks /api/phone/want (at once while
// the app is open: it waits there). The phone answers to the home node: a folder listing as
// JSON, or the file's bytes, streamed straight into the waiting download.
//
// The phone's owner decides: browsing is off until it is turned on in the app (Settings ›
// This phone), and only the owner, the master or a person who may pair devices can ask.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type phoneFsReq struct {
	ID   string `json:"id"`
	Dev  string `json:"dev"`
	Op   string `json:"op"` // list, read
	Path string `json:"path"`
	Node string `json:"node"`
	User string `json:"user"`
	T    int64  `json:"t"`
}

type phoneFsAns struct {
	OK      bool            `json:"ok"`
	Error   string          `json:"error,omitempty"`
	Entries json.RawMessage `json:"entries,omitempty"`
	Roots   json.RawMessage `json:"roots,omitempty"`
}

type phoneFsData struct {
	name string
	size int64
	body io.Reader
	done chan struct{}
}

type phoneFsWait struct {
	ch   chan *phoneFsData
	gone chan struct{}
}

var (
	phoneFsMu    sync.Mutex
	phoneFsQ     = map[string][]phoneFsReq{} // device -> requests not yet handed over
	phoneFsWaits = map[string]chan phoneFsAns{}
	phoneFsReads = map[string]*phoneFsWait{}
)

func phoneFsQueue(q phoneFsReq) {
	phoneFsMu.Lock()
	defer phoneFsMu.Unlock()
	l := phoneFsQ[q.Dev][:0:0]
	for _, x := range phoneFsQ[q.Dev] {
		if time.Now().Unix()-x.T < 60 && x.ID != q.ID {
			l = append(l, x)
		}
	}
	phoneFsQ[q.Dev] = append(l, q)
}

// phoneFsTake: the requests waiting for this phone, handed over once.
func phoneFsTake(dev string) []phoneFsReq {
	phoneFsMu.Lock()
	defer phoneFsMu.Unlock()
	out := []phoneFsReq{}
	for _, x := range phoneFsQ[dev] {
		if time.Now().Unix()-x.T < 60 {
			out = append(out, x)
		}
	}
	delete(phoneFsQ, dev)
	return out
}

func phoneFsPending(dev string) bool {
	phoneFsMu.Lock()
	defer phoneFsMu.Unlock()
	return len(phoneFsQ[dev]) > 0
}

// GET /api/phonefs?dev=&op=list|read&path=
func (a *App) hPhoneFs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	dev, op := q.Get("dev"), q.Get("op")
	if op != "list" && op != "read" {
		fail(w, 400, "op must be list or read")
		return
	}
	d, ok := a.phoneVisible(c, dev)
	if !ok {
		fail(w, 403, "you may not browse this phone")
		return
	}
	a.mu.Lock()
	self := a.node.NodeID
	a.mu.Unlock()
	req := phoneFsReq{ID: randHex(8), Dev: dev, Op: op, Path: q.Get("path"), Node: self, User: c.Name, T: time.Now().Unix()}
	ans := make(chan phoneFsAns, 1)
	wait := &phoneFsWait{ch: make(chan *phoneFsData), gone: make(chan struct{})}
	phoneFsMu.Lock()
	phoneFsWaits[req.ID] = ans
	if op == "read" {
		phoneFsReads[req.ID] = wait
	}
	phoneFsMu.Unlock()
	defer func() {
		close(wait.gone)
		phoneFsMu.Lock()
		delete(phoneFsWaits, req.ID)
		delete(phoneFsReads, req.ID)
		phoneFsMu.Unlock()
	}()
	phoneFsQueue(req)
	b, _ := json.Marshal(req)
	go func() {
		for _, id := range a.onlinePeers() {
			if resp, err := a.peerDo(id, "POST", "/api/peer/phonefs", bytesReader(b), "", 5*time.Second); err == nil {
				resp.Body.Close()
			}
		}
	}()
	go a.deliverPushKind([]string{d.Owner}, "metrics") // wakes the phone's listener
	if op == "read" {
		a.auditLog(c, "phone file", d.Name+": "+req.Path, true)
	}
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	select {
	case x := <-ans: // a listing, or a refusal
		if !x.OK {
			fail(w, 409, x.Error)
			return
		}
		writeJSON(w, 200, map[string]any{"entries": x.Entries, "roots": x.Roots, "phone": d.Name})
	case x := <-wait.ch:
		defer close(x.done)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(x.name))
		if x.size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(x.size, 10))
		}
		io.Copy(w, x.body)
	case <-t.C:
		fail(w, 504, d.Name+" did not answer. The Action Tunnel app must be open on the phone (or listening for alerts), and browsing must be on in the app › Settings › This phone.")
	case <-r.Context().Done():
	}
}

func (a *App) hPeerPhoneFs(w http.ResponseWriter, r *http.Request) {
	var q phoneFsReq
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&q) != nil || q.Dev == "" || q.ID == "" {
		fail(w, 400, "bad request")
		return
	}
	phoneFsQueue(q)
	okJSON(w)
}

// POST /api/phonefs/answer?id= (the phone, at the request's home node): a listing or a refusal.
func (a *App) hPhoneFsAnswer(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var x phoneFsAns
	if c.Dev == "" || !readJSON(w, r, &x) {
		if c.Dev == "" {
			fail(w, 403, "only the phone answers")
		}
		return
	}
	phoneFsMu.Lock()
	ch := phoneFsWaits[r.URL.Query().Get("id")]
	phoneFsMu.Unlock()
	if ch == nil {
		fail(w, 410, "nobody waits for this any more")
		return
	}
	select {
	case ch <- x:
	default:
	}
	okJSON(w)
}

// PUT /api/phonefs/data?id=&name=&size= (the phone): the file, streamed to the waiting download.
func (a *App) hPhoneFsData(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.Dev == "" {
		fail(w, 403, "only the phone sends this")
		return
	}
	q := r.URL.Query()
	phoneFsMu.Lock()
	pw := phoneFsReads[q.Get("id")]
	delete(phoneFsReads, q.Get("id"))
	phoneFsMu.Unlock()
	if pw == nil {
		fail(w, 410, "nobody waits for this any more")
		return
	}
	size, _ := strconv.ParseInt(q.Get("size"), 10, 64)
	x := &phoneFsData{name: q.Get("name"), size: size, body: r.Body, done: make(chan struct{})}
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	select {
	case pw.ch <- x:
	case <-pw.gone:
		fail(w, 410, "nobody waits for this any more")
		return
	case <-r.Context().Done():
		return
	case <-t.C:
		fail(w, 504, "the waiting download timed out")
		return
	}
	select {
	case <-x.done:
	case <-pw.gone:
	case <-r.Context().Done():
	}
	okJSON(w)
}
