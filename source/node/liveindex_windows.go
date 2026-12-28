//go:build windows

package main

import (
	"io/fs"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// statExtra: on Windows the size in the folder listing is used as is (asking each file for
// its allocated size would cost a call per file); NTFS hard links are rare in shared folders.
func statExtra(fi fs.FileInfo) (disk int64, id fileID, multi bool) { return fi.Size(), id, false }

var procSetThreadPriority = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadPriority")

// runLowPriority runs fn on a thread in background mode (low processor, disk and memory
// priority), so reading a big folder never slows what the PC is doing. The thread ends
// with fn (a locked thread is not reused).
func runLowPriority(fn func()) {
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // never unlocked: the thread exits with the goroutine
		procSetThreadPriority.Call(uintptr(windows.CurrentThread()), 0x00010000 /* THREAD_MODE_BACKGROUND_BEGIN */)
		defer close(done)
		fn()
	}()
	<-done
}

// One ReadDirectoryChangesW on the folder sees everything below it. When its buffer
// overflows Windows says so (no bytes, or ERROR_NOTIFY_ENUM_DIR) and the folder is read
// again in full.
type rdcWatch struct {
	t    *liveTree
	h    windows.Handle
	ev   windows.Handle
	quit windows.Handle
	done chan struct{}
}

func startTreeWatch(t *liveTree) treeWatcher {
	p, err := windows.UTF16PtrFromString(t.f.Path)
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil
	}
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(ev)
		windows.CloseHandle(h)
		return nil
	}
	w := &rdcWatch{t: t, h: h, ev: ev, quit: quit, done: make(chan struct{})}
	go w.read()
	return w
}

func (w *rdcWatch) addDir(rel, abs string) bool { return true }

func (w *rdcWatch) retry() bool { return false }

func (w *rdcWatch) close() {
	windows.SetEvent(w.quit)
	<-w.done
}

func (w *rdcWatch) read() {
	defer func() {
		windows.CloseHandle(w.h)
		windows.CloseHandle(w.ev)
		windows.CloseHandle(w.quit)
		close(w.done)
	}()
	// 64 KB: the most a notice buffer can be on a network share
	buf := make([]uint32, 16*1024)
	const filter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	for {
		ov := windows.Overlapped{HEvent: w.ev}
		windows.ResetEvent(w.ev)
		err := windows.ReadDirectoryChanges(w.h, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*4), true, filter, nil, &ov, 0)
		if err != nil && err != windows.ERROR_IO_PENDING {
			w.stopWatching()
			return
		}
		r, _ := windows.WaitForMultipleObjects([]windows.Handle{w.ev, w.quit}, false, windows.INFINITE)
		if r != windows.WAIT_OBJECT_0 {
			windows.CancelIoEx(w.h, &ov)
			var n uint32
			windows.GetOverlappedResult(w.h, &ov, &n, true)
			return
		}
		var n uint32
		if err := windows.GetOverlappedResult(w.h, &ov, &n, false); err != nil {
			if err == windows.ERROR_NOTIFY_ENUM_DIR {
				w.t.lost()
				continue
			}
			w.stopWatching() // the folder went away, or the share dropped
			return
		}
		if n == 0 {
			w.t.lost() // overflow: the notices did not fit
			continue
		}
		b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), n)
		for off := uint32(0); off+12 <= n; {
			next := *(*uint32)(unsafe.Pointer(&b[off]))
			ln := *(*uint32)(unsafe.Pointer(&b[off+8])) / 2
			if off+12+ln*2 > n {
				break
			}
			name := utf16.Decode(unsafe.Slice((*uint16)(unsafe.Pointer(&b[off+12])), ln))
			w.t.queue(string(name))
			if next == 0 {
				break
			}
			off += next
		}
	}
}

// stopWatching: notices are no longer coming; the tree is read again now and then instead.
func (w *rdcWatch) stopWatching() {
	w.t.watching.Store(false)
	w.t.lost()
	// wait for close so it can release the handles once
	windows.WaitForSingleObject(w.quit, windows.INFINITE)
}

// devOf: on Windows other volumes inside a drive are mount points (reparse points), which
// are skipped anyway.
func devOf(fi fs.FileInfo) uint64 { return 0 }
