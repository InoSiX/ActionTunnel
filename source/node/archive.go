package main

// ---------- inside compressed files (0.6.6) ----------
//
// GET /api/fs/archive?loc=…   the contents of a .zip, .tar, .tar.gz/.tgz, .tar.bz2,
//                             .gz (and .7z/.rar where 7-Zip is installed on the device).
// Extracting is a transfer job with mode "extract": the device that holds the archive
// reads it and writes the chosen entries straight to the destination, on itself or on
// any other device or storage connection. Selecting a folder of the archive takes
// everything under it.
//
// Entry names are cleaned: nothing is ever written outside the destination folder, and
// links and device files inside a tar are left out.

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type arcEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
	Mod  int64  `json:"mod,omitempty"`
}

func arcKind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"):
		return "zip"
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return "tgz"
	case strings.HasSuffix(n, ".tar.bz2"), strings.HasSuffix(n, ".tbz2"), strings.HasSuffix(n, ".tbz"):
		return "tbz"
	case strings.HasSuffix(n, ".tar"):
		return "tar"
	case strings.HasSuffix(n, ".gz"):
		return "gz"
	case strings.HasSuffix(n, ".7z"), strings.HasSuffix(n, ".rar"), rarOldVol.MatchString(n):
		return "7z" // RAR volumes too: name.rar with name.r00, name.r01… (0.7.7)
	case strings.HasSuffix(n, ".tar.xz"), strings.HasSuffix(n, ".txz"), strings.HasSuffix(n, ".tar.zst"), strings.HasSuffix(n, ".tzst"),
		strings.HasSuffix(n, ".xz"), strings.HasSuffix(n, ".iso"), strings.HasSuffix(n, ".cab"), strings.HasSuffix(n, ".cpio"), strings.HasSuffix(n, ".lzh"), strings.HasSuffix(n, ".ar"):
		return "lib" // libarchive only (0.7.0)
	}
	return ""
}

// arcName: a safe relative name for an entry, or "" to leave it out.
func arcName(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	for _, part := range strings.Split(n, "/") {
		if part == ".." {
			return "" // an entry that climbs out is refused, not renamed
		}
	}
	c := cleanRel(n)
	if c == "" || strings.HasPrefix(c, "..") {
		return ""
	}
	for _, part := range strings.Split(c, "/") {
		if part == ".." || strings.Contains(part, ":") || reservedName(part) {
			return ""
		}
	}
	return c
}

