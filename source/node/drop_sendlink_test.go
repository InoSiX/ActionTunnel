package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A Send link with unlimited uses kept its tunnel for the whole life of the link (72 h by
// default), long after the guest had downloaded everything. Now the tunnel closes a few
// minutes after the guest page reports everything saved, unless the link keeps it open.
func TestDropSendLinkTunnelClosesAfterDownload(t *testing.T) {
	for _, keep := range []bool{false, true} {
		a, c := newDropTestApp(t)
		a.stopAllDropTunnels()
		dropLive.Lock()
		dropLive.m = map[string]*dropLiveEnt{}
		dropLive.Unlock()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"paths": []string{filepath.Join(dir, "a.txt")}, "hours": 72, "maxUses": 0, "useTunnel": false, "keepTunnel": keep})
		sRec := httptest.NewRecorder()
		a.hDropShareCreate(sRec, httptest.NewRequest(http.MethodPost, "/api/drop/share", bytes.NewReader(body)), c)
		var sr map[string]any
		_ = json.Unmarshal(sRec.Body.Bytes(), &sr)
		tok, _ := sr["token"].(string)
		// pretend the link went out through Cloudflare
		dropMu.Lock()
		shares := a.dropSharesLocked()
		shares[0].Tunnel = dropTunnelCloudflare
		_ = a.dropSaveSharesLocked(shares)
		dropMu.Unlock()
		dropTunnelMu.Lock()
		dropTunnels[dropTunnelCloudflare] = &dropTunnelState{provider: dropTunnelCloudflare, running: true, url: "https://t.trycloudflare.com", ready: make(chan struct{})}
		dropTunnelMu.Unlock()
		isOpen := func() bool {
			dropTunnelMu.Lock()
			defer dropTunnelMu.Unlock()
			_, ok := dropTunnels[dropTunnelCloudflare]
			return ok
		}

		vRec := httptest.NewRecorder()
		a.hDropVerify(vRec, httptest.NewRequest(http.MethodPost, "/api/drop/verify", strings.NewReader(`{"token":"`+tok+`"}`)))
		var vr map[string]any
		_ = json.Unmarshal(vRec.Body.Bytes(), &vr)
		if n, _ := vr["streams"].(float64); int(n) != dropDefaultDlStreams {
			t.Fatalf("verify should tell the page %d parallel downloads, got %v", dropDefaultDlStreams, vr["streams"])
		}
		dRec := httptest.NewRecorder()
		a.hDropShareDone(dRec, httptest.NewRequest(http.MethodPost, "/api/drop/sharedone", strings.NewReader(`{"token":"`+tok+`"}`)))
		if dRec.Code != 200 {
			t.Fatalf("sharedone: %d %s", dRec.Code, dRec.Body.String())
		}
		a.reconcileDropTunnels()
		if !isOpen() {
			t.Fatal("tunnel closed at once: the page's last replies would be lost")
		}
		dropLive.Lock()
		for _, e := range dropLive.m {
			e.Last = time.Now().Add(-dropTunnelGrace - time.Second)
		}
		dropLive.Unlock()
		a.reconcileDropTunnels()
		if isOpen() == !keep {
			t.Fatalf("keepTunnel=%v: tunnel open=%v after the grace period", keep, isOpen())
		}
		a.stopAllDropTunnels()
	}
}

// One guest session may not run more parallel downloads than the master allows (+2 spare),
// and a download that stopped sending bytes long ago no longer holds the tunnel.
func TestDropSendLinkStreamCapAndStaleBusy(t *testing.T) {
	a, c := newDropTestApp(t)
	dropLive.Lock()
	dropLive.m = map[string]*dropLiveEnt{}
	dropLive.Unlock()
	dropMu.Lock()
	cfg := a.dropConfigLocked()
	cfg.DlStreams = 2
	_ = a.dropSaveConfigLocked(cfg)
	dropMu.Unlock()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644)
	body, _ := json.Marshal(map[string]any{"paths": []string{filepath.Join(dir, "a.txt")}, "useTunnel": false})
	sRec := httptest.NewRecorder()
	a.hDropShareCreate(sRec, httptest.NewRequest(http.MethodPost, "/api/drop/share", bytes.NewReader(body)), c)
	var sr map[string]any
	_ = json.Unmarshal(sRec.Body.Bytes(), &sr)
	tok, _ := sr["token"].(string)
	dropMu.Lock()
	id := a.dropSharesLocked()[0].ID
	dropMu.Unlock()

	get := func() int {
		r := httptest.NewRequest(http.MethodGet, "/api/drop/file?id=0", nil)
		r.Header.Set("X-Drop-Token", tok)
		w := httptest.NewRecorder()
		a.hDropFileDownload(w, r)
		return w.Code
	}
	if code := get(); code != 200 {
		t.Fatalf("download: %d", code)
	}
	key := "send:" + id + ":"
	dropLiveBusy(key, 4) // 4 downloads already running = 2 streams + 2 spare
	if code := get(); code != 503 {
		t.Fatalf("download over the cap: want 503, got %d", code)
	}
	dropLive.Lock()
	dropLive.m[key].Provider = dropTunnelCloudflare
	dropLive.m[key].Last = time.Now().Add(-dropBusyStale - time.Second)
	dropLive.Unlock()
	if dropLiveProviders()[dropTunnelCloudflare] {
		t.Fatal("a stuck download with no bytes for 10 minutes still holds the tunnel")
	}
}
