package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"hash/crc32"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
)

func putTestRec(t *testing.T, a *App, kind, id string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if a.db.Recs == nil {
		a.db.Recs = map[string]*Record{}
	}
	a.db.Recs[rkey(kind, id)] = &Record{Kind: kind, ID: id, Ver: 1, Data: b}
}

func newTestApp(t *testing.T) *App {
	t.Helper()
	return &App{
		dir:   t.TempDir(),
		node:  NodeConf{NodeID: "n1", Name: "node1", SiteID: "s1", Port: 8443},
		db:    SiteDB{Recs: map[string]*Record{}},
		addrs: map[string]string{},
		power: &PowerState{},
	}
}

// Finding 1: VPN forwarder destination filtering and 100.88.0.1 routing.
func TestVPNDestAndTarget(t *testing.T) {
	for _, bad := range []string{"127.0.0.1", "127.255.255.254", "::1", "::ffff:127.0.0.1", "0.0.0.0", "169.254.169.254", "fe80::1", "not-an-ip"} {
		if vpnDestAllowed(bad) {
			t.Errorf("vpnDestAllowed(%q) = true, want false", bad)
		}
	}
	for _, good := range []string{"192.168.1.50", "10.0.0.5", "8.8.8.8", "100.88.0.1"} {
		if !vpnDestAllowed(good) {
			t.Errorf("vpnDestAllowed(%q) = false, want true", good)
		}
	}

	a := newTestApp(t)
	putTestRec(t, a, "node", "n1", NodeRec{
		Name: "node1",
		Port: 8443,
		Nets: []ifInfo{{Name: "eth0", IP: "192.168.1.50"}},
	})
	ft := &fwdTun{app: a}

	dst, ok := ft.target(tcpip.AddrFrom4([4]byte{100, 88, 0, 1}), 8443)
	if !ok || dst != "192.168.1.50:8443" {
		t.Fatalf("target(100.88.0.1:8443) = (%q, %v), want (192.168.1.50:8443, true)", dst, ok)
	}
	if _, ok := ft.target(tcpip.AddrFrom4([4]byte{127, 0, 0, 1}), 8443); ok {
		t.Error("target(127.0.0.1:8443) allowed, want blocked")
	}
	if _, ok := ft.target(tcpip.AddrFrom4([4]byte{169, 254, 169, 254}), 80); ok {
		t.Error("target(169.254.169.254:80) allowed, want blocked")
	}
	if _, ok := ft.target(tcpip.AddrFrom4([4]byte{0, 0, 0, 0}), 80); ok {
		t.Error("target(0.0.0.0:80) allowed, want blocked")
	}
	dst, ok = ft.target(tcpip.AddrFrom4([4]byte{192, 168, 1, 99}), 80)
	if !ok || dst != "192.168.1.99:80" {
		t.Errorf("target(192.168.1.99:80) = (%q, %v), want (192.168.1.99:80, true)", dst, ok)
	}

	// ListenIPs containing only loopback must not fall back to 127.0.0.1.
	a.node.ListenIPs = []string{"127.0.0.1"}
	if dst, ok := ft.target(tcpip.AddrFrom4([4]byte{100, 88, 0, 1}), 8443); ok && strings.HasPrefix(dst, "127.") {
		t.Errorf("target with loopback-only ListenIPs returned (%q, true), want no loopback", dst)
	}
}

// Finding 2: TURN relay peer address filtering.
func TestTURNPeerAllowed(t *testing.T) {
	if turnPeerAllowed(nil) {
		t.Error("turnPeerAllowed(nil) = true, want false")
	}
	for _, bad := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "0.0.0.0", "169.254.169.254", "fe80::1", "224.0.0.1", "ff02::1"} {
		if turnPeerAllowed(net.ParseIP(bad)) {
			t.Errorf("turnPeerAllowed(%s) = true, want false", bad)
		}
	}
	for _, good := range []string{"192.168.1.20", "10.0.0.2", "203.0.113.5"} {
		if !turnPeerAllowed(net.ParseIP(good)) {
			t.Errorf("turnPeerAllowed(%s) = false, want true", good)
		}
	}
}

