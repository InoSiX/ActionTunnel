package main

// ---------- remote shell (0.6.9) ----------
//
// Tools › Shell: a command line on a PC or agent, in the browser. PowerShell or the
// command prompt on Windows, sh or bash on Linux and Synology. It runs as the service
// (SYSTEM on Windows, root on Linux), like saved scripts, so only the master and those who
// may write scripts can open one. Shell activity is recorded in the audit log (without typed text).
//
// 0.7.4: a terminal (open question 26). The shell runs on a pseudo-terminal (a PTY on Linux,
// ConPTY on Windows) and the page emulates the screen, so full-screen programs and prompts that
// wait for a key work. Without one (older Windows), the line mode of 0.6.9 is used. Either way,
// output is kept in a buffer the page reads with a long poll, so it works through the relay.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type shellSess struct {
	id, user, kind string
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	term           *ptyTerm // nil in line mode
	hasTyped       bool     // whether input was typed since the last Enter (audit log, without text)
	mu             sync.Mutex
	buf            []byte // output; base is the offset of buf[0] in the whole output
	base           int64
	wake           chan struct{}
	done           bool
	exit           string
	used           time.Time
}

var shells sync.Map // id -> *shellSess

const shellKeep = 256 << 10 // output kept for the page

func (s *shellSess) add(b []byte) {
	s.mu.Lock()
	s.buf = append(s.buf, b...)
	if n := len(s.buf) - shellKeep; n > 0 {
		s.buf = append([]byte{}, s.buf[n:]...)
		s.base += int64(n)
	}
	w := s.wake
	s.wake = make(chan struct{})
	s.mu.Unlock()
	close(w)
}

func (s *shellSess) kill() {
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(s.cmd.Process.Pid))
		hideWindow(k)
		k.Run()
	}
	s.cmd.Process.Kill()
}

// closeShells ends every open remote shell (called on Lockdown and Master Recovery).
func closeShells() int {
	n := 0
	shells.Range(func(k, v any) bool {
		s := v.(*shellSess)
		shells.Delete(k)
		s.mu.Lock()
		wasDone := s.done
		s.done = true
		if s.exit == "" {
			s.exit = "the shell was closed"
		}
		w := s.wake
		s.wake = make(chan struct{})
		s.mu.Unlock()
		if w != nil {
			close(w)
		}
		if !wasDone {
			s.kill()
			n++
		}
		return true
	})
	return n
}

var (
	errShellDenied = errors.New("only the master and people who may write scripts can open a shell")
	errShellLocked = errors.New(lockMsg)
)

func shellErrCode(err error) int {
	switch {
	case errors.Is(err, errShellLocked):
		return 423
	case errors.Is(err, errShellDenied):
		return 403
	default:
		return 404
	}
}

func shellKinds() [][2]string {
	if runtime.GOOS == "windows" {
		return [][2]string{{"powershell", "PowerShell"}, {"cmd", "Command prompt"}}
	}
	out := [][2]string{}
	if _, err := exec.LookPath("bash"); err == nil {
		out = append(out, [2]string{"bash", "Bash"})
	}
	return append(out, [2]string{"sh", "sh"})
}

func (a *App) shellAllowed(c *Ctx) bool {
	return c.U.Master || c.U.can("scripts.edit", a.node.NodeID)
}

