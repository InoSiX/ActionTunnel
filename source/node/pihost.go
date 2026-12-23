package main

// ---------- Pi-hole run by Action Tunnel (0.7.6) ----------
//
// The Pi-hole addon no longer only points at a Pi-hole that already exists: it runs its own
// copy on the device chosen for it, the Primary or the Secondary Cluster Master, for every
// device of the site to use as its DNS server. On that device the service:
//
//   - with Docker (any Linux, Synology Container Manager, Docker Desktop): runs the official
//     pihole/pihole image as the container "actiontunnel-pihole", restarted with the device;
//   - without Docker, on Raspberry Pi OS, Debian or Ubuntu: runs Pi-hole's own unattended
//     installer, with the web interface on port 8053 so it leaves port 80 alone.
//
// The addon screen then talks to it on http://127.0.0.1:8053 with a password made for it.
// VPN clients get it as their DNS server by themselves; the screen says which address to give
// the router so the devices at home use it too.

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	piholeWebPort   = 8053
	piholeContainer = "actiontunnel-pihole"
)

// hostedDir: where hosted addons keep their data (set from the App's data directory).
var hostedDir string

// piholeUpstream: "ip:53" of the site's hosted Pi-hole, for the VPN's DNS (empty: none).
var piholeUpstream atomic.Value

type piholeHost struct {
	*piholeConn
	conf piConf
	mu   sync.Mutex
	// phase: checking, installing, starting, running, error
	phase, detail, how string
	busy               bool
	lastTry            time.Time
}

func newPiholeHosted(s map[string]string) *piholeHost {
	set := map[string]string{"url": fmt.Sprintf("http://127.0.0.1:%d", piholeWebPort), "pass": s["pass"]}
	return &piholeHost{piholeConn: newPihole(set), conf: piConf{Pass: s["pass"], Upstream: s["upstream"], Bind: s["bind"]}, phase: "checking"}
}

func (h *piholeHost) state() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.phase, h.detail
}

func (h *piholeHost) set(phase, detail string) {
	h.mu.Lock()
	h.phase, h.detail = phase, detail
	h.mu.Unlock()
}

// answers: Pi-hole's web server answers on its port here.
func piholeAnswers() bool {
	cl := &http.Client{Timeout: 3 * time.Second}
	resp, err := cl.Get(fmt.Sprintf("http://127.0.0.1:%d/api/auth", piholeWebPort))
	if err != nil {
		resp, err = cl.Get(fmt.Sprintf("http://127.0.0.1:%d/admin/", piholeWebPort))
		if err != nil {
			return false
		}
	}
	resp.Body.Close()
	return true
}

