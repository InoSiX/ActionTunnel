package main

import (
	"os"
	"strings"
)

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

// keyFile reads KEY="value" lines (os-release, DSM's VERSION)
func keyFile(p string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(readTrim(p), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return out
}

func osInfo() []infoSection {
	sys := infoSection{Title: "System"}
	hw := infoSection{Title: "Hardware"}
	fw := infoSection{Title: "Firmware"}
	if v := keyFile("/etc.defaults/VERSION"); v["productversion"] != "" || v["majorversion"] != "" {
		// a Synology
		ver := v["productversion"]
		if ver == "" {
			ver = v["majorversion"] + "." + v["minorversion"]
		}
		if v["buildnumber"] != "" {
			ver += " build " + v["buildnumber"]
		}
		if v["smallfixnumber"] != "" && v["smallfixnumber"] != "0" {
			ver += " Update " + v["smallfixnumber"]
		}
		sys.add("Operating system", "Synology DSM "+ver)
		hw.add("Maker", "Synology")
		model := readTrim("/proc/sys/kernel/syno_hw_version")
		if model == "" {
			model = keyFile("/etc/synoinfo.conf")["upnpmodelname"]
		}
		hw.add("Model", model)
		hw.add("Platform", keyFile("/etc.defaults/synoinfo.conf")["unique"])
	} else {
		osr := keyFile("/etc/os-release")
		sys.add("Operating system", osr["PRETTY_NAME"])
	}
	sys.add("Kernel", readTrim("/proc/sys/kernel/osrelease"))
	sys.add("Host name", readTrim("/proc/sys/kernel/hostname"))
	if m := readTrim("/proc/device-tree/model"); m != "" { // Raspberry Pi and other boards
		hw.add("Model", m)
	}
	d := "/sys/class/dmi/id/"
	hw.add("Maker", readTrim(d+"sys_vendor"))
	hw.add("Model", strings.TrimSpace(readTrim(d+"product_name")+" "+readTrim(d+"product_version")))
	hw.add("Board", strings.TrimSpace(readTrim(d+"board_vendor")+" "+readTrim(d+"board_name")))
	hw.add("Chassis", map[string]string{"3": "Desktop", "4": "Desktop", "6": "Mini tower", "7": "Tower", "8": "Portable", "9": "Laptop", "10": "Notebook", "13": "All in one", "17": "Rack server", "23": "Rack server", "35": "Mini PC"}[readTrim(d+"chassis_type")])
	fw.add("Vendor", readTrim(d+"bios_vendor"))
	fw.add("Version", readTrim(d+"bios_version"))
	fw.add("Date", readTrim(d+"bios_date"))
	if fileExists("/sys/firmware/efi") {
		fw.add("Mode", "UEFI")
	} else if readTrim(d+"bios_vendor") != "" {
		fw.add("Mode", "Legacy BIOS")
	}
	if o, err := runCmd(3e9, "lspci"); err == nil {
		gfx := infoSection{Title: "Graphics"}
		for _, l := range strings.Split(o, "\n") {
			if strings.Contains(l, "VGA compatible controller") || strings.Contains(l, "3D controller") || strings.Contains(l, "Display controller") {
				if _, v, ok := strings.Cut(l, ": "); ok {
					gfx.add("Adapter", v)
				}
			}
		}
		return dedupe([]infoSection{sys, hw, fw, gfx})
	}
	return dedupe([]infoSection{sys, hw, fw})
}

// dedupe drops a key repeated with an empty or identical value (Model from DMI and device tree)
func dedupe(l []infoSection) []infoSection {
	for i := range l {
		seen := map[string]bool{}
		rows := []infoRow{}
		for _, r := range l[i].Rows {
			if !seen[r.K] {
				seen[r.K] = true
				rows = append(rows, r)
			}
		}
		l[i].Rows = rows
	}
	return l
}
