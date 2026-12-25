//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// killTree: cancelling also ends what the program started (deno, ffmpeg).
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
