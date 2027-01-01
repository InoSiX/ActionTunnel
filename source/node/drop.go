package main

// ---------- Guest File Drop (external upload links) ----------
//
// Signed-in Action Tunnel users can create shareable upload links for external senders who do
// not have an Action Tunnel account or client. Links live on the Cluster Master (which owns
// the destination storage and dedicated port / Front Door reverse-proxy route); other cluster
// nodes proxy authenticated management requests to the Cluster Master.
//
// Link format: https://<host>/<proxyName>#<token> (or :<dropPort>/<proxyName>#<token>).
// The token stays in the URL fragment (#) so it is never sent in HTTP request lines or logs.
// Only its SHA-256 hash is stored on the Cluster Master.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultDropProxyName = "drop"
	dropMaxChunkBytes    = 16 << 20 // 16 MiB max per chunk request
	dropHeadroomBytes    = 16 << 20
	dropMaxJobs          = 200
	dropStaleTransferSec = 45
)

var dropProxyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

type DropConfig struct {
	SaveDir         string `json:"saveDir"`
	Port            int    `json:"port"`
	ProxyName       string `json:"proxyName"`
	DefaultTunnel   string `json:"defaultTunnel"`
	TunnelByDefault bool   `json:"tunnelByDefault"`
	// DlStreams: parallel range requests a guest's Send link page uses per file (after 0.9.9;
	// 0 = dropDefaultDlStreams). The server also refuses more than this (+2 spare) at once
	// from one guest session.
	DlStreams int `json:"dlStreams,omitempty"`
	// SaveDirChosen: the save folder was picked by a person (0.9.8: File Drop asks for one the
	// first time it is used, instead of quietly using the data folder)
	SaveDirChosen bool `json:"-"`
}

type DropFile struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Received    int64  `json:"received"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"` // pending, uploading, completed, error
	RateBps     int64  `json:"rateBps,omitempty"`
	UpdatedAt   int64  `json:"updatedAt"`
	Have        int64  `json:"have,omitempty"` // Send jobs: bytes the guest's page says it holds
}

type DropJob struct {
	ID             string     `json:"id"`
	Title          string     `json:"title"`
	Comment        string     `json:"comment,omitempty"`
	LinkLabel      string     `json:"linkLabel,omitempty"`
	CreatedBy      string     `json:"createdBy"`
	TokenHash      string     `json:"tokenHash,omitempty"`
	E2EKey         string     `json:"e2eKey,omitempty"`
	Status         string     `json:"status"` // awaiting, transferring, disconnected, completed, expired
	TunnelProvider string     `json:"tunnelProvider,omitempty"`
	CreatedAt      int64      `json:"createdAt"`
	UpdatedAt      int64      `json:"updatedAt"`
	ExpiresAt      int64      `json:"expiresAt"`
	TotalBytes     int64      `json:"totalBytes"`
	ReceivedBytes  int64      `json:"receivedBytes"`
	RateBps        int64      `json:"rateBps"`
	SaveSubdir     string     `json:"saveSubdir,omitempty"`
	Files          []DropFile `json:"files"`
	// after 1.0.1: Kind is "" (a Receive job: a guest sends files in) or "send" (a guest
	// downloads a Send link; kept in drop-sendjobs.json). RemoteIP is the guest's address as
	// last seen (behind a tunnel, the address the tunnel reports).
	Kind     string `json:"kind,omitempty"`
	RemoteIP string `json:"remoteIp,omitempty"`
	ShareID  string `json:"shareId,omitempty"`
	Session  string `json:"session,omitempty"`
	// OpenDir: the folder a Send job's files are in (their common parent)
	OpenDir string `json:"openDir,omitempty"`
	// Send jobs: how sure the arrival is (dropProof…), and the bytes the guest's page says it holds
	Proof     string `json:"proof,omitempty"`
	HaveBytes int64  `json:"haveBytes,omitempty"`
}

var (
	dropMu    sync.Mutex
	dropSrvMu sync.Mutex
	dropSrv   *http.Server
	dropPortN int
)

var dropFails = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func (a *App) dropCfgFile() string  { return filepath.Join(a.dir, "drop-config.json") }
func (a *App) dropJobsFile() string { return filepath.Join(a.dir, "drop-jobs.json") }

func (a *App) dropConfigLocked() DropConfig {
	cfg := DropConfig{
		SaveDir:         filepath.Join(a.dir, "guest-drops"),
		Port:            a.node.Port + 6, // 47116 by default
		ProxyName:       defaultDropProxyName,
		DefaultTunnel:   dropTunnelCloudflare,
		TunnelByDefault: true,
		DlStreams:       dropDefaultDlStreams,
	}
	if b, err := os.ReadFile(a.dropCfgFile()); err == nil {
		var saved struct {
			SaveDir         string `json:"saveDir"`
			Port            int    `json:"port"`
			ProxyName       string `json:"proxyName"`
			DefaultTunnel   string `json:"defaultTunnel"`
			TunnelByDefault *bool  `json:"tunnelByDefault"`
			DlStreams       int    `json:"dlStreams"`
		}
		if json.Unmarshal(b, &saved) == nil {
			cfg.DlStreams = clampDropStreams(saved.DlStreams)
			if strings.TrimSpace(saved.SaveDir) != "" {
				cfg.SaveDir = strings.TrimSpace(saved.SaveDir)
				cfg.SaveDirChosen = true
			}
			if saved.Port > 0 && saved.Port < 65536 {
				cfg.Port = saved.Port
			}
			if p := sanitizeDropProxyName(saved.ProxyName); p != "" {
				cfg.ProxyName = p
			}
			if t := normalizeDropTunnelProvider(saved.DefaultTunnel); t != "" && t != dropTunnelNone {
				cfg.DefaultTunnel = t
			}
			if saved.TunnelByDefault != nil {
				cfg.TunnelByDefault = *saved.TunnelByDefault
			}
		}
	}
	return cfg
}

const (
	dropDefaultDlStreams = 6
	dropMaxDlStreams     = 16
)

func clampDropStreams(n int) int {
	if n <= 0 {
		return dropDefaultDlStreams
	}
	if n > dropMaxDlStreams {
		return dropMaxDlStreams
	}
	return n
}

func (a *App) dropConfig() DropConfig {
	dropMu.Lock()
	defer dropMu.Unlock()
	return a.dropConfigLocked()
}

func (a *App) dropSaveConfigLocked(cfg DropConfig) error {
	if !cfg.SaveDirChosen && cfg.SaveDir == filepath.Join(a.dir, "guest-drops") {
		cfg.SaveDir = "" // the default is not saved, so File Drop still asks for a folder
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	tmp := a.dropCfgFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.dropCfgFile())
}

