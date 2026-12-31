package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- Universal clipboard (0.7.4) ----------
//
// Each account has a clipboard history of up to 100 items, kept on the Cluster Master
// (the apps send to it, like chat). An item is text, a link or a code. Codes (one-time
// passwords: 4-8 digits) are kept in memory only and vanish after 60 seconds; they are
// never written to disk or to a synced record.
//
// Sending is always a deliberate act in the browser and on Android (the browser and
// Android 10+ cannot read the clipboard in the background): a Send button, the share
// sheet, or pasting into the history. A Windows PC can share its clipboard by itself:
// Settings › General › Universal clipboard names the account, and the tray app sends what
// is copied (optional) and puts what arrives on the PC's clipboard (optional).

const clipMax = 100

type ClipItem struct {
	ID     string `json:"id"`
	Seq    int64  `json:"seq"`
	T      int64  `json:"t"`
	Kind   string `json:"kind"` // text, link, code
	Text   string `json:"text"`
	From   string `json:"from"`             // device or app name
	FromID string `json:"fromId,omitempty"` // node or phone id
	To     string `json:"to,omitempty"`     // a device id; "" = every device of the account
	Exp    int64  `json:"exp,omitempty"`    // codes only
	Pin    bool   `json:"pin,omitempty"`
}

type clipStore struct {
	mu   sync.Mutex
	seq  int64
	m    map[string][]ClipItem // account -> newest last
	wake chan struct{}
	file string
	save *time.Timer
}

var clips = &clipStore{m: map[string][]ClipItem{}, wake: make(chan struct{})}

var otpRe = regexp.MustCompile(`^\s*\d{4,8}\s*$`)
var linkRe = regexp.MustCompile(`^(?i)\s*(https?|ftp|mailto|magnet):\S+\s*$`)

func clipKind(text, want string) string {
	switch {
	case want == "code" || otpRe.MatchString(text):
		return "code"
	case linkRe.MatchString(text):
		return "link"
	}
	return "text"
}

func (a *App) clipLoad() {
	clips.mu.Lock()
	defer clips.mu.Unlock()
	clips.file = "clipboard.dat" // in the device's encrypted vault
	var m map[string][]ClipItem
	if err := a.vault.Load(clips.file, &m); err == nil && m != nil {
		{
			clips.m = m
			for _, l := range m {
				for _, it := range l {
					if it.Seq > clips.seq {
						clips.seq = it.Seq
					}
				}
			}
		}
	}
}

// clipSaveLocked writes the history (without codes) a few seconds after a change.
func (a *App) clipSaveLocked() {
	if clips.file == "" {
		return
	}
	if clips.save != nil {
		clips.save.Stop()
	}
	clips.save = time.AfterFunc(3*time.Second, func() {
		clips.mu.Lock()
		out := map[string][]ClipItem{}
		for u, l := range clips.m {
			for _, it := range l {
				if it.Kind != "code" {
					out[u] = append(out[u], it)
				}
			}
		}
		f := clips.file
		clips.mu.Unlock()
		a.vault.Save(f, out)
	})
}

func clipPruneLocked(user string) {
	l := clips.m[user]
	now := time.Now().Unix()
	keep := l[:0]
	for _, it := range l {
		if it.Exp == 0 || it.Exp > now {
			keep = append(keep, it)
		}
	}
	// oldest unpinned go first once there are more than 100
	for len(keep) > clipMax {
		drop := 0
		for i, it := range keep {
			if !it.Pin {
				drop = i
				break
			}
		}
		keep = append(keep[:drop], keep[drop+1:]...)
	}
	clips.m[user] = keep
}

func (a *App) clipAdd(user string, it ClipItem) (ClipItem, error) {
	it.Text = strings.TrimRight(strings.ReplaceAll(it.Text, "\r\n", "\n"), "\x00")
	if strings.TrimSpace(it.Text) == "" {
		return it, fmt.Errorf("nothing to send: the clipboard is empty or holds no text")
	}
	if len(it.Text) > 256<<10 {
		return it, fmt.Errorf("too long for the clipboard history (256 KB at most); send it as a file instead")
	}
	user = strings.ToLower(user)
	clips.mu.Lock()
	defer clips.mu.Unlock()
	l := clips.m[user]
	// the same text again moves to the top instead of repeating
	for i := len(l) - 1; i >= 0 && i >= len(l)-5; i-- {
		if l[i].Text == it.Text && l[i].To == it.To {
			l = append(l[:i], l[i+1:]...)
			break
		}
	}
	clips.seq++
	it.ID, it.Seq, it.T = randHex(6), clips.seq, time.Now().Unix()
	it.Kind = clipKind(it.Text, it.Kind)
	if it.Kind == "code" {
		it.Exp = time.Now().Add(60 * time.Second).Unix()
	}
	clips.m[user] = append(l, it)
	clipPruneLocked(user)
	close(clips.wake)
	clips.wake = make(chan struct{})
	a.clipSaveLocked()
	return it, nil
}

