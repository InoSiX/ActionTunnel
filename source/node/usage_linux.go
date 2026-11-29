//go:build linux

package main

import "syscall"

// virtualFS reports kernel and memory file systems (/proc, /sys, /dev, cgroups...). Their
// files have made-up sizes (/proc/kcore reports 128 TB), so Disk usage does not count them.
func virtualFS(p string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(p, &st) != nil {
		return false
	}
	switch uint64(st.Type) {
	case 0x9fa0, // proc
		0x62656572, // sysfs
		0x1cd1,     // devpts
		0x27e0eb,   // cgroup
		0x63677270, // cgroup2
		0x64626720, // debugfs
		0x73636673, // securityfs
		0x74726163, // tracefs
		0xcafe4a11, // bpf
		0x6165676c, // pstore
		0x62656570, // configfs
		0x65735543, // fusectl
		0x19800202, // mqueue
		0xde5e81e4, // efivarfs
		0x42494e4d: // binfmt_misc
		return true
	}
	return p == "/dev" || p == "/proc" || p == "/sys" || p == "/run"
}
