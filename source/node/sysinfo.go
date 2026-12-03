package main

// ---------- System information (0.7.6) ----------
//
// One page per device, like Windows' System Information: the operating system and its
// build, the maker and model, firmware, processor, memory, graphics, disks and network
// adapters. Windows reads the registry, Linux /sys/class/dmi and /etc/os-release, and a
// Synology its DSM version file. Collected when asked; nothing is kept.

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

type infoRow struct {
	K string `json:"k"`
	V string `json:"v"`
}

type infoSection struct {
	Title string    `json:"title"`
	Rows  []infoRow `json:"rows"`
}

func (s *infoSection) add(k, v string) {
	if v = strings.TrimSpace(v); v != "" && v != "To Be Filled By O.E.M." && v != "Default string" && v != "System Product Name" {
		s.Rows = append(s.Rows, infoRow{k, v})
	}
}

// GET /api/sysinfo: this device's system information
func (a *App) hSysInfo(w http.ResponseWriter, r *http.Request, c *Ctx) {
	secs := osInfo() // per platform: system, hardware, firmware, processor, graphics
	a.mu.Lock()
	name, nodeVer := a.node.Name, version
	a.mu.Unlock()
	host, _ := os.Hostname()
	gen := infoSection{Title: "Action Tunnel"}
	gen.add("Device name", name)
	gen.add("Computer name", host)
	gen.add("Action Tunnel", nodeVer)
	up := time.Duration(uptimeSec()) * time.Second
	gen.add("Up for", fmt.Sprintf("%d d %d h %d min", int(up.Hours())/24, int(up.Hours())%24, int(up.Minutes())%60))
	gen.add("Started", time.Now().Add(-up).Format("2006-01-02 15:04"))
	zone, off := time.Now().Zone()
	gen.add("Time zone", fmt.Sprintf("%s (UTC%+d)", zone, off/3600))
	mem := infoSection{Title: "Memory"}
	if t, u := memInfo(); t > 0 {
		mem.add("Installed", humanBytes(int64(t)))
		mem.add("In use", fmt.Sprintf("%s (%d%%)", humanBytes(int64(u)), u*100/t))
	}
	cpu := infoSection{Title: "Processor"}
	cpu.add("Name", cpuName())
	cpu.add("Logical processors", fmt.Sprint(runtime.NumCPU()))
	cpu.add("Architecture", runtime.GOARCH)
	disks := infoSection{Title: "Storage"}
	for _, d := range diskList() {
		v := humanBytes(int64(d.Total)) + " · " + humanBytes(int64(d.Free)) + " free"
		if d.FS != "" {
			v += " · " + d.FS
		}
		disks.add(strings.TrimSpace(d.Name+" "+d.Label), v)
	}
	for _, p := range physDisks() {
		parts := []string{}
		if m := strings.TrimSpace(p.Model); m != "" {
			parts = append(parts, m)
		}
		if p.Size > 0 {
			parts = append(parts, humanBytes(int64(p.Size)))
		}
		if p.Health != "" && p.Health != "unknown" {
			parts = append(parts, p.Health)
		}
		disks.add("Drive "+p.Name, strings.Join(parts, " · "))
	}
	nets := infoSection{Title: "Network"}
	for _, n := range localNets() {
		nets.add(n.Name, fmt.Sprintf("%s/%d · %s", n.IP, n.Mask, strings.ToUpper(n.MAC)))
	}
	for _, ad := range netAdapters() {
		if ad.Up && ad.Speed > 0 {
			v := fmt.Sprintf("%d Mb/s", ad.Speed/1_000_000)
			if ad.WiFi != "" {
				v += " · Wi-Fi " + ad.WiFi
			}
			nets.add(ad.Name+" link", v)
		}
	}
	out := []infoSection{gen}
	for _, s := range secs {
		if s.Title == "Processor" { // the platform's own processor details come first
			s.Rows = append(s.Rows, cpu.Rows...)
			cpu.Rows = nil
			seen := map[string]bool{}
			rows := []infoRow{}
			for _, r := range s.Rows {
				if !seen[r.K] {
					seen[r.K] = true
					rows = append(rows, r)
				}
			}
			s.Rows = rows
		}
		out = append(out, s)
	}
	for _, s := range []infoSection{cpu, mem, disks, nets} {
		if len(s.Rows) > 0 {
			out = append(out, s)
		}
	}
	clean := out[:0]
	for _, s := range out {
		if len(s.Rows) > 0 {
			clean = append(clean, s)
		}
	}
	writeJSON(w, 200, map[string]any{"sections": clean, "os": runtime.GOOS})
}
