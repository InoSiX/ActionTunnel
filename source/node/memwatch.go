package main

// ---------- memory watchdog & diagnostics ----------
//
// Sets a Go soft memory limit (debug.SetMemoryLimit) at startup when GOMEMLIMIT is not
// set, watches both Action Tunnel's own Go heap/RSS and system-wide memory pressure,
// raises phone-pushed notifications naming the offending process and its requested/used
// memory, saves a heap+goroutine snapshot on high usage, and exposes admin-only
// /api/diag/memory and /api/diag/pprof/{kind} endpoints.

import (
	"bufio"
	"bytes"
	"fmt"
	"net/http"
	"net/http/pprof"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	rpprof "runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	memWatchInterval = 30 * time.Second
	memAlertCooldown = 15 * time.Minute
)

var (
	goMemLimitBytes uint64
	freeOSMu        sync.Mutex
	lastFreeOS      time.Time
)

// computeGoMemoryLimit picks a Go soft memory limit from physical RAM:
// 45% of RAM, leaving at least 1 GiB for the OS/other apps when RAM > 2 GiB,
// with a 256 MiB floor. Returns 0 when total RAM is unknown.
func computeGoMemoryLimit(totalRAM uint64) uint64 {
	if totalRAM == 0 {
		return 0
	}
	lim := totalRAM * 45 / 100
	if totalRAM > 2<<30 {
		headroom := totalRAM - (1 << 30)
		if lim > headroom {
			lim = headroom
		}
	}
	if lim < 256<<20 {
		lim = 256 << 20
	}
	return lim
}

// applyGoMemoryLimit sets debug.SetMemoryLimit at startup unless GOMEMLIMIT is already set.
func applyGoMemoryLimit() {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		logf("memory: using GOMEMLIMIT=%s from environment", os.Getenv("GOMEMLIMIT"))
		return
	}
	total, _ := memInfo()
	lim := computeGoMemoryLimit(total)
	if lim == 0 {
		return
	}
	goMemLimitBytes = lim
	debug.SetMemoryLimit(int64(lim))
	logf("memory: Go soft limit set to %s (of %s RAM)", humanBytes(int64(lim)), humanBytes(int64(total)))
}

// maybeFreeOSMemory runs GC and returns unused heap pages to the OS after large
// allocations (such as rebuilding or fetching a huge folder index), rate-limited to
// at most once per minute.
func maybeFreeOSMemory(items int, minItems int) {
	if items < minItems {
		return
	}
	freeOSMu.Lock()
	if time.Since(lastFreeOS) < time.Minute {
		freeOSMu.Unlock()
		return
	}
	lastFreeOS = time.Now()
	freeOSMu.Unlock()
	runtime.GC()
	debug.FreeOSMemory()
}

type procMemInfo struct {
	PID     int    `json:"pid"`
	Name    string `json:"name"`
	User    string `json:"user,omitempty"`
	RSS     uint64 `json:"rss"`
	Swap    uint64 `json:"swap,omitempty"`
	Virt    uint64 `json:"virt,omitempty"`
	Threads int    `json:"threads"`
}

func topMemProcs(n int) []procMemInfo {
	list := procList()
	sort.Slice(list, func(i, j int) bool { return list[i].Mem > list[j].Mem })
	if len(list) > n {
		list = list[:n]
	}
	out := make([]procMemInfo, 0, len(list))
	for _, p := range list {
		virt, swap := procMemDetail(p.PID)
		out = append(out, procMemInfo{
			PID: p.PID, Name: p.Name, User: p.User,
			RSS: p.Mem, Swap: swap, Virt: virt, Threads: p.Threads,
		})
	}
	return out
}

