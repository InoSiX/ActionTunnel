package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAsus: login, appGet (productid, vts_rulelist, vts_enable_x), the settings file,
// applyapp.cgi and upload.cgi, like an ASUS router's web interface.
type fakeAsus struct {
	mu       sync.Mutex
	model    string
	list     string // as stored (with < >)
	enable   string
	cfgN     int
	uploaded []byte
}

func (f *fakeAsus) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/login.cgi":
			w.Write([]byte(`{"asus_token":"tok"}`))
		case r.URL.Path == "/appGet.cgi":
			enc := strings.NewReplacer("<", "&#60", ">", "&#62").Replace(f.list)
			out := []string{}
			for _, h := range strings.Split(r.URL.Query().Get("hook"), ";") {
				switch h {
				case "nvram_get(productid)":
					out = append(out, `"productid":"`+f.model+`"`)
				case "nvram_get(vts_rulelist)":
					out = append(out, `"vts_rulelist":"`+enc+`"`)
				case "nvram_get(vts_enable_x)":
					out = append(out, `"vts_enable_x":"`+f.enable+`"`)
				}
			}
			w.Write([]byte("{" + strings.Join(out, ",") + "}"))
		case r.URL.Path == "/Settings_"+f.model+".CFG":
			f.cfgN++
			fmt.Fprintf(w, "HDR2%060d", f.cfgN)
		case r.URL.Path == "/applyapp.cgi":
			r.ParseForm()
			f.list = r.PostForm.Get("vts_rulelist")
			if e := r.PostForm.Get("vts_enable_x"); e != "" {
				f.enable = e
			}
			w.Write([]byte("{}"))
		case r.URL.Path == "/upload.cgi":
			file, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(400)
				return
			}
			f.uploaded, _ = io.ReadAll(file)
			w.Write([]byte("<html>ok</html>"))
		default:
			w.WriteHeader(404)
		}
	})
}

func newFakeAsusConn(t *testing.T) (*asusConn, *fakeAsus) {
	t.Helper()
	old := hostedDir
	hostedDir = t.TempDir()
	t.Cleanup(func() { hostedDir = old })
	f := &fakeAsus{model: "RT-AX88U", list: "<Plex>32400>192.168.24.101>32400>TCP>", enable: "1"}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return newAsus(map[string]string{"url": srv.URL, "user": "admin", "pass": "x"}), f
}

func TestAsusBackupTick(t *testing.T) {
	r, f := newFakeAsusConn(t)
	r.backupTick()
	d, _ := r.Detail("backups", "list")
	m := d.(map[string]any)
	if n := len(m["settings"].([]map[string]any)); n != 1 {
		t.Fatalf("settings copies = %d, want 1", n)
	}
	if n := len(m["ports"].([]map[string]any)); n != 1 {
		t.Fatalf("ports copies = %d, want 1", n)
	}
	// nothing changed: no new copy
	r.bk.portsAt = time.Time{}
	r.backupTick()
	if f.cfgN != 1 || len(asusFiles(r.backupDir("ports"), ".json")) != 1 {
		t.Fatalf("unchanged router copied again (cfg %d)", f.cfgN)
	}
	// the list changes on the router: a copy of each
	time.Sleep(1100 * time.Millisecond) // file names carry the second
	f.mu.Lock()
	f.list += "<Web>443>192.168.24.101>47115>TCP>"
	f.mu.Unlock()
	r.bk.portsAt = time.Time{}
	r.backupTick()
	if f.cfgN != 2 || len(asusFiles(r.backupDir("ports"), ".json")) != 2 {
		t.Fatalf("change not copied (cfg %d, ports %d)", f.cfgN, len(asusFiles(r.backupDir("ports"), ".json")))
	}
	p := r.latestPorts()
	if p.List != "<Plex>32400>192.168.24.101>32400>TCP><Web>443>192.168.24.101>47115>TCP>" || p.Reason != "changed on the router" {
		t.Fatalf("latest copy %+v", p)
	}
}