type dropJobsCacheEntry struct {
	jobs     []DropJob
	modTime  time.Time
	size     int64
	lastSave time.Time
	dirty    bool
}

type dropDirProbeEntry struct {
	err error
	at  time.Time
}

var (
	dropJobsCache     = map[string]*dropJobsCacheEntry{}
	dropDirProbeCache = map[string]dropDirProbeEntry{}
)

const (
	dropJobsFlushInterval = 1500 * time.Millisecond
	dropDirProbeTTL       = 30 * time.Second
)

func cloneDropJobs(src []DropJob) []DropJob {
	out := make([]DropJob, len(src))
	for i := range src {
		out[i] = src[i]
		if src[i].Files != nil {
			files := make([]DropFile, len(src[i].Files))
			copy(files, src[i].Files)
			out[i].Files = files
		}
	}
	return out
}

func dropDirWritableCached(dir string) error {
	now := time.Now()
	dropMu.Lock()
	ent, ok := dropDirProbeCache[dir]
	dropMu.Unlock()
	if ok && now.Sub(ent.at) < dropDirProbeTTL {
		return ent.err
	}
	err := dropDirWritable(dir)
	dropMu.Lock()
	dropDirProbeCache[dir] = dropDirProbeEntry{err: err, at: now}
	dropMu.Unlock()
	return err
}

func dropDirProbeInvalidate(dir string) {
	dropMu.Lock()
	if dir == "" {
		clear(dropDirProbeCache)
	} else {
		delete(dropDirProbeCache, dir)
	}
	dropMu.Unlock()
}

func (a *App) dropJobsLocked() []DropJob {
	path := a.dropJobsFile()
	var jobs []DropJob
	loadedFromDisk := false
	if ent, ok := dropJobsCache[path]; ok {
		if ent.dirty {
			jobs = cloneDropJobs(ent.jobs)
		} else if fi, err := os.Stat(path); err == nil && fi.ModTime().Equal(ent.modTime) && fi.Size() == ent.size {
			jobs = cloneDropJobs(ent.jobs)
		} else if err != nil && len(ent.jobs) == 0 && ent.modTime.IsZero() {
			jobs = cloneDropJobs(ent.jobs)
		}
	}
	if jobs == nil {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &jobs)
			loadedFromDisk = true
		} else {
			jobs = []DropJob{}
		}
		if fi, err := os.Stat(path); err == nil {
			dropJobsCache[path] = &dropJobsCacheEntry{
				jobs:     cloneDropJobs(jobs),
				modTime:  fi.ModTime(),
				size:     fi.Size(),
				lastSave: time.Now(),
			}
		} else if !loadedFromDisk {
			dropJobsCache[path] = &dropJobsCacheEntry{
				jobs:     []DropJob{},
				lastSave: time.Now(),
			}
		}
	}
	now := time.Now().Unix()
	changed := false
	for i := range jobs {
		if jobs[i].Status == "transferring" && now-jobs[i].UpdatedAt > dropStaleTransferSec {
			jobs[i].Status = "disconnected"
			jobs[i].RateBps = 0
			for j := range jobs[i].Files {
				if jobs[i].Files[j].Status == "uploading" {
					jobs[i].Files[j].Status = "pending"
					jobs[i].Files[j].RateBps = 0
				}
			}
			changed = true
		}
		if (jobs[i].Status == "awaiting" || jobs[i].Status == "disconnected") && jobs[i].ExpiresAt > 0 && now > jobs[i].ExpiresAt {
			jobs[i].Status = "expired"
			jobs[i].RateBps = 0
			changed = true
		}
	}
	if changed {
		_ = a.dropSaveJobsLocked(jobs)
	}
	return jobs
}

func (a *App) dropSaveJobsLocked(jobs []DropJob) error {
	return a.dropSaveJobsThrottledLocked(jobs, true)
}

func (a *App) dropSaveJobsThrottledLocked(jobs []DropJob, force bool) error {
	if len(jobs) > dropMaxJobs {
		sort.Slice(jobs, func(i, j int) bool { return jobs[i].UpdatedAt > jobs[j].UpdatedAt })
		jobs = jobs[:dropMaxJobs]
	}
	path := a.dropJobsFile()
	now := time.Now()
	ent, ok := dropJobsCache[path]
	if !ok {
		ent = &dropJobsCacheEntry{}
		dropJobsCache[path] = ent
	}
	ent.jobs = cloneDropJobs(jobs)
	ent.dirty = true
	if !force && !ent.lastSave.IsZero() && now.Sub(ent.lastSave) < dropJobsFlushInterval {
		return nil
	}
	b, _ := json.Marshal(jobs)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ent.dirty = false
	ent.lastSave = now
	if fi, err := os.Stat(path); err == nil {
		ent.modTime = fi.ModTime()
		ent.size = fi.Size()
	}
	return nil
}

func sanitizeDropProxyName(s string) string {
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), "/"))
	if !dropProxyRe.MatchString(s) {
		return ""
	}
	if _, isView := fdViews[s]; isView {
		return ""
	}
	switch s {
	case "api", "assets", "guest", "mcp", "webcopy", "dsm.cgi", "favicon.ico", "robots.txt", ".well-known":
		return ""
	}
	return s
}

func (a *App) dropProxyName() string {
	return a.dropConfig().ProxyName
}

func dropHashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func dropSafeFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '<' || r == '>' || r == ':' || r == '"' || r == '/' || r == '\\' || r == '|' || r == '?' || r == '*' {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if len(name) > 180 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:180-len(ext)] + ext
	}
	return name
}

func dropSafeSubdir(jobID, title string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			return r
		}
		return '-'
	}, strings.TrimSpace(title))
	clean = strings.Trim(strings.Join(strings.Fields(clean), "_"), "-_")
	if len(clean) > 40 {
		clean = clean[:40]
	}
	if clean == "" {
		clean = "drop"
	}
	return jobID + "_" + clean
}

func dropDefaultTitle(label string) string {
	stamp := time.Now().Format("2006-01-02 15:04")
	if strings.TrimSpace(label) != "" {
		return strings.TrimSpace(label) + " - " + stamp
	}
	return "File Drop - " + stamp
}

