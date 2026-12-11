package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReleasePublicKeyValid(t *testing.T) {
	pk, err := base64.StdEncoding.DecodeString(releasePublicKey)
	if err != nil {
		t.Fatalf("decode releasePublicKey: %v", err)
	}
	if len(pk) != ed25519.PublicKeySize {
		t.Fatalf("releasePublicKey length = %d, want %d", len(pk), ed25519.PublicKeySize)
	}
}

func TestManifestSignedField(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	wantSha := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	exp := time.Now().Add(24 * time.Hour).Unix()
	m := &manifest{
		Version: "0.9.0",
		Channel: "stable",
		Expires: exp,
		Notes:   "Security fixes",
		Files: map[string]map[string]string{
			"pkg-android": {
				"url":    "updates/stable/ActionTunnel.apk",
				"sha256": wantSha,
				"label":  "Android app",
			},
		},
	}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.payload()))

	sf := m.signedField()
	payloadBytes, err := base64.StdEncoding.DecodeString(sf["payload"])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	sigBytes, err := base64.StdEncoding.DecodeString(sf["sig"])
	if err != nil {
		t.Fatalf("decode sig: %v", err)
	}
	if !ed25519.Verify(pub, payloadBytes, sigBytes) {
		t.Fatal("ed25519.Verify failed on signedField payload")
	}

	tampered := append([]byte(nil), payloadBytes...)
	tampered[0] ^= 0xff
	if ed25519.Verify(pub, tampered, sigBytes) {
		t.Fatal("ed25519.Verify accepted tampered payload")
	}

	var parsed struct {
		Version string                       `json:"version"`
		Channel string                       `json:"channel"`
		Expires int64                        `json:"expires"`
		Files   map[string]map[string]string `json:"files"`
	}
	if err := json.Unmarshal(payloadBytes, &parsed); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if parsed.Version != "0.9.0" || parsed.Channel != "stable" || parsed.Expires != exp {
		t.Fatalf("unexpected payload metadata: %+v", parsed)
	}
	if parsed.Files["pkg-android"]["sha256"] != wantSha {
		t.Fatalf("pkg-android sha256 = %q, want %q", parsed.Files["pkg-android"]["sha256"], wantSha)
	}
}

func TestUpdateCheckRejectsWrongSignature(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	m := manifest{
		Version: "9.9.9",
		Channel: "stable",
		Expires: time.Now().Add(time.Hour).Unix(),
		Files: map[string]map[string]string{
			"pkg-android": {"url": "updates/stable/ActionTunnel.apk", "sha256": "deadbeef"},
		},
	}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.payload()))
	body, _ := json.Marshal(m)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	defer srv.Close()

	stRaw, _ := json.Marshal(SiteSettings{UpdateURL: srv.URL})
	a := &App{
		dir: t.TempDir(),
		db: SiteDB{Recs: map[string]*Record{
			rkey("settings", "site"): {Kind: "settings", ID: "site", Data: stRaw},
		}},
	}
	req := httptest.NewRequest("GET", "/api/update/check?for=android", nil)
	rec := httptest.NewRecorder()
	a.hUpdateCheck(rec, req, &Ctx{})

	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if _, hasErr := out["error"]; !hasErr {
		t.Fatalf("expected error for wrong signature, got: %v", out)
	}
	if _, hasSigned := out["signed"]; hasSigned {
		t.Fatalf("did not expect signed field on verification error, got: %v", out)
	}
}
