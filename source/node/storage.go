package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`
	// Tree: a folder's total size, from the live index (0.9.1); 0 when not known
	Tree int64 `json:"tree,omitempty"`
}

var errNoAppend = errors.New("this storage cannot resume a partial upload")

// Store is one browsable, readable, writable place: a published folder, another
// node's folder, a NAS share or a cloud remote. Paths are slash-separated and
// relative to the store's root.
type Store interface {
	List(p string) ([]Entry, error)
	Stat(p string) (Entry, error)
	Open(p string, off int64) (io.ReadCloser, error)
	Create(p string, off int64) (io.WriteCloser, error)
	Mkdir(p string) error
	Remove(p string) error
	Rename(from, to string) error
	Close()
}

func cleanRel(p string) string {
	return strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
}

// ---------- locations ----------

// A location is "n/<node>/<folder>/<path>" or "s/<storage>/<path>".
type Loc struct {
	Kind   string // n, s
	ID     string
	Folder string
	Path   string
}

func parseLoc(s string) (Loc, error) {
	parts := strings.SplitN(strings.TrimPrefix(s, "/"), "/", 4)
	if len(parts) < 2 || (parts[0] != "n" && parts[0] != "s") || parts[1] == "" {
		return Loc{}, errors.New("bad location")
	}
	l := Loc{Kind: parts[0], ID: parts[1]}
	if l.Kind == "n" {
		if len(parts) > 2 {
			l.Folder = parts[2]
		}
		if len(parts) > 3 {
			l.Path = cleanRel(parts[3])
		}
	} else {
		rest := strings.Join(parts[2:], "/")
		l.Path = cleanRel(rest)
	}
	return l, nil
}

func (l Loc) String() string {
	if l.Kind == "n" {
		return strings.TrimSuffix("n/"+l.ID+"/"+l.Folder+"/"+l.Path, "/")
	}
	return strings.TrimSuffix("s/"+l.ID+"/"+l.Path, "/")
}

func (l Loc) Root() string {
	if l.Kind == "n" {
		return "n/" + l.ID + "/" + l.Folder
	}
	return "s/" + l.ID
}

func (l Loc) Join(name string) Loc {
	l.Path = cleanRel(l.Path + "/" + name)
	return l
}

func (l Loc) Base() string {
	if l.Path == "" {
		if l.Kind == "n" {
			return l.Folder
		}
		return l.ID
	}
	return path.Base("/" + l.Path)
}

func (l Loc) Parent() Loc {
	l.Path = cleanRel(path.Dir("/" + l.Path))
	return l
}

// ---------- local folder ----------

type localStore struct {
	base   string
	strict bool // published folders: never follow links outside
	noSub  bool // published without subfolders: only the files directly inside
	// subfolders that do not inherit the publishing (relative, slash-separated)
	exclude []string
}

// folderAccessError distinguishes a missing/wrong published path from a
// permission refusal so the UI can show explicit diagnostics and actions.
type folderAccessError struct {
	Reason string // "missing_path" or "no_permission"
	Path   string // filesystem path that failed
	Msg    string
}

func (e *folderAccessError) Error() string { return e.Msg }

func (s *localStore) abs(p string) (string, error) {
	if s.noSub && strings.Contains(cleanRel(p), "/") {
		return "", errors.New("subfolders of this folder are not published")
	}
	if excludedPath(s.exclude, p) {
		return "", errors.New("this subfolder is not published")
	}
	full := filepath.Join(s.base, filepath.FromSlash(cleanRel(p)))
	if !s.strict {
		return full, nil
	}
	base, err := filepath.EvalSymlinks(s.base)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", &folderAccessError{Reason: "no_permission", Path: s.base, Msg: folderErr(err).Error()}
		}
		return "", &folderAccessError{Reason: "missing_path", Path: s.base, Msg: fmt.Sprintf("the published path %q does not exist on this device", s.base)}
	}
	// resolve the deepest existing parent and make sure it stays inside the folder
	probe := full
	for {
		if real, err := filepath.EvalSymlinks(probe); err == nil {
			if real != base && !strings.HasPrefix(real, strings.TrimRight(base, string(filepath.Separator))+string(filepath.Separator)) {
				return "", errors.New("path is outside the published folder")
			}
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	// Junctions and mount points are not followed by EvalSymlinks on Windows, so check
	// every component below the folder and refuse links, reparse points, alternate data
	// streams and reserved device names.
	rel := cleanRel(p)
	if rel == "" {
		return full, nil
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == ".." || strings.Contains(part, ":") || reservedName(part) {
			return "", errors.New("that name is not allowed")
		}
	}
	cur := s.base
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			break // does not exist yet (a new file or folder)
		}
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", errors.New("links and junctions inside published folders are not followed")
		}
	}
	return full, nil
}

func reservedName(n string) bool {
	b := strings.ToUpper(strings.TrimRight(strings.SplitN(n, ".", 2)[0], " "))
	switch b {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(b) == 4 && (strings.HasPrefix(b, "COM") || strings.HasPrefix(b, "LPT")) && b[3] >= '0' && b[3] <= '9' {
		return true
	}
	return false
}

func fiEntry(fi os.FileInfo) Entry {
	return Entry{Name: fi.Name(), Dir: fi.IsDir(), Size: fi.Size(), Mod: fi.ModTime().Unix()}
}

func (s *localStore) List(p string) ([]Entry, error) {
	f, err := s.abs(p)
	if err != nil {
		return nil, err
	}
	if s.noSub && cleanRel(p) != "" {
		return nil, errors.New("subfolders of this folder are not published")
	}
	ents, err := os.ReadDir(f)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, &folderAccessError{Reason: "no_permission", Path: f, Msg: folderErr(err).Error()}
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, &folderAccessError{Reason: "missing_path", Path: f, Msg: fmt.Sprintf("the folder path %q no longer exists on this device", f)}
		}
		return nil, folderErr(err)
	}
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(f, e.Name())); err == nil {
				fi = st
			}
		}
		if s.noSub && fi.IsDir() {
			continue
		}
		if len(s.exclude) > 0 && excludedPath(s.exclude, path.Join(cleanRel(p), e.Name())) {
			continue
		}
		if !fi.IsDir() && (isMarksFile(e.Name()) || isThumbFile(e.Name())) {
			continue // 0.8.0: a video's bookmarks (watch together) and hidden thumbnails stay out of sight
		}
		if fi.IsDir() && (e.Name() == "@eaDir" || e.Name() == "#recycle" || e.Name() == "#snapshot") {
			continue // Synology housekeeping folders
		}
		en := fiEntry(fi)
		en.Name = e.Name()
		out = append(out, en)
	}
	return out, nil
}

func (s *localStore) Stat(p string) (Entry, error) {
	f, err := s.abs(p)
	if err != nil {
		return Entry{}, err
	}
	fi, err := os.Stat(f)
	if err != nil {
		return Entry{}, os.ErrNotExist
	}
	return fiEntry(fi), nil
}

func (s *localStore) Open(p string, off int64) (io.ReadCloser, error) {
	f, err := s.abs(p)
	if err != nil {
		return nil, err
	}
	fh, err := os.Open(f)
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if _, err := fh.Seek(off, io.SeekStart); err != nil {
			fh.Close()
			return nil, err
		}
	}
	return fh, nil
}

func (s *localStore) Create(p string, off int64) (io.WriteCloser, error) {
	f, err := s.abs(p)
	if err != nil {
		return nil, err
	}
	os.MkdirAll(filepath.Dir(f), 0o755)
	flag := os.O_WRONLY | os.O_CREATE
	if off == 0 {
		flag |= os.O_TRUNC
	}
	fh, err := os.OpenFile(f, flag, 0o644)
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if err := fh.Truncate(off); err != nil {
			fh.Close()
			return nil, err
		}
		fh.Seek(off, io.SeekStart)
	}
	return fh, nil
}

func (s *localStore) Mkdir(p string) error {
	f, err := s.abs(p)
	if err != nil {
		return err
	}
	return os.MkdirAll(f, 0o755)
}

func (s *localStore) Remove(p string) error {
	if cleanRel(p) == "" {
		return errors.New("the folder itself cannot be deleted")
	}
	f, err := s.abs(p)
	if err != nil {
		return err
	}
	isFile := false
	if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
		isFile = true
	}
	if err := os.RemoveAll(f); err != nil {
		return err
	}
	if isFile {
		os.Remove(thumbSidecarPath(f))
	}
	return nil
}

func (s *localStore) Rename(from, to string) error {
	a, err := s.abs(from)
	if err != nil {
		return err
	}
	b, err := s.abs(to)
	if err != nil {
		return err
	}
	if err := os.Rename(a, b); err != nil {
		return err
	}
	if fi, err := os.Stat(b); err == nil && !fi.IsDir() {
		oldSidecar, newSidecar := thumbSidecarPath(a), thumbSidecarPath(b)
		if oldSidecar != newSidecar {
			if _, err := os.Stat(oldSidecar); err == nil {
				if os.Rename(oldSidecar, newSidecar) == nil {
					hideFile(newSidecar)
				}
			}
		}
	}
	return nil
}

func (s *localStore) Close() {}

// ---------- another node ----------

type nodeStore struct {
	a      *App
	node   string
	root   string // "n/<node>/<folder>"
	assert func(method, p string) string
}

func (s *nodeStore) loc(p string) string { return s.root + "/" + cleanRel(p) }

func (s *nodeStore) do(method, api, p string, q url.Values, body io.Reader, off int64) (*http.Response, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("loc", s.loc(p))
	if off > 0 {
		q.Set("off", strconv.FormatInt(off, 10))
	}
	resp, err := s.a.peerDo(s.node, method, api+"?"+q.Encode(), body, s.assert(method, api), 0)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct{ Error string }
		json.NewDecoder(resp.Body).Decode(&e)
		if resp.StatusCode == 404 {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("%s", e.Error)
	}
	return resp, nil
}

func (s *nodeStore) List(p string) ([]Entry, error) {
	resp, err := s.do("GET", "/api/fs/list", p, nil, nil, 0)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct{ Entries []Entry }
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out.Entries, err
}

func (s *nodeStore) Stat(p string) (Entry, error) {
	resp, err := s.do("GET", "/api/fs/list", p, url.Values{"stat": {"1"}}, nil, 0)
	if err != nil {
		return Entry{}, err
	}
	defer resp.Body.Close()
	var out struct{ Entry Entry }
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out.Entry, err
}

func (s *nodeStore) Open(p string, off int64) (io.ReadCloser, error) {
	resp, err := s.do("GET", "/api/fs/read", p, url.Values{"raw": {"1"}}, nil, off)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

type pipeWriter struct {
	pw   *io.PipeWriter
	done chan error
}

func (w *pipeWriter) Write(b []byte) (int, error) { return w.pw.Write(b) }
func (w *pipeWriter) Close() error {
	w.pw.Close()
	return <-w.done
}

func (s *nodeStore) Create(p string, off int64) (io.WriteCloser, error) {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		resp, err := s.do("PUT", "/api/fs/write", p, nil, pr, off)
		if err == nil {
			resp.Body.Close()
		}
		pr.CloseWithError(err)
		done <- err
	}()
	return &pipeWriter{pw, done}, nil
}

func (s *nodeStore) op(op, p, to string) error {
	b, _ := json.Marshal(map[string]string{"op": op, "loc": s.loc(p), "to": s.loc(to)})
	resp, err := s.a.peerDo(s.node, "POST", "/api/fs/op", strings.NewReader(string(b)), s.assert("POST", "/api/fs/op"), 60*time.Second)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		json.NewDecoder(resp.Body).Decode(&e)
		return errors.New(e.Error)
	}
	return nil
}

func (s *nodeStore) Mkdir(p string) error         { return s.op("mkdir", p, "") }
func (s *nodeStore) Remove(p string) error        { return s.op("delete", p, "") }
func (s *nodeStore) Rename(from, to string) error { return s.op("rename", from, to) }
func (s *nodeStore) Close()                       {}

// ---------- opening a location ----------

// openStore opens the store for a location's root. auth signs requests to other nodes.
func (a *App) openStore(l Loc, auth func(target, method, p string) string) (Store, error) {
	a.mu.Lock()
	self := a.node.NodeID
	if l.Kind == "n" {
		if l.ID == self {
			for _, f := range a.node.Folders {
				if f.Name == l.Folder {
					a.mu.Unlock()
					return &localStore{base: f.Path, strict: true, noSub: f.NoSub, exclude: f.Exclude}, nil
				}
			}
			a.mu.Unlock()
			return nil, errors.New("folder not found: " + l.Folder)
		}
		a.mu.Unlock()
		if auth == nil {
			return nil, errors.New("no authority to reach another node")
		}
		node := l.ID
		return &nodeStore{a: a, node: node, root: l.Root(), assert: func(m, p string) string { return auth(node, m, p) }}, nil
	}
	rec := decode[StorageRec](a.recGet("storage", l.ID))
	rclone := a.rclonePath()
	via := ""
	if rec != nil {
		via = a.storageViaLocked(rec)
	}
	viaOn := via != "" && via != self && a.isOnline(via)
	a.mu.Unlock()
	if rec == nil {
		return nil, errors.New("storage connection not found")
	}
	// cloud storage through the relay holder (and storage set to go through one device):
	// this device reaches it through that device's file API (0.6.9)
	if viaOn && auth != nil {
		return &nodeStore{a: a, node: via, root: l.Root(), assert: func(m, p string) string { return auth(via, m, p) }}, nil
	}
	if rec.Type == "cloud" {
		cp := *rec
		cp.Opts = map[string]string{}
		for k, v := range rec.Opts {
			cp.Opts[k] = v
		}
		cp.Opts["__id"] = l.ID
		a.mu.Lock()
		if t := a.node.TokenOverride[l.ID]; t != "" {
			cp.Opts["token"] = t
		}
		a.mu.Unlock()
		rec = &cp
	}
	return openBackend(rec, rclone)
}

func (a *App) rclonePath() string {
	if a.node.RclonePath != "" {
		return a.node.RclonePath
	}
	name := "rclone"
	if osName() == "windows" {
		name = "rclone.exe"
	}
	if p := filepath.Join(a.exeDir, name); fileExists(p) {
		return p
	}
	return name
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// folderErr explains a folder that cannot be read. On a NAS this is nearly always the
// package's own account lacking permission on a subfolder.
func folderErr(err error) error {
	if errors.Is(err, os.ErrPermission) {
		if isDSM() {
			return errors.New("Action Tunnel has no permission to open this folder. In DSM: Control Panel › Shared Folder › Edit › Permissions › System internal user › ActionTunnel › Read/Write (apply to subfolders), or Advanced Permissions › Apply to this folder, subfolders and files")
		}
		return errors.New("Action Tunnel has no permission to open this folder")
	}
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("that folder no longer exists")
	}
	return errors.New("cannot open that folder")
}

// Hasher: a store that can compute a file's SHA-256 where the file is (0.7.0), so a
// transfer's check does not read the whole copy back over the network.
type Hasher interface {
	Hash(p string) ([]byte, error)
}

func (s *localStore) Hash(p string) ([]byte, error) {
	r, err := s.Open(p, 0)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, r, make([]byte, 1<<20)); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// Hash asks the device to hash its own file; nil (and the caller reads it back) when the
// device is older than 0.7.0.
func (s *nodeStore) Hash(p string) ([]byte, error) {
	b, _ := json.Marshal(map[string]string{"op": "sha256", "loc": s.loc(p)})
	resp, err := s.a.peerDo(s.node, "POST", "/api/fs/op", strings.NewReader(string(b)), s.assert("POST", "/api/fs/op"), 0)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	var out struct {
		SHA256 string `json:"sha256"`
		Error  string
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.SHA256 == "" {
		return nil, nil
	}
	return hex.DecodeString(out.SHA256)
}
