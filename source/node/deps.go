package main

// 0.8.8: third-party programs Action Tunnel can use but does not bundle (their licences
// are not Apache 2.0). The Deployment page lists them for each platform with links
// (GET /api/deps/catalog), and a device's page says which ones it lacks
// (GET /api/deps, asked of that device) and installs them there
// (POST /api/deps/install, followed by GET /api/deps/install?id=).

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// depSpec is one program: what it adds, its licence, where to get it, and on which
// platforms (windows, linux, raspberrypi, synology, android) it is used.
type depSpec struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Adds  string   `json:"adds"`
	Lic   string   `json:"lic"`
	URL   string   `json:"url"`
	OS    []string `json:"os"`
	Where string   `json:"where,omitempty"` // "master": only the Cluster Master needs it
	// Optional programs are listed but never counted as missing
	Optional bool `json:"optional,omitempty"`
	// Desktop: only devices with the Linux desktop app (a screen) use it
	Desktop bool `json:"desktop,omitempty"`
}

var depCatalog = []depSpec{
	{ID: "tightvnc", Name: "TightVNC Server", Adds: "Remote desktop through a VNC viewer (Windows Home has no Remote Desktop)", Lic: "GPL", URL: "https://www.tightvnc.com/download.php", OS: []string{"windows"}},
	{ID: "vncserver", Name: "VNC server", Adds: "Remote desktop through a VNC viewer", Lic: "GPL", URL: "https://www.raspberrypi.com/documentation/computers/remote-access.html#vnc", OS: []string{"linux", "raspberrypi"}, Desktop: true},
	{ID: "ffmpeg", Name: "ffmpeg", Adds: "Playing AVI, MKV and other videos in Watch Together, and video thumbnails in Files", Lic: "GPL", URL: "https://ffmpeg.org/download.html", OS: []string{"windows", "linux", "raspberrypi", "synology"}},
	{ID: "ytdlp", Name: "yt-dlp", Adds: "Saving videos a site does not offer as a plain MP4, in website backups (installs Deno with it, which some sites need)", Lic: "Unlicense", URL: "https://github.com/yt-dlp/yt-dlp", OS: []string{"windows", "linux", "raspberrypi", "synology"}, Optional: true},
	{ID: "pawnio", Name: "PawnIO", Adds: "Temperatures, fan speeds and GPU data", Lic: "GPL", URL: "https://pawnio.eu", OS: []string{"windows"}},
	{ID: "rclone", Name: "rclone", Adds: "Cloud storage accounts (Google Drive, OneDrive, Dropbox…)", Lic: "MIT", URL: "https://rclone.org/downloads/", OS: []string{"windows", "linux", "raspberrypi", "synology"}, Where: "master"},
	{ID: "smartctl", Name: "smartmontools", Adds: "Disk health (SMART) in Monitor", Lic: "GPL", URL: "https://www.smartmontools.org/", OS: []string{"linux", "raspberrypi"}},
	// 0.8.9: Raspberry Pi OS and minimal Debian lack ethtool, so the Wake-on-LAN check could
	// not read or switch the adapter's wake setting
	{ID: "ethtool", Name: "ethtool", Adds: "Wake-on-LAN: checking and turning on this device's network adapter wake setting", Lic: "GPL", URL: "https://www.kernel.org/pub/software/network/ethtool/", OS: []string{"linux", "raspberrypi"}},
	{ID: "webkit", Name: "WebKitGTK", Adds: "The Action Tunnel desktop window (without it the app opens in the browser)", Lic: "LGPL", URL: "https://webkitgtk.org/", OS: []string{"linux", "raspberrypi"}, Desktop: true},
	{ID: "gstlibav", Name: "GStreamer libav", Adds: "HEVC (H.265) videos in the desktop window", Lic: "LGPL", URL: "https://gstreamer.freedesktop.org/modules/gst-libav.html", OS: []string{"linux", "raspberrypi"}, Desktop: true, Optional: true},
	{ID: "remmina", Name: "Remmina", Adds: "Opening other PCs' Remote Desktop from this device", Lic: "GPL", URL: "https://remmina.org/how-to-install-remmina/", OS: []string{"linux", "raspberrypi"}, Desktop: true, Optional: true},
	{ID: "vlc", Name: "VLC media player", Adds: "Open with VLC for files Watch Together cannot play", Lic: "GPL", URL: "https://www.videolan.org/vlc/", OS: []string{"windows"}, Optional: true},
	// after 1.0.2: USB over IP (usbip.go). Linux uses the kernel's own drivers (modprobe).
	{ID: "usbipd", Name: "usbipd-win", Adds: "USB over IP: sharing this PC's USB devices with other devices", Lic: "GPL", URL: "https://github.com/dorssel/usbipd-win/releases", OS: []string{"windows"}, Optional: true},
	{ID: "usbipwin2", Name: "usbip-win2", Adds: "USB over IP: using other devices' USB devices, and game controllers from a browser USB link", Lic: "GPL", URL: "https://github.com/vadimgrn/usbip-win2/releases", OS: []string{"windows"}, Optional: true},
	// after 1.0.2: Windows cannot add a game controller without a driver; ViGEmBus is the one game
	// streaming tools use (its project is retired; 1.22.0 is its last, signed release)
	{ID: "vigembus", Name: "ViGEmBus", Adds: "Game controllers of Remote screen viewers and Play Together guests appear on this PC as Xbox controllers", Lic: "BSD-3-Clause", URL: "https://github.com/nefarius/ViGEmBus/releases", OS: []string{"windows"}, Optional: true},
	// after 1.0.18: Activities › Moonlight (moonlight.go)
	{ID: "sunshine", Name: "Sunshine", Adds: "Activities › Moonlight: sharing this PC's screen and games with the least delay", Lic: "GPL", URL: "https://github.com/LizardByte/Sunshine/releases/latest", OS: []string{"windows"}, Optional: true},
	{ID: "moonlight", Name: "Moonlight", Adds: "Activities › Moonlight: playing on another PC with the least delay", Lic: "GPL", URL: "https://github.com/moonlight-stream/moonlight-qt/releases/latest", OS: []string{"windows"}, Optional: true},
	// Remote screen sound while the PC's TV is off (VirtualSpeaker.cs). Its licence does not let
	// another program's installer run its setup, so it is installed by hand.
	{ID: "vbcable", Name: "VB-CABLE", Adds: "Remote screen sound while this PC's TV or speakers are off (a virtual speaker)", Lic: "Donationware", URL: "https://vb-audio.com/Cable/", OS: []string{"windows"}, Optional: true},
	// the VPN's client on a PC: the VPN page's file is imported into it
	{ID: "wireguard", Name: "WireGuard", Adds: "Connecting this PC to the VPN with the file from the VPN page", Lic: "MIT / GPL", URL: "https://www.wireguard.com/install/", OS: []string{"windows", "linux", "raspberrypi"}, Optional: true},
	{ID: "avnc", Name: "AVNC", Adds: "VNC remote desktop on the phone", Lic: "GPL", URL: "https://play.google.com/store/apps/details?id=com.gaurav.avnc", OS: []string{"android"}},
}