func dockerPath() string {
	if p, err := exec.LookPath("docker"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/local/bin/docker", "/usr/bin/docker", `C:\Program Files\Docker\Docker\resources\bin\docker.exe`} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// ensure starts (or installs) Pi-hole in the background; the screen shows how it goes.
func (h *piholeHost) ensure() {
	h.mu.Lock()
	if h.busy || (h.phase == "error" && time.Since(h.lastTry) < 5*time.Minute) {
		h.mu.Unlock()
		return
	}
	h.busy, h.lastTry = true, time.Now()
	h.mu.Unlock()
	go func() {
		defer func() { h.mu.Lock(); h.busy = false; h.mu.Unlock() }()
		d := ""
		if !needsHelper() {
			d = dockerPath()
		}
		if piholeAnswers() {
			// settings the wizard changed since it was set up are applied first
			if ph, _ := h.state(); ph != "running" {
				if err := h.apply(d); err != nil {
					h.set("error", err.Error())
					return
				}
			}
			h.set("running", "")
			return
		}
		if h.conf.Pass == "" {
			h.set("error", "This addon has no Pi-hole password yet. Open its settings and save them once.")
			return
		}
		var err error
		switch {
		case needsHelper():
			h.how = "docker"
			h.set("installing", "Installing Pi-hole in Container Manager (a few minutes the first time)…")
			var r dsmHelperResp
			r, err = dsmHelperCallFor(hostedDir, h.helperReq(), 20*time.Minute)
			if err != nil {
				err = errors.New("On Synology, Pi-hole is installed by the Action Tunnel helper task, which is not running. Run the configuration wizard.")
			} else if !r.OK && strings.Contains(r.Error, "unknown helper") {
				err = errors.New("The Action Tunnel helper task runs the previous version: restart the NAS, or end the task and run it again.")
			} else if !r.OK {
				err = errors.New(orDefault(r.Error, "the helper could not start Pi-hole"))
			}
		case d != "":
			h.how = "docker"
			dir := filepath.Join(hostedDir, "pihole")
			os.MkdirAll(filepath.Join(dir, "etc"), 0o755)
			err = piDockerUp(d, h.conf, filepath.Join(dir, "etc"), h.set)
		case runtime.GOOS == "linux" && fileExists("/etc/debian_version"):
			h.how = "native"
			err = h.native()
		default:
			err = errors.New("Pi-hole runs on Linux. This device has no Docker to run it in: install Docker (on Windows, Docker Desktop), or make a Raspberry Pi or other Linux device the Primary or Secondary Cluster Master and choose it here.")
		}
		if err != nil {
			h.set("error", err.Error())
			return
		}
		h.set("starting", "Waiting for Pi-hole to answer…")
		for i := 0; i < 60; i++ {
			if piholeAnswers() {
				h.set("running", "")
				logf("pihole: running (%s)", h.how)
				return
			}
			time.Sleep(2 * time.Second)
		}
		h.set("error", "Pi-hole was set up but does not answer on port 8053. Its log: "+piholeLogHint(h.how))
	}()
}

// apply brings an answering Pi-hole of ours up to date with the addon's settings (d: Docker).
func (h *piholeHost) apply(d string) error {
	switch {
	case needsHelper():
		// does nothing when the container is up to date; without the helper it stays as it is
		dsmHelperCallFor(hostedDir, h.helperReq(), 20*time.Minute)
	case d != "":
		if exists, _, stale := piContainer(d, h.conf); exists && stale {
			h.how = "docker"
			return piDockerUp(d, h.conf, filepath.Join(hostedDir, "pihole", "etc"), h.set)
		}
	case runtime.GOOS == "linux" && h.conf.Upstream != "":
		h.nativeUpstream()
	}
	return nil
}

func (h *piholeHost) helperReq() dsmHelperReq {
	return dsmHelperReq{Op: "pihole_up", Pass: h.conf.Pass, Upstream: h.conf.Upstream, Bind: h.conf.Bind}
}

func piholeLogHint(how string) string {
	if how == "docker" {
		return "docker logs " + piholeContainer
	}
	return "journalctl -u pihole-FTL"
}

func (h *piholeHost) native() error {
	if fileExists("/usr/local/bin/pihole") || fileExists("/usr/bin/pihole") {
		// installed before (by us or by hand): make sure it runs, on our port, with our password
		h.set("starting", "Starting Pi-hole…")
		runCmd(60*time.Second, "pihole", "setpassword", h.conf.Pass)
		runCmd(30*time.Second, "pihole-FTL", "--config", "webserver.port", fmt.Sprintf("%d", piholeWebPort))
		h.nativeUpstream()
		runCmd(60*time.Second, "systemctl", "restart", "pihole-FTL")
		return nil
	}
	if err := port53Error(listenersOn(53), ""); err != nil {
		return err
	}
	if _, err := exec.LookPath("curl"); err != nil {
		return fmt.Errorf("installing Pi-hole needs curl: sudo apt install curl")
	}
	h.set("installing", "Installing Pi-hole with its own installer (a few minutes)…")
	// Pi-hole 6 reads its settings from pihole.toml; with it in place the installer asks nothing
	os.MkdirAll("/etc/pihole", 0o755)
	if !fileExists("/etc/pihole/pihole.toml") {
		toml := fmt.Sprintf("[dns]\n  upstreams = [%s]\n  listeningMode = \"ALL\"\n\n[webserver]\n  port = \"%d\"\n", upstreamList(h.conf.Upstream), piholeWebPort)
		if err := os.WriteFile("/etc/pihole/pihole.toml", []byte(toml), 0o644); err != nil {
			return err
		}
	}
	out, err := runCmd(30*time.Minute, "bash", "-c", "curl -sSL https://install.pi-hole.net | PIHOLE_SKIP_OS_CHECK=true bash /dev/stdin --unattended")
	if err != nil {
		return fmt.Errorf("the Pi-hole installer stopped: %s", lastLine(out))
	}
	runCmd(60*time.Second, "pihole", "setpassword", h.conf.Pass)
	h.nativeUpstream()
	return nil
}

// upstreamList: the upstream servers as pihole.toml writes a list.
func upstreamList(key string) string {
	u := piUpstreams[key]
	if u == nil {
		u = []string{"1.1.1.1", "9.9.9.9"}
	}
	return `"` + strings.Join(u, `", "`) + `"`
}

func (h *piholeHost) nativeUpstream() {
	if piUpstreams[h.conf.Upstream] != nil {
		runCmd(30*time.Second, "pihole-FTL", "--config", "dns.upstreams", "["+upstreamList(h.conf.Upstream)+"]")
	}
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(l) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(l[i]); t != "" {
			if len(t) > 300 {
				t = t[:300]
			}
			return t
		}
	}
	return "no output"
}

func localTZ() string {
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(b))
	}
	if t, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(t, "zoneinfo/"); i >= 0 {
			return t[i+9:]
		}
	}
	return "UTC"
}