// clipSince waits up to `wait` for items newer than `since`.
func clipSince(user string, since int64, wait time.Duration, ctxDone <-chan struct{}) ([]ClipItem, int64) {
	user = strings.ToLower(user)
	end := time.Now().Add(wait)
	for {
		clips.mu.Lock()
		clipPruneLocked(user)
		out := []ClipItem{}
		for _, it := range clips.m[user] {
			if it.Seq > since {
				out = append(out, it)
			}
		}
		seq, w := clips.seq, clips.wake
		clips.mu.Unlock()
		if len(out) > 0 || since < 0 || time.Now().After(end) {
			return out, seq
		}
		select {
		case <-w:
		case <-time.After(time.Until(end)):
			return out, seq
		case <-ctxDone:
			return out, seq
		}
	}
}

// GET /api/clip?since=&wait=1 (sent to the Cluster Master): the account's history.
func (a *App) hClip(w http.ResponseWriter, r *http.Request, c *Ctx) {
	since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if err != nil {
		since = -1
	}
	wait := time.Duration(0)
	if r.URL.Query().Get("wait") == "1" && since >= 0 {
		wait = 25 * time.Second
	}
	if since < 0 {
		since = 0
		wait = 0
	}
	items, seq := clipSince(c.Name, since, wait, r.Context().Done())
	writeJSON(w, 200, map[string]any{"items": items, "seq": seq})
}

func (a *App) hClipSend(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Text, Kind, To, From, FromID string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.From == "" {
		in.From = "Browser"
	}
	it, err := a.clipAdd(c.Name, ClipItem{Text: in.Text, Kind: in.Kind, To: in.To, From: in.From, FromID: in.FromID})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, it)
}

// DELETE /api/clip?id= (one) or ?all=1 (all but pinned); POST /api/clip/pin {id, pin}
func (a *App) hClipDel(w http.ResponseWriter, r *http.Request, c *Ctx) {
	id, all := r.URL.Query().Get("id"), r.URL.Query().Get("all") == "1"
	u := strings.ToLower(c.Name)
	clips.mu.Lock()
	l := clips.m[u]
	keep := []ClipItem{}
	for _, it := range l {
		if (all && !it.Pin) || it.ID == id {
			continue
		}
		keep = append(keep, it)
	}
	clips.m[u] = keep
	a.clipSaveLocked()
	clips.mu.Unlock()
	okJSON(w)
}

func (a *App) hClipPin(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		ID  string
		Pin bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	u := strings.ToLower(c.Name)
	clips.mu.Lock()
	for i := range clips.m[u] {
		if clips.m[u][i].ID == in.ID {
			clips.m[u][i].Pin = in.Pin
		}
	}
	a.clipSaveLocked()
	clips.mu.Unlock()
	okJSON(w)
}

// ---------- Windows PCs: the tray app and the service ----------

// POST /api/local/clip {text}: the tray app sends what was copied on this PC.
func (a *App) hLocalClip(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		fail(w, 403, "local only")
		return
	}
	var in struct{ Text string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	user, self, name, holder := a.node.ClipUser, a.node.NodeID, a.node.Name, a.roleHolder("clipboard")
	a.mu.Unlock()
	if user == "" {
		fail(w, 409, "the universal clipboard is off on this PC: choose an account in Settings › General")
		return
	}
	clipSkipAdd(in.Text) // do not put it back on this PC when it comes round
	if err := a.clipToHolder(holder, self, ClipItem{Text: in.Text, From: name, FromID: self}, user); err != nil {
		fail(w, 502, err.Error())
		return
	}
	okJSON(w)
}

var clipSkip = struct {
	sync.Mutex
	m map[[32]byte]time.Time
}{m: map[[32]byte]time.Time{}}

const clipSkipTTL = 2 * time.Minute

