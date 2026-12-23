package main

// ---------- Bookmarks of a video (0.8.0) ----------
//
// Watch together keeps bookmarks (a time and a note) for each video in a hidden file next to
// it, named after the video: "Movie.mkv" gets ".Movie.bookmarks" in the same folder (hidden on
// Windows as well, and left out of Files' lists). Anyone who may open the video may read and
// add bookmarks, so a room shares them. Only files in a device's published folders have them.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type watchMark struct {
	ID   string  `json:"id"`
	T    float64 `json:"t"` // seconds into the video
	Note string  `json:"note"`
	End  float64 `json:"end,omitempty"` // where a loop starting at T ends; 0: none
	By   string  `json:"by"`
	At   int64   `json:"at"`
}

type watchMarks struct {
	File  string      `json:"file"`
	Marks []watchMark `json:"marks"`
}

var marksMu sync.Mutex

func isMarksFile(name string) bool {
	return strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".bookmarks")
}

// marksName: ".<the video's name without its extension>.bookmarks".
func marksName(video string) string {
	return "." + strings.TrimSuffix(video, path.Ext(video)) + ".bookmarks"
}

func readMarks(file string) watchMarks {
	var m watchMarks
	if b, err := os.ReadFile(file); err == nil {
		hideFile(file) // 0.8.2: files saved before they were hidden everywhere are hidden when next opened
		json.Unmarshal(b, &m)
	}
	if m.Marks == nil {
		m.Marks = []watchMark{}
	}
	return m
}

// GET /api/watch/marks?loc=: the video's bookmarks. POST {loc, op: add|edit|del, id, t, note, end}.
// end (seconds, optional) is where a loop ends; on edit, leaving it out keeps it and 0 removes it.
func (a *App) hWatchMarks(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Loc, Op, ID string
		Note        *string
		T           float64
		End         *float64
	}
	loc := r.URL.Query().Get("loc")
	var body []byte
	if r.Method == http.MethodPost {
		var err error
		if body, err = readBodyLimit(r, 64<<10); err != nil || json.Unmarshal(body, &in) != nil {
			fail(w, 400, "bad request")
			return
		}
		loc = in.Loc
	}
	l, err := parseLoc(loc)
	if err != nil || l.Kind != "n" || l.Path == "" {
		fail(w, 400, "bookmarks are kept for files in a device's published folders")
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	if body != nil {
		r.Body = readCloser(body)
		r.ContentLength = int64(len(body))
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
	ls, ok := st.(*localStore)
	if !ok {
		fail(w, 400, "bookmarks are kept for files in a device's published folders")
		return
	}
	video, err := ls.abs(l.Path)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	if _, err := os.Stat(video); err != nil {
		fail(w, 404, "the video is not there any more")
		return
	}
	file := filepath.Join(filepath.Dir(video), marksName(filepath.Base(video)))
	marksMu.Lock()
	defer marksMu.Unlock()
	m := readMarks(file)
	m.File = filepath.Base(video)
	if r.Method == http.MethodGet {
		writeJSON(w, 200, m)
		return
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	if len(note) > 2000 {
		note = note[:2000]
	}
	switch in.Op {
	case "add":
		if len(m.Marks) >= 500 {
			fail(w, 400, "this video has 500 bookmarks already")
			return
		}
		x := watchMark{ID: randHex(6), T: max(0, in.T), Note: note, By: c.Name, At: time.Now().Unix()}
		if in.End != nil && *in.End != 0 {
			if *in.End <= x.T {
				fail(w, 400, "the end has to be after the start of the bookmark")
				return
			}
			x.End = *in.End
		}
		m.Marks = append(m.Marks, x)
	case "edit", "del":
		i := -1
		for k, x := range m.Marks {
			if x.ID == in.ID {
				i = k
			}
		}
		if i < 0 {
			fail(w, 404, "no such bookmark")
			return
		}
		if in.Op == "edit" {
			if in.End != nil {
				if *in.End != 0 && *in.End <= m.Marks[i].T {
					fail(w, 400, "the end has to be after the start of the bookmark")
					return
				}
				m.Marks[i].End = *in.End
			}
			// setting only the end leaves the note as it is
			if in.Note != nil {
				m.Marks[i].Note = note
			}
		} else {
			m.Marks = append(m.Marks[:i], m.Marks[i+1:]...)
		}
	default:
		fail(w, 400, "unknown op")
		return
	}
	sort.Slice(m.Marks, func(i, j int) bool { return m.Marks[i].T < m.Marks[j].T })
	if err := writeMarks(file, m); err != nil {
		fail(w, 500, "the bookmarks could not be saved next to the video: "+err.Error())
		return
	}
	a.auditLog(c, "watch bookmark", in.Op+" "+l.String(), true)
	writeJSON(w, 200, m)
}

func writeMarks(file string, m watchMarks) error {
	b, _ := json.MarshalIndent(m, "", " ")
	if len(m.Marks) == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	// a hidden file cannot be replaced by name on Windows: make it visible first
	showFile(file)
	if err := os.WriteFile(file, b, 0o644); err != nil {
		return err
	}
	hideFile(file)
	return nil
}

func readBodyLimit(r *http.Request, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, n+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > n {
		return nil, errors.New("too large")
	}
	return b, nil
}

func readCloser(b []byte) io.ReadCloser { return io.NopCloser(bytes.NewReader(b)) }
