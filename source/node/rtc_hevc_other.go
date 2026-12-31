//go:build !windows

package main

// rtcHasHWHevc: H.265 for the remote screen needs the Windows app's hardware encoder.
func rtcHasHWHevc() (bool, string) { return false, "H.265 needs Windows" }

// rtcHasHWAV1: native zero-copy AV1 needs the Windows app's hardware encoder.
func rtcHasHWAV1() (bool, string) { return false, "native AV1 needs Windows" }

// rtcNativeCodecs: hardware zero-copy codecs detected on this PC (none on non-Windows).
func rtcNativeCodecs() []string { return nil }
