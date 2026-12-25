package main

// yt-dlp and Deno for YouTube videos in website backups (youtube.go). Each comes from its
// project's own GitHub release and is put in place only when it matches the release's published
// SHA-256. Action Tunnel keeps the yt-dlp it installed current, because YouTube changes often.

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	ytdlpRelease = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/" // tests change these
	denoRelease  = "https://github.com/denoland/deno/releases/latest/download/"
	ytInstallMu  sync.Mutex
	sha256Re     = regexp.MustCompile(`(?i)\b[0-9a-f]{64}\b`)
)

// ytAssets: the release files for this kind of computer, or an error when there are none.
func ytAssets(goos, arch string) (ytdlp, deno string, err error) {
	switch goos + "/" + arch {
	case "windows/amd64":
		return "yt-dlp.exe", "deno-x86_64-pc-windows-msvc.zip", nil
	case "windows/arm64":
		return "yt-dlp_arm64.exe", "deno-aarch64-pc-windows-msvc.zip", nil
	case "linux/amd64":
		return "yt-dlp_linux", "deno-x86_64-unknown-linux-gnu.zip", nil
	case "linux/arm64":
		return "yt-dlp_linux_aarch64", "deno-aarch64-unknown-linux-gnu.zip", nil
	}
	return "", "", errors.New("yt-dlp and Deno are not offered for this kind of processor")
}

// fetchTo downloads an address into a file and returns its SHA-256.
func fetchTo(u, to string) (string, error) {
	resp, err := (&http.Client{Timeout: 15 * time.Minute}).Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("the download answered %d", resp.StatusCode)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 300<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), err
}

// fetchText reads a small file of a release.
func fetchText(u string) (string, error) {
	resp, err := (&http.Client{Timeout: time.Minute}).Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("the checksum answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return string(b), err
}

// sumOf: the checksum a SHA2-256SUMS file gives for one name.
func sumOf(sums, name string) string {
	for _, l := range strings.Split(sums, "\n") {
		if f := strings.Fields(l); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return f[0]
		}
	}
	return ""
}

func runsHere(p string) error {
	cmd := exec.Command(p, "--version")
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the downloaded %s does not run on this device: %v %s", filepath.Base(p), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// getYtdlp puts the newest yt-dlp in bin.
func getYtdlp(bin, asset string) error {
	sums, err := fetchText(ytdlpRelease + "SHA2-256SUMS")
	if err != nil {
		return err
	}
	want := sumOf(sums, asset)
	if want == "" {
		return errors.New("the release lists no checksum for " + asset)
	}
	dst := filepath.Join(bin, exeName("yt-dlp"))
	tmp := filepath.Join(bin, exeName("yt-dlp-new"))
	defer os.Remove(tmp)
	got, err := fetchTo(ytdlpRelease+asset, tmp)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, want) {
		return errors.New("the yt-dlp download does not match its checksum")
	}
	if err := runsHere(tmp); err != nil {
		return err
	}
	os.Remove(dst)
	return os.Rename(tmp, dst)
}

// getDeno puts the newest Deno in bin.
func getDeno(bin, asset string) error {
	sums, err := fetchText(denoRelease + asset + ".sha256sum")
	if err != nil {
		return err
	}
	want := sha256Re.FindString(sums)
	arc := filepath.Join(bin, "deno-download.tmp")
	defer os.Remove(arc)
	got, err := fetchTo(denoRelease+asset, arc)
	if err != nil {
		return err
	}
	if want == "" || !strings.EqualFold(got, want) {
		return errors.New("the Deno download does not match its checksum")
	}
	zr, err := zip.OpenReader(arc)
	if err != nil {
		return errors.New("the Deno download is not a zip file")
	}
	defer zr.Close()
	dst := filepath.Join(bin, exeName("deno"))
	tmp := filepath.Join(bin, exeName("deno-new"))
	defer os.Remove(tmp)
	for _, zf := range zr.File {
		if path.Base(zf.Name) != exeName("deno") {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(rc, 500<<20))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return err
		}
		if err := runsHere(tmp); err != nil {
			return err
		}
		os.Remove(dst)
		return os.Rename(tmp, dst)
	}
	return errors.New("Deno was not found in the download")
}

func (a *App) installYtdlp() (string, error) {
	ytdlp, deno, err := ytAssets(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	ytInstallMu.Lock()
	defer ytInstallMu.Unlock()
	bin := filepath.Join(a.dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", err
	}
	depStep("ytdlp", "Downloading yt-dlp")
	if err := getYtdlp(bin, ytdlp); err != nil {
		return "", err
	}
	depStep("ytdlp", "Downloading Deno")
	if err := getDeno(bin, deno); err != nil {
		return "", err
	}
	return "yt-dlp and Deno are installed.", nil
}

// refreshYtdlp updates the yt-dlp Action Tunnel installed, when it is over a week old. A failed
// update leaves the one there is.
func (a *App) refreshYtdlp() {
	ytdlp, _, err := ytAssets(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return
	}
	ytInstallMu.Lock()
	defer ytInstallMu.Unlock()
	bin := filepath.Join(a.dir, "bin")
	p := filepath.Join(bin, exeName("yt-dlp"))
	fi, err := os.Stat(p)
	if err != nil || time.Since(fi.ModTime()) < 7*24*time.Hour {
		return
	}
	if getYtdlp(bin, ytdlp) != nil {
		os.Chtimes(p, time.Now(), time.Now().Add(-6*24*time.Hour)) // try again tomorrow
	}
}
