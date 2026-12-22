//go:build linux

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func defaultDataDir() string {
	if d := os.Getenv("SYNOPKG_PKGVAR"); d != "" {
		return d
	}
	if os.Geteuid() == 0 {
		return "/var/lib/actiontunnel"
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "actiontunnel")
	}
	return "actiontunnel-data"
}

func osName() string {
	if fileExists("/etc/synoinfo.conf") || fileExists("/etc.defaults/synoinfo.conf") {
		return "synology"
	}
	if b, err := os.ReadFile("/proc/device-tree/model"); err == nil && strings.Contains(string(b), "Raspberry") {
		return "raspberrypi"
	}
	return "linux"
}

func protectKey(k []byte) ([]byte, error)   { return k, nil }
func unprotectKey(b []byte) ([]byte, error) { return b, nil }
func decodeConsole(b []byte) string         { return string(b) }
func hideWindow(c *exec.Cmd)                {}

func cpuName() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok {
			k = strings.TrimSpace(k)
			if k == "model name" || k == "Model" || k == "Hardware" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func statLine(f []string) (idle, total uint64) {
	for i, s := range f {
		v, _ := strconv.ParseUint(s, 10, 64)
		if i < 8 {
			total += v
		}
		if i == 3 || i == 4 {
			idle += v
		}
	}
	return
}

func cpuTimes() (idle, total uint64, err error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(f) < 6 {
		return 0, 0, errors.New("unexpected /proc/stat")
	}
	idle, total = statLine(f[1:])
	return idle, total, nil
}

func perCoreTimes() [][2]uint64 {
	b, _ := os.ReadFile("/proc/stat")
	out := [][2]uint64{}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "cpu") && len(l) > 3 && l[3] >= '0' && l[3] <= '9' {
			i, t := statLine(strings.Fields(l)[1:])
			out = append(out, [2]uint64{i, t})
		}
	}
	return out
}

func meminfo() map[string]uint64 {
	b, _ := os.ReadFile("/proc/meminfo")
	m := map[string]uint64{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 {
			v, _ := strconv.ParseUint(f[1], 10, 64)
			m[strings.TrimSuffix(f[0], ":")] = v * 1024
		}
	}
	return m
}

func memInfo() (total, used uint64) {
	m := meminfo()
	total = m["MemTotal"]
	if total > m["MemAvailable"] {
		used = total - m["MemAvailable"]
	}
	return
}

func memExtra() map[string]any {
	m := meminfo()
	return map[string]any{"available": m["MemAvailable"], "cached": m["Cached"] + m["Buffers"], "swapTotal": m["SwapTotal"], "swapUsed": m["SwapTotal"] - m["SwapFree"]}
}

var mountDev = map[string]string{}
var mountMu sync.Mutex

func diskList() []Disk {
	out := []Disk{}
	b, _ := os.ReadFile("/proc/mounts")
	ok := map[string]bool{"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "ntfs": true, "ntfs3": true, "vfat": true, "exfat": true, "f2fs": true, "fuseblk": true}
	seen := map[string]bool{}
	mountMu.Lock()
	defer mountMu.Unlock()
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || !ok[f[2]] || seen[f[0]] || strings.HasPrefix(f[1], "/snap") || strings.Contains(f[1], "@") {
			continue
		}
		var st syscall.Statfs_t
		if syscall.Statfs(f[1], &st) != nil || st.Blocks == 0 {
			continue
		}
		seen[f[0]] = true
		mountDev[f[1]] = filepath.Base(f[0])
		out = append(out, Disk{Name: f[1], FS: f[2], Total: st.Blocks * uint64(st.Bsize), Free: st.Bavail * uint64(st.Bsize)})
	}
	return out
}

func diskIO() map[string][2]uint64 {
	b, _ := os.ReadFile("/proc/diskstats")
	dev := map[string][2]uint64{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 10 {
			continue
		}
		r, _ := strconv.ParseUint(f[5], 10, 64)
		w, _ := strconv.ParseUint(f[9], 10, 64)
		dev[f[2]] = [2]uint64{r * 512, w * 512}
	}
	out := map[string][2]uint64{}
	mountMu.Lock()
	for m, d := range mountDev {
		if v, ok := dev[d]; ok {
			out[m] = v
		}
	}
	mountMu.Unlock()
	return out
}

