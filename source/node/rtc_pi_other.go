//go:build !linux

package main

func (a *App) rtcPiReady() (bool, string) { return false, "" }

func (a *App) rtcPiStart(s *rtcSession, ov map[string]any, who string) {}