func sevenZip() string {
	for _, b := range []string{"7zz", "7z", "7za", `C:\Program Files\7-Zip\7z.exe`, `C:\Program Files (x86)\7-Zip\7z.exe`} {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

// walkArchive calls fn for every entry; r reads a file entry's content (nil for a folder).
func walkArchive(file, name string, fn func(e arcEntry, r io.Reader) error) error {
	switch arcKind(name) {
	case "zip":
		z, err := zip.OpenReader(file)
		if err != nil {
			return fmt.Errorf("cannot open the zip file: %v", err)
		}
		defer z.Close()
		for _, f := range z.File {
			n := arcName(f.Name)
			if n == "" {
				continue
			}
			e := arcEntry{Name: n, Size: int64(f.UncompressedSize64), Dir: f.FileInfo().IsDir(), Mod: f.Modified.Unix()}
			if e.Dir {
				if err := fn(e, nil); err != nil {
					return err
				}
				continue
			}
			if f.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return fmt.Errorf("%s: %v", n, err)
			}
			err = fn(e, rc)
			rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	case "tar", "tgz", "tbz":
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		var r io.Reader = bufio.NewReaderSize(f, 1<<20)
		switch arcKind(name) {
		case "tgz":
			gz, err := gzip.NewReader(r)
			if err != nil {
				return fmt.Errorf("not a gzip file: %v", err)
			}
			defer gz.Close()
			r = gz
		case "tbz":
			r = bzip2.NewReader(r)
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return fmt.Errorf("cannot read the archive: %v", err)
			}
			n := arcName(h.Name)
			if n == "" {
				continue
			}
			switch h.Typeflag {
			case tar.TypeDir:
				if err := fn(arcEntry{Name: n, Dir: true, Mod: h.ModTime.Unix()}, nil); err != nil {
					return err
				}
			case tar.TypeReg, tar.TypeRegA:
				if err := fn(arcEntry{Name: n, Size: h.Size, Mod: h.ModTime.Unix()}, tr); err != nil {
					return err
				}
			}
		}
	case "gz":
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(bufio.NewReader(f))
		if err != nil {
			return fmt.Errorf("not a gzip file: %v", err)
		}
		defer gz.Close()
		n := arcName(gz.Name)
		if n == "" {
			n = strings.TrimSuffix(path.Base(strings.ReplaceAll(name, "\\", "/")), ".gz")
		}
		size := int64(-1)
		if st, err := f.Stat(); err == nil && st.Size() >= 4 { // the size is in the last 4 bytes (mod 4 GiB)
			b := make([]byte, 4)
			if _, err := f.ReadAt(b, st.Size()-4); err == nil {
				size = int64(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
			}
		}
		return fn(arcEntry{Name: n, Size: size, Mod: gz.ModTime.Unix()}, gz)
	case "7z":
		bin := sevenZip()
		if bin == "" {
			if lb := bsdtar(); lb != "" { // libarchive reads 7z and RAR too (0.7.0)
				return walkLib(lb, file, fn)
			}
			return errors.New("7z and RAR files need 7-Zip or libarchive (bsdtar) on the device that holds them")
		}
		return walk7z(bin, file, fn)
	case "lib":
		if lb := bsdtar(); lb != "" {
			return walkLib(lb, file, fn)
		}
		return errors.New("this kind of archive needs libarchive (bsdtar) on the device that holds it: built into Windows 10 and 11; on Linux the libarchive-tools package")
	}
	return errors.New("not an archive Action Tunnel can open (zip, tar, tar.gz, tar.bz2, gz, 7z, rar and its parts)")
}

func safe7zArg(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "@") && !strings.ContainsAny(s, "\x00\r\n")
}

// walk7z lists with 7-Zip, then streams each file entry it is asked for.
func walk7z(bin, file string, fn func(e arcEntry, r io.Reader) error) error {
	if !safe7zArg(file) {
		return errors.New("invalid archive file name")
	}
	out, err := exec.Command(bin, "l", "-slt", "-ba", "-sccUTF-8", "--", file).Output()
	if err != nil {
		return fmt.Errorf("7-Zip cannot read it: %v", err)
	}
	var cur map[string]string
	flush := func() error {
		if cur == nil || cur["Path"] == "" {
			return nil
		}
		if !safe7zArg(cur["Path"]) { // a name 7-Zip would read as a switch or a list file: left out
			return nil
		}
		n := arcName(cur["Path"])
		if n == "" {
			return nil
		}
		size, _ := strconv.ParseInt(cur["Size"], 10, 64)
		e := arcEntry{Name: n, Size: size, Dir: strings.Contains(cur["Attributes"], "D") || cur["Folder"] == "+"}
		if t, err := time.Parse("2006-01-02 15:04:05", strings.SplitN(cur["Modified"], ".", 2)[0]); err == nil {
			e.Mod = t.Unix()
		}
		if e.Dir {
			return fn(e, nil)
		}
		// stream lazily: only entries the caller reads cost an extraction
		lr := &lazy7z{bin: bin, file: file, entry: cur["Path"]}
		defer lr.Close()
		return fn(e, lr)
	}
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimRight(l, "\r")
		if l == "" {
			if err := flush(); err != nil {
				return err
			}
			cur = nil
			continue
		}
		if k, v, ok := strings.Cut(l, " = "); ok {
			if cur == nil {
				cur = map[string]string{}
			}
			cur[k] = v
		}
	}
	return flush()
}

