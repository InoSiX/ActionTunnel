//go:build !linux && !windows

package main

import (
	"errors"
	"io"
	"net"
)

func setTOS(t *net.TCPConn, tos int) {}

func usbEnumerate() ([]usbLocalDev, string) { return nil, "USB over IP needs Windows or Linux" }

func usbSupport() map[string]any {
	return map[string]any{"canShare": false, "canUse": false, "shareWhy": "USB over IP needs Windows or Linux", "useWhy": "USB over IP needs Windows or Linux"}
}

func usbExportLocal(stream io.ReadWriteCloser, busid string) (func(), error) {
	return nil, errors.New("USB over IP needs Windows or Linux")
}

func usbAttachLocal(stream io.ReadWriteCloser, busid, mode string) (func(), error) {
	return nil, errNoVirtualUSB
}

// usbStartup: nothing to clean up here (the kernel driver is given back when a share ends).
func usbStartup(dir string) {}

func patchUsbipd() {} // usbipd-win is a Windows program
