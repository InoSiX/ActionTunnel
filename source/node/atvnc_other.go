//go:build !linux

package main

import "errors"

// Action Tunnel VNC is for Linux devices and Raspberry Pis; Windows has WebRTC (rtc.go).
var vncBuiltinOS = false

func vncOpenCapture() (vncCapturer, error) {
	return nil, errors.New("Action Tunnel VNC runs on Linux")
}

func vncSharedInput() (vncInput, error) { return nil, errors.New("no input on this system") }