// Findings 3 & 5: Mumble bridge and the website crawler dial through safeDialControl.
func TestSafeDial(t *testing.T) {
	for _, bad := range []string{"127.0.0.1:80", "[::1]:80", "169.254.169.254:80", "0.0.0.0:80", "224.0.0.1:80"} {
		if err := safeDialControl("tcp", bad, nil); err == nil {
			t.Errorf("safeDialControl(%q) = nil, want error", bad)
		}
	}
	for _, good := range []string{"192.168.1.10:80", "10.0.0.5:443", "93.184.216.34:443"} {
		if err := safeDialControl("tcp", good, nil); err != nil {
			t.Errorf("safeDialControl(%q) = %v, want nil", good, err)
		}
	}
	if !dialAddrAllowed(netip.MustParseAddr("192.168.1.1")) {
		t.Error("RFC1918 LAN address should be allowed for website backup")
	}
}

// Finding 4: UPnP SSDP Location validation, controlURL same-host, port-80 default, SOAP escaping.
func TestUPnPValidationAndSoap(t *testing.T) {
	locU, srcIP, ok := upnpValidLocation("192.168.1.1", "http://192.168.1.1/rootDesc.xml")
	if !ok {
		t.Fatal("expected valid portless private Location")
	}
	if got := upnpDialHost(locU); got != "192.168.1.1:80" {
		t.Errorf("upnpDialHost(portless http) = %q, want 192.168.1.1:80", got)
	}
	if ctrl, ok := upnpResolveControl(locU, "", "/ctl/IPConn", srcIP); !ok || ctrl != "http://192.168.1.1/ctl/IPConn" {
		t.Errorf("upnpResolveControl(relative) = (%q, %v)", ctrl, ok)
	}
	if _, ok := upnpResolveControl(locU, "", "http://169.254.169.254/latest/meta-data", srcIP); ok {
		t.Error("upnpResolveControl allowed cross-host controlURL")
	}
	for _, tc := range [][2]string{
		{"192.168.1.1", "http://192.168.1.2/desc.xml"},
		{"127.0.0.1", "http://127.0.0.1:8080/desc.xml"},
		{"8.8.8.8", "http://8.8.8.8/desc.xml"},
		{"192.168.1.1", "file:///etc/passwd"},
	} {
		if _, _, ok := upnpValidLocation(tc[0], tc[1]); ok {
			t.Errorf("upnpValidLocation(%q, %q) = true, want false", tc[0], tc[1])
		}
	}

	g := &igd{control: "http://192.168.1.1/ctl", svc: `urn:schemas-upnp-org:service:WANIPConnection:1"><Inject/>`}
	if _, err := g.soap("GetExternalIPAddress", nil); err == nil {
		t.Error("soap accepted injected g.svc, want error")
	}
	gBadURL := &igd{control: "://bad-url", svc: "urn:schemas-upnp-org:service:WANIPConnection:1"}
	if _, err := gBadURL.soap("GetExternalIPAddress", nil); err == nil {
		t.Error("soap accepted bad control URL, want error")
	}
}

// Finding 6: External push gateway TLS verification / pinning.
func TestPushExternalClientTLS(t *testing.T) {
	a := newTestApp(t)
	rawCert := []byte("dummy-der-cert")
	h := sha256.Sum256(rawCert)
	fp := hex.EncodeToString(h[:])
	putTestRec(t, a, "node", "n1", NodeRec{
		Name:   "node1",
		Port:   8443,
		CertFP: fp,
		Nets:   []ifInfo{{Name: "eth0", IP: "192.168.1.10"}},
	})

	ext := a.pushExternalClient("https://push.example.com", 5*time.Second)
	if ext.Transport == nil {
		t.Error("external push client: the earlier client (own certificates accepted) was expected")
	}

	pinned := a.pushExternalClient("https://192.168.1.10:8443", 5*time.Second)
	tr, ok := pinned.Transport.(*http.Transport)
	if !ok || tr.TLSClientConfig == nil || tr.TLSClientConfig.VerifyPeerCertificate == nil {
		t.Fatal("cluster push client must pin certificate fingerprint")
	}
	if err := tr.TLSClientConfig.VerifyPeerCertificate([][]byte{rawCert}, nil); err != nil {
		t.Errorf("pinned cert rejected: %v", err)
	}
	if err := tr.TLSClientConfig.VerifyPeerCertificate([][]byte{[]byte("other-cert")}, nil); err == nil {
		t.Error("mismatched cert accepted by pinned client")
	}
}

