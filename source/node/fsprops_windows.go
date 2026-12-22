package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	procCompressedSize = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCompressedFileSizeW")
	procDiskFreeSpaceW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceW")
)

// clusterSize is the allocation unit of the volume that holds p (0 when not known).
func clusterSize(p string) int64 {
	root, err := syscall.UTF16PtrFromString(filepath.VolumeName(p) + `\`)
	if err != nil {
		return 0
	}
	var sectors, bytesPer, free, total uint32
	if r, _, _ := procDiskFreeSpaceW.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&sectors)), uintptr(unsafe.Pointer(&bytesPer)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total))); r == 0 {
		return 0
	}
	return int64(sectors) * int64(bytesPer)
}

func fileMeta(p string, fi os.FileInfo, cluster int64) itemMeta {
	m := itemMeta{onDisk: fi.Size()}
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		m.created = d.CreationTime.Nanoseconds() / 1e9
		m.accessed = d.LastAccessTime.Nanoseconds() / 1e9
		m.readOnly = !fi.IsDir() && d.FileAttributes&syscall.FILE_ATTRIBUTE_READONLY != 0
		m.hidden = d.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
	}
	if fi.IsDir() {
		return m
	}
	// compressed and sparse files take less than their size; then whole clusters
	if name, err := syscall.UTF16PtrFromString(p); err == nil {
		var high uint32
		low, _, e := procCompressedSize.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&high)))
		if uint32(low) != 0xFFFFFFFF || e == syscall.Errno(0) {
			m.onDisk = int64(high)<<32 | int64(uint32(low))
		}
	}
	if cluster > 0 {
		m.onDisk = (m.onDisk + cluster - 1) / cluster * cluster
	}
	return m
}