// piholeLANAddrs: the addresses the other devices give as their DNS server.
func piholeLANAddrs() []string {
	out := []string{}
	for _, n := range localNets() {
		if !strings.HasPrefix(n.IP, "100.88.") && !strings.Contains(n.IP, ":") {
			out = append(out, n.IP)
		}
	}
	return out
}

func (h *piholeHost) View() (*ConnView, error) {
	h.ensure()
	ph, det := h.state()
	if ph != "running" {
		if ph == "error" {
			return nil, fmt.Errorf("%s", det)
		}
		lab := map[string]string{"checking": "Checking", "installing": "Installing", "starting": "Starting"}[ph]
		if det == "" {
			det = "Looking for Pi-hole on this device…"
		}
		return &ConnView{Status: lab + "…", Tiles: []map[string]any{{"label": "Pi-hole", "value": det}},
			Raw: map[string]any{"hosted": true, "phase": ph}}, nil
	}
	v, err := h.piholeConn.View()
	if err != nil {
		return nil, err
	}
	dns := piholeLANAddrs()
	if h.conf.Bind != "" {
		dns = []string{h.conf.Bind}
	}
	addrs := strings.Join(dns, ", ")
	v.Tiles = append([]map[string]any{{"label": "DNS server for your devices", "value": addrs}}, v.Tiles...)
	if v.Raw == nil {
		v.Raw = map[string]any{}
	}
	v.Raw["hosted"], v.Raw["dns"], v.Raw["how"] = true, dns, h.how
	return v, nil
}

func (h *piholeHost) Poll() ([]connEvent, error) {
	if ph, _ := h.state(); ph != "running" {
		h.ensure()
		return nil, nil
	}
	return h.piholeConn.Poll()
}

// piholeDNSLocked: where the VPN sends name lookups while the site runs a Pi-hole.
// Caller holds a.mu.
func (a *App) piholeDNSLocked() string {
	for _, rr := range a.recList("connector") {
		c := decode[ConnRec](rr)
		if c == nil || c.Type != "pihole" || c.Settings["hosted"] != "1" {
			continue
		}
		host := a.connectorHost(*c)
		if b := c.Settings["bind"]; b != "" { // it answers on that address only
			return net.JoinHostPort(b, "53")
		}
		if host == a.node.NodeID {
			return "127.0.0.1:53"
		}
		if n := decode[NodeRec](a.recGet("node", host)); n != nil {
			for _, ni := range n.Nets {
				if ni.IP != "" && !strings.Contains(ni.IP, ":") && !strings.HasPrefix(ni.IP, "100.88.") {
					return net.JoinHostPort(ni.IP, "53")
				}
			}
		}
	}
	return ""
}
