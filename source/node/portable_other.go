//go:build !windows && !linux

package main

func detectPortable() bool { return false }
