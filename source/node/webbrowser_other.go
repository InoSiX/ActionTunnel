//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// devicePlatformVersion returns the Chromium UA-CH platformVersion for this OS.
func devicePlatformVersion() string {
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			v := strings.TrimSpace(string(raw))
			if i := strings.IndexAny(v, "-+"); i > 0 {
				v = v[:i]
			}
			if v != "" {
				return v
			}
		}
		return "6.0.0"
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
		return "14.0.0"
	}
	return ""
}

// canShowBrowserWindow: a desktop this process can open windows on.
func canShowBrowserWindow() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// launchBrowser starts the browser; args gets where the kept profile may go ("" for none).
func launchBrowser(path string, args func(profileBase string) []string) (*os.Process, error) {
	base, _ := os.UserCacheDir()
	cmd := exec.Command(path, args(base)...)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}
