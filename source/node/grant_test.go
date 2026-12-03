package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

// 0.7.6: a job created on another device through X-AT-Node carries a grant signed by the
// device that holds the session's key; it must be accepted only for the same person and
// locations.
func TestForwardedGrant(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	a := &App{}
	a.db.Recs = map[string]*Record{}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active", PubKey: base64.StdEncoding.EncodeToString(pub)})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Data: ud}
	spec := JobSpec{Src: []string{"n/A/f/docs/a.txt"}, Dst: "n/B/f/backup"}
	home := &Ctx{Name: "six", Sess: &Session{User: "six", Priv: priv, Exp: time.Now().Add(time.Hour)}}
	g, err := a.makeGrant(home, spec, 30, "job")
	if err != nil {
		t.Fatal(err)
	}
	fwd := &Ctx{Name: "six", Proxied: true, Grant: g}
	if out, err := a.makeGrant(fwd, spec, 30, "job"); err != nil || out != g {
		t.Fatalf("forwarded grant refused: %v", err)
	}
	other := JobSpec{Src: []string{"n/A/f/secret"}, Dst: "n/B/f/backup"}
	if _, err := a.makeGrant(fwd, other, 30, "job"); err == nil {
		t.Fatal("a grant for other locations must be refused")
	}
	if _, err := a.makeGrant(&Ctx{Name: "mallory", Proxied: true, Grant: g}, spec, 30, "job"); err == nil {
		t.Fatal("someone else's grant must be refused")
	}
	if _, err := a.makeGrant(&Ctx{Name: "six", Proxied: true, Grant: g[:len(g)-4] + "AAAA"}, spec, 30, "job"); err == nil {
		t.Fatal("a broken signature must be refused")
	}
	if _, err := a.makeGrant(&Ctx{Name: "six", Proxied: true}, spec, 30, "job"); err == nil {
		t.Fatal("no grant, no key: must fail")
	}
}

// 0.7.6: files are copied while the folder is still being listed, checked on a second
// connection, and the job ends with every file in place.
func TestJobCopyStreamingVerify(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for i := 0; i < 30; i++ {
		d := filepath.Join(src, "photos", fmt.Sprintf("d%d", i%4))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, fmt.Sprintf("f%02d.bin", i)), bytes.Repeat([]byte{byte(i)}, 1000+i*37), 0o644)
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	vd := t.TempDir()
	v, err := openVault(vd)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: vd, vault: v}
	a.db.Recs = map[string]*Record{}
	a.node.NodeID = "A"
	a.node.Folders = []Folder{{Name: "src", Path: src}, {Name: "dst", Path: dst}}
	ud, _ := json.Marshal(UserRec{Name: "six", Status: "active", Master: true, PubKey: base64.StdEncoding.EncodeToString(pub)})
	a.db.Recs[rkey("user", "six")] = &Record{Kind: "user", ID: "six", Data: ud}
	a.online = map[string]time.Time{}
	a.power = &PowerState{}
	q := &JobQueue{a: a, wake: make(chan struct{}, 1), bw: &limiter{}}
	a.jobs = q
	spec := JobSpec{Src: []string{"n/A/src/photos"}, Dst: "n/A/dst", Verify: true, Mode: "copy", Conflict: "overwrite"}
	g, err := a.makeGrant(&Ctx{Name: "six", Sess: &Session{Priv: priv}}, spec, 1, "job")
	if err != nil {
		t.Fatal(err)
	}
	j := &Job{ID: "j1", JobSpec: spec, Owner: "six", Grant: g, Status: "queued"}
	q.jobs = append(q.jobs, j)
	q.exec(j)
	if j.Status != "done" {
		t.Fatalf("status %s: %s\n%v", j.Status, j.Error, j.Log)
	}
	n := 0
	filepath.Walk(filepath.Join(dst, "photos"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			if strings.HasSuffix(p, ".atpart") {
				t.Errorf("left a part file: %s", p)
			}
			n++
		}
		return nil
	})
	if n != 30 || j.FilesDone != 30 || j.Done != j.Total {
		t.Fatalf("copied %d files, FilesDone %d, Done %d of %d", n, j.FilesDone, j.Done, j.Total)
	}
}
