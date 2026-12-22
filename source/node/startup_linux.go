package main

// What starts by itself on a Raspberry Pi or other Linux device: enabled systemd services,
// desktop autostart entries, the desktop session's autostart files, crontab @reboot lines and
// /etc/rc.local. Entries the operating system ships are marked OS and hidden until asked for.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	startRoot = "" // tests point this at a made-up file system
	// offMark is put in front of a crontab or autostart line that was switched off
	offMark = "#atoff "
)

func startupOSName() string {
	if isDSM() {
		return "DSM"
	}
	if isRaspberryPi() {
		return "Raspberry Pi OS"
	}
	return "Linux"
}

// startupServices: services are already part of listStartup on Linux.
func startupServices() []StartupItem { return nil }

// services and desktop entries that come with Raspberry Pi OS and the Debian under it
var osUnitRe = regexp.MustCompile(`^(systemd-|dbus|user@|user-runtime-dir@|getty@|serial-getty@|autovt@|console-|keyboard-|kmod|udev|networking|NetworkManager|ModemManager|wpa_supplicant|dhcpcd|ifupdown|ifup@|netplan|cloud-|avahi-|bluetooth|hciuart|bthelper@|brcm|cron\.|anacron|atd\.|rsyslog|syslog|ssh\.|sshd|sshswitch|regenerate_ssh|triggerhappy|cups|colord|polkit|packagekit|upower|udisks2|accounts-daemon|rtkit|switcheroo|power-profiles|thermald|fwupd|alsa-|pipewire|wireplumber|pulseaudio|lightdm|display-manager|greetd|gdm|plymouth|apparmor|e2scrub|fstrim|fake-hwclock|hwclock|raspi|rpi-|rpi\.|rp1-|glamor-test|wayvnc-control|userconf|userconfig|dphys-swapfile|zramswap|systemd-zram|nfs-|rpcbind|rsync|wayland-|x11-|apt-|dpkg-|man-db|logrotate|emergency|rescue|sudo|procps|paxctld|smartcard|pcscd|eeprom)`)

var osDesktopRe = regexp.MustCompile(`^(pw|pi-|piwiz|rp-|rpi|raspi|lx|pcmanfm|xcompmgr|squeekboard|wf-|labwc|wayvnc|kanshi|at-spi|orca|pulseaudio|pipewire|polkit|polkit-|gnome-|org\.gnome|org\.freedesktop|xdg-|xfce|user-dirs|im-launch|print-applet|geoclue|blueman|nm-applet|update-notifier|cups|gtk|glib|light-locker|xscreensaver|unclutter|spice-vdagent|xiccd|eeprom|cert|ssh-|sshpwd|autotouch|ptbatt|ezsudopwd|magpi)`)

func osUnit(name, fragment string) bool {
	if isDSM() {
		return !strings.HasPrefix(name, "pkg")
	}
	// a unit someone wrote or installed by hand lives in /etc/systemd/system
	if strings.HasPrefix(fragment, "/etc/systemd/system/") {
		return false
	}
	return osUnitRe.MatchString(name)
}

func unitStartup() []StartupItem {
	files, err := runCmd(15*time.Second, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--plain", "--no-pager")
	if err != nil {
		return nil
	}
	on := map[string]bool{}
	names := []string{}
	for _, l := range strings.Split(files, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || strings.Contains(f[0], "@.") || !validLinuxName(f[0]) {
			continue
		}
		if f[1] == "enabled" || f[1] == "enabled-runtime" || f[1] == "disabled" {
			on[f[0]] = f[1] != "disabled"
			names = append(names, f[0])
		}
	}
	if len(names) == 0 {
		return nil
	}
	show, _ := runCmd(30*time.Second, "systemctl", append([]string{"show", "--property=Id,FragmentPath,Description,ExecStart", "--no-pager", "--"}, names...)...)
	return parseUnits(show, on)
}

func parseUnits(show string, on map[string]bool) []StartupItem {
	out := []StartupItem{}
	for _, block := range strings.Split(show, "\n\n") {
		p := map[string]string{}
		for _, l := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				p[k] = v
			}
		}
		id := p["Id"]
		enabled, known := on[id]
		if !known {
			continue
		}
		name := strings.TrimSuffix(id, ".service")
		cmd := p["Description"]
		if _, after, ok := strings.Cut(p["ExecStart"], "argv[]="); ok {
			argv, _, _ := strings.Cut(after, " ;")
			cmd = argv
		}
		out = append(out, StartupItem{ID: "unit|" + id, Name: name, Command: cmd, Source: "Service", Scope: "All users",
			Enabled: enabled, OS: osUnit(id, p["FragmentPath"]), Locked: name == "actiontunnel"})
	}
	return out
}