// dropBaseURL builds the external URL base for guest drop links.
func (a *App) dropBaseURL(cfg DropConfig) string {
	fdCfg := a.frontDoorCfg()
	a.mu.Lock()
	master := decode[NodeRec](a.recGet("node", a.relayHolder()))
	host := ""
	if master != nil {
		host = a.ddnsForLocked(master)
		if host == "" {
			host = master.PublicIP
		}
	}
	a.mu.Unlock()
	if fdCfg.On {
		fdHost := strings.TrimSpace(fdCfg.Name)
		if fdHost == "" {
			fdHost = host
		}
		if fdHost != "" {
			p := fdCfg.outPort()
			if p == 443 {
				return "https://" + fdHost
			}
			return "https://" + net.JoinHostPort(fdHost, strconv.Itoa(p))
		}
	}
	if host == "" {
		return ""
	}
	return "https://" + net.JoinHostPort(host, strconv.Itoa(cfg.Port))
}

func (a *App) dropLinkURL(cfg DropConfig, tok, e2eKey string) string {
	base := a.dropBaseURL(cfg)
	if base == "" {
		return ""
	}
	return base + "/" + cfg.ProxyName + "#" + dropFragment(tok, e2eKey)
}

func (a *App) dropBuildExternalLink(cfg DropConfig, tok, e2eKey, provider string) (urlStr, directURL, tunnelURL, tunnelErr string) {
	directURL = a.dropLinkURL(cfg, tok, e2eKey)
	frag := dropFragment(tok, e2eKey)
	p := normalizeDropTunnelProvider(provider)
	if p != "" && p != dropTunnelNone {
		tu, err := a.ensureDropTunnel(p)
		if err != nil {
			tunnelErr = err.Error()
		} else if tu != "" {
			tunnelURL = strings.TrimRight(tu, "/") + "/" + cfg.ProxyName + "#" + frag
			urlStr = tunnelURL
			return
		}
	}
	urlStr = directURL
	return
}

func dropLinkWarn(urlStr, tunnelErr string) string {
	if tunnelErr != "" {
		if urlStr != "" {
			return "Tunnel could not start (" + tunnelErr + "). Using the direct cluster link instead."
		}
		return "Tunnel could not start (" + tunnelErr + "), and this cluster has no internet address yet."
	}
	if urlStr == "" {
		return "This cluster has no internet address yet (no DDNS name or public IP), so the link only works on the local network."
	}
	return ""
}

func (a *App) isDropMaster() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.inSite() {
		return true
	}
	h := a.relayHolder()
	return h == "" || h == a.node.NodeID
}

func (a *App) dropMasterOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.isDropMaster() {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (a *App) dropMasterCheck(w http.ResponseWriter, r *http.Request, c *Ctx) bool {
	a.mu.Lock()
	master := a.relayHolder()
	self := a.node.NodeID
	a.mu.Unlock()
	if master != "" && master != self {
		if c.Proxied {
			fail(w, 400, "already forwarded")
			return false
		}
		a.proxy(w, r, c, master)
		return false
	}
	return true
}

func dropFailLimited(ip string) bool {
	now := time.Now()
	dropFails.Lock()
	defer dropFails.Unlock()
	kept := dropFails.m[ip][:0]
	for _, t := range dropFails.m[ip] {
		if now.Sub(t) < 10*time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(dropFails.m, ip)
		return false
	}
	dropFails.m[ip] = kept
	return len(kept) >= 10
}

func dropRecordFail(ip string) {
	dropFails.Lock()
	dropFails.m[ip] = append(dropFails.m[ip], time.Now())
	dropFails.Unlock()
}

func (a *App) dropFindByTokenLocked(jobs []DropJob, tok string) int {
	if tok == "" {
		return -1
	}
	h := dropHashToken(tok)
	for i := range jobs {
		if jobs[i].TokenHash != "" && hmac.Equal([]byte(jobs[i].TokenHash), []byte(h)) {
			return i
		}
	}
	return -1
}

// dropHasSpace checks whether saveDir has enough free bytes for remainingBytes.
// Never returns path or capacity details to unauthenticated callers.
func dropHasSpace(saveDir string, remainingBytes int64) bool {
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return false
	}
	free, ok := diskFree(saveDir)
	if !ok {
		return true // if OS stat is unavailable, do not falsely block
	}
	if remainingBytes < 0 {
		remainingBytes = 0
	}
	needed := uint64(remainingBytes) + dropHeadroomBytes
	return free >= needed
}

// ---------- Dedicated Port Listener (default 47116) ----------

func (a *App) dropGuestHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		b, err := webFS.ReadFile("web/" + name)
		if err != nil || strings.Contains(name, "..") {
			http.NotFound(w, r)
			return
		}
		ct := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".webp": "image/webp"}[filepath.Ext(name)]
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	})
	m.HandleFunc("POST /api/drop/verify", a.hDropVerify)
	m.HandleFunc("POST /api/drop/init", a.hDropInit)
	m.HandleFunc("POST /api/drop/chunk", a.hDropChunk)
	m.HandleFunc("POST /api/drop/complete", a.hDropComplete)
	m.HandleFunc("POST /api/drop/share/status", a.hDropShareStatus)
	m.HandleFunc("POST /api/drop/share/direct", a.hDropShareDirectReq)
	m.HandleFunc("GET /api/drop/file", a.hDropFileDownload)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		seg, rest := fdSplit(r.URL.Path)
		p := a.dropProxyName()
		if r.URL.Path == "/" || (seg == p && (rest == "" || rest == "/")) {
			a.hDropPage(w, r)
			return
		}
		http.NotFound(w, r)
	})
	return m
}

func (a *App) dropPortLoop() {
	time.Sleep(4 * time.Second)
	upnpMappedPort := 0
	upnpCheckTick := 0
	for {
		a.mu.Lock()
		inSite := a.inSite()
		master := a.relayHolder() == a.node.NodeID
		upnp := a.node.UPnP
		a.mu.Unlock()
		cfg := a.dropConfig()
		dropSrvMu.Lock()
		curSrv := dropSrv
		curPort := dropPortN
		dropSrvMu.Unlock()

		want := inSite && master && cfg.Port > 0
		if want && (curSrv == nil || curPort != cfg.Port) {
			if upnpMappedPort > 0 && upnpMappedPort != cfg.Port {
				upnpUnmap(upnpMappedPort, "TCP")
				upnpMappedPort = 0
			}
			a.dropPortStop()
			a.dropPortStart(cfg.Port)
		} else if !want && curSrv != nil {
			a.dropPortStop()
			a.stopAllDropTunnels()
		}
		if want && upnp {
			if upnpMappedPort != cfg.Port || upnpCheckTick%8 == 0 {
				if _, err := upnpEnsure(cfg.Port, "TCP", "Action Tunnel File Drop"); err == nil {
					upnpMappedPort = cfg.Port
				} else if upnpMappedPort != cfg.Port {
					logf("drop: UPnP map TCP %d failed: %v", cfg.Port, err)
				}
			}
			upnpCheckTick++
		} else if upnpMappedPort > 0 {
			upnpUnmap(upnpMappedPort, "TCP")
			upnpMappedPort = 0
			upnpCheckTick = 0
		}
		if want {
			a.reconcileDropTunnels()
		}
		time.Sleep(15 * time.Second)
	}
}

