package main

// Additions in 0.6.0: crash reports from the apps, sessions that survive an update,
// opening files on a device and closing what was opened.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func (a *App) routes06(m *http.ServeMux, site, node func(string, ctxHandler) http.HandlerFunc) {
	m.HandleFunc("POST /api/client/crash", site("", a.hClientCrash))
	m.HandleFunc("POST /api/fs/open", site("", a.hFsOpen))
}

// hClientCrash keeps a crash report sent by the Android app: it is appended to
// crash-reports.log in the data folder and shown in the device's log.
func (a *App) hClientCrash(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ App, Version, Report string }
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Report) > 60000 {
		in.Report = in.Report[:60000]
	}
	first := strings.SplitN(strings.TrimSpace(in.Report), "\n", 2)[0]
	logf("crash report from %s (%s app %s, user %s): %s", c.Dev, in.App, in.Version, c.Name, first)
	p := filepath.Join(a.dir, "crash-reports.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 2<<20 {
		os.Rename(p, p+".1")
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "===== %s · %s app %s · user %s · device %s\n%s\n\n", time.Now().Format(time.RFC3339), in.App, in.Version, c.Name, c.Dev, in.Report)
		f.Close()
	}
	okJSON(w)
}

// ---------- sessions survive an update ----------
//
// Sessions live in memory. Before the device restarts for an update (or its service
// is stopped, as the Windows installer does), the open sessions are sealed into
// sessions.dat with the vault key; the next start loads them and deletes the file. So
// nobody is signed out by an update: the web page, the Windows app and the phones
// carry on. A file older than an hour is ignored.

const sessionsFile = "sessions.dat"

func (a *App) saveSessions() {
	a.mu.Lock()
	list := []*Session{}
	for _, s := range a.sessions {
		if time.Now().Before(s.Exp) {
			list = append(list, s)
		}
	}
	a.mu.Unlock()
	if len(list) == 0 {
		return
	}
	if err := a.vault.Save(sessionsFile, map[string]any{"at": time.Now().Unix(), "sessions": list}); err != nil {
		logf("could not keep the sessions for the restart: %v", err)
		return
	}
	logf("kept %d session(s) for the restart", len(list))
}

func (a *App) loadSessions() {
	var in struct {
		At       int64
		Sessions []*Session
	}
	err := a.vault.Load(sessionsFile, &in)
	os.Remove(filepath.Join(a.dir, sessionsFile))
	if err != nil || time.Since(time.Unix(in.At, 0)) > time.Hour {
		return
	}
	a.mu.Lock()
	n := 0
	for _, s := range in.Sessions {
		if s != nil && s.Token != "" && time.Now().Before(s.Exp) {
			a.sessions[s.Token] = s
			n++
		}
	}
	a.mu.Unlock()
	logf("restored %d session(s) after the restart", n)
}

// restartKeep restarts the device's service, keeping everyone signed in.
func (a *App) restartKeep() {
	a.jobs.saveNow()
	a.met.saveHistory()
	a.saveSessions()
	a.announceDeparture("restart", 1500*time.Millisecond)
	restartSelf()
}

// ---------- cloud sign-in page ----------

var rcloneTmpl struct {
	sync.Once
	path string
}

// rcloneAuthTemplate writes the page the browser shows after a cloud sign-in, in
// Action Tunnel's words, and returns its path; "" when this rclone is too old to take
// one (the --template option of "rclone authorize").
func rcloneAuthTemplate(bin string) string {
	rcloneTmpl.Do(func() {
		c := exec.Command(bin, "authorize", "--help")
		hideWindow(c)
		out, _ := c.CombinedOutput()
		if !strings.Contains(string(out), "--template") {
			return
		}
		p := filepath.Join(os.TempDir(), "actiontunnel-signin.html")
		page := `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Action Tunnel</title>
<style>body{font-family:system-ui,sans-serif;background:#16121a;color:#eee;display:grid;place-items:center;min-height:100vh;margin:0}
.c{max-width:420px;padding:32px;border:1.5px solid #c46bb5;border-radius:20px;background:#211b26;text-align:center}h1{font-size:22px;margin:0 0 8px}p{color:#bbb}</style></head>
<body><div class="c">{{if .OK}}<h1>You're signed in</h1><p>Action Tunnel has access now. You can close this page and go back to Action Tunnel.</p>
{{else}}<h1>The sign-in didn't finish</h1><p>{{.Name}}: {{.Description}}</p><p>Go back to Action Tunnel and try again.</p>{{end}}</div></body></html>`
		if os.WriteFile(p, []byte(page), 0o644) == nil {
			rcloneTmpl.path = p
		}
	})
	return rcloneTmpl.path
}

// ---------- open a file on the device ----------

// hFsOpen opens a file of a published folder on the PC it lives on, on the desktop of
// the person signed in there: a document opens in its usual app, a program (.exe,
// .msi, .bat…) starts. The answer names the process that opened, so the app can offer
// to close it again. Needs "Control processes" on that device, as starting a program
// is the same power. Windows only (the tray app does the opening).
func (a *App) hFsOpen(w http.ResponseWriter, r *http.Request, c *Ctx) {
	body, _ := readBody(r, 1<<16)
	var in struct{ Loc string }
	if json.Unmarshal(body, &in) != nil {
		fail(w, 400, "bad request")
		return
	}
	l, err := parseLoc(in.Loc)
	if err != nil || l.Kind != "n" || l.Path == "" {
		fail(w, 400, "choose a file in a PC's folder")
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	a.mu.Lock()
	ok := c.U.can("procs.control", l.ID)
	a.mu.Unlock()
	if !ok {
		fail(w, 403, "opening files on that PC needs the \"Control processes\" permission")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	if a.fsRoute(w, r, c, l) {
		return
	}
	if runtime.GOOS != "windows" {
		fail(w, 400, "files can be opened on Windows PCs only")
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()
	ls, isLocal := st.(*localStore)
	if !isLocal {
		fail(w, 400, "that file is not on this PC")
		return
	}
	full, err := ls.abs(l.Path)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		fail(w, 404, "the file is not there any more")
		return
	}
	res, err := a.helper.call(HelperCmd{Type: "open", Exe: full}, 25*time.Second)
	a.auditLog(c, "file.open", l.String(), err == nil)
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	var out map[string]any
	if json.Unmarshal([]byte(res), &out) != nil {
		out = map[string]any{"error": res}
	}
	if e, _ := out["error"].(string); e != "" {
		fail(w, 500, e)
		return
	}
	out["ok"] = true
	out["node"] = a.node.NodeID
	writeJSON(w, 200, out)
}

func readBody(r *http.Request, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("too large")
	}
	return b, err
}
