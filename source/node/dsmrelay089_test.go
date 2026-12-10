package main

import (
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 0.8.9: the DSM window relay passes X-AT-Node (which device a call is for) and still drops
// the other X-AT-* headers, so Update from the DSM window reaches the chosen device.
func TestDSMRelayPassesNodeHeader(t *testing.T) {
	var got http.Header
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{}")
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "port.txt"), []byte(port), 0o644)
	os.WriteFile(filepath.Join(dir, "cert.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o644)
	if _, err := strconv.Atoi(port); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"QUERY_STRING": "p=/api/update/apply", "REQUEST_METHOD": "POST", "CONTENT_LENGTH": "2",
		"HTTP_X_AT": "1", "HTTP_X_AT_NODE": "node-pc", "HTTP_X_AT_ASSERT": "forged", "HTTP_X_AT_FORWARDED": "dsm-admin:x",
		"HTTP_COOKIE": "id=abc", "REMOTE_ADDR": "192.168.24.5",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	inR, inW, _ := os.Pipe()
	inW.WriteString("{}")
	inW.Close()
	outR, outW, _ := os.Pipe()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	runCGI(dir)
	os.Stdin, os.Stdout = oldIn, oldOut
	outW.Close()
	out, _ := io.ReadAll(outR)
	if !strings.HasPrefix(string(out), "Status: 200") {
		t.Fatalf("relay answered %q", out)
	}
	if got.Get("X-AT-Node") != "node-pc" {
		t.Fatalf("X-AT-Node not passed on: %v", got)
	}
	if got.Get("X-AT") != "1" || got.Get("Cookie") != "id=abc" {
		t.Fatalf("ordinary headers lost: %v", got)
	}
	if got.Get("X-AT-Assert") != "" || got.Get("X-AT-Forwarded") != "dsm" {
		t.Fatalf("page-set X-AT headers passed on: assert=%q forwarded=%q", got.Get("X-AT-Assert"), got.Get("X-AT-Forwarded"))
	}
}
