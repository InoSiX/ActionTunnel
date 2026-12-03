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
	pass string
	mu   sync.Mutex
	// phase: checking, installing, starting, running, error
	phase, detail, how string
	busy               bool
	lastTry            time.Time
}

func newPiholeHosted(s map[string]string) *piholeHost {
	set := map[string]string{"url": fmt.Sprintf("http://127.0.0.1:%d", piholeWebPort), "pass": s["pass"]}
	return &piholeHost{piholeConn: newPihole(set), pass: s["pass"], phase: "checking"}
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

// port53Free: nothing else answers DNS here (Pi-hole needs port 53).
func port53Free() error {
	c, err := net.ListenPacket("udp", ":53")
	if err != nil {
		hint := ""
		if fileExists("/run/systemd/resolve/stub-resolv.conf") {
			hint = " On Ubuntu this is usually systemd-resolved: set DNSStubListener=no in /etc/systemd/resolved.conf and restart it."
		} else if runtime.GOOS == "windows" {
			hint = " On Windows, Internet Connection Sharing or a DNS server role may hold it."
		}
		return fmt.Errorf("port 53 (DNS) is already in use on this device, so Pi-hole cannot answer there.%s", hint)
	}
	c.Close()
	return nil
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
		if piholeAnswers() {
			h.set("running", "")
			return
		}
		if h.pass == "" {
			h.set("error", "This addon has no Pi-hole password yet. Open its settings and save them once.")
			return
		}
		if d := dockerPath(); d != "" {
			h.how = "docker"
			if err := h.docker(d); err != nil {
				h.set("error", err.Error())
				return
			}
		} else if runtime.GOOS == "linux" && fileExists("/etc/debian_version") {
			h.how = "native"
			if err := h.native(); err != nil {
				h.set("error", err.Error())
				return
			}
		} else {
			h.set("error", "Pi-hole runs on Linux. This device has no Docker to run it in: install Docker (on Windows, Docker Desktop; on Synology, Container Manager), or make a Raspberry Pi or other Linux device the Primary or Secondary Cluster Master and choose it here.")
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

func piholeLogHint(how string) string {
	if how == "docker" {
		return "docker logs " + piholeContainer
	}
	return "journalctl -u pihole-FTL"
}

func (h *piholeHost) docker(d string) error {
	if out, err := runCmd(15*time.Second, d, "inspect", "-f", "{{.State.Running}}", piholeContainer); err == nil {
		if strings.TrimSpace(out) == "true" {
			return nil
		}
		h.set("starting", "Starting the Pi-hole container…")
		if out, err := runCmd(60*time.Second, d, "start", piholeContainer); err != nil {
			return fmt.Errorf("the Pi-hole container did not start: %s", strings.TrimSpace(out))
		}
		return nil
	}
	if err := port53Free(); err != nil {
		return err
	}
	h.set("installing", "Downloading Pi-hole (the pihole/pihole image, about 100 MB)…")
	if out, err := runCmd(15*time.Minute, d, "pull", "pihole/pihole:latest"); err != nil {
		return fmt.Errorf("Pi-hole could not be downloaded: %s", lastLine(out))
	}
	dir := filepath.Join(hostedDir, "pihole")
	os.MkdirAll(filepath.Join(dir, "etc"), 0o755)
	args := []string{"run", "-d", "--name", piholeContainer, "--restart", "unless-stopped",
		"-e", "FTLCONF_webserver_api_password=" + h.pass, "-e", "FTLCONF_dns_listeningMode=all",
		"-e", "TZ=" + localTZ(), "-v", filepath.Join(dir, "etc") + ":/etc/pihole"}
	if runtime.GOOS == "linux" {
		// the host's network: Pi-hole sees each device's own address (its client list works)
		args = append(args, "--network", "host", "-e", fmt.Sprintf("FTLCONF_webserver_port=%d", piholeWebPort), "--cap-add", "NET_ADMIN")
	} else {
		args = append(args, "-p", "53:53/tcp", "-p", "53:53/udp", "-p", fmt.Sprintf("%d:80/tcp", piholeWebPort))
	}
	args = append(args, "pihole/pihole:latest")
	h.set("starting", "Starting Pi-hole…")
	if out, err := runCmd(2*time.Minute, d, args...); err != nil {
		return fmt.Errorf("the Pi-hole container did not start: %s", lastLine(out))
	}
	return nil
}

func (h *piholeHost) native() error {
	if fileExists("/usr/local/bin/pihole") || fileExists("/usr/bin/pihole") {
		// installed before (by us or by hand): make sure it runs, on our port, with our password
		h.set("starting", "Starting Pi-hole…")
		runCmd(60*time.Second, "pihole", "setpassword", h.pass)
		runCmd(30*time.Second, "pihole-FTL", "--config", "webserver.port", fmt.Sprintf("%d", piholeWebPort))
		runCmd(60*time.Second, "systemctl", "restart", "pihole-FTL")
		return nil
	}
	if err := port53Free(); err != nil {
		return err
	}
	if _, err := exec.LookPath("curl"); err != nil {
		return fmt.Errorf("installing Pi-hole needs curl: sudo apt install curl")
	}
	h.set("installing", "Installing Pi-hole with its own installer (a few minutes)…")
	// Pi-hole 6 reads its settings from pihole.toml; with it in place the installer asks nothing
	os.MkdirAll("/etc/pihole", 0o755)
	if !fileExists("/etc/pihole/pihole.toml") {
		toml := fmt.Sprintf("[dns]\n  upstreams = [\"1.1.1.1\", \"9.9.9.9\"]\n  listeningMode = \"ALL\"\n\n[webserver]\n  port = \"%d\"\n", piholeWebPort)
		if err := os.WriteFile("/etc/pihole/pihole.toml", []byte(toml), 0o644); err != nil {
			return err
		}
	}
	out, err := runCmd(30*time.Minute, "bash", "-c", "curl -sSL https://install.pi-hole.net | PIHOLE_SKIP_OS_CHECK=true bash /dev/stdin --unattended")
	if err != nil {
		return fmt.Errorf("the Pi-hole installer stopped: %s", lastLine(out))
	}
	runCmd(60*time.Second, "pihole", "setpassword", h.pass)
	return nil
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
	addrs := strings.Join(piholeLANAddrs(), ", ")
	v.Tiles = append([]map[string]any{{"label": "DNS server for your devices", "value": addrs}}, v.Tiles...)
	if v.Raw == nil {
		v.Raw = map[string]any{}
	}
	v.Raw["hosted"], v.Raw["dns"], v.Raw["how"] = true, piholeLANAddrs(), h.how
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
