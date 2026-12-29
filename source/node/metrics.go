package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Sensor struct {
	HW    string  `json:"hw"`
	Name  string  `json:"name"`
	Kind  string  `json:"kind"` // temp, fan, load, power, volt, clock, data, level, throughput, control
	Value float64 `json:"value"`
}

type Disk struct {
	Name  string  `json:"name"`
	Label string  `json:"label,omitempty"`
	FS    string  `json:"fs,omitempty"`
	Total uint64  `json:"total"`
	Free  uint64  `json:"free"`
	Read  float64 `json:"read"`  // bytes/s
	Write float64 `json:"write"` // bytes/s
}

type PhysDisk struct {
	Name   string  `json:"name"`
	Model  string  `json:"model,omitempty"`
	Media  string  `json:"media,omitempty"`
	Size   uint64  `json:"size"`
	Health string  `json:"health"` // healthy, warning, failing, unknown
	Temp   float64 `json:"temp,omitempty"`
	Wear   float64 `json:"wear,omitempty"`
	Hours  float64 `json:"hours,omitempty"`
	Detail string  `json:"detail,omitempty"`
}

type AdapterStat struct {
	Name  string  `json:"name"`
	RX    uint64  `json:"-"`
	TX    uint64  `json:"-"`
	RXps  float64 `json:"rx"`
	TXps  float64 `json:"tx"`
	Speed uint64  `json:"speed"` // bits/s
	Up    bool    `json:"up"`
	WiFi  string  `json:"wifi,omitempty"`
}

type HistPoint struct {
	T    int64   `json:"t"`
	CPU  float32 `json:"cpu"`
	Mem  float32 `json:"mem"`
	Temp float32 `json:"temp"`
	RX   float32 `json:"rx"`
	TX   float32 `json:"tx"`
	GPU  float32 `json:"gpu"`
}

type Metrics struct {
	a  *App
	mu sync.Mutex

	cpu      float64
	cores    []float64
	cpuHist  []float64
	rx, tx   float64
	adapters []AdapterStat
	disks    []Disk
	sensors  []Sensor
	phys     []PhysDisk
	sys      map[string]any
	wake     string
	wakeWhy  string
	viewed   time.Time

	prevIdle, prevTot uint64
	prevCores         [][2]uint64
	prevAd            map[string][2]uint64
	prevIO            map[string][2]uint64
	prevAt            time.Time

	hist    []HistPoint
	acc     HistPoint
	accN    int
	accMin  int64
	helperS []Sensor
	helperT time.Time

	paceMu   sync.Mutex
	paceSec  int       // seconds between the Windows sensor helper's readings
	paceWant int       // what it should be
	paceIn   io.Writer // the helper's input; nil while it is not running
}

// Sensors are read this often (seconds) while someone looks at Monitor, and this often
// otherwise: the service itself only takes a sample every 15 seconds then.
const sensorFast, sensorSlow = 2, 15

// paceSensors tells the sensor helper how often to read. A helper that ignores its input
// (an older one) keeps the pace it was started with.
func (m *Metrics) paceSensors(sec int) {
	m.paceMu.Lock()
	defer m.paceMu.Unlock()
	m.paceWant = sec
	if m.paceIn != nil && m.paceSec != sec {
		if _, err := fmt.Fprintln(m.paceIn, sec); err == nil {
			m.paceSec = sec
		}
	}
}

func (m *Metrics) sensorInput(w io.Writer, sec int) {
	m.paceMu.Lock()
	defer m.paceMu.Unlock()
	m.paceIn, m.paceSec = w, sec
}

func newMetrics(a *App) *Metrics {
	m := &Metrics{a: a, prevAd: map[string][2]uint64{}, prevIO: map[string][2]uint64{}, sys: map[string]any{}}
	var h []HistPoint
	if a.vault.Load("history.dat", &h) == nil {
		m.hist = h
	}
	return m
}

func (m *Metrics) saveHistory() {
	m.mu.Lock()
	h := append([]HistPoint{}, m.hist...)
	m.mu.Unlock()
	m.a.vault.Save("history.dat", h)
}

