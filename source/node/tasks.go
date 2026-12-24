package main

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Proc struct {
	PID     int     `json:"pid"`
	PPID    int     `json:"ppid"`
	Name    string  `json:"name"`
	User    string  `json:"user"`
	Mem     uint64  `json:"mem"`
	CPUSec  float64 `json:"-"`
	CPU     float64 `json:"cpu"`
	GPU     float64 `json:"gpu"` // only measured when the list is asked for with gpu=1
	IOBytes uint64  `json:"-"`
	Disk    float64 `json:"disk"` // bytes/s
	Session int     `json:"session"`
	Threads int     `json:"threads"`
	Prio    string  `json:"prio,omitempty"`
	Prot    bool    `json:"protected,omitempty"`
}

type Svc struct {
	Name    string `json:"name"`
	Display string `json:"display"`
	State   string `json:"state"` // running, stopped, starting, stopping, paused
	Start   string `json:"start"` // auto, delayed, manual, disabled, boot, system
	PID     int    `json:"pid"`
	Desc    string `json:"desc,omitempty"`
	OS      bool   `json:"os,omitempty"` // part of Windows itself
	Path    string `json:"-"`            // the program's command line
}

type StartupItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Source  string `json:"source"` // Registry, Startup folder, Scheduled task, Service, Desktop autostart …
	Scope   string `json:"scope"`  // all users, a user name
	Enabled bool   `json:"enabled"`
	OS      bool   `json:"os,omitempty"`     // part of the operating system
	Locked  bool   `json:"locked,omitempty"` // listed, but cannot be switched here
}

var protectedNames = map[string]bool{"system": true, "registry": true, "smss.exe": true, "csrss.exe": true, "wininit.exe": true, "winlogon.exe": true,
	"services.exe": true, "lsass.exe": true, "lsaiso.exe": true, "svchost.exe": true, "msmpeng.exe": true, "fontdrvhost.exe": true, "dwm.exe": true,
	"memory compression": true, "secure system": true, "system idle process": true, "init": true, "systemd": true, "kthreadd": true, "sshd": true}

var procState struct {
	sync.Mutex
	prev   map[int][2]float64
	prevAt time.Time
	cmds   map[int]string
}

func (a *App) isProtected(p Proc) bool {
	return p.PID <= 4 || p.PID == os.Getpid() || protectedNames[strings.ToLower(p.Name)] || strings.HasPrefix(strings.ToLower(p.Name), "actiontunnel")
}

func (a *App) hProcs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	list := procList()
	// GPU use costs extra to measure, so only the Task Manager asks for it. hasGPU is false
	// where the device cannot tell (no counters, or Linux without nvidia-smi).
	hasGPU := false
	if r.URL.Query().Get("gpu") == "1" {
		topTouch()
		use, err := gpuUsage()
		hasGPU = err == nil
		for i := range list {
			list[i].GPU = min(use[list[i].PID], 100)
		}
	}
	now := time.Now()
	procState.Lock()
	dt := now.Sub(procState.prevAt).Seconds()
	next := make(map[int][2]float64, len(list))
	for i := range list {
		p := &list[i]
		next[p.PID] = [2]float64{p.CPUSec, float64(p.IOBytes)}
		if prev, ok := procState.prev[p.PID]; ok && dt > 0.2 {
			if p.CPUSec >= prev[0] {
				p.CPU = 100 * (p.CPUSec - prev[0]) / dt / float64(runtime.NumCPU())
			}
			if float64(p.IOBytes) >= prev[1] {
				p.Disk = (float64(p.IOBytes) - prev[1]) / dt
			}
		}
		p.Prot = a.isProtected(*p)
	}
	if dt > 0.5 || procState.prev == nil {
		procState.prev, procState.prevAt = next, now
	}
	procState.Unlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].CPU != list[j].CPU {
			return list[i].CPU > list[j].CPU
		}
		return list[i].Mem > list[j].Mem
	})
	writeJSON(w, 200, map[string]any{"procs": list, "self": os.Getpid(), "count": len(list), "hasGPU": hasGPU})
}

