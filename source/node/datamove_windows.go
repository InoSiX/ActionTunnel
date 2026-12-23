package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// platformDataTarget: a local, fixed NTFS drive. The service (LocalSystem) does not see
// a user's network drives, and FAT drives cannot keep other users out.
func platformDataTarget(p string) error {
	vol := filepath.VolumeName(p)
	if len(vol) != 2 || strings.HasPrefix(p, `\\`) {
		return errors.New("choose a folder on a drive of this PC, not a network share")
	}
	root, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return err
	}
	if windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return errors.New("choose a folder on a built-in drive")
	}
	var fs [64]uint16
	if err := windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, &fs[0], uint32(len(fs))); err != nil {
		return err
	}
	if n := windows.UTF16ToString(fs[:]); !strings.EqualFold(n, "NTFS") && !strings.EqualFold(n, "ReFS") {
		return errors.New("that drive is " + n + "; choose an NTFS drive, which can keep other users out")
	}
	return nil
}

func secureNewDataDir(dir string) error { return secureDir(dir) }

// trustedDataDir: a moved folder must be a real folder still owned by SYSTEM. A user who
// swaps in a folder of their own cannot give it that owner.
func trustedDataDir(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New(dir + " is not a folder")
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return errors.New(dir + " is not a protected folder of Action Tunnel any more")
	}
	return nil
}