type lazy7z struct {
	bin, file, entry string
	cmd              *exec.Cmd
	r                io.ReadCloser
}

func (l *lazy7z) Read(p []byte) (int, error) {
	if l.r == nil {
		if !safe7zArg(l.file) || !safe7zArg(l.entry) {
			return 0, errors.New("unsafe archive entry name")
		}
		l.cmd = exec.Command(l.bin, "x", "-so", "-sccUTF-8", "--", l.file, l.entry)
		hideWindow(l.cmd)
		r, err := l.cmd.StdoutPipe()
		if err != nil {
			return 0, err
		}
		if err := l.cmd.Start(); err != nil {
			return 0, err
		}
		l.r = r
	}
	return l.r.Read(p)
}

func (l *lazy7z) Close() error {
	if l.cmd != nil && l.cmd.Process != nil {
		l.r.Close()
		l.cmd.Wait()
	}
	return nil
}

// ---------- RAR in parts (0.7.7) ----------
// A RAR split in volumes is either name.part1.rar, name.part2.rar… or name.rar, name.r00,
// name.r01… 7-Zip reads all of them when it is given the first one, with the others next to
// it. Any volume the person picks stands for the whole set.

var (
	rarOldVol = regexp.MustCompile(`(?i)\.r(\d{2,3})$`)
	rarNewVol = regexp.MustCompile(`(?i)^(.*)\.part(\d+)\.rar$`)
)

// rarSet: the first volume and every volume of the set the file belongs to, from the folder's
// listing; just the file itself when it is not part of a set.
func rarSet(st Store, p string) (string, []string) {
	dir, base := path.Dir(p), path.Base(p)
	ents, err := st.List(dir)
	if err != nil {
		return p, []string{p}
	}
	join := func(n string) string { return path.Join(dir, n) }
	var stem string
	isVol := func(n string) bool { return false }
	if m := rarNewVol.FindStringSubmatch(base); m != nil {
		stem = strings.ToLower(m[1])
		isVol = func(n string) bool {
			x := rarNewVol.FindStringSubmatch(n)
			return x != nil && strings.ToLower(x[1]) == stem
		}
	} else if lb := strings.ToLower(base); strings.HasSuffix(lb, ".rar") || rarOldVol.MatchString(lb) {
		stem = strings.TrimSuffix(lb, ".rar")
		if m := rarOldVol.FindStringIndex(lb); m != nil {
			stem = lb[:m[0]]
		}
		isVol = func(n string) bool {
			ln := strings.ToLower(n)
			return ln == stem+".rar" || (rarOldVol.MatchString(ln) && ln[:rarOldVol.FindStringIndex(ln)[0]] == stem)
		}
	} else {
		return p, []string{p}
	}
	first, firstN, all := "", -1, []string{}
	for _, e := range ents {
		if e.Dir || !isVol(e.Name) {
			continue
		}
		all = append(all, join(e.Name))
		n := 0 // order: .part1.rar / name.rar first
		if m := rarNewVol.FindStringSubmatch(e.Name); m != nil {
			n, _ = strconv.Atoi(m[2])
		} else if m := rarOldVol.FindStringSubmatch(e.Name); m != nil {
			k, _ := strconv.Atoi(m[1])
			n = k + 1
		}
		if firstN < 0 || n < firstN {
			first, firstN = join(e.Name), n
		}
	}
	if first == "" {
		return p, []string{p}
	}
	return first, all
}

