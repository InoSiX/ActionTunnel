package main

// ---------- Zero-Account Tunnels for File Drop ----------
//
// Supports 2 HTTPS zero-account tunnel providers on the Cluster Master:
//   - cloudflare  (default; cloudflared Quick Tunnel: *.trycloudflare.com)
//   - pinggy      (built-in Go SSH remote forward to a.pinggy.io:443)
//
// Localtunnel (*.loca.lt) was removed because its browser interstitial warning page
// cannot be bypassed for guests. Bore (bore.pub) was removed because it uses plain HTTP
// and does not support browser Web Crypto AES-256-GCM E2EE.
//
// All tunnels forward to a loopback-only HTTP server (127.0.0.1:<ephemeral>) serving
// a.dropGuestHandler(), and are kept open only while at least one File Drop job or
// share using that provider is active (not completed, expired, or deleted).

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	dropTunnelCloudflare = "cloudflare"
	dropTunnelPinggy     = "pinggy"
	dropTunnelNone       = "none"
	pinggyFreeTTLSeconds = 3600 // Pinggy free zero-account tunnels expire after 60 minutes
)

var (
	dropTunnelMu    sync.Mutex
	dropTunnels     = map[string]*dropTunnelState{}
	dropLoopSrv     *http.Server
	dropLoopPort    int
	dropLoopMu      sync.Mutex
	dropToolInstMu  sync.Mutex
	reTryCloudflare = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)
	rePinggyURL     = regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.(?:pinggy\.link|pinggy-free\.link|pinggy\.net|pinggy\.online)`)
)

type dropTunnelState struct {
	mu        sync.Mutex
	provider  string
	url       string
	err       string
	running   bool
	startedAt int64
	cancel    context.CancelFunc
	ready     chan struct{}
	readyOnce sync.Once
}

func (s *dropTunnelState) markReady() {
	s.readyOnce.Do(func() {
		if s.ready != nil {
			close(s.ready)
		}
	})
}

func normalizeDropTunnelProvider(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", dropTunnelCloudflare, "cloudflared", "cf", "localtunnel", "lt", "bore":
		return dropTunnelCloudflare
	case dropTunnelPinggy:
		return dropTunnelPinggy
	case dropTunnelNone, "off", "false", "direct":
		return dropTunnelNone
	default:
		return ""
	}
}

func dropTunnelDisplayName(p string) string {
	switch p {
	case dropTunnelCloudflare:
		return "Cloudflare Quick Tunnel"
	case dropTunnelPinggy:
		return "Pinggy"
	default:
		return "Direct (No Tunnel)"
	}
}

// ensureDropLoopback starts a 127.0.0.1-only HTTP listener for tunnel providers.
func (a *App) ensureDropLoopback() (int, error) {
	dropLoopMu.Lock()
	defer dropLoopMu.Unlock()
	if dropLoopSrv != nil && dropLoopPort > 0 {
		return dropLoopPort, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           a.dropGuestHandler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	dropLoopSrv = srv
	dropLoopPort = port
	go func() {
		_ = srv.Serve(ln)
	}()
	logf("drop: loopback tunnel target listening on 127.0.0.1:%d", port)
	return port, nil
}

func (a *App) stopDropLoopback() {
	dropLoopMu.Lock()
	srv := dropLoopSrv
	dropLoopSrv = nil
	dropLoopPort = 0
	dropLoopMu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

func (a *App) dropToolsDir() string {
	return filepath.Join(a.dir, "tools")
}

func dropExeName(base string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base + ".exe"
	}
	return base
}

func (a *App) findDropTool(name string) string {
	exe := dropExeName(name)
	if p, err := exec.LookPath(exe); err == nil {
		return p
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	local := filepath.Join(a.dropToolsDir(), exe)
	if st, err := os.Stat(local); err == nil && !st.IsDir() {
		return local
	}
	if self, err := os.Executable(); err == nil {
		beside := filepath.Join(filepath.Dir(self), exe)
		if st, err := os.Stat(beside); err == nil && !st.IsDir() {
			return beside
		}
	}
	return ""
}

func (a *App) dropTunnelAvailable(provider string) bool {
	switch provider {
	case dropTunnelPinggy:
		return true
	case dropTunnelCloudflare:
		return a.findDropTool("cloudflared") != ""
	default:
		return false
	}
}

// ensureDropTunnel starts (or reuses) a zero-account tunnel for the given provider and waits
// up to 25 seconds for its public URL.
func (a *App) ensureDropTunnel(provider string) (string, error) {
	p := normalizeDropTunnelProvider(provider)
	if p == "" {
		return "", fmt.Errorf("unknown tunnel provider %q", provider)
	}
	if p == dropTunnelNone {
		return "", nil
	}

	dropTunnelMu.Lock()
	st := dropTunnels[p]
	if st != nil {
		st.mu.Lock()
		running := st.running
		u := st.url
		ready := st.ready
		st.mu.Unlock()
		if running && u != "" {
			dropTunnelMu.Unlock()
			return u, nil
		}
		if running && ready != nil {
			dropTunnelMu.Unlock()
			select {
			case <-ready:
			case <-time.After(25 * time.Second):
				return "", fmt.Errorf("%s tunnel timed out waiting for URL", dropTunnelDisplayName(p))
			}
			st.mu.Lock()
			defer st.mu.Unlock()
			if st.url != "" {
				return st.url, nil
			}
			if st.err != "" {
				return "", errors.New(st.err)
			}
			return "", fmt.Errorf("%s tunnel failed to start", dropTunnelDisplayName(p))
		}
	}

	localPort, err := a.ensureDropLoopback()
	if err != nil {
		dropTunnelMu.Unlock()
		return "", fmt.Errorf("loopback listener failed: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	st = &dropTunnelState{
		provider:  p,
		running:   true,
		startedAt: time.Now().Unix(),
		cancel:    cancel,
		ready:     make(chan struct{}),
	}
	dropTunnels[p] = st
	dropTunnelMu.Unlock()

	go a.runDropTunnel(ctx, st, p, localPort)

	select {
	case <-st.ready:
	case <-time.After(25 * time.Second):
		a.stopDropTunnel(p)
		return "", fmt.Errorf("%s tunnel timed out waiting for a public URL", dropTunnelDisplayName(p))
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.url != "" {
		return st.url, nil
	}
	if st.err != "" {
		return "", errors.New(st.err)
	}
	return "", fmt.Errorf("%s tunnel exited before providing a URL", dropTunnelDisplayName(p))
}

func (a *App) stopDropTunnel(provider string) {
	p := normalizeDropTunnelProvider(provider)
	dropTunnelMu.Lock()
	st := dropTunnels[p]
	delete(dropTunnels, p)
	dropTunnelMu.Unlock()
	if st != nil {
		st.mu.Lock()
		c := st.cancel
		st.running = false
		st.mu.Unlock()
		if c != nil {
			c()
		}
		st.markReady()
	}
}

func (a *App) stopAllDropTunnels() {
	dropTunnelMu.Lock()
	all := make([]*dropTunnelState, 0, len(dropTunnels))
	for k, v := range dropTunnels {
		all = append(all, v)
		delete(dropTunnels, k)
	}
	dropTunnelMu.Unlock()
	for _, st := range all {
		st.mu.Lock()
		c := st.cancel
		st.running = false
		st.mu.Unlock()
		if c != nil {
			c()
		}
		st.markReady()
	}
	a.stopDropLoopback()
}

func (a *App) dropTunnelsStatus() []map[string]any {
	order := []string{dropTunnelCloudflare, dropTunnelPinggy}
	dropTunnelMu.Lock()
	defer dropTunnelMu.Unlock()
	out := make([]map[string]any, 0, len(order))
	for _, p := range order {
		item := map[string]any{
			"id":        p,
			"name":      dropTunnelDisplayName(p),
			"available": a.dropTunnelAvailable(p),
			"builtIn":   p == dropTunnelPinggy,
			"running":   false,
			"url":       "",
			"error":     "",
			"startedAt": int64(0),
			"expiresAt": int64(0),
		}
		if st := dropTunnels[p]; st != nil {
			st.mu.Lock()
			item["running"] = st.running
			item["url"] = st.url
			item["error"] = st.err
			item["startedAt"] = st.startedAt
			if p == dropTunnelPinggy && st.running && st.startedAt > 0 {
				item["expiresAt"] = st.startedAt + pinggyFreeTTLSeconds
			}
			st.mu.Unlock()
		}
		out = append(out, item)
	}
	return out
}

// dropTunnelExpiresAt returns the Unix expiry timestamp of a time-limited zero-account
// tunnel (currently Pinggy free tunnels, which expire 60 minutes after starting), or 0.
func dropTunnelExpiresAt(provider string) int64 {
	if normalizeDropTunnelProvider(provider) != dropTunnelPinggy {
		return 0
	}
	dropTunnelMu.Lock()
	st := dropTunnels[dropTunnelPinggy]
	dropTunnelMu.Unlock()
	if st == nil {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.running && st.startedAt > 0 {
		return st.startedAt + pinggyFreeTTLSeconds
	}
	return 0
}

// activeDropTunnelProviders returns the set of tunnel providers currently needed by
// active (non-completed, non-expired) File Drop jobs or active Drop Shares.
func (a *App) activeDropTunnelProviders() map[string]bool {
	needed := map[string]bool{}
	now := time.Now().Unix()
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	for _, j := range jobs {
		if j.Status == "completed" || j.Status == "expired" {
			continue
		}
		if j.ExpiresAt > 0 && now > j.ExpiresAt {
			continue
		}
		if p := normalizeDropTunnelProvider(j.TunnelProvider); p != "" && p != dropTunnelNone && j.TunnelProvider != "" {
			needed[p] = true
		}
	}
	shares := a.dropSharesLocked()
	for _, s := range shares {
		if s.ExpiresAt > 0 && now > s.ExpiresAt {
			continue
		}
		if s.MaxUses > 0 && s.Uses >= s.MaxUses {
			continue
		}
		if p := normalizeDropTunnelProvider(s.Tunnel); p != "" && p != dropTunnelNone && s.Tunnel != "" {
			needed[p] = true
		}
	}
	dropMu.Unlock()
	return needed
}

// reconcileDropTunnels closes any running zero-account tunnel that no longer has an
// active File Drop job or share using it, and stops the loopback server when idle.
func (a *App) reconcileDropTunnels() {
	needed := a.activeDropTunnelProviders()
	dropTunnelMu.Lock()
	var toStop []string
	for p := range dropTunnels {
		if !needed[p] {
			toStop = append(toStop, p)
		}
	}
	dropTunnelMu.Unlock()
	for _, p := range toStop {
		logf("drop tunnel (%s): closing (no active File Drop jobs or shares)", p)
		a.stopDropTunnel(p)
	}
	dropTunnelMu.Lock()
	empty := len(dropTunnels) == 0
	dropTunnelMu.Unlock()
	if empty {
		a.stopDropLoopback()
	}
}

func (a *App) runDropTunnel(ctx context.Context, st *dropTunnelState, provider string, localPort int) {
	defer func() {
		st.mu.Lock()
		st.running = false
		st.mu.Unlock()
		st.markReady()
	}()

	var err error
	switch provider {
	case dropTunnelCloudflare:
		err = a.runCloudflareTunnel(ctx, st, localPort)
	case dropTunnelPinggy:
		err = a.runPinggyTunnel(ctx, st, localPort)
	default:
		err = fmt.Errorf("unsupported tunnel provider %q", provider)
	}
	if err != nil && ctx.Err() == nil {
		st.mu.Lock()
		if st.err == "" {
			st.err = err.Error()
		}
		st.mu.Unlock()
		logf("drop tunnel (%s): %v", provider, err)
	}
}

// Localtunnel was removed: its browser interstitial warning page cannot be bypassed for guests.

// ---------- 2. Cloudflare Quick Tunnel ----------

func (a *App) runCloudflareTunnel(ctx context.Context, st *dropTunnelState, localPort int) error {
	bin := a.findDropTool("cloudflared")
	if bin == "" {
		var err error
		bin, err = a.installDropTool("cloudflared")
		if err != nil {
			return err
		}
	}
	args := []string{"tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", localPort)}
	return a.runLineTunnelCmd(ctx, st, bin, args, nil, reTryCloudflare, "")
}

// ---------- 3. Pinggy (built-in Go SSH zero-account tunnel) ----------

func (a *App) runPinggyTunnel(ctx context.Context, st *dropTunnelState, localPort int) error {
	_, priv, err := ed25519.GenerateKey(crand.Reader)
	if err != nil {
		return fmt.Errorf("pinggy keygen: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return fmt.Errorf("pinggy signer: %w", err)
	}

	const pinggyAddr = "a.pinggy.io:443"
	rawConn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", pinggyAddr)
	if err != nil {
		return fmt.Errorf("pinggy dial: %w", err)
	}

	// Ensure context cancellation interrupts the SSH handshake too.
	handshakeDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-handshakeDone:
		}
	}()

	sshCfg := &ssh.ClientConfig{
		User: "actiontunnel",
		Auth: []ssh.AuthMethod{
			ssh.PublicKeys(signer),
			ssh.Password(""),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         15 * time.Second,
	}
	cc, chans, reqs, err := ssh.NewClientConn(rawConn, pinggyAddr, sshCfg)
	close(handshakeDone)
	if err != nil {
		_ = rawConn.Close()
		return fmt.Errorf("pinggy ssh handshake: %w", err)
	}
	client := ssh.NewClient(cc, chans, reqs)
	defer client.Close()

	done := make(chan struct{})
	defer close(done)

	go func() {
		select {
		case <-ctx.Done():
			_ = client.Close()
		case <-done:
		}
	}()

	ln, err := client.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return fmt.Errorf("pinggy remote forward: %w", err)
	}
	defer ln.Close()

	// Forward incoming tunnel connections to the local loopback File Drop server.
	targetAddr := fmt.Sprintf("127.0.0.1:%d", localPort)
	go func() {
		for {
			remote, err := ln.Accept()
			if err != nil {
				return
			}
			go proxyPinggyConn(remote, targetAddr)
		}
	}()

	// Periodic SSH keepalive (matching ServerAliveInterval=30).
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					return
				}
			case <-done:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	sess, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("pinggy session: %w", err)
	}
	defer sess.Close()

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return fmt.Errorf("pinggy stdout: %w", err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return fmt.Errorf("pinggy stderr: %w", err)
	}
	// Keep stdin open so Pinggy does not exit immediately on EOF.
	stdinPipe, err := sess.StdinPipe()
	if err != nil {
		return fmt.Errorf("pinggy stdin: %w", err)
	}
	defer stdinPipe.Close()

	if err := sess.Shell(); err != nil {
		return fmt.Errorf("pinggy shell: %w", err)
	}

	var tailMu sync.Mutex
	var tailLines []string
	scanPipe := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := sc.Text()
			tailMu.Lock()
			if len(tailLines) >= 8 {
				tailLines = tailLines[1:]
			}
			tailLines = append(tailLines, line)
			tailMu.Unlock()

			if m := rePinggyURL.FindStringSubmatch(line); len(m) > 0 {
				found := strings.TrimRight(m[0], "/")
				st.mu.Lock()
				already := st.url != ""
				if !already {
					st.url = found
				}
				st.mu.Unlock()
				if !already {
					logf("drop tunnel (%s): %s", st.provider, found)
					st.markReady()
				}
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); scanPipe(stdout) }()
	go func() { defer wg.Done(); scanPipe(stderr) }()

	waitErr := sess.Wait()
	wg.Wait()

	st.mu.Lock()
	hasURL := st.url != ""
	st.mu.Unlock()
	if !hasURL && ctx.Err() == nil {
		tailMu.Lock()
		msg := strings.Join(tailLines, " | ")
		tailMu.Unlock()
		if msg != "" {
			return fmt.Errorf("pinggy failed: %s", msg)
		}
		if waitErr != nil {
			return fmt.Errorf("pinggy failed: %w", waitErr)
		}
		return errors.New("pinggy closed before providing a public URL")
	}
	return waitErr
}

func proxyPinggyConn(remote net.Conn, targetAddr string) {
	defer remote.Close()
	local, err := net.DialTimeout("tcp", targetAddr, 10*time.Second)
	if err != nil {
		return
	}
	defer local.Close()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(local, remote)
		if tc, ok := local.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remote, local)
		if cw, ok := remote.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	wg.Wait()
}

// Bore (bore.pub) was removed: plain HTTP breaks browser Web Crypto E2EE.

// runLineTunnelCmd executes a tunnel CLI, keeps stdin open, scans combined stdout/stderr
// for the assigned public URL, and waits until the process exits or ctx is cancelled.
func (a *App) runLineTunnelCmd(ctx context.Context, st *dropTunnelState, bin string, args []string, env []string, re *regexp.Regexp, fmtSubmatch string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	// Keep stdin open so ssh/bore/cloudflared do not immediately exit on EOF.
	pr, pw := io.Pipe()
	cmd.Stdin = pr
	defer func() {
		_ = pw.Close()
		_ = pr.Close()
	}()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	var tailMu sync.Mutex
	var tailLines []string
	scanPipe := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 64*1024)
		for sc.Scan() {
			line := sc.Text()
			tailMu.Lock()
			if len(tailLines) >= 8 {
				tailLines = tailLines[1:]
			}
			tailLines = append(tailLines, line)
			tailMu.Unlock()

			if m := re.FindStringSubmatch(line); len(m) > 0 {
				found := m[0]
				if fmtSubmatch != "" && len(m) > 1 {
					found = fmt.Sprintf(fmtSubmatch, m[1])
				}
				found = strings.TrimRight(found, "/")
				st.mu.Lock()
				already := st.url != ""
				if !already {
					st.url = found
				}
				st.mu.Unlock()
				if !already {
					logf("drop tunnel (%s): %s", st.provider, found)
					st.markReady()
				}
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); scanPipe(stdout) }()
	go func() { defer wg.Done(); scanPipe(stderr) }()

	waitErr := cmd.Wait()
	wg.Wait()

	st.mu.Lock()
	hasURL := st.url != ""
	st.mu.Unlock()
	if !hasURL && waitErr != nil && ctx.Err() == nil {
		tailMu.Lock()
		msg := strings.Join(tailLines, " | ")
		tailMu.Unlock()
		if msg != "" {
			return fmt.Errorf("%s failed: %s", st.provider, msg)
		}
		return fmt.Errorf("%s failed: %w", st.provider, waitErr)
	}
	return waitErr
}

// ---------- Auto-install helper for cloudflared ----------

func (a *App) installDropTool(name string) (string, error) {
	dropToolInstMu.Lock()
	defer dropToolInstMu.Unlock()

	if p := a.findDropTool(name); p != "" {
		return p, nil
	}
	if err := os.MkdirAll(a.dropToolsDir(), 0o755); err != nil {
		return "", err
	}

	switch name {
	case "cloudflared":
		return a.installCloudflared()
	default:
		return "", fmt.Errorf("%s is not installed", name)
	}
}

func (a *App) installCloudflared() (string, error) {
	var asset string
	isTgz := false
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		asset = "cloudflared-windows-amd64.exe"
	case "windows/386":
		asset = "cloudflared-windows-386.exe"
	case "linux/amd64":
		asset = "cloudflared-linux-amd64"
	case "linux/arm64":
		asset = "cloudflared-linux-arm64"
	case "linux/arm":
		asset = "cloudflared-linux-arm"
	case "darwin/amd64":
		asset = "cloudflared-darwin-amd64.tgz"
		isTgz = true
	case "darwin/arm64":
		asset = "cloudflared-darwin-arm64.tgz"
		isTgz = true
	default:
		return "", fmt.Errorf("cloudflared auto-install is not available for %s/%s; please install cloudflared manually", runtime.GOOS, runtime.GOARCH)
	}
	dlURL := "https://github.com/cloudflare/cloudflared/releases/latest/download/" + asset
	data, err := downloadBytes(dlURL, 150<<20)
	if err != nil {
		return "", fmt.Errorf("could not download cloudflared: %w", err)
	}
	dst := filepath.Join(a.dropToolsDir(), dropExeName("cloudflared"))
	if isTgz {
		if err := extractSingleFromTarGz(data, "cloudflared", dst); err != nil {
			return "", err
		}
	} else {
		if err := os.WriteFile(dst, data, 0o755); err != nil {
			return "", err
		}
	}
	logf("drop tunnel: installed cloudflared to %s", dst)
	return dst, nil
}

func downloadBytes(rawURL string, maxBytes int64) ([]byte, error) {
	hc := &http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ActionTunnel/"+version)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func extractSingleFromTarGz(data []byte, wantName, dst string) error {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && strings.EqualFold(filepath.Base(hdr.Name), wantName) {
			b, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, b, 0o755)
		}
	}
	return fmt.Errorf("%s not found in tar.gz archive", wantName)
}

// ---------- Authenticated Tunnel Management Endpoints ----------

func (a *App) hDropTunnelStart(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		Provider string `json:"provider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	p := normalizeDropTunnelProvider(in.Provider)
	if p == "" || p == dropTunnelNone {
		fail(w, 400, "choose a valid tunnel provider")
		return
	}
	if !a.activeDropTunnelProviders()[p] {
		fail(w, 409, "zero-account tunnels only open when an active File Drop job or share is using them")
		return
	}
	u, err := a.ensureDropTunnel(p)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "provider": p, "url": u, "tunnels": a.dropTunnelsStatus()})
}

func (a *App) hDropTunnelStop(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		Provider string `json:"provider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	p := normalizeDropTunnelProvider(in.Provider)
	if p == "" {
		a.stopAllDropTunnels()
	} else {
		a.stopDropTunnel(p)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "tunnels": a.dropTunnelsStatus()})
}

func (a *App) hDropTunnelInstall(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	if !c.U.Master && !c.U.can("devices.config", "*") {
		fail(w, 403, "admin permission required")
		return
	}
	var in struct {
		Provider string `json:"provider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	var tool string
	switch normalizeDropTunnelProvider(in.Provider) {
	case dropTunnelCloudflare:
		tool = "cloudflared"
	default:
		fail(w, 400, "no install needed for this provider")
		return
	}
	dst, err := a.installDropTool(tool)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": dst, "tunnels": a.dropTunnelsStatus()})
}
