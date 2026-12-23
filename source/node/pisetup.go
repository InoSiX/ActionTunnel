package main

// ---------- Pi-hole configuration wizard ----------
//
// Before Pi-hole is installed the wizard looks at the chosen device: how it can be run
// there (Docker, Pi-hole's own installer, on Synology the root helper), and what holds
// port 53. It offers the fix that fits: turn off systemd-resolved's stub listener, answer on
// one home-network address only, use another device, or use a Pi-hole that already runs.
//
// Ports are read from the system's own tables, not by binding them: an unprivileged program
// (the Synology package) may not bind port 53 at all, which used to be reported as "in use".

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// piUpstreams: who Pi-hole asks for the names it does not block ("" = leave as it is).
var piUpstreams = map[string][]string{
	"cloudflare": {"1.1.1.1", "1.0.0.1"},
	"google":     {"8.8.8.8", "8.8.4.4"},
	"quad9":      {"9.9.9.9", "149.112.112.112"},
}

// piConf: what the wizard can choose.
type piConf struct {
	Pass, Upstream, Bind string
}

// label marks a container with the settings it was made with ("": made with the defaults).
func (c piConf) label() string {
	if c.Upstream == "" && c.Bind == "" {
		return ""
	}
	s := sha256.Sum256([]byte(c.Pass + "|" + c.Upstream + "|" + c.Bind))
	return hex.EncodeToString(s[:8])
}

type piListener struct {
	Addr  string `json:"addr"`
	Proto string `json:"proto"`
	Name  string `json:"name,omitempty"` // the program (needs root to know)
	PID   int    `json:"pid,omitempty"`
}

// procNetAddr reads an address of /proc/net/{tcp,udp}[6] ("0100007F:0035").
func procNetAddr(s string) (net.IP, int) {
	h, p, ok := strings.Cut(s, ":")
	b, err := hex.DecodeString(h)
	port, err2 := strconv.ParseUint(p, 16, 32)
	if !ok || err != nil || err2 != nil || len(b)%4 != 0 {
		return nil, 0
	}
	for i := 0; i < len(b); i += 4 { // each 32-bit word is in the machine's (little-endian) order
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.IP(b), int(port)
}

// parseProcNet: the listeners on port in one /proc/net table, with their socket inodes.
func parseProcNet(data, proto string, port int) map[string]piListener {
	want := "0A" // TCP listening
	if strings.HasPrefix(proto, "udp") {
		want = "07" // UDP bound
	}
	out := map[string]piListener{}
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != want {
			continue
		}
		ip, p := procNetAddr(f[1])
		if ip == nil || p != port {
			continue
		}
		out[f[9]] = piListener{Addr: ip.String(), Proto: strings.TrimSuffix(proto, "6")}
	}
	return out
}

// listenersOn: what listens on port here (Linux and Windows).
func listenersOn(port int) []piListener {
	out := []piListener{}
	switch runtime.GOOS {
	case "linux":
		socks := map[string]piListener{}
		for _, t := range []string{"udp", "udp6", "tcp", "tcp6"} {
			b, err := os.ReadFile("/proc/net/" + t)
			if err != nil {
				continue
			}
			for inode, l := range parseProcNet(string(b), t, port) {
				socks[inode] = l
			}
		}
		if len(socks) == 0 {
			return out
		}
		fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
		for _, fd := range fds {
			t, err := os.Readlink(fd)
			if err != nil || !strings.HasPrefix(t, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(t, "socket:["), "]")
			if l, ok := socks[inode]; ok && l.PID == 0 {
				l.PID, _ = strconv.Atoi(strings.Split(fd, "/")[2])
				if b, err := os.ReadFile("/proc/" + strconv.Itoa(l.PID) + "/comm"); err == nil {
					l.Name = strings.TrimSpace(string(b))
				}
				socks[inode] = l
			}
		}
		for _, l := range socks {
			out = append(out, l)
		}
	case "windows":
		s, err := runCmd(15*time.Second, "netstat", "-ano")
		if err != nil {
			return out
		}
		out = parseNetstat(s, port)
		for i := range out {
			if t, err := runCmd(10*time.Second, "tasklist", "/FI", "PID eq "+strconv.Itoa(out[i].PID), "/FO", "CSV", "/NH"); err == nil && strings.HasPrefix(t, `"`) {
				out[i].Name, _, _ = strings.Cut(t[1:], `"`)
			}
		}
	}
	slices.SortFunc(out, func(a, b piListener) int { return strings.Compare(a.Addr+a.Proto+a.Name, b.Addr+b.Proto+b.Name) })
	return slices.Compact(out)
}

