package main

// The system's limit on watched folders. Linux watches one folder per watch and many systems
// allow only 8,192 (DSM), far fewer than a large drive has. It is raised by the process
// itself when it is root, else by the DSM root helper; a restart of the system resets it.

import (
	"os"
	"strconv"
	"strings"
)

// inotifyWatchesWant: a ceiling, not a reservation (only watches in use take memory, about
// 1 KB each).
const inotifyWatchesWant = 524288

var inotifyWatchesFile = "/proc/sys/fs/inotify/max_user_watches"

// inotifyWatchLimit is the current limit; 0 when unknown.
func inotifyWatchLimit() int {
	b, err := os.ReadFile(inotifyWatchesFile)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// raiseInotifyWatchLimit raises the limit to inotifyWatchesWant; it never lowers it. Needs root.
func raiseInotifyWatchLimit() error {
	if n := inotifyWatchLimit(); n == 0 || n >= inotifyWatchesWant {
		return nil
	}
	return os.WriteFile(inotifyWatchesFile, []byte(strconv.Itoa(inotifyWatchesWant)), 0o644)
}

// raiseInotifyWatches lifts the limit where it may: itself when root, else through the DSM
// root helper. Reports whether the limit went up.
func (a *App) raiseInotifyWatches() bool {
	before := inotifyWatchLimit()
	if before == 0 || before >= inotifyWatchesWant {
		return false
	}
	if os.Geteuid() == 0 {
		if err := raiseInotifyWatchLimit(); err != nil {
			logf("index: cannot raise the watched folder limit: %v", err)
		}
	} else if a != nil && dsmHelperReachable(a.dir) {
		if resp, err := dsmHelperCall(a.dir, dsmHelperReq{Op: "inotify_watches"}); err != nil || !resp.OK {
			logf("index: DSM helper could not raise the watched folder limit: %v %s", err, resp.Error)
		}
	}
	after := inotifyWatchLimit()
	if after > before {
		logf("index: raised the watched folder limit from %d to %d", before, after)
	}
	return after > before
}
