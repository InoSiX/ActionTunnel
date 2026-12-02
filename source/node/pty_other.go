//go:build !linux && !windows

package main

import (
	"errors"
	"os/exec"
)

type ptyTerm struct{}

func (t *ptyTerm) Read(b []byte) (int, error)  { return 0, errors.New("no terminal") }
func (t *ptyTerm) Write(b []byte) (int, error) { return 0, errors.New("no terminal") }
func (t *ptyTerm) Close() error                { return nil }
func (t *ptyTerm) Resize(cols, rows int) error { return nil }

func startPTY(cmd *exec.Cmd, cols, rows int) (*ptyTerm, error) {
	return nil, errors.New("terminals are not supported on this system")
}
