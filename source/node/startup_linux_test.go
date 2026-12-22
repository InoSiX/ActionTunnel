package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxStartup(t *testing.T) {
	root := t.TempDir()
	startRoot = root
	defer func() { startRoot = "" }()
	put := func(p, text string) {
		p = root + p
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("/etc/passwd", "pi:x:1000:1000::/home/pi:/bin/bash\n")
	put("/etc/xdg/autostart/pwrkey.desktop", "[Desktop Entry]\nName=Power key\nExec=pwrkey\n")
	put("/home/pi/.config/autostart/kiosk.desktop", "[Desktop Entry]\nName=Kiosk\nExec=chromium --kiosk\n")
	put("/home/pi/.config/labwc/autostart", "kiosk-helper &\nif true; then\n")
	put("/var/spool/cron/crontabs/pi", "# c\n@reboot /home/pi/bot.py --x\n0 * * * * true\n")
	put("/etc/rc.local", "#!/bin/sh -e\n/opt/thing start\nexit 0\n")
	put("/secret", "@reboot secret\n")
	os.Symlink(root+"/secret", root+"/home/pi/.config/autostart/evil.desktop")

	find := func(name string) StartupItem {
		for _, i := range append(desktopStartup(), fileStartup()...) {
			if i.Name == name {
				return i
			}
		}
		t.Fatalf("no entry %q", name)
		return StartupItem{}
	}
	if !find("Power key").OS || find("Kiosk").OS || find("kiosk-helper").Locked || !find("thing").Locked {
		t.Fatal("wrong OS or locked marks")
	}
	if n := len(desktopStartup()); n != 2 {
		t.Fatalf("a linked entry was read: %d entries", n)
	}
	for _, name := range []string{"Kiosk", "bot.py"} {
		for _, on := range []bool{false, true} {
			it := find(name)
			var err error
			if it.Source == "Desktop autostart" {
				err = setDesktop(it.ID[len("desktop|"):], on)
			} else {
				err = setLine(root+"/var/spool/cron/crontabs/pi", it.ID, on)
			}
			if err != nil || find(name).Enabled != on {
				t.Fatalf("%s on=%v: %v", name, on, err)
			}
		}
	}
	got := parseUnits("Id=ssh.service\nFragmentPath=/lib/systemd/system/ssh.service\nExecStart={ path=/usr/sbin/sshd ; argv[]=/usr/sbin/sshd -D ; x }\n\nId=mybot.service\nFragmentPath=/etc/systemd/system/mybot.service\nDescription=My bot\n",
		map[string]bool{"ssh.service": true, "mybot.service": false})
	if len(got) != 2 || !got[0].OS || got[0].Command != "/usr/sbin/sshd -D" || got[1].OS || got[1].Enabled || got[1].Command != "My bot" {
		t.Fatalf("units: %+v", got)
	}
}