func depByID(id string) *depSpec {
	for i := range depCatalog {
		if depCatalog[i].ID == id {
			return &depCatalog[i]
		}
	}
	return nil
}

// depJob is one install on this device, as GET /api/deps/install reports it.
type depJob struct {
	State    string `json:"state"` // "", working, done, error
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
	Password string `json:"password,omitempty"` // TightVNC: the VNC password it was set up with
	Started  int64  `json:"started,omitempty"`
	starter  string
}

var depJobs struct {
	sync.Mutex
	m map[string]*depJob
}

// depCache remembers dependencies that have already been verified as installed so
// feature calls and status checks do not re-probe disk/PATH or spam installs.
// Cleared only on explicit user recheck or when a new install starts.
var depCache struct {
	sync.Mutex
	known  map[string]bool
	failAt map[string]time.Time
}

func depKnownGet(id string) bool {
	depCache.Lock()
	defer depCache.Unlock()
	return depCache.known[id]
}

func depKnownSet(id string, ok bool) {
	depCache.Lock()
	defer depCache.Unlock()
	if depCache.known == nil {
		depCache.known = map[string]bool{}
	}
	if ok {
		depCache.known[id] = true
		delete(depCache.failAt, id)
	} else {
		delete(depCache.known, id)
	}
}

func depCacheClear() {
	depCache.Lock()
	depCache.known = map[string]bool{}
	depCache.failAt = map[string]time.Time{}
	depCache.Unlock()
}

func depJobGet(id string) depJob {
	if id == "ffmpeg" {
		ffmpegInstall.Lock()
		st := ffmpegInstall.st
		ffmpegInstall.Unlock()
		j := depJob{Started: st.Started, Error: st.Error}
		switch st.State {
		case "downloading", "unpacking":
			j.State = "working"
			if st.Total > 0 {
				j.Message = fmt.Sprintf("Downloading %d%%", st.Got*100/st.Total)
			} else {
				j.Message = "Downloading"
			}
			if st.State == "unpacking" {
				j.Message = "Unpacking"
			}
		case "done", "error":
			j.State = st.State
			j.Message = st.Version
		}
		return j
	}
	depJobs.Lock()
	defer depJobs.Unlock()
	if j := depJobs.m[id]; j != nil {
		out := *j
		out.Password = ""
		return out
	}
	return depJob{}
}

