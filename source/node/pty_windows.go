//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ptyTerm on Windows: a pseudo console (ConPTY, Windows 10 1809 and later), 0.7.4.
type ptyTerm struct {
	hpc     windows.Handle
	in, out *os.File
	proc    windows.Handle
}

func (t *ptyTerm) Read(b []byte) (int, error)  { return t.out.Read(b) }
func (t *ptyTerm) Write(b []byte) (int, error) { return t.in.Write(b) }
func (t *ptyTerm) Close() error {
	windows.ClosePseudoConsole(t.hpc)
	t.in.Close()
	return t.out.Close()
}
func (t *ptyTerm) Resize(cols, rows int) error {
	return windows.ResizePseudoConsole(t.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// startPTY starts cmd's program in a pseudo console. exec.Cmd cannot attach one, so the
// process is created here; cmd.Process is filled in so Wait and Kill work as usual.
func startPTY(cmd *exec.Cmd, cols, rows int) (*ptyTerm, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inR, outW, 0, &hpc); err != nil {
		for _, h := range []windows.Handle{inR, inW, outR, outW} {
			windows.CloseHandle(h)
		}
		return nil, errors.New("this Windows has no pseudo console (Windows 10 1809 or later is needed): " + err.Error())
	}
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	t := &ptyTerm{hpc: hpc, in: os.NewFile(uintptr(inW), "conin"), out: os.NewFile(uintptr(outR), "conout")}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		t.Close()
		return nil, err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hpc), unsafe.Sizeof(hpc)); err != nil {
		t.Close()
		return nil, err
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	line := make([]string, len(cmd.Args))
	for i, a := range cmd.Args {
		line[i] = syscall.EscapeArg(a)
	}
	exe := cmd.Path
	cl, _ := windows.UTF16PtrFromString(strings.Join(line, " "))
	ep, _ := windows.UTF16PtrFromString(exe)
	var dir *uint16
	if cmd.Dir != "" {
		dir, _ = windows.UTF16PtrFromString(cmd.Dir)
	}
	var env *uint16
	if len(cmd.Env) > 0 {
		b := []uint16{}
		for _, e := range cmd.Env {
			u, _ := windows.UTF16FromString(e)
			b = append(b, u...)
		}
		b = append(b, 0)
		env = &b[0]
	}
	pi := &windows.ProcessInformation{}
	if err := windows.CreateProcess(ep, cl, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, env, dir, &si.StartupInfo, pi); err != nil {
		t.Close()
		return nil, err
	}
	windows.CloseHandle(pi.Thread)
	p, err := os.FindProcess(int(pi.ProcessId))
	windows.CloseHandle(pi.Process)
	if err != nil {
		t.Close()
		return nil, err
	}
	cmd.Process = p
	return t, nil
}
