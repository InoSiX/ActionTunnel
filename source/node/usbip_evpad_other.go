//go:build !linux

package main

import (
	"errors"
	"io"
)

// A controller on a Windows PC is sent by the Windows app instead (views-usb.js padForward).
func usbOpenEvPad(dev *usbLocalDev) (io.ReadCloser, *evPad, error) {
	return nil, nil, errors.New("not on this system")
}

func usbReadEvent(r io.Reader) (typ, code uint16, v int32, err error) { return 0, 0, 0, io.EOF }
