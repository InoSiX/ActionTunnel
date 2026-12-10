package main

// ---------- compressed archives with libarchive (0.7.0) ----------
//
// libarchive's command-line tool, bsdtar, reads and writes nearly every archive format:
// zip, 7z, rar (read), tar with gzip / bzip2 / xz / zstd, iso, cab. Windows 10 and 11 ship
// it as C:\Windows\System32\tar.exe; on Linux, Raspberry Pi OS and Synology it is the
// "libarchive-tools" (bsdtar) package. Action Tunnel uses it:
//
//   - to read archives its own Go code cannot (7z and rar without 7-Zip, tar.xz, tar.zst,
//     iso…): bsdtar turns any archive into a plain tar stream ("@archive"), read here;
//   - to create archives (mode "compress"): the device that holds the files packs them
//     and writes the archive straight to the destination, on itself or any other device.
//
// Without bsdtar, zip and tar.gz are still made with Go's own code.

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// bsdtar: libarchive's tool on this device, or "".
func bsdtar() string {
	if runtime.GOOS == "windows" {
		p := filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
		if fileExists(p) {
			return p
		}
	}
	for _, b := range []string{"bsdtar", "/usr/bin/bsdtar", "/usr/local/bin/bsdtar", "/opt/bin/bsdtar"} {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

// walkLib reads any archive libarchive knows, through a tar stream made by bsdtar.
func walkLib(bin, file string, fn func(e arcEntry, r io.Reader) error) error {
	cmd := exec.Command(bin, "-c", "-f", "-", "--format", "pax", "@"+file)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	waited := false
	defer func() {
		if !waited {
			cmd.Wait()
		}
	}()
	defer out.Close()
	tr := tar.NewReader(out)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			cmd.Process.Kill()
			if s := strings.TrimSpace(stderr.String()); s != "" {
				return errors.New("libarchive: " + s)
			}
			return err
		}
		n := arcName(h.Name)
		if n == "" {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := fn(arcEntry{Name: n, Dir: true, Mod: h.ModTime.Unix()}, nil); err != nil {
				cmd.Process.Kill()
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := fn(arcEntry{Name: n, Size: h.Size, Mod: h.ModTime.Unix()}, tr); err != nil {
				cmd.Process.Kill()
				return err
			}
		}
	}
	io.Copy(io.Discard, out)
	waited = true
	if err := cmd.Wait(); err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return errors.New("libarchive: " + s)
		}
		return err
	}
	return nil
}

// arcFormats: what "Create archive" offers. ext is added to the name typed.
var arcFormats = map[string]struct{ ext, flag, label string }{
	"zip":   {".zip", "--format=zip", "ZIP"},
	"tgz":   {".tar.gz", "-z", "tar.gz"},
	"txz":   {".tar.xz", "-J", "tar.xz"},
	"7z":    {".7z", "--format=7zip", "7z"},
	"tar":   {".tar", "", "tar"},
	"tbz":   {".tar.bz2", "-j", "tar.bz2"},
	"store": {".zip", "--format=zip", "ZIP (no compression)"},
}

// execCompress packs the job's sources into one archive at j.Dst (a file location).
func (q *JobQueue) execCompress(j *Job, open func(Loc) (Store, error), srcs []Loc, dst Loc, dstStore Store, finish func(string, string)) {
	f, ok := arcFormats[j.Format]
	if !ok {
		f = arcFormats["zip"]
	}
	// the size of what is packed, for the progress bar
	var total int64
	items := []jobItem{}
	for _, l := range srcs {
		st, err := open(l)
		if err != nil {
			finish("failed", err.Error())
			return
		}
		e, err := st.Stat(l.Path)
		if err != nil {
			finish("failed", l.Base()+": "+err.Error())
			return
		}
		if e.Dir {
			walkStore(st, l, l.Base(), &items, &total, false)
		} else {
			items = append(items, jobItem{src: l, rel: l.Base(), size: e.Size, mod: e.Mod})
			total += e.Size
		}
	}
	final := dst.Path
	if e, err := dstStore.Stat(final); err == nil && !e.Dir && j.Conflict != "overwrite" {
		ext := f.ext
		stem := strings.TrimSuffix(final, ext)
		for n := 1; n < 1000; n++ {
			cand := fmt.Sprintf("%s (%d)%s", stem, n, ext)
			if _, err := dstStore.Stat(cand); err != nil {
				final = cand
				break
			}
		}
	}
	part := final + ".atpart"
	w, err := dstStore.Create(part, 0)
	if err != nil {
		finish("failed", "destination: "+err.Error())
		return
	}
	q.set(j, func() {
		j.Status, j.Total, j.Files, j.Current = "running", total, len(items), "Packing "+path.Base(final)
		j.logf("%d files, %s → %s", len(items), humanBytes(total), path.Base(final))
	})
	var read atomic.Int64
	stop := make(chan struct{})
	go func() { // progress: bytes read from the sources
		t := time.NewTicker(time.Second)
		defer t.Stop()
		last, lastT := int64(0), time.Now()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				n := read.Load()
				sp := float64(n-last) / time.Since(lastT).Seconds()
				last, lastT = n, time.Now()
				q.set(j, func() { j.Done, j.Speed = min(n, total), sp })
			}
		}
	}()
	err = q.pack(j, f.flag, srcs, items, open, w, &read)
	close(stop)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		dstStore.Remove(part)
		if j.cancel {
			finish("canceled", "")
			return
		}
		finish("failed", err.Error())
		return
	}
	if _, err := dstStore.Stat(final); err == nil {
		dstStore.Remove(final)
	}
	if err := dstStore.Rename(part, final); err != nil {
		finish("failed", err.Error())
		return
	}
	q.set(j, func() { j.Done, j.FilesDone = total, len(items) })
	indexDirty.Store(true)
	finish("done", "")
}

