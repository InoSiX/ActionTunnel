//go:build windows

package main

import (
	"encoding/base64"
	"fmt"
	"path/filepath"
)

// rtcAgentSession: the console session the agent would run in (-1: none, or no agent program).
func (a *App) rtcAgentSession() int {
	if !fileExists(filepath.Join(a.exeDir, "ActionTunnel.Desktop.exe")) {
		return -1
	}
	return consoleSession()
}

// rtcStartAgent starts the SYSTEM capture and input agent for one session (0.7.0) and
// returns the function that ends it.
func (a *App) rtcStartAgent(sid string, port int, opts []byte, viewer string, session int) (func(), error) {
	exe := filepath.Join(a.exeDir, "ActionTunnel.Desktop.exe")
	args := fmt.Sprintf("--rtc-agent --sid %s --port %d --opts %s --viewer %s", sid, port,
		base64.StdEncoding.EncodeToString(opts), base64.StdEncoding.EncodeToString([]byte(viewer)))
	h, err := startAgentInSession(exe, args, uint32(session))
	if err != nil {
		return nil, err
	}
	return func() { stopAgent(h) }, nil
}