// parseNetstat: the listeners on port in `netstat -ano` output.
func parseNetstat(s string, port int) []piListener {
	out := []piListener{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		var pid string
		switch {
		case len(f) == 4 && f[0] == "UDP" && f[2] == "*:*":
			pid = f[3]
		case len(f) == 5 && f[0] == "TCP" && (f[2] == "0.0.0.0:0" || f[2] == "[::]:0"): // listening, in any language
			pid = f[4]
		default:
			continue
		}
		h, p, err := net.SplitHostPort(f[1])
		if err != nil || p != strconv.Itoa(port) {
			continue
		}
		n, _ := strconv.Atoi(pid)
		out = append(out, piListener{Addr: h, Proto: strings.ToLower(f[0]), PID: n})
	}
	return out
}

// addrFree: none of the listeners would stop a program from taking ip.
func addrFree(ls []piListener, ip string) bool {
	for _, l := range ls {
		if l.Addr == ip || l.Addr == "0.0.0.0" || l.Addr == "::" {
			return false
		}
	}
	return true
}

func isResolvedStub(l piListener) bool {
	return strings.HasPrefix(l.Addr, "127.0.0.5") && (l.Name == "" || strings.HasPrefix(l.Name, "systemd-resolve"))
}

// port53Error: why Pi-hole cannot take port 53 (bind "": on every address).
func port53Error(ls []piListener, bind string) error {
	if (bind == "" && len(ls) == 0) || (bind != "" && addrFree(ls, bind)) {
		return nil
	}
	who := []string{}
	for _, l := range ls {
		n := l.Name
		if n == "" {
			n = "a program"
		}
		if s := n + " on " + l.Addr; !slices.Contains(who, s) {
			who = append(who, s)
		}
	}
	return fmt.Errorf("port 53 (DNS) is already in use on this device (%s), so Pi-hole cannot answer there. Run the configuration wizard to fix it.", strings.Join(who, ", "))
}

// needsHelper: the Synology package runs without root, so Docker is out of its reach.
func needsHelper() bool { return runtime.GOOS == "linux" && isDSM() && os.Geteuid() != 0 }

// piMethod: how Pi-hole is set up here. Raspberry Pi OS, Debian and Ubuntu get Pi-hole's own
// installer, without containers, also when Docker is there; a container this addon made
// before stays. "helper": Synology, Docker through the root helper. "": it cannot run here.
func piMethod(linux, debian, root, synology bool, docker string, ourContainer func() bool) string {
	switch {
	case synology:
		return "helper"
	case linux && debian && root && (docker == "" || !ourContainer()):
		return "native"
	case docker != "":
		return "docker"
	case linux && debian:
		return "native"
	}
	return ""
}

func piMethodHere() (method, docker string) {
	if needsHelper() {
		return "helper", ""
	}
	docker = dockerPath()
	return piMethod(runtime.GOOS == "linux", fileExists("/etc/debian_version"), os.Geteuid() == 0, false, docker, func() bool {
		exists, _, _ := piContainer(docker, piConf{})
		return exists
	}), docker
}