func (m *Metrics) run() {
	go m.sensorHelper()
	go m.pawnWatch()
	go m.slowLoop()
	lastSave := time.Now()
	for {
		m.sample()
		if time.Since(lastSave) > 10*time.Minute {
			m.saveHistory()
			lastSave = time.Now()
		}
		m.mu.Lock()
		watched := time.Since(m.viewed) < 30*time.Second
		m.mu.Unlock()
		m.a.mu.Lock()
		d := time.Duration(m.a.node.SampleSec) * time.Second
		m.a.mu.Unlock()
		if !watched {
			d = sensorSlow * time.Second
			m.paceSensors(sensorSlow)
		} else {
			m.paceSensors(sensorFast)
		}
		time.Sleep(d)
	}
}

func (m *Metrics) sample() {
	now := time.Now()
	idle, tot, err := cpuTimes()
	cores := perCoreTimes()
	ads := netAdapters()
	io := diskIO()
	disks := diskList()
	var sens []Sensor
	if runtime.GOOS == "windows" {
		m.mu.Lock()
		// 0.7.2: the last readings stay for two minutes while the helper restarts, instead of
		// the page saying "needs PawnIO" every time the helper was slow or restarted
		if time.Since(m.helperT) < 2*time.Minute {
			sens = m.helperS
		}
		m.mu.Unlock()
	} else {
		sens = sensors()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dt := now.Sub(m.prevAt).Seconds()
	if err == nil && m.prevTot != 0 && tot > m.prevTot && idle >= m.prevIdle {
		m.cpu = 100 * (1 - float64(idle-m.prevIdle)/float64(tot-m.prevTot))
		if m.cpu < 0 {
			m.cpu = 0
		}
		m.cpuHist = append(m.cpuHist, m.cpu)
		if len(m.cpuHist) > 60 {
			m.cpuHist = m.cpuHist[len(m.cpuHist)-60:]
		}
	}
	m.prevIdle, m.prevTot = idle, tot
	if len(cores) > 0 && len(cores) == len(m.prevCores) {
		m.cores = make([]float64, len(cores))
		for i, c := range cores {
			if c[1] > m.prevCores[i][1] && c[0] >= m.prevCores[i][0] {
				di, dtot := c[0]-m.prevCores[i][0], c[1]-m.prevCores[i][1]
				v := 100 * (1 - float64(di)/float64(dtot))
				if v < 0 {
					v = 0
				}
				m.cores[i] = v
			}
		}
	} else if runtime.GOOS == "windows" {
		m.cores = nil
		for _, s := range sens {
			if s.Kind == "load" && len(s.Name) > 9 && s.Name[:9] == "CPU Core " {
				m.cores = append(m.cores, s.Value)
			}
		}
	}
	m.prevCores = cores
	var rx, tx float64
	for i := range ads {
		p, ok := m.prevAd[ads[i].Name]
		if ok && dt > 0 {
			ads[i].RXps = float64(subCounter(ads[i].RX, p[0])) / dt
			ads[i].TXps = float64(subCounter(ads[i].TX, p[1])) / dt
		}
		m.prevAd[ads[i].Name] = [2]uint64{ads[i].RX, ads[i].TX}
		rx += ads[i].RXps
		tx += ads[i].TXps
	}
	m.adapters, m.rx, m.tx = ads, rx, tx
	for i := range disks {
		if c, ok := io[disks[i].Name]; ok {
			if p, ok := m.prevIO[disks[i].Name]; ok && dt > 0 {
				disks[i].Read = float64(subCounter(c[0], p[0])) / dt
				disks[i].Write = float64(subCounter(c[1], p[1])) / dt
			}
			m.prevIO[disks[i].Name] = c
		}
	}
	if runtime.GOOS == "windows" {
		// throughput from the sensor helper
		for i := range disks {
			for _, s := range sens {
				if s.Kind == "throughput" && s.HW == disks[i].Name {
					if s.Name == "Read Rate" {
						disks[i].Read = s.Value
					} else if s.Name == "Write Rate" {
						disks[i].Write = s.Value
					}
				}
			}
		}
	}
	m.disks = disks
	for i := range sens { // Linux sensors too
		sens[i].Value = finite(sens[i].Value)
	}
	m.cpu = finite(m.cpu)
	m.sensors = sens
	m.prevAt = now
	// minute history
	total, used := memInfo()
	mp := 0.0
	if total > 0 {
		mp = 100 * float64(used) / float64(total)
	}
	maxT, gpu := 0.0, 0.0
	for _, s := range sens {
		if s.Kind == "temp" && s.Value > maxT && s.Value < 150 {
			maxT = s.Value
		}
		if s.Kind == "load" && (s.Name == "GPU Core" || s.Name == "D3D 3D") && s.Value > gpu {
			gpu = s.Value
		}
	}
	min := now.Unix() / 60
	if m.accMin != 0 && min != m.accMin && m.accN > 0 {
		n := float32(m.accN)
		m.hist = append(m.hist, HistPoint{T: m.accMin * 60, CPU: m.acc.CPU / n, Mem: m.acc.Mem / n, Temp: m.acc.Temp / n, RX: m.acc.RX / n, TX: m.acc.TX / n, GPU: m.acc.GPU / n})
		m.acc, m.accN = HistPoint{}, 0
		m.a.mu.Lock()
		days := m.a.node.HistoryDays
		m.a.mu.Unlock()
		cut := now.Unix() - int64(days)*86400
		i := 0
		for i < len(m.hist) && m.hist[i].T < cut {
			i++
		}
		if i > 0 {
			m.hist = append([]HistPoint{}, m.hist[i:]...)
		}
	}
	m.accMin = min
	m.acc.CPU += float32(m.cpu)
	m.acc.Mem += float32(mp)
	m.acc.Temp += float32(maxT)
	m.acc.RX += float32(rx)
	m.acc.TX += float32(tx)
	m.acc.GPU += float32(gpu)
	m.accN++
}

// subCounter returns cur-prev, or 0 when a counter reset/decreased.
func subCounter(cur, prev uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}

// slowLoop refreshes things that are expensive to read. Drive health and wake readiness
// start PowerShell (and may wake a disk), so they are read once, when first set up, and after
// that only on request ("Check again"), or once a day for drive health while an alert on it
// is turned on.
func (m *Metrics) slowLoop() {
	var saved hwCheck
	if m.a.vault != nil {
		m.a.vault.Load(hwCheckFile, &saved)
	}
	if saved.At > 0 {
		m.mu.Lock()
		m.phys = saved.Phys
		m.mu.Unlock()
		m.setWake(saved.Wake, saved.Why)
	} else {
		m.checkHardware(&saved, true)
	}
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for {
		sys := systemInfo()
		m.mu.Lock()
		m.sys = sys
		m.mu.Unlock()
		select {
		case <-t.C:
			if time.Since(time.Unix(saved.At, 0)) > 24*time.Hour && m.a.wantsDriveHealth() {
				m.checkHardware(&saved, false)
			}
		case done := <-recheckHardware:
			m.checkHardware(&saved, true)
			close(done)
		}
	}
}

const hwCheckFile = "hwcheck.dat"

type hwCheck struct {
	At   int64
	Phys []PhysDisk
	Wake string
	Why  string
}

// recheckHardware carries "Check again" to slowLoop; the channel sent is closed when done.
var recheckHardware = make(chan chan struct{})

// checkHardware reads the drives' health, and with wake the wake readiness too.
func (m *Metrics) checkHardware(saved *hwCheck, wake bool) {
	if phys := physDisks(); phys != nil {
		saved.Phys = phys
	}
	if wake {
		r := wolReadiness()
		if r.Summary != "" {
			saved.Wake, saved.Why = r.Summary, r.Why
		}
	}
	saved.At = time.Now().Unix()
	m.mu.Lock()
	m.phys = saved.Phys
	m.mu.Unlock()
	if ow, oy := m.getWake(); saved.Wake != "" && (saved.Wake != ow || saved.Why != oy) {
		m.setWake(saved.Wake, saved.Why)
		m.a.mu.Lock()
		m.a.publishSelfLocked()
		m.a.mu.Unlock()
	}
	if m.a.vault != nil {
		m.a.vault.Save(hwCheckFile, saved)
	}
}

// wantsDriveHealth: an alert on drive health is turned on for this device.
func (a *App) wantsDriveHealth() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, rr := range a.recList("alert") {
		if al := decode[AlertRec](rr); al != nil && al.Enabled && al.Type == "smart" && (al.Node == "*" || al.Node == a.node.NodeID) {
			return true
		}
	}
	return false
}

