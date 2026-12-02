//go:build windows

package main

import (
	"encoding/base64"
	"fmt"
	"log"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows/registry"
)

var sasOnce sync.Once

// ensureSAS (0.7.4, open question 28): Windows answers a program's Ctrl+Alt+Del (SendSAS)
// only when the SoftwareSASGeneration policy allows services to send it. The remote screen's
// agent is such a service program, so the policy is set to 1 (services) the first time a
// screen is shared, unless an administrator set it already (1 or 3 are left as they are; 0 or
// missing becomes 1). Group Policy, where it is managed, wins at its next refresh.
func ensureSAS() {
	sasOnce.Do(func() {
		k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			log.Printf("remote screen: Ctrl+Alt+Del policy not readable: %v", err)
			return
		}
		defer k.Close()
		if v, _, err := k.GetIntegerValue("SoftwareSASGeneration"); err == nil && (v == 1 || v == 3) {
			return
		}
		if err := k.SetDWordValue("SoftwareSASGeneration", 1); err != nil {
			log.Printf("remote screen: Ctrl+Alt+Del policy not set: %v", err)
			return
		}
		log.Printf("remote screen: allowed services to send Ctrl+Alt+Del (SoftwareSASGeneration=1)")
	})
}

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
	ensureSAS()
	exe := filepath.Join(a.exeDir, "ActionTunnel.Desktop.exe")
	args := fmt.Sprintf("--rtc-agent --sid %s --port %d --opts %s --viewer %s", sid, port,
		base64.StdEncoding.EncodeToString(opts), base64.StdEncoding.EncodeToString([]byte(viewer)))
	h, err := startAgentInSession(exe, args, uint32(session))
	if err != nil {
		return nil, err
	}
	return func() { stopAgent(h) }, nil
}
