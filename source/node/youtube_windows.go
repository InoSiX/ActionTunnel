package main

import (
	"os/exec"
	"strconv"
)

// killTree: cancelling also ends what the program started (yt-dlp.exe unpacks itself and runs
// as a child of the process started here, and runs deno and ffmpeg).
func killTree(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		hideWindow(k)
		if k.Run() != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