type piCheck struct {
	OS        string       `json:"os"`
	How       string       `json:"how"`     // docker, native, or "" (cannot run here)
	Running   bool         `json:"running"` // answers on our port already
	Problem   string       `json:"problem,omitempty"`
	Helper    string       `json:"helper,omitempty"`  // Synology: ok, old, missing
	Command   string       `json:"command,omitempty"` // Synology: the task that starts the helper
	Added     bool         `json:"added,omitempty"`   // Synology: the helper has run here before
	Listeners []piListener `json:"listeners"`         // on port 53
	Fix       string       `json:"fix,omitempty"`     // "resolved": Action Tunnel can free port 53
	Binds     []string     `json:"binds"`             // addresses that are free although port 53 is in use
	Advice    []string     `json:"advice"`
	Ready     bool         `json:"ready"`
}

// piAdvise fills in what the wizard says about port 53.
func piAdvise(c *piCheck, addrs []string, root bool) {
	if c.Running || len(c.Listeners) == 0 {
		return
	}
	resolved, others := false, []piListener{}
	for _, l := range c.Listeners {
		if isResolvedStub(l) {
			resolved = true
		} else {
			others = append(others, l)
		}
	}
	if resolved && root && c.OS == "linux" {
		c.Fix = "resolved"
		c.Advice = append(c.Advice, "systemd-resolved (part of Linux) holds port 53. Action Tunnel can turn off just its local DNS listener; this device keeps resolving names.")
	}
	if c.How == "docker" {
		for _, ip := range addrs {
			if addrFree(c.Listeners, ip) {
				c.Binds = append(c.Binds, ip)
			}
		}
	}
	if len(c.Binds) > 0 {
		c.Advice = append(c.Advice, "Port 53 is still free on a home network address, so Pi-hole can answer there only. Give that address to the router, and keep it fixed (a DHCP reservation).")
	}
	if len(others) == 0 {
		return
	}
	has := func(names ...string) bool {
		return slices.ContainsFunc(others, func(l piListener) bool {
			return slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(strings.ToLower(l.Name), n) })
		})
	}
	switch {
	case c.OS == "synology":
		c.Advice = append(c.Advice, "On Synology the DNS Server, DHCP Server and Virtual Machine Manager packages take port 53. Stop the one you do not need in Package Center, then check again.")
	case c.OS == "windows" && has("svchost"):
		c.Advice = append(c.Advice, "On Windows this is usually Internet Connection Sharing or the mobile hotspot (also used by Hyper-V and WSL). Turn it off, then check again.")
	case has("dnsmasq"):
		c.Advice = append(c.Advice, "dnsmasq holds port 53 (NetworkManager, libvirt and LXD start one). Stop it, then check again.")
	case has("named", "unbound", "dns.exe", "adguard"):
		c.Advice = append(c.Advice, "Another DNS server runs on this device. Stop it, or choose the other device.")
	default:
		c.Advice = append(c.Advice, "Stop the program that holds port 53 and check again, or choose the other device.")
	}
}

func homeAddrs() []string {
	return slices.DeleteFunc(piholeLANAddrs(), func(s string) bool { return net.ParseIP(s).To4() == nil })
}

