//go:build linux

package main

import (
	"io/fs"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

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

// inotify watches one folder at a time (it is not recursive): every folder of the tree is
// added as it is read. When the system's limit is reached (fs.inotify.max_user_watches) the
// tree is read again in full now and then instead.
type inotifyWatch struct {
	t    *liveTree
	fd   int
	f    *os.File
	mu   sync.Mutex
	rels map[int32]string
	full bool
	at   int // the limit when it was reached
}

// inotifyAddWatch is a variable so that tests can stand in for the system.
var inotifyAddWatch = unix.InotifyAddWatch

const inotifyMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_CLOSE_WRITE | unix.IN_DONT_FOLLOW | unix.IN_EXCL_UNLINK | unix.IN_ONLYDIR

func startTreeWatch(t *liveTree) treeWatcher {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil
	}
	w := &inotifyWatch{t: t, fd: fd, f: os.NewFile(uintptr(fd), "inotify"), rels: map[int32]string{}}
	go w.read()
	return w
}

func (w *inotifyWatch) addDir(rel, abs string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.full {
		return false
	}
	wd, err := inotifyAddWatch(w.fd, abs, inotifyMask)
	if err == unix.ENOSPC {
		// raise the limit and try once more; another folder's tree may have raised it already
		w.t.a.raiseInotifyWatches()
		wd, err = inotifyAddWatch(w.fd, abs, inotifyMask)
	}
	if err != nil {
		if err == unix.ENOSPC {
			w.full, w.at = true, inotifyWatchLimit()
			inotifyFull.Add(1)
			return false
		}
		return true // unreadable folder: nothing to watch there
	}
	w.rels[int32(wd)] = rel
	return true
}

// retry: the limit was raised since this watch ran into it (by the DSM helper starting late,
// or by hand), so folders can be added again. The caller reads the tree again to add them.
func (w *inotifyWatch) retry() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.full || inotifyWatchLimit() <= w.at {
		return false
	}
	w.full = false
	inotifyFull.Add(-1)
	return true
}

func (w *inotifyWatch) close() {
	w.mu.Lock()
	if w.full {
		w.full = false
		inotifyFull.Add(-1)
	}
	w.mu.Unlock()
	w.f.Close()
}

func (w *inotifyWatch) read() {
	buf := make([]byte, 256*1024)
	for {
		n, err := w.f.Read(buf)
		if err != nil {
			return // closed
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
			name := ""
			if ev.Len > 0 {
				b := buf[off+unix.SizeofInotifyEvent : off+unix.SizeofInotifyEvent+int(ev.Len)]
				for i, c := range b {
					if c == 0 {
						b = b[:i]
						break
					}
				}
				name = string(b)
			}
			off += unix.SizeofInotifyEvent + int(ev.Len)
			switch {
			case ev.Mask&unix.IN_Q_OVERFLOW != 0:
				w.t.lost()
			case ev.Mask&unix.IN_IGNORED != 0:
				w.mu.Lock()
				delete(w.rels, ev.Wd)
				w.mu.Unlock()
			case name != "":
				w.mu.Lock()
				rel, ok := w.rels[ev.Wd]
				w.mu.Unlock()
				if ok {
					if rel != "" {
						name = rel + "/" + name
					}
					w.t.queue(name)
				}
			}
		}
	}
}

// devOf: the device (disk) a file is on, to stay on one volume.
func devOf(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}
