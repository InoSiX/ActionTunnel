package main

// Synology DSM integration: the package's own window inside DSM (a CGI that relays to
// the local agent) and the install wizard's answers.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dsmBase = "/webman/3rdparty/ActionTunnel/index.cgi"

// dsmKey: a random secret the DSM window relay reads from the data folder, to tell the
// agent that a DSM administrator is the one asking (no setup code needed then).
func (a *App) writeDSMKey() {
	b := make([]byte, 24)
	rand.Read(b)
	a.dsmKey = hex.EncodeToString(b)
	os.WriteFile(filepath.Join(a.dir, "dsm.key"), []byte(a.dsmKey), 0o600)
	os.WriteFile(filepath.Join(a.dir, "port.txt"), []byte(strconv.Itoa(a.node.Port)), 0o644) // the DSM relay may run as another user
	os.Chmod(filepath.Join(a.dir, "cert.pem"), 0o644)                                        // the relay pins this certificate (a public file)
	if base := a.baseDir(); base != a.dir { // moved: the relay still looks in the package's folder
		os.WriteFile(filepath.Join(base, "port.txt"), []byte(strconv.Itoa(a.node.Port)), 0o644)
		if b, err := os.ReadFile(filepath.Join(a.dir, "cert.pem")); err == nil {
			os.WriteFile(filepath.Join(base, "cert.pem"), b, 0o644)
		}
	}
}

func (a *App) dsmAdmin(r *http.Request) bool {
	if !isLoopback(r) {
		return false
	}
	f := r.Header.Get("X-AT-Forwarded")
	if a.dsmKey != "" && strings.HasPrefix(f, "dsm-admin:") &&
		subtle.ConstantTimeCompare([]byte(f[len("dsm-admin:"):]), []byte(a.dsmKey)) == 1 {
		return true
	}
	// The relay forwards the DSM sign-in (cookie and SynoToken); ask DSM ourselves.
	if strings.HasPrefix(f, "dsm") {
		return dsmCheckAdmin(r.Header.Get("Cookie"), r.Header.Get("X-Syno-Token"), r.Header.Get("X-AT-DSM-Remote"))
	}
	return false
}

var dsmAuthCGI = "/usr/syno/synoman/webman/modules/authenticate.cgi"
var dsmCache = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

func pruneDSMCacheLocked(now time.Time) {
	for k, t := range dsmCache.m {
		if now.Sub(t) >= time.Minute {
			delete(dsmCache.m, k)
		}
	}
}

func pruneDSMCache() {
	dsmCache.Lock()
	pruneDSMCacheLocked(time.Now())
	dsmCache.Unlock()
}

func dsmCacheKey(cookie, token, remote string) string {
	h := sha256.Sum256([]byte(cookie))
	return token + "|" + remote + "|" + hex.EncodeToString(h[:])
}

// dsmCheckAdmin: DSM 7 tells who is signed in only with the session cookie AND its
// SynoToken. The answer is cached for a minute per token, remote and cookie.
func dsmCheckAdmin(cookie, token, remote string) bool {
	if cookie == "" || token == "" || len(token) > 200 || len(cookie) > 8192 {
		return false
	}
	key := dsmCacheKey(cookie, token, remote)
	dsmCache.Lock()
	t, ok := dsmCache.m[key]
	dsmCache.Unlock()
	if ok && time.Since(t) < time.Minute {
		return true
	}
	if _, err := os.Stat(dsmAuthCGI); err != nil {
		return false
	}
	cmd := exec.Command(dsmAuthCGI)
	cmd.Env = []string{"REQUEST_METHOD=GET", "HTTP_COOKIE=" + cookie, "HTTP_X_SYNO_TOKEN=" + token,
		"QUERY_STRING=SynoToken=" + url.QueryEscape(token), "REMOTE_ADDR=" + remote, "SERVER_PROTOCOL=HTTP/1.1", "PATH=/usr/bin:/bin:/usr/syno/bin"}
	b, err := cmd.Output()
	if err != nil {
		logf("DSM sign-in check failed: %v", err)
		return false
	}
	user := strings.TrimSpace(string(b))
	if i := strings.LastIndexByte(user, '\n'); i >= 0 { // some versions print headers first
		user = strings.TrimSpace(user[i+1:])
	}
	if !dsmUserIsAdmin(user) {
		logf("DSM window: %q is not a DSM administrator (or DSM did not confirm the sign-in)", user)
		return false
	}
	dsmCache.Lock()
	now := time.Now()
	pruneDSMCacheLocked(now)
	dsmCache.m[key] = now
	dsmCache.Unlock()
	return true
}