// Finding 7: WebCopy encoded backslash path traversal and lockdown check.
func TestWebCopyPathTraversalAndLockdown(t *testing.T) {
	for _, bad := range []string{`..\..\secret.txt`, `sub/../../secret.txt`, `..\secret.txt`, `..`} {
		if _, ok := safeWebCopyRel(bad); ok {
			t.Errorf("safeWebCopyRel(%q) = ok, want rejected", bad)
		}
	}
	crel, ok := safeWebCopyRel("sub/page.html")
	if !ok || crel != "sub/page.html" {
		t.Fatalf("safeWebCopyRel(sub/page.html) = (%q, %v)", crel, ok)
	}
	if p, ok := joinWebCopyPath("sites/demo", crel); !ok || p != "sites/demo/sub/page.html" {
		t.Errorf("joinWebCopyPath = (%q, %v)", p, ok)
	}

	a := newTestApp(t)
	putTestRec(t, a, "lockdown", orderID(a.node.Epoch), LockdownRec{Site: a.node.SiteID, Epoch: a.node.Epoch, How: "account"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/webcopy/tok/index.html", nil)
	a.hWebCopyServe(rec, req)
	if rec.Code != 423 {
		t.Errorf("hWebCopyServe while locked down = %d, want 423", rec.Code)
	}
}

// Finding 8: collectBsdtarFiles skips excluded, NoSub and symlinked entries.
func TestCollectBsdtarFilesSkipsExcludedAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "top.txt"), []byte("ok"), 0o644)
	os.MkdirAll(filepath.Join(dir, "keep"), 0o755)
	os.WriteFile(filepath.Join(dir, "keep", "a.txt"), []byte("ok"), 0o644)
	os.MkdirAll(filepath.Join(dir, "secret"), 0o755)
	os.WriteFile(filepath.Join(dir, "secret", "b.txt"), []byte("no"), 0o644)

	items := []jobItem{
		{src: Loc{Kind: "n", ID: "n1", Folder: "f", Path: "top.txt"}, rel: "top.txt"},
		{src: Loc{Kind: "n", ID: "n1", Folder: "f", Path: "keep/a.txt"}, rel: "keep/a.txt"},
		{src: Loc{Kind: "n", ID: "n1", Folder: "f", Path: "secret/b.txt"}, rel: "secret/b.txt"},
	}

	lsEx := &localStore{base: dir, strict: true, exclude: []string{"secret"}}
	files, ok := collectBsdtarFiles(dir, items, func(Loc) (Store, error) { return lsEx, nil })
	if !ok || len(files) != 2 {
		t.Fatalf("collectBsdtarFiles(exclude) = (%v, %v), want 2 files", files, ok)
	}
	for _, f := range files {
		if strings.Contains(f, "secret") {
			t.Errorf("excluded file included: %s", f)
		}
	}

	lsNoSub := &localStore{base: dir, strict: true, noSub: true}
	files, ok = collectBsdtarFiles(dir, items, func(Loc) (Store, error) { return lsNoSub, nil })
	if !ok || len(files) != 1 || files[0] != "top.txt" {
		t.Fatalf("collectBsdtarFiles(noSub) = (%v, %v), want [top.txt]", files, ok)
	}
}

