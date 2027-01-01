package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSmbiosChassis(t *testing.T) {
	// type 0 (BIOS) with one string, then type 3 (chassis) with type 10 (notebook), then end
	tbl := []byte{0, 4, 0, 0, 'A', 0, 0, 3, 6, 1, 0, 1, 10, 0, 0, 127, 4, 2, 0, 0, 0}
	if got := smbiosChassis(tbl); got != 10 || !portableChassis(got) {
		t.Fatalf("chassis %d", got)
	}
	tbl[12] = 3 | 0x80 // desktop, with the lock bit
	if got := smbiosChassis(tbl); portableChassis(got) {
		t.Fatalf("desktop seen as portable: %d", got)
	}
	if smbiosChassis([]byte{3, 2}) != 0 || smbiosChassis(nil) != 0 {
		t.Fatal("short tables")
	}
}

func TestLaptopsOutOfMasterRole(t *testing.T) {
	f := recCluster(t) // n1 (this PC), n2 laptop, n3 desktop
	a := f.a
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.settings()
	st.RelayOrder = []string{"n2", "n3"} // the laptop was chosen as the preferred Cluster Master
	st.SvcRoles = map[string]string{"voice": "secondary"}
	a.recPut("settings", "site", st, false, "root", f.root)
	a.online = map[string]time.Time{"n2": time.Now(), "n3": time.Now()}
	a.lastHolder = ""
	if h := a.relayHolder(); h != "n3" {
		t.Fatalf("holder with a laptop first in the order: %s", h)
	}
	if s := a.secondaryLocked(); s == "n2" {
		t.Fatalf("laptop as the secondary")
	}
	// opted in: the master's order stands
	st.LaptopMaster = true
	a.recPut("settings", "site", st, false, "root", f.root)
	if h := a.relayHolder(); h != "n2" {
		t.Fatalf("opted in, holder: %s", h)
	}
	st.LaptopMaster = false
	a.recPut("settings", "site", st, false, "root", f.root)
	// only the laptop is on of the listed masters (this device, n1, is a desktop that was not
	// listed): an unlisted device does not take the role, the listed laptop does
	delete(a.online, "n3")
	if h := a.relayHolder(); h != "n2" {
		t.Fatalf("laptop and this PC on: %s", h)
	}
	// a device behind on recoveries never holds the role
	a.online["n3"] = time.Now()
	a.node.Epoch = 1
	if a.masterEligible("n3") {
		t.Fatal("a device of epoch 0 is eligible at epoch 1")
	}
	a.node.Epoch = 0
	// a non-master cannot let laptops hold the front door
	n := *st
	n.LaptopMaster = true
	if err := a.recPut("settings", "site", n, false, "alice", f.alice); err == nil {
		t.Fatal("alice turned laptop masters on")
	}
}

func TestRecoveryRotatesVPNAndListsSecrets(t *testing.T) {
	f := recCluster(t)
	a, h := f.a, f.h
	a.mu.Lock()
	st := a.settings()
	st.UpdateToken, st.PushMode = "github_pat_x", "external"
	a.recPut("settings", "site", st, false, "root", f.root)
	a.recPut("connector", "c1", ConnRec{Name: "Printer", Type: "octoprint", Settings: map[string]string{"url": "http://192.168.24.50", "apikey": "k"}}, false, "root", f.root)
	a.recPut("connector", "c2", ConnRec{Name: "Router", Type: "asus", Settings: map[string]string{"url": "http://192.168.24.1", "user": "admin", "pass": "p"}}, false, "root", f.root)
	a.ensureVPNKeyLocked()
	oldVPN := a.node.VPN.Pub
	a.mu.Unlock()

	// a live, not yet signed-in IRC style connection is closed by the recovery
	c1, c2 := net.Pipe()
	done := trackLive(c1)
	defer done()

	// only a phone: nothing outside the cluster to change
	out := f.check(t, f.phrase)
	next := out["next"].(map[string]any)["phrase"].(string)
	w := call(h, "POST", "/api/recovery/run", "", runBody(f.phrase, next, "master-pass-1", false, nil, []string{"ph1"}))
	if w.Code != 200 {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	var r struct {
		Secrets      []extSecret
		NodesRevoked bool
	}
	json.Unmarshal(w.Body.Bytes(), &r)
	if r.NodesRevoked || len(r.Secrets) != 0 {
		t.Fatalf("phone only: %+v", r)
	}
	a.mu.Lock()
	if a.node.VPN.Pub == oldVPN || a.node.VPN.Pub == "" {
		t.Fatal("the VPN server key did not change")
	}
	a.mu.Unlock()
	c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c2.Read(make([]byte, 1)); err == nil {
		t.Fatal("the live connection stayed open")
	}

	// the laptop: GitHub token, push server, OctoPrint and router
	out = f.check(t, next)
	n2 := out["next"].(map[string]any)["phrase"].(string)
	w = call(h, "POST", "/api/recovery/run", "", runBody(next, n2, "master-pass-1", false, []string{"n2"}, nil))
	if w.Code != 200 {
		t.Fatalf("run 2: %d %s", w.Code, w.Body)
	}
	r.Secrets = nil
	json.Unmarshal(w.Body.Bytes(), &r)
	got := map[string]bool{}
	for _, s := range r.Secrets {
		got[s.What] = true
	}
	for _, k := range []string{"GitHub token for updates", "Your push server", "OctoPrint: Printer", "Router: Router"} {
		if !got[k] {
			t.Fatalf("missing %q in %+v", k, r.Secrets)
		}
	}
	if !r.NodesRevoked {
		t.Fatal("nodesRevoked")
	}
}

func TestSystemBatteryDetect(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	d := t.TempDir()
	mk := func(name, typ, scope string) {
		os.MkdirAll(filepath.Join(d, name), 0o755)
		os.WriteFile(filepath.Join(d, name, "type"), []byte(typ+"\n"), 0o644)
		if scope != "" {
			os.WriteFile(filepath.Join(d, name, "scope"), []byte(scope+"\n"), 0o644)
		}
	}
	mk("AC", "Mains", "")
	mk("hid-ups", "Battery", "Device")
	if hasSystemBattery(d) {
		t.Fatal("a UPS or mains counted as a laptop battery")
	}
	mk("BAT0", "Battery", "")
	if !hasSystemBattery(d) {
		t.Fatal("BAT0 not found")
	}
}
