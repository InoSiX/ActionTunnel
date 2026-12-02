//go:build linux

package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// ptyTerm: a shell on a pseudo-terminal (0.7.4, open question 26), so full-screen programs
// (top, nano, less) and prompts that wait for a key work in Tools › Shell.
type ptyTerm struct{ m *os.File }

func (t *ptyTerm) Read(b []byte) (int, error)  { return t.m.Read(b) }
func (t *ptyTerm) Write(b []byte) (int, error) { return t.m.Write(b) }
func (t *ptyTerm) Close() error                { return t.m.Close() }
func (t *ptyTerm) Resize(cols, rows int) error {
	return unix.IoctlSetWinsize(int(t.m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
}

func startPTY(cmd *exec.Cmd, cols, rows int) (*ptyTerm, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*ptyTerm, error) { m.Close(); return nil, e }
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		return fail(err)
	}
	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		return fail(err)
	}
	s, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return fail(err)
	}
	defer s.Close()
	t := &ptyTerm{m: m}
	t.Resize(cols, rows)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s, s, s
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	return t, nil
}