func formatProcMem(p procMemInfo) string {
	parts := []string{fmt.Sprintf("RSS %s", humanBytes(int64(p.RSS)))}
	if p.Swap > 0 {
		parts = append(parts, fmt.Sprintf("Swap %s", humanBytes(int64(p.Swap))))
	}
	if p.Virt > 0 {
		parts = append(parts, fmt.Sprintf("Requested/Virt %s", humanBytes(int64(p.Virt))))
	}
	who := p.Name
	if p.User != "" {
		who += " (" + p.User + ")"
	}
	return fmt.Sprintf("%s [PID %d]: %s", who, p.PID, strings.Join(parts, ", "))
}

// topHeapSummary returns a concise summary of the largest live Go heap allocation sites
// from runtime/pprof (debug=1 format) and optionally writes the full heap + goroutine
// profile to diagPath.
func topHeapSummary(diagPath string, maxSites int) []string {
	var heapBuf bytes.Buffer
	if p := rpprof.Lookup("heap"); p != nil {
		_ = p.WriteTo(&heapBuf, 1)
	}
	if diagPath != "" {
		var full bytes.Buffer
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		fmt.Fprintf(&full, "Time: %s\nPID: %d\nGoroutines: %d\nHeapAlloc: %s\nHeapInuse: %s\nHeapSys: %s\nStackInuse: %s\nNextGC: %s\n\n=== HEAP PROFILE ===\n",
			time.Now().Format(time.RFC3339), os.Getpid(), runtime.NumGoroutine(),
			humanBytes(int64(ms.HeapAlloc)), humanBytes(int64(ms.HeapInuse)),
			humanBytes(int64(ms.HeapSys)), humanBytes(int64(ms.StackInuse)),
			humanBytes(int64(ms.NextGC)))
		full.Write(heapBuf.Bytes())
		if g := rpprof.Lookup("goroutine"); g != nil {
			full.WriteString("\n=== GOROUTINES ===\n")
			_ = g.WriteTo(&full, 1)
		}
		_ = os.WriteFile(diagPath, full.Bytes(), 0o600)
	}
	return parseTopHeapSites(heapBuf.Bytes(), maxSites)
}

var heapSiteLineRe = regexp.MustCompile(`^\d+:\s+(\d+)\s+\[\d+:\s+\d+\]\s+@\s+(.+)$`)

// parseTopHeapSites extracts the top in-use allocation sites from a debug=1 heap profile.
func parseTopHeapSites(raw []byte, maxSites int) []string {
	type site struct {
		bytes int64
		line  string
	}
	var sites []site
	sc := bufio.NewScanner(bytes.NewReader(raw))
	var curBytes int64
	var curHeader string
	for sc.Scan() {
		ln := strings.TrimSpace(sc.Text())
		if m := heapSiteLineRe.FindStringSubmatch(ln); m != nil {
			b, _ := strconv.ParseInt(m[1], 10, 64)
			curBytes = b
			curHeader = ln
			continue
		}
		if curBytes > 0 && strings.HasPrefix(ln, "#") {
			// first symbol line after the header: "#\t0x401000\tmain.foo+0x10\t/path/file.go:12"
			sym := strings.TrimSpace(strings.TrimPrefix(ln, "#"))
			fields := strings.Fields(sym)
			if len(fields) > 0 && strings.HasPrefix(fields[0], "0x") {
				fields = fields[1:]
			}
			if len(fields) >= 2 {
				sym = fields[0] + " (" + filepath.Base(fields[1]) + ")"
			} else if len(fields) == 1 {
				sym = fields[0]
			} else {
				sym = ""
			}
			if sym != "" {
				sites = append(sites, site{bytes: curBytes, line: fmt.Sprintf("%s @ %s", humanBytes(curBytes), sym)})
			} else {
				sites = append(sites, site{bytes: curBytes, line: curHeader})
			}
			curBytes = 0
		} else if ln == "" {
			curBytes = 0
		}
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].bytes > sites[j].bytes })
	if len(sites) > maxSites {
		sites = sites[:maxSites]
	}
	out := make([]string, 0, len(sites))
	for _, s := range sites {
		out = append(out, s.line)
	}
	return out
}