// localArchive gives a path on this device for the archive: its own file when it is in a
// published folder here, else a temporary copy (removed by the returned function). For a RAR
// in volumes it is the first volume, with all the others beside it.
func (a *App) localArchive(st Store, l Loc) (string, func(), error) {
	if arcKind(l.Path) == "7z" && !strings.HasSuffix(strings.ToLower(l.Path), ".7z") {
		if first, vols := rarSet(st, l.Path); len(vols) > 1 || first != l.Path {
			if ls, ok := st.(*localStore); ok {
				p, err := ls.abs(first)
				return p, func() {}, err
			}
			dir, err := os.MkdirTemp(filepath.Join(a.dir, "extract-tmp"), "rar-*")
			if err != nil {
				os.MkdirAll(filepath.Join(a.dir, "extract-tmp"), 0o700)
				if dir, err = os.MkdirTemp(filepath.Join(a.dir, "extract-tmp"), "rar-*"); err != nil {
					return "", nil, err
				}
			}
			done := func() { os.RemoveAll(dir) }
			for _, v := range vols {
				r, err := st.Open(v, 0)
				if err != nil {
					done()
					return "", nil, err
				}
				f, err := os.Create(filepath.Join(dir, path.Base(v)))
				if err == nil {
					_, err = io.Copy(f, r)
					f.Close()
				}
				r.Close()
				if err != nil {
					done()
					return "", nil, err
				}
			}
			return filepath.Join(dir, path.Base(first)), done, nil
		}
	}
	if ls, ok := st.(*localStore); ok {
		p, err := ls.abs(l.Path)
		return p, func() {}, err
	}
	dir := filepath.Join(a.dir, "extract-tmp")
	os.MkdirAll(dir, 0o700)
	f, err := os.CreateTemp(dir, "arc-*-"+path.Base(l.Path))
	if err != nil {
		return "", nil, err
	}
	r, err := st.Open(l.Path, 0)
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", nil, err
	}
	_, err = io.Copy(f, r)
	r.Close()
	f.Close()
	if err != nil {
		os.Remove(f.Name())
		return "", nil, err
	}
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

