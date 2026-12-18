//go:build !windows

package main

import (
	"os"
	"os/exec"
)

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