func TestAsusCfgKeepsTen(t *testing.T) {
	r, _ := newFakeAsusConn(t)
	dir := r.backupDir("settings")
	os.MkdirAll(dir, 0o700)
	for i := 0; i < 12; i++ {
		n := fmt.Sprintf("2026-01-%02d_000000.000_Settings_RT-AX88U", i+1)
		os.WriteFile(dir+"/"+n+".CFG", []byte("HDR2x"), 0o600)
		os.WriteFile(dir+"/"+n+".json", []byte("{}"), 0o600)
	}
	if _, err := r.saveCfg("test", ""); err != nil {
		t.Fatal(err)
	}
	got := asusFiles(dir, ".CFG")
	// 0.9.3: the oldest copy is starred as the fallback and kept besides the newest 10
	if len(got) != 11 || !strings.HasPrefix(got[0], time.Now().Format("2006-")) || got[9] != "2026-01-04_000000.000_Settings_RT-AX88U.CFG" || got[10] != "2026-01-01_000000.000_Settings_RT-AX88U.CFG" {
		t.Fatalf("kept %v", got)
	}
	if _, err := os.Stat(dir + "/2026-01-03_000000.000_Settings_RT-AX88U.json"); err == nil {
		t.Fatal("the pruned file's notes stayed")
	}
}

func TestAsusRestorePorts(t *testing.T) {
	r, f := newFakeAsusConn(t)
	r.backupTick()
	good := asusFiles(r.backupDir("ports"), ".json")[0]
	time.Sleep(1100 * time.Millisecond)
	f.mu.Lock()
	f.list = "<Plex>32400>192.168.24.101>3>TCP>" // the 0.9.1 damage: digits eaten
	f.mu.Unlock()
	if err := r.restorePorts(good); err != nil {
		t.Fatal(err)
	}
	if f.list != "<Plex>32400>192.168.24.101>32400>TCP>" {
		t.Fatalf("router list %q", f.list)
	}
	// the damaged list was kept before the restore, and the restore is noted
	names := asusFiles(r.backupDir("ports"), ".json")
	if len(names) < 2 {
		t.Fatalf("copies %v", names)
	}
	if err := r.restorePorts("../../etc/passwd"); err == nil {
		t.Fatal("a path was accepted as a backup name")
	}
}

func TestAsusRestoreRefusesBadList(t *testing.T) {
	r, f := newFakeAsusConn(t)
	dir := r.backupDir("ports")
	b, _ := json.Marshal(asusPortsCopy{Time: 1, List: "<Plex>32400>192.168.24.101>TCP"})
	asusWriteFile(dir+"/2026-01-01_000000.json", b)
	before := f.list
	if err := r.restorePorts("2026-01-01_000000.json"); err == nil || f.list != before {
		t.Fatalf("damaged list written (err %v, list %q)", err, f.list)
	}
}

func TestAsusVtsSane(t *testing.T) {
	for _, ok := range []string{"", "<A>80>192.168.1.2>80>TCP>", "<A>80:90>192.168.1.2>>BOTH>", "<A>80>h>8080>UDP"} {
		if err := asusVtsSane(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"A>80>h>80>TCP", "<A>8x0>h>80>TCP>", "<A>80>>80>TCP>", "<A>80>h>80>XYZ>"} {
		if asusVtsSane(bad) == nil {
			t.Errorf("%q passed", bad)
		}
	}
	if got := asusVtsDecode("&#60A&#6243&#62h&#62443&#62TCP&#62"); got != "<A>43>h>443>TCP>" {
		t.Fatalf("decode %q", got)
	}
}

func TestAsusRestoreSettings(t *testing.T) {
	r, f := newFakeAsusConn(t)
	name, err := r.saveCfg("test", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.restoreCfg(name); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(f.uploaded), "HDR2") || f.cfgN != 2 {
		t.Fatalf("uploaded %q, copies %d", f.uploaded, f.cfgN)
	}
	f.mu.Lock()
	f.model = "RT-AC86U"
	f.mu.Unlock()
	if err := r.restoreCfg(name); err == nil || !strings.Contains(err.Error(), "same model") {
		t.Fatalf("other model: %v", err)
	}
}
