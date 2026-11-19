package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// The manifest in the repository is signed by the release key, and its Windows
// installer entry is what a 0.6 Windows device runs.
func TestReleaseManifest(t *testing.T) {
	b, err := os.ReadFile("../../updates/stable/manifest.json")
	if err != nil {
		t.Skip("no manifest next to the source")
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	pk, _ := base64.StdEncoding.DecodeString(releasePublicKey)
	sig, _ := base64.StdEncoding.DecodeString(m.Sig)
	if !ed25519.Verify(pk, m.payload(), sig) {
		t.Fatal("manifest signature does not verify")
	}
	if m.Version != version {
		t.Fatalf("manifest %s, source %s", m.Version, version)
	}
	if m.Files["setup-windows-amd64"]["url"] == "" || m.Files["pkg-windows"]["url"] == "" {
		t.Fatal("no Windows installer in the manifest")
	}
}