func pruneClipSkipLocked(now time.Time) {
	for k, t := range clipSkip.m {
		if now.Sub(t) >= clipSkipTTL {
			delete(clipSkip.m, k)
		}
	}
}

func pruneClipSkip() {
	clipSkip.Lock()
	pruneClipSkipLocked(time.Now())
	clipSkip.Unlock()
}

func clipSkipAdd(text string) {
	h := sha256.Sum256([]byte(text))
	now := time.Now()
	clipSkip.Lock()
	pruneClipSkipLocked(now)
	if _, exists := clipSkip.m[h]; !exists && len(clipSkip.m) >= 64 {
		var oldestK [32]byte
		var oldestT time.Time
		first := true
		for k, t := range clipSkip.m {
			if first || t.Before(oldestT) {
				oldestK, oldestT, first = k, t, false
			}
		}
		if !first {
			delete(clipSkip.m, oldestK)
		}
	}
	clipSkip.m[h] = now
	clipSkip.Unlock()
}

func clipSkipHas(text string) bool {
	h := sha256.Sum256([]byte(text))
	now := time.Now()
	clipSkip.Lock()
	defer clipSkip.Unlock()
	t, ok := clipSkip.m[h]
	if !ok {
		return false
	}
	if now.Sub(t) >= clipSkipTTL {
		delete(clipSkip.m, h)
		return false
	}
	return true
}

func (a *App) clipToHolder(holder, self string, it ClipItem, user string) error {
	if holder == self || holder == "" {
		_, err := a.clipAdd(user, it)
		return err
	}
	b, _ := json.Marshal(map[string]any{"user": user, "item": it})
	resp, err := a.peerDo(holder, "POST", "/api/peer/clip", bytes.NewReader(b), "", 10*time.Second)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("%s", e.Error)
	}
	return nil
}

func (a *App) hPeerClip(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User string
		Item ClipItem
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	u := a.userRec(strings.ToLower(in.User))
	a.mu.Unlock()
	if u == nil || !u.can("clip.use", "*") {
		fail(w, 400, "unknown account")
		return
	}
	it, err := a.clipAdd(u.Name, in.Item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, it)
}

// GET /api/peer/clip?user=&since=: a PC follows its account's clipboard.
func (a *App) hPeerClipGet(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	items, seq := clipSince(r.URL.Query().Get("user"), since, 25*time.Second, r.Context().Done())
	writeJSON(w, 200, map[string]any{"items": items, "seq": seq})
}

// clipFollow runs on a Windows PC whose clipboard is shared: new items for this PC go to
// the tray app, which puts them on the clipboard.
func (a *App) clipFollow() {
	var since int64 = -1
	for {
		a.mu.Lock()
		user, apply, self, holder, in := a.node.ClipUser, a.node.ClipApply, a.node.NodeID, a.roleHolder("clipboard"), a.inSite()
		a.mu.Unlock()
		if user == "" || !apply || !in || holder == "" {
			since = -1
			time.Sleep(20 * time.Second)
			continue
		}
		var items []ClipItem
		var seq int64
		if holder == self {
			items, seq = clipSince(user, max64(since, 0), 25*time.Second, nil)
		} else {
			resp, err := a.peerDoOpt(holder, "GET", "/api/peer/clip?user="+urlQ(user)+"&since="+strconv.FormatInt(max64(since, 0), 10), nil, "", 40*time.Second, false)
			if err != nil {
				// Confirm with a lightweight heartbeat before marking the Cluster Master
				// offline: a single dropped long-poll during a restart or busy disk should
				// not trigger a failover on its own.
				if probeErr := a.sendBeat(holder, 0); probeErr != nil {
					a.noteFail(holder, "GET", "/api/peer/clip", err)
					a.markReach(holder, false)
				}
				time.Sleep(15 * time.Second)
				continue
			}
			var out struct {
				Items []ClipItem
				Seq   int64
			}
			json.NewDecoder(resp.Body).Decode(&out)
			resp.Body.Close()
			items, seq = out.Items, out.Seq
		}
		if since >= 0 {
			for _, it := range items {
				if it.FromID == self || (it.To != "" && it.To != self) {
					continue
				}
				if clipSkipHas(it.Text) {
					continue
				}
				clipSkipAdd(it.Text)
				a.helper.add(HelperCmd{Type: "clip-set", Text: it.Text})
			}
		}
		since = seq
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
