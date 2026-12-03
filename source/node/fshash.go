package main

// GET /api/fs/hash?loc= (0.7.5): the SHA-256 and size of a file, computed where it is kept.
// Phone backup asks for it before it frees space: a photo is removed from the phone only when
// the copy on the destination has the same bytes.

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
)

func (a *App) hFsHash(w http.ResponseWriter, r *http.Request, c *Ctx) {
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
	e, err := st.Stat(l.Path)
	if err != nil || e.Dir {
		fail(w, 404, "not a file")
		return
	}
	rd, err := st.Open(l.Path, 0)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rd.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(h, rd, make([]byte, 512<<10))
	if err != nil {
		fail(w, 500, "could not read the file: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"sha256": hex.EncodeToString(h.Sum(nil)), "size": n})
}