func (a *App) hFsArchive(w http.ResponseWriter, r *http.Request, c *Ctx) {
	l, ok := a.locFromReq(w, r)
	if !ok {
		return
	}
	if err := a.fsAuth(c, l, false); err != nil {
		fail(w, 403, err.Error())
		return
	}
	if arcKind(l.Path) == "" {
		fail(w, 400, "not an archive Action Tunnel can open (zip, tar, tar.gz, tar.bz2, gz, 7z, rar and its parts)")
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
	file, done, err := a.localArchive(st, l)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	defer done()
	ents := []arcEntry{}
	var total int64
	more := false
	err = walkArchive(file, l.Path, func(e arcEntry, _ io.Reader) error {
		if len(ents) >= 20000 {
			more = true
			return nil
		}
		ents = append(ents, e)
		if e.Size > 0 {
			total += e.Size
		}
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	// folders that exist only as a prefix of file names
	seen := map[string]bool{}
	for _, e := range ents {
		seen[e.Name] = true
	}
	for _, e := range append([]arcEntry{}, ents...) {
		for d := path.Dir(e.Name); d != "." && d != "/" && !seen[d]; d = path.Dir(d) {
			seen[d] = true
			ents = append(ents, arcEntry{Name: d, Dir: true})
		}
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name < ents[j].Name })
	writeJSON(w, 200, map[string]any{"entries": ents, "total": total, "kind": arcKind(l.Path), "more": more})
}

func arcWanted(sel []string, name string) bool {
	if len(sel) == 0 {
		return true
	}
	for _, s := range sel {
		s = strings.Trim(arcName(s), "/")
		if s != "" && (name == s || strings.HasPrefix(name, s+"/")) {
			return true
		}
	}
	return false
}

// execExtract runs an extract job: the archive is j.Src[0], the entries go under dst.
func (q *JobQueue) execExtract(j *Job, open func(Loc) (Store, error), src, dst Loc, dstStore Store, finish func(string, string)) {
	a := q.a
	srcStore, err := open(src)
	if err != nil {
		finish("failed", "archive: "+err.Error())
		return
	}
	q.set(j, func() { j.Status, j.Current = "running", "Reading "+src.Base() })
	file, done, err := a.localArchive(srcStore, src)
	if err != nil {
		finish("failed", "archive: "+err.Error())
		return
	}
	defer done()
	// what will be written, for the progress bar
	var total int64
	n := 0
	if err := walkArchive(file, src.Path, func(e arcEntry, _ io.Reader) error {
		if !e.Dir && arcWanted(j.Entries, e.Name) {
			n++
			if e.Size > 0 {
				total += e.Size
			}
		}
		return nil
	}); err != nil {
		finish("failed", err.Error())
		return
	}
	if n == 0 {
		finish("failed", "nothing chosen to extract")
		return
	}
	dstStore.Mkdir(dst.Path)
	q.set(j, func() {
		j.Total, j.Files = total, n
		j.logf("extracting %d files (%s) from %s", n, humanBytes(total), src.Base())
	})
	made := map[string]bool{}
	var doneB int64
	buf := make([]byte, 1<<20)
	lastT, lastB := time.Now(), int64(0)
	errStop := errors.New("stop")
	werr := walkArchive(file, src.Path, func(e arcEntry, r io.Reader) error {
		if !arcWanted(j.Entries, e.Name) {
			return nil
		}
		if q.isCanceled(j) {
			return errStop
		}
		target := cleanRel(dst.Path + "/" + e.Name)
		if e.Dir {
			if !made[target] {
				dstStore.Mkdir(target)
				made[target] = true
			}
			return nil
		}
		if d := path.Dir(target); d != "." && !made[d] {
			dstStore.Mkdir(d)
			made[d] = true
		}
		q.set(j, func() { j.Current = e.Name })
		final := target
		if ex, err := dstStore.Stat(final); err == nil && !ex.Dir {
			switch j.Conflict {
			case "overwrite":
			case "keepboth":
				ext := path.Ext(final)
				stem := strings.TrimSuffix(final, ext)
				for k := 1; k < 1000; k++ {
					if _, err := dstStore.Stat(fmt.Sprintf("%s (%d)%s", stem, k, ext)); err != nil {
						final = fmt.Sprintf("%s (%d)%s", stem, k, ext)
						break
					}
				}
			case "newer":
				if ex.Mod >= e.Mod {
					q.set(j, func() { j.FilesDone++; j.Skipped++ })
					return nil
				}
			default:
				q.set(j, func() { j.FilesDone++; j.Skipped++ })
				return nil
			}
		}
		part := final + ".atpart"
		wr, err := dstStore.Create(part, 0)
		if err != nil {
			return fmt.Errorf("%s: %v", e.Name, err)
		}
		for {
			for q.isPaused(j) && !q.isCanceled(j) {
				q.set(j, func() { j.Status, j.Speed = "paused", 0 })
				time.Sleep(500 * time.Millisecond)
			}
			if q.isCanceled(j) {
				wr.Close()
				dstStore.Remove(part)
				return errStop
			}
			k, rerr := r.Read(buf)
			if k > 0 {
				q.limit(j, k)
				if _, err := wr.Write(buf[:k]); err != nil {
					wr.Close()
					return fmt.Errorf("%s: %v", e.Name, err)
				}
				doneB += int64(k)
				if dt := time.Since(lastT); dt > time.Second {
					sp := float64(doneB-lastB) / dt.Seconds()
					q.set(j, func() { j.Status, j.Done, j.Speed = "running", doneB, sp })
					lastT, lastB = time.Now(), doneB
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				wr.Close()
				dstStore.Remove(part)
				return fmt.Errorf("%s: %v", e.Name, rerr)
			}
		}
		if err := wr.Close(); err != nil {
			return fmt.Errorf("%s: %v", e.Name, err)
		}
		if _, err := dstStore.Stat(final); err == nil {
			dstStore.Remove(final)
		}
		if err := dstStore.Rename(part, final); err != nil {
			return fmt.Errorf("%s: %v", e.Name, err)
		}
		q.set(j, func() { j.FilesDone++; j.Done = doneB })
		return nil
	})
	if werr == errStop || q.isCanceled(j) {
		finish("canceled", "")
		return
	}
	if werr != nil {
		finish("failed", werr.Error())
		return
	}
	indexDirty.Store(true)
	finish("done", "")
}
