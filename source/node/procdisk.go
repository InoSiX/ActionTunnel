package main

import "encoding/binary"

// Layout of NtQuerySystemInformation(SystemFullProcessInformation) on 64-bit Windows: for each
// process a SYSTEM_PROCESS_INFORMATION header, one SYSTEM_EXTENDED_THREAD_INFORMATION per thread,
// then SYSTEM_PROCESS_INFORMATION_EXTENSION, which starts with PROCESS_DISK_COUNTERS.
const (
	procInfoHead   = 0x100
	procInfoThread = 0x88
	procInfoPID    = 0x50
)

// parseProcDisk returns the bytes each process has read from and written to disk. The plain
// per-process I/O counters also count pipes (the remote screen's pictures going to ffmpeg showed
// as hundreds of MB/s of "disk"); these counters do not.
func parseProcDisk(buf []byte) map[int]uint64 {
	out := map[int]uint64{}
	le := binary.LittleEndian
	for off := 0; off+procInfoHead <= len(buf); {
		e := buf[off:]
		next := int(le.Uint32(e))
		ext := procInfoHead + int(le.Uint32(e[4:]))*procInfoThread
		end := len(e)
		if next > 0 && next < end {
			end = next
		}
		if ext >= 0 && ext+16 <= end {
			out[int(le.Uint64(e[procInfoPID:]))] = le.Uint64(e[ext:]) + le.Uint64(e[ext+8:])
		}
		if next <= 0 {
			break
		}
		off += next
	}
	return out
}
