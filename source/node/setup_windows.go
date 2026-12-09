//go:build windows

package main

// Remote updates on Windows run the signed release's installer (ActionTunnel-Setup.exe)
// silently. It is started detached from the service, because it stops the service
// (which saves everyone's sessions first), replaces the files and starts it again.
// The new service then brings the tray app back on the desktop of whoever is signed in.

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const trayMarker = "relaunch-tray"

// runInstaller starts the downloaded installer silently, outside the service's process tree.
func (a *App) runInstaller(path string) error {
	os.WriteFile(filepath.Join(a.dir, trayMarker), []byte(time.Now().Format(time.RFC3339)), 0o600)
	start := func(flags uint32) error {
		c := exec.Command(path, "/S")
		c.Dir = filepath.Dir(path)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		return c.Start()
	}
	const breakaway = 0x01000000 // CREATE_BREAKAWAY_FROM_JOB
	base := uint32(windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP)
	if err := start(base | breakaway); err != nil {
		return start(base)
	}
	return nil
}

// relaunchTray: after a remote update, start the tray app again in the session of the
// person at the screen (the installer closed it). Runs once, at service start.
func (a *App) relaunchTray() {
	m := filepath.Join(a.dir, trayMarker)
	st, err := os.Stat(m)
	if err != nil {
		return
	}
	os.Remove(m)
	if time.Since(st.ModTime()) > time.Hour || !runningAsService {
		return
	}
	time.Sleep(10 * time.Second) // the tray may still come back by itself (Run key at sign-in)
	if a.helper.connected() {
		return
	}
	tray := filepath.Join(a.exeDir, "ActionTunnel.Desktop.exe")
	if !fileExists(tray) {
		return
	}
	if err := startInUserSession(tray, "--tray"); err != nil {
		logf("could not start the tray app after the update: %v", err)
	} else {
		logf("tray app started again after the update")
	}
}

var (
	procWTSGetActiveConsoleSessn = windows.NewLazySystemDLL("kernel32.dll").NewProc("WTSGetActiveConsoleSessionId")
	userenv                      = windows.NewLazySystemDLL("userenv.dll")
	procCreateEnvironmentBlock   = userenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock  = userenv.NewProc("DestroyEnvironmentBlock")
)

// startInUserSession runs a program as the user signed in at the console, on their desktop.
func startInUserSession(exe, args string) error {
	sid, _, _ := procWTSGetActiveConsoleSessn.Call()
	if uint32(sid) == 0xFFFFFFFF {
		return os.ErrNotExist
	}
	var tok windows.Token
	if err := windows.WTSQueryUserToken(uint32(sid), &tok); err != nil {
		return err
	}
	defer tok.Close()
	var env uintptr
	if r, _, _ := procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&env)), uintptr(tok), 0); r != 0 {
		defer procDestroyEnvironmentBlock.Call(env)
	}
	cmd, _ := windows.UTF16PtrFromString(`"` + exe + `" ` + args)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	err := windows.CreateProcessAsUser(tok, nil, cmd, nil, nil, false, windows.CREATE_UNICODE_ENVIRONMENT, (*uint16)(unsafe.Pointer(env)), dir, &si, &pi)
	if err == nil {
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(pi.Thread)
	}
	return err
}

// startAgentInSession runs a program as SYSTEM inside a desktop session (0.7.0): the remote
// screen's capture and input agent. The tray app runs as the signed-in person and Windows
// keeps it from sending keys or clicks to programs running as administrator (many games,
// FFXI among them) and from seeing the sign-in and lock screens; the agent can do both.
// It returns the process, so the service can end it with the session.
func startAgentInSession(exe, args string, session uint32) (windows.Handle, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &self); err != nil {
		return 0, err
	}
	defer self.Close()
	var tok windows.Token
	if err := windows.DuplicateTokenEx(self, windows.MAXIMUM_ALLOWED, nil, windows.SecurityIdentification, windows.TokenPrimary, &tok); err != nil {
		return 0, err
	}
	defer tok.Close()
	sid := session
	if err := windows.SetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), 4); err != nil {
		return 0, err
	}
	cmd, _ := windows.UTF16PtrFromString(`"` + exe + `" ` + args)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(tok, nil, cmd, nil, nil, false, windows.CREATE_NO_WINDOW, nil, dir, &si, &pi); err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

// stopAgent ends the remote screen's agent. 0.8.8: by the time this runs the session has closed
// the agent's WebSocket, which makes the agent release its capture device (D3D11 desktop
// duplication) and exit by itself; it gets 3 s for that before it is terminated. Terminating
// it at once cut it off while its graphics work was still being torn down.
func stopAgent(h windows.Handle) {
	if h == 0 {
		return
	}
	if ev, _ := windows.WaitForSingleObject(h, 3000); ev != windows.WAIT_OBJECT_0 {
		logf("remote screen: the agent did not end within 3 s; terminating it")
		windows.TerminateProcess(h, 0)
	}
	windows.CloseHandle(h)
}

// consoleSession: the session shown on the PC's screen, signed in or not (the sign-in screen
// has a session of its own); -1 when there is none.
func consoleSession() int {
	s := windows.WTSGetActiveConsoleSessionId()
	if s == 0xFFFFFFFF {
		return -1
	}
	return int(s)
}