// collectBsdtarFiles builds an explicit relative file list for bsdtar from the already-walked
// items, re-checking each path through localStore.abs and Lstat so excluded subfolders,
// NoSub folders, symlinks and junctions are never packed.
func collectBsdtarFiles(dir string, items []jobItem, open func(Loc) (Store, error)) ([]string, bool) {
	files := make([]string, 0, len(items))
	for _, it := range items {
		st, err := open(it.src)
		if err != nil {
			return nil, false
		}
		ls, ok := st.(*localStore)
		if !ok {
			return nil, false
		}
		p, err := ls.abs(it.src.Path)
		if err != nil {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || fi.IsDir() {
			continue
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, false
		}
		files = append(files, filepath.ToSlash(rel))
	}
	return files, true
}

// pack writes the archive: with bsdtar when the files are on this device, else in Go
// (zip or tar.gz) through the stores.
func (q *JobQueue) pack(j *Job, flag string, srcs []Loc, items []jobItem, open func(Loc) (Store, error), w io.Writer, read *atomic.Int64) error {
	local := true
	restricted := false
	dir := ""
	for _, l := range srcs {
		st, err := open(l)
		if err != nil {
			return err
		}
		ls, ok := st.(*localStore)
		if !ok {
			local = false
			break
		}
		if ls.noSub || len(ls.exclude) > 0 {
			restricted = true
		}
		p, err := ls.abs(l.Path)
		if err != nil {
			return err
		}
		if dir == "" {
			dir = filepath.Dir(p)
		} else if filepath.Dir(p) != dir {
			local = false // one folder at a time for bsdtar's -C
			break
		}
	}
	goFmt := j.Format == "zip" || j.Format == "store" || j.Format == "tgz" || j.Format == ""
	if restricted && goFmt {
		local = false
	}
	if bin := bsdtar(); local && bin != "" && len(items) > 0 {
		files, ok := collectBsdtarFiles(dir, items, open)
		if ok && len(files) == 0 && !goFmt {
			return errors.New("no eligible files to pack")
		}
		if ok && len(files) > 0 {
			// to a file, not a pipe: bsdtar pads what it writes to a pipe to whole blocks
			tmpDir := filepath.Join(q.a.dir, "pack-tmp")
			os.MkdirAll(tmpDir, 0o700)
			tf, err := os.CreateTemp(tmpDir, "pack-*")
			if err != nil {
				return err
			}
			tmp := tf.Name()
			tf.Close()
			defer os.Remove(tmp)
			lf, err := os.CreateTemp(tmpDir, "list-*")
			if err != nil {
				return err
			}
			listPath := lf.Name()
			for _, rel := range files {
				if _, err := lf.WriteString(rel + "\x00"); err != nil {
					lf.Close()
					os.Remove(listPath)
					return err
				}
			}
			lf.Close()
			defer os.Remove(listPath)
			args := []string{"-c", "-f", tmp}
			if flag != "" {
				args = append(args, flag)
			}
			if j.Format == "store" {
				args = append(args, "--options", "zip:compression=store")
			}
			args = append(args, "--no-recursion", "-C", dir, "--null", "-T", listPath)
			cmd := exec.Command(bin, args...)
			hideWindow(cmd)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				return err
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
		wait:
			for {
				select {
				case err := <-done:
					if err != nil {
						if s := strings.TrimSpace(stderr.String()); s != "" {
							return errors.New("libarchive: " + s)
						}
						return err
					}
					break wait
				case <-time.After(500 * time.Millisecond):
					if j.cancel {
						cmd.Process.Kill()
						<-done
						return errors.New("canceled")
					}
					// bsdtar reads the files itself: the archive's growth stands in for the progress
					if fi, err := os.Stat(tmp); err == nil {
						read.Store(fi.Size())
					}
				}
			}
			f, err := os.Open(tmp)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.CopyBuffer(w, f, make([]byte, 1<<20))
			return err
		}
	}
	// Go's own code: zip, or tar.gz for the tar formats
	if j.Format != "zip" && j.Format != "store" && j.Format != "tgz" && j.Format != "" {
		return errors.New("this format needs libarchive (bsdtar) on the device that holds the files; choose ZIP or tar.gz, or install libarchive-tools")
	}
	copyIn := func(dst io.Writer, it jobItem) error {
		st, err := open(it.src)
		if err != nil {
			return err
		}
		r, err := st.Open(it.src.Path, 0)
		if err != nil {
			return err
		}
		defer r.Close()
		buf := make([]byte, 1<<20)
		for {
			if j.cancel {
				return errors.New("canceled")
			}
			n, rerr := r.Read(buf)
			if n > 0 {
				if _, err := dst.Write(buf[:n]); err != nil {
					return err
				}
				read.Add(int64(n))
			}
			if rerr == io.EOF {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	}
	if j.Format == "tgz" {
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		for _, it := range items {
			h := &tar.Header{Name: it.rel, Size: it.size, Mode: 0o644, ModTime: time.Unix(it.mod, 0), Typeflag: tar.TypeReg}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if err := copyIn(tw, it); err != nil {
				return err
			}
			q.set(j, func() { j.FilesDone++ })
		}
		if err := tw.Close(); err != nil {
			return err
		}
		return gz.Close()
	}
	zw := zip.NewWriter(w)
	for _, it := range items {
		m := zip.Deflate
		if j.Format == "store" {
			m = zip.Store
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: it.rel, Method: m, Modified: time.Unix(it.mod, 0)})
		if err != nil {
			return err
		}
		if err := copyIn(fw, it); err != nil {
			return err
		}
		q.set(j, func() { j.FilesDone++ })
	}
	return zw.Close()
}
