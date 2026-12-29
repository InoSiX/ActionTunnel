package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// 1.0.19 had an activity called Moonlight, which is gone. A PC that shared with it may still
// have the router's ports open and Sunshine running; its file says so. This tidies up once.
var (
	moonGoneUnmap = upnpUnmap
	moonGoneStop  = func() {
		if runtime.GOOS == "windows" {
			cmd := exec.Command("net", "stop", "SunshineService")
			hideWindow(cmd)
			cmd.Run()
		}
	}
)

func (a *App) moonGone() {
	file := filepath.Join(a.dir, "moonlight.json")
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var st struct {
		User      string
		OpenUntil int64
	}
	json.Unmarshal(b, &st)
	if st.OpenUntil != 0 {
		var wg sync.WaitGroup
		for p, proto := range map[int]string{47984: "TCP", 47989: "TCP", 48010: "TCP", 47998: "UDP", 47999: "UDP", 48000: "UDP"} {
			wg.Add(1)
			go func() { defer wg.Done(); moonGoneUnmap(p, proto) }()
		}
		wg.Wait()
	}
	if st.User == "actiontunnel" { // set up by Action Tunnel, not by hand; it starts on demand only
		moonGoneStop()
	}
	os.Remove(file)
	logf("moonlight: tidied up after the removed activity")
}
