//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// vncInstalled: the VNC server installed on this PC, by its service (the usual way they run)
// or its program file, or "" when none is. TightVNC 4 keeps tvnserver.exe and the tvnserver
// service of version 2.
func vncInstalled() string {
	services := []struct{ svc, name string }{
		{"tvnserver", "TightVNC"}, {"vncserver", "RealVNC"}, {"uvnc_service", "UltraVNC"},
		{"TigerVNC", "TigerVNC"}, {"WinVNC4", "TigerVNC"}, {"tigervnc", "TigerVNC"},
	}
	for _, s := range services {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+s.svc, registry.QUERY_VALUE); err == nil {
			k.Close()
			return s.name
		}
	}
	files := []struct{ path, name string }{
		{`TightVNC\tvnserver.exe`, "TightVNC"}, {`RealVNC\VNC Server\vncserver.exe`, "RealVNC"},
		{`uvnc bvba\UltraVNC\winvnc.exe`, "UltraVNC"}, {`UltraVNC\winvnc.exe`, "UltraVNC"},
		{`TigerVNC Server\winvnc4.exe`, "TigerVNC"}, {`TigerVNC\winvnc4.exe`, "TigerVNC"},
	}
	for _, dir := range programDirs() {
		for _, f := range files {
			if fileExists(filepath.Join(dir, f.path)) {
				return f.name
			}
		}
	}
	// the uninstall list, for anything else called "... VNC Server"
	for _, root := range []string{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, root, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, root+`\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			dn, _, _ := sk.GetStringValue("DisplayName")
			sk.Close()
			l := strings.ToLower(dn)
			if strings.Contains(l, "tightvnc") {
				return "TightVNC"
			}
			if strings.Contains(l, "vnc") && strings.Contains(l, "server") {
				return strings.TrimSpace(dn)
			}
		}
	}
	return ""
}

func programDirs() []string {
	seen, out := map[string]bool{}, []string{}
	for _, v := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(v); d != "" && !seen[strings.ToLower(d)] {
			seen[strings.ToLower(d)] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		out = []string{`C:\Program Files`, `C:\Program Files (x86)`}
	}
	return out
}

func piConnectState() string { return "" }

func isRaspberryPi() bool { return false }