func dsmUserIsAdmin(user string) bool {
	if user == "" || strings.ContainsAny(user, " \n/\\:") || len(user) > 64 {
		return false
	}
	g, err := exec.Command("id", "-Gn", user).Output()
	if err == nil {
		for _, x := range strings.Fields(string(g)) {
			if x == "administrators" {
				return true
			}
		}
	}
	// fallback: the administrators line of /etc/group
	b, _ := os.ReadFile("/etc/group")
	for _, l := range strings.Split(string(b), "\n") {
		if p := strings.Split(l, ":"); len(p) == 4 && p[0] == "administrators" {
			for _, m := range strings.Split(p[3], ",") {
				if m == user {
					return true
				}
			}
		}
	}
	return false
}

// runCGI relays one request from the DSM window to the agent on this NAS.
// Paths travel in the query (?p=/api/...) so it works whatever DSM does with PATH_INFO.
func runCGI(dataDir string) {
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	bad := func(code int, msg string) {
		fmt.Fprintf(out, "Status: %d\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\n", code, msg)
	}
	port := 47110
	if b, err := os.ReadFile(filepath.Join(dataDir, "port.txt")); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p > 0 {
			port = p
		}
	}
	q, _ := url.ParseQuery(os.Getenv("QUERY_STRING"))
	p := q.Get("p")
	q.Del("p")
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
		bad(400, "bad path")
		return
	}
	target := "https://127.0.0.1:" + strconv.Itoa(port) + p
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	method := os.Getenv("REQUEST_METHOD")
	var body io.Reader
	if n, _ := strconv.ParseInt(os.Getenv("CONTENT_LENGTH"), 10, 64); n > 0 {
		body = io.LimitReader(os.Stdin, n)
	} else if method == "POST" || method == "PUT" {
		body = os.Stdin
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		bad(400, err.Error())
		return
	}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "HTTP_") && k != "HTTP_HOST" && dsmPassHeader(k) {
			req.Header.Set(strings.ReplaceAll(k[5:], "_", "-"), v)
		}
	}
	if ct := os.Getenv("CONTENT_TYPE"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("X-AT-Forwarded", "dsm")
	req.Header.Set("X-AT-DSM-Remote", os.Getenv("REMOTE_ADDR"))
	if p == "/__diag" { // the logs, for a DSM administrator, even while the agent is down (0.6.5)
		cgiDiag(out, dataDir, q.Get("SynoToken"))
		return
	}
	tr, err := dsmLoopbackTransport(dataDir)
	if err != nil {
		if strings.HasPrefix(p, "/api/") {
			bad(502, "The Action Tunnel agent on this NAS is not answering. Start the package in Package Center.")
			return
		}
		cgiDown(out, dataDir, err, q.Get("SynoToken"))
		return
	}
	resp, err := (&http.Client{Transport: tr, Timeout: 0, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		if strings.HasPrefix(p, "/api/") {
			bad(502, "The Action Tunnel agent on this NAS is not answering. Start the package in Package Center.")
			return
		}
		cgiDown(out, dataDir, err, q.Get("SynoToken"))
		return
	}
	defer resp.Body.Close()
	secure := strings.EqualFold(os.Getenv("HTTPS"), "on")
	h := resp.Header
	h.Del("Strict-Transport-Security") // never set HSTS for the DSM address
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Security-Policy", strings.ReplaceAll(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors 'self'"))
	if cs := h.Values("Set-Cookie"); len(cs) > 0 {
		h.Del("Set-Cookie")
		for _, c := range cs {
			if !secure {
				c = strings.ReplaceAll(c, "; Secure", "")
			}
			h.Add("Set-Cookie", c)
		}
	}
	isHTML := strings.HasPrefix(h.Get("Content-Type"), "text/html")
	var page []byte
	if isHTML {
		var rerr error
		page, rerr = readDSMHTML(resp.Body)
		if rerr != nil {
			bad(502, rerr.Error())
			return
		}
		page = bytes.ReplaceAll(page, []byte(`"/assets/`), []byte(`"`+dsmBase+`?p=/assets/`))
		page = bytes.Replace(page, []byte("<head>"), []byte(`<head><script>window.AT_BASE="`+dsmBase+`"</script>`), 1)
		h.Set("Content-Length", strconv.Itoa(len(page)))
	}
	fmt.Fprintf(out, "Status: %d\r\n", resp.StatusCode)
	h.Write(out)
	out.WriteString("\r\n")
	if isHTML {
		out.Write(page)
		return
	}
	buf := make([]byte, 32<<10)
	for { // flush as it arrives, for event streams and large downloads
		n, err := resp.Body.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
			out.Flush()
		}
		if err != nil {
			return
		}
	}
}

