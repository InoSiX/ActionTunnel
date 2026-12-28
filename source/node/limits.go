package main

// ---------- system limits that hold Action Tunnel back ----------
//
// Some things only the person can lift: a kernel setting, a root task on a NAS. Action
// Tunnel used to mention them in a log or a diagnostics page nobody opens. Every few
// minutes it now looks, says so once as an alert, and keeps a banner on the device (in
// its metrics) until it is fixed. A new check is one more entry in limitsNow.

import (
	"strconv"
	"sync/atomic"
	"time"
)

type LimitWarn struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Fix     string `json:"fix"`
	Command string `json:"command,omitempty"` // to copy
}

type limitState struct {
	on    bool // this device's limits are facts read just now
	dsm   bool
	udp   bool // UDP buffers too small
	rmem  int
	help  bool // DSM root helper answers
	had   bool // ... or did once
	watch bool // a folder watch ran out of inotify watches
	files bool // close to the open-file limit
}

var (
	curLimits   atomic.Value // []LimitWarn
	inotifyFull atomic.Int32 // folder watches that hit the system's limit
	fdNearLimit atomic.Bool
)

func currentLimits() []LimitWarn {
	l, _ := curLimits.Load().([]LimitWarn)
	return l
}

const dsmTaskSteps = "In DSM open Control Panel › Task Scheduler › Create › Triggered Task › User-defined script, set User to root and Event to Boot-up, paste the command under Task Settings, save, then select the task and click Run."

// limitsFor turns what was found into what to tell the person.
func limitsFor(s limitState, taskCmd string) []LimitWarn {
	out := []LimitWarn{}
	if s.udp {
		w := LimitWarn{ID: "udp_buffers", Title: "A small network buffer can slow transfers",
			Text: "The system allows only " + strconv.Itoa(s.rmem>>10) + " KB of network buffer, so packets can be dropped when data arrives in bursts, above all over the VPN."}
		switch {
		case s.dsm && s.help:
			w.Fix = "The Action Tunnel helper task is an old one. In DSM's Task Scheduler select it, click Stop (or restart the NAS), then Run."
		case s.dsm:
			w.Fix, w.Command = dsmTaskSteps, taskCmd
		default:
			n := strconv.Itoa(vpnUDPBufWant)
			w.Fix = "Run this command as root on the device. To keep it after a restart, put the two settings in /etc/sysctl.d/."
			w.Command = "sudo sysctl -w net.core.rmem_max=" + n + " net.core.wmem_max=" + n
		}
		out = append(out, w)
	} else if s.dsm && s.had && !s.help {
		out = append(out, LimitWarn{ID: "dsm_helper", Title: "The Action Tunnel helper task has stopped",
			Text: "It was running before. Without it, folder permissions, new shared folders and some network settings cannot be changed.",
			Fix:  "In DSM's Task Scheduler select the Action Tunnel task and click Run. If it is gone: " + dsmTaskSteps, Command: taskCmd})
	}
	if s.watch {
		w := LimitWarn{ID: "inotify", Title: "File changes show up late",
			Text:    "The system's limit on watched folders is used up, so some folders are only re-read now and then.",
			Fix:     "Run this command as root on the device, then restart Action Tunnel. To keep it after a restart, put the setting in /etc/sysctl.d/.",
			Command: "sudo sysctl -w fs.inotify.max_user_watches=524288"}
		if s.dsm {
			// the root helper raises the limit, and the folders are then watched again
			w.Fix, w.Command = dsmTaskSteps, taskCmd
			if s.help {
				w.Fix, w.Command = "The Action Tunnel helper task is an old one. In DSM's Task Scheduler select it, click Stop (or restart the NAS), then Run.", ""
			}
		}
		out = append(out, w)
	}
	if s.files {
		w := LimitWarn{ID: "open_files", Title: "Action Tunnel is close to the open file limit",
			Text: "At the limit it can no longer save its data or reach other devices.",
			Fix:  "Restart Action Tunnel on this device. If this comes back, the log lists what is open."}
		if s.dsm {
			w.Fix = "In DSM open Package Center, select Action Tunnel, click Stop and then Run. If this comes back, the log lists what is open."
		}
		out = append(out, w)
	}
	return out
}

func (a *App) limitsNow() []LimitWarn {
	s := limitState{dsm: isDSM(), watch: inotifyFull.Load() > 0, files: fdNearLimit.Load()}
	dir := a.dir
	if s.watch && a.raiseInotifyWatches() {
		s.watch = false // the trees read their folders again and watch them
	}
	if udpBufCapped() {
		s.udp = !a.vpnRaiseUDPBuffers() // lifts it itself where it may (root, or the DSM helper)
		s.rmem, _ = udpBufMax()
	}
	if s.dsm {
		s.help = dsmHelperReachable(dir)
		s.had = helperSeen(dir, s.help)
	}
	return limitsFor(s, dsmHelperTaskCommand(dir))
}

// limitsDue picks the warnings to raise an alert for: new ones, and ones that went
// away and came back more than a day after they were last said. seen is updated.
func limitsDue(seen map[string]int64, now []LimitWarn, t time.Time) (due []LimitWarn, changed bool) {
	on := map[string]bool{}
	for _, w := range now {
		on[w.ID] = true
		last, known := seen[w.ID]
		if known && last >= 0 {
			continue // still standing, already said
		}
		if known && t.Unix()+last < 86400 {
			continue // flapping: keep quiet
		}
		seen[w.ID] = t.Unix()
		due, changed = append(due, w), true
	}
	for id, last := range seen {
		if !on[id] && last >= 0 {
			seen[id], changed = -last, true // cleared; negative remembers when it was said
		}
	}
	return due, changed
}

func (a *App) limitsLoop() {
	seen := map[string]int64{}
	a.vault.Load("limits.json", &seen)
	wait := time.After(2 * time.Minute) // the VPN and the DSM helper settle first
	for {
		select {
		case <-wait:
		case <-a.stopCh:
			return
		}
		wait = time.After(5 * time.Minute)
		now := a.limitsNow()
		curLimits.Store(now)
		a.mu.Lock()
		in, name := a.inSite(), a.node.Name
		a.mu.Unlock()
		if !in {
			continue
		}
		due, changed := limitsDue(seen, now, time.Now())
		for _, w := range due {
			body := w.Text + " " + w.Fix
			if w.Command != "" {
				body += " Command: " + w.Command
			}
			a.raise("system_limit", name, name+": "+w.Title, body, "warning")
		}
		if changed {
			a.vault.Save("limits.json", seen)
		}
	}
}