// hRecheck: POST /api/recheck reads this device's drive health and wake readiness again.
func (a *App) hRecheck(w http.ResponseWriter, r *http.Request, c *Ctx) {
	done := make(chan struct{})
	deadline := time.After(90 * time.Second)
	select {
	case recheckHardware <- done:
	case <-deadline:
		fail(w, 503, "still starting; try again in a minute")
		return
	}
	select {
	case <-done:
	case <-deadline:
	}
	okJSON(w)
}

// parseSensorLine decodes one JSON line from ActionTunnel.Sensors.exe, skipping any
// individual sensor sample that fails to decode or carries a missing/non-finite reading.
func parseSensorLine(line []byte) ([]Sensor, bool) {
	var msg struct {
		Sensors []json.RawMessage `json:"sensors"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Sensors == nil {
		return nil, false
	}
	live := make([]Sensor, 0, len(msg.Sensors))
	for _, raw := range msg.Sensors {
		var s struct {
			HW    string   `json:"hw"`
			Name  string   `json:"name"`
			Kind  string   `json:"kind"`
			Value *float64 `json:"value"`
		}
		if json.Unmarshal(raw, &s) != nil || s.Value == nil {
			continue
		}
		if math.IsNaN(*s.Value) || math.IsInf(*s.Value, 0) {
			continue // a reading JSON cannot carry (0.6.6)
		}
		sens := Sensor{HW: s.HW, Name: s.Name, Kind: s.Kind, Value: *s.Value}
		if !notLive(sens) {
			live = append(live, sens)
		}
	}
	return live, true
}

// sensorHelper runs ActionTunnel.Sensors.exe (LibreHardwareMonitor) on Windows and reads its JSON lines.
func (m *Metrics) sensorHelper() {
	if runtime.GOOS != "windows" {
		return
	}
	p := filepath.Join(m.a.exeDir, "ActionTunnel.Sensors.exe")
	quick := 0
	for {
		started := time.Now()
		if _, err := os.Stat(p); err != nil {
			time.Sleep(60 * time.Second)
			continue
		}
		m.paceMu.Lock()
		pace := m.paceWant
		m.paceMu.Unlock()
		if pace == 0 {
			pace = sensorFast // the first readings come quickly
		}
		cmd := exec.Command(p, "--interval", strconv.Itoa(pace))
		hideWindow(cmd)
		out, err := cmd.StdoutPipe()
		in, inErr := cmd.StdinPipe()
		if err != nil || inErr != nil || cmd.Start() != nil {
			time.Sleep(60 * time.Second)
			continue
		}
		sensorCmd.Store(cmd)
		m.sensorInput(in, pace)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 4<<20)
		for sc.Scan() {
			if live, ok := parseSensorLine(sc.Bytes()); ok {
				m.mu.Lock()
				m.helperS, m.helperT = live, time.Now()
				m.mu.Unlock()
			}
		}
		cmd.Wait()
		m.sensorInput(nil, 0)
		sensorCmd.Store((*exec.Cmd)(nil))
		if pawnRestart.Swap(false) {
			logf("sensor helper restarted: PawnIO was installed")
			time.Sleep(2 * time.Second)
			continue
		}
		// quick restarts first, then slower (0.7.2: 30 s each time left Monitor without readings)
		quick++
		wait := 5 * time.Second
		if quick > 3 {
			wait = 30 * time.Second
		}
		if time.Since(started) > 10*time.Minute {
			quick, wait = 0, 3*time.Second
		}
		logf("sensor helper stopped; restarting in %v", wait)
		time.Sleep(wait)
	}
}

var (
	sensorCmd   atomic.Value // *exec.Cmd of the running sensor helper
	pawnRestart atomic.Bool
)

// pawnWatch notices PawnIO being installed (or removed) on Windows: the sensor helper
// opens the driver only when it starts, so it is restarted, and the device record is
// published at once so every app sees the new state (0.6.2; before, the status stayed
// "missing" until the service restarted).
func (m *Metrics) pawnWatch() {
	if runtime.GOOS != "windows" {
		return
	}
	last := pawnIOState()
	for {
		time.Sleep(10 * time.Second)
		cur := pawnIOState()
		if cur == last {
			continue
		}
		logf("PawnIO: %s -> %s", last, cur)
		last = cur
		if c, _ := sensorCmd.Load().(*exec.Cmd); c != nil && c.Process != nil {
			pawnRestart.Store(true)
			c.Process.Kill()
		}
		m.a.mu.Lock()
		m.a.publishSelfLocked()
		m.a.mu.Unlock()
		select {
		case m.a.syncNow <- struct{}{}:
		default:
		}
	}
}

// The Wake-on-LAN summary has its own lock: it is read while a.mu is held
// (publishSelfLocked), and m.mu is sometimes held while taking a.mu.
var wakeMu sync.Mutex

func (m *Metrics) getWakeSafe() (string, string) {
	if m == nil {
		return "", ""
	}
	return m.getWake()
}

func (m *Metrics) setWake(s, why string) { wakeMu.Lock(); m.wake, m.wakeWhy = s, why; wakeMu.Unlock() }
func (m *Metrics) getWake() (string, string) {
	wakeMu.Lock()
	defer wakeMu.Unlock()
	return m.wake, m.wakeWhy
}

// notLive drops readings that are fixed limits, not measurements: drives report their
// "Warning" and "Critical" temperatures, CPUs a "Distance to TjMax".
var limitName = regexp.MustCompile(`(?i)warning|critical|limit|threshold|distance|tjmax|trip`)

func notLive(s Sensor) bool {
	return (s.Kind == "temp" || s.Kind == "fan") && limitName.MatchString(s.Name)
}

func (m *Metrics) snapshot() map[string]any {
	wk, wy := m.getWake()
	total, used := memInfo()
	host, _ := os.Hostname()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.viewed = time.Now()
	go m.paceSensors(sensorFast)
	a := m.a
	a.mu.Lock()
	name, id, kind := a.node.Name, a.node.NodeID, a.node.Kind
	a.mu.Unlock()
	pawn, stale := pawnIOState(), false
	if runtime.GOOS == "windows" {
		stale = time.Since(m.helperT) > 20*time.Second // m.mu is held
	}
	return map[string]any{
		"node": id, "name": name, "kind": kind, "host": host, "os": osName(), "arch": runtime.GOARCH, "threads": runtime.NumCPU(),
		"cpuName": cpuName(), "uptime": uptimeSec(), "cpu": m.cpu, "cores": m.cores, "cpuHist": append([]float64{}, m.cpuHist...),
		"memTotal": total, "memUsed": used, "mem": memExtra(), "rx": m.rx, "tx": m.tx, "adapters": m.adapters, "disks": m.disks,
		"physDisks": m.phys, "sensors": m.sensors, "sys": m.sys, "nets": localNets(), "wake": wk, "wakeWhy": wy,
		"sensorDriver": runtime.GOOS != "windows" || len(m.sensors) > 0 || pawn == "ok", "pawnio": pawn, "sensorStale": stale,
		"caps": caps(kind), "time": time.Now().Unix(), "warnings": currentLimits(),
	}
}

func (a *App) hMetrics(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, a.met.snapshot())
}

func (a *App) hHistory(w http.ResponseWriter, r *http.Request, c *Ctx) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 {
		hours = 24
	}
	cut := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
	a.met.mu.Lock()
	pts := []HistPoint{}
	for _, p := range a.met.hist {
		if p.T >= cut {
			pts = append(pts, p)
		}
	}
	a.met.mu.Unlock()
	// thin out to about 300 points
	if step := len(pts) / 300; step > 1 {
		th := []HistPoint{}
		for i := 0; i < len(pts); i += step {
			agg := HistPoint{T: pts[i].T}
			n := 0
			for j := i; j < i+step && j < len(pts); j++ {
				agg.CPU += pts[j].CPU
				agg.Mem += pts[j].Mem
				agg.Temp += pts[j].Temp
				agg.RX += pts[j].RX
				agg.TX += pts[j].TX
				agg.GPU += pts[j].GPU
				n++
			}
			f := float32(n)
			agg.CPU, agg.Mem, agg.Temp, agg.RX, agg.TX, agg.GPU = agg.CPU/f, agg.Mem/f, agg.Temp/f, agg.RX/f, agg.TX/f, agg.GPU/f
			th = append(th, agg)
		}
		pts = th
	}
	writeJSON(w, 200, map[string]any{"points": pts, "hours": hours})
}

// caps lists what this node can do, so clients hide what it cannot.
func caps(kind string) []string {
	c := []string{"metrics", "files", "transfers", "tools", "storage", "connectors", "scripts", "schedules"}
	if kind == "agent" && runtime.GOOS != "windows" {
		c = append(c, "agent")
		if os.Geteuid() == 0 {
			c = append(c, "processes", "services", "power")
		} else if osName() == "synology" {
			// 0.9.2: restart and shut down through DSM (power_dsm.go)
			c = append(c, "power", "dsmpower")
		}
		// 0.8.9: a Raspberry Pi or Linux PC runs as the agent (the .deb's service), so it
		// never said "remote" and Windows devices offered no VNC button for it, even with
		// its VNC server on
		if o := osName(); o == "linux" || o == "raspberrypi" {
			c = append(c, "remote")
		}
		if haveBrowser() { // 0.9.4: website downloads through a hidden browser
			c = append(c, "browser")
		}
		return c
	}
	c = append(c, "processes", "services", "power", "eventlog")
	if runtime.GOOS == "windows" {
		c = append(c, "startup", "updates", "wolcheck", "sensors-driver", "shares", "remote")
	} else if osName() == "linux" || osName() == "raspberrypi" {
		c = append(c, "remote") // VNC
	}
	if haveBrowser() { // 0.9.4: website downloads through a hidden browser
		c = append(c, "browser")
	}
	return c
}

// webUI is the device's own management page: the configured address, or DSM's
// on a Synology (from synoinfo.conf, https port first).
func (a *App) webUI() string {
	if u := strings.TrimSpace(a.node.WebUI); u != "" {
		return normalizeURL(u)
	}
	if osName() != "synology" {
		return ""
	}
	ip := ""
	for _, n := range localNets() {
		if n.IP != "" {
			ip = n.IP
			break
		}
	}
	if ip == "" {
		return ""
	}
	conf := map[string]string{}
	for _, f := range []string{"/etc/synoinfo.conf", "/etc.defaults/synoinfo.conf"} {
		if b, err := os.ReadFile(f); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if k, v, ok := strings.Cut(l, "="); ok {
					conf[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
				}
			}
			break
		}
	}
	// which of DSM's two interfaces the apps open (0.6.3): chosen in Settings, else HTTPS when DSM has it on
	sp := conf["secure_admin_port"]
	if sp == "" {
		sp = "5001"
	}
	if a.node.WebUIScheme == "https" || (a.node.WebUIScheme == "" && conf["secure_admin_port"] != "" && conf["enable_https"] != "no") {
		return "https://" + net.JoinHostPort(ip, sp)
	}
	p := conf["admin_port"]
	if p == "" {
		p = "5000"
	}
	return "http://" + net.JoinHostPort(ip, p)
}