const dsmMaxHTML = 16 << 20

func localCertFP(dataDir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, "cert.pem"))
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(b)
	if block == nil || len(block.Bytes) == 0 {
		return "", errors.New("invalid local certificate")
	}
	h := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(h[:]), nil
}

func dsmLoopbackTransport(dataDir string) (*http.Transport, error) {
	fp, err := localCertFP(dataDir)
	if err != nil {
		return nil, err
	}
	return &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 {
					return errors.New("no certificate")
				}
				h := sha256.Sum256(raw[0])
				if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(fp)) != 1 {
					return errors.New("unexpected local agent certificate")
				}
				return nil
			},
		},
	}, nil
}

func readDSMHTML(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, dsmMaxHTML+1))
	if err != nil {
		return nil, err
	}
	if len(b) > dsmMaxHTML {
		return nil, errors.New("response too large")
	}
	return b, nil
}

// writeFirstRunFromEnv turns the DSM install wizard's answers (environment variables)
// into firstrun.json, read once by the agent when it starts.
// dsmPassHeader: which of the browser's headers (as CGI variables) the DSM window relay passes on.
// Action Tunnel's own X-AT-* headers stay behind (the page must not claim to be a forwarded or
// peer call), except X-AT-Node: which device a call is for. 0.8.9: before, it was dropped too,
// so every call the DSM window addressed to another device (Update, power, Files on a PC...)
// was answered by the NAS itself and refused as "<NAS> answered instead of <device>".
// The agent still checks the signed-in user's permission on the target device.
func dsmPassHeader(k string) bool {
	return !strings.HasPrefix(k, "HTTP_X_AT_") || k == "HTTP_X_AT_NODE"
}

func writeFirstRunFromEnv(dataDir string) error {
	env := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }
	mode := ""
	switch {
	case env("wiz_join") == "true":
		mode = "join"
	case env("wiz_create") == "true":
		mode = "create"
	default:
		return nil // set up later in the browser
	}
	f := map[string]string{"mode": mode, "site": env("wiz_site"), "name": env("wiz_name"), "user": env("wiz_user"),
		"password": os.Getenv("wiz_password"), "address": env("wiz_address"), "totp": env("wiz_totp"), "upnp": env("wiz_upnp")}
	if f["name"] == "" {
		h, _ := os.Hostname()
		f["name"] = h
	}
	b, _ := json.Marshal(f)
	os.MkdirAll(dataDir, 0o700)
	return os.WriteFile(filepath.Join(dataDir, "firstrun.json"), b, 0o600)
}

// firstRunResult waits for the agent's first-run outcome (for the install log).
func firstRunResult(dataDir string, wait time.Duration) string {
	t := time.Now().Add(wait)
	for time.Now().Before(t) {
		if b, err := os.ReadFile(filepath.Join(dataDir, "firstrun-result.txt")); err == nil {
			return string(b)
		}
		time.Sleep(time.Second)
	}
	return ""
}

func isDSM() bool { _, err := os.Stat("/usr/syno/synoman"); return err == nil }

// dsmNotify shows a DSM desktop notification to administrators (best effort).
func dsmNotify(text string) {
	for _, p := range []string{"/usr/syno/bin/synodsmnotify", "/usr/syno/bin/synonotify"} {
		if _, err := os.Stat(p); err == nil {
			exec.Command(p, "@administrators", "Action Tunnel", text).Run()
			return
		}
	}
}

// ---------- the DSM window while the agent is down (0.6.5) ----------

