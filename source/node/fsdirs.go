package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// GET /api/fs/dirs?path= (0.7.4): the folders in a folder of this device, for the "Browse…"
// buttons wherever a form asks for a folder on a device (shared folders, backups). Only
// folder names are listed, never files; it needs "Change device settings" on the device,
// the same right as the forms it serves. An empty path lists the drives (Windows) or "/".
func (a *App) hFsDirs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	home, _ := os.UserHomeDir()
	if p == "" {
		roots := []string{}
		if runtime.GOOS == "windows" {
			for d := 'A'; d <= 'Z'; d++ {
				if _, err := os.Stat(string(d) + `:\`); err == nil {
					roots = append(roots, string(d)+`:\`)
				}
			}
		} else {
			roots = append(roots, "/")
			for _, x := range []string{"/volume1", "/mnt", "/media", "/srv", home} {
				if st, err := os.Stat(x); x != "" && err == nil && st.IsDir() {
					roots = append(roots, x)
				}
			}
		}
		writeJSON(w, 200, map[string]any{"path": "", "dirs": roots, "roots": true, "sep": string(filepath.Separator)})
		return
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		fail(w, 400, "give a full path")
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	dirs := []string{}
	for _, e := range ents {
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(p, e.Name())); err == nil && st.IsDir() {
				isDir = true
			}
		}
		if isDir && !strings.HasPrefix(e.Name(), "$") {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	writeJSON(w, 200, map[string]any{"path": p, "parent": parent, "dirs": dirs, "sep": string(filepath.Separator)})
}

// POST /api/fs/dirs {path, name}: makes a folder inside a full path, for the folder pickers'
// New folder button (0.9.8). Same permission as listing the drives (devices.config).
func (a *App) hFsMkdirAbs(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	p := filepath.Clean(strings.TrimSpace(in.Path))
	if strings.TrimSpace(in.Path) == "" || !filepath.IsAbs(p) {
		fail(w, 400, "give a full path")
		return
	}
	n, err := mkdirName(in.Name)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		fail(w, 404, "the folder is not available")
		return
	}
	full := filepath.Join(p, n)
	if err := os.Mkdir(full, 0o755); err != nil {
		if os.IsExist(err) {
			fail(w, 409, "a folder with that name is already there")
			return
		}
		fail(w, 400, err.Error())
		return
	}
	logf("fs: %s made folder %s", c.Name, full)
	writeJSON(w, 200, map[string]any{"ok": true, "path": full})
}

// mkdirName checks a new folder's name: one name, no path separators or reserved characters.
func mkdirName(s string) (string, error) {
	n := strings.TrimSpace(s)
	if n == "" || n == "." || n == ".." || len(n) > 200 || strings.ContainsAny(n, `\/:*?"<>|`) || strings.ContainsRune(n, 0) {
		return "", errors.New(`give a folder name without \ / : * ? " < > |`)
	}
	return n, nil
}
