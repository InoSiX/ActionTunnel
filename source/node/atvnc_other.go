//go:build !linux && !windows

package main

import (
	"errors"
	"net"
)

// Action Tunnel VNC is for Windows, Linux and Raspberry Pi devices.
var vncBuiltinOS = false

func vncOpenCapture() (vncCapturer, error) {
	return nil, errors.New("Action Tunnel VNC runs on Linux")
}

func vncSharedInput() (vncInput, error) { return nil, errors.New("no input on this system") }

func vncOtherServer() bool { return false }

func vncProbeScreen() (string, error) { return "", errors.New("no screen on this system") }

func vncServeConn(conn net.Conn, mode, password string, trust bool, onShown func(int)) error {
	return vncServeInProcess(conn, mode, password, trust, onShown)
}

func vncRunHelper(string) {}

const vncPickScreens = false
