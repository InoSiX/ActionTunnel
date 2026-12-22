package main

// Drag and drop on the remote screen.
//
// In:  the viewer drops files on the picture and chooses Copy or Move. The tray app on the PC
//      shows a save dialog there; the files then go viewer -> service -> tray app, one chunk at
//      a time, so the tray app writes them as the signed-in Windows user (any folder that user
//      can write to, not only shared folders).
// Out: files dropped on the tray app's drop target are offered to the viewers of that screen,
//      who save them with their own save dialog; the tray app reads them as that user.
//
// Nothing is staged on disk: a viewer's request waits until the tray app has done its part.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	rtcDropChunk    = 4 << 20
	rtcDropMaxFiles = 5000
	rtcDropIdle     = 10 * time.Minute
	rtcDropMaxOpen  = 16
)

type rtcDropFile struct {
	Rel  string `json:"rel"` // "/" separated, relative to the folder chosen
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
}

type rtcDropReply struct {
	data []byte
	err  string
}

type rtcDropTask struct {
	op    string // write, read
	file  int
	off   int64
	n     int
	data  []byte
	reply chan rtcDropReply
}

type rtcDrop struct {
	id      string
	out     bool
	sids    map[string]bool // the screen sessions that may use it
	files   []rtcDropFile
	session int // the Windows session whose tray app serves it

	tasks chan *rtcDropTask
	done  chan struct{}

	mu            sync.Mutex
	state         string // asking, ready, cancelled, failed, done
	folder, error string
	ok            bool
	cur           *rtcDropTask
	last          time.Time
}

var rtcDrops = struct {
	sync.Mutex
	m map[string]*rtcDrop
}{m: map[string]*rtcDrop{}}

func (d *rtcDrop) touch() { d.mu.Lock(); d.last = time.Now(); d.mu.Unlock() }

func (d *rtcDrop) finish(state string, ok bool, why string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	select {
	case <-d.done:
		return
	default:
	}
	d.state, d.ok, d.error = state, ok, why
	close(d.done)
}

// rtcDropAdd stores a new transfer, ending those nobody has touched for a while.
func rtcDropAdd(d *rtcDrop) bool {
	rtcDrops.Lock()
	defer rtcDrops.Unlock()
	for id, x := range rtcDrops.m {
		x.mu.Lock()
		old := time.Since(x.last) > rtcDropIdle
		x.mu.Unlock()
		if old {
			x.finish("failed", false, "timed out")
			delete(rtcDrops.m, id)
		}
	}
	if len(rtcDrops.m) >= rtcDropMaxOpen {
		return false
	}
	rtcDrops.m[d.id] = d
	return true
}

func rtcDropGet(id string) *rtcDrop {
	rtcDrops.Lock()
	defer rtcDrops.Unlock()
	return rtcDrops.m[id]
}

// rtcDropRelOK: a relative path that stays inside the folder chosen on a Windows PC.
func rtcDropRelOK(rel string) bool {
	if rel == "" || len(rel) > 1000 {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || len(seg) > 255 || strings.ContainsAny(seg, `\:*?"<>|`) ||
			strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return false
		}
		for _, r := range seg {
			if r < 32 {
				return false
			}
		}
	}
	return true
}

func rtcDropFilesOK(files []rtcDropFile) bool {
	if len(files) == 0 || len(files) > rtcDropMaxFiles {
		return false
	}
	for _, f := range files {
		if !rtcDropRelOK(f.Rel) || f.Size < 0 {
			return false
		}
	}
	return true
}

// rtcViewer is the caller's own screen session (never a Play Together guest's).
func rtcViewer(sid, who string) *rtcSession {
	v, ok := rtcSessions.Load(sid)
	if !ok {
		return nil
	}
	s := v.(*rtcSession)
	if s.play != "" || s.user != who {
		return nil
	}
	return s
}

// ---------- the viewer's side ----------

