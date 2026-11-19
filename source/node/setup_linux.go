//go:build linux

package main

import "errors"

func (a *App) runInstaller(path string) error {
	return errors.New("installers are for Windows")
}

func (a *App) relaunchTray() {}