func (a *App) piCheckHere() piCheck {
	c := piCheck{OS: osName(), Listeners: []piListener{}, Binds: []string{}, Advice: []string{}, Running: piholeAnswers()}
	root := os.Geteuid() == 0
	switch method, docker := piMethodHere(); method {
	case "helper":
		c.OS, c.How = "synology", "docker"
		c.Command = dsmHelperTaskCommand(a.baseDir())
		c.Listeners = listenersOn(53)
		r, err := dsmHelperCall(a.baseDir(), dsmHelperReq{Op: "pihole_check"})
		c.Added = helperSeen(a.dir, err == nil)
		switch {
		case err != nil:
			c.Helper = "missing"
			c.Problem = "The Action Tunnel helper task is not running. A Synology package needs it to install Pi-hole in Container Manager."
			if c.Added {
				c.Problem = "The Action Tunnel helper task was set up before but is not running now."
			}
		case !r.OK && strings.Contains(r.Error, "unknown helper"):
			c.Helper = "old"
			c.Problem = "The helper task still runs the previous version. In DSM's Task Scheduler run it again after a restart of the NAS (or end it and Run)."
		case !r.OK:
			c.Helper, c.Problem = "ok", r.Error
		default:
			c.Helper, c.Listeners = "ok", r.Listeners
		}
	case "docker":
		c.How, c.Listeners = "docker", listenersOn(53)
		if out, err := runCmd(20*time.Second, docker, "info", "-f", "{{.ServerVersion}}"); err != nil {
			c.Problem = "Docker is installed but does not answer: " + lastLine(out)
		}
	case "native":
		c.How, c.Listeners = "native", listenersOn(53)
		if fileExists("/usr/local/bin/pihole") || fileExists("/usr/bin/pihole") {
			// its own DNS holds the port: that is the one to use
			c.Listeners = slices.DeleteFunc(c.Listeners, func(l piListener) bool { return l.Name == "pihole-FTL" })
		}
		if !root {
			c.Problem = "Action Tunnel is not running as a service (root) here, so it cannot install Pi-hole."
		}
	default:
		c.Listeners = listenersOn(53)
		c.Problem = "There is no Docker on this device. Install Docker (on Windows, Docker Desktop), or choose a Raspberry Pi or other Linux device."
	}
	if c.Listeners == nil {
		c.Listeners = []piListener{}
	}
	piAdvise(&c, homeAddrs(), root)
	c.Ready = c.Running || (c.Problem == "" && c.How != "" && len(c.Listeners) == 0)
	return c
}

// helperSeen remembers that the helper answered once. DSM's task list is readable by root
// only, so this is how the package knows the task was made and need not be made again.
func helperSeen(dataDir string, answering bool) bool {
	mark := filepath.Join(dataDir, "dsm-helper.seen")
	if answering {
		if !fileExists(mark) {
			os.WriteFile(mark, nil, 0o600)
		}
		return true
	}
	return fileExists(mark)
}

// GET /api/pihole/setup: run on the device Pi-hole is meant for.
func (a *App) hPiSetup(w http.ResponseWriter, r *http.Request, c *Ctx) {
	writeJSON(w, 200, a.piCheckHere())
}

// POST /api/pihole/setup {fix}: frees port 53 where that is safe to do.
func (a *App) hPiSetupFix(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct{ Fix string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Fix != "resolved" {
		fail(w, 400, "unknown fix")
		return
	}
	err := freeResolvedStub()
	a.auditLog(c, "pihole.free_port53", in.Fix, err == nil)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, a.piCheckHere())
}

// freeResolvedStub turns systemd-resolved's listener on 127.0.0.53 off and points
// /etc/resolv.conf at the servers resolved itself uses.
func freeResolvedStub() error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return errors.New("this needs Action Tunnel running as a service on Linux")
	}
	dir := "/etc/systemd/resolved.conf.d"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dir+"/actiontunnel-pihole.conf", []byte("# Action Tunnel: port 53 is Pi-hole's\n[Resolve]\nDNSStubListener=no\n"), 0o644); err != nil {
		return err
	}
	if t, err := os.Readlink("/etc/resolv.conf"); err == nil && strings.HasSuffix(t, "stub-resolv.conf") {
		if err := os.Remove("/etc/resolv.conf"); err != nil {
			return err
		}
		if err := os.Symlink("/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"); err != nil {
			return err
		}
	}
	if out, err := runCmd(60*time.Second, "systemctl", "restart", "systemd-resolved"); err != nil {
		return fmt.Errorf("systemd-resolved did not restart: %s", lastLine(out))
	}
	return nil
}

// ----- the container -----

const piLabel = "app.actiontunnel.conf"

