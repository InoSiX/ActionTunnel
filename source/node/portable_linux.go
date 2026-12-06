package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// detectPortable: a portable chassis type and a built-in battery. 0.8.7: the chassis type
// alone is not enough, because some NAS and mini-PC boards are notebook boards (a Synology
// reported 10, "Notebook", and lost the Cluster Master role to a desktop). A Synology is
// never a laptop.
func detectPortable() bool {
	if fileExists("/etc/synoinfo.conf") || fileExists("/etc.defaults/synoinfo.conf") {
		return false
	}
	b, err := os.ReadFile("/sys/class/dmi/id/chassis_type")
	if err != nil {
		return false
	}
	t, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && portableChassis(t) && hasSystemBattery("/sys/class/power_supply")
}

// hasSystemBattery: a battery that powers the computer itself, not a mouse's or a UPS's
// (those have scope "Device").
func hasSystemBattery(dir string) bool {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		typ, _ := os.ReadFile(filepath.Join(p, "type"))
		if strings.TrimSpace(string(typ)) != "Battery" {
			continue
		}
		if sc, _ := os.ReadFile(filepath.Join(p, "scope")); strings.EqualFold(strings.TrimSpace(string(sc)), "Device") {
			continue
		}
		return true
	}
	return false
}