type oomEvent struct {
	Key     string
	Process string
	PID     int
	TotalVM uint64
	AnonRSS uint64
	FileRSS uint64
	Raw     string
}

var oomKillRe = regexp.MustCompile(`Killed process (\d+) \(([^)]+)\)(?:.*?total-vm:(\d+)kB)?(?:.*?anon-rss:(\d+)kB)?(?:.*?file-rss:(\d+)kB)?`)

// parseOOMEvents extracts kernel OOM-kill events from dmesg/syslog lines.
func parseOOMEvents(lines []string) []oomEvent {
	var out []oomEvent
	for _, ln := range lines {
		m := oomKillRe.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		vmKB, _ := strconv.ParseUint(m[3], 10, 64)
		anonKB, _ := strconv.ParseUint(m[4], 10, 64)
		fileKB, _ := strconv.ParseUint(m[5], 10, 64)
		out = append(out, oomEvent{
			Key:     fmt.Sprintf("%d:%s:%d", pid, m[2], vmKB),
			Process: m[2],
			PID:     pid,
			TotalVM: vmKB * 1024,
			AnonRSS: anonKB * 1024,
			FileRSS: fileKB * 1024,
			Raw:     strings.TrimSpace(ln),
		})
	}
	return out
}

func (a *App) memoryWatchLoop() {
	go fdWatchLoop()
	lastSelf := time.Time{}
	lastSys := time.Time{}
	seenOOM := map[string]bool{}
	// Seed any pre-existing OOM events from before this process started so we only alert on new ones.
	for _, ev := range parseOOMEvents(readRecentOOMLines()) {
		seenOOM[ev.Key] = true
	}

	tick := time.NewTicker(memWatchInterval)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-a.stopCh:
			return
		}
		if !a.inSite() {
			continue
		}

		// 1. Check for new kernel OOM-kill events.
		for _, ev := range parseOOMEvents(readRecentOOMLines()) {
			if seenOOM[ev.Key] {
				continue
			}
			seenOOM[ev.Key] = true
			body := fmt.Sprintf("Kernel OOM killer terminated %s [PID %d] — requested/virtual %s, anon RSS %s, file RSS %s. Raw: %s",
				ev.Process, ev.PID,
				humanBytes(int64(ev.TotalVM)), humanBytes(int64(ev.AnonRSS)), humanBytes(int64(ev.FileRSS)),
				ev.Raw)
			a.raise("memory", a.node.Name, "Out-of-memory kill on "+a.node.Name, body, "error")
		}

		// 2. Check Action Tunnel's own Go heap / RSS against the soft limit.
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		selfPID := os.Getpid()
		var selfRSS, selfVirt, selfSwap uint64
		for _, p := range procList() {
			if p.PID == selfPID {
				selfRSS = p.Mem
				selfVirt, selfSwap = procMemDetail(selfPID)
				break
			}
		}
		selfHigh := false
		if goMemLimitBytes > 0 {
			thresh := goMemLimitBytes * 85 / 100
			selfHigh = ms.HeapInuse >= thresh || selfRSS >= thresh
		} else {
			selfHigh = ms.HeapInuse >= 2<<30 || selfRSS >= 2<<30
		}
		if selfHigh && time.Since(lastSelf) >= memAlertCooldown {
			lastSelf = time.Now()
			diagPath := filepath.Join(a.dir, "memdiag-latest.txt")
			sites := topHeapSummary(diagPath, 5)
			siteText := "none captured"
			if len(sites) > 0 {
				siteText = strings.Join(sites, "; ")
			}
			body := fmt.Sprintf("Action Tunnel [PID %d] is using high memory: RSS %s, Swap %s, Virt %s (Go HeapInuse %s, HeapAlloc %s, Goroutines %d). Top Go heap sites: %s. Full profile saved to %s",
				selfPID, humanBytes(int64(selfRSS)), humanBytes(int64(selfSwap)), humanBytes(int64(selfVirt)),
				humanBytes(int64(ms.HeapInuse)), humanBytes(int64(ms.HeapAlloc)), runtime.NumGoroutine(),
				siteText, diagPath)
			a.raise("memory", a.node.Name, "High memory use by Action Tunnel on "+a.node.Name, body, "warn")
		}

		// 3. Check system-wide RAM / Swap pressure and identify the offending process.
		total, used := memInfo()
		if total == 0 {
			continue
		}
		ext := memExtra()
		swapTotal, _ := ext["swapTotal"].(uint64)
		swapUsed, _ := ext["swapUsed"].(uint64)
		ramPct := used * 100 / total
		swapPct := uint64(0)
		if swapTotal > 0 {
			swapPct = swapUsed * 100 / swapTotal
		}
		if (ramPct >= 90 || swapPct >= 75) && time.Since(lastSys) >= memAlertCooldown {
			lastSys = time.Now()
			top := topMemProcs(3)
			if len(top) == 0 {
				continue
			}
			offender := top[0]
			var others []string
			for _, p := range top[1:] {
				others = append(others, formatProcMem(p))
			}
			extra := ""
			if offender.PID == selfPID {
				diagPath := filepath.Join(a.dir, "memdiag-latest.txt")
				sites := topHeapSummary(diagPath, 4)
				if len(sites) > 0 {
					extra = " | Go heap sites: " + strings.Join(sites, "; ")
				}
			}
			otherText := ""
			if len(others) > 0 {
				otherText = " | Next: " + strings.Join(others, "; ")
			}
			body := fmt.Sprintf("System memory critical on %s: RAM %s/%s (%d%%), Swap %s/%s (%d%%). Top offender: %s%s%s (Action Tunnel Go HeapAlloc %s, Goroutines %d)",
				a.node.Name,
				humanBytes(int64(used)), humanBytes(int64(total)), ramPct,
				humanBytes(int64(swapUsed)), humanBytes(int64(swapTotal)), swapPct,
				formatProcMem(offender), extra, otherText,
				humanBytes(int64(ms.HeapAlloc)), runtime.NumGoroutine())
			a.raise("memory", a.node.Name, fmt.Sprintf("Low memory on %s (%s)", a.node.Name, offender.Name), body, "warn")
		}
	}
}

