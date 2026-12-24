package main

import (
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- the busiest apps (0.7.7) ----------
//
// GET /api/top?k=cpu,gpu,net,disk&n=5 answers the apps (processes grouped by name) that use
// the most CPU, GPU, network and disk right now. Only the kinds asked for are measured, and
// only while someone asks: GPU counters and per-connection network statistics are switched
// on by the first request and off again a minute after the last one, so a device nobody is
// looking at does no extra work and sends nothing.

type topApp struct {
	Name  string  `json:"name"`
	Count int     `json:"count"`          // processes with this name
	Pct   float64 `json:"pct"`            // CPU and GPU: use; network and disk: share of all traffic
	Rate  float64 `json:"rate,omitempty"` // network and disk, bytes/s
	RX    float64 `json:"rx,omitempty"`   // network, bytes/s in
	TX    float64 `json:"tx,omitempty"`   // network, bytes/s out
}

var topState struct {
	sync.Mutex
	prev   map[int][2]float64 // pid -> cpu seconds, io bytes
	prevAt time.Time
	asked  time.Time
	idle   *time.Timer
}

// topIdle stops the on-demand counters a minute after the last request.
const topIdle = time.Minute

func (a *App) hTop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("n"))
	if n <= 0 || n > 20 {
		n = 5
	}
	want := map[string]bool{}
	for _, k := range strings.Split(q.Get("k"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			want[k] = true
		}
	}
	if len(want) == 0 {
		want = map[string]bool{"cpu": true, "gpu": true, "net": true, "disk": true}
	}
	topTouch()

	// a first look (or one after a long pause) takes two samples half a second apart
	fresh := false
	topState.Lock()
	fresh = topState.prev == nil || time.Since(topState.prevAt) > 30*time.Second
	topState.Unlock()
	if fresh {
		if want["cpu"] || want["disk"] {
			topProcRates(procList())
		}
		if want["gpu"] {
			gpuUsage()
		}
		if want["net"] {
			netByPID()
		}
		time.Sleep(600 * time.Millisecond)
	}

	out := map[string]any{"time": time.Now().Unix()}
	var list []Proc
	if want["cpu"] || want["disk"] || want["gpu"] || want["net"] {
		list = procList()
	}
	names := map[int]string{}
	for _, p := range list {
		names[p.PID] = p.Name
	}
	if want["cpu"] || want["disk"] {
		cpu, disk := topProcRates(list)
		if want["cpu"] {
			out["cpu"] = topGroup(names, cpu, nil, nil, n, false)
		}
		if want["disk"] {
			out["disk"] = topGroup(names, disk, nil, nil, n, true)
		}
	}
	if want["gpu"] {
		g, err := gpuUsage()
		if err != nil {
			out["gpuError"] = err.Error()
		}
		out["gpu"] = topGroup(names, g, nil, nil, n, false)
	}
	if want["net"] {
		rx, tx, err := netByPID()
		if err != nil {
			out["netError"] = err.Error()
		}
		sum := map[int]float64{}
		for p, v := range rx {
			sum[p] += v
		}
		for p, v := range tx {
			sum[p] += v
		}
		out["net"] = topGroup(names, sum, rx, tx, n, true)
		out["netNote"] = netNote
	}
	writeJSON(w, 200, out)
}

// topTouch keeps the on-demand counters on for another minute.
func topTouch() {
	topState.Lock()
	defer topState.Unlock()
	topState.asked = time.Now()
	if topState.idle == nil {
		topState.idle = time.AfterFunc(topIdle, topStop)
	} else {
		topState.idle.Reset(topIdle)
	}
}

var gpuLast struct {
	sync.Mutex
	at  time.Time
	m   map[int]float64
	err error
}

// gpuUsage is gpuByPID, sampled at most every half second: GPU use is measured between two
// looks, so the Task Manager and the busiest-apps list must not cut each other's interval short.
func gpuUsage() (map[int]float64, error) {
	gpuLast.Lock()
	defer gpuLast.Unlock()
	if time.Since(gpuLast.at) >= 500*time.Millisecond {
		gpuLast.m, gpuLast.err = gpuByPID()
		gpuLast.at = time.Now()
	}
	return gpuLast.m, gpuLast.err
}

// topProcRates: CPU use (% of the whole processor) and disk bytes/s per process since the
// last look. Kept apart from the Tasks list's own state so the two never disturb each other.
func topProcRates(list []Proc) (map[int]float64, map[int]float64) {
	now := time.Now()
	topState.Lock()
	defer topState.Unlock()
	dt := now.Sub(topState.prevAt).Seconds()
	cpu, disk := map[int]float64{}, map[int]float64{}
	next := make(map[int][2]float64, len(list))
	for _, p := range list {
		next[p.PID] = [2]float64{p.CPUSec, float64(p.IOBytes)}
		if p.PID == 0 { // the idle process is not an app
			continue
		}
		if prev, ok := topState.prev[p.PID]; ok && dt > 0.2 {
			if p.CPUSec > prev[0] {
				cpu[p.PID] = 100 * (p.CPUSec - prev[0]) / dt / float64(runtime.NumCPU())
			}
			if float64(p.IOBytes) > prev[1] {
				disk[p.PID] = (float64(p.IOBytes) - prev[1]) / dt
			}
		}
	}
	topState.prev, topState.prevAt = next, now
	return cpu, disk
}

// topGroup adds up the processes of each app and keeps the n biggest. With share, Pct is the
// app's part of the total and Rate its bytes/s.
func topGroup(names map[int]string, v, rx, tx map[int]float64, n int, share bool) []topApp {
	g := map[string]*topApp{}
	total := 0.0
	for pid, x := range v {
		if x <= 0 {
			continue
		}
		nm := names[pid]
		if nm == "" {
			nm = "PID " + strconv.Itoa(pid)
		}
		nm = strings.TrimSuffix(nm, ".exe")
		t := g[strings.ToLower(nm)]
		if t == nil {
			t = &topApp{Name: nm}
			g[strings.ToLower(nm)] = t
		}
		t.Count++
		t.Pct += x
		t.RX += rx[pid]
		t.TX += tx[pid]
		total += x
	}
	out := make([]topApp, 0, len(g))
	for _, t := range g {
		if share {
			t.Rate = t.Pct
			if total > 0 {
				t.Pct = 100 * t.Rate / total
			}
		}
		if t.Pct > 100 {
			t.Pct = 100
		}
		t.Pct = float64(int(t.Pct*10+0.5)) / 10
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		if share {
			return out[i].Rate > out[j].Rate
		}
		return out[i].Pct > out[j].Pct
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// topStop switches the on-demand counters off once nobody has asked for a minute.
func topStop() {
	topState.Lock()
	if time.Since(topState.asked) < topIdle-time.Second {
		topState.idle.Reset(topIdle - time.Since(topState.asked))
		topState.Unlock()
		return
	}
	topState.prev = nil
	topState.Unlock()
	gpuStop()
	netStop()
}