// Findings 9 & 18: ?preview=1 cap without files.download, and negative / past-EOF offsets.
func TestFsReadPreviewCapAndOffsets(t *testing.T) {
	if !isPreviewableType("note.txt") || !isPreviewableType("photo.png") {
		t.Error("expected text/image to be previewable")
	}
	if isPreviewableType("archive.zip") || isPreviewableType("app.exe") {
		t.Error("expected zip/exe not to be previewable")
	}
	if _, err := parseOff("-1"); err == nil {
		t.Error("parseOff(-1) succeeded, want error")
	}
	if _, err := parseOff("abc"); err == nil {
		t.Error("parseOff(abc) succeeded, want error")
	}

	a := newTestApp(t)
	pub := t.TempDir()
	a.node.Folders = []Folder{{Name: "pub", Path: pub}}
	big := bytes.Repeat([]byte("A"), 3<<20)
	if err := os.WriteFile(filepath.Join(pub, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}

	noDL := &Ctx{Name: "u1", U: &UserRec{Name: "u1", Status: "active", Perms: map[string][]string{"files.read": {"*"}}, Folders: []string{"*"}}}
	withDL := &Ctx{Name: "u2", U: &UserRec{Name: "u2", Status: "active", Perms: map[string][]string{"files.read": {"*"}, "files.download": {"*"}}, Folders: []string{"*"}}}
	locQ := url.QueryEscape("n/n1/pub/big.txt")

	// No download perm without preview -> 403.
	rec := httptest.NewRecorder()
	a.hFsRead(rec, httptest.NewRequest("GET", "/api/fs/read?loc="+locQ, nil), noDL)
	if rec.Code != 403 {
		t.Errorf("read without download perm = %d, want 403", rec.Code)
	}

	// No download perm with preview=1 -> 200 capped at 2 MB.
	rec = httptest.NewRecorder()
	a.hFsRead(rec, httptest.NewRequest("GET", "/api/fs/read?loc="+locQ+"&preview=1", nil), noDL)
	if rec.Code != 200 || int64(rec.Body.Len()) != previewNoDownloadCap {
		t.Errorf("preview without download perm = (%d, %d bytes), want (200, %d)", rec.Code, rec.Body.Len(), previewNoDownloadCap)
	}

	// With download perm + preview=1 -> full 3 MB.
	rec = httptest.NewRecorder()
	a.hFsRead(rec, httptest.NewRequest("GET", "/api/fs/read?loc="+locQ+"&preview=1", nil), withDL)
	if rec.Code != 200 || rec.Body.Len() != len(big) {
		t.Errorf("preview with download perm = (%d, %d bytes), want (200, %d)", rec.Code, rec.Body.Len(), len(big))
	}

	// Negative offset -> 400.
	rec = httptest.NewRecorder()
	a.hFsRead(rec, httptest.NewRequest("GET", "/api/fs/read?loc="+locQ+"&off=-5", nil), withDL)
	if rec.Code != 400 {
		t.Errorf("negative off = %d, want 400", rec.Code)
	}

	// Offset past EOF -> 416.
	rec = httptest.NewRecorder()
	a.hFsRead(rec, httptest.NewRequest("GET", "/api/fs/read?loc="+locQ+"&off=99999999", nil), withDL)
	if rec.Code != 416 {
		t.Errorf("off past EOF = %d, want 416", rec.Code)
	}
}

// Finding 10: localStore.abs validates segments after missing dirs; usageCacheKey scopes entries.
func TestLocalStoreAbsAndUsageCacheKey(t *testing.T) {
	ls := &localStore{base: t.TempDir(), strict: true}
	for _, bad := range []string{"missing/CON", "missing/sub/NUL.txt", "missing/file:stream", "missing/COM1/a.txt"} {
		if _, err := ls.abs(bad); err == nil {
			t.Errorf("localStore.abs(%q) succeeded, want error", bad)
		}
	}
	if _, err := ls.abs("missing/sub/ok.txt"); err != nil {
		t.Errorf("localStore.abs(missing/sub/ok.txt) = %v, want nil", err)
	}

	kDisk := usageCacheKey("/data", "disk", false, nil)
	kFs := usageCacheKey("/data", "n/n1/pub/", false, nil)
	kEx := usageCacheKey("/data", "n/n1/pub/", false, []string{"secret"})
	kNoSub := usageCacheKey("/data", "n/n1/pub/", true, nil)
	if kDisk == kFs || kFs == kEx || kFs == kNoSub || kEx == kNoSub {
		t.Errorf("usageCacheKey collision: disk=%q fs=%q ex=%q noSub=%q", kDisk, kFs, kEx, kNoSub)
	}
}

// Finding 11: Scoped-grant rename cannot move files out of the granted subfolder.
func TestRenameScopedGrantEscape(t *testing.T) {
	a := newTestApp(t)
	pub := t.TempDir()
	a.node.Folders = []Folder{{Name: "pub", Path: pub}}
	os.MkdirAll(filepath.Join(pub, "allowed"), 0o755)
	os.MkdirAll(filepath.Join(pub, "other"), 0o755)
	os.WriteFile(filepath.Join(pub, "allowed", "a.txt"), []byte("hi"), 0o644)

	scoped := &Ctx{
		Name:  "u1",
		U:     &UserRec{Name: "u1", Status: "active", Perms: map[string][]string{"files.write": {"*"}}, Folders: []string{"*"}},
		Scope: []string{"fs:n/n1/pub/allowed"},
	}

	// Escape outside allowed/ -> 403.
	body := `{"op":"rename","loc":"n/n1/pub/allowed/a.txt","to":"n/n1/pub/other/a.txt"}`
	rec := httptest.NewRecorder()
	a.hFsOp(rec, httptest.NewRequest("POST", "/api/fs/op", strings.NewReader(body)), scoped)
	if rec.Code != 403 {
		t.Errorf("scoped rename escape = %d, want 403", rec.Code)
	}

	// Rename within allowed/ -> 200.
	body = `{"op":"rename","loc":"n/n1/pub/allowed/a.txt","to":"n/n1/pub/allowed/b.txt"}`
	rec = httptest.NewRecorder()
	a.hFsOp(rec, httptest.NewRequest("POST", "/api/fs/op", strings.NewReader(body)), scoped)
	if rec.Code != 200 {
		t.Errorf("scoped rename inside scope = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}

// Finding 12: rclone INI injection rejected in StorageRec fields.
func TestValidateStorageFields(t *testing.T) {
	for _, r := range []*StorageRec{
		{Type: "cloud", Host: "https://ex\ntype = local"},
		{Type: "cloud", User: "u\r\ntype = local"},
		{Type: "cloud", Pass: "p\nremote = /etc"},
		{Type: "cloud", Share: "s\nbad = 1"},
		{Type: "cloud", Opts: map[string]string{"endpoint": "ok\ntype = local"}},
	} {
		if err := validateStorageFields(r); err == nil {
			t.Errorf("validateStorageFields(%+v) = nil, want error", r)
		}
	}
	// Multi-line folders list and SFTP PEM keys remain valid.
	if err := validateStorageFields(&StorageRec{Type: "cloud", Host: "https://ex", Opts: map[string]string{"folders": "a\nb"}}); err != nil {
		t.Errorf("cloud folders opt rejected: %v", err)
	}
	if err := validateStorageFields(&StorageRec{Type: "sftp", Host: "10.0.0.1", Opts: map[string]string{"key": "-----BEGIN KEY-----\nabc\n-----END KEY-----"}}); err != nil {
		t.Errorf("sftp PEM key rejected: %v", err)
	}
}

// Finding 13: IRC CR/LF stripping.
func TestIRCCRLFStripping(t *testing.T) {
	if got := stripCRLF("hello\r\nPRIVMSG #a :evil"); strings.ContainsAny(got, "\r\n") {
		t.Errorf("stripCRLF left CR/LF: %q", got)
	}
	ic := &ircConn{out: make(chan string, 4)}
	ic.send(":n PRIVMSG #g :%s", "hi\r\nQUIT :bye")
	got := <-ic.out
	if strings.ContainsAny(got, "\r\n") {
		t.Errorf("ircConn.send emitted CR/LF: %q", got)
	}
}

// Finding 14: Schedule/foldersync ID validation and 7z argument checks.
func TestIDValidationAnd7zArgs(t *testing.T) {
	a := newTestApp(t)
	putTestRec(t, a, "schedule", "legacy_daily", SchedRec{Name: "legacy"})
	putTestRec(t, a, "foldersync", "legacy_sync", FolderSyncRec{Name: "legacy"})

	if !a.validScheduleIDLocked("sc-0123456789ab") {
		t.Error("valid generated schedule ID rejected")
	}
	if !a.validScheduleIDLocked("legacy_daily") {
		t.Error("existing saved legacy schedule ID rejected")
	}
	for _, bad := range []string{"../evil", `a\b`, "bad id", "sc-nothex"} {
		if a.validScheduleIDLocked(bad) {
			t.Errorf("validScheduleIDLocked(%q) = true, want false", bad)
		}
	}

	if !a.validFolderSyncIDLocked("fs-abcdef012345") {
		t.Error("valid generated foldersync ID rejected")
	}
	if !a.validFolderSyncIDLocked("legacy_sync") {
		t.Error("existing saved legacy foldersync ID rejected")
	}
	if a.validFolderSyncIDLocked("../escape") || a.fsyncStateFile("../escape") != "" {
		t.Error("traversal foldersync ID accepted")
	}

	for _, bad := range []string{"-o/tmp", "@list.txt", "", "a\nb"} {
		if safe7zArg(bad) {
			t.Errorf("safe7zArg(%q) = true, want false", bad)
		}
	}
	if !safe7zArg("dir/file.txt") {
		t.Error("safe7zArg(dir/file.txt) = false, want true")
	}
}

// Findings 16 & 17: DSM loopback requirement, cookie cache key, local cert pinning, HTML cap.
func TestDSMSecurityFixes(t *testing.T) {
	a := newTestApp(t)
	a.dsmKey = "secret-dsm-key"

	nonLoop := httptest.NewRequest("GET", "/api/status", nil)
	nonLoop.RemoteAddr = "192.168.1.50:55555"
	nonLoop.Header.Set("X-AT-Forwarded", "dsm-admin:secret-dsm-key")
	if a.dsmAdmin(nonLoop) {
		t.Error("dsmAdmin accepted non-loopback caller")
	}

	loop := httptest.NewRequest("GET", "/api/status", nil)
	loop.RemoteAddr = "127.0.0.1:55555"
	loop.Header.Set("X-AT-Forwarded", "dsm-admin:secret-dsm-key")
	if !a.dsmAdmin(loop) {
		t.Error("dsmAdmin rejected valid loopback caller")
	}

	if dsmCacheKey("cookieA", "tok", "1.2.3.4") == dsmCacheKey("cookieB", "tok", "1.2.3.4") {
		t.Error("dsmCacheKey ignored cookie value")
	}

	// Local cert pinning for runCGI.
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(dir, "cert.pem"), pemBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := dsmLoopbackTransport(dir)
	if err != nil {
		t.Fatalf("dsmLoopbackTransport: %v", err)
	}
	if err := tr.TLSClientConfig.VerifyPeerCertificate([][]byte{der}, nil); err != nil {
		t.Errorf("expected local cert to match: %v", err)
	}
	if err := tr.TLSClientConfig.VerifyPeerCertificate([][]byte{[]byte("wrong")}, nil); err == nil {
		t.Error("mismatched cert accepted by dsmLoopbackTransport")
	}

	// HTML cap.
	if _, err := readDSMHTML(strings.NewReader("<html>ok</html>")); err != nil {
		t.Errorf("readDSMHTML(small) = %v", err)
	}
	if _, err := readDSMHTML(bytes.NewReader(make([]byte, dsmMaxHTML+1))); err == nil {
		t.Error("readDSMHTML accepted > 16 MB response")
	}
}

// Finding 17: Image decompression bomb guard (> 100 megapixels).
func TestCheckImageSizeBomb(t *testing.T) {
	pngHeader := func(w, h uint32) []byte {
		b := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
		var dim [8]byte
		binary.BigEndian.PutUint32(dim[0:4], w)
		binary.BigEndian.PutUint32(dim[4:8], h)
		b = append(b, dim[:]...)
		b = append(b, 8, 2, 0, 0, 0) // bit depth, color type, comp, filter, interlace
		var crc [4]byte
		binary.BigEndian.PutUint32(crc[:], crc32.ChecksumIEEE(b[12:]))
		b = append(b, crc[:]...)
		return b
	}
	if err := checkImageSize(bytes.NewReader(pngHeader(20000, 20000))); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("checkImageSize 400 MP PNG: %v", err)
	}
	if err := checkImageSize(bytes.NewReader(pngHeader(100, 100))); err != nil {
		t.Errorf("checkImageSize rejected 100x100 PNG: %v", err)
	}
}

// allowLoopbackDial lets a test talk to its own 127.0.0.1 server through the guarded dialers.
func allowLoopbackDial(t *testing.T) {
	dialLoopbackForTests.Store(true)
	t.Cleanup(func() { dialLoopbackForTests.Store(false) })
}
