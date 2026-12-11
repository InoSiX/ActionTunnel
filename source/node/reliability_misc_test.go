package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDepJobPasswordScoping(t *testing.T) {
	depJobSet("tightvnc", func(j *depJob) {
		*j = depJob{State: "done", Message: "ok", Password: "secret88", Started: time.Now().Unix(), starter: "alice"}
	})
	t.Cleanup(func() {
		depJobs.Lock()
		delete(depJobs.m, "tightvnc")
		depJobs.Unlock()
	})

	// Shared status list must never expose the password or consume the starter's read.
	if got := depJobGet("tightvnc"); got.Password != "" {
		t.Fatalf("depJobGet exposed password: %q", got.Password)
	}
	// Another user must not receive the password or consume the starter's read.
	if got := depJobGetFor("tightvnc", "bob"); got.Password != "" {
		t.Fatalf("other user received password: %q", got.Password)
	}
	// Starter receives the password once.
	if got := depJobGetFor("tightvnc", "Alice"); got.Password != "secret88" {
		t.Fatalf("starter got %q, want secret88", got.Password)
	}
	// Second read by starter must not return the password again.
	if got := depJobGetFor("tightvnc", "alice"); got.Password != "" {
		t.Fatalf("starter received password twice: %q", got.Password)
	}
}

func TestInstallerHTTPSAndChecksums(t *testing.T) {
	if _, err := httpsGet("http://127.0.0.1:1/file.msi", time.Second); err == nil {
		t.Fatal("httpsGet accepted http:// URL")
	}
	if m := tightvncMSI.FindString(`http://www.tightvnc.com/download/2.8.85/tightvnc-2.8.85-gpl-setup-64bit.msi`); strings.HasPrefix(m, "http://") {
		t.Fatalf("tightvncMSI matched http:// URL: %q", m)
	}

	payload := []byte("rclone zip payload")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	sums := []byte(hexSum + "  rclone-current-linux-amd64.zip\n" + hexSum + " *rclone-current-windows-amd64.zip\n")

	if err := verifySHA256Sums(sums, "rclone-current-linux-amd64.zip", payload); err != nil {
		t.Fatalf("expected checksum match, got %v", err)
	}
	if err := verifySHA256Sums(sums, "rclone-current-windows-amd64.zip", payload); err != nil {
		t.Fatalf("expected binary-mode checksum match, got %v", err)
	}
	if err := verifySHA256Sums(sums, "rclone-current-linux-amd64.zip", []byte("tampered")); err == nil {
		t.Fatal("expected mismatch error")
	}
	if err := verifySHA256Sums(sums, "rclone-current-linux-arm64.zip", payload); err == nil {
		t.Fatal("expected missing entry error")
	}
}

func TestSameSMTPServer(t *testing.T) {
	base := map[string]string{"host": "smtp.example.com", "port": "587", "user": "alice", "pass": "pw"}
	if !sameSMTPServer(base, map[string]string{"host": "SMTP.EXAMPLE.COM", "port": "587", "user": "alice"}) {
		t.Fatal("expected same server (case-insensitive host)")
	}
	if sameSMTPServer(base, map[string]string{"host": "evil.example.com", "port": "587", "user": "alice"}) {
		t.Fatal("host change must not match")
	}
	if sameSMTPServer(base, map[string]string{"host": "smtp.example.com", "port": "2525", "user": "alice"}) {
		t.Fatal("port change must not match")
	}
	if sameSMTPServer(base, map[string]string{"host": "smtp.example.com", "port": "587", "user": "bob"}) {
		t.Fatal("user change must not match")
	}
}

