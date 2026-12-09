//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// vncInstalled: the VNC server installed on this Linux device or Raspberry Pi, or "".
// Raspberry Pi OS Bookworm turns on wayvnc (Wayland) from raspi-config; older ones RealVNC.
func vncInstalled() string {
	for _, b := range []struct{ bin, name string }{
		{"wayvnc", "wayvnc"}, {"vncserver-x11", "RealVNC"}, {"vncserver-x11-serviced", "RealVNC"},
		{"x11vnc", "x11vnc"}, {"x0vncserver", "TigerVNC"}, {"Xvnc", "TigerVNC"}, {"tigervncserver", "TigerVNC"},
	} {
		if _, err := exec.LookPath(b.bin); err == nil {
			return b.name
		}
		for _, d := range []string{"/usr/bin", "/usr/sbin", "/usr/local/bin"} {
			if fileExists(filepath.Join(d, b.bin)) {
				return b.name
			}
		}
	}
	return ""
}

// piConnectState: Raspberry Pi Connect (rpi-connect or rpi-connect-lite): "on" while its
// daemon runs for some user, "off" when installed but not running, "" when not installed.
func piConnectState() string {
	if !fileExists("/usr/bin/rpi-connect") {
		return ""
	}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		if e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "rpi-connectd") {
			return "on"
		}
	}
	return "off"
}

func isRaspberryPi() bool {
	b, _ := os.ReadFile("/proc/device-tree/model")
	return strings.Contains(string(b), "Raspberry Pi")
}