func cgiAdmin(token string) bool {
	if token == "" {
		token = os.Getenv("HTTP_X_SYNO_TOKEN")
	}
	return dsmCheckAdmin(os.Getenv("HTTP_COOKIE"), token, os.Getenv("REMOTE_ADDR"))
}

// cgiDiagText: what Package Center's View log shows, built the same way.
func cgiDiagText(dataDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Action Tunnel diagnostics, %s\nProgram: %s\nPackage lists: %s\n", time.Now().Format("2006-01-02 15:04:05"), version, orDefault(dsmPackageVersion(), "?"))
	running := "NO"
	if pb, err := os.ReadFile(filepath.Join(dataDir, "actiontunnel.pid")); err == nil {
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(pb))); pid > 0 {
			if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); err == nil {
				running = "yes (pid " + strconv.Itoa(pid) + ")"
			}
		}
	}
	fmt.Fprintf(&b, "Running: %s\n", running)
	tail := func(name string, n int) {
		from := activeDataDir(dataDir)
		if name == "console.log" { // the start script keeps writing it in the package folder
			from = dataDir
		}
		data, err := os.ReadFile(filepath.Join(from, name))
		if err != nil || len(bytes.TrimSpace(data)) == 0 {
			return
		}
		l := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(l) > n {
			l = l[len(l)-n:]
		}
		fmt.Fprintf(&b, "\n===== %s (last %d lines) =====\n%s\n", name, len(l), strings.Join(l, "\n"))
	}
	tail("crash-last.log", 120)
	tail("crash.log", 120)
	tail("console.log", 200)
	tail("actiontunnel.log", 600)
	return string(redactLog([]byte(b.String())))
}

func cgiDiag(out *bufio.Writer, dataDir, token string) {
	if !cgiAdmin(token) {
		fmt.Fprintf(out, "Status: 403\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nOnly a DSM administrator can download the logs. Or use Package Center › Action Tunnel › View log.\n")
		return
	}
	fmt.Fprintf(out, "Status: 200\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Disposition: attachment; filename=\"ActionTunnel-DSM-diagnostics-%s.txt\"\r\nCache-Control: no-store\r\n\r\n", time.Now().Format("2006-01-02-1504"))
	out.WriteString(cgiDiagText(dataDir))
}

func cgiDown(out *bufio.Writer, dataDir string, why error, token string) {
	admin := cgiAdmin(token)
	esc := func(s string) string {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
	}
	body := `<p>The agent on this NAS is not answering, so Action Tunnel cannot open here. This usually means it stopped, or is still starting after an update.</p>
<ol><li>Open <b>Package Center</b> › <b>Action Tunnel</b>. If it says Stopped, press <b>Run</b>.</li>
<li>If it stops again, choose <b>View log</b> (in the package's menu): it shows why. Send that text to whoever helps you.</li></ol>`
	if admin {
		tok := url.QueryEscape(token)
		body += `<p><a class="b" href="` + dsmBase + `?p=/__diag&amp;SynoToken=` + tok + `">Download the logs</a></p><h3>Last lines of the log</h3><pre>` + esc(lastLines(cgiDiagText(dataDir), 80)) + `</pre>`
	} else {
		body += `<p class="m">Signed in to DSM as an administrator, this page also shows the latest log lines and a download button.</p>`
	}
	fmt.Fprintf(out, "Status: 503\r\nContent-Type: text/html; charset=utf-8\r\nCache-Control: no-store\r\n\r\n")
	fmt.Fprintf(out, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Action Tunnel is not running</title>
<style>body{font-family:system-ui,sans-serif;max-width:860px;margin:32px auto;padding:0 16px;color:#222;background:#fafafa}h1{font-size:20px}pre{background:#111;color:#ddd;padding:12px;border-radius:8px;overflow:auto;font-size:12px;max-height:50vh}
.b{display:inline-block;background:#0b748e;color:#fff;padding:8px 14px;border-radius:8px;text-decoration:none}.m{color:#666;font-size:14px}@media(prefers-color-scheme:dark){body{background:#151515;color:#ddd}.m{color:#999}}</style></head>
<body><h1>Action Tunnel is not running</h1>%s<p class="m">Details: %s</p></body></html>`, body, esc(why.Error()))
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}
