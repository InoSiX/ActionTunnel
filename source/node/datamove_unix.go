//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

func platformDataTarget(string) error { return nil }

func secureNewDataDir(dir string) error { return os.Chmod(dir, 0o700) }

// trustedDataDir: a moved folder must be a real folder, ours, and writable by us only,
// so nobody else can put a configuration of their own in its place.
func trustedDataDir(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok || int(s.Uid) != os.Geteuid() || st.Mode().Perm()&0o022 != 0 {
		return errors.New(dir + " is not a protected folder of Action Tunnel any more")
	}
	return nil
}
