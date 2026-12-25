package main

// usbipd-win 5.3.0 times a high-speed device's isochronous transfers as full-speed ones, so a
// webcam shared from that PC gives no picture. No usbipd-win release has the fix yet, so the
// Windows installer carries usbipd.exe 5.3.0 with it (source/thirdparty/usbipd-win) and this
// puts it in place of the original. Only builds listed here are replaced: a newer usbipd-win is
// left as it is.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

var usbipdReplaceable = map[string]bool{
	// usbipd-win 5.3.0 x64, as released
	"78fd94ca4125db7407c77bd7b985971a1ac95705a331401976f748770035325b": true,
}

func fileSHA256(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// usbipdInUse: does "usbipd state" say another PC has one of the devices right now?
func usbipdInUse(state []byte) bool {
	var s struct {
		Devices []struct {
			ClientIPAddress *string
		}
	}
	if json.Unmarshal(state, &s) != nil {
		return true // unknown: leave the service running
	}
	for _, d := range s.Devices {
		if d.ClientIPAddress != nil && strings.TrimSpace(*d.ClientIPAddress) != "" {
			return true
		}
	}
	return false
}

// swapUsbipd puts patched in place of target, keeping the original beside it. stop and start
// run the usbipd service; it is started again whatever happens in between.
func swapUsbipd(target, patched string, stop, start func() error) (err error) {
	b, err := os.ReadFile(patched)
	if err != nil {
		return err
	}
	fresh := target + ".new"
	if err := os.WriteFile(fresh, b, 0o755); err != nil {
		return err
	}
	defer os.Remove(fresh)
	if err := stop(); err != nil {
		return err
	}
	defer func() {
		if e := start(); e != nil {
			err = errors.Join(err, e)
		}
	}()
	orig := target + ".original"
	os.Remove(orig)
	if err := os.Rename(target, orig); err != nil {
		return err
	}
	if err := os.Rename(fresh, target); err != nil {
		return errors.Join(err, os.Rename(orig, target))
	}
	return nil
}