func piDockerArgs(c piConf, volume string, linux bool) []string {
	args := []string{"run", "-d", "--name", piholeContainer, "--restart", "unless-stopped",
		"-e", "FTLCONF_webserver_api_password=" + c.Pass, "-e", "FTLCONF_dns_listeningMode=all",
		"-e", "TZ=" + localTZ(), "-v", volume + ":/etc/pihole"}
	if l := c.label(); l != "" {
		args = append(args, "--label", piLabel+"="+l)
	}
	if u := piUpstreams[c.Upstream]; u != nil {
		args = append(args, "-e", "FTLCONF_dns_upstreams="+strings.Join(u, ";"))
	}
	web := fmt.Sprintf("%d:80/tcp", piholeWebPort)
	switch {
	case c.Bind != "":
		args = append(args, "-p", c.Bind+":53:53/tcp", "-p", c.Bind+":53:53/udp", "-p", web)
	case linux:
		// the host's network: Pi-hole sees each device's own address (its client list works)
		args = append(args, "--network", "host", "-e", fmt.Sprintf("FTLCONF_webserver_port=%d", piholeWebPort), "--cap-add", "NET_ADMIN")
	default:
		args = append(args, "-p", "53:53/tcp", "-p", "53:53/udp", "-p", web)
	}
	return append(args, "pihole/pihole:latest")
}

// piContainer: whether it exists, runs, and was made with other settings than c.
func piContainer(d string, c piConf) (exists, running, stale bool) {
	out, err := runCmd(15*time.Second, d, "inspect", "-f", `{{.State.Running}}|{{index .Config.Labels "`+piLabel+`"}}`, piholeContainer)
	if err != nil {
		return false, false, false
	}
	r, label, _ := strings.Cut(strings.TrimSpace(out), "|")
	return true, r == "true", label != c.label()
}

// piDockerUp starts the container, making it (again) when the settings changed.
func piDockerUp(d string, c piConf, volume string, say func(phase, detail string)) error {
	exists, running, stale := piContainer(d, c)
	if running && !stale {
		return nil
	}
	if exists && !stale {
		say("starting", "Starting the Pi-hole container…")
		if _, err := runCmd(60*time.Second, d, "start", piholeContainer); err == nil {
			return nil
		}
		// one that never started (port 53 was taken) keeps failing: make it again
	}
	if _, err := runCmd(15*time.Second, d, "image", "inspect", "pihole/pihole:latest"); err != nil {
		say("installing", "Downloading Pi-hole (the pihole/pihole image, about 100 MB)…")
		if out, err := runCmd(15*time.Minute, d, "pull", "pihole/pihole:latest"); err != nil {
			return fmt.Errorf("Pi-hole could not be downloaded: %s", lastLine(out))
		}
	}
	if exists {
		runCmd(60*time.Second, d, "rm", "-f", piholeContainer)
	}
	if err := port53Error(listenersOn(53), c.Bind); err != nil {
		return err
	}
	say("starting", "Starting Pi-hole…")
	if out, err := runCmd(2*time.Minute, d, piDockerArgs(c, volume, runtime.GOOS == "linux")...); err != nil {
		runCmd(30*time.Second, d, "rm", "-f", piholeContainer)
		return fmt.Errorf("the Pi-hole container did not start: %s", lastLine(out))
	}
	return nil
}

var piPassRe = regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`)

// helperPihole is the root helper's part on Synology: the request comes from the package
// user, so every value is checked and the data lives in a Docker volume, not a folder.
func helperPihole(req dsmHelperReq) dsmHelperResp {
	d := dockerPath()
	if d == "" {
		return dsmHelperResp{Error: "Container Manager (Docker) is not installed: install it from Package Center."}
	}
	if req.Op == "pihole_check" {
		return dsmHelperResp{OK: true, Listeners: listenersOn(53)}
	}
	c := piConf{Pass: req.Pass, Upstream: req.Upstream, Bind: req.Bind}
	if !piPassRe.MatchString(c.Pass) || (c.Upstream != "" && piUpstreams[c.Upstream] == nil) || (c.Bind != "" && !slices.Contains(homeAddrs(), c.Bind)) {
		return dsmHelperResp{Error: "invalid Pi-hole settings"}
	}
	if err := piDockerUp(d, c, piholeContainer+"-etc", func(string, string) {}); err != nil {
		return dsmHelperResp{Error: err.Error()}
	}
	return dsmHelperResp{OK: true}
}
