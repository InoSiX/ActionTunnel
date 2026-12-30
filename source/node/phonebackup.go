package main

// ---------- phone backups you can look at (0.9.3) ----------
//
// Phone backup (0.7.4, 0.9.2) copies a phone's photos, videos, music, documents, contacts,
// messages, call log and apps to a folder in the cluster. 0.9.3 makes those backups
// something to look at, from the phone and from the Windows/Linux app or a browser, laid
// out like a phone manager: the phone (name, maker, model, Android version, battery,
// memory), a capacity bar of what fills it, and on the left each kind with how many there
// are; picking one lists them (contacts, conversations, calls, apps, pictures, files).
//
//   - The phone tells the cluster where its backup is (POST /api/phonebackup/report), kept
//     in the account's record so every device knows it, and writes "Phone info.json" (what
//     the phone is and what fills it) at the top of the backup folder.
//   - GET /api/phonebackup/summary and /items run on the device that keeps the folder (the
//     request is passed on like a file read) and read the backup there: the newest contacts
//     file, the messages and call log files together, the newest app list, and the files.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PhoneBackupRef: one phone's backup, in its owner's account record.
type PhoneBackupRef struct {
	Dev   string `json:"dev,omitempty"`
	Name  string `json:"name"`
	Model string `json:"model,omitempty"`
	Dst   string `json:"dst"`
	At    int64  `json:"at"`
}

const maxPhoneBackups = 20

func (a *App) routesPhoneBackup(m *http.ServeMux, site func(string, ctxHandler) http.HandlerFunc) {
	m.HandleFunc("POST /api/phonebackup/report", site("", a.hPhoneBackupReport))
	m.HandleFunc("GET /api/phonebackups", site("", a.hPhoneBackups))
	m.HandleFunc("POST /api/phonebackup/forget", site("", a.hPhoneBackupForget))
	m.HandleFunc("GET /api/phonebackup/summary", site("", a.hPhoneBackupSummary))
	m.HandleFunc("GET /api/phonebackup/items", site("", a.hPhoneBackupItems))
}

// POST /api/phonebackup/report {dst, name, model}: the phone says where its backup is.
// One entry per phone: the same phone app (device entry), the same folder, or the same
// phone name replaces the older entry.
func (a *App) hPhoneBackupReport(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Dst, Name, Model string }
	if !readJSON(w, r, &in) {
		return
	}
	if _, err := parseLoc(in.Dst); err != nil || len(in.Dst) > 1000 {
		fail(w, 400, "bad backup folder")
		return
	}
	in.Name = ackClip(strings.TrimSpace(in.Name), 80)
	if in.Name == "" {
		in.Name = "Phone"
	}
	l, _ := parseLoc(in.Dst)
	a.mu.Lock()
	// reporting a folder must not open someone else's backup to this account
	if a.othersBackupLocked(c.U, l, true) {
		a.mu.Unlock()
		fail(w, 403, errOthersBackup.Error())
		return
	}
	err := a.selfUpdate(c, func(u *UserRec) {
		kept := []PhoneBackupRef{}
		for _, b := range u.PhoneBackups {
			if (c.Dev != "" && b.Dev == c.Dev) || b.Dst == in.Dst || strings.EqualFold(b.Name, in.Name) {
				continue
			}
			kept = append(kept, b)
		}
		kept = append(kept, PhoneBackupRef{Dev: c.Dev, Name: in.Name, Model: ackClip(in.Model, 80), Dst: in.Dst, At: time.Now().Unix()})
		if len(kept) > maxPhoneBackups {
			kept = kept[len(kept)-maxPhoneBackups:]
		}
		u.PhoneBackups = kept
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// GET /api/phonebackups: the account's phone backups (every account's for the master and admins).
func (a *App) hPhoneBackups(w http.ResponseWriter, r *http.Request, c *Ctx) {
	a.mu.Lock()
	out := []map[string]any{}
	add := func(owner string, u *UserRec) {
		for _, b := range u.PhoneBackups {
			out = append(out, map[string]any{"dev": b.Dev, "name": b.Name, "model": b.Model, "dst": b.Dst, "at": b.At, "owner": owner,
				"mine": strings.EqualFold(owner, c.Name), "self": c.Dev != "" && b.Dev == c.Dev})
		}
	}
	if c.U.backupAll() {
		for _, rr := range a.recList("user") {
			if u := decode[UserRec](rr); u != nil {
				add(rr.ID, u)
			}
		}
	} else if u := a.userRec(c.Name); u != nil {
		add(c.Name, u)
	}
	a.mu.Unlock()
	sort.Slice(out, func(i, k int) bool { return num(out[i]["at"]) > num(out[k]["at"]) })
	writeJSON(w, 200, map[string]any{"backups": out})
}

// POST /api/phonebackup/forget {dst}: takes a backup off the list (the files stay).
func (a *App) hPhoneBackupForget(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Dst string }
	if !readJSON(w, r, &in) {
		return
	}
	a.mu.Lock()
	err := a.selfUpdate(c, func(u *UserRec) {
		kept := []PhoneBackupRef{}
		for _, b := range u.PhoneBackups {
			if b.Dst != in.Dst {
				kept = append(kept, b)
			}
		}
		u.PhoneBackups = kept
	})
	a.mu.Unlock()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	okJSON(w)
}

// ---------- reading a backup ----------

// pbFolders: the backup's own folders; everything else is photos and videos.
var pbFolders = map[string]string{"contacts": "contacts", "messages": "sms", "call log": "calls", "apps": "apps", "music": "music", "documents": "docs"}

var (
	pbPhotoExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".heic": true, ".heif": true, ".gif": true, ".bmp": true, ".dng": true, ".raw": true}
	pbVideoExt = map[string]bool{".mp4": true, ".mov": true, ".3gp": true, ".mkv": true, ".webm": true, ".avi": true, ".m4v": true}
)

