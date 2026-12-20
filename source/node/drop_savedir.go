package main

// File Drop save folder checks.
//
// os.MkdirAll succeeds on a folder that already exists even when the app cannot write in
// it, so a save folder picked in File Drop settings could look fine and still refuse every
// guest upload. That is common on a Synology NAS: DSM runs the package as the unprivileged
// "ActionTunnel" user, which has no write permission on a shared folder until it is granted.
// These helpers prove the folder is writable, try to grant DSM permission when it is not,
// and tell the owner what went wrong (the guest only gets a short, non-revealing message).

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// dropDirWritable creates dir (with parents) and proves a file can be created in it.
func dropDirWritable(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("no save folder is set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".at-write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

// dropDeepestDir returns dir or its nearest parent that exists.
func dropDeepestDir(dir string) string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
		if filepath.Dir(d) == d {
			return d
		}
	}
}

// dropPrepareSaveDir makes sure File Drop can write to dir. On a Synology NAS, when DSM
// refuses, it asks the root helper or the linked NAS addon to give the ActionTunnel user
// read/write on the folder and tries again. via is "helper" / "dsm_api" when a grant fixed it.
func (a *App) dropPrepareSaveDir(dir string) (via string, err error) {
	err = dropDirWritable(dir)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return "", err
	}
	if osName() != "synology" && !isDSM() {
		return "", err
	}
	target, verr := validateDSMVolumePath(dropDeepestDir(dir))
	if verr != nil {
		return "", err
	}
	v, gerr := a.dsmGrantFolder(target, "", true)
	if gerr != nil {
		return "", fmt.Errorf("%w (Action Tunnel could not grant itself access: %v)", err, gerr)
	}
	if err2 := dropDirWritable(dir); err2 != nil {
		return "", fmt.Errorf("%w (still not writable after granting access through %s)", err2, v)
	}
	log.Printf("filedrop: granted the ActionTunnel user write access to %s via %s", target, v)
	return v, nil
}

// dropSaveDirHint explains a save folder error in plain words for the owner.
func dropSaveDirHint(dir string, err error) string {
	msg := "File Drop cannot save into " + dir + ": " + err.Error() + "."
	if errors.Is(err, fs.ErrPermission) {
		if osName() == "synology" || isDSM() {
			msg += " On a Synology NAS, give the ActionTunnel user Read/Write on that shared folder (DSM Control Panel › Shared Folder › Edit › Permissions › System internal user), or set up the root helper in Settings › Shared folders so Action Tunnel can do it, or pick another folder in File Drop settings."
		} else {
			msg += " Give Action Tunnel write permission on that folder or pick another folder in File Drop settings."
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		msg += " The disk or share may not be mounted. Pick another folder in File Drop settings."
	}
	return msg
}

var dropSaveAlerted = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// dropSaveDirAlert tells the owner (alert + push) that a guest upload failed because of the
// save folder, at most once every 10 minutes per folder.
func (a *App) dropSaveDirAlert(dir string, err error) {
	log.Printf("filedrop: save folder %s not usable: %v", dir, err)
	dropSaveAlerted.Lock()
	if t, ok := dropSaveAlerted.at[dir]; ok && time.Since(t) < 10*time.Minute {
		dropSaveAlerted.Unlock()
		return
	}
	dropSaveAlerted.at[dir] = time.Now()
	dropSaveAlerted.Unlock()
	if a.vault == nil { // test apps have no alert store
		return
	}
	msg := "A guest tried to upload through a File Drop link, but it failed. " + dropSaveDirHint(dir, err)
	dropBg(func() { a.raise("filedrop_savedir", "", "File Drop upload refused", msg, "warning") })
}

// dropGuestSaveDirMsg is what a guest sees when the receiving device can't save files. It
// says nothing about the folder; the owner gets the details in an alert.
const dropGuestSaveDirMsg = "The receiving device can't save files right now (its File Drop folder isn't writable). Nothing was uploaded. The owner has been sent an alert; try again after they fix it."
