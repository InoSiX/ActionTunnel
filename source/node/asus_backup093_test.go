package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// seedCfg writes n dated settings copies (oldest 2026-01-01) with no notes, like 0.9.2 kept.
func seedCfg(t *testing.T, r *asusConn, n int) []string {
	t.Helper()
	dir := r.backupDir("settings")
	os.MkdirAll(dir, 0o700)
	var names []string
	for i := 0; i < n; i++ {
		b := fmt.Sprintf("2026-01-%02d_000000.000_Settings_RT-AX88U", i+1)
		os.WriteFile(dir+"/"+b+".CFG", []byte("HDR2x"), 0o600)
		names = append(names, b+".CFG")
	}
	return names
}

func TestAsusFirstCopyIsStarred(t *testing.T) {
	r, _ := newFakeAsusConn(t)
	r.backupTick()
	all := asusFiles(r.backupDir("settings"), ".CFG")
	if len(all) != 1 || !r.cfgMeta(all[0]).Star {
		t.Fatalf("first copy not starred: %v", all)
	}
}

func TestAsusStarredSurvivePrune(t *testing.T) {
	r, _ := newFakeAsusConn(t)
	names := seedCfg(t, r, 12)
	r.cfgEnsureStar() // the oldest (0.9.2 upgrade) gets the star
	if !r.cfgMeta(names[0]).Star {
		t.Fatal("oldest copy not starred")
	}
	if err := r.starCfg(names[1], true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.saveCfg("test", ""); err != nil {
		t.Fatal(err)
	}
	got := asusFiles(r.backupDir("settings"), ".CFG")
	if len(got) != 12 { // 2 starred + 10 newest without a star
		t.Fatalf("kept %d: %v", len(got), got)
	}
	for _, n := range names[:2] {
		if _, err := os.Stat(r.backupDir("settings") + "/" + n); err != nil {
			t.Fatalf("starred %s pruned", n)
		}
	}
	if _, err := os.Stat(r.backupDir("settings") + "/" + names[2]); err == nil {
		t.Fatal("oldest unstarred copy kept")
	}
	// taking a star off prunes back to 10 + 1
	if err := r.starCfg(names[1], false); err != nil {
		t.Fatal(err)
	}
	if n := len(asusFiles(r.backupDir("settings"), ".CFG")); n != 11 {
		t.Fatalf("after unstar kept %d", n)
	}
}

func TestAsusLastStarStays(t *testing.T) {
	r, _ := newFakeAsusConn(t)
	names := seedCfg(t, r, 3)
	r.cfgEnsureStar()
	if err := r.starCfg(names[0], false); err == nil {
		t.Fatal("the only star came off")
	}
	if err := r.deleteCfg([]string{names[0]}); err == nil {
		t.Fatal("the only starred copy was deleted while others remain")
	}
	if err := r.deleteCfg([]string{names[2]}); err != nil {
		t.Fatal(err)
	}
	if err := r.starCfg(names[1], true); err != nil {
		t.Fatal(err)
	}
	if err := r.deleteCfg([]string{names[0]}); err != nil {
		t.Fatalf("starred copy with another star left: %v", err)
	}
	if err := r.deleteCfg([]string{"../x.CFG"}); err == nil {
		t.Fatal("path outside the folder accepted")
	}
	if err := r.deleteCfg([]string{names[1]}); err != nil { // the very last copy may go
		t.Fatal(err)
	}
	if n := len(asusFiles(r.backupDir("settings"), ".CFG")); n != 0 {
		t.Fatalf("%d left", n)
	}
}

func TestAsusSchedule(t *testing.T) {
	r, f := newFakeAsusConn(t)
	if r.policy().Days != 7 {
		t.Fatalf("default %d", r.policy().Days)
	}
	if _, err := r.backupAction("backupSchedule", nil, map[string]string{"days": "0"}); err != nil {
		t.Fatal(err)
	}
	r.backupTick()
	if f.cfgN != 0 {
		t.Fatal("copied while the schedule is off")
	}
	if _, err := r.backupAction("backupSchedule", nil, map[string]string{"days": "31"}); err == nil {
		t.Fatal("31 days accepted")
	}
	r.setPolicy(asusPolicy{Days: 1})
	r.bk.portsAt = time.Time{}
	r.backupTick()
	if f.cfgN != 1 {
		t.Fatal("first copy not taken once on")
	}
	// make the copy 2 days old: due again
	m := r.latestCfg()
	n := asusFiles(r.backupDir("settings"), ".CFG")[0]
	m.Time -= 2 * 86400
	r.writeCfgMeta(n, *m)
	r.bk.portsAt = time.Time{}
	r.backupTick()
	if f.cfgN != 2 || r.latestCfg().Reason != "scheduled" {
		t.Fatalf("scheduled copy not taken (%d)", f.cfgN)
	}
	d, _ := r.Detail("backups", "list")
	if d.(map[string]any)["days"] != 1 {
		t.Fatal("list does not carry the schedule")
	}
}
