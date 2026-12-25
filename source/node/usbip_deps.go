package main

// after 1.0.2: installing the two free Windows programs USB over IP uses, from their GitHub
// releases (the newest x64 installer, its Authenticode signature checked first).

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func usbipdInstalled() bool {
	return runtime.GOOS == "windows" && programFiles(`usbipd-win\usbipd.exe`)
}

func usbipWin2Installed() bool {
	return runtime.GOOS == "windows" && programFiles(`USBip\usbip.exe`, `usbip-win2\usbip.exe`)
}

// ghLatestAsset: the download address of the newest release's asset whose name passes ok.
func ghLatestAsset(repo string, ok func(name string) bool) (string, error) {
	resp, err := httpsGet("https://api.github.com/repos/"+repo+"/releases/latest", 30*time.Second)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var rel struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&rel) != nil {
		return "", errors.New("GitHub did not list the release")
	}
	for _, a := range rel.Assets {
		if ok(strings.ToLower(a.Name)) && strings.HasPrefix(a.URL, "https://github.com/") {
			return a.URL, nil
		}
	}
	return "", errors.New("the release has no Windows x64 installer")
}

func (a *App) installUsbipWin(id string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("this program is for Windows")
	}
	repo, name := "dorssel/usbipd-win", "usbipd-win.msi"
	pick := func(n string) bool { return strings.HasSuffix(n, ".msi") && !strings.Contains(n, "arm64") }
	if id == "usbipwin2" {
		repo, name = "vadimgrn/usbip-win2", "usbip-win2-setup.exe"
		pick = func(n string) bool {
			return strings.HasSuffix(n, ".exe") && strings.Contains(n, "x64") && !strings.Contains(n, "debug") && !strings.Contains(n, "arm64")
		}
	}
	depStep(id, "Finding the newest release")
	u, err := ghLatestAsset(repo, pick)
	if err != nil {
		return "", err
	}
	f, err := a.downloadTo(id, u, name)
	if err != nil {
		return "", errors.New("cannot download it: " + err.Error())
	}
	defer os.Remove(f)
	depStep(id, "Checking the installer's signature")
	if err := verifyAuthenticode(f); err != nil {
		return "", errors.New("refused the installer: " + err.Error())
	}
	depStep(id, "Installing")
	if id == "usbipd" {
		if err := runOut(exec.Command("msiexec", "/i", f, "/quiet", "/norestart")); err != nil && !msiRebootOnly(err) {
			return "", errors.New("the usbipd-win installer failed: " + err.Error())
		}
		depKnownSet(id, true)
		patchUsbipd()
		return "usbipd-win is installed: this PC can share its USB devices.", nil
	}
	if err := runOut(exec.Command(f, "/VERYSILENT", "/MERGETASKS=!desktopicon", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-")); err != nil {
		return "", errors.New("the usbip-win2 installer failed: " + err.Error())
	}
	depKnownSet(id, true)
	return "usbip-win2 is installed: this PC can use USB devices from other devices. Restart Windows to finish.", nil
}
