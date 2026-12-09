//go:build !linux

package main

import "net/http"

func (a *App) hVNCSetupGet(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, map[string]any{"vnc": detectVNC(), "pi": false})
}

func (a *App) hVNCSetup(w http.ResponseWriter, r *http.Request, c *Ctx) {
	fail(w, 400, "only on a Raspberry Pi or Linux device")
}