func (a *App) dropPortStart(port int) {
	a.mu.Lock()
	own := a.cert
	a.mu.Unlock()
	tc := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			if c := clusterCert("main"); c != nil {
				return c, nil
			}
			return &own, nil
		},
	}
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           a.floodWrap(a.dropGuestHandler()), // 0.9.9: flood guard
		TLSConfig:         tc,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          log.New(io.Discard, "", 0),
		HTTP2: &http.HTTP2Config{
			MaxReadFrameSize:              1 << 20, // 1 MiB frames (up from 16 KiB)
			MaxReceiveBufferPerConnection: 3 << 20, // 3 MiB window (up from 1 MiB)
			MaxReceiveBufferPerStream:     3 << 20, // 3 MiB per-stream window
		},
	}
	ln, err := a.guardListen(srv.Addr)
	if err != nil {
		logf("drop: listen :%d failed: %v", port, err)
		return
	}
	dropSrvMu.Lock()
	dropSrv = srv
	dropPortN = port
	dropSrvMu.Unlock()
	logf("drop: listening on :%d", port)
	go func() {
		_ = srv.ServeTLS(ln, "", "")
	}()
}

func (a *App) dropPortStop() {
	dropSrvMu.Lock()
	srv := dropSrv
	dropSrv = nil
	dropPortN = 0
	dropSrvMu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// ---------- Guest HTTP Handlers (no Action Tunnel sign-in) ----------

func (a *App) hDropPage(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/drop.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Write(b)
}

func (a *App) hDropVerify(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts: wait a few minutes")
		return
	}
	var in struct {
		Token     string `json:"token"`
		SessionID string `json:"sessionId"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	tok := strings.TrimSpace(in.Token)
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	idx := a.dropFindByTokenLocked(jobs, tok)
	if idx < 0 {
		dropMu.Unlock()
		if a.hDropShareVerify(w, r, tok, in.SessionID) {
			return
		}
		dropRecordFail(ip)
		time.Sleep(500 * time.Millisecond)
		fail(w, 404, "This drop link is invalid, expired, or has already been completed.")
		return
	}
	j := jobs[idx]
	dropLiveTouch("recv:"+j.ID, "recv", j.ID, dropTunOf(j.TunnelProvider))
	if j.Status == "completed" {
		dropMu.Unlock()
		fail(w, 410, "This upload job has already been completed.")
		return
	}
	if j.Status == "expired" || (j.ExpiresAt > 0 && time.Now().Unix() > j.ExpiresAt) {
		dropMu.Unlock()
		fail(w, 410, "This upload link has expired. Ask the sender for a new link.")
		return
	}
	// Never return SaveSubdir, SaveDir, or internal node details.
	filesOut := make([]map[string]any, 0, len(j.Files))
	for _, f := range j.Files {
		filesOut = append(filesOut, map[string]any{
			"name":        f.Name,
			"size":        f.Size,
			"received":    f.Received,
			"fingerprint": f.Fingerprint,
			"status":      f.Status,
		})
	}
	dropMu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok":              true,
		"mode":            "upload",
		"jobId":           j.ID,
		"linkLabel":       j.LinkLabel,
		"defaultTitle":    dropDefaultTitle(j.LinkLabel),
		"existingTitle":   j.Title,
		"existingComment": j.Comment,
		"status":          j.Status,
		"encrypted":       r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		"e2e":             j.E2EKey != "",
		"expiresAt":       j.ExpiresAt,
		"tunnelProvider":  j.TunnelProvider,
		"tunnelExpiresAt": dropTunnelExpiresAt(j.TunnelProvider),
		"files":           filesOut,
	})
}

func (a *App) hDropInit(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts: wait a few minutes")
		return
	}
	var in struct {
		Token   string `json:"token"`
		Title   string `json:"title"`
		Comment string `json:"comment"`
		Files   []struct {
			Name        string `json:"name"`
			Size        int64  `json:"size"`
			Fingerprint string `json:"fingerprint"`
		} `json:"files"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || len(in.Files) == 0 {
		fail(w, 400, "Please select at least one file to upload.")
		return
	}

	// Check the save folder before anything else (outside dropMu: granting DSM access can
	// take a few seconds). Only for a valid link, so strangers can't make it try.
	dropMu.Lock()
	saveDir := a.dropConfigLocked().SaveDir
	known := a.dropFindByTokenLocked(a.dropJobsLocked(), strings.TrimSpace(in.Token)) >= 0
	dropMu.Unlock()
	if known {
		if _, err := a.dropPrepareSaveDir(saveDir); err != nil {
			a.dropSaveDirAlert(saveDir, err)
			fail(w, 500, dropGuestSaveDirMsg)
			return
		}
	}

	dropMu.Lock()
	cfg := a.dropConfigLocked()
	jobs := a.dropJobsLocked()
	idx := a.dropFindByTokenLocked(jobs, strings.TrimSpace(in.Token))
	if idx < 0 {
		dropMu.Unlock()
		dropRecordFail(ip)
		fail(w, 404, "This upload link is invalid or expired.")
		return
	}
	j := &jobs[idx]
	dropLiveTouch("recv:"+j.ID, "recv", j.ID, dropTunOf(j.TunnelProvider))
	if j.Status == "completed" {
		dropMu.Unlock()
		fail(w, 410, "This upload job has already been completed.")
		return
	}
	if j.Status == "expired" || (j.ExpiresAt > 0 && time.Now().Unix() > j.ExpiresAt) {
		dropMu.Unlock()
		fail(w, 410, "This upload link has expired.")
		return
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		if j.Title != "" {
			title = j.Title
		} else {
			title = dropDefaultTitle(j.LinkLabel)
		}
	}
	if len(title) > 120 {
		title = title[:120]
	}
	comment := strings.TrimSpace(in.Comment)
	if len(comment) > 2000 {
		comment = comment[:2000]
	}
	j.Title = title
	j.RemoteIP = dropGuestIP(r)
	if comment != "" {
		j.Comment = comment
	}
	if j.SaveSubdir == "" {
		j.SaveSubdir = dropSafeSubdir(j.ID, j.Title)
	}
	jobDir := filepath.Join(cfg.SaveDir, j.SaveSubdir)
	if err := dropDirWritable(jobDir); err != nil {
		dropMu.Unlock()
		a.dropSaveDirAlert(jobDir, err)
		fail(w, 500, dropGuestSaveDirMsg)
		return
	}

	// Match existing files for resume support (name + size + fingerprint).
	existingByKey := map[string]DropFile{}
	for _, ef := range j.Files {
		existingByKey[ef.Name+"|"+strconv.FormatInt(ef.Size, 10)+"|"+ef.Fingerprint] = ef
	}

	newFiles := make([]DropFile, 0, len(in.Files))
	var totalBytes, receivedBytes, remainingBytes int64
	now := time.Now().Unix()
	usedNames := map[string]int{}
	for _, rf := range in.Files {
		if rf.Size < 0 {
			dropMu.Unlock()
			fail(w, 400, "Invalid file size.")
			return
		}
		safe := dropSafeFileName(rf.Name)
		if c := usedNames[safe]; c > 0 {
			ext := filepath.Ext(safe)
			base := strings.TrimSuffix(safe, ext)
			safe = fmt.Sprintf("%s_(%d)%s", base, c, ext)
		}
		usedNames[safe]++

		key := safe + "|" + strconv.FormatInt(rf.Size, 10) + "|" + rf.Fingerprint
		df := DropFile{
			Name:        safe,
			Size:        rf.Size,
			Fingerprint: rf.Fingerprint,
			Status:      "pending",
			UpdatedAt:   now,
		}
		if prev, ok := existingByKey[key]; ok {
			if prev.Status == "completed" {
				finalPath := filepath.Join(jobDir, safe)
				if st, err := os.Stat(finalPath); err == nil && st.Size() == rf.Size {
					df.Received = rf.Size
					df.Status = "completed"
				}
			} else {
				partPath := filepath.Join(jobDir, ".part_"+safe)
				if st, err := os.Stat(partPath); err == nil && st.Size() <= rf.Size {
					df.Received = st.Size()
				}
			}
		}
		if df.Size == 0 && df.Status != "completed" {
			// Empty 0-byte file: create immediately.
			if f, err := os.OpenFile(filepath.Join(jobDir, safe), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
				_ = f.Close()
				df.Status = "completed"
			}
		}
		totalBytes += df.Size
		receivedBytes += df.Received
		if df.Size > df.Received {
			remainingBytes += df.Size - df.Received
		}
		newFiles = append(newFiles, df)
	}

	// Space check with zero-disclosure error message.
	if !dropHasSpace(cfg.SaveDir, remainingBytes) {
		dropMu.Unlock()
		fail(w, 507, "Unable to start transfer: destination storage is currently full. Please contact the person who sent you this link.")
		return
	}

	j.Files = newFiles
	j.TotalBytes = totalBytes
	j.ReceivedBytes = receivedBytes
	j.UpdatedAt = now
	j.Status = "transferring"
	allDone := true
	for _, f := range j.Files {
		if f.Status != "completed" {
			allDone = false
			break
		}
	}
	if allDone {
		j.Status = "completed"
	}
	if err := a.dropSaveJobsLocked(jobs); err != nil {
		dropMu.Unlock()
		fail(w, 500, "Unable to save transfer state.")
		return
	}
	filesOut := make([]map[string]any, 0, len(j.Files))
	for _, f := range j.Files {
		filesOut = append(filesOut, map[string]any{
			"name":        f.Name,
			"size":        f.Size,
			"received":    f.Received,
			"fingerprint": f.Fingerprint,
			"status":      f.Status,
		})
	}
	dropMu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok":         true,
		"jobId":      j.ID,
		"title":      title,
		"totalBytes": totalBytes,
		"files":      filesOut,
	})
}