type homeDir struct{ user, dir string }

func loginHomes() []homeDir {
	b, _ := os.ReadFile(startRoot + "/etc/passwd")
	out := []homeDir{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, ":")
		if len(f) < 7 || strings.HasSuffix(f[6], "nologin") || strings.HasSuffix(f[6], "false") || f[5] == "/" {
			continue
		}
		if st, err := os.Stat(startRoot + f[5]); err == nil && st.IsDir() {
			out = append(out, homeDir{f[0], startRoot + f[5]})
		}
	}
	return out
}

// noLinks refuses a file in someone's home folder that is reached through a link: the app
// runs as root, and a link could point it at a file the user may not read or change.
func noLinks(home, path string) bool {
	h, err := filepath.EvalSymlinks(home)
	if err != nil {
		return false
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(home, path)
	return err == nil && p == filepath.Join(h, rel)
}

func readSmall(path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return "", false
	}
	b, err := os.ReadFile(path)
	return string(b), err == nil
}

func desktopKeys(text string) map[string]string {
	out := map[string]string{}
	in := false
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "[Desktop Entry]"
			continue
		}
		if k, v, ok := strings.Cut(l, "="); in && ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func desktopStartup() []StartupItem {
	found := map[string]StartupItem{}
	system := map[string]map[string]string{}
	add := func(path, scope string) {
		text, ok := readSmall(path)
		if !ok {
			return
		}
		base := filepath.Base(path)
		k := desktopKeys(text)
		if scope == "All users" {
			system[base] = k
		}
		name, cmd := k["Name"], k["Exec"]
		if name == "" {
			name = system[base]["Name"]
		}
		if cmd == "" {
			cmd = system[base]["Exec"]
		}
		if name == "" {
			name = strings.TrimSuffix(base, ".desktop")
		}
		_, shipped := system[base]
		it := StartupItem{ID: "desktop|" + path, Name: name, Command: cmd, Source: "Desktop autostart", Scope: scope,
			Enabled: k["Hidden"] != "true" && k["X-GNOME-Autostart-enabled"] != "false",
			OS:      shipped && osDesktopRe.MatchString(base)}
		// a user's file of the same name takes the place of the system one, for that user
		key := base
		if scope != "All users" {
			if shipped {
				it.Name += " (" + scope + ")"
			}
			key = scope + "/" + base
		}
		found[key] = it
	}
	sys, _ := filepath.Glob(startRoot + "/etc/xdg/autostart/*.desktop")
	for _, p := range sys {
		add(p, "All users")
	}
	for _, h := range loginHomes() {
		l, _ := filepath.Glob(h.dir + "/.config/autostart/*.desktop")
		for _, p := range l {
			if noLinks(h.dir, p) {
				add(p, h.user)
			}
		}
	}
	out := []StartupItem{}
	for _, it := range found {
		out = append(out, it)
	}
	return out
}

func lineID(path, line string) string {
	h := sha256.Sum256([]byte(line))
	return "line|" + path + "|" + hex.EncodeToString(h[:8])
}

// lineStartup reads one file of commands; pick says whether a line is an entry and gives its
// command and whether commenting it out is safe.
func lineStartup(path, source, scope string, os_ bool, pick func(string) (cmd string, locked, ok bool)) []StartupItem {
	text, ok := readSmall(path)
	if !ok {
		return nil
	}
	out := []StartupItem{}
	for _, l := range strings.Split(text, "\n") {
		line, off := strings.CutPrefix(strings.TrimSpace(l), offMark)
		cmd, locked, ok := pick(line)
		if !ok {
			continue
		}
		name := cmd
		if f := strings.Fields(strings.TrimPrefix(cmd, "@")); len(f) > 0 {
			name = filepath.Base(f[0])
		}
		out = append(out, StartupItem{ID: lineID(path, line), Name: name, Command: cmd, Source: source, Scope: scope, Enabled: !off, OS: os_, Locked: locked})
	}
	return out
}

// cronPick takes "@reboot command" lines; system crontabs name the user before the command.
func cronPick(userField bool) func(string) (string, bool, bool) {
	return func(l string) (string, bool, bool) {
		f := strings.Fields(l)
		skip := 1
		if userField {
			skip = 2
		}
		if len(f) <= skip || f[0] != "@reboot" {
			return "", false, false
		}
		rest := l
		for _, w := range f[:skip] {
			rest = strings.TrimSpace(strings.TrimPrefix(rest, w))
		}
		return rest, false, true
	}
}

