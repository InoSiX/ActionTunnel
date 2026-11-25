//go:build !windows

package main

import "errors"

func (a *App) rtcAgentSession() int { return -1 }

func (a *App) rtcStartAgent(sid string, port int, opts []byte, viewer string, session int) (func(), error) {
	return nil, errors.New("no agent on this system")
}