func (a *App) hProcAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		PID    int
		Action string // kill, tree, restart, priority
		Value  string
	}
	if !readJSON(w, r, &in) {
		return
	}
	list := procList()
	var target *Proc
	for i := range list {
		if list[i].PID == in.PID {
			target = &list[i]
		}
	}
	if target == nil {
		fail(w, 404, "that process is no longer running")
		return
	}
	if a.isProtected(*target) && in.Action != "priority" {
		fail(w, 403, target.Name+" is a protected system process and cannot be ended remotely")
		return
	}
	var err error
	detail := fmt.Sprintf("%s (PID %d)", target.Name, target.PID)
	switch in.Action {
	case "kill":
		err = killProc(in.PID)
	case "tree":
		kids := map[int][]int{}
		for _, p := range list {
			kids[p.PPID] = append(kids[p.PPID], p.PID)
		}
		var walk func(int)
		order := []int{}
		walk = func(pid int) {
			for _, k := range kids[pid] {
				if k != pid {
					walk(k)
				}
			}
			order = append(order, pid)
		}
		walk(in.PID)
		for _, pid := range order {
			for _, p := range list {
				if p.PID == pid && !a.isProtected(p) {
					if e := killProc(pid); e != nil && pid == in.PID {
						err = e
					}
				}
			}
		}
	case "restart":
		exe, cmd, e := procCmdline(in.PID)
		if e != nil || cmd == "" {
			fail(w, 400, "cannot read how this process was started, so it cannot be restarted")
			return
		}
		if err = killProc(in.PID); err == nil {
			time.Sleep(800 * time.Millisecond)
			if target.Session > 0 && runtime.GOOS == "windows" {
				// relaunch in the user's desktop session through the tray helper
				a.helper.add(HelperCmd{Type: "launch", Exe: exe, Cmd: cmd, Session: target.Session})
				detail += " · relaunched in session " + fmt.Sprint(target.Session)
			} else {
				err = startDetached(exe, cmd)
			}
		}
	case "priority":
		err = setPriority(in.PID, in.Value)
		detail += " → " + in.Value
	default:
		fail(w, 400, "unknown action")
		return
	}
	a.auditLog(c, "process."+in.Action, detail, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	okJSON(w)
}

func (a *App) hServices(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, err := listServices()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i].Display) < strings.ToLower(l[j].Display) })
	writeJSON(w, 200, map[string]any{"services": l})
}

func (a *App) hServiceAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Name, Action, Start string }
	if !readJSON(w, r, &in) {
		return
	}
	base := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Name)), ".service")
	if base == "actiontunnel" && in.Action != "restart" {
		fail(w, 403, "Action Tunnel cannot stop itself remotely")
		return
	}
	err := serviceAction(in.Name, in.Action, in.Start)
	a.auditLog(c, "service."+in.Action, in.Name+" "+in.Start, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	okJSON(w)
}

func (a *App) hStartup(w http.ResponseWriter, r *http.Request, c *Ctx) {
	// all=1 (1.0.5) also gives the operating system's own entries and the services that start
	// with Windows; an older screen asks without it and gets neither
	all := r.URL.Query().Get("all") == "1"
	items := listStartup()
	if all {
		items = append(items, startupServices()...)
	} else {
		items = slices.DeleteFunc(items, func(i StartupItem) bool { return i.OS })
	}
	sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	writeJSON(w, 200, map[string]any{"items": items, "os": startupOSName()})
}

func (a *App) hStartupAction(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID     string
		Enable bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := startupAction(in.ID, in.Enable)
	a.auditLog(c, "startup.set", fmt.Sprintf("%s enabled=%v", in.ID, in.Enable), err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	okJSON(w)
}
