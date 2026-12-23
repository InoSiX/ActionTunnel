package main

// Storage backends: SMB 2/3 (Windows shares, Samba, NAS), FTP and FTPS, SFTP,
// WebDAV, cloud services through rclone (Google Drive, OneDrive, Dropbox, S3,
// Backblaze B2, Box, pCloud, Mega and 60 more), and mounted paths (NFS, UNC).

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cloudsoda/go-smb2"
	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"
	"github.com/studio-b12/gowebdav"
	"golang.org/x/crypto/ssh"
)

func openBackend(r *StorageRec, rclone string) (Store, error) {
	st, err := openBackend1(r, rclone)
	if err != nil {
		return nil, err
	}
	return limitFolders(st, r), nil
}

func openBackend1(r *StorageRec, rclone string) (Store, error) {
	switch r.Type {
	case "smb":
		return openSMB(r)
	case "ftp", "ftps":
		return openFTP(r)
	case "sftp":
		return openSFTP(r)
	case "webdav", "webdavs":
		return openWebDAV(r)
	case "cloud":
		return openRclone(r, rclone)
	case "path", "nfs":
		if r.Share == "" {
			return nil, errors.New("no path set")
		}
		return &localStore{base: r.Share, strict: true}, nil
	}
	return nil, errors.New("unknown storage type " + r.Type)
}

func hostPort(r *StorageRec, def int) string {
	p := r.Port
	if p == 0 {
		p = def
	}
	return net.JoinHostPort(r.Host, strconv.Itoa(p))
}

func joinBase(base, p string) string {
	return cleanRel(strings.Trim(base, "/\\") + "/" + p)
}

// ---------- SMB ----------

type smbStore struct {
	conn  net.Conn
	sess  *smb2.Session
	share *smb2.Share
	base  string
}

func openSMB(r *StorageRec) (Store, error) {
	share, base, _ := strings.Cut(strings.Trim(strings.ReplaceAll(r.Share, "\\", "/"), "/"), "/")
	if share == "" {
		return nil, errors.New("enter the share name, for example \"media\" or \"media/films\"")
	}
	c, err := net.DialTimeout("tcp", hostPort(r, 445), 8*time.Second)
	if err != nil {
		return nil, err
	}
	d := &smb2.Dialer{Initiator: &smb2.NTLMInitiator{User: r.User, Password: r.Pass, Domain: r.Opts["domain"]}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	s, err := d.DialConn(ctx, c, hostPort(r, 445))
	cancel()
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("SMB sign-in failed: %v", err)
	}
	fs, err := s.Mount(share)
	if err != nil {
		s.Logoff()
		c.Close()
		return nil, fmt.Errorf("cannot open share %q: %v", share, err)
	}
	return &smbStore{conn: c, sess: s, share: fs, base: base}, nil
}

