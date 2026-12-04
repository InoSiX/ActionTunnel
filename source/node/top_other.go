//go:build !windows

package main

import (
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Linux: GPU use per process from nvidia-smi (NVIDIA cards only), network per process from
// the kernel's per-socket TCP counters (ss). Both run only while /api/top is being asked.

const netNote = "TCP traffic per app (UDP is not counted per app)"

func gpuByPID() (map[int]float64, error) {
	out := map[int]float64{}
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return out, errors.New("GPU use per app needs an NVIDIA card with nvidia-smi on this device")
	}
	b, err := runCmd(8*time.Second, "nvidia-smi", "pmon", "-c", "1", "-s", "u")
	if err != nil {
		return out, errors.New("nvidia-smi: " + err.Error())
	}
	for _, ln := range strings.Split(b, "\n") {
		f := strings.Fields(ln)
		if len(f) < 4 || strings.HasPrefix(f[0], "#") {
			continue
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		if sm, err := strconv.ParseFloat(f[3], 64); err == nil {
			out[pid] += sm
		}
	}
	return out, nil
}

func gpuStop() {}

var netTop struct {
	sync.Mutex
	prev map[string][3]float64 // socket -> pid, bytes in, bytes out
	at   time.Time
}

var (
	ssUser = regexp.MustCompile(`pid=(\d+)`)
	ssRecv = regexp.MustCompile(`bytes_received:(\d+)`)
	ssSent = regexp.MustCompile(`bytes_sent:(\d+)`)
	ssAck  = regexp.MustCompile(`bytes_acked:(\d+)`)
)

func netByPID() (map[int]float64, map[int]float64, error) {
	rx, tx := map[int]float64{}, map[int]float64{}
	if _, err := exec.LookPath("ss"); err != nil {
		return rx, tx, errors.New("network use per app needs the ss tool (iproute2) on this device")
	}
	b, err := runCmd(8*time.Second, "ss", "-tinpH", "state", "established")
	if err != nil {
		return rx, tx, errors.New("ss: " + err.Error())
	}
	cur := map[string][3]float64{}
	key, pid := "", 0
	for _, ln := range strings.Split(b, "\n") {
		if ln == "" {
			continue
		}
		if ln[0] != ' ' && ln[0] != '\t' {
			f := strings.Fields(ln)
			key, pid = "", 0
			if len(f) >= 4 {
				key = f[2] + ">" + f[3]
			}
			if m := ssUser.FindStringSubmatch(ln); m != nil {
				pid, _ = strconv.Atoi(m[1])
			}
			continue
		}
		if key == "" || pid == 0 {
			continue
		}
		var in, out float64
		if m := ssRecv.FindStringSubmatch(ln); m != nil {
			in, _ = strconv.ParseFloat(m[1], 64)
		}
		if m := ssSent.FindStringSubmatch(ln); m != nil {
			out, _ = strconv.ParseFloat(m[1], 64)
		} else if m := ssAck.FindStringSubmatch(ln); m != nil {
			out, _ = strconv.ParseFloat(m[1], 64)
		}
		cur[key] = [3]float64{float64(pid), in, out}
	}
	now := time.Now()
	netTop.Lock()
	defer netTop.Unlock()
	if dt := now.Sub(netTop.at).Seconds(); netTop.prev != nil && dt > 0.2 {
		for k, c := range cur {
			p, ok := netTop.prev[k]
			if !ok {
				continue
			}
			if d := c[1] - p[1]; d > 0 {
				rx[int(c[0])] += d / dt
			}
			if d := c[2] - p[2]; d > 0 {
				tx[int(c[0])] += d / dt
			}
		}
	}
	netTop.prev, netTop.at = cur, now
	return rx, tx, nil
}

func netStop() {
	netTop.Lock()
	netTop.prev = nil
	netTop.Unlock()
}
