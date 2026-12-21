//go:build !windows

package main

// rtcHasHWHevc: H.265 for the remote screen needs the Windows app's hardware encoder.
func rtcHasHWHevc() (bool, string) { return false, "H.265 needs Windows" }
