//go:build linux

package main

// 0.8.8: remote desktop on a Raspberry Pi or Linux PC, set up from another device: turn on
// the Pi's own VNC server (wayvnc / RealVNC, the same switch as raspi-config), and install,
// turn on and sign in Raspberry Pi Connect (screen sharing and shell through
// connect.raspberrypi.com, for when Action Tunnel's own connection is not at hand).

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var vncJob struct {
	sync.Mutex
	Action  string `json:"action"`
	State   string `json:"state"` // "", running, done, error
	Message string `json:"message"`
	URL     string `json:"url,omitempty"` // Pi Connect sign-in page
}

func (a *App) hVNCSetupGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	vncJob.Lock()
	defer vncJob.Unlock()
	writeJSON(w, 200, map[string]any{"action": vncJob.Action, "state": vncJob.State, "message": vncJob.Message, "url": vncJob.URL, "vnc": detectVNC(), "pi": isRaspberryPi()})
}

func (a *App) hVNCSetup(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Action string }
	if !readJSON(w, r, &in) {
		return
	}
	if osName() == "synology" {
		fail(w, 400, "not on a NAS")
		return
	}
	switch in.Action {
	case "vnc-on":
		if !fileExists("/usr/bin/raspi-config") {
			fail(w, 400, "This is not Raspberry Pi OS. Install a VNC server (x11vnc, or wayvnc under Wayland) on it instead.")
			return
		}
	case "piconnect-install", "piconnect-on", "piconnect-signin":
		if !isRaspberryPi() {
			fail(w, 400, "Raspberry Pi Connect runs on Raspberry Pi OS only.")
			return
		}
	default:
		fail(w, 400, "unknown action")
		return
	}
	vncJob.Lock()
	if vncJob.State == "running" {
		vncJob.Unlock()
		fail(w, 409, "Still busy with the last step ("+vncJob.Action+"). Wait for it to finish.")
		return
	}
	vncJob.Action, vncJob.State, vncJob.Message, vncJob.URL = in.Action, "running", "", ""
	vncJob.Unlock()
	go a.auditLog(c, "remote."+in.Action, "", true)
	go func() {
		msg, url, err := vncSetupRun(in.Action)
		vncJob.Lock()
		vncJob.State, vncJob.Message, vncJob.URL = "done", msg, url
		if err != nil {
			vncJob.State, vncJob.Message = "error", err.Error()
		}
		vncJob.Unlock()
		vncCache.Lock()
		vncCache.at = time.Time{} // look again at the next report
		vncCache.Unlock()
	}()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func vncSetupRun(action string) (msg, url string, err error) {
	switch action {
	case "vnc-on":
		if out, err := runCmd(2*time.Minute, "raspi-config", "nonint", "do_vnc", "0"); err != nil {
			return "", "", errors.New("raspi-config could not turn VNC on: " + tailText(out))
		}
		return "VNC is on. Connect with VNC: Raspberry Pi OS asks for the Pi user's name and password.", "", nil
	case "piconnect-install":
		if out, err := runCmd(10*time.Minute, "sh", "-c", "apt-get update -q >/dev/null 2>&1; DEBIAN_FRONTEND=noninteractive apt-get install -y -q rpi-connect"); err != nil {
			return "", "", errors.New("apt-get could not install rpi-connect: " + tailText(out))
		}
		if out, err := asDesktopUser(time.Minute, "rpi-connect", "on"); err != nil {
			return "Raspberry Pi Connect is installed. It starts once someone signs in to the Pi's desktop (" + tailText(out) + ").", "", nil
		}
		return "Raspberry Pi Connect is installed and on. Sign it in to your Raspberry Pi ID next.", "", nil
	case "piconnect-on":
		if out, err := asDesktopUser(time.Minute, "rpi-connect", "on"); err != nil {
			return "", "", errors.New("rpi-connect on: " + tailText(out))
		}
		asDesktopUser(30*time.Second, "rpi-connect", "vnc", "on")
		return "Raspberry Pi Connect is on.", "", nil
	case "piconnect-signin":
		return piConnectSignin()
	}
	return "", "", errors.New("unknown action")
}

var verifyRe = regexp.MustCompile(`https://connect\.raspberrypi\.com/\S+`)

// piConnectSignin starts "rpi-connect signin" as the desktop user and hands back the page
// it prints; the command keeps waiting (up to 10 minutes) until that page is completed.
func piConnectSignin() (string, string, error) {
	asDesktopUser(time.Minute, "rpi-connect", "on")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	cmd, err := desktopUserCmd(ctx, "rpi-connect", "signin")
	if err != nil {
		cancel()
		return "", "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return "", "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		cancel()
		return "", "", errors.New("rpi-connect signin: " + err.Error())
	}
	found := make(chan string, 1)
	var seen strings.Builder
	go func() {
		sc := bufio.NewScanner(out)
		sent := false
		for sc.Scan() {
			l := sc.Text()
			if seen.Len() < 2000 {
				seen.WriteString(l + "\n")
			}
			if u := verifyRe.FindString(l); u != "" && !sent {
				found <- strings.TrimRight(u, ".,)")
				sent = true
			}
		}
		if !sent {
			close(found)
		}
		cmd.Wait()
		cancel()
	}()
	select {
	case u, ok := <-found:
		if ok {
			return "Open the page, sign in with your Raspberry Pi ID and confirm. Then the Pi appears at connect.raspberrypi.com.", u, nil
		}
		s := seen.String()
		if strings.Contains(strings.ToLower(s), "already signed in") {
			return "Raspberry Pi Connect is already signed in.", "", nil
		}
		return "", "", errors.New("rpi-connect signin: " + tailText(s))
	case <-time.After(30 * time.Second):
		return "", "", errors.New("rpi-connect signin printed no sign-in page within 30 seconds")
	}
}

// desktopUser: the person signed in to the Pi's desktop (the owner of a Wayland or X session
// under /run/user), else the first ordinary account (uid 1000).
func desktopUser() (*user.User, error) {
	ents, _ := os.ReadDir("/run/user")
	for _, e := range ents {
		uid, err := strconv.Atoi(e.Name())
		if err != nil || uid < 1000 {
			continue
		}
		if m, _ := filepath.Glob(filepath.Join("/run/user", e.Name(), "wayland-*")); len(m) > 0 || fileExists(filepath.Join("/run/user", e.Name(), "bus")) {
			if u, err := user.LookupId(e.Name()); err == nil {
				return u, nil
			}
		}
	}
	if u, err := user.LookupId("1000"); err == nil {
		return u, nil
	}
	return nil, errors.New("no one is signed in to this device's desktop")
}

func desktopUserCmd(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	u, err := desktopUser()
	if err != nil {
		return nil, err
	}
	rt := "/run/user/" + u.Uid
	full := append([]string{"-u", u.Username, "--", "env", "XDG_RUNTIME_DIR=" + rt, "DBUS_SESSION_BUS_ADDRESS=unix:path=" + rt + "/bus", "HOME=" + u.HomeDir, name}, args...)
	c := exec.CommandContext(ctx, "runuser", full...)
	return c, nil
}

func asDesktopUser(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c, err := desktopUserCmd(ctx, name, args...)
	if err != nil {
		return err.Error(), err
	}
	b, err := c.CombinedOutput()
	return string(b), err
}

func tailText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 600 {
		s = "…" + s[len(s)-600:]
	}
	return s
}