func (a *App) hDiagMemory(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	total, used := memInfo()
	diagPath := filepath.Join(a.dir, "memdiag-latest.txt")
	_, diagErr := os.Stat(diagPath)
	writeJSON(w, 200, map[string]any{
		"time":   time.Now().Unix(),
		"pid":    os.Getpid(),
		"system": map[string]any{"total": total, "used": used, "extra": memExtra()},
		"go": map[string]any{
			"limit":      goMemLimitBytes,
			"heapAlloc":  ms.HeapAlloc,
			"heapInuse":  ms.HeapInuse,
			"heapSys":    ms.HeapSys,
			"stackInuse": ms.StackInuse,
			"goroutines": runtime.NumGoroutine(),
			"topSites": parseTopHeapSites(func() []byte {
				var b bytes.Buffer
				if p := rpprof.Lookup("heap"); p != nil {
					_ = p.WriteTo(&b, 1)
				}
				return b.Bytes()
			}(), 10),
		},
		"topProcs": topMemProcs(10),
		"diagFile": func() string {
			if diagErr == nil {
				return diagPath
			}
			return ""
		}(),
	})
}

func (a *App) hDiagPprof(w http.ResponseWriter, r *http.Request, c *Ctx) {
	kind := r.PathValue("kind")
	switch kind {
	case "", "index":
		pprof.Index(w, r)
	case "cmdline":
		pprof.Cmdline(w, r)
	case "profile":
		pprof.Profile(w, r)
	case "symbol":
		pprof.Symbol(w, r)
	case "trace":
		pprof.Trace(w, r)
	default:
		pprof.Handler(kind).ServeHTTP(w, r)
	}
}
