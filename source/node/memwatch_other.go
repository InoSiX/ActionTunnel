//go:build !linux

package main

func procMemDetail(pid int) (virt, swap uint64) { return 0, 0 }

func readRecentOOMLines() []string { return nil }