// depJobGetFor returns a job's status for user, delivering any generated password only
// to the account that started the install and only once.
func depJobGetFor(id, user string) depJob {
	if id == "ffmpeg" {
		return depJobGet(id)
	}
	depJobs.Lock()
	defer depJobs.Unlock()
	j := depJobs.m[id]
	if j == nil {
		return depJob{}
	}
	out := *j
	if user != "" && j.starter != "" && strings.EqualFold(j.starter, user) && j.Password != "" {
		j.Password = ""
	} else {
		out.Password = ""
	}
	return out
}

func depJobSet(id string, f func(j *depJob)) {
	depJobs.Lock()
	defer depJobs.Unlock()
	if depJobs.m == nil {
		depJobs.m = map[string]*depJob{}
	}
	if depJobs.m[id] == nil {
		depJobs.m[id] = &depJob{}
	}
	f(depJobs.m[id])
}

// depPlatform is this device's platform, as the catalogue names them.
func depPlatform() string {
	switch o := osName(); o {
	case "windows", "synology", "raspberrypi":
		return o
	}
	return "linux"
}

func lookPath(names ...string) bool {
	for _, n := range names {
		if _, err := exec.LookPath(n); err == nil {
			return true
		}
		for _, d := range []string{"/usr/bin", "/usr/sbin", "/usr/local/bin", "/bin", "/sbin"} {
			if fileExists(filepath.Join(d, n)) {
				return true
			}
		}
	}
	return false
}

func programFiles(rel ...string) bool {
	for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), `C:\Program Files`, `C:\Program Files (x86)`} {
		if base == "" {
			continue
		}
		for _, r := range rel {
			if fileExists(filepath.Join(base, r)) {
				return true
			}
		}
	}
	return false
}

// depVNCServer names the VNC server installed on this device, or "" (vnc.go: its service,
// program files or package, or anything accepting on port 5900).
func depVNCServer() string {
	name, _ := vncServer()
	// Windows: Action Tunnel's own server answering does not mean TightVNC is installed
	if runtime.GOOS == "windows" && name == "Action Tunnel VNC" {
		if b := vncState().Builtin; b != nil {
			return b.Other
		}
	}
	return name
}

// linuxDesktop: the Linux desktop app is installed, so this device has a screen.
func linuxDesktop() bool { return fileExists("/usr/bin/actiontunnel-desktop") }

func dpkgInstalled(pkg string) bool {
	if !lookPath("dpkg-query") {
		return false
	}
	out, err := exec.Command("dpkg-query", "-W", "-f=${Status}", pkg).Output()
	return err == nil && strings.Contains(string(out), "install ok installed")
}

// aptReady: packages can be installed here (the Debian/Raspberry Pi OS service runs as root).
func aptReady() bool {
	return runtime.GOOS == "linux" && os.Geteuid() == 0 && !isDSM() && lookPath("apt-get")
}