func (a *App) hDropChunk(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if dropFailLimited(ip) {
		fail(w, 429, "too many invalid attempts")
		return
	}
	tok := strings.TrimSpace(r.Header.Get("X-Drop-Token"))
	jobID := strings.TrimSpace(r.Header.Get("X-Drop-Job"))
	fileName, _ := url.QueryUnescape(r.Header.Get("X-Drop-File"))
	fileName = dropSafeFileName(fileName)
	offset, errOff := strconv.ParseInt(r.Header.Get("X-Drop-Offset"), 10, 64)
	size, errSz := strconv.ParseInt(r.Header.Get("X-Drop-Size"), 10, 64)
	fp := strings.TrimSpace(r.Header.Get("X-Drop-Fingerprint"))
	rateBps, _ := strconv.ParseInt(r.Header.Get("X-Drop-Rate"), 10, 64)
	committedHdr := strings.TrimSpace(r.Header.Get("X-Drop-Committed"))
	hasCommitted := committedHdr != ""
	committed, errCom := int64(0), error(nil)
	if hasCommitted {
		committed, errCom = strconv.ParseInt(committedHdr, 10, 64)
	}
	if tok == "" || jobID == "" || errOff != nil || errSz != nil || errCom != nil || offset < 0 || size < 0 || offset > size || committed < 0 || committed > size {
		fail(w, 400, "invalid chunk headers")
		return
	}

	isE2E := r.Header.Get("X-Drop-E2E") == "1"
	maxRead := int64(dropMaxChunkBytes + 1)
	if isE2E {
		maxRead += dropGCMOverhead
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRead))
	if err != nil || int64(len(body)) > maxRead-1 {
		fail(w, 413, "chunk too large")
		return
	}

	dropMu.Lock()
	cfg := a.dropConfigLocked()
	jobs := a.dropJobsLocked()
	idx := a.dropFindByTokenLocked(jobs, tok)
	if idx < 0 || jobs[idx].ID != jobID {
		dropMu.Unlock()
		dropRecordFail(ip)
		fail(w, 404, "invalid upload session")
		return
	}
	j := &jobs[idx]
	dropLiveTouch("recv:"+j.ID, "recv", j.ID, dropTunOf(j.TunnelProvider))
	e2eKey := j.E2EKey
	if j.Status == "completed" {
		// 0.9.8: a resent last chunk (its first reply was lost, e.g. by a tunnel) of a file that
		// arrived whole is answered OK, so the guest page does not report a failed upload
		for _, f := range j.Files {
			if f.Name == fileName && f.Size == size && f.Fingerprint == fp && f.Status == "completed" {
				dropMu.Unlock()
				writeJSON(w, 200, map[string]any{"ok": true, "received": f.Size, "completed": true})
				return
			}
		}
		dropMu.Unlock()
		fail(w, 410, "job already completed")
		return
	}
	fIdx := -1
	for i := range j.Files {
		if j.Files[i].Name == fileName && j.Files[i].Size == size && j.Files[i].Fingerprint == fp {
			fIdx = i
			break
		}
	}
	if fIdx < 0 {
		dropMu.Unlock()
		fail(w, 404, "file not registered in job")
		return
	}
	saveDir := cfg.SaveDir
	jobDir := filepath.Join(cfg.SaveDir, j.SaveSubdir)
	partPath := filepath.Join(jobDir, ".part_"+fileName)
	finalPath := filepath.Join(jobDir, fileName)
	dropMu.Unlock()

	// Decrypt outside dropMu so parallel chunks decrypt and write concurrently.
	if isE2E && e2eKey != "" {
		plain, decErr := dropDecryptGCM(e2eKey, body)
		if decErr != nil {
			fail(w, 400, "end-to-end decryption failed: invalid key or corrupted chunk")
			return
		}
		body = plain
	}
	if offset+int64(len(body)) > size {
		fail(w, 400, "chunk exceeds file size")
		return
	}
	if !dropHasSpace(saveDir, int64(len(body))) {
		fail(w, 507, "Unable to continue transfer: destination storage is full.")
		return
	}

	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		fail(w, 500, "storage error")
		return
	}
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fail(w, 500, "unable to write chunk")
		return
	}
	_, werr := f.WriteAt(body, offset)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		fail(w, 500, "failed writing chunk")
		return
	}

	newRecv := offset + int64(len(body))
	trackRecv := newRecv
	if hasCommitted {
		trackRecv = committed
	}
	fileCompleted := newRecv >= size && (!hasCommitted || committed >= size)
	if fileCompleted {
		_ = os.Rename(partPath, finalPath)
	}

	jobCompleted := false
	dropMu.Lock()
	jobs = a.dropJobsLocked()
	idx = a.dropFindByTokenLocked(jobs, tok)
	if idx >= 0 && fIdx < len(jobs[idx].Files) {
		j := &jobs[idx]
		df := &j.Files[fIdx]
		if trackRecv > df.Received {
			df.Received = trackRecv
		}
		df.UpdatedAt = time.Now().Unix()
		if fileCompleted {
			df.Status = "completed"
			df.RateBps = 0
		} else {
			df.Status = "uploading"
			df.RateBps = rateBps
		}
		var totalRecv int64
		allDone := true
		for _, f := range j.Files {
			totalRecv += f.Received
			if f.Status != "completed" {
				allDone = false
			}
		}
		j.ReceivedBytes = totalRecv
		j.UpdatedAt = df.UpdatedAt
		j.RateBps = rateBps
		if allDone {
			j.Status = "completed"
			j.RateBps = 0
			jobCompleted = true
		} else {
			j.Status = "transferring"
		}
		_ = a.dropSaveJobsThrottledLocked(jobs, fileCompleted || jobCompleted)
	}
	dropMu.Unlock()
	// the reply goes out first: closing a tunnel before it lost the last chunk's answer
	writeJSON(w, 200, map[string]any{"ok": true, "received": newRecv, "completed": fileCompleted})
	if jobCompleted {
		a.reconcileDropTunnels()
	}
}