func TestSameConnectorServer(t *testing.T) {
	old := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node1",
		Settings: map[string]string{"url": "http://192.168.1.5:8080/ui", "user": "admin", "pass": "secret"},
	}
	samePathChange := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node1",
		Settings: map[string]string{"url": "http://192.168.1.5:8080/other", "user": "admin"},
	}
	if !sameConnectorServer(old, samePathChange) {
		t.Fatal("expected same origin and user to match")
	}
	diffHost := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node1",
		Settings: map[string]string{"url": "http://192.168.1.9:8080/ui", "user": "admin"},
	}
	if sameConnectorServer(old, diffHost) {
		t.Fatal("different URL host must not reuse secrets")
	}
	diffScheme := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node1",
		Settings: map[string]string{"url": "https://192.168.1.5:8080/ui", "user": "admin"},
	}
	if sameConnectorServer(old, diffScheme) {
		t.Fatal("different scheme must not reuse secrets")
	}
	diffUser := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node1",
		Settings: map[string]string{"url": "http://192.168.1.5:8080/ui", "user": "other"},
	}
	if sameConnectorServer(old, diffUser) {
		t.Fatal("different user must not reuse secrets")
	}
	diffNode := &ConnRec{
		Type:     "qbittorrent",
		Host:     "node2",
		Settings: map[string]string{"url": "http://192.168.1.5:8080/ui", "user": "admin"},
	}
	if sameConnectorServer(old, diffNode) {
		t.Fatal("different host node must not reuse secrets")
	}
}

func TestBeaconEvictionAndCachePruning(t *testing.T) {
	a := &App{beacons: map[string]beacon{}}
	t0 := time.Now()
	for i := 0; i < 64; i++ {
		id := string(rune('a'+(i/26))) + string(rune('a'+(i%26)))
		a.recordBeaconLocked(beacon{ID: id, Name: id, Port: 47110}, "192.168.1.10", t0.Add(time.Duration(i)*time.Millisecond))
	}
	if len(a.beacons) != 64 {
		t.Fatalf("expected 64 beacons, got %d", len(a.beacons))
	}
	// A 65th beacon evicts the oldest ("aa") instead of being dropped.
	a.recordBeaconLocked(beacon{ID: "real-node", Name: "real", Port: 47110}, "192.168.1.20", t0.Add(time.Second))
	if _, ok := a.beacons["real-node"]; !ok {
		t.Fatal("expected new beacon to be stored after evicting oldest")
	}
	if _, still := a.beacons["aa"]; still {
		t.Fatal("expected oldest beacon to be evicted")
	}

	// HelperQueue.issued pruning
	hq := newHelperQueue()
	hq.issued["old"] = issuedCmd{sess: 1, at: time.Now().Add(-20 * time.Minute)}
	hq.issued["fresh"] = issuedCmd{sess: 1, at: time.Now()}
	hq.prune()
	if _, ok := hq.issued["old"]; ok {
		t.Fatal("expected stale issued cmd to be pruned")
	}
	if _, ok := hq.issued["fresh"]; !ok {
		t.Fatal("expected fresh issued cmd to remain")
	}

	// clipSkip TTL
	clipSkipAdd("copied-text")
	if !clipSkipHas("copied-text") {
		t.Fatal("expected clipSkipHas to match freshly added text")
	}
	h := sha256.Sum256([]byte("copied-text"))
	clipSkip.Lock()
	clipSkip.m[h] = time.Now().Add(-clipSkipTTL - time.Second)
	clipSkip.Unlock()
	if clipSkipHas("copied-text") {
		t.Fatal("expected expired clipSkip entry to miss")
	}
}

func TestMumblePreAuthLimits(t *testing.T) {
	ms := newMumbleServer(&App{})

	// 1. Oversized frame before auth must close the connection immediately.
	s1, c1 := net.Pipe()
	done1 := make(chan struct{})
	go func() {
		ms.serve(s1)
		close(done1)
	}()
	hdr := make([]byte, 6)
	binary.BigEndian.PutUint16(hdr[0:2], mPing)
	binary.BigEndian.PutUint32(hdr[2:6], mumblePreAuthMaxFrame+1)
	_, _ = c1.Write(hdr)
	select {
	case <-done1:
	case <-time.After(2 * time.Second):
		c1.Close()
		t.Fatal("server did not close connection on oversized pre-auth frame")
	}
	c1.Close()

	// 2. Too many non-auth frames before auth must close the connection.
	s2, c2 := net.Pipe()
	done2 := make(chan struct{})
	go func() {
		ms.serve(s2)
		close(done2)
	}()
	small := make([]byte, 6)
	binary.BigEndian.PutUint16(small[0:2], mPing)
	binary.BigEndian.PutUint32(small[2:6], 0)
	for i := 0; i < mumblePreAuthMaxFrames+2; i++ {
		if _, err := c2.Write(small); err != nil {
			break
		}
	}
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		c2.Close()
		t.Fatal("server did not close connection after pre-auth frame cap")
	}
	c2.Close()
}

