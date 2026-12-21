package main

// after 1.0.2: ViGEmBus, the driver that lets a program add an Xbox controller to Windows
// (Remote screen viewers' and Play Together guests' controllers). Installed from its last
// signed release when someone asks for it (Deployment, a device's page, or Play Together).

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

const vigemURL = "https://github.com/nefarius/ViGEmBus/releases/download/v1.22.0/ViGEmBus_1.22.0_x64_x86_arm64.exe"

func (a *App) installViGEmBus() (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("ViGEmBus is a Windows driver")
	}
	exe, err := a.downloadTo("vigembus", vigemURL, "vigembus-setup.exe")
	if err != nil {
		return "", errors.New("cannot download ViGEmBus: " + err.Error())
	}
	defer os.Remove(exe)
	depStep("vigembus", "Verifying the ViGEmBus installer")
	if err := verifyAuthenticode(exe); err != nil {
		return "", errors.New("refused the ViGEmBus installer: " + err.Error())
	}
	depStep("vigembus", "Installing ViGEmBus")
	// an Advanced Installer package: /exenoui hides its own window, /qn is the MSI's silent mode
	if err := runOut(exec.Command(exe, "/exenoui", "/qn", "/norestart")); err != nil && !msiRebootOnly(err) {
		return "", errors.New("the ViGEmBus installer failed: " + err.Error())
	}
	if !vigemInstalled() {
		return "", errors.New("the ViGEmBus installer ended but the driver is not there; install it by hand from github.com/nefarius/ViGEmBus/releases")
	}
	return "ViGEmBus is installed. Controllers now appear on this PC as Xbox controllers (reconnect a screen that was open).", nil
}
