//go:build linux

package main

import (
	"errors"
	"net"
	"os"
)

// Synology has no desktop: the built-in server is for Linux PCs and Raspberry Pis.
var vncBuiltinOS = osName() != "synology" && !isDSM() && os.Getenv("AT_VNC_OFF") != "1"

// vncOpenCapture: the signed-in Wayland desktop first (it says what changed), else the
// display controller's own buffer (X11, console).
func vncOpenCapture() (vncCapturer, error) {
	wc, werr := openWaylandCapture()
	if werr == nil {
		return wc, nil
	}
	kc, kerr := openKMSCapture()
	if kerr == nil {
		return kc, nil
	}
	return nil, errors.New("can't see the screen. Wayland: " + werr.Error() + "; KMS: " + kerr.Error())
}

// a Linux device's own wayvnc and the like are replaced unless switched back
func vncOtherServer() bool { return false }

func vncProbeScreen() (string, error) {
	cp, err := vncOpenCapture()
	if err != nil {
		return "", err
	}
	defer cp.Close()
	return cp.Name(), nil
}

func vncServeConn(conn net.Conn, mode, password string, trust bool, onShown func(int)) error {
	return vncServeInProcess(conn, mode, password, trust, onShown)
}

func vncRunHelper(string) {}

// the Linux captures see one screen
const vncPickScreens = false