func (a *App) hDropComplete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token     string `json:"token"`
		JobID     string `json:"jobId"`
		ShareID   string `json:"shareId"`
		SessionID string `json:"sessionId"`
		Ack       bool   `json:"ack"`
		Proof     string `json:"proof"` // Send links: "saved" or "received" (see drop_jobs_send.go)
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	tok := strings.TrimSpace(in.Token)
	if tok == "" {
		if ck, err := r.Cookie("at_drop_tok"); err == nil {
			tok = strings.TrimSpace(ck.Value)
		}
	}
	if tok == "" {
		fail(w, 400, "missing token")
		return
	}
	if in.ShareID != "" || in.JobID == "" {
		if a.hDropShareComplete(w, r, tok, strings.TrimSpace(in.ShareID), strings.TrimSpace(in.SessionID), in.Proof) {
			return
		}
		if in.JobID == "" {
			fail(w, 404, "invalid session")
			return
		}
	}
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	idx := a.dropFindByTokenLocked(jobs, tok)
	if idx < 0 || jobs[idx].ID != in.JobID {
		dropMu.Unlock()
		fail(w, 404, "invalid upload session")
		return
	}
	j := &jobs[idx]
	allDone := len(j.Files) > 0
	for _, f := range j.Files {
		if f.Status != "completed" {
			allDone = false
			break
		}
	}
	if !allDone {
		dropMu.Unlock()
		fail(w, 409, "not all files have completed")
		return
	}
	prov := dropTunOf(j.TunnelProvider)
	j.Status = "completed"
	j.RateBps = 0
	j.TokenHash = "" // retire token on completion
	j.UpdatedAt = time.Now().Unix()
	_ = a.dropSaveJobsLocked(jobs)
	dropLiveClose("recv:" + j.ID)
	jobID := j.ID
	dropMu.Unlock()

	stillNeeded := false
	if prov != "" {
		stillNeeded = a.activeDropTunnelProviders()[prov]
	}
	tunnelClosing := prov != "" && !stillNeeded
	logf("drop: upload job %s confirmed complete and closed (tunnelClosing=%v)", jobID, tunnelClosing)
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"mode":          "upload",
		"closed":        true,
		"tunnelClosing": tunnelClosing,
	})
	a.reconcileDropTunnelsSoon(dropHandshakeFlushDelay)
}

// ---------- Authenticated Action Tunnel Admin Handlers ----------