// depState is whether this device has the program, and whether it can be installed
// from here (and if not, why).
func (a *App) depState(d *depSpec) (installed bool, detail string, canInstall bool, why string) {
	switch d.ID {
	case "tightvnc", "vncserver":
		detail = depVNCServer()
		installed = detail != ""
		if runtime.GOOS == "windows" {
			canInstall = true
		} else if canInstall = aptReady(); !canInstall {
			why = "Install a VNC server on this device by hand"
		}
	case "ffmpeg":
		// after 1.0.1: DSM's own /usr/bin/ffmpeg (no H.264/HEVC, no picture output) does not count
		ff := a.ffmpegPath()
		installed = ff != "" && !(isDSM() && ff != a.ownFfmpeg())
		if ff != "" && !installed {
			why = "DSM's own ffmpeg cannot read most videos"
		}
		_, err := ffmpegDownload()
		canInstall = err == nil
		if err != nil {
			why = err.Error()
		}
	case "ytdlp":
		t := a.youtubeTools()
		installed = t.ytdlp != "" && t.deno != ""
		_, _, err := ytAssets(runtime.GOOS, runtime.GOARCH)
		canInstall = err == nil
		if err != nil {
			why = err.Error()
		}
	case "pawnio":
		installed = pawnIOState() == "ok"
		canInstall = a.helper.connected()
		if !canInstall {
			why = "Someone must be signed in at this PC (the tray app shows Windows' prompt there)"
		}
	case "rclone":
		p := a.rclonePath()
		installed = fileExists(p) || lookPath(p)
		canInstall = runtime.GOOS == "windows" || runtime.GOOS == "linux"
	case "smartctl":
		installed = lookPath("smartctl")
		if canInstall = aptReady(); !canInstall {
			why = "Install smartmontools by hand"
		}
	case "ethtool":
		installed = lookPath("ethtool")
		if canInstall = aptReady(); !canInstall {
			why = "Install ethtool by hand (sudo apt install ethtool)"
		}
	case "webkit":
		installed = dpkgInstalled("gir1.2-webkit2-4.1")
		canInstall = aptReady()
	case "gstlibav":
		installed = dpkgInstalled("gstreamer1.0-libav")
		canInstall = aptReady()
	case "remmina":
		installed = lookPath("remmina", "xfreerdp", "xfreerdp3")
		canInstall = aptReady()
	case "wireguard":
		if runtime.GOOS == "windows" {
			installed = programFiles(`WireGuard\wireguard.exe`)
			canInstall = true
		} else {
			installed = lookPath("wg-quick")
			if canInstall = aptReady(); !canInstall {
				why = "Install WireGuard by hand (sudo apt install wireguard)"
			}
		}
	case "vlc":
		installed = programFiles(`VideoLAN\VLC\vlc.exe`)
		canInstall = runtime.GOOS == "windows"
	case "usbipd":
		installed = usbipdInstalled()
		canInstall = runtime.GOOS == "windows"
	case "usbipwin2":
		installed = usbipWin2Installed()
		canInstall = runtime.GOOS == "windows"
	case "vbcable":
		installed = vbCableInstalled()
		why = "Download it from vb-audio.com, run VBCABLE_Setup_x64.exe as administrator, restart the PC, then check that your usual speaker and microphone are still the defaults"
	case "sunshine":
		installed = sunshineExe() != ""
		canInstall = runtime.GOOS == "windows"
	case "moonlight":
		installed = moonlightExe() != ""
		canInstall = runtime.GOOS == "windows"
	case "vigembus":
		installed = vigemInstalled()
		canInstall = runtime.GOOS == "windows"
	}
	return
}

// depApplies: the program is used on this device (its platform, the Cluster Master only,
// a screen).
func (a *App) depApplies(d *depSpec, plat string) bool {
	ok := false
	for _, o := range d.OS {
		if o == plat {
			ok = true
		}
	}
	if !ok {
		return false
	}
	if d.Desktop && plat != "windows" && !linuxDesktop() {
		return false
	}
	return true
}

// hDepsCatalog: every program, for the Deployment page.
func (a *App) hDepsCatalog(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"deps": depCatalog})
}

