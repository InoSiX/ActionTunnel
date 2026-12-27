package main

// Shortcuts: an account's saved ways into remote screens. A desktop icon holds only a
// shortcut's ID, so editing one never breaks its icons. They follow the account to every
// device of the cluster; the window's size and place are remembered on each computer.

import (
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

type Shortcut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Node   string `json:"node"`
	Mon    int    `json:"mon"` // screen, 0 the first; -1 all screens
	Q      string `json:"q"`   // picture quality: l, m, h
	FPS    int    `json:"fps"` // 0 automatic
	Codec  string `json:"codec"`
	Fit    string `json:"fit"`
	Direct bool   `json:"direct"`
	Sound  bool   `json:"sound"`
	NoClip bool   `json:"noClip,omitempty"` // don't share the clipboard while connected
	Full   bool   `json:"full"`
	Game   bool   `json:"game"`
	Wake   bool   `json:"wake"` // wake a sleeping PC first
}

const shortcutMax = 100

var shortcutIDRe = regexp.MustCompile(`^[a-z0-9]{8,32}$`)

func oneOf(v string, list ...string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

// clean trims the name and puts anything out of range back to its default.
func (s *Shortcut) clean() string {
	s.Name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s.Name))
	if s.Name == "" {
		return "give the shortcut a name"
	}
	if len([]rune(s.Name)) > 60 {
		return "the name is longer than 60 characters"
	}
	if s.Node == "" || len(s.Node) > 128 {
		return "choose a device"
	}
	if s.Mon < -1 || s.Mon > 15 {
		s.Mon = 0
	}
	if !oneOf(s.Q, "l", "m", "h") {
		s.Q = "m"
	}
	if s.FPS < 0 || s.FPS > 60 {
		s.FPS = 0
	}
	if !oneOf(s.Codec, "", "hs", "he", "av1", "vp9", "vs", "v", "vp8", "p") {
		s.Codec = ""
	}
	if !oneOf(s.Fit, "", "fit", "stretch", "fill") {
		s.Fit = ""
	}
	return ""
}

func (a *App) hShortcuts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := []Shortcut{}
	if u := a.userRec(c.Name); u != nil {
		list = append(list, u.Shortcuts...)
	}
	writeJSON(w, 200, map[string]any{"shortcuts": list})
}

// POST /api/me/shortcuts: {"save": {...}} adds (empty id) or replaces one, {"delete": id}
// removes one. One at a time, so two windows can never undo each other's changes.
func (a *App) hShortcutSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Save   *Shortcut `json:"save"`
		Delete string    `json:"delete"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if s := in.Save; s != nil {
		if why := s.clean(); why != "" {
			fail(w, 400, why)
			return
		}
		if s.ID == "" {
			s.ID = strings.ToLower(randHex(8))
		} else if !shortcutIDRe.MatchString(s.ID) {
			fail(w, 400, "unknown shortcut")
			return
		}
	} else if in.Delete == "" {
		fail(w, 400, "nothing to do")
		return
	}
	full := false
	var list []Shortcut
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		next := []Shortcut{}
		found := false
		for _, x := range u.Shortcuts {
			switch {
			case in.Save != nil && x.ID == in.Save.ID:
				next, found = append(next, *in.Save), true
			case in.Save == nil && x.ID == in.Delete:
			default:
				next = append(next, x)
			}
		}
		if in.Save != nil && !found {
			switch {
			case len(u.Shortcuts) >= shortcutMax:
				full = true
			default:
				next = append(next, *in.Save)
			}
		}
		u.Shortcuts, list = next, next
	})
	a.mu.Unlock()
	switch {
	case err != nil:
		fail(w, 400, err.Error())
	case full:
		fail(w, 400, "that is 100 shortcuts already; delete one first")
	default:
		id := ""
		if in.Save != nil {
			id = in.Save.ID
		}
		writeJSON(w, 200, map[string]any{"shortcuts": list, "id": id})
	}
}