func (a *App) hDropAdmin(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	jobs := a.dropJobsLocked()
	jobs = append(jobs, a.dropSendJobsLocked()...)
	shares := a.dropSharesLocked()
	dropMu.Unlock()

	// after 1.0.1: the save folder is a published shared folder (published as "File Drop"
	// when it is not in one yet), so received files open in Files
	saveLoc := ""
	if cfg.SaveDirChosen {
		saveLoc, _ = a.dropEnsurePublished(cfg.SaveDir, c)
	}

	sort.Slice(jobs, func(i, j int) bool { return jobs[i].UpdatedAt > jobs[j].UpdatedAt })
	sort.Slice(shares, func(i, j int) bool { return shares[i].UpdatedAt > shares[j].UpdatedAt })
	sharesOut := make([]map[string]any, 0, len(shares))
	for _, s := range shares {
		sFiles := make([]map[string]any, 0, len(s.Files))
		for _, f := range s.Files {
			sFiles = append(sFiles, map[string]any{
				"id":      f.ID,
				"name":    f.RelPath,
				"size":    f.Size,
				"modTime": f.ModTime,
			})
		}
		sharesOut = append(sharesOut, map[string]any{
			"id":         s.ID,
			"title":      s.Title,
			"createdBy":  s.CreatedBy,
			"createdAt":  s.CreatedAt,
			"updatedAt":  s.UpdatedAt,
			"expiresAt":  s.ExpiresAt,
			"maxUses":    s.MaxUses,
			"uses":       s.Uses,
			"totalBytes": s.TotalBytes,
			"tunnel":     s.Tunnel,
			"closed":     s.Closed,
			"keepOpen":   s.KeepOpen,
			"closedAt":   s.ClosedAt,
			"files":      sFiles,
			"directReqs": dropDirectReqsFor(s, c),
			"fromShare":  s.FromShare,
		})
	}
	incomplete := []map[string]any{}
	completed := []map[string]any{}
	for _, j := range jobs {
		item := map[string]any{
			"id":             j.ID,
			"title":          j.Title,
			"comment":        j.Comment,
			"linkLabel":      j.LinkLabel,
			"createdBy":      j.CreatedBy,
			"status":         j.Status,
			"createdAt":      j.CreatedAt,
			"updatedAt":      j.UpdatedAt,
			"expiresAt":      j.ExpiresAt,
			"totalBytes":     j.TotalBytes,
			"receivedBytes":  j.ReceivedBytes,
			"rateBps":        j.RateBps,
			"saveSubdir":     j.SaveSubdir,
			"files":          j.Files,
			"kind":           dropKindOf(j),
			"remoteIp":       j.RemoteIP,
			"tunnelProvider": j.TunnelProvider,
			"openLoc":        a.dropJobOpenLoc(j, cfg, saveLoc),
		}
		if j.Status == "completed" {
			completed = append(completed, item)
		} else {
			incomplete = append(incomplete, item)
		}
	}

	a.mu.Lock()
	masterID := a.relayHolder()
	a.mu.Unlock()

	saveDirErr := ""
	var saveDirFree uint64
	if cfg.SaveDirChosen {
		if err := dropDirWritableCached(cfg.SaveDir); err != nil {
			saveDirErr = dropSaveDirHint(cfg.SaveDir, err)
		}
		if free, ok := diskFree(cfg.SaveDir); ok {
			saveDirFree = free
		}
	}

	writeJSON(w, 200, map[string]any{
		"config": map[string]any{
			"saveDir":         cfg.SaveDir,
			"saveDirChosen":   cfg.SaveDirChosen,
			"saveLoc":         saveLoc,
			"saveDirError":    saveDirErr,
			"saveDirFree":     saveDirFree,
			"port":            cfg.Port,
			"proxyName":       cfg.ProxyName,
			"defaultTunnel":   cfg.DefaultTunnel,
			"tunnelByDefault": cfg.TunnelByDefault,
			"dlStreams":       cfg.DlStreams,
			"baseUrl":         a.dropBaseURL(cfg),
			"masterNodeId":    masterID,
			"canEdit":         c.U.Master || c.U.can("devices.config", "*"),
		},
		"tunnels":    a.dropTunnelsStatus(),
		"shares":     sharesOut,
		"incomplete": incomplete,
		"completed":  completed,
	})
}

func (a *App) hDropConfigSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	if !c.U.Master && !c.U.can("devices.config", "*") {
		fail(w, 403, "admin permission required")
		return
	}
	var in struct {
		SaveDir         string `json:"saveDir"`
		Port            int    `json:"port"`
		ProxyName       string `json:"proxyName"`
		DefaultTunnel   string `json:"defaultTunnel"`
		TunnelByDefault *bool  `json:"tunnelByDefault"`
		DlStreams       int    `json:"dlStreams"`
		// after 1.0.1: the save folder as a Files location in one of the Cluster Master's
		// published folders (the File Drop page's folder browser sends this)
		SaveLoc string `json:"saveLoc"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	if l := strings.TrimSpace(in.SaveLoc); l != "" {
		p, err := a.dropResolveLoc(l)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		in.SaveDir = p
	}
	newDir := ""
	if strings.TrimSpace(in.SaveDir) != "" {
		// prove the folder is writable (an existing read-only folder used to pass here and
		// then refuse every guest upload); on a Synology NAS this also tries to grant access
		newDir = filepath.Clean(strings.TrimSpace(in.SaveDir))
		if _, err := a.dropPrepareSaveDir(newDir); err != nil {
			fail(w, 400, dropSaveDirHint(newDir, err))
			return
		}
	}
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	if newDir != "" {
		dir := newDir
		cfg.SaveDir = dir
		cfg.SaveDirChosen = true
	}
	if in.Port > 0 {
		if in.Port < 1024 || in.Port > 65535 {
			dropMu.Unlock()
			fail(w, 400, "port must be between 1024 and 65535")
			return
		}
		cfg.Port = in.Port
	}
	if strings.TrimSpace(in.ProxyName) != "" {
		p := sanitizeDropProxyName(in.ProxyName)
		if p == "" {
			dropMu.Unlock()
			fail(w, 400, "invalid or reserved reverse proxy name")
			return
		}
		cfg.ProxyName = p
	}
	if strings.TrimSpace(in.DefaultTunnel) != "" {
		t := normalizeDropTunnelProvider(in.DefaultTunnel)
		if t == "" || t == dropTunnelNone {
			dropMu.Unlock()
			fail(w, 400, "invalid default tunnel provider")
			return
		}
		cfg.DefaultTunnel = t
	}
	if in.TunnelByDefault != nil {
		cfg.TunnelByDefault = *in.TunnelByDefault
	}
	if in.DlStreams > 0 {
		cfg.DlStreams = clampDropStreams(in.DlStreams)
	}
	if err := a.dropSaveConfigLocked(cfg); err != nil {
		dropMu.Unlock()
		fail(w, 500, err.Error())
		return
	}
	dropMu.Unlock()
	if newDir != "" {
		dropDirProbeInvalidate(newDir)
	}
	saveLoc, published := "", false
	if newDir != "" {
		saveLoc, published = a.dropEnsurePublished(newDir, c)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "config": cfg, "saveLoc": saveLoc, "published": published})
}

func (a *App) hDropLinkCreate(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		Label          string  `json:"label"`
		Hours          float64 `json:"hours"`
		UseTunnel      *bool   `json:"useTunnel"`
		TunnelProvider string  `json:"tunnelProvider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
		fail(w, 400, "bad request")
		return
	}
	if in.Hours <= 0 {
		in.Hours = 72
	}
	if in.Hours > 24*30 {
		in.Hours = 24 * 30
	}
	tok := randHex(24)
	e2eKey := dropGenE2EKey()
	now := time.Now()
	label := strings.TrimSpace(in.Label)
	if len(label) > 60 {
		label = label[:60]
	}
	j := DropJob{
		ID:        randHex(6),
		Title:     dropDefaultTitle(label),
		LinkLabel: label,
		CreatedBy: c.Name,
		TokenHash: dropHashToken(tok),
		E2EKey:    e2eKey,
		Status:    "awaiting",
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
		ExpiresAt: now.Add(time.Duration(in.Hours * float64(time.Hour))).Unix(),
		Files:     []DropFile{},
	}
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	useTunnel := cfg.TunnelByDefault
	if in.UseTunnel != nil {
		useTunnel = *in.UseTunnel
	}
	provider := cfg.DefaultTunnel
	if strings.TrimSpace(in.TunnelProvider) != "" {
		if norm := normalizeDropTunnelProvider(in.TunnelProvider); norm != "" {
			provider = norm
		}
	}
	if !useTunnel {
		provider = dropTunnelNone
	} else {
		j.TunnelProvider = provider
	}
	jobs := a.dropJobsLocked()
	err := a.dropSaveJobsLocked(append(jobs, j))
	dropMu.Unlock()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	urlStr, directURL, tunnelURL, tunnelErr := a.dropBuildExternalLink(cfg, tok, e2eKey, provider)
	logf("drop: %s created upload link %s (tunnel=%s)", c.Name, j.ID, provider)
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"jobId":          j.ID,
		"url":            urlStr,
		"directUrl":      directURL,
		"tunnelUrl":      tunnelURL,
		"tunnelProvider": provider,
		"tunnelErr":      tunnelErr,
		"e2e":            true,
		"token":          tok,
		"expiresAt":      j.ExpiresAt,
		"warn":           dropLinkWarn(urlStr, tunnelErr),
	})
}