func diskFree(p string) (uint64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(p, &st) != nil {
		return 0, false
	}
	return st.Bavail * uint64(st.Bsize), true
}

// diskSpace: the size of the volume that holds p, and what is free on it (0.6.6).
func diskSpace(p string) (total, free uint64, ok bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(p, &st) != nil {
		return 0, 0, false
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), true
}

func uptimeSec() uint64 {
	b, _ := os.ReadFile("/proc/uptime")
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return uint64(v)
}

func netAdapters() []AdapterStat {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil
	}
	wifi := map[string]string{}
	if w, err := os.ReadFile("/proc/net/wireless"); err == nil {
		for _, l := range strings.Split(string(w), "\n")[2:] {
			f := strings.Fields(l)
			if len(f) > 3 {
				wifi[strings.TrimSuffix(f[0], ":")] = strings.TrimSuffix(f[3], ".") + " dBm"
			}
		}
	}
	out := []AdapterStat{}
	for _, l := range strings.Split(string(b), "\n") {
		i := strings.Index(l, ":")
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(l[:i])
		if name == "lo" || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "br-") {
			continue
		}
		f := strings.Fields(l[i+1:])
		if len(f) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		sp, _ := os.ReadFile("/sys/class/net/" + name + "/speed")
		spd, _ := strconv.ParseInt(strings.TrimSpace(string(sp)), 10, 64)
		st, _ := os.ReadFile("/sys/class/net/" + name + "/operstate")
		a := AdapterStat{Name: name, RX: r, TX: t, Up: strings.TrimSpace(string(st)) == "up", WiFi: wifi[name]}
		if spd > 0 {
			a.Speed = uint64(spd) * 1e6
		}
		out = append(out, a)
	}
	return out
}

func sensors() []Sensor {
	out := []Sensor{}
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		chip, _ := os.ReadFile(filepath.Join(d, "name"))
		hw := strings.TrimSpace(string(chip))
		for _, kind := range []string{"temp", "fan", "in", "power"} {
			ins, _ := filepath.Glob(filepath.Join(d, kind+"*_input"))
			for _, in := range ins {
				b, err := os.ReadFile(in)
				if err != nil {
					continue
				}
				v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
				if err != nil {
					continue
				}
				k := kind
				switch kind {
				case "temp":
					v /= 1000
				case "in":
					v /= 1000
					k = "volt"
				case "power":
					v /= 1e6
				}
				label, _ := os.ReadFile(strings.TrimSuffix(in, "_input") + "_label")
				name := strings.TrimSpace(string(label))
				if name == "" {
					name = strings.TrimSuffix(filepath.Base(in), "_input")
				}
				if s := (Sensor{HW: hw, Name: name, Kind: k, Value: v}); !notLive(s) {
					out = append(out, s)
				}
			}
		}
	}
	// Raspberry Pi and other boards
	if len(out) == 0 {
		if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
			v, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			out = append(out, Sensor{HW: "SoC", Name: "CPU", Kind: "temp", Value: v / 1000})
		}
	}
	return out
}

func physDisks() []PhysDisk {
	out := []PhysDisk{}
	if _, err := exec.LookPath("smartctl"); err == nil {
		scan, _ := runCmd(20*time.Second, "smartctl", "--scan", "-j")
		var s struct {
			Devices []struct{ Name string }
		}
		json.Unmarshal([]byte(scan), &s)
		for _, d := range s.Devices {
			js, _ := runCmd(20*time.Second, "smartctl", "-j", "-H", "-A", "-i", d.Name)
			var r struct {
				Model  string                    `json:"model_name"`
				Cap    struct{ Bytes uint64 }    `json:"user_capacity"`
				Status struct{ Passed bool }     `json:"smart_status"`
				Temp   struct{ Current float64 } `json:"temperature"`
				Hours  struct{ Hours float64 }   `json:"power_on_time"`
				Rot    int                       `json:"rotation_rate"`
				NVMe   struct {
					Used float64 `json:"percentage_used"`
				} `json:"nvme_smart_health_information_log"`
			}
			if json.Unmarshal([]byte(js), &r) != nil {
				continue
			}
			p := PhysDisk{Name: d.Name, Model: r.Model, Size: r.Cap.Bytes, Temp: r.Temp.Current, Hours: r.Hours.Hours, Wear: r.NVMe.Used, Health: "healthy"}
			if !r.Status.Passed {
				p.Health = "failing"
			}
			p.Media = map[bool]string{true: "SSD", false: "HDD"}[r.Rot == 0]
			out = append(out, p)
		}
		return out
	}
	js, _ := runCmd(10*time.Second, "lsblk", "-J", "-d", "-b", "-o", "NAME,MODEL,SIZE,ROTA,TYPE")
	var l struct {
		Blockdevices []struct {
			Name, Model, Type string
			Size              json.Number
			Rota              any
		}
	}
	json.Unmarshal([]byte(js), &l)
	for _, d := range l.Blockdevices {
		if d.Type != "disk" {
			continue
		}
		sz, _ := d.Size.Int64()
		out = append(out, PhysDisk{Name: "/dev/" + d.Name, Model: strings.TrimSpace(d.Model), Size: uint64(sz), Health: "unknown", Detail: "Install smartmontools for health data"})
	}
	return out
}

