//go:build linux

package main

import (
	"errors"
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
