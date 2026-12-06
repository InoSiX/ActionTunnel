package main

// ---------- acknowledged alerts (0.8.6) ----------
//
// Some alerts repeat: a device whose update keeps failing raises "the update did not
// take" at every attempt, a flapping rule fires each time it trips again. Dismissing one
// only hides that one. Acknowledging it hides it and every repeat of it, for this account
// on every device and app (it is kept in the account's record, which the whole cluster
// shares), and stops the phone buzzing for it. A repeat is the same alert: the same kind,
// device, title and text. Once the alert changes (another version, another error, another
// device) it shows again. "Show again" in the list of acknowledged alerts undoes it.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

type NoteAck struct {
	K     string `json:"k"`
	T     int64  `json:"t"`
	Type  string `json:"type,omitempty"`
	Node  string `json:"node,omitempty"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
	Level string `json:"level,omitempty"`
}

const maxAcks = 100

// noteKey names an alert apart from when it was raised. Alerts whose text carries a
// reading or a duration (a rule's temperature, how long a wake-up took) are named by
// kind, device and title only, so each new reading counts as the same alert.
func noteKey(n Note) string {
	s := n.Type + "\x00" + n.Node + "\x00" + n.Title
	if !(strings.HasPrefix(n.Type, "rule:") || n.Type == "wake" || n.Type == "online" || n.Type == "offline") {
		s += "\x00" + n.Body
	}
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:10])
}

// notAcked: the users who did not acknowledge the alert. Call with a.mu held.
func (a *App) notAcked(users []string, key string) []string {
	out := []string{}
	for _, name := range users {
		if u := a.userRec(name); u != nil && u.hasAck(key) {
			continue
		}
		out = append(out, name)
	}
	return out
}

func (u *UserRec) hasAck(key string) bool {
	for _, k := range u.NotesAcked {
		if k.K == key {
			return true
		}
	}
	return false
}

func ackClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// hNotesAck acknowledges an alert for this account, on every device and app:
// {"key", "type", "node", "title", "body", "level"} as the notification carried them, or
// {"unack": key} to show it again.
func (a *App) hNotesAck(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		Key, Type, Node, Title, Body, Level string
		Unack                               string
	}
	if !readJSON(w, r, &in) {
		return
	}
	key := in.Key
	if in.Unack != "" {
		key = in.Unack
	}
	if key == "" && in.Title != "" { // a client that sends the note without its key
		key = noteKey(Note{Type: in.Type, Node: in.Node, Title: in.Title, Body: in.Body})
	}
	if key == "" || len(key) > 64 {
		fail(w, 400, "say which alert to acknowledge")
		return
	}
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		kept := u.NotesAcked[:0]
		for _, k := range u.NotesAcked {
			if k.K != key {
				kept = append(kept, k)
			}
		}
		u.NotesAcked = kept
		if in.Unack == "" {
			u.NotesAcked = append(u.NotesAcked, NoteAck{K: key, T: time.Now().Unix(), Type: ackClip(in.Type, 40), Node: ackClip(in.Node, 80),
				Title: ackClip(in.Title, 160), Body: ackClip(in.Body, 300), Level: ackClip(in.Level, 10)})
			if len(u.NotesAcked) > maxAcks {
				u.NotesAcked = u.NotesAcked[len(u.NotesAcked)-maxAcks:]
			}
		}
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}