type stubSlowConn struct {
	calls atomic.Int32
	gate  chan struct{}
}

func (s *stubSlowConn) View() (*ConnView, error) {
	s.calls.Add(1)
	<-s.gate
	return &ConnView{Status: "connected"}, nil
}
func (s *stubSlowConn) Action(string, []string, map[string]string) error { return nil }
func (s *stubSlowConn) Poll() ([]connEvent, error)                       { return nil, nil }

func TestConnectorViewSingleFlight(t *testing.T) {
	stub := &stubSlowConn{gate: make(chan struct{})}
	rt := &connRuntime{id: "cn-1", c: stub, started: time.Now()}
	var wg sync.WaitGroup
	calls := make([]*connViewCall, 5)
	for i := range calls {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			calls[i] = rt.viewCall(false)
		}(i)
	}
	wg.Wait()
	close(stub.gate)
	for _, c := range calls {
		<-c.done
		if c.err != nil || c.v == nil || c.v.Status != "connected" {
			t.Fatalf("unexpected result: v=%+v err=%v", c.v, c.err)
		}
	}
	if n := stub.calls.Load(); n != 1 {
		t.Fatalf("expected 1 View() call, got %d", n)
	}
}

func TestMCPTruncatedJSONIsValid(t *testing.T) {
	big := `{"data":"` + strings.Repeat("a", mcpMaxText+1024) + `"}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(big))
	})
	req := httptest.NewRequest("GET", "/mcp", nil)
	out, err := mcpCall(h, req, "GET", "/api/fs/list", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("truncated JSON reply is not valid JSON: %q", out)
	}
	if !strings.Contains(out, `"truncated":true`) {
		t.Fatalf("expected truncated notice, got %q", out)
	}
}

func TestSplitPwTOTP(t *testing.T) {
	pw, code := splitPwTOTP("my:pass:word:123456", false)
	if pw != "my:pass:word:123456" || code != "" {
		t.Fatalf("no-2FA split wrong: pw=%q code=%q", pw, code)
	}
	pw, code = splitPwTOTP("my:pass:word:123456", true)
	if pw != "my:pass:word" || code != "123456" {
		t.Fatalf("2FA split wrong: pw=%q code=%q", pw, code)
	}
	pw, code = splitPwTOTP("my:pass:word", true)
	if pw != "my:pass:word" || code != "" {
		t.Fatalf("2FA without 6-digit suffix split wrong: pw=%q code=%q", pw, code)
	}
}

func TestListenAddrsVPNFallback(t *testing.T) {
	// VPN mode without chosen addresses keeps listening everywhere (no lock-out)
	if addrs := listenAddrs("vpn", nil, 47110); len(addrs) != 1 || addrs[0] != ":47110" {
		t.Fatalf("unexpected vpn addrs: %v", addrs)
	}
	if addrs := listenAddrs("vpn", []string{"10.0.0.2"}, 47110); len(addrs) != 2 || addrs[0] != "127.0.0.1:47110" || addrs[1] != "10.0.0.2:47110" {
		t.Fatalf("unexpected listen addrs: %v", addrs)
	}
}

func TestParseSensorLineToleratesBadSample(t *testing.T) {
	line := []byte(`{"sensors":[{"hw":"CPU","name":"Package","kind":"temp","value":54.5},{"hw":"GPU","name":"Bad","kind":"temp","value":"NaN"},{"hw":"GPU","name":"Null","kind":"temp","value":null},"not-an-object",{"hw":"CPU","name":"Fan","kind":"fan","value":1200}]}`)
	got, ok := parseSensorLine(line)
	if !ok {
		t.Fatal("expected valid sensor line")
	}
	if len(got) != 2 || got[0].Name != "Package" || got[0].Value != 54.5 || got[1].Name != "Fan" || got[1].Value != 1200 {
		t.Fatalf("unexpected parsed sensors: %+v", got)
	}
}
