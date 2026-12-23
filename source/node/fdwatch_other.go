//go:build !linux

package main

// Windows has no small per-process limit on open files.
func fdWatchLoop() {}
