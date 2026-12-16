//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// procMemDetail reads VmSize (virtual/requested) and VmSwap from /proc/<pid>/status.
func procMemDetail(pid int) (virt, swap uint64) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0, 0
	}
	for _, ln := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(ln, "VmSize:"):
			if f := strings.Fields(ln); len(f) >= 2 {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				virt = v * 1024
			}
		case strings.HasPrefix(ln, "VmSwap:"):
			if f := strings.Fields(ln); len(f) >= 2 {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				swap = v * 1024
			}
		}
	}
	return virt, swap
}

// readRecentOOMLines returns recent kernel log lines mentioning OOM kills, if dmesg is readable.
func readRecentOOMLines() []string {
	out, err := runCmd(2*time.Second, "dmesg", "-T")
	if err != nil {
		out, err = runCmd(2*time.Second, "dmesg")
		if err != nil {
			return nil
		}
	}
	var lines []string
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "Killed process ") {
			lines = append(lines, ln)
		}
	}
	return lines
}