func (s *smbStore) p(p string) string { return strings.ReplaceAll(joinBase(s.base, p), "/", `\`) }

func (s *smbStore) List(p string) ([]Entry, error) {
	l, err := s.share.ReadDir(s.p(p))
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, fi := range l {
		out = append(out, fiEntry(fi))
	}
	return out, nil
}
func (s *smbStore) Stat(p string) (Entry, error) {
	fi, err := s.share.Stat(s.p(p))
	if err != nil {
		return Entry{}, os.ErrNotExist
	}
	return fiEntry(fi), nil
}
func (s *smbStore) Open(p string, off int64) (io.ReadCloser, error) {
	f, err := s.share.Open(s.p(p))
	if err != nil {
		return nil, err
	}
	if off > 0 {
		f.Seek(off, io.SeekStart)
	}
	return f, nil
}
func (s *smbStore) Create(p string, off int64) (io.WriteCloser, error) {
	full := s.p(p)
	if dir := path.Dir(strings.ReplaceAll(full, `\`, "/")); dir != "." {
		s.share.MkdirAll(strings.ReplaceAll(dir, "/", `\`), 0o755)
	}
	flag := os.O_WRONLY | os.O_CREATE
	if off == 0 {
		flag |= os.O_TRUNC
	}
	f, err := s.share.OpenFile(full, flag, 0o644)
	if err != nil {
		return nil, err
	}
	if off > 0 {
		f.Truncate(off)
		f.Seek(off, io.SeekStart)
	}
	return f, nil
}
func (s *smbStore) Mkdir(p string) error  { return s.share.MkdirAll(s.p(p), 0o755) }
func (s *smbStore) Remove(p string) error { return s.share.RemoveAll(s.p(p)) }
func (s *smbStore) Rename(a, b string) error {
	return s.share.Rename(s.p(a), s.p(b))
}
func (s *smbStore) Close() {
	s.share.Umount()
	s.sess.Logoff()
	s.conn.Close()
}

// ---------- FTP / FTPS ----------

type ftpStore struct {
	c    *ftp.ServerConn
	base string
}

func openFTP(r *StorageRec) (Store, error) {
	opts := []ftp.DialOption{ftp.DialWithTimeout(10 * time.Second)}
	if r.Type == "ftps" {
		tc := storageTLS(r, r.Host)
		if r.Opts["implicit"] == "1" {
			opts = append(opts, ftp.DialWithTLS(tc))
		} else {
			opts = append(opts, ftp.DialWithExplicitTLS(tc))
		}
	}
	def := 21
	if r.Type == "ftps" && r.Opts["implicit"] == "1" {
		def = 990
	}
	c, err := ftp.Dial(hostPort(r, def), opts...)
	if err != nil {
		return nil, err
	}
	user := r.User
	if user == "" {
		user = "anonymous"
	}
	if err := c.Login(user, r.Pass); err != nil {
		c.Quit()
		return nil, fmt.Errorf("FTP sign-in failed: %v", err)
	}
	return &ftpStore{c: c, base: r.Share}, nil
}

func (s *ftpStore) p(p string) string { return "/" + joinBase(s.base, p) }

func (s *ftpStore) List(p string) ([]Entry, error) {
	l, err := s.c.List(s.p(p))
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, e := range l {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		out = append(out, Entry{Name: e.Name, Dir: e.Type == ftp.EntryTypeFolder, Size: int64(e.Size), Mod: e.Time.Unix()})
	}
	return out, nil
}
func (s *ftpStore) Stat(p string) (Entry, error) {
	full := s.p(p)
	if full == "/" {
		return Entry{Name: "/", Dir: true}, nil
	}
	l, err := s.c.List(path.Dir(full))
	if err != nil {
		return Entry{}, err
	}
	for _, e := range l {
		if e.Name == path.Base(full) {
			return Entry{Name: e.Name, Dir: e.Type == ftp.EntryTypeFolder, Size: int64(e.Size), Mod: e.Time.Unix()}, nil
		}
	}
	return Entry{}, os.ErrNotExist
}
func (s *ftpStore) Open(p string, off int64) (io.ReadCloser, error) {
	return s.c.RetrFrom(s.p(p), uint64(off))
}
func (s *ftpStore) Create(p string, off int64) (io.WriteCloser, error) {
	full := s.p(p)
	s.mkdirAll(path.Dir(full))
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.c.StorFrom(full, pr, uint64(off))
		pr.CloseWithError(err)
		done <- err
	}()
	return &pipeWriter{pw, done}, nil
}
func (s *ftpStore) mkdirAll(p string) {
	cur := ""
	for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
		if part == "" {
			continue
		}
		cur += "/" + part
		s.c.MakeDir(cur)
	}
}
func (s *ftpStore) Mkdir(p string) error { s.mkdirAll(s.p(p)); return nil }
func (s *ftpStore) Remove(p string) error {
	full := s.p(p)
	if err := s.c.Delete(full); err != nil {
		return s.c.RemoveDirRecur(full)
	}
	return nil
}
func (s *ftpStore) Rename(a, b string) error { return s.c.Rename(s.p(a), s.p(b)) }
func (s *ftpStore) Close()                   { s.c.Quit() }

// ---------- SFTP ----------

type sftpStore struct {
	ssh  *ssh.Client
	c    *sftp.Client
	base string
}

func openSFTP(r *StorageRec) (Store, error) {
	auths := []ssh.AuthMethod{}
	if k := r.Opts["key"]; k != "" {
		var signer ssh.Signer
		var err error
		if r.Opts["keyPass"] != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(k), []byte(r.Opts["keyPass"]))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(k))
		}
		if err != nil {
			return nil, fmt.Errorf("the private key cannot be read: %v", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if r.Pass != "" {
		auths = append(auths, ssh.Password(r.Pass))
	}
	pinned := r.Opts["hostkey"]
	var seen string
	cfg := &ssh.ClientConfig{User: r.User, Auth: auths, Timeout: 10 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			h := sha256.Sum256(key.Marshal())
			seen = "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
			if pinned != "" && pinned != seen {
				return fmt.Errorf("the server's host key changed (expected %s, got %s)", pinned, seen)
			}
			return nil
		}}
	cl, err := ssh.Dial("tcp", hostPort(r, 22), cfg)
	if err != nil {
		return nil, err
	}
	c, err := sftp.NewClient(cl)
	if err != nil {
		cl.Close()
		return nil, err
	}
	if r.Opts == nil {
		r.Opts = map[string]string{}
	}
	r.Opts["seenHostkey"] = seen
	return &sftpStore{ssh: cl, c: c, base: r.Share}, nil
}

func (s *sftpStore) p(p string) string {
	if strings.HasPrefix(s.base, "/") || s.base == "" {
		return "/" + joinBase(s.base, p)
	}
	return joinBase(s.base, p)
}
func (s *sftpStore) List(p string) ([]Entry, error) {
	l, err := s.c.ReadDir(s.p(p))
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, fi := range l {
		out = append(out, fiEntry(fi))
	}
	return out, nil
}
func (s *sftpStore) Stat(p string) (Entry, error) {
	fi, err := s.c.Stat(s.p(p))
	if err != nil {
		return Entry{}, os.ErrNotExist
	}
	return fiEntry(fi), nil
}
func (s *sftpStore) Open(p string, off int64) (io.ReadCloser, error) {
	f, err := s.c.Open(s.p(p))
	if err != nil {
		return nil, err
	}
	if off > 0 {
		f.Seek(off, io.SeekStart)
	}
	return f, nil
}
func (s *sftpStore) Create(p string, off int64) (io.WriteCloser, error) {
	full := s.p(p)
	s.c.MkdirAll(path.Dir(full))
	flag := os.O_WRONLY | os.O_CREATE
	if off == 0 {
		flag |= os.O_TRUNC
	}
	f, err := s.c.OpenFile(full, flag)
	if err != nil {
		return nil, err
	}
	if off > 0 {
		f.Truncate(off)
		f.Seek(off, io.SeekStart)
	}
	return f, nil
}
func (s *sftpStore) Mkdir(p string) error  { return s.c.MkdirAll(s.p(p)) }
func (s *sftpStore) Remove(p string) error { return s.c.RemoveAll(s.p(p)) }
func (s *sftpStore) Rename(a, b string) error {
	if err := s.c.PosixRename(s.p(a), s.p(b)); err != nil {
		return s.c.Rename(s.p(a), s.p(b))
	}
	return nil
}
func (s *sftpStore) Close() { s.c.Close(); s.ssh.Close() }

// ---------- WebDAV ----------

type davStore struct {
	c    *gowebdav.Client
	base string
}

func openWebDAV(r *StorageRec) (Store, error) {
	scheme, def := "http", 5005
	if r.Type == "webdavs" {
		scheme, def = "https", 5006
	}
	u := r.Host
	if !strings.Contains(u, "://") {
		u = scheme + "://" + hostPort(r, def)
	}
	c := gowebdav.NewClient(u, r.User, r.Pass)
	c.SetTimeout(0)
	if r.Opts["insecure"] == "1" || r.Opts["selfsigned"] == "1" || r.Opts["expired"] == "1" {
		h := r.Host
		if pu, err := url.Parse(u); err == nil {
			h = pu.Hostname()
		}
		c.SetTransport(&http.Transport{TLSClientConfig: storageTLS(r, h), Proxy: http.ProxyFromEnvironment, IdleConnTimeout: 90 * time.Second})
	}
	if err := c.Connect(); err != nil {
		return nil, fmt.Errorf("WebDAV sign-in failed: %v", err)
	}
	return &davStore{c: c, base: r.Share}, nil
}

func (s *davStore) p(p string) string { return "/" + joinBase(s.base, p) }
func (s *davStore) List(p string) ([]Entry, error) {
	l, err := s.c.ReadDir(s.p(p))
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, fi := range l {
		out = append(out, fiEntry(fi))
	}
	return out, nil
}
func (s *davStore) Stat(p string) (Entry, error) {
	fi, err := s.c.Stat(s.p(p))
	if err != nil {
		return Entry{}, os.ErrNotExist
	}
	e := fiEntry(fi)
	e.Name = path.Base("/" + p)
	return e, nil
}
func (s *davStore) Open(p string, off int64) (io.ReadCloser, error) {
	if off > 0 {
		return s.c.ReadStreamRange(s.p(p), off, 0)
	}
	return s.c.ReadStream(s.p(p))
}
func (s *davStore) Create(p string, off int64) (io.WriteCloser, error) {
	if off > 0 {
		return nil, errNoAppend
	}
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.c.WriteStream(s.p(p), pr, 0o644)
		pr.CloseWithError(err)
		done <- err
	}()
	return &pipeWriter{pw, done}, nil
}
func (s *davStore) Mkdir(p string) error     { return s.c.MkdirAll(s.p(p), 0o755) }
func (s *davStore) Remove(p string) error    { return s.c.RemoveAll(s.p(p)) }
func (s *davStore) Rename(a, b string) error { return s.c.Rename(s.p(a), s.p(b), false) }
func (s *davStore) Close()                   {}

// ---------- cloud (rclone) ----------

// Cloud providers are reached through rclone, which handles the sign-in and
// API of each service. The connection keeps the rclone settings (provider type
// and its parameters, including the token from "rclone authorize").
var cloudProviders = []map[string]string{
	{"id": "drive", "name": "Google Drive", "auth": "token"},
	{"id": "onedrive", "name": "Microsoft OneDrive", "auth": "token"},
	{"id": "dropbox", "name": "Dropbox", "auth": "token"},
	{"id": "box", "name": "Box", "auth": "token"},
	{"id": "pcloud", "name": "pCloud", "auth": "token"},
	{"id": "s3", "name": "Amazon S3 or S3-compatible (MinIO, Wasabi, R2)", "auth": "keys"},
	{"id": "b2", "name": "Backblaze B2", "auth": "keys"},
	{"id": "mega", "name": "MEGA", "auth": "password"},
	{"id": "protondrive", "name": "Proton Drive", "auth": "password"},
	{"id": "koofr", "name": "Koofr", "auth": "password"},
	{"id": "azureblob", "name": "Microsoft Azure Blob Storage", "auth": "keys"},
	{"id": "gcs", "name": "Google Cloud Storage", "auth": "token"},
	{"id": "yandex", "name": "Yandex Disk", "auth": "token"},
	{"id": "jottacloud", "name": "Jottacloud", "auth": "token"},
	{"id": "opendrive", "name": "OpenDrive", "auth": "password"},
	{"id": "seafile", "name": "Seafile", "auth": "password"},
	{"id": "nextcloud", "name": "Nextcloud or ownCloud", "auth": "password"},
	{"id": "other", "name": "Any other rclone backend", "auth": "params"},
}

type rcloneStore struct {
	bin  string
	conf string
	rec  *StorageRec
	base string
}

func validateStorageFields(r *StorageRec) error {
	for _, v := range []string{r.Host, r.User, r.Pass, r.Share} {
		if strings.ContainsAny(v, "\r\n") {
			return errors.New("storage fields cannot contain line breaks")
		}
	}
	if r.Type == "cloud" {
		for k, v := range r.Opts {
			if k == "folders" || strings.HasPrefix(k, "__") {
				continue
			}
			if strings.ContainsAny(v, "\r\n") {
				return errors.New("cloud storage settings cannot contain line breaks")
			}
		}
	}
	return nil
}

func rcloneObscure(bin, pass string) (string, error) {
	obs, err := exec.Command(bin, "obscure", "--", pass).Output()
	if err != nil {
		return "", fmt.Errorf("rclone obscure failed: %v", err)
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(string(obs))), nil
}

func openRclone(r *StorageRec, bin string) (Store, error) {
	if _, err := exec.LookPath(bin); err != nil && !fileExists(bin) {
		return nil, errors.New("cloud storage needs rclone on the Cluster Master: Remote Storage › Cloud › Add a cloud account installs it there (or put rclone next to Action Tunnel on that device)")
	}
	if err := validateStorageFields(r); err != nil {
		return nil, err
	}
	prov := r.Opts["provider"]
	if prov == "" || prov == "other" {
		prov = r.Opts["type"] // master-only (enforced when the record is signed)
	}
	if prov == "local" || prov == "alias" || prov == "" || !optKey.MatchString(prov) {
		return nil, errors.New("that cloud storage type is not allowed")
	}
	tmpDir := ""
	if app != nil && app.dir != "" {
		tmpDir = filepath.Join(app.dir, "rclone-tmp")
		if err := os.MkdirAll(tmpDir, 0o700); err != nil {
			return nil, err
		}
	}
	f, err := os.CreateTemp(tmpDir, "at-rclone-*.conf")
	if err != nil {
		return nil, err
	}
	os.Chmod(f.Name(), 0o600)
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	var b strings.Builder
	if prov == "nextcloud" {
		obs, err := rcloneObscure(bin, r.Pass)
		if err != nil {
			return nil, err
		}
		host := normalizeURL(r.Host)
		if host != "" && !strings.Contains(host, "/remote.php/") {
			host += "/remote.php/dav/files/" + url.PathEscape(r.User)
		}
		fmt.Fprintf(&b, "[at]\ntype = webdav\nvendor = nextcloud\nurl = %s\nuser = %s\npass = %s\n", host, r.User, obs)
		if _, err := f.WriteString(b.String()); err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		ok = true
		return &rcloneStore{bin: bin, conf: f.Name(), rec: r, base: r.Share}, nil
	}
	fmt.Fprintf(&b, "[at]\ntype = %s\n", prov)
	keys := []string{}
	for k := range r.Opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "provider" || k == "type" || k == "hostkey" || k == "seenHostkey" || k == "folders" || strings.HasPrefix(k, "__") {
			continue
		}
		if !optKey.MatchString(k) || blockedOpt(k) {
			return nil, fmt.Errorf("the rclone setting %q is not allowed", k)
		}
		v := strings.NewReplacer("\n", "", "\r", "").Replace(r.Opts[k])
		fmt.Fprintf(&b, "%s = %s\n", k, v)
	}
	switch prov {
	case "s3":
		fmt.Fprintf(&b, "access_key_id = %s\nsecret_access_key = %s\n", r.User, r.Pass)
		if r.Host != "" {
			fmt.Fprintf(&b, "endpoint = %s\n", r.Host)
		}
		if r.Opts["provider_s3"] == "" {
			b.WriteString("provider = Other\n")
		}
	case "b2":
		fmt.Fprintf(&b, "account = %s\nkey = %s\n", r.User, r.Pass)
	case "mega", "protondrive", "koofr", "seafile":
		obs, err := rcloneObscure(bin, r.Pass)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "user = %s\npass = %s\n", r.User, obs)
		if prov == "seafile" && r.Host != "" {
			fmt.Fprintf(&b, "url = %s\n", normalizeURL(r.Host))
		}
	case "opendrive":
		obs, err := rcloneObscure(bin, r.Pass)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "username = %s\npassword = %s\n", r.User, obs)
	case "azureblob":
		fmt.Fprintf(&b, "account = %s\nkey = %s\n", r.User, r.Pass)
	}
	if _, err := f.WriteString(b.String()); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	ok = true
	return &rcloneStore{bin: bin, conf: f.Name(), rec: r, base: r.Share}, nil
}

func (s *rcloneStore) remote(p string) string { return "at:" + joinBase(s.base, p) }

func (s *rcloneStore) cmd(args ...string) *exec.Cmd {
	c := exec.Command(s.bin, append([]string{"--config", s.conf, "--low-level-retries", "3"}, args...)...)
	hideWindow(c)
	return c
}

func (s *rcloneStore) run(args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	c := s.cmd(args...)
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		return nil, fmt.Errorf("cloud: %s", msg)
	}
	return out, nil
}

type rcEntry struct {
	Name    string
	Size    int64
	ModTime time.Time
	IsDir   bool
}

func (s *rcloneStore) List(p string) ([]Entry, error) {
	out, err := s.run("lsjson", s.remote(p))
	if err != nil {
		return nil, err
	}
	var l []rcEntry
	json.Unmarshal(out, &l)
	res := []Entry{}
	for _, e := range l {
		res = append(res, Entry{Name: e.Name, Dir: e.IsDir, Size: e.Size, Mod: e.ModTime.Unix()})
	}
	return res, nil
}
func (s *rcloneStore) Stat(p string) (Entry, error) {
	if cleanRel(p) == "" {
		return Entry{Name: "/", Dir: true}, nil
	}
	out, err := s.run("lsjson", "--stat", s.remote(p))
	if err != nil {
		return Entry{}, os.ErrNotExist
	}
	var e rcEntry
	if json.Unmarshal(out, &e) != nil {
		return Entry{}, os.ErrNotExist
	}
	return Entry{Name: e.Name, Dir: e.IsDir, Size: e.Size, Mod: e.ModTime.Unix()}, nil
}

type cmdReader struct {
	io.ReadCloser
	c *exec.Cmd
}

func (r *cmdReader) Close() error { r.ReadCloser.Close(); r.c.Process.Kill(); r.c.Wait(); return nil }

func (s *rcloneStore) Open(p string, off int64) (io.ReadCloser, error) {
	args := []string{"cat", s.remote(p)}
	if off > 0 {
		args = append(args, "--offset", strconv.FormatInt(off, 10))
	}
	c := s.cmd(args...)
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &cmdReader{io.NopCloser(bufio.NewReaderSize(out, 1<<20)), c}, nil
}

type cmdWriter struct {
	io.WriteCloser
	c      *exec.Cmd
	stderr *bytes.Buffer
}

func (w *cmdWriter) Close() error {
	w.WriteCloser.Close()
	if err := w.c.Wait(); err != nil {
		return fmt.Errorf("cloud upload failed: %s", strings.TrimSpace(w.stderr.String()))
	}
	return nil
}

func (s *rcloneStore) Create(p string, off int64) (io.WriteCloser, error) {
	if off > 0 {
		return nil, errNoAppend
	}
	var stderr bytes.Buffer
	c := s.cmd("rcat", s.remote(p))
	c.Stderr = &stderr
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &cmdWriter{in, c, &stderr}, nil
}
func (s *rcloneStore) Mkdir(p string) error { _, err := s.run("mkdir", s.remote(p)); return err }
func (s *rcloneStore) Remove(p string) error {
	if e, err := s.Stat(p); err == nil && e.Dir {
		_, err := s.run("purge", s.remote(p))
		return err
	}
	_, err := s.run("deletefile", s.remote(p))
	return err
}
func (s *rcloneStore) Rename(a, b string) error {
	_, err := s.run("moveto", s.remote(a), s.remote(b))
	return err
}

// Close keeps any token rclone refreshed, so the connection does not expire.
func (s *rcloneStore) Close() {
	defer os.Remove(s.conf)
	b, err := os.ReadFile(s.conf)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, " = "); ok && strings.TrimSpace(k) == "token" && strings.TrimSpace(v) != s.rec.Opts["token"] {
			nv := strings.TrimSpace(v)
			go app.updateCloudToken(s.rec.Opts["__id"], nv)
		}
	}
}

// updateCloudToken keeps a token rclone refreshed on this device. It cannot rewrite the
// signed storage record (no user is present), so it is kept as a local override.
func (a *App) updateCloudToken(id, token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.node.TokenOverride == nil {
		a.node.TokenOverride = map[string]string{}
	}
	a.node.TokenOverride[id] = token
	a.saveNode()
}

var optKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// blockedOpt refuses rclone settings that run programs or reach local files.
func blockedOpt(k string) bool {
	if k == "ssh" || strings.Contains(k, "command") || strings.Contains(k, "exec") || k == "remote" || k == "bin" {
		return true
	}
	return false
}

func cloudProviderAllowed(p string) bool {
	for _, c := range cloudProviders {
		if c["id"] == p && p != "other" {
			return true
		}
	}
	return false
}