type pbFile struct {
	Path string `json:"path"` // relative to the backup folder
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`
}

type pbScan struct {
	at    time.Time
	files map[string][]pbFile // photos, videos, music, docs, apps (APK files)
	snaps map[string][]pbFile // contacts, sms, calls, apps (app lists): dated files, newest first
}

var pbCache sync.Map // backup loc -> *pbScan

// pbWalk reads the whole backup folder once (kept for a minute).
func pbWalk(st Store, base string, fresh bool, key string) (*pbScan, error) {
	if v, ok := pbCache.Load(key); ok && !fresh && time.Since(v.(*pbScan).at) < time.Minute {
		return v.(*pbScan), nil
	}
	sc := &pbScan{at: time.Now(), files: map[string][]pbFile{}, snaps: map[string][]pbFile{}}
	if _, err := st.Stat(base); err != nil {
		return nil, errors.New("the backup folder is not there")
	}
	n := 0
	var walk func(rel, cat string, depth int) error
	walk = func(rel, cat string, depth int) error {
		if depth > 12 || n > 200000 {
			return nil
		}
		ents, err := st.List(path.Join(base, rel))
		if err != nil {
			if rel == "" {
				return err
			}
			return nil
		}
		for _, e := range ents {
			n++
			p := strings.TrimPrefix(path.Join(rel, e.Name), "/")
			c := cat
			if rel == "" {
				if k, ok := pbFolders[strings.ToLower(e.Name)]; ok && e.Dir {
					c = k
				}
			}
			if e.Dir {
				if strings.HasPrefix(e.Name, ".") {
					continue
				}
				walk(p, c, depth+1)
				continue
			}
			if strings.HasSuffix(e.Name, ".at-part") { // a phone's upload that did not finish
				continue
			}
			f := pbFile{Path: p, Name: e.Name, Size: e.Size, Mod: e.Mod}
			ext := strings.ToLower(path.Ext(e.Name))
			switch c {
			case "contacts", "sms", "calls":
				if rel == strings.Split(p, "/")[0] { // the dated files at the top of that folder
					sc.snaps[c] = append(sc.snaps[c], f)
				}
			case "apps":
				if rel == "Apps" && strings.HasPrefix(e.Name, "App list ") && ext == ".json" {
					sc.snaps["apps"] = append(sc.snaps["apps"], f)
				} else if ext == ".apk" {
					sc.files["apps"] = append(sc.files["apps"], f)
				}
			case "music", "docs":
				sc.files[c] = append(sc.files[c], f)
			default:
				if rel == "" && (e.Name == "Phone info.json" || strings.HasPrefix(e.Name, ".")) {
					continue
				}
				if pbPhotoExt[ext] {
					sc.files["photos"] = append(sc.files["photos"], f)
				} else if pbVideoExt[ext] {
					sc.files["videos"] = append(sc.files["videos"], f)
				} else {
					sc.files["other"] = append(sc.files["other"], f)
				}
			}
		}
		return nil
	}
	if err := walk("", "", 0); err != nil {
		return nil, err
	}
	for _, l := range sc.snaps {
		sort.Slice(l, func(i, k int) bool { return l[i].Name > l[k].Name }) // "<Kind> yyyy-MM-dd HHmm.ext": newest first
	}
	for _, l := range sc.files {
		sort.Slice(l, func(i, k int) bool { return l[i].Mod > l[k].Mod })
	}
	pbCache.Store(key, sc)
	return sc, nil
}

// pbSnaps finds the dated files of contacts, messages and the call log by listing only those
// folders. Walking the whole backup (every photo) for this made each page of messages slow.
func pbSnaps(st Store, base string) (*pbScan, error) {
	top, err := st.List(base)
	if err != nil {
		return nil, errors.New("the backup folder is not there")
	}
	sc := &pbScan{at: time.Now(), files: map[string][]pbFile{}, snaps: map[string][]pbFile{}}
	for _, d := range top {
		k := pbFolders[strings.ToLower(d.Name)]
		if !d.Dir || (k != "contacts" && k != "sms" && k != "calls") {
			continue
		}
		ents, err := st.List(path.Join(base, d.Name))
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.Dir {
				sc.snaps[k] = append(sc.snaps[k], pbFile{Path: path.Join(d.Name, e.Name), Name: e.Name, Size: e.Size, Mod: e.Mod})
			}
		}
	}
	for _, l := range sc.snaps {
		sort.Slice(l, func(i, k int) bool { return l[i].Name > l[k].Name })
	}
	return sc, nil
}

// pbOpen checks the request and opens the backup where it is kept. ok false: answered
// (an error, or passed on to the device that keeps it).
func (a *App) pbOpen(w http.ResponseWriter, r *http.Request, c *Ctx) (Store, Loc, bool) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return nil, l, false
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return nil, l, false
	}
	a.mu.Lock()
	dl := c.U.can("files.download", a.node.NodeID) || c.U.can("files.download", l.ID)
	a.mu.Unlock()
	if !dl && len(c.Scope) == 0 {
		fail(w, 403, "your account may not open files")
		return nil, l, false
	}
	if a.fsRoute(w, r, c, l) {
		return nil, l, false
	}
	st, err := a.openStore(l, nil)
	if err != nil {
		fail(w, 404, err.Error())
		return nil, l, false
	}
	return st, l, true
}

func pbReadFile(st Store, p string, max int64) ([]byte, error) {
	rc, err := st.Open(p, 0)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, max))
}

// GET /api/phonebackup/summary?loc=<backup folder>[&fresh=1]: the phone and how many of
// each kind the backup holds.
func (a *App) hPhoneBackupSummary(w http.ResponseWriter, r *http.Request, c *Ctx) {
	st, l, ok := a.pbOpen(w, r, c)
	if !ok {
		return
	}
	defer st.Close()
	sc, err := pbWalk(st, l.Path, r.URL.Query().Get("fresh") == "1", l.String())
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	var info any
	if b, err := pbReadFile(st, path.Join(l.Path, "Phone info.json"), 1<<20); err == nil {
		json.Unmarshal(b, &info)
	}
	kinds := map[string]any{}
	for _, k := range []string{"photos", "videos", "music", "docs", "other"} {
		var sz int64
		for _, f := range sc.files[k] {
			sz += f.Size
		}
		kinds[k] = map[string]any{"count": len(sc.files[k]), "bytes": sz}
	}
	// contacts, messages, calls, apps: the count is in the newest file (the info file has it too)
	for _, k := range []string{"contacts", "sms", "calls", "apps"} {
		m := map[string]any{"count": -1, "snapshots": len(sc.snaps[k])}
		if len(sc.snaps[k]) > 0 {
			nf := sc.snaps[k][0]
			m["latest"], m["latestMod"] = nf.Name, nf.Mod
			if (k == "sms" || k == "calls") && len(sc.snaps[k]) > 1 {
				// several files hold it: counted once they have been read (the list does that)
				if n, ok := pbMergedCount(l.String(), k, sc.snaps[k]); ok {
					m["count"] = n
				}
			} else if n, err := pbCount(st, path.Join(l.Path, nf.Path), k); err == nil {
				m["count"] = n
			}
		}
		if k == "apps" {
			var sz int64
			for _, f := range sc.files["apps"] {
				sz += f.Size
			}
			m["bytes"] = sz
		}
		kinds[k] = m
	}
	writeJSON(w, 200, map[string]any{"loc": l.String(), "info": info, "kinds": kinds, "scanned": sc.at.Unix()})
}

var pbCountCache sync.Map // loc|mod -> count

// pbCount: how many contacts, messages, calls or apps one snapshot file holds.
func pbCount(st Store, p, kind string) (int, error) {
	e, err := st.Stat(p)
	if err != nil {
		return 0, err
	}
	key := p + "|" + strconv.FormatInt(e.Mod, 10) + "|" + strconv.FormatInt(e.Size, 10)
	if v, ok := pbCountCache.Load(key); ok {
		return v.(int), nil
	}
	rc, err := st.Open(p, 0)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	n := 0
	switch kind {
	case "contacts":
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			if strings.EqualFold(strings.TrimSpace(sc.Text()), "BEGIN:VCARD") {
				n++
			}
		}
	case "apps":
		var al struct{ Apps []json.RawMessage }
		if json.NewDecoder(io.LimitReader(rc, 32<<20)).Decode(&al) != nil {
			return 0, errors.New("unreadable app list")
		}
		n = len(al.Apps)
	default:
		// the top element says how many (<smses count="…">, <calls count="…">)
		d := xml.NewDecoder(rc)
		for {
			t, err := d.Token()
			if err != nil {
				return 0, err
			}
			if se, ok := t.(xml.StartElement); ok {
				for _, at := range se.Attr {
					if at.Name.Local == "count" {
						n, _ = strconv.Atoi(at.Value)
					}
				}
				break
			}
		}
	}
	pbCountCache.Store(key, n)
	return n, nil
}

// GET /api/phonebackup/items?loc=<backup>&kind=<kind>[&file=<snapshot name>][&thread=<address>][&q=][&off=&n=]
func (a *App) hPhoneBackupItems(w http.ResponseWriter, r *http.Request, c *Ctx) {
	st, l, ok := a.pbOpen(w, r, c)
	if !ok {
		return
	}
	defer st.Close()
	q := r.URL.Query()
	kind := q.Get("kind")
	var sc *pbScan
	var err error
	if kind == "contacts" || kind == "sms" || kind == "calls" {
		sc, err = pbSnaps(st, l.Path)
	} else {
		sc, err = pbWalk(st, l.Path, q.Get("fresh") == "1", l.String())
	}
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	off, _ := strconv.Atoi(q.Get("off"))
	lim, _ := strconv.Atoi(q.Get("n"))
	if lim <= 0 || lim > 1000 {
		lim = 300
	}
	if off < 0 {
		off = 0
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	page := func(total int) (int, int) {
		s, e := off, off+lim
		if s > total {
			s = total
		}
		if e > total {
			e = total
		}
		return s, e
	}
	switch kind {
	case "photos", "videos", "music", "docs", "other", "apk":
		// "apk": the APK files of the saved apps, for a restore (0.9.4)
		k := kind
		if k == "apk" {
			k = "apps"
		}
		all := sc.files[k]
		if search != "" {
			f := []pbFile{}
			for _, x := range all {
				if strings.Contains(strings.ToLower(x.Path), search) {
					f = append(f, x)
				}
			}
			all = f
		}
		s, e := page(len(all))
		writeJSON(w, 200, map[string]any{"kind": kind, "total": len(all), "items": all[s:e]})
		return
	case "contacts", "sms", "calls", "apps":
	default:
		fail(w, 400, "which kind?")
		return
	}
	snaps := sc.snaps[kind]
	if len(snaps) == 0 {
		writeJSON(w, 200, map[string]any{"kind": kind, "total": 0, "items": []any{}, "snapshots": []any{}})
		return
	}
	pick := snaps[0]
	if f := q.Get("file"); f != "" {
		for _, s := range snaps {
			if s.Name == f {
				pick = s
			}
		}
	}
	names := []map[string]any{}
	for _, s := range snaps {
		names = append(names, map[string]any{"name": s.Name, "mod": s.Mod, "size": s.Size})
	}
	if kind == "sms" || kind == "calls" {
		pick, names = snaps[0], names[:1]
	}
	full := path.Join(l.Path, pick.Path)
	res := map[string]any{"kind": kind, "file": pick.Name, "snapshots": names}
	if (kind == "sms" || kind == "calls") && len(snaps) > 1 {
		res["together"] = len(snaps)
	}
	var items []map[string]any
	switch kind {
	case "contacts":
		items, err = pbContacts(st, full)
	case "calls":
		items, err = pbCallsWithIndex(st, l.String(), l.Path, snaps, pbNames(st, l.Path, sc), a.pbIndexDir())
	case "sms":
		items, err = pbMessagesWithIndex(st, l.String(), l.Path, snaps, q.Get("thread"), pbNames(st, l.Path, sc), a.pbIndexDir())
		res["thread"] = q.Get("thread")
	case "apps":
		items, err = pbApps(st, full, sc)
	}
	if err != nil {
		fail(w, 500, "could not read "+pick.Name+": "+err.Error())
		return
	}
	if search != "" {
		f := []map[string]any{}
		for _, it := range items {
			b, _ := json.Marshal(it)
			if strings.Contains(strings.ToLower(string(b)), search) {
				f = append(f, it)
			}
		}
		items = f
	}
	s, e := page(len(items))
	res["total"], res["items"] = len(items), items[s:e]
	writeJSON(w, 200, res)
}

// ---------- contacts (vCard) ----------

func vcUnfold(r io.Reader) []string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	out := []string{}
	for sc.Scan() {
		t := strings.TrimRight(sc.Text(), "\r")
		if (strings.HasPrefix(t, " ") || strings.HasPrefix(t, "\t")) && len(out) > 0 {
			out[len(out)-1] += t[1:]
			continue
		}
		// quoted-printable soft line breaks
		if len(out) > 0 && strings.HasSuffix(out[len(out)-1], "=") && strings.Contains(strings.ToUpper(strings.SplitN(out[len(out)-1], ":", 2)[0]), "QUOTED-PRINTABLE") {
			out[len(out)-1] = strings.TrimSuffix(out[len(out)-1], "=") + t
			continue
		}
		out = append(out, t)
	}
	return out
}

func vcValue(params, v string) string {
	if strings.Contains(strings.ToUpper(params), "QUOTED-PRINTABLE") {
		b := []byte{}
		for i := 0; i < len(v); i++ {
			if v[i] == '=' && i+2 < len(v) {
				if x, err := strconv.ParseUint(v[i+1:i+3], 16, 8); err == nil {
					b = append(b, byte(x))
					i += 2
					continue
				}
			}
			b = append(b, v[i])
		}
		v = string(b)
	}
	return strings.NewReplacer(`\,`, ",", `\;`, ";", `\n`, " ", `\N`, " ", `\\`, `\`).Replace(v)
}

func vcType(params string) string {
	p := strings.ToLower(params)
	for _, t := range []string{"cell", "home", "work", "main", "fax", "other"} {
		if strings.Contains(p, t) {
			if t == "cell" {
				return "mobile"
			}
			return t
		}
	}
	return ""
}

func pbContacts(st Store, p string) ([]map[string]any, error) {
	rc, err := st.Open(p, 0)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	out := []map[string]any{}
	var cur map[string]any
	var tels, mails []map[string]string
	for _, line := range vcUnfold(io.LimitReader(rc, 256<<20)) {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name, params, _ := strings.Cut(k, ";")
		if i := strings.LastIndex(name, "."); i >= 0 { // item1.TEL
			name = name[i+1:]
		}
		switch strings.ToUpper(name) {
		case "BEGIN":
			cur, tels, mails = map[string]any{}, nil, nil
		case "END":
			if cur != nil {
				if cur["name"] == nil || cur["name"] == "" {
					switch {
					case cur["org"] != nil:
						cur["name"] = cur["org"]
					case len(tels) > 0:
						cur["name"] = tels[0]["value"]
					case len(mails) > 0:
						cur["name"] = mails[0]["value"]
					default:
						cur["name"] = "(no name)"
					}
				}
				cur["tel"], cur["email"] = tels, mails
				out = append(out, cur)
			}
			cur = nil
		case "FN":
			if cur != nil {
				cur["name"] = vcValue(params, v)
			}
		case "N":
			if cur != nil && cur["name"] == nil {
				parts := strings.Split(vcValue(params, v), ";")
				if len(parts) > 1 {
					cur["name"] = strings.TrimSpace(parts[1] + " " + parts[0])
				}
			}
		case "TEL":
			if cur != nil {
				tels = append(tels, map[string]string{"value": vcValue(params, v), "type": vcType(params)})
			}
		case "EMAIL":
			if cur != nil {
				mails = append(mails, map[string]string{"value": vcValue(params, v), "type": vcType(params)})
			}
		case "ORG":
			if cur != nil {
				cur["org"] = strings.Trim(strings.ReplaceAll(vcValue(params, v), ";", " "), " ")
			}
		case "BDAY":
			if cur != nil {
				cur["birthday"] = v
			}
		case "NOTE":
			if cur != nil {
				cur["note"] = ackClip(vcValue(params, v), 300)
			}
		case "ADR":
			if cur != nil {
				cur["address"] = strings.Join(strings.Fields(strings.ReplaceAll(vcValue(params, v), ";", " ")), " ")
			}
		}
	}
	sort.SliceStable(out, func(i, k int) bool {
		return strings.ToLower(out[i]["name"].(string)) < strings.ToLower(out[k]["name"].(string))
	})
	return out, nil
}

// ---------- names for numbers, from the newest contacts file ----------

// numKey compares phone numbers by their last 9 digits (+1 555… and 555… match).
func numKey(s string) string {
	var buf [9]byte
	n := 0
	for i := len(s) - 1; i >= 0 && n < 9; i-- {
		ch := s[i]
		if ch >= '0' && ch <= '9' {
			n++
			buf[9-n] = ch
		}
	}
	if n == 0 {
		return ""
	}
	return string(buf[9-n:])
}

var pbNamesCache sync.Map

func pbNames(st Store, base string, sc *pbScan) map[string]string {
	if len(sc.snaps["contacts"]) == 0 {
		return nil
	}
	f := sc.snaps["contacts"][0]
	key := base + "|" + f.Path + "|" + strconv.FormatInt(f.Mod, 10)
	if v, ok := pbNamesCache.Load(key); ok {
		return v.(map[string]string)
	}
	m := map[string]string{}
	if l, err := pbContacts(st, path.Join(base, f.Path)); err == nil {
		for _, c := range l {
			for _, t := range c["tel"].([]map[string]string) {
				if k := numKey(t["value"]); len(k) >= 5 {
					m[k] = c["name"].(string)
				}
			}
		}
	}
	pbNamesCache.Store(key, m)
	return m
}

func nameFor(names map[string]string, addr, given string) string {
	if given != "" && given != "(Unknown)" && given != "null" {
		return given
	}
	parts := strings.Split(addr, "~")
	out := []string{}
	for _, p := range parts {
		if n := names[numKey(p)]; n != "" && len(numKey(p)) >= 5 {
			out = append(out, n)
		} else {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func xattrs(se xml.StartElement) map[string]string {
	m := map[string]string{}
	for _, a := range se.Attr {
		if a.Name.Local == "data" { // a picture of an MMS, inline: not needed for the list
			m["hasData"] = "1"
			continue
		}
		m[a.Name.Local] = a.Value
	}
	return m
}

// ---------- messages and the call log: every file as one list ----------
//
// Each backup adds a file with only what is new (older backups wrote full copies), so the
// list is all of them together, each message or call once.

type pbMerged struct {
	mu    sync.Mutex
	files map[string]bool // the files already read: path|mod|size
	seen  map[uint64]bool // hashed message or call keys already in (avoids retaining full bodies)
	convs map[string]*pbConv
	msgs  map[string][]map[string]any // by conversation, oldest first
	list  []map[string]any            // conversations or calls, newest first
	used  time.Time
}

type pbConv struct {
	addr, given, last string
	n                 int
	at                int64
	out               bool
}

const pbKept = 16 // backups' lists held in memory

var (
	pbMergedMu    sync.Mutex
	pbMergedCache = map[string]*pbMerged{}
)

func pbSig(f pbFile) string { return fmt.Sprintf("%s|%d|%d", f.Path, f.Mod, f.Size) }

func pbHashKey(k string) uint64 {
	h := fnv.New64a()
	io.WriteString(h, k)
	return h.Sum64()
}

// pbMergedKey does not include contacts: renaming or adding a contact resolves at read time
// instead of invalidating and re-parsing every historical SMS/MMS XML snapshot.
func pbMergedKey(id, kind string) string {
	return id + "|" + kind
}

// pbMergedCount: how many messages or calls the files hold together, when already read.
func pbMergedCount(id, kind string, files []pbFile) (int, bool) {
	pbMergedMu.Lock()
	x := pbMergedCache[pbMergedKey(id, kind)]
	pbMergedMu.Unlock()
	if x == nil || !x.mu.TryLock() {
		return 0, false
	}
	defer x.mu.Unlock()
	for _, f := range files {
		if !x.files[pbSig(f)] {
			return 0, false
		}
	}
	return len(x.seen), len(x.files) == len(files)
}

func (a *App) pbIndexDir() string {
	if a == nil || a.dir == "" {
		return ""
	}
	return filepath.Join(a.dir, "phonebackup-index")
}

type pbDiskIndex struct {
	V     int                         `json:"v"`
	Files map[string]bool             `json:"files"`
	Seen  []uint64                    `json:"seen"`
	Convs map[string]*pbConvDisk      `json:"convs,omitempty"`
	Msgs  map[string][]map[string]any `json:"msgs,omitempty"`
	List  []map[string]any            `json:"list,omitempty"`
}

type pbConvDisk struct {
	Addr  string `json:"addr"`
	Given string `json:"given,omitempty"`
	Last  string `json:"last,omitempty"`
	N     int    `json:"n"`
	At    int64  `json:"at"`
	Out   bool   `json:"out,omitempty"`
}

func pbIndexPath(indexDir, key string) string {
	if indexDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(indexDir, hex.EncodeToString(sum[:16])+".json.gz")
}

func pbLoadIndex(indexDir, key string) *pbMerged {
	p := pbIndexPath(indexDir, key)
	if p == "" {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	defer gr.Close()
	var di pbDiskIndex
	if err := json.NewDecoder(gr).Decode(&di); err != nil || di.V != 1 || di.Files == nil {
		return nil
	}
	seen := make(map[uint64]bool, len(di.Seen))
	for _, k := range di.Seen {
		seen[k] = true
	}
	convs := make(map[string]*pbConv, len(di.Convs))
	for k, v := range di.Convs {
		if v == nil {
			continue
		}
		convs[k] = &pbConv{addr: v.Addr, given: v.Given, last: v.Last, n: v.N, at: v.At, out: v.Out}
	}
	// JSON decodes numbers as float64; restore int64 dates so sorting & comparisons work identically.
	fixDate := func(m map[string]any) {
		if d, ok := m["date"].(float64); ok {
			m["date"] = int64(d)
		}
	}
	for _, l := range di.Msgs {
		for _, m := range l {
			fixDate(m)
		}
	}
	for _, m := range di.List {
		fixDate(m)
	}
	msgs := di.Msgs
	if msgs == nil {
		msgs = map[string][]map[string]any{}
	}
	list := di.List
	if list == nil {
		list = []map[string]any{}
	}
	return &pbMerged{files: di.Files, seen: seen, convs: convs, msgs: msgs, list: list, used: time.Now()}
}

func pbSaveIndex(indexDir, key string, x *pbMerged) {
	p := pbIndexPath(indexDir, key)
	if p == "" {
		return
	}
	seen := make([]uint64, 0, len(x.seen))
	for k := range x.seen {
		seen = append(seen, k)
	}
	convs := make(map[string]*pbConvDisk, len(x.convs))
	for k, v := range x.convs {
		convs[k] = &pbConvDisk{Addr: v.addr, Given: v.given, Last: v.last, N: v.n, At: v.at, Out: v.out}
	}
	di := pbDiskIndex{V: 1, Files: x.files, Seen: seen, Convs: convs, Msgs: x.msgs, List: x.list}
	if err := os.MkdirAll(indexDir, 0o700); err != nil {
		return
	}
	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	gw, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	err = json.NewEncoder(gw).Encode(&di)
	if ce := gw.Close(); err == nil {
		err = ce
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		os.Remove(tmp)
		return
	}
	os.Rename(tmp, p)
}

// pbMerge reads what is not read yet of a backup's files (newest first). The lists it
// returns are not changed afterwards. A file that cannot be read (one still arriving) is
// left out, unless none can.
func pbMerge(st Store, id, kind, base string, files []pbFile, names map[string]string, indexDir ...string) (*pbMerged, []map[string]any, map[string][]map[string]any, error) {
	idxDir := ""
	if len(indexDir) > 0 {
		idxDir = indexDir[0]
	}
	key := pbMergedKey(id, kind)
	pbMergedMu.Lock()
	x := pbMergedCache[key]
	if x == nil {
		if idxDir != "" {
			if loaded := pbLoadIndex(idxDir, key); loaded != nil {
				x = loaded
			}
		}
		if x == nil {
			x = &pbMerged{}
		}
		if len(pbMergedCache) >= pbKept {
			oldest := ""
			for k, v := range pbMergedCache {
				if oldest == "" || v.used.Before(pbMergedCache[oldest].used) {
					oldest = k
				}
			}
			delete(pbMergedCache, oldest)
		}
		pbMergedCache[key] = x
	}
	x.used = time.Now()
	pbMergedMu.Unlock()

	x.mu.Lock()
	defer x.mu.Unlock()
	now := map[string]bool{}
	for _, f := range files {
		now[pbSig(f)] = true
	}
	gone := x.files == nil
	for sig := range x.files {
		gone = gone || !now[sig]
	}
	dirty := false
	if gone { // the first time, or a file was removed or changed: start again
		x.files, x.seen, x.convs, x.msgs, x.list = map[string]bool{}, map[uint64]bool{}, map[string]*pbConv{}, map[string][]map[string]any{}, []map[string]any{}
		dirty = true
	}
	toRead := []pbFile{}
	read := 0
	for _, f := range files {
		if x.files[pbSig(f)] {
			read++
			continue
		}
		toRead = append(toRead, f)
	}
	type parsedFile struct {
		f     pbFile
		err   error
		calls []struct {
			k uint64
			c map[string]any
		}
		msgs []struct {
			k                      uint64
			addr, name, body       string
			at                     int64
			out                    bool
			msg                    map[string]any
		}
	}
	parsed := make([]parsedFile, len(toRead))
	if len(toRead) > 0 {
		workers := len(toRead)
		if workers > 4 {
			workers = 4
		}
		jobs := make(chan int, len(toRead))
		for i := range toRead {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					f := toRead[i]
					pf := parsedFile{f: f}
					fullPath := path.Join(base, f.Path)
					if kind == "calls" {
						pf.err = pbReadCalls(st, fullPath, func(k string, c map[string]any) {
							pf.calls = append(pf.calls, struct {
								k uint64
								c map[string]any
							}{pbHashKey(k), c})
						})
					} else {
						pf.err = pbReadMessages(st, fullPath, func(k, addr, name, body string, at int64, out bool, msg map[string]any) {
							pf.msgs = append(pf.msgs, struct {
								k                uint64
								addr, name, body string
								at               int64
								out              bool
								msg              map[string]any
							}{pbHashKey(k), addr, name, body, at, out, msg})
						})
					}
					parsed[i] = pf
				}
			}()
		}
		wg.Wait()
	}
	added := map[string]bool{} // conversations that got messages
	calls := []map[string]any{}
	var last error
	for _, pf := range parsed {
		if pf.err != nil {
			last = pf.err
			continue
		}
		if kind == "calls" {
			for _, it := range pf.calls {
				if !x.seen[it.k] {
					x.seen[it.k] = true
					calls = append(calls, it.c)
				}
			}
		} else {
			for _, it := range pf.msgs {
				if x.seen[it.k] {
					continue
				}
				x.seen[it.k] = true
				ck := convKey(it.addr)
				x.msgs[ck] = append(x.msgs[ck], it.msg)
				added[ck] = true
				cv := x.convs[ck]
				if cv == nil {
					cv = &pbConv{addr: it.addr}
					x.convs[ck] = cv
				}
				cv.n++
				if it.at >= cv.at {
					cv.at, cv.last, cv.out = it.at, it.body, it.out
					cv.given = it.name
				}
			}
		}
		x.files[pbSig(pf.f)] = true
		dirty = true
		read++
	}
	for k := range added {
		l := append([]map[string]any{}, x.msgs[k]...)
		sort.SliceStable(l, func(i, k int) bool { return l[i]["date"].(int64) < l[k]["date"].(int64) })
		x.msgs[k] = l
	}
	if len(added) > 0 || len(calls) > 0 {
		out := []map[string]any{}
		if kind == "calls" {
			out = append(append(out, x.list...), calls...)
		} else {
			for _, cv := range x.convs {
				out = append(out, map[string]any{"address": cv.addr, "given": cv.given, "count": cv.n, "date": cv.at, "last": ackClip(cv.last, 140), "out": cv.out})
			}
		}
		sort.SliceStable(out, func(i, k int) bool { return out[i]["date"].(int64) > out[k]["date"].(int64) })
		x.list = out
	}
	if read == 0 && last != nil {
		return nil, nil, nil, last
	}
	if dirty && idxDir != "" {
		pbSaveIndex(idxDir, key, x)
	}
	// Resolve contact display names at read time so contact edits never invalidate the cache.
	out := make([]map[string]any, len(x.list))
	for i, item := range x.list {
		cp := make(map[string]any, len(item)+1)
		for k, v := range item {
			cp[k] = v
		}
		if kind == "calls" {
			num, _ := cp["number"].(string)
			given, _ := cp["given"].(string)
			delete(cp, "given")
			cp["name"] = nameFor(names, num, given)
		} else {
			addr, _ := cp["address"].(string)
			given, _ := cp["given"].(string)
			delete(cp, "given")
			cp["name"] = nameFor(names, addr, given)
		}
		out[i] = cp
	}
	msgs := make(map[string][]map[string]any, len(x.msgs))
	for k, v := range x.msgs {
		msgs[k] = v
	}
	return x, out, msgs, nil
}

// pbCalls: the call log, newest first.
func pbCalls(st Store, id, base string, files []pbFile, names map[string]string) ([]map[string]any, error) {
	return pbCallsWithIndex(st, id, base, files, names, "")
}

func pbCallsWithIndex(st Store, id, base string, files []pbFile, names map[string]string, indexDir string) ([]map[string]any, error) {
	_, l, _, err := pbMerge(st, id, "calls", base, files, names, indexDir)
	return l, err
}

// pbMessages lists the conversations (thread == ""), or one conversation's messages,
// oldest first. Pictures of MMS messages are not sent, only that there was one.
func pbMessages(st Store, id, base string, files []pbFile, thread string, names map[string]string) ([]map[string]any, error) {
	return pbMessagesWithIndex(st, id, base, files, thread, names, "")
}

func pbMessagesWithIndex(st Store, id, base string, files []pbFile, thread string, names map[string]string, indexDir string) ([]map[string]any, error) {
	_, convs, msgs, err := pbMerge(st, id, "sms", base, files, names, indexDir)
	if err != nil || thread == "" {
		return convs, err
	}
	if l := msgs[convKey(thread)]; l != nil {
		return l, nil
	}
	return []map[string]any{}, nil
}

var callTypes = map[string]string{"1": "incoming", "2": "outgoing", "3": "missed", "4": "voicemail", "5": "rejected", "6": "blocked"}

func pbReadCalls(st Store, p string, add func(key string, c map[string]any)) error {
	rc, err := st.Open(p, 0)
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	d.Strict = false
	for {
		t, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := t.(xml.StartElement)
		if !ok || se.Name.Local != "call" {
			continue
		}
		m := xattrs(se)
		dt, _ := strconv.ParseInt(m["date"], 10, 64)
		dur, _ := strconv.ParseInt(m["duration"], 10, 64)
		ty := callTypes[m["type"]]
		if ty == "" {
			ty = "other"
		}
		num := m["number"]
		if num == "null" {
			num = ""
		}
		add(num+"|"+m["date"]+"|"+m["type"]+"|"+m["duration"], map[string]any{"number": num, "given": m["contact_name"], "date": dt / 1000, "duration": dur, "type": ty})
	}
}

// ---------- messages ----------

// convKey: which conversation a number or group of numbers belongs to.
func convKey(addr string) string {
	k := numKey(addr)
	if k == "" || strings.Contains(addr, "~") {
		return strings.ToLower(addr)
	}
	return k
}

// pbNoData leaves the inline pictures (data="base64…") out of the XML as it is read: they
// are most of the file, are not shown in the list, and the XML decoder is slow on them.
type pbNoData struct {
	r    *bufio.Reader
	buf  []byte // read and not yet handed out
	tail []byte // the last bytes handed out, for a marker split over two reads
	skip bool
}

var pbDataAttr = []byte(` data="`)

func (x *pbNoData) Read(p []byte) (int, error) {
	for len(x.buf) == 0 {
		chunk, err := x.r.ReadSlice('"')
		if x.skip {
			if err == nil { // the closing quote
				x.skip = false
				x.buf, x.tail = []byte{'"'}, x.tail[:0]
				continue
			}
			if err != bufio.ErrBufferFull {
				return 0, err
			}
			continue
		}
		if len(chunk) > 0 {
			x.buf = chunk // valid until the next ReadSlice, which is after it is handed out
			joined := append(x.tail, chunk[max(0, len(chunk)-len(pbDataAttr)):]...)
			x.skip = err == nil && bytes.HasSuffix(joined, pbDataAttr)
			x.tail = append(x.tail[:0], joined[max(0, len(joined)-len(pbDataAttr)):]...)
			break
		}
		if err != nil && err != bufio.ErrBufferFull {
			return 0, err
		}
	}
	n := copy(p, x.buf)
	x.buf = x.buf[n:]
	return n, nil
}

func pbReadMessages(st Store, p string, add func(key, addr, name, body string, at int64, out bool, msg map[string]any)) error {
	rc, err := st.Open(p, 0)
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(&pbNoData{r: bufio.NewReaderSize(rc, 512<<10)})
	d.Strict = false
	var mms map[string]any
	var mmsAddr, mmsKey string
	var mmsText []string
	var mmsMedia []string
	for {
		t, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch x := t.(type) {
		case xml.StartElement:
			switch x.Name.Local {
			case "sms":
				m := xattrs(x)
				dt, _ := strconv.ParseInt(m["date"], 10, 64)
				body := m["body"]
				if body == "null" {
					body = ""
				}
				out := m["type"] == "2" || m["type"] == "4" || m["type"] == "5" || m["type"] == "6"
				add(fmt.Sprintf("s|%s|%s|%t|%s", convKey(m["address"]), m["date"], out, body), m["address"], m["contact_name"], body, dt/1000, out, map[string]any{"date": dt / 1000, "out": out, "body": body})
			case "mms":
				m := xattrs(x)
				dt, _ := strconv.ParseInt(m["date"], 10, 64)
				mms = map[string]any{"date": dt / 1000, "out": m["msg_box"] == "2" || m["msg_box"] == "4", "name": m["contact_name"]}
				mmsAddr, mmsText, mmsMedia = m["address"], nil, nil
				mmsKey = fmt.Sprintf("m|%s|%s|%s|%s|%s", convKey(mmsAddr), m["date"], m["msg_box"], m["m_id"], m["tr_id"])
			case "part":
				if mms != nil {
					m := xattrs(x)
					ct := m["ct"]
					switch {
					case ct == "text/plain" && m["text"] != "null":
						mmsText = append(mmsText, m["text"])
					case ct == "application/smil" || ct == "":
					default:
						mmsMedia = append(mmsMedia, ct)
					}
				}
			}
		case xml.EndElement:
			if x.Name.Local == "mms" && mms != nil {
				body := strings.Join(mmsText, "\n")
				mms["body"] = body
				key := mmsKey + "|" + body + "|" + strings.Join(mmsMedia, ",")
				if len(mmsMedia) > 0 {
					mms["media"] = mmsMedia
					if body == "" {
						body = "[" + strings.Split(mmsMedia[0], "/")[0] + "]"
					}
				}
				nm, _ := mms["name"].(string)
				delete(mms, "name")
				add(key, mmsAddr, nm, body, mms["date"].(int64), mms["out"].(bool), mms)
				mms = nil
			}
		}
	}
}

// ---------- apps ----------

func pbApps(st Store, p string, sc *pbScan) ([]map[string]any, error) {
	b, err := pbReadFile(st, p, 32<<20)
	if err != nil {
		return nil, err
	}
	var al struct {
		Apps []map[string]any `json:"apps"`
	}
	if err := json.Unmarshal(b, &al); err != nil {
		return nil, err
	}
	// the APK files saved for each app: "Apps/<label> (<package>)/<version>/base.apk"
	apk := map[string]int64{}
	vers := map[string][]string{}
	for _, f := range sc.files["apps"] {
		parts := strings.Split(f.Path, "/")
		if len(parts) < 4 {
			continue
		}
		dir := parts[1]
		i := strings.LastIndex(dir, " (")
		if i < 0 || !strings.HasSuffix(dir, ")") {
			continue
		}
		pkg := dir[i+2 : len(dir)-1]
		apk[pkg] += f.Size
		v := parts[2]
		if l := vers[pkg]; len(l) == 0 || l[len(l)-1] != v {
			vers[pkg] = append(vers[pkg], v)
		}
	}
	for _, x := range al.Apps {
		pkg, _ := x["package"].(string)
		x["apkBytes"] = apk[pkg]
		x["saved"] = vers[pkg]
	}
	sort.SliceStable(al.Apps, func(i, k int) bool {
		a, _ := al.Apps[i]["name"].(string)
		b, _ := al.Apps[k]["name"].(string)
		return strings.ToLower(a) < strings.ToLower(b)
	})
	return al.Apps, nil
}
