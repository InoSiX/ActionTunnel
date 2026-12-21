//go:build windows

package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// After 1.0.3: H.265 (HEVC) for the remote screen comes from the graphics card's own encoder
// (a hardware Media Foundation encoder, used by the tray app's zero-copy path, like H.264
// Smooth). There is no software H.265 here, so the PC offers it only when Windows lists a
// hardware HEVC encoder that takes NV12.

type rtcGUID struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

type rtcMFTTypeInfo struct{ major, sub rtcGUID }

var rtcHevcOnce struct {
	sync.Once
	ok  bool
	why string
}

func rtcHasHWHevc() (bool, string) {
	rtcHevcOnce.Do(func() {
		done := make(chan struct{})
		go func() { // COM on a thread of its own
			defer close(done)
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			rtcHevcOnce.ok, rtcHevcOnce.why = rtcProbeHevc()
		}()
		<-done
		if rtcHevcOnce.ok {
			logf("remote screen: this PC has a hardware H.265 encoder")
		} else {
			logf("remote screen: no H.265 (%s)", rtcHevcOnce.why)
		}
	})
	return rtcHevcOnce.ok, rtcHevcOnce.why
}

func rtcProbeHevc() (ok bool, why string) {
	defer func() {
		if r := recover(); r != nil {
			ok, why = false, "the encoder check failed"
		}
	}()
	ole := syscall.NewLazyDLL("ole32.dll")
	mf := syscall.NewLazyDLL("mfplat.dll")
	if mf.Load() != nil {
		return false, "Media Foundation is not installed (Windows N without the Media Feature Pack?)"
	}
	coInit, coUninit, coFree := ole.NewProc("CoInitializeEx"), ole.NewProc("CoUninitialize"), ole.NewProc("CoTaskMemFree")
	hr, _, _ := coInit.Call(0, 0) // COINIT_MULTITHREADED
	if int32(hr) >= 0 {
		defer coUninit.Call()
	}
	start, shut := mf.NewProc("MFStartup"), mf.NewProc("MFShutdown")
	if hr, _, _ := start.Call(0x00020070, 1); int32(hr) < 0 { // MF_VERSION, MFSTARTUP_LITE
		return false, "Media Foundation did not start"
	}
	defer shut.Call()
	cat := rtcGUID{0xf79eac7d, 0xe545, 0x4387, [8]byte{0xbd, 0xee, 0xd6, 0x47, 0xd7, 0xbd, 0xe4, 0x2a}} // MFT_CATEGORY_VIDEO_ENCODER
	video := rtcGUID{0x73646976, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	nv12 := rtcGUID{0x3231564e, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	hevc := rtcGUID{0x43564548, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	in, out := rtcMFTTypeInfo{video, nv12}, rtcMFTTypeInfo{video, hevc}
	var acts uintptr
	var n uint32
	enum := mf.NewProc("MFTEnumEx")
	const flags = 0x4 | 0x40 // MFT_ENUM_FLAG_HARDWARE | MFT_ENUM_FLAG_SORTANDFILTER
	var r uintptr
	if runtime.GOARCH == "arm64" { // a 16-byte struct by value: two registers
		w := (*[2]uint64)(unsafe.Pointer(&cat))
		r, _, _ = enum.Call(uintptr(w[0]), uintptr(w[1]), flags, uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&acts)), uintptr(unsafe.Pointer(&n)))
	} else { // x64: by reference
		r, _, _ = enum.Call(uintptr(unsafe.Pointer(&cat)), flags, uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&acts)), uintptr(unsafe.Pointer(&n)))
	}
	if int32(r) < 0 {
		return false, "Windows could not list video encoders"
	}
	if acts != 0 {
		for i := uint32(0); i < n; i++ {
			p := *(*uintptr)(unsafe.Pointer(acts + uintptr(i)*unsafe.Sizeof(uintptr(0))))
			if p != 0 { // IUnknown::Release
				vt := *(*uintptr)(unsafe.Pointer(p))
				syscall.SyscallN(*(*uintptr)(unsafe.Pointer(vt + 2*unsafe.Sizeof(uintptr(0)))), p)
			}
		}
		coFree.Call(acts)
	}
	if n == 0 {
		return false, "this PC's graphics card has no H.265 encoder"
	}
	return true, ""
}
