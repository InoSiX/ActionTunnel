package main

// GET /api/fs/props?loc=<item>            what File Explorer's Properties shows for a file or folder.
// GET /api/fs/props?loc=<folder>&name=a&name=b   the totals of several items in that folder.
// A folder is counted on the device that holds it (links are not followed), for at most
// propsBudget; "partial" says the numbers are a lower bound.

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const propsBudget = 25 * time.Second

type fsProps struct {
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	OnDisk   int64  `json:"onDisk"` // -1: not known (a storage connection)
	Files    int    `json:"files"`  // inside the folders
	Folders  int    `json:"folders"`
	Created  int64  `json:"created,omitempty"`
	Modified int64  `json:"modified,omitempty"`
	Accessed int64  `json:"accessed,omitempty"`
	ReadOnly bool   `json:"readOnly"`
	Hidden   bool   `json:"hidden"`
	Partial  bool   `json:"partial,omitempty"`
	Path     string `json:"path,omitempty"` // on the device, for accounts that manage it
}

func (a *App) hFsProps(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	if a.fsRoute(w, r, c, l) {
		return
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer st.Close()

	names := r.URL.Query()["name"]
	targets := []string{l.Path}
	if len(names) > 0 {
		targets = targets[:0]
		for _, n := range names {
			if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\`) {
				fail(w, 400, "bad name")
				return
			}
			targets = append(targets, path.Join(l.Path, n))
		}
	}

	ls, local := st.(*localStore)
	var out fsProps
	if !local {
		out.OnDisk = -1
		for _, p := range targets {
			e, err := st.Stat(p)
			if err != nil {
				fail(w, 404, "not found")
				return
			}
			out.Dir, out.Modified = e.Dir, e.Mod
			if e.Dir {
				out.Partial = true // a storage connection's folders are not counted
				if len(targets) > 1 {
					out.Folders++
				}
			} else {
				out.Size += e.Size
				if len(targets) > 1 {
					out.Files++
				}
			}
		}
		writeJSON(w, 200, out)
		return
	}

	deadline := time.Now().Add(propsBudget)
	cluster := clusterSize(ls.base)
	for _, p := range targets {
		full, err := ls.abs(p)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		fi, err := os.Stat(full)
		if err != nil {
			fail(w, 404, "not found")
			return
		}
		if len(targets) == 1 {
			out.Dir = fi.IsDir()
			out.Modified = fi.ModTime().Unix()
			m := fileMeta(full, fi, cluster)
			out.Created, out.Accessed, out.ReadOnly, out.Hidden = m.created, m.accessed, m.readOnly, m.hidden
			a.mu.Lock()
			conf := l.Kind == "n" && c.U.can("devices.config", a.node.NodeID)
			a.mu.Unlock()
			if conf {
				out.Path = full
			}
		}
		if !fi.IsDir() {
			out.Size += fi.Size()
			out.OnDisk += fileMeta(full, fi, cluster).onDisk
			if len(targets) > 1 {
				out.Files++
			}
			continue
		}
		if len(targets) > 1 {
			out.Folders++
		}
		filepath.WalkDir(full, func(fp string, d fs.DirEntry, err error) error {
			if r.Context().Err() != nil || time.Now().After(deadline) {
				out.Partial = true
				return filepath.SkipAll
			}
			if err != nil {
				out.Partial = true // a folder this device may not read
				return nil
			}
			if fp == full {
				return nil
			}
			rel, rerr := filepath.Rel(ls.base, fp)
			if rerr != nil || excludedPath(ls.exclude, filepath.ToSlash(rel)) || (d.IsDir() && ls.noSub) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				out.Folders++
				return nil
			}
			if isThumbFile(d.Name()) || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				out.Partial = true
				return nil
			}
			out.Files++
			out.Size += info.Size()
			out.OnDisk += fileMeta(fp, info, cluster).onDisk
			return nil
		})
	}
	writeJSON(w, 200, out)
}

type itemMeta struct {
	created, accessed, onDisk int64
	readOnly, hidden          bool
}
