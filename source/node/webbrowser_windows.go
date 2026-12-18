package main

import (
	"os"
	"os/exec"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// canShowBrowserWindow: the app itself runs on a desktop, or the service has a signed-in
// person at the console whose desktop the browser can open on.
func canShowBrowserWindow() bool {
	if !runningAsService {
		return true
	}
	tok, err := consoleUserToken()
	if err != nil {
		return false
	}
	tok.Close()
	return true
}

func consoleUserToken() (windows.Token, error) {
	sid, _, _ := procWTSGetActiveConsoleSessn.Call()
	if uint32(sid) == 0xFFFFFFFF {
		return 0, os.ErrNotExist
	}
	var tok windows.Token
	if err := windows.WTSQueryUserToken(uint32(sid), &tok); err != nil {
		return 0, err
	}
	return tok, nil
}

// launchBrowser starts the browser. The service starts it as the person signed in at the
// console, on their desktop (a browser running as SYSTEM in session 0 is nothing a site would
// ever see), with its kept profile in their local app data.
func launchBrowser(path string, args func(profileBase string) []string) (*os.Process, error) {
	if !runningAsService {
		base, _ := os.UserCacheDir()
		cmd := exec.Command(path, args(base)...)
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return cmd.Process, nil
	}
	tok, err := consoleUserToken()
	if err != nil { // nobody signed in: headless, as the service
		base, _ := os.UserCacheDir()
		cmd := exec.Command(path, args(base)...)
		hideWindow(cmd)
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return cmd.Process, nil
	}
	defer tok.Close()
	var env uintptr
	base := ""
	if r, _, _ := procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&env)), uintptr(tok), 0); r != 0 {
		defer procDestroyEnvironmentBlock.Call(env)
		base = envBlockGet(env, "LOCALAPPDATA")
	}
	a := args(base)
	q := []string{windows.EscapeArg(path)}
	for _, x := range a {
		q = append(q, windows.EscapeArg(x))
	}
	cmd, _ := windows.UTF16PtrFromString(strings.Join(q, " "))
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(tok, nil, cmd, nil, nil, false, windows.CREATE_UNICODE_ENVIRONMENT, (*uint16)(unsafe.Pointer(env)), nil, &si, &pi); err != nil {
		return nil, err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return os.FindProcess(int(pi.ProcessId))
}

// envBlockGet reads one variable from a Windows environment block (NAME=value\0...\0\0).
func envBlockGet(block uintptr, name string) string {
	p := block
	for {
		var u []uint16
		for {
			c := *(*uint16)(unsafe.Pointer(p))
			p += 2
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		if len(u) == 0 {
			return ""
		}
		kv := windows.UTF16ToString(u)
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, name) {
			return v
		}
	}
}