func programFilesPath(rel ...string) string {
	for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), `C:\Program Files`, `C:\Program Files (x86)`} {
		if base == "" {
			continue
		}
		for _, r := range rel {
			p := filepath.Join(base, r)
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

func (a *App) depInstallPath(id string, installed bool) string {
	bin := filepath.Join(a.dir, "bin")
	switch id {
	case "ffmpeg":
		if p := a.ffmpegPath(); p != "" {
			return p
		}
		if runtime.GOOS == "windows" {
			return filepath.Join(bin, "ffmpeg.exe")
		}
		return filepath.Join(bin, "ffmpeg")
	case "rclone":
		p := a.rclonePath()
		if fileExists(p) {
			return p
		}
		if resolved, err := exec.LookPath(p); err == nil {
			return resolved
		}
		if runtime.GOOS == "windows" {
			return filepath.Join(bin, "rclone.exe")
		}
		return filepath.Join(bin, "rclone")
	case "ytdlp":
		return a.toolPath("yt-dlp")
	case "tightvnc":
		if p := programFilesPath(`TightVNC\tvnserver.exe`); p != "" {
			return p
		}
		if runtime.GOOS == "windows" {
			return `C:\Program Files\TightVNC\tvnserver.exe`
		}
	case "wireguard":
		if p := programFilesPath(`WireGuard\wireguard.exe`); p != "" {
			return p
		}
		if runtime.GOOS == "windows" {
			return `C:\Program Files\WireGuard\wireguard.exe`
		}
	case "vlc":
		if p := programFilesPath(`VideoLAN\VLC\vlc.exe`); p != "" {
			return p
		}
		if runtime.GOOS == "windows" {
			return `C:\Program Files\VideoLAN\VLC\vlc.exe`
		}
	case "pawnio":
		if installed {
			return "Windows Driver (PawnIO)"
		}
	}
	return ""
}

// ensureDep checks if id is installed (using depKnownGet so known-installed programs are
// never re-probed or spammed). When missing on Windows and auto-installable without a UI
// prompt (ffmpeg, rclone), it starts a one-shot background install with failure cooldown.
// Returns "installed", "installing", or "missing".
func (a *App) ensureDep(id string, c *Ctx) string {
	if depKnownGet(id) {
		return "installed"
	}
	d := depByID(id)
	if d == nil || !a.depApplies(d, depPlatform()) {
		return "missing"
	}
	inst, _, can, _ := a.depState(d)
	if inst {
		depKnownSet(id, true)
		return "installed"
	}
	if j := depJobGet(id); j.State == "working" {
		return "installing"
	}
	// after 1.0.1: ffmpeg downloads by itself on Linux and a Synology too (it was Windows
	// only, so a NAS holding videos never made their thumbnails)
	if !can || (id != "ffmpeg" && (runtime.GOOS != "windows" || id != "rclone")) {
		return "missing"
	}
	depCache.Lock()
	if t, ok := depCache.failAt[id]; ok && time.Since(t) < 15*time.Minute {
		depCache.Unlock()
		return "missing"
	}
	if depCache.failAt == nil {
		depCache.failAt = map[string]time.Time{}
	}
	depCache.failAt[id] = time.Now()
	depCache.Unlock()

	if id == "ffmpeg" {
		if _, err := a.startFfmpegInstall(c); err != nil {
			return "missing"
		}
		return "installing"
	}
	depJobSet(id, func(j *depJob) {
		*j = depJob{State: "working", Message: "Starting", Started: time.Now().Unix()}
	})
	go func() {
		msg, err := a.runDepInstall(id, "")
		if err != nil {
			depJobSet(id, func(j *depJob) { j.State, j.Error = "error", err.Error() })
			return
		}
		depKnownSet(id, true)
		depJobSet(id, func(j *depJob) { j.State, j.Message = "done", msg })
	}()
	return "installing"
}

// hDeps: the programs this device uses, and which it lacks.
func (a *App) hDeps(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if r.URL.Query().Get("recheck") == "1" {
		depCacheClear()
	}
	plat := depPlatform()
	a.mu.Lock()
	master := a.relayHolder() == a.node.NodeID
	a.mu.Unlock()
	type row struct {
		depSpec
		Installed  bool   `json:"installed"`
		Detail     string `json:"detail,omitempty"`
		Path       string `json:"path,omitempty"`
		CanInstall bool   `json:"canInstall"`
		Why        string `json:"why,omitempty"`
		Needed     bool   `json:"needed"` // counted as missing when not installed
		Job        depJob `json:"job"`
	}
	out := []row{}
	missing := 0
	for i := range depCatalog {
		d := &depCatalog[i]
		if !a.depApplies(d, plat) {
			continue
		}
		var inst bool
		var detail, why string
		var can bool
		if depKnownGet(d.ID) {
			inst = true
		} else {
			inst, detail, can, why = a.depState(d)
			if inst {
				depKnownSet(d.ID, true)
			}
		}
		needed := !d.Optional && (d.Where != "master" || master)
		if needed && !inst {
			missing++
		}
		out = append(out, row{
			depSpec:    *d,
			Installed:  inst,
			Detail:     detail,
			Path:       a.depInstallPath(d.ID, inst),
			CanInstall: can && !inst,
			Why:        why,
			Needed:     needed,
			Job:        depJobGet(d.ID),
		})
	}
	writeJSON(w, 200, map[string]any{
		"platform": plat,
		"master":   master,
		"binDir":   filepath.Join(a.dir, "bin"),
		"deps":     out,
		"missing":  missing,
	})
}

// hDepInstallStatus follows an install.
func (a *App) hDepInstallStatus(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, depJobGetFor(r.URL.Query().Get("id"), c.Name))
}

// hDepInstall installs one program (or all missing auto-installable ones when id == "all")
// on this device. Downloads run in the background; the page follows them with GET /api/deps/install?id=.
func (a *App) hDepInstall(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var req struct {
		ID       string `json:"id"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.ID == "all" {
		plat := depPlatform()
		a.mu.Lock()
		master := a.relayHolder() == a.node.NodeID
		a.mu.Unlock()
		started := []string{}
		for i := range depCatalog {
			d := &depCatalog[i]
			if !a.depApplies(d, plat) || d.Optional || (d.Where == "master" && !master) || d.ID == "pawnio" {
				continue
			}
			inst, _, can, _ := a.depState(d)
			if inst {
				depKnownSet(d.ID, true)
				continue
			}
			if !can || depJobGet(d.ID).State == "working" {
				continue
			}
			if d.ID == "ffmpeg" {
				if _, err := a.startFfmpegInstall(c); err == nil {
					started = append(started, d.ID)
				}
				continue
			}
			pw := ""
			if d.ID == "tightvnc" {
				pw = vncPassword()
			}
			depID := d.ID
			depJobSet(depID, func(j *depJob) {
				*j = depJob{State: "working", Message: "Starting", Started: time.Now().Unix(), starter: c.Name}
			})
			go func() {
				msg, err := a.runDepInstall(depID, pw)
				if err != nil {
					depJobSet(depID, func(j *depJob) { j.State, j.Error = "error", err.Error() })
					a.auditLog(c, "deps.install", depID+": "+err.Error(), false)
					return
				}
				depKnownSet(depID, true)
				depJobSet(depID, func(j *depJob) { j.State, j.Message, j.Password = "done", msg, pw })
				a.auditLog(c, "deps.install", depID, true)
			}()
			started = append(started, depID)
		}
		writeJSON(w, 200, map[string]any{"ok": true, "started": started})
		return
	}
	d := depByID(req.ID)
	if d == nil || !a.depApplies(d, depPlatform()) {
		fail(w, 400, "that program is not used on this device")
		return
	}
	inst, _, can, why := a.depState(d)
	if inst {
		depKnownSet(d.ID, true)
		writeJSON(w, 200, map[string]any{"ok": true, "already": true, "message": d.Name + " is already installed."})
		return
	}
	if !can {
		if why == "" {
			why = "it cannot be installed from here"
		}
		fail(w, 400, d.Name+": "+why)
		return
	}
	if j := depJobGet(d.ID); j.State == "working" {
		writeJSON(w, 200, map[string]any{"ok": true, "already": true})
		return
	}
	a.mu.Lock()
	name := a.node.Name
	a.mu.Unlock()
	switch d.ID {
	case "ffmpeg":
		already, err := a.startFfmpegInstall(c)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "already": already})
		return
	case "pawnio":
		a.helper.add(HelperCmd{Type: "install-pawnio", Exe: pawnIOURL})
		go a.auditLog(c, "deps.install", "pawnio", true)
		msg := "The PawnIO installer is downloading on " + name + ". Someone at that PC confirms the Windows prompt and the installer."
		depJobSet(d.ID, func(j *depJob) { *j = depJob{State: "done", Message: msg, Started: time.Now().Unix()} })
		writeJSON(w, 200, map[string]any{"ok": true, "message": msg})
		return
	}
	pw := ""
	if d.ID == "tightvnc" {
		pw = req.Password
		if pw == "" {
			pw = vncPassword()
		}
		if len(pw) > 8 || strings.ContainsAny(pw, "\"' ") || len(pw) < 6 {
			fail(w, 400, "the VNC password must be 6 to 8 characters, without spaces or quotes")
			return
		}
	}
	depJobSet(d.ID, func(j *depJob) {
		*j = depJob{State: "working", Message: "Starting", Started: time.Now().Unix(), starter: c.Name}
	})
	go func() {
		msg, err := a.runDepInstall(d.ID, pw)
		if err != nil {
			depJobSet(d.ID, func(j *depJob) { j.State, j.Error = "error", err.Error() })
			a.auditLog(c, "deps.install", d.ID+": "+err.Error(), false)
			return
		}
		depKnownSet(d.ID, true)
		depJobSet(d.ID, func(j *depJob) { j.State, j.Message, j.Password = "done", msg, pw })
		a.auditLog(c, "deps.install", d.ID, true)
	}()
	writeJSON(w, 200, map[string]any{"ok": true, "password": pw})
}

// vncPassword is a random 8-character VNC password (VNC uses only 8 characters).
func vncPassword() string {
	const abc = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return string(b)
}

func depStep(id, msg string) { depJobSet(id, func(j *depJob) { j.Message = msg }) }

func (a *App) runDepInstall(id, pw string) (string, error) {
	switch id {
	case "rclone":
		depStep(id, "Downloading rclone")
		line, _, _, err := a.installRclone()
		return line, err
	case "ytdlp":
		return a.installYtdlp()
	case "tightvnc":
		return a.installTightVNC(pw)
	case "vlc":
		return a.installVLC()
	case "wireguard":
		if runtime.GOOS == "windows" {
			return a.installWireGuard()
		}
		return aptInstall(id, "wireguard-tools")
	case "usbipd", "usbipwin2":
		return a.installUsbipWin(id)
	case "sunshine", "moonlight":
		return a.installMoon(id)
	case "vigembus":
		return a.installViGEmBus()
	case "vncserver":
		return aptInstallVNC(id)
	case "smartctl":
		return aptInstall(id, "smartmontools")
	case "ethtool":
		return aptInstall(id, "ethtool")
	case "webkit":
		return aptInstall(id, "gir1.2-webkit2-4.1", "gir1.2-ayatanaappindicator3-0.1")
	case "gstlibav":
		return aptInstall(id, "gstreamer1.0-libav")
	case "remmina":
		return aptInstall(id, "remmina", "remmina-plugin-rdp")
	}
	return "", errors.New("nothing to install")
}

func runOut(cmd *exec.Cmd) error {
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		s := strings.TrimSpace(string(out))
		if len(s) > 600 {
			s = s[len(s)-600:]
		}
		if s != "" {
			return fmt.Errorf("%v: %s", err, s)
		}
	}
	return err
}

func aptInstall(id string, pkgs ...string) (string, error) {
	depStep(id, "Updating the package list")
	runOut(exec.Command("apt-get", "update", "-q"))
	depStep(id, "Installing "+strings.Join(pkgs, ", "))
	cmd := exec.Command("apt-get", append([]string{"install", "-y", "-q"}, pkgs...)...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if err := runOut(cmd); err != nil {
		return "", err
	}
	return "Installed " + strings.Join(pkgs, ", "), nil
}

// aptInstallVNC: on a Raspberry Pi, raspi-config turns on the Pi's own VNC server (wayvnc
// on Wayland, RealVNC on X); elsewhere x11vnc is installed.
func aptInstallVNC(id string) (string, error) {
	if lookPath("raspi-config") {
		pkg := "wayvnc"
		if !lookPath("labwc", "wayfire") {
			pkg = "realvnc-vnc-server"
		}
		if !lookPath("wayvnc", "vncserver-x11-serviced") {
			if _, err := aptInstall(id, pkg); err != nil {
				return "", err
			}
		}
		depStep(id, "Turning on VNC")
		if err := runOut(exec.Command("raspi-config", "nonint", "do_vnc", "0")); err != nil {
			return "", err
		}
		return "VNC is on. Connect with this Pi's sign-in name and password.", nil
	}
	if _, err := aptInstall(id, "x11vnc"); err != nil {
		return "", err
	}
	return "x11vnc is installed. Start it in the desktop session (x11vnc -usepw -forever) to share the screen.", nil
}

// httpsGet fetches u, requiring https:// initially, across redirects, and on the final URL.
func httpsGet(u string, timeout time.Duration) (*http.Response, error) {
	parsed, err := url.Parse(u)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") {
		return nil, errors.New("download URL must use https://")
	}
	cl := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("download redirected away from https://")
			}
			return nil
		},
	}
	resp, err := cl.Get(u)
	if err != nil {
		return nil, err
	}
	if resp.Request == nil || resp.Request.URL == nil || !strings.EqualFold(resp.Request.URL.Scheme, "https") {
		resp.Body.Close()
		return nil, errors.New("download did not finish over https://")
	}
	return resp, nil
}

// downloadTo saves a URL into the data folder's bin folder using a random temp file name.
func (a *App) downloadTo(id, u, name string) (string, error) {
	depStep(id, "Downloading "+name)
	resp, err := httpsGet(u, 15*time.Minute)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("the download answered %d", resp.StatusCode)
	}
	dir := filepath.Join(a.dir, "bin")
	os.MkdirAll(dir, 0o755)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	f, err := os.CreateTemp(dir, stem+"-*"+ext)
	if err != nil {
		return "", err
	}
	dst := f.Name()
	_, err = io.Copy(f, io.LimitReader(resp.Body, 300<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return "", err
	}
	return dst, nil
}

// latestLink finds the first link matching re on a download page, or fallback.
func latestLink(page string, re *regexp.Regexp, base, fallback string) string {
	resp, err := httpsGet(page, 30*time.Second)
	if err != nil {
		return fallback
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fallback
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	m := re.FindString(string(b))
	if m == "" {
		return fallback
	}
	if strings.HasPrefix(m, "https://") {
		return m
	}
	if strings.Contains(m, "://") {
		return fallback
	}
	return base + strings.TrimPrefix(m, "/")
}

var tightvncMSI = regexp.MustCompile(`(https://www\.tightvnc\.com/)?/?download/[0-9.]+/tightvnc-[0-9.]+-gpl-setup-64bit\.msi`)

// installTightVNC installs TightVNC Server as a service (the Action Tunnel service runs as
// LocalSystem, so msiexec needs no prompt), with VNC authentication on and the password
// given, and a firewall exception. No viewer: connections come through Action Tunnel.
func (a *App) installTightVNC(pw string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("TightVNC is installed on Windows only")
	}
	u := latestLink("https://www.tightvnc.com/download.php", tightvncMSI, "https://www.tightvnc.com/",
		"https://www.tightvnc.com/download/2.8.85/tightvnc-2.8.85-gpl-setup-64bit.msi")
	msi, err := a.downloadTo("tightvnc", u, "tightvnc-setup.msi")
	if err != nil {
		return "", errors.New("cannot download TightVNC: " + err.Error())
	}
	defer os.Remove(msi)
	depStep("tightvnc", "Verifying TightVNC installer")
	if err := verifyAuthenticode(msi); err != nil {
		return "", errors.New("refused TightVNC installer: " + err.Error())
	}
	depStep("tightvnc", "Installing TightVNC Server")
	err = runOut(exec.Command("msiexec", "/i", msi, "/quiet", "/norestart",
		"ADDLOCAL=Server", "SERVER_REGISTER_AS_SERVICE=1", "SERVER_ADD_FIREWALL_EXCEPTION=1", "SERVER_ALLOW_SAS=1",
		"SET_USEVNCAUTHENTICATION=1", "VALUE_OF_USEVNCAUTHENTICATION=1", "SET_PASSWORD=1", "VALUE_OF_PASSWORD="+pw,
		"SET_USECONTROLAUTHENTICATION=1", "VALUE_OF_USECONTROLAUTHENTICATION=1", "SET_CONTROLPASSWORD=1", "VALUE_OF_CONTROLPASSWORD="+pw))
	if err != nil && !msiRebootOnly(err) {
		return "", errors.New("the TightVNC installer failed: " + err.Error())
	}
	if !programFiles(`TightVNC\tvnserver.exe`) {
		return "", errors.New("the installer finished but TightVNC Server was not found")
	}
	return "TightVNC Server is installed and running as a service.", nil
}

var vlcMSI = regexp.MustCompile(`vlc-[0-9.]+-win64\.msi`)

func (a *App) installVLC() (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("VLC is installed on Windows only")
	}
	base := "https://download.videolan.org/pub/videolan/vlc/last/win64/"
	u := latestLink(base, vlcMSI, base, "")
	if u == "" {
		return "", errors.New("cannot find VLC's installer on videolan.org")
	}
	msi, err := a.downloadTo("vlc", u, "vlc-setup.msi")
	if err != nil {
		return "", errors.New("cannot download VLC: " + err.Error())
	}
	defer os.Remove(msi)
	depStep("vlc", "Verifying VLC installer")
	if err := verifyAuthenticode(msi); err != nil {
		return "", errors.New("refused VLC installer: " + err.Error())
	}
	depStep("vlc", "Installing VLC")
	if err := runOut(exec.Command("msiexec", "/i", msi, "/quiet", "/norestart")); err != nil && !msiRebootOnly(err) {
		return "", errors.New("the VLC installer failed: " + err.Error())
	}
	return "VLC is installed.", nil
}

var wireguardMSI = map[string]*regexp.Regexp{
	"amd64": regexp.MustCompile(`wireguard-amd64-[0-9.]+\.msi`),
	"arm64": regexp.MustCompile(`wireguard-arm64-[0-9.]+\.msi`),
	"386":   regexp.MustCompile(`wireguard-x86-[0-9.]+\.msi`),
}

// installWireGuard installs the official WireGuard app from download.wireguard.com.
// DO_NOT_LAUNCH keeps its window from opening (the service runs in no one's desktop).
func (a *App) installWireGuard() (string, error) {
	re := wireguardMSI[runtime.GOARCH]
	if runtime.GOOS != "windows" || re == nil {
		return "", errors.New("WireGuard's installer is for Windows PCs")
	}
	base := "https://download.wireguard.com/windows-client/"
	u := latestLink(base, re, base, "")
	if u == "" {
		return "", errors.New("cannot find WireGuard's installer on download.wireguard.com")
	}
	msi, err := a.downloadTo("wireguard", u, "wireguard-setup.msi")
	if err != nil {
		return "", errors.New("cannot download WireGuard: " + err.Error())
	}
	defer os.Remove(msi)
	depStep("wireguard", "Verifying WireGuard installer")
	if err := verifyAuthenticode(msi); err != nil {
		return "", errors.New("refused WireGuard installer: " + err.Error())
	}
	depStep("wireguard", "Installing WireGuard")
	if err := runOut(exec.Command("msiexec", "/i", msi, "/quiet", "/norestart", "DO_NOT_LAUNCH=1")); err != nil && !msiRebootOnly(err) {
		return "", errors.New("the WireGuard installer failed: " + err.Error())
	}
	return "WireGuard is installed. Import the file from the VPN page into it.", nil
}

// msiRebootOnly: msiexec's 3010 means installed, restart to finish.
func msiRebootOnly(err error) bool { return strings.Contains(err.Error(), "exit status 3010") }