// POST /api/rtc/drop {id, mode, monitor, theme, files}: ask where to put dropped files.
func (a *App) hRTCDrop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID      string            `json:"id"`
		Mode    string            `json:"mode"`
		Monitor int               `json:"monitor"`
		Theme   map[string]string `json:"theme"`
		Files   []rtcDropFile     `json:"files"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s := rtcViewer(in.ID, c.Name)
	if s == nil {
		fail(w, 404, "the screen connection has ended")
		return
	}
	if !rtcDropFilesOK(in.Files) {
		fail(w, 400, fmt.Sprintf("these files cannot be sent (at most %d at once, with names Windows accepts)", rtcDropMaxFiles))
		return
	}
	if in.Mode != "move" {
		in.Mode = "copy"
	}
	if !a.helper.connected() {
		fail(w, 409, "nobody is signed in to the desktop, or the Action Tunnel tray app is not running there")
		return
	}
	d := &rtcDrop{id: randHex(16), sids: map[string]bool{s.id: true}, files: in.Files, session: s.sessionID(),
		tasks: make(chan *rtcDropTask), done: make(chan struct{}), state: "asking", last: time.Now()}
	if !rtcDropAdd(d) {
		fail(w, 429, "too many transfers are open on this PC; wait for one to finish")
		return
	}
	body, _ := json.Marshal(map[string]any{"files": in.Files, "mode": in.Mode, "monitor": in.Monitor, "theme": rtcDropTheme(in.Theme), "viewer": c.Name})
	a.helper.add(HelperCmd{Type: "rtc-drop", Text: d.id, Body: string(body), Session: d.session})
	writeJSON(w, 200, map[string]any{"drop": d.id})
}

// rtcDropTheme keeps only plain colours: they are put into the dialog's style.
func rtcDropTheme(t map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"bg", "surface", "text", "muted", "line", "raised", "accent", "on", "scheme"} {
		v := strings.TrimSpace(t[k])
		if v == "" || len(v) > 40 || strings.Trim(v, "#(),.% 0123456789abcdefghijklmnopqrstuvwxyzABCDEF") != "" {
			continue
		}
		out[k] = v
	}
	return out
}

// GET /api/rtc/drop?drop=ID: has a folder been chosen yet?
func (a *App) hRTCDropState(w http.ResponseWriter, r *http.Request, c *Ctx) {
	d := a.rtcDropFor(w, r, c)
	if d == nil {
		return
	}
	d.touch()
	d.mu.Lock()
	defer d.mu.Unlock()
	writeJSON(w, 200, map[string]any{"state": d.state, "folder": d.folder, "error": d.error})
}

// rtcDropFor finds the transfer named in the request for the screen session named with it.
func (a *App) rtcDropFor(w http.ResponseWriter, r *http.Request, c *Ctx) *rtcDrop {
	q := r.URL.Query()
	d := rtcDropGet(q.Get("drop"))
	if d == nil || !d.sids[q.Get("id")] || rtcViewer(q.Get("id"), c.Name) == nil {
		fail(w, 404, "this transfer has ended")
		return nil
	}
	return d
}

// ask hands one task to the tray app and waits for its answer.
func (d *rtcDrop) ask(r *http.Request, t *rtcDropTask) (rtcDropReply, string) {
	d.touch()
	t.reply = make(chan rtcDropReply, 1)
	select {
	case d.tasks <- t:
	case <-d.done:
		return rtcDropReply{}, "this transfer has ended"
	case <-r.Context().Done():
		return rtcDropReply{}, "cancelled"
	case <-time.After(30 * time.Second):
		return rtcDropReply{}, "the tray app on the PC is not answering"
	}
	select {
	case p := <-t.reply:
		d.touch()
		return p, p.err
	case <-d.done:
		return rtcDropReply{}, "this transfer has ended"
	case <-r.Context().Done():
		return rtcDropReply{}, "cancelled"
	case <-time.After(90 * time.Second):
		return rtcDropReply{}, "the tray app on the PC is not answering"
	}
}

// PUT /api/rtc/drop/file?id=&drop=&i=&off= : one chunk of a dropped file.
func (a *App) hRTCDropPut(w http.ResponseWriter, r *http.Request, c *Ctx) {
	d := a.rtcDropFor(w, r, c)
	if d == nil {
		return
	}
	i, err1 := strconv.Atoi(r.URL.Query().Get("i"))
	off, err2 := parseOff(r.URL.Query().Get("off"))
	d.mu.Lock()
	ready := d.state == "ready"
	d.mu.Unlock()
	if d.out || !ready || err1 != nil || err2 != nil || i < 0 || i >= len(d.files) || d.files[i].Dir {
		fail(w, 400, "bad request")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, rtcDropChunk))
	if err != nil || off+int64(len(data)) > d.files[i].Size {
		fail(w, 400, "the file changed while it was being sent")
		return
	}
	if _, why := d.ask(r, &rtcDropTask{op: "write", file: i, off: off, data: data}); why != "" {
		fail(w, 502, why)
		return
	}
	if off+int64(len(data)) == d.files[i].Size {
		a.auditLog(c, "file.upload", "remote screen drop: "+d.folder+`\`+d.files[i].Rel, true)
	}
	okJSON(w)
}

// GET /api/rtc/drop/out?id=&drop=&i=&off= : one chunk of a file dragged out on the PC.
func (a *App) hRTCDropOut(w http.ResponseWriter, r *http.Request, c *Ctx) {
	d := a.rtcDropFor(w, r, c)
	if d == nil {
		return
	}
	i, err1 := strconv.Atoi(r.URL.Query().Get("i"))
	off, err2 := parseOff(r.URL.Query().Get("off"))
	if !d.out || err1 != nil || err2 != nil || i < 0 || i >= len(d.files) || d.files[i].Dir || off > d.files[i].Size {
		fail(w, 400, "bad request")
		return
	}
	n := int(min(int64(rtcDropChunk), d.files[i].Size-off))
	p, why := d.ask(r, &rtcDropTask{op: "read", file: i, off: off, n: n})
	if why == "" && len(p.data) != n {
		why = "the file on the PC changed while it was being read"
	}
	if why != "" {
		fail(w, 502, why)
		return
	}
	if off == 0 {
		a.auditLog(c, "file.download", "remote screen drop: "+d.files[i].Rel, true)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(p.data)
}

// POST /api/rtc/drop/end {id, drop, ok}: finished, or given up.
func (a *App) hRTCDropEnd(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID, Drop string
		OK       bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	d := rtcDropGet(in.Drop)
	if d == nil || !d.sids[in.ID] || rtcViewer(in.ID, c.Name) == nil {
		okJSON(w)
		return
	}
	// an offer from the PC may go to several viewers: one finishing does not end it for the rest
	if !d.out {
		d.finish(map[bool]string{true: "done", false: "cancelled"}[in.OK], in.OK, "")
	}
	okJSON(w)
}

// ---------- the tray app's side (loopback, from the Windows session being shown) ----------

// POST /api/local/rtcdrop {op: "picked", drop, ok, folder, error}, {op: "alive", drop} or {op: "offer", files}
func (a *App) hRTCDropTray(w http.ResponseWriter, r *http.Request) {
	sess, ok := rtcDropCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Op, Drop, Folder, Error string
		OK                      bool
		Files                   []rtcDropFile
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Op {
	case "alive": // the save dialog closes itself once the viewer gave up or went away
		d := rtcDropGet(in.Drop)
		alive := false
		if d != nil && (runtime.GOOS != "windows" || d.session == sess) {
			select {
			case <-d.done:
			default:
				for sid := range d.sids {
					if _, ok := rtcSessions.Load(sid); ok {
						alive = true
					}
				}
			}
		}
		writeJSON(w, 200, map[string]any{"alive": alive})
	case "picked":
		d := rtcDropGet(in.Drop)
		if d == nil || d.out || (runtime.GOOS == "windows" && d.session != sess) {
			fail(w, 404, "this transfer has ended")
			return
		}
		if !in.OK {
			d.finish("cancelled", false, in.Error)
		} else {
			d.mu.Lock()
			if d.state == "asking" {
				d.state, d.folder, d.last = "ready", in.Folder, time.Now()
			}
			d.mu.Unlock()
		}
		okJSON(w)
	case "offer":
		if !rtcDropFilesOK(in.Files) {
			fail(w, 400, fmt.Sprintf("at most %d files can be offered at once", rtcDropMaxFiles))
			return
		}
		d := &rtcDrop{id: randHex(16), out: true, sids: map[string]bool{}, files: in.Files, session: sess,
			tasks: make(chan *rtcDropTask), done: make(chan struct{}), state: "ready", last: time.Now()}
		var to []*webrtc.DataChannel
		var ids []string
		rtcSessions.Range(func(_, v any) bool {
			s := v.(*rtcSession)
			s.mu.Lock()
			dc := s.screen
			s.mu.Unlock()
			if s.play == "" && dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen && (runtime.GOOS != "windows" || s.sessionID() == sess) {
				d.sids[s.id] = true
				to, ids = append(to, dc), append(ids, s.id)
			}
			return true
		})
		if len(to) == 0 {
			fail(w, 409, "nobody is viewing this screen")
			return
		}
		if !rtcDropAdd(d) {
			fail(w, 429, "too many transfers are open; wait for one to finish")
			return
		}
		note, _ := json.Marshal(map[string]any{"dragout": map[string]any{"drop": d.id, "files": d.files}})
		for i, dc := range to {
			// a data channel message holds 60 KB at most: a long list is left for the viewer to fetch
			if len(note) > 60<<10 {
				dc.SendText(`{"dragout":{"drop":"` + d.id + `"}}`)
			} else if err := dc.SendText(string(note)); err != nil {
				logf("remote screen: drag out not offered to %s: %v", ids[i], err)
			}
		}
		writeJSON(w, 200, map[string]any{"drop": d.id, "viewers": len(to)})
	default:
		fail(w, 400, "bad request")
	}
}

// GET /api/rtc/drop/list?id=&drop= : the files of an offer too long for one message.
func (a *App) hRTCDropList(w http.ResponseWriter, r *http.Request, c *Ctx) {
	d := a.rtcDropFor(w, r, c)
	if d == nil {
		return
	}
	writeJSON(w, 200, map[string]any{"files": d.files})
}

func rtcDropCaller(w http.ResponseWriter, r *http.Request) (int, bool) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return 0, false
	}
	sess, err := helperSession(r)
	if err != nil && runtime.GOOS == "windows" {
		fail(w, 403, "cannot identify the caller")
		return 0, false
	}
	return sess, true
}

// POST /api/local/rtcdrop/next?drop=ID: the tray app's work loop. The request carries the answer
// to the task it had (X-AT-Reply: ok or err, the bytes read in the body); the response is the next
// one (X-AT-Op: write, read, wait or done; a write's bytes in the body).
func (a *App) hRTCDropNext(w http.ResponseWriter, r *http.Request) {
	sess, ok := rtcDropCaller(w, r)
	if !ok {
		return
	}
	d := rtcDropGet(r.URL.Query().Get("drop"))
	if d == nil || (runtime.GOOS == "windows" && d.session != sess) {
		w.Header().Set("X-AT-Op", "done")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, rtcDropChunk))
	if err != nil {
		fail(w, 400, "bad request")
		return
	}
	if rep := r.Header.Get("X-AT-Reply"); rep != "" {
		d.mu.Lock()
		cur := d.cur
		d.cur = nil
		d.mu.Unlock()
		if cur != nil {
			p := rtcDropReply{data: body}
			if rep != "ok" {
				p.err, _ = url.QueryUnescape(r.Header.Get("X-AT-Error"))
				if p.err == "" {
					p.err = "the PC could not do it"
				}
			}
			cur.reply <- p
		}
	}
	select {
	case t := <-d.tasks:
		d.mu.Lock()
		d.cur = t
		d.mu.Unlock()
		h := w.Header()
		h.Set("X-AT-Op", t.op)
		h.Set("X-AT-File", strconv.Itoa(t.file))
		h.Set("X-AT-Off", strconv.FormatInt(t.off, 10))
		h.Set("X-AT-Len", strconv.Itoa(t.n))
		h.Set("Content-Type", "application/octet-stream")
		w.Write(t.data)
	case <-d.done:
		d.mu.Lock()
		good := d.ok
		d.mu.Unlock()
		w.Header().Set("X-AT-Op", "done")
		w.Header().Set("X-AT-OK", strconv.FormatBool(good))
	case <-time.After(20 * time.Second):
		d.mu.Lock()
		old := time.Since(d.last) > rtcDropIdle
		d.mu.Unlock()
		if old {
			d.finish("failed", false, "timed out")
		}
		w.Header().Set("X-AT-Op", "wait")
	case <-r.Context().Done():
	}
}
