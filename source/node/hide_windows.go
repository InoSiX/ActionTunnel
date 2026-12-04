//go:build windows

package main

import "syscall"

// hideFile / showFile set or clear the hidden attribute (0.8.0, a video's bookmarks).
func hideFile(p string) { setHidden(p, true) }
func showFile(p string) { setHidden(p, false) }

func setHidden(p string, on bool) {
	u, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return
	}
	at, err := syscall.GetFileAttributes(u)
	if err != nil {
		return
	}
	if on {
		at |= syscall.FILE_ATTRIBUTE_HIDDEN
	} else {
		at &^= syscall.FILE_ATTRIBUTE_HIDDEN
	}
	syscall.SetFileAttributes(u, at)
}
