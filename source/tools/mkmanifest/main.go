// mkmanifest writes updates/<channel>/manifest.json for a release: the SHA-256 of
// every file a device may install, signed with the Action Tunnel release key. Devices
// refuse anything not listed in a manifest that verifies against the public key built
// into them (source/node/releasekey.go).
//
//	go run . -root ../../.. -version 0.4.0 -key ../../../../ActionTunnel-keys/release-private.key \
//	  -f windows-amd64=windows/app/ActionTunnel.exe -f pkg-android=android/ActionTunnel-0.4.0.apk:Android app ...
//
// Each -f is key=path[:label]; a key with "+" (e.g. windows-amd64+desktop) is a
// companion file, installed next to the service under its own file name.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	root := flag.String("root", ".", "release root (the repository)")
	ver := flag.String("version", "", "release version")
	ch := flag.String("channel", "stable", "channel")
	keyf := flag.String("key", "", "release private key file (base64)")
	notes := flag.String("notes", "", "short release notes")
	days := flag.Int("days", 730, "days until the manifest expires")
	var files, links multi
	flag.Var(&files, "f", "key=path[:label] (repeatable)")
	flag.Var(&links, "link", "key=url:label, a package shown as a link (repeatable)")
	flag.Parse()
	if *ver == "" || *keyf == "" {
		fail("need -version and -key")
	}
	kb, err := os.ReadFile(*keyf)
	if err != nil {
		fail(err.Error())
	}
	sk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(kb)))
	if err != nil || len(sk) != ed25519.PrivateKeySize {
		fail("the key file does not hold an Ed25519 private key")
	}
	out := map[string]map[string]string{}
	for _, f := range files {
		k, rest, ok := strings.Cut(f, "=")
		if !ok {
			fail("bad -f " + f)
		}
		p, label, _ := strings.Cut(rest, ":")
		full := filepath.Join(*root, p)
		fh, err := os.Open(full)
		if err != nil {
			fail(err.Error())
		}
		h := sha256.New()
		n, err := io.Copy(h, fh)
		fh.Close()
		if err != nil {
			fail("reading " + full + ": " + err.Error())
		}
		e := map[string]string{"url": filepath.ToSlash(p), "sha256": hex.EncodeToString(h.Sum(nil)), "size": strconv.FormatInt(n, 10)}
		if label != "" {
			e["label"] = label
		}
		if strings.Contains(k, "+") {
			e["file"] = filepath.Base(p)
		}
		out[k] = e
	}
	for _, l := range links {
		k, rest, ok := strings.Cut(l, "=")
		if !ok || k == "" {
			fail("bad -link " + l + " (want key=url:label)")
		}
		i := strings.LastIndex(rest, ":")
		if i <= 0 || i == len(rest)-1 || strings.HasPrefix(rest[i+1:], "//") {
			fail("bad -link " + l + " (want key=url:label)")
		}
		out[k] = map[string]string{"link": rest[:i], "label": rest[i+1:]}
	}
	m := map[string]any{"version": *ver, "channel": *ch, "expires": time.Now().Add(time.Duration(*days) * 24 * time.Hour).Unix(), "notes": *notes, "files": out}
	payload, _ := json.Marshal(m)
	m["sig"] = base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(sk), payload))
	b, _ := json.MarshalIndent(m, "", "  ")
	dst := filepath.Join(*root, "updates", *ch, "manifest.json")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.WriteFile(dst, append(b, '\n'), 0o644); err != nil {
		fail(err.Error())
	}
	fmt.Println("wrote", dst, "with", len(out), "files")
}

func fail(s string) { fmt.Fprintln(os.Stderr, "mkmanifest:", s); os.Exit(1) }
