package main

// Open files watch (Linux, Synology, Raspberry Pi). Running out of open files stops the
// service from saving its database and reaching other devices, and by then nothing can
// be opened to see why. So well before the limit, what is open is written to the log.

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"
)

func fdWatchLoop() {
	var lim syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim) != nil || lim.Cur == 0 {
		return
	}
	var last time.Time
	for {
		time.Sleep(time.Minute)
		n, top := openFiles(15)
		fdNearLimit.Store(uint64(n) > lim.Cur/5*4) // limits.go
		if time.Since(last) < time.Hour {
			continue
		}
		if uint64(n) > lim.Cur/2 {
			last = time.Now()
			logf("open files: %d of %d allowed; most of them: %s", n, lim.Cur, top)
		}
	}
}

// openFiles counts this process's open files and describes the largest groups.
func openFiles(most int) (int, string) {
	const dir = "/proc/self/fd"
	list, err := os.ReadDir(dir)
	if err != nil {
		return 0, ""
	}
	// sockets are told apart by the address at the other end
	peers := map[string]string{}
	for _, f := range []string{"tcp", "tcp6", "udp", "udp6"} {
		b, _ := os.ReadFile("/proc/self/net/" + f)
		for _, l := range strings.Split(string(b), "\n") {
			if x := strings.Fields(l); len(x) > 9 {
				peers["socket:["+x[9]+"]"] = fmt.Sprintf("%s to %s state %s", f, x[2], x[3])
			}
		}
	}
	count := map[string]int{}
	for _, e := range list {
		t, err := os.Readlink(dir + "/" + e.Name())
		if err != nil {
			continue
		}
		if p, ok := peers[t]; ok {
			t = p
		} else if i := strings.Index(t, ":["); i > 0 {
			t = t[:i] // other sockets and pipes: by kind
		}
		count[t]++
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return count[keys[i]] > count[keys[j]] })
	var out []string
	for i := 0; i < len(keys) && i < most; i++ {
		out = append(out, fmt.Sprintf("%d x %s", count[keys[i]], keys[i]))
	}
	return len(list), strings.Join(out, "; ")
}
