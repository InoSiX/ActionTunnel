//go:build linux

package main

import (
	"io/fs"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

// statExtra: the space a file takes on disk (allocated blocks: a sparse file counts what it
// really uses) and, for a file with several hard links, its identity so it is counted once.
func statExtra(fi fs.FileInfo) (disk int64, id fileID, multi bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fi.Size(), id, false
	}
	return int64(st.Blocks) * 512, fileID{uint64(st.Dev), uint64(st.Ino)}, st.Nlink > 1
}

// runLowPriority runs fn on a thread of its own with idle disk priority and the lowest
// processor priority, so reading a big folder never slows what the device is doing. The
// thread ends with fn (a locked thread is not reused).
func runLowPriority(fn func()) {
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // never unlocked: the thread exits with the goroutine
		tid := unix.Gettid()
		unix.Setpriority(unix.PRIO_PROCESS, tid, 19)
		unix.Syscall(unix.SYS_IOPRIO_SET, 1 /* IOPRIO_WHO_PROCESS: a thread id */, uintptr(tid), 3<<13 /* IOPRIO_CLASS_IDLE */)
		defer close(done)
		fn()
	}()
	<-done
}

// startTreeWatch: none on Linux. inotify needs a watch, and kernel memory, for every folder
// whether anyone looks or not, and the system caps how many there may be (8192 on Synology
// DSM). The saved index is checked when it is looked at instead (ixcheck.go).
func startTreeWatch(t *liveTree) treeWatcher { return nil }

// devOf: the device (disk) a file is on, to stay on one volume.
func devOf(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}