// POST /api/shell/start {kind}
func (a *App) hShellStart(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if a.locked() {
		fail(w, 423, lockMsg)
		return
	}
	if !a.shellAllowed(c) {
		fail(w, 403, "only the master and people who may write scripts can open a shell")
		return
	}
	var in struct {
		Kind       string
		Term       bool
		Cols, Rows int
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Cols, in.Rows = clampInt(in.Cols, 20, 400, 100), clampInt(in.Rows, 5, 200, 30)
	n := 0
	shells.Range(func(_, v any) bool {
		s := v.(*shellSess)
		s.mu.Lock()
		done := s.done
		s.mu.Unlock()
		if !done {
			n++
		}
		return true
	})
	if n >= 6 {
		fail(w, 429, "six shells are already open on this device; close one first")
		return
	}
	var cmd *exec.Cmd
	first := ""
	if in.Term {
		if s, err := a.startTermShell(c, in.Kind, in.Cols, in.Rows); err == nil {
			writeJSON(w, 200, map[string]any{"id": s.id, "kind": s.kind, "os": runtime.GOOS, "term": true})
			return
		} else {
			logf("shell: no terminal (%v); line mode", err)
		}
	}
	switch {
	case runtime.GOOS == "windows" && in.Kind == "cmd":
		cmd = exec.Command("cmd.exe", "/Q", "/K", "chcp 65001>nul")
	case runtime.GOOS == "windows":
		in.Kind = "powershell"
		cmd = exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", "-")
		first = "[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'\n"
	case in.Kind == "bash":
		cmd = exec.Command("bash", "--noediting", "-s")
	default:
		in.Kind = "sh"
		cmd = exec.Command("sh", "-s")
	}
	hideWindow(cmd)
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	if runtime.GOOS == "windows" {
		cmd.Dir = os.Getenv("SystemDrive") + `\`
	}
	cmd.Env = append(os.Environ(), "TERM=dumb", "PS1=", "PAGER=cat")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		fail(w, 500, "the shell could not start: "+err.Error())
		return
	}
	s := &shellSess{id: randHex(8), user: c.Name, kind: in.Kind, cmd: cmd, stdin: stdin, wake: make(chan struct{}), used: time.Now()}
	shells.Store(s.id, s)
	go func() {
		b := make([]byte, 16<<10)
		for {
			n, err := pr.Read(b)
			if n > 0 {
				s.add(append([]byte{}, b[:n]...))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		err := cmd.Wait()
		pw.Close()
		s.mu.Lock()
		s.done = true
		s.exit = "the shell ended"
		if err != nil {
			s.exit += " (" + err.Error() + ")"
		}
		s.mu.Unlock()
		s.add(nil)
		time.AfterFunc(10*time.Minute, func() { shells.Delete(s.id) })
	}()
	go func() { // closed after 20 minutes without use
		for {
			time.Sleep(time.Minute)
			s.mu.Lock()
			idle, done := time.Since(s.used), s.done
			s.mu.Unlock()
			if done {
				return
			}
			if idle > 20*time.Minute {
				s.add([]byte("\r\n[Closed after 20 minutes without use]\r\n"))
				s.kill()
				return
			}
		}
	}()
	if first != "" {
		io.WriteString(stdin, first)
	}
	a.auditLog(c, "shell.open", in.Kind, true)
	logf("shell: %s opened %s (%s)", c.Name, in.Kind, s.id)
	writeJSON(w, 200, map[string]any{"id": s.id, "kind": in.Kind, "os": runtime.GOOS})
}

func (a *App) shellGet(c *Ctx, id string) (*shellSess, error) {
	if a.locked() {
		return nil, errShellLocked
	}
	if !a.shellAllowed(c) {
		return nil, errShellDenied
	}
	v, ok := shells.Load(id)
	if !ok {
		return nil, errors.New("this shell has ended")
	}
	s := v.(*shellSess)
	if s.user != c.Name && !c.U.Master {
		return nil, errors.New("this shell belongs to someone else")
	}
	return s, nil
}

// POST /api/shell/write {id, data}: what was typed (a line, or a control key: "\x03" ends the running command)
func (a *App) hShellWrite(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID, Data string }
	if !readJSON(w, r, &in) {
		return
	}
	s, err := a.shellGet(c, in.ID)
	if err != nil {
		fail(w, shellErrCode(err), err.Error())
		return
	}
	s.mu.Lock()
	s.used = time.Now()
	done := s.done
	s.mu.Unlock()
	if done {
		fail(w, 410, "the shell has ended")
		return
	}
	if s.term != nil { // a terminal: keys as typed; Enter logs that input was sent (not its text)
		if len(in.Data) > 64<<10 {
			fail(w, 400, "too long")
			return
		}
		s.mu.Lock()
		sent := false
		for _, ch := range []byte(in.Data) {
			switch {
			case ch == '\r' || ch == '\n':
				if s.hasTyped {
					sent = true
				}
				s.hasTyped = false
			case ch >= 32:
				s.hasTyped = true
			}
		}
		s.mu.Unlock()
		if sent {
			go a.auditLog(c, "shell", s.kind+": input sent", true)
		}
		if _, err := s.term.Write([]byte(in.Data)); err != nil {
			fail(w, 500, err.Error())
			return
		}
		okJSON(w)
		return
	}
	if in.Data == "\x03" { // Ctrl+C: pipes carry no signals, so the shell is restarted by the page
		s.kill()
		okJSON(w)
		return
	}
	if len(in.Data) > 64<<10 {
		fail(w, 400, "too long")
		return
	}
	if strings.TrimSpace(in.Data) != "" {
		go a.auditLog(c, "shell", s.kind+": input sent", true)
	}
	if _, err := io.WriteString(s.stdin, in.Data); err != nil {
		fail(w, 500, err.Error())
		return
	}
	okJSON(w)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// GET /api/shell/read?id=&from=: output from offset "from", waiting up to 20 s for some
func (a *App) hShellRead(w http.ResponseWriter, r *http.Request, c *Ctx) {
	s, err := a.shellGet(c, r.URL.Query().Get("id"))
	if err != nil {
		fail(w, shellErrCode(err), err.Error())
		return
	}
	from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	deadline := time.After(20 * time.Second)
	for {
		if a.locked() {
			fail(w, 423, lockMsg)
			return
		}
		s.mu.Lock()
		end := s.base + int64(len(s.buf))
		if from < s.base {
			from = s.base
		}
		if from < end || s.done {
			out := string(s.buf[min(int64(len(s.buf)), from-s.base):])
			done, exit := s.done, s.exit
			s.mu.Unlock()
			writeJSON(w, 200, map[string]any{"data": out, "next": end, "done": done, "exit": exit})
			return
		}
		wake := s.wake
		s.mu.Unlock()
		select {
		case <-wake:
		case <-deadline:
			writeJSON(w, 200, map[string]any{"data": "", "next": end})
			return
		case <-r.Context().Done():
			return
		}
	}
}

// POST /api/shell/close {id}
func (a *App) hShellClose(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ ID string }
	if !readJSON(w, r, &in) {
		return
	}
	if s, err := a.shellGet(c, in.ID); err == nil {
		s.kill()
		shells.Delete(in.ID)
		go a.auditLog(c, "shell.close", s.kind, true)
	}
	okJSON(w)
}

// POST /api/shell/resize {id, cols, rows}: the page's terminal changed size
func (a *App) hShellResize(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID         string
		Cols, Rows int
	}
	if !readJSON(w, r, &in) {
		return
	}
	s, err := a.shellGet(c, in.ID)
	if err != nil {
		fail(w, shellErrCode(err), err.Error())
		return
	}
	if s.term != nil {
		s.term.Resize(clampInt(in.Cols, 20, 400, 100), clampInt(in.Rows, 5, 200, 30))
	}
	okJSON(w)
}

// startTermShell: the shell on a pseudo-terminal (0.7.4).
func (a *App) startTermShell(c *Ctx, kind string, cols, rows int) (*shellSess, error) {
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows" && kind == "cmd":
		cmd = exec.Command("cmd.exe", "/Q", "/K", "chcp 65001>nul")
	case runtime.GOOS == "windows":
		kind = "powershell"
		cmd = exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass")
	case kind == "bash":
		cmd = exec.Command("bash", "-i")
	default:
		kind = "sh"
		cmd = exec.Command("sh", "-i")
	}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	if runtime.GOOS == "windows" {
		cmd.Dir = os.Getenv("SystemDrive") + `\`
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "COLUMNS=", "LINES=")
	t, err := startPTY(cmd, cols, rows)
	if err != nil {
		return nil, err
	}
	s := &shellSess{id: randHex(8), user: c.Name, kind: kind, cmd: cmd, stdin: t, term: t, wake: make(chan struct{}), used: time.Now()}
	shells.Store(s.id, s)
	go func() {
		b := make([]byte, 32<<10)
		for {
			n, err := t.Read(b)
			if n > 0 {
				s.add(append([]byte{}, b[:n]...))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		st, err := cmd.Process.Wait()
		t.Close()
		s.mu.Lock()
		s.done = true
		s.exit = "the shell ended"
		if err != nil {
			s.exit += " (" + err.Error() + ")"
		} else if st != nil && st.ExitCode() != 0 {
			s.exit += " (exit code " + strconv.Itoa(st.ExitCode()) + ")"
		}
		s.mu.Unlock()
		s.add(nil)
		time.AfterFunc(10*time.Minute, func() { shells.Delete(s.id) })
	}()
	go func() { // closed after 20 minutes without use
		for {
			time.Sleep(time.Minute)
			s.mu.Lock()
			idle, done := time.Since(s.used), s.done
			s.mu.Unlock()
			if done {
				return
			}
			if idle > 20*time.Minute {
				s.add([]byte("\r\n[Closed after 20 minutes without use]\r\n"))
				s.kill()
				return
			}
		}
	}()
	a.auditLog(c, "shell.open", kind+" (terminal)", true)
	logf("shell: %s opened %s in a terminal (%s)", c.Name, kind, s.id)
	return s, nil
}

// GET /api/shell/kinds
func (a *App) hShellKinds(w http.ResponseWriter, r *http.Request, c *Ctx) {
	out := []map[string]string{}
	for _, k := range shellKinds() {
		out = append(out, map[string]string{"id": k[0], "name": k[1]})
	}
	writeJSON(w, 200, map[string]any{"kinds": out, "allowed": a.shellAllowed(c), "os": runtime.GOOS})
}
