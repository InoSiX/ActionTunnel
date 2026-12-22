package main

import (
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func clusterSize(string) int64 { return 0 }

func fileMeta(p string, fi os.FileInfo, _ int64) itemMeta {
	m := itemMeta{onDisk: fi.Size(), readOnly: fi.Mode().Perm()&0222 == 0, hidden: strings.HasPrefix(fi.Name(), ".")}
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		m.onDisk = int64(s.Blocks) * 512
		m.accessed = int64(s.Atim.Sec)
	}
	// the creation time, where the kernel and the file system keep one
	var x unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &x) == nil && x.Mask&unix.STATX_BTIME != 0 {
		m.created = x.Btime.Sec
	}
	return m
}
