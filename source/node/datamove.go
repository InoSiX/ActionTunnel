package main

// ---------- moving this device's configuration folder ----------
//
// The configuration (vault key, node settings, the cluster database, certificates, logs)
// lives in one folder: the "base" folder the service, the package or the unit file names
// with -data. A master can move it to another folder or drive of the same device. The
// base folder keeps one small file, data-location.json, that says where it went, so the
// service registration, the Synology scripts and every command line stay as they are.
//
// The move happens at the next start, before anything opens the folder: copy, compare,
// open the copy, write the pointer, and only then delete the old files. Anything that
// goes wrong before the pointer is written leaves the old folder in use and untouched.
//
//   GET  /api/node/datadir             where it is, and how the last move went
//   POST /api/node/datadir {dir}       check the target, save the request, restart
//   (dir "" moves it back to the base folder)

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	dataPointerFile = "data-location.json" // in the base folder
	dataRequestFile = "data-move.json"     // in the folder in use: move at the next start
	dataResultFile  = "data-move-result.json"
	dataMovingFile  = ".at-moving" // in a target while it is being filled
)

type dataPointer struct {
	Dir string `json:"dir"`
}

type dataMoveResult struct {
	At    time.Time `json:"at"`
	From  string    `json:"from"`
	To    string    `json:"to"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
}

// movedDataDir reads the pointer; base itself when there is none.
func movedDataDir(base string) (string, error) {
	b, err := os.ReadFile(filepath.Join(base, dataPointerFile))
	if errors.Is(err, os.ErrNotExist) {
		return base, nil
	}
	if err != nil {
		return "", err
	}
	var p dataPointer
	if err := json.Unmarshal(b, &p); err != nil || !filepath.IsAbs(p.Dir) {
		return "", fmt.Errorf("%s is damaged", filepath.Join(base, dataPointerFile))
	}
	return p.Dir, nil
}

// checkDataDir: a moved folder is used only when it is there, holds the vault key and
// is still ours. An empty or missing folder must never start a new, blank identity.
func checkDataDir(dir string) error {
	if err := trustedDataDir(dir); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "vault.key")); err != nil {
		return fmt.Errorf("no configuration in %s: %w", dir, err)
	}
	return nil
}

// activeDataDir is the folder a command line tool should read.
func activeDataDir(base string) string {
	if d, err := movedDataDir(base); err == nil {
		return d
	}
	return base
}

// startDataDir is run's first step: carry out a saved move, then return the folder to
// use. A moved folder that is not there yet (a volume still mounting, a drive unplugged)
// is waited for. ok is false when the service is stopped while waiting.
func startDataDir(base string, stop chan struct{}) (dir string, ok bool) {
	waited := false
	for {
		d, err := movedDataDir(base)
		if err == nil && d != base {
			err = checkDataDir(d)
		}
		if err == nil {
			return runDataMove(base, d), true
		}
		if !waited {
			waited = true
			msg := fmt.Sprintf("Action Tunnel is waiting for its configuration folder: %v. To give up on that folder, delete %s (this device then starts from what is in %s).",
				err, filepath.Join(base, dataPointerFile), base)
			logf("%s", msg)
			if f, e := os.OpenFile(filepath.Join(base, "actiontunnel.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); e == nil {
				fmt.Fprintln(f, time.Now().Format("2006/01/02 15:04:05"), msg)
				f.Close()
			}
			if isDSM() {
				go dsmNotify(msg)
			}
		}
		select {
		case <-stop: // nil in a console: blocks for ever
			return "", false
		case <-time.After(5 * time.Second):
		}
	}
}

// runDataMove carries out a saved request and returns the folder to use from now on.
func runDataMove(base, cur string) string {
	req := filepath.Join(cur, dataRequestFile)
	b, err := os.ReadFile(req)
	if err != nil {
		return cur
	}
	os.Remove(req) // once only: a move that stops half way is not retried by itself
	var p dataPointer
	if json.Unmarshal(b, &p) != nil || p.Dir == "" {
		return cur
	}
	res := dataMoveResult{At: time.Now(), From: cur, To: p.Dir}
	dir := cur
	if err := moveData(base, cur, p.Dir); err != nil {
		res.Error = err.Error()
		logf("the configuration was not moved to %s: %v", p.Dir, err)
	} else {
		res.OK, dir = true, p.Dir
		logf("the configuration moved from %s to %s", cur, p.Dir)
	}
	out, _ := json.Marshal(res)
	os.WriteFile(filepath.Join(dir, dataResultFile), out, 0o600)
	return dir
}

// dataStays: files that are not copied and not deleted. The pointer belongs to the base
// folder; the Synology start script and the root helper keep theirs there too.
func dataStays(rel string) bool {
	switch rel {
	case dataPointerFile, dataRequestFile, dataResultFile, dataMovingFile, "actiontunnel.pid", "console.log", dsmHelperSockName:
		return true
	}
	return false
}

func moveData(base, from, to string) (err error) {
	to = filepath.Clean(to)
	back := sameDir(to, base)
	if err := checkDataTarget(base, from, to, nil); err != nil {
		return err
	}
	_, statErr := os.Stat(to)
	created := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	var copied []string // relative paths of files and links
	var dirs []string
	done := false
	defer func() {
		if done || back {
			return
		}
		// take back what was put there, and nothing else
		for _, r := range copied {
			os.Remove(filepath.Join(to, r))
		}
		for i := len(dirs) - 1; i >= 0; i-- {
			os.Remove(filepath.Join(to, dirs[i]))
		}
		os.Remove(filepath.Join(to, dataMovingFile))
		if created {
			os.Remove(to)
		}
	}()
	if err := secureNewDataDir(to); err != nil {
		return fmt.Errorf("cannot protect %s: %w", to, err)
	}
	if !back {
		if err := os.WriteFile(filepath.Join(to, dataMovingFile), []byte(from+"\n"), 0o600); err != nil {
			return err
		}
	}
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil || rel == "." {
			return err
		}
		if dataStays(rel) {
			return nil
		}
		if rel == "extract-tmp" && d.IsDir() {
			return fs.SkipDir
		}
		dst := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			if e := os.Mkdir(dst, 0o700); e == nil {
				dirs = append(dirs, rel)
			} else if !errors.Is(e, os.ErrExist) {
				return e
			}
		case d.Type()&fs.ModeSymlink != 0:
			link, e := os.Readlink(p)
			if e != nil {
				return e
			}
			os.Remove(dst)
			if e := os.Symlink(link, dst); e != nil {
				return e
			}
			copied = append(copied, rel)
		case d.Type().IsRegular():
			copied = append(copied, rel)
			return copyDataFile(p, dst)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("copying failed: %w", err)
	}
	// saved paths that point inside the old folder (File Drop's default save folder)
	if err := repointData(from, to, copied); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(to, "node.dat")); err == nil {
		v, err := openVault(to)
		if err != nil {
			return fmt.Errorf("the copy cannot be opened: %w", err)
		}
		var n NodeConf
		if err := v.Load("node.dat", &n); err != nil {
			return fmt.Errorf("the copy cannot be read: %w", err)
		}
	}
	os.Remove(filepath.Join(to, dataMovingFile))
	ptr := filepath.Join(base, dataPointerFile)
	if back {
		if err := os.Remove(ptr); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		b, _ := json.Marshal(dataPointer{Dir: to})
		if err := os.WriteFile(ptr+".tmp", b, 0o644); err != nil {
			return err
		}
		if err := os.Rename(ptr+".tmp", ptr); err != nil {
			os.Remove(ptr + ".tmp")
			return err
		}
	}
	done = true
	// the copy is in use: remove the old one, and only the files that were copied
	for _, r := range copied {
		if e := os.Remove(filepath.Join(from, r)); e != nil {
			logf("old configuration file left behind: %v", e)
		}
	}
	for i := len(copied) - 1; i >= 0; i-- {
		for d := filepath.Dir(copied[i]); d != "."; d = filepath.Dir(d) {
			os.Remove(filepath.Join(from, d)) // only when empty
		}
	}
	os.RemoveAll(filepath.Join(from, "extract-tmp"))
	os.Remove(filepath.Join(from, dataResultFile))
	if !sameDir(from, base) {
		os.Remove(from) // only when empty
	}
	return nil
}

// copyDataFile copies one file and reads the copy back to compare it.
func copyDataFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	os.Remove(dst)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(out, io.TeeReader(in, h))
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	chk, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer chk.Close()
	h2 := sha256.New()
	if _, err := io.Copy(h2, chk); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), h2.Sum(nil)) {
		return fmt.Errorf("%s was not copied correctly", filepath.Base(src))
	}
	os.Chtimes(dst, st.ModTime(), st.ModTime())
	return nil
}

func repointData(from, to string, rels []string) error {
	esc := func(s string) []byte { b, _ := json.Marshal(s); return b[1 : len(b)-1] }
	for _, r := range rels {
		if filepath.Dir(r) != "." || !strings.HasSuffix(r, ".json") {
			continue
		}
		p := filepath.Join(to, r)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		n := bytes.ReplaceAll(b, append([]byte(`"`), append(esc(from), esc(string(filepath.Separator))...)...), append([]byte(`"`), append(esc(to), esc(string(filepath.Separator))...)...))
		if !bytes.Equal(b, n) {
			if err := os.WriteFile(p, n, 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// dirWithin: p is root or lies below it.
func dirWithin(p, root string) bool {
	p, root = filepath.Clean(p), filepath.Clean(root)
	if runtime.GOOS == "windows" {
		p, root = strings.ToLower(p), strings.ToLower(root)
	}
	r, err := filepath.Rel(root, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// realDir follows the links of the part of a path that exists.
func realDir(p string) string {
	rest := ""
	for d := filepath.Clean(p); ; d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(d) == d {
			return filepath.Clean(p)
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}

// checkDataTarget refuses a target that would expose, lose or overwrite something.
func checkDataTarget(base, cur, to string, published []string) error {
	if !filepath.IsAbs(to) {
		return errors.New("give the full path of a folder")
	}
	if sameDir(to, cur) {
		return errors.New("the configuration is already there")
	}
	if sameDir(to, base) {
		return nil // back to where it started
	}
	real := realDir(to)
	if filepath.Dir(real) == real {
		return errors.New("choose a folder, not a whole drive")
	}
	for _, o := range []string{base, cur} {
		if dirWithin(real, realDir(o)) || dirWithin(realDir(o), real) {
			return errors.New("choose a folder outside " + o)
		}
	}
	for _, f := range published {
		if f != "" && (dirWithin(real, realDir(f)) || dirWithin(realDir(f), real)) {
			return errors.New("that overlaps the shared folder " + f + ": the keys would be visible there")
		}
	}
	if err := platformDataTarget(real); err != nil {
		return err
	}
	st, err := os.Lstat(to)
	if errors.Is(err, os.ErrNotExist) {
		if p, err := os.Stat(filepath.Dir(to)); err != nil || !p.IsDir() {
			return errors.New("the folder above it does not exist: " + filepath.Dir(to))
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("that is not a folder")
	}
	l, err := os.ReadDir(to)
	if err != nil {
		return err
	}
	for _, e := range l {
		if e.Name() == dataMovingFile { // left by a move that was interrupted
			return nil
		}
	}
	if len(l) > 0 {
		return errors.New("choose a new or empty folder")
	}
	return nil
}

func (a *App) baseDir() string {
	if a.base != "" {
		return a.base
	}
	return a.dir
}

func (a *App) hDataDir(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if c.U == nil || !c.U.Master {
		fail(w, 403, "only the cluster's master can move the configuration")
		return
	}
	base := a.baseDir()
	a.mu.Lock()
	published := []string{}
	for _, f := range a.node.Folders {
		published = append(published, f.Path)
	}
	name := a.node.Name
	a.mu.Unlock()
	if r.Method == "GET" {
		out := map[string]any{"dir": a.dir, "base": base, "moved": !sameDir(a.dir, base), "dsm": isDSM(), "keyInClear": runtime.GOOS != "windows"}
		if b, err := os.ReadFile(filepath.Join(a.dir, dataResultFile)); err == nil {
			var res dataMoveResult
			if json.Unmarshal(b, &res) == nil {
				out["last"] = res
			}
		}
		writeJSON(w, 200, out)
		return
	}
	var in struct{ Dir string }
	if !readJSON(w, r, &in) {
		return
	}
	to := strings.TrimSpace(in.Dir)
	if to == "" {
		to = base
	}
	to = filepath.Clean(to)
	err := checkDataTarget(base, a.dir, to, published)
	if err == nil && !sameDir(to, base) {
		err = probeDataTarget(to)
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	b, _ := json.Marshal(dataPointer{Dir: to})
	if err := os.WriteFile(filepath.Join(a.dir, dataRequestFile), b, 0o600); err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.auditLog(c, "node.datadir", name+": "+to, true)
	writeJSON(w, 200, map[string]any{"ok": true, "dir": to})
	go func() {
		time.Sleep(time.Second)
		a.restartKeep()
	}()
}

// probeDataTarget tries to write there now, so a folder this service may not write to
// (a Synology shared folder without the permission) is said before the restart.
func probeDataTarget(to string) error {
	d := to
	if _, err := os.Stat(d); err != nil {
		d = filepath.Dir(to)
	}
	f, err := os.CreateTemp(d, ".at-probe-*")
	if err != nil {
		hint := ""
		if isDSM() {
			hint = " (give the ActionTunnel system user read/write access to that shared folder in Control Panel)"
		}
		return fmt.Errorf("Action Tunnel cannot write there%s: %w", hint, err)
	}
	f.Close()
	return os.Remove(f.Name())
}