func (a *App) hDropLinkRegen(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	var in struct {
		JobID          string  `json:"jobId"`
		Hours          float64 `json:"hours"`
		UseTunnel      *bool   `json:"useTunnel"`
		TunnelProvider string  `json:"tunnelProvider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || strings.TrimSpace(in.JobID) == "" {
		fail(w, 400, "bad request")
		return
	}
	if in.Hours <= 0 {
		in.Hours = 72
	}
	if in.Hours > 24*30 {
		in.Hours = 24 * 30
	}

	tok := randHex(24)
	e2eKey := ""
	now := time.Now()
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	useTunnel := cfg.TunnelByDefault
	if in.UseTunnel != nil {
		useTunnel = *in.UseTunnel
	}
	provider := cfg.DefaultTunnel
	if strings.TrimSpace(in.TunnelProvider) != "" {
		if norm := normalizeDropTunnelProvider(in.TunnelProvider); norm != "" {
			provider = norm
		}
	}
	if !useTunnel {
		provider = dropTunnelNone
	}
	jobs := a.dropJobsLocked()
	found := false
	var exp int64
	for i := range jobs {
		if jobs[i].ID == in.JobID {
			if jobs[i].Status == "completed" {
				dropMu.Unlock()
				fail(w, 400, "completed jobs cannot regenerate links")
				return
			}
			if jobs[i].E2EKey == "" {
				jobs[i].E2EKey = dropGenE2EKey()
			}
			e2eKey = jobs[i].E2EKey
			jobs[i].TokenHash = dropHashToken(tok)
			if useTunnel {
				jobs[i].TunnelProvider = provider
			} else {
				jobs[i].TunnelProvider = ""
			}
			jobs[i].ExpiresAt = now.Add(time.Duration(in.Hours * float64(time.Hour))).Unix()
			if jobs[i].Status == "expired" {
				if jobs[i].ReceivedBytes > 0 {
					jobs[i].Status = "disconnected"
				} else {
					jobs[i].Status = "awaiting"
				}
			}
			jobs[i].UpdatedAt = now.Unix()
			exp = jobs[i].ExpiresAt
			found = true
			break
		}
	}
	if !found {
		dropMu.Unlock()
		fail(w, 404, "job not found")
		return
	}
	if err := a.dropSaveJobsLocked(jobs); err != nil {
		dropMu.Unlock()
		fail(w, 500, err.Error())
		return
	}
	dropMu.Unlock()
	logf("drop: %s regenerated upload link for job %s (tunnel=%s)", c.Name, in.JobID, provider)
	urlStr, directURL, tunnelURL, tunnelErr := a.dropBuildExternalLink(cfg, tok, e2eKey, provider)
	a.reconcileDropTunnels()
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"jobId":          in.JobID,
		"url":            urlStr,
		"directUrl":      directURL,
		"tunnelUrl":      tunnelURL,
		"tunnelProvider": provider,
		"tunnelErr":      tunnelErr,
		"e2e":            e2eKey != "",
		"token":          tok,
		"expiresAt":      exp,
		"warn":           dropLinkWarn(urlStr, tunnelErr),
	})
}

func (a *App) hDropJobDelete(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.dropMasterCheck(w, r, c) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		fail(w, 400, "missing id")
		return
	}
	dropMu.Lock()
	jobs := a.dropJobsLocked()
	out := jobs[:0]
	found := false
	for _, j := range jobs {
		if j.ID == id {
			if j.CreatedBy != c.Name && !c.U.Master && !c.U.can("devices.config", "*") {
				dropMu.Unlock()
				fail(w, 403, "not allowed to delete another user's job")
				return
			}
			found = true
			continue
		}
		out = append(out, j)
	}
	if found {
		_ = a.dropSaveJobsLocked(out)
	} else {
		// after 1.0.1: a Send job
		sjobs := a.dropSendJobsLocked()
		sout := sjobs[:0]
		for _, j := range sjobs {
			if j.ID == id {
				if j.CreatedBy != c.Name && !c.U.Master && !c.U.can("devices.config", "*") {
					dropMu.Unlock()
					fail(w, 403, "not allowed to delete another user's job")
					return
				}
				found = true
				continue
			}
			sout = append(sout, j)
		}
		if found {
			_ = a.dropSaveSendJobsLocked(sout)
		}
	}
	if !found {
		dropMu.Unlock()
		fail(w, 404, "job not found")
		return
	}
	dropMu.Unlock()
	a.reconcileDropTunnels()
	writeJSON(w, 200, map[string]any{"ok": true})
}