func sessionPick(l string) (string, bool, bool) {
	if l == "" || strings.HasPrefix(l, "#") {
		return "", false, false
	}
	// only a line that stands alone can be commented out without breaking the script
	alone := strings.HasPrefix(l, "@") || (strings.HasSuffix(l, "&") && !strings.HasSuffix(l, "&&"))
	return l, !alone, true
}

var shellWords = regexp.MustCompile(`^(#|exit\b|if\b|then\b|else\b|elif\b|fi\b|for\b|while\b|do\b|done\b|case\b|esac\b|set\b|[{}]|[A-Za-z_][A-Za-z0-9_]*=|printf\b|echo\b|_IP=)`)

func rcPick(l string) (string, bool, bool) {
	if l == "" || shellWords.MatchString(l) {
		return "", false, false
	}
	return l, true, true // rc.local is a script: shown, edited by hand
}

var sessionFiles = []string{"labwc/autostart", "lxsession/LXDE-pi/autostart", "lxsession/rpd-x/autostart"}

func fileStartup() []StartupItem {
	out := lineStartup(startRoot+"/etc/crontab", "Crontab @reboot", "All users", false, cronPick(true))
	d, _ := filepath.Glob(startRoot + "/etc/cron.d/*")
	for _, p := range d {
		out = append(out, lineStartup(p, "Crontab @reboot", "All users", false, cronPick(true))...)
	}
	d, _ = filepath.Glob(startRoot + "/var/spool/cron/crontabs/*")
	for _, p := range d {
		out = append(out, lineStartup(p, "Crontab @reboot", filepath.Base(p), false, cronPick(false))...)
	}
	out = append(out, lineStartup(startRoot+"/etc/rc.local", "rc.local", "All users", false, rcPick)...)
	for _, s := range sessionFiles {
		out = append(out, lineStartup(startRoot+"/etc/xdg/"+s, "Desktop session", "All users", true, sessionPick)...)
		for _, h := range loginHomes() {
			if p := h.dir + "/.config/" + s; noLinks(h.dir, p) {
				out = append(out, lineStartup(p, "Desktop session", h.user, false, sessionPick)...)
			}
		}
	}
	return out
}

func listStartup() []StartupItem {
	out := append(unitStartup(), desktopStartup()...)
	return append(out, fileStartup()...)
}

// startupAction only acts on an entry that is in the list right now, so the id cannot name
// any other file or unit.
func startupAction(id string, enable bool) error {
	l := listStartup()
	i := slices.IndexFunc(l, func(i StartupItem) bool { return i.ID == id })
	if i < 0 {
		return errors.New("that startup entry is no longer there")
	}
	if l[i].Locked {
		return errors.New("this entry cannot be switched here")
	}
	kind, rest, _ := strings.Cut(id, "|")
	switch kind {
	case "unit":
		t := "manual"
		if enable {
			t = "auto"
		}
		return serviceAction(rest, "startType", t)
	case "desktop":
		return setDesktop(rest, enable)
	case "line":
		path, _, _ := strings.Cut(rest, "|")
		return setLine(path, id, enable)
	}
	return errors.New("bad id")
}

// setDesktop writes the standard Hidden= mark into a desktop entry.
func setDesktop(path string, enable bool) error {
	text, ok := readSmall(path)
	if !ok {
		return errors.New("cannot read " + path)
	}
	out := []string{}
	for _, l := range strings.Split(text, "\n") {
		k, _, _ := strings.Cut(l, "=")
		if k = strings.TrimSpace(k); k == "Hidden" || k == "X-GNOME-Autostart-enabled" {
			continue
		}
		out = append(out, l)
		if !enable && strings.TrimSpace(l) == "[Desktop Entry]" {
			out = append(out, "Hidden=true")
		}
	}
	// writing in place keeps the file's owner and permissions
	return os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644)
}

func setLine(path, id string, enable bool) error {
	text, ok := readSmall(path)
	if !ok {
		return errors.New("cannot read " + path)
	}
	lines := strings.Split(text, "\n")
	for n, l := range lines {
		line, off := strings.CutPrefix(strings.TrimSpace(l), offMark)
		if lineID(path, line) != id || off != enable {
			continue
		}
		lines[n] = line
		if !enable {
			lines[n] = offMark + line
		}
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}
