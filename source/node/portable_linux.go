package main

import (
	"os"
	"strconv"
	"strings"
)

func detectPortable() bool {
	b, err := os.ReadFile("/sys/class/dmi/id/chassis_type")
	if err != nil {
		return false
	}
	t, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && portableChassis(t)
}