func systemInfo() map[string]any {
	out := map[string]any{"rebootPending": fileExists("/var/run/reboot-required")}
	if o, err := runCmd(5*time.Second, "who"); err == nil {
		users := []string{}
		for _, l := range strings.Split(strings.TrimSpace(o), "\n") {
			if f := strings.Fields(l); len(f) > 0 && !contains(users, f[0]) {
				users = append(users, f[0])
			}
		}
		out["users"] = users
	}
	if bs, _ := filepath.Glob("/sys/class/power_supply/BAT*"); len(bs) > 0 {
		c, _ := os.ReadFile(filepath.Join(bs[0], "capacity"))
		s, _ := os.ReadFile(filepath.Join(bs[0], "status"))
		out["battery"] = map[string]any{"percent": strings.TrimSpace(string(c)), "status": strings.TrimSpace(string(s))}
	}
	return out
}

var (
	uidNamesMu sync.Mutex
	uidNames   = map[string]string{}
)

func procList() []Proc {
	out := []Proc{}
	ents, _ := os.ReadDir("/proc")
	page := uint64(os.Getpagesize())
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		l, r := strings.Index(s, "("), strings.LastIndex(s, ")")
		if l < 0 || r < l {
			continue
		}
		f := strings.Fields(s[r+1:])
		if len(f) < 22 {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		ut, _ := strconv.ParseFloat(f[11], 64)
		st, _ := strconv.ParseFloat(f[12], 64)
		th, _ := strconv.Atoi(f[17])
		nice, _ := strconv.Atoi(f[16])
		rss, _ := strconv.ParseUint(f[21], 10, 64)
		p := Proc{PID: pid, PPID: ppid, Name: s[l+1 : r], Mem: rss * page, CPUSec: (ut + st) / 100, Threads: th, Prio: niceName(nice)}
		if io, err := os.ReadFile("/proc/" + e.Name() + "/io"); err == nil {
			for _, ln := range strings.Split(string(io), "\n") {
				if k, v, ok := strings.Cut(ln, ": "); ok && (k == "read_bytes" || k == "write_bytes") {
					n, _ := strconv.ParseUint(v, 10, 64)
					p.IOBytes += n
				}
			}
		}
		if stt, err := os.ReadFile("/proc/" + e.Name() + "/status"); err == nil {
			for _, ln := range strings.Split(string(stt), "\n") {
				if strings.HasPrefix(ln, "Uid:") {
					if ff := strings.Fields(ln); len(ff) > 1 {
						uidNamesMu.Lock()
						n, ok := uidNames[ff[1]]
						uidNamesMu.Unlock()
						if ok {
							p.User = n
						} else if u, err := user.LookupId(ff[1]); err == nil {
							uidNamesMu.Lock()
							uidNames[ff[1]] = u.Username
							uidNamesMu.Unlock()
							p.User = u.Username
						}
					}
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// parseProcStat extracts starttime (field 22) and state (field 3) from /proc/<pid>/stat.
func parseProcStat(s string) (start, state string, ok bool) {
	r := strings.LastIndex(s, ")")
	if r < 0 {
		return "", "", false
	}
	f := strings.Fields(s[r+1:])
	if len(f) < 20 {
		return "", "", false
	}
	return f[19], f[0], true
}

func killProc(pid int) error {
	if pid <= 0 {
		return errors.New("invalid pid")
	}
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	var origStart string
	var hasStat bool
	if b, err := os.ReadFile(statPath); err == nil {
		origStart, _, hasStat = parseProcStat(string(b))
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	if !hasStat {
		return nil
	}
	go func() {
		time.Sleep(5 * time.Second)
		b, err := os.ReadFile(statPath)
		if err != nil {
			return
		}
		curStart, curState, ok := parseProcStat(string(b))
		if !ok || curStart != origStart || curState == "Z" {
			return
		}
		syscall.Kill(pid, syscall.SIGKILL)
	}()
	return nil
}

func procCmdline(pid int) (string, string, error) {
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return "", "", err
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return "", "", err
	}
	return exe, strings.TrimRight(strings.ReplaceAll(string(b), "\x00", "\x1f"), "\x1f"), nil
}

func startDetached(exe, cmd string) error {
	args := strings.Split(cmd, "\x1f")
	c := exec.Command(exe, args[1:]...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Start()
}

// niceName words a nice value the way the priority picker does; the list only
// marks processes that are not "normal".
func niceName(n int) string {
	switch {
	case n >= 15:
		return "idle"
	case n > 0:
		return "below"
	case n == 0:
		return "normal"
	case n > -10:
		return "above"
	}
	return "high"
}

func setPriority(pid int, level string) error {
	n := map[string]int{"idle": 19, "below": 10, "normal": 0, "above": -5, "high": -10}[level]
	return syscall.Setpriority(syscall.PRIO_PROCESS, pid, n)
}

func listServices() ([]Svc, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil, errors.New("this system has no service manager the app can use")
	}
	o, err := runCmd(15*time.Second, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "--plain", "--no-pager")
	if err != nil {
		return nil, errors.New("the service manager did not answer: " + strings.TrimSpace(o))
	}
	files, _ := runCmd(15*time.Second, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--plain", "--no-pager")
	start := map[string]string{}
	for _, l := range strings.Split(files, "\n") {
		if f := strings.Fields(l); len(f) >= 2 {
			s := f[1]
			switch s {
			case "enabled":
				s = "auto"
			case "disabled":
				s = "manual"
			case "masked":
				s = "disabled"
			}
			start[f[0]] = s
		}
	}
	out := []Svc{}
	for _, l := range strings.Split(o, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		st := f[3]
		if st == "exited" || st == "dead" || st == "failed" {
			st = "stopped"
		}
		out = append(out, Svc{Name: f[0], Display: strings.TrimSuffix(f[0], ".service"), State: st, Start: start[f[0]], Desc: strings.Join(f[4:], " ")})
	}
	return out, nil
}

var linuxNameRe = regexp.MustCompile(`^[A-Za-z0-9@._:-]+$`)

func validLinuxName(name string) bool {
	return linuxNameRe.MatchString(name) && !strings.HasPrefix(name, "-")
}

func serviceAction(name, action, startType string) error {
	if !validLinuxName(name) {
		return errors.New("invalid service name")
	}
	var args []string
	switch action {
	case "start", "stop", "restart":
		args = []string{action, name}
	case "startType":
		switch startType {
		case "auto":
			args = []string{"enable", name}
		case "manual":
			args = []string{"disable", name}
		case "disabled":
			args = []string{"mask", name}
		default:
			return errors.New("unknown start type")
		}
	default:
		return errors.New("unknown action")
	}
	out, err := runCmd(60*time.Second, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func listStartup() []StartupItem             { return []StartupItem{} }
func startupAction(id string, on bool) error { return errors.New("startup apps are a Windows feature") }

func powerAction(a string, warn int, force bool) error {
	if dsmPowerOnly() {
		return app.dsmPower(a)
	}
	var c *exec.Cmd
	min := "+1"
	if force || warn == 0 {
		min = "now"
	}
	switch a {
	case "sleep":
		c = exec.Command("systemctl", "suspend")
	case "hibernate":
		c = exec.Command("systemctl", "hibernate")
	case "shutdown":
		c = exec.Command("shutdown", "-h", min)
	case "restart":
		c = exec.Command("shutdown", "-r", min)
	case "lock":
		c = exec.Command("loginctl", "lock-sessions")
	case "signout":
		c = exec.Command("loginctl", "terminate-seat", "seat0")
	case "displayoff":
		return errors.New("not available on this system")
	default:
		return errors.New("unknown action")
	}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func cancelPower() { exec.Command("shutdown", "-c").Run() }

func wolReadiness() WolReport {
	r := WolReport{FastStartup: "n/a", WakeTimers: "n/a", Firmware: "Check the firmware (BIOS) wake setting manually."}
	// 0.8.9: Raspberry Pi OS has no ethtool by default. Without it every adapter read as
	// "unknown", which counted as ready; now it says so and offers to install it.
	haveEthtool := lookPath("ethtool")
	cannot := false // a wired adapter without magic-packet wake (a Raspberry Pi's own Ethernet)
	for _, n := range localNets() {
		ad := WolAdapter{Name: n.Name, MAC: n.MAC, Up: true, Magic: "unknown", AllowWak: "unknown"}
		_, err := os.Stat("/sys/class/net/" + n.Name + "/wireless")
		ad.Wired = err != nil
		if !haveEthtool {
			r.Adapters = append(r.Adapters, ad)
			continue
		}
		if o, err := runCmd(5*time.Second, "ethtool", n.Name); err == nil {
			for _, l := range strings.Split(o, "\n") {
				l = strings.TrimSpace(l)
				if strings.HasPrefix(l, "Supports Wake-on:") && !strings.Contains(l[len("Supports Wake-on:"):], "g") {
					ad.Magic, ad.AllowWak = "off", "off"
					if ad.Wired {
						cannot = true
					}
				} else if strings.HasPrefix(l, "Wake-on:") && ad.Magic == "unknown" {
					if strings.Contains(l, "g") {
						ad.Magic, ad.AllowWak = "on", "on"
					} else {
						ad.Magic = "off"
					}
				}
			}
		}
		r.Adapters = append(r.Adapters, ad)
	}
	finishWolReport(&r)
	for i, c := range r.Checks {
		if c.Name != "Adapter wakes on magic packet" {
			continue
		}
		switch {
		case !haveEthtool:
			r.Checks[i] = WolCheck{Name: "ethtool", State: "blocks", Text: "ethtool is not installed, so the adapter's wake setting can't be read or turned on. Fix installs it (or Deployment › Other programs).", Fix: "ethtool"}
			r.Summary, r.Why = "unknown", "ethtool is not installed, so the wake setting is unknown."
		case cannot && c.State == "blocks":
			r.Checks[i] = WolCheck{Name: c.Name, State: "warn", Text: "This network adapter cannot wake the device from off. A Raspberry Pi's built-in Ethernet has no Wake-on-LAN; the Pi can still wake other devices."}
			r.Why = "The network adapter cannot wake this device."
		}
	}
	return r
}

func applyWakeTimers(allow bool) error { return nil }

func wolFix(what string) error {
	if what == "ethtool" {
		if !aptReady() {
			return errors.New("install ethtool by hand: sudo apt install ethtool")
		}
		_, err := aptInstall("ethtool", "ethtool")
		return err
	}
	if what != "adapter" {
		return errors.New("nothing to fix on this system")
	}
	for _, n := range localNets() {
		runCmd(5*time.Second, "ethtool", "-s", n.Name, "wol", "g")
	}
	return nil
}

func wolDiag() WolDiagReport {
	rep := WolDiagReport{
		Readiness: wolReadiness(),
		Bios: WolBiosInfo{
			FastStartup: "n/a",
			Note:        "BIOS/UEFI setup toggles (such as Power on by PCI-E or ErP) are not exposed to Linux; check firmware setup if wake from off fails.",
		},
	}
	readTrim := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	rep.Bios.Manufacturer = readTrim("/sys/class/dmi/id/bios_vendor")
	rep.Bios.Version = readTrim("/sys/class/dmi/id/bios_version")
	rep.Bios.ReleaseDate = readTrim("/sys/class/dmi/id/bios_date")
	rep.Bios.Board = strings.TrimSpace(readTrim("/sys/class/dmi/id/board_vendor") + " " + readTrim("/sys/class/dmi/id/board_name"))
	if st := readTrim("/sys/power/state"); st != "" {
		rep.Bios.SleepStates = strings.Fields(st)
	}
	haveEthtool := lookPath("ethtool")
	for _, n := range localNets() {
		_, werr := os.Stat("/sys/class/net/" + n.Name + "/wireless")
		hw := WolNicHw{
			Name:      n.Name,
			MAC:       n.MAC,
			Wired:     werr != nil,
			AllowWake: "unknown",
		}
		if haveEthtool {
			if o, err := runCmd(5*time.Second, "ethtool", n.Name); err == nil {
				for _, l := range strings.Split(o, "\n") {
					tr := strings.TrimSpace(l)
					if idx := strings.Index(tr, ":"); idx > 0 {
						k := strings.TrimSpace(tr[:idx])
						v := strings.TrimSpace(tr[idx+1:])
						switch k {
						case "Supports Wake-on", "Wake-on", "Link detected", "Speed":
							hw.Flags = append(hw.Flags, WolFlag{Name: k, Value: v})
						}
						if k == "Wake-on" {
							if strings.Contains(v, "g") {
								hw.AllowWake = "on"
								hw.MagicPacket = "Enabled"
							} else {
								hw.AllowWake = "off"
								hw.MagicPacket = "Disabled"
							}
						}
						if k == "Speed" {
							hw.LinkSpeed = v
						}
					}
				}
			}
		}
		rep.Hardware = append(rep.Hardware, hw)
	}
	if o, err := runCmd(5*time.Second, "systemctl", "list-timers", "--all", "--no-legend", "--no-pager"); err == nil {
		for _, l := range strings.Split(o, "\n") {
			fields := strings.Fields(l)
			if len(fields) == 0 {
				continue
			}
			unit := ""
			for _, f := range fields {
				if strings.HasSuffix(f, ".timer") {
					unit = f
					break
				}
			}
			if unit == "" {
				continue
			}
			if sh, err := runCmd(3*time.Second, "systemctl", "show", unit, "-p", "WakeSystem", "-p", "Description", "-p", "ActiveState", "-p", "UnitFileState"); err == nil {
				kv := map[string]string{}
				for _, sl := range strings.Split(sh, "\n") {
					if i := strings.Index(sl, "="); i > 0 {
						kv[sl[:i]] = strings.TrimSpace(sl[i+1:])
					}
				}
				if kv["WakeSystem"] == "yes" {
					rep.WakeSources = append(rep.WakeSources, WolWakeSource{
						ID:          "timer:" + unit,
						Kind:        "timer",
						Name:        unit,
						State:       kv["ActiveState"] + " (" + kv["UnitFileState"] + ")",
						CanWake:     true,
						CanDisable:  true,
						Description: kv["Description"],
					})
				}
			}
		}
	}
	return rep
}

func disableWakeSource(id, kind, mode string) error {
	unit := strings.TrimPrefix(id, "timer:")
	if unit == "" || !strings.HasSuffix(unit, ".timer") {
		return errors.New("invalid timer unit")
	}
	for _, r := range unit {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '@') {
			return errors.New("invalid timer unit name")
		}
	}
	_, err := runCmd(10*time.Second, "systemctl", "disable", "--now", unit)
	return err
}

var (
	inhibitMu sync.Mutex
	inhibit   *exec.Cmd
)

func keepAwake(on bool) {
	inhibitMu.Lock()
	defer inhibitMu.Unlock()
	if on && inhibit == nil {
		if _, err := exec.LookPath("systemd-inhibit"); err == nil {
			cmd := exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=Action Tunnel", "--why=Transfer running", "sleep", "infinity")
			if cmd.Start() == nil {
				inhibit = cmd
			}
		}
	} else if !on && inhibit != nil {
		if inhibit.Process != nil {
			inhibit.Process.Kill()
		}
		inhibit.Wait()
		inhibit = nil
	}
}

func pingArgs(n int) []string { return []string{"-c", strconv.Itoa(n), "-W", "2"} }

func traceCmd(host string) (string, []string) {
	if _, err := exec.LookPath("traceroute"); err == nil {
		return "traceroute", []string{"-n", "-w", "1", "-m", "20", host}
	}
	return "tracepath", []string{"-n", host}
}

func installService(exe, dataDir string, port int) error {
	unit := fmt.Sprintf("[Unit]\nDescription=Action Tunnel\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nExecStart=%s -data %s\nRestart=always\nRestartSec=5\n\n[Install]\nWantedBy=multi-user.target\n", exe, dataDir) // no -port: it would override the port saved in Settings on every start
	if err := os.WriteFile("/etc/systemd/system/actiontunnel.service", []byte(unit), 0o644); err != nil {
		return err
	}
	exec.Command("systemctl", "daemon-reload").Run()
	return exec.Command("systemctl", "enable", "--now", "actiontunnel.service").Run()
}

func uninstallService() error {
	exec.Command("systemctl", "disable", "--now", "actiontunnel.service").Run()
	return os.Remove("/etc/systemd/system/actiontunnel.service")
}

// runMaybeService: systemd and DSM stop the service with SIGTERM. The stop channel lets
// the node save its jobs, history and open sessions first (a package upgrade then
// keeps everyone signed in).
func runMaybeService(f func(stop chan struct{})) {
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sig
		if systemStopping() {
			setStopWhy("shutdown")
		}
		close(stop)
	}()
	// SIGUSR1: the system-sleep hook says the machine is about to sleep (0.7.4)
	usr := make(chan os.Signal, 1)
	signal.Notify(usr, syscall.SIGUSR1)
	go func() {
		for range usr {
			signalDepart("sleep")
		}
	}()
	f(stop)
}

func restartSelf() {
	exe := installedExe() // the new program, not the old one renamed by the update
	syscall.Exec(exe, os.Args, os.Environ())
	os.Exit(1)
}

func rootDirs() []string {
	out := []string{"/"}
	for _, g := range []string{"/volume*", "/mnt/*", "/media/*", "/srv", "/home"} {
		m, _ := filepath.Glob(g)
		out = append(out, m...)
	}
	return out
}

func eventLog(hours int, level, q string, limit int) ([]map[string]any, error) {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return nil, errors.New("no system journal on this device")
	}
	p := map[string]string{"critical": "2", "error": "3", "warning": "4"}[level]
	if p == "" {
		p = "4"
	}
	o, err := runCmd(20*time.Second, "journalctl", "-p", p, "--since", fmt.Sprintf("-%dh", hours), "-o", "json", "-n", strconv.Itoa(limit*3), "--no-pager")
	if err != nil && o == "" {
		return nil, err
	}
	out := []map[string]any{}
	lv := map[string]string{"0": "Critical", "1": "Critical", "2": "Critical", "3": "Error", "4": "Warning"}
	for _, l := range strings.Split(o, "\n") {
		var e map[string]any
		if json.Unmarshal([]byte(l), &e) != nil {
			continue
		}
		msg, _ := e["MESSAGE"].(string)
		if q != "" && !strings.Contains(strings.ToLower(msg), strings.ToLower(q)) {
			continue
		}
		ts, _ := strconv.ParseInt(fmt.Sprint(e["__REALTIME_TIMESTAMP"]), 10, 64)
		out = append(out, map[string]any{"time": ts / 1e6, "level": lv[fmt.Sprint(e["PRIORITY"])], "source": e["SYSLOG_IDENTIFIER"], "id": 0, "message": msg, "log": "journal"})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func updateStatus() map[string]any {
	out := map[string]any{"rebootRequired": fileExists("/var/run/reboot-required")}
	if o, err := runCmd(60*time.Second, "apt", "list", "--upgradable"); err == nil {
		titles := []string{}
		for _, l := range strings.Split(o, "\n") {
			if strings.Contains(l, "upgradable") {
				titles = append(titles, strings.SplitN(l, "/", 2)[0])
			}
		}
		out["pending"] = len(titles)
		out["titles"] = titles
	}
	if osName() == "synology" {
		out["note"] = "DSM updates are managed in DSM Control Panel > Update & Restore."
	}
	return out
}

func connections() []map[string]any {
	o, err := runCmd(10*time.Second, "ss", "-tunapH")
	if err != nil {
		return nil
	}
	out := []map[string]any{}
	for _, l := range strings.Split(o, "\n") {
		f := strings.Fields(l)
		if len(f) < 6 {
			continue
		}
		proc := ""
		if len(f) > 6 {
			proc = f[6]
			if i := strings.Index(proc, "((\""); i >= 0 {
				proc = strings.SplitN(proc[i+3:], "\"", 2)[0]
			}
		}
		out = append(out, map[string]any{"proto": f[0], "state": f[1], "local": f[4], "remote": f[5], "process": proc})
	}
	return out
}

func adapterDetails() any {
	o, err := runCmd(5*time.Second, "ip", "-j", "addr")
	if err != nil {
		return localNets()
	}
	var v any
	json.Unmarshal([]byte(o), &v)
	return v
}

func adapterAction(name, action string) error {
	if action != "flushdns" && !validLinuxName(name) {
		return errors.New("invalid adapter name")
	}
	var err error
	switch action {
	case "renew":
		if _, e := exec.LookPath("dhclient"); e == nil {
			_, err = runCmd(30*time.Second, "dhclient", "-r", name)
			_, err = runCmd(30*time.Second, "dhclient", name)
		} else {
			_, err = runCmd(30*time.Second, "networkctl", "renew", name)
		}
	case "flushdns":
		_, err = runCmd(10*time.Second, "resolvectl", "flush-caches")
	case "disable":
		_, err = runCmd(10*time.Second, "ip", "link", "set", name, "down")
	case "enable":
		_, err = runCmd(10*time.Second, "ip", "link", "set", name, "up")
	default:
		return errors.New("unknown action")
	}
	return err
}

func smbShares() map[string]any {
	return map[string]any{"shares": []any{}, "sessions": []any{}, "files": []any{}, "note": "Share details are shown for Windows PCs."}
}

func runScript(shell, body string, env map[string]string, timeout time.Duration) (string, error) {
	sh := "/bin/sh"
	if shell == "bash" {
		sh = "/bin/bash"
	}
	c := exec.Command(sh, "-c", body)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Env = os.Environ()
	for k, v := range env {
		c.Env = append(c.Env, k+"="+v)
	}
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		return "", err
	}
	done := make(chan struct{})
	var err error
	go func() { err = c.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		if c.Process != nil {
			syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
		<-done
		return out.String(), errors.New("the script ran too long and was stopped")
	}
	return out.String(), err
}

func setWakeTimer(id string, at time.Time) error {
	return errors.New("wake timers are a Windows feature")
}
func clearWakeTimer(id string) {}

func arpTable() map[string]string {
	out := map[string]string{}
	b, _ := os.ReadFile("/proc/net/arp")
	for _, l := range strings.Split(string(b), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) >= 4 && f[3] != "00:00:00:00:00:00" {
			out[f[0]] = strings.ToLower(f[3])
		}
	}
	return out
}

func defaultGateway() string {
	b, _ := os.ReadFile("/proc/net/route")
	for _, l := range strings.Split(string(b), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) > 2 && f[1] == "00000000" {
			v, _ := strconv.ParseUint(f[2], 16, 32)
			return fmt.Sprintf("%d.%d.%d.%d", byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
		}
	}
	return ""
}

func secureDataDir(dir string) { os.Chmod(dir, 0o700) }

func helperSession(r *http.Request) (int, error) { return 0, nil }
func activeSession() int                         { return 0 }
func showMessage(title, text string)             { fmt.Println(text) }
func attachConsole()                             {}
func setClipboard(text string) bool              { return false }

func pawnIOState() string       { return "" } // sensors come from the kernel; no driver to install
func netProfileWarning() string { return "" }

func firewallAtStart(a *App) {}

// publishFingerprint (0.8.8): the desktop app (actiontunnel-desktop) pins this service's
// certificate. Only root can write /run/actiontunnel, and every user can read it, so a
// program that grabs the port while the service restarts is refused, as on Windows.
func publishFingerprint(fp string) {
	if os.Geteuid() != 0 || os.Getenv("SYNOPKG_PKGVAR") != "" {
		return
	}
	dir := "/run/actiontunnel"
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	os.Chmod(dir, 0o755)
	tmp := filepath.Join(dir, ".cert-fingerprint")
	if os.WriteFile(tmp, []byte(fp+"\n"), 0o644) == nil {
		os.Rename(tmp, filepath.Join(dir, "cert-fingerprint"))
	}
}

// osRoutes (0.9.10): the IPv4 routes through a gateway, from /proc/net/route (routes.go keeps
// the static ones to other home networks).
func osRoutes() []RouteInfo {
	b, _ := os.ReadFile("/proc/net/route")
	return parseProcRoutes(string(b))
}
