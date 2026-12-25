package main

import (
	"strings"
	"testing"
	"time"
)

func TestPowerLogAndWoke(t *testing.T) {
	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	a.vault = v
	putTestRec(t, a, "node", "n1", NodeRec{Name: "node1", Port: 8443})
	a.node.NodeID = "n1"
	hs := []SleepHolder{{Kind: "app", Name: "OpenRGB.exe", Path: `C:\x\OpenRGB.exe`, PIDs: []int{4}}}
	a.logPower(PowerLogEntry{Action: "sleep", Result: "ignored", By: "anthony", Msg: "Keeping it awake: OpenRGB.exe.", Holders: hs})
	a.logPower(PowerLogEntry{Action: "sleep", Result: "ignored", By: "anthony", Msg: "Keeping it awake: OpenRGB.exe.", Holders: hs}) // pressed again
	a.logPower(PowerLogEntry{Action: "wake", Result: "woke", Msg: "A scheduled task or wake timer woke it."})
	a.mu.Lock()
	defer a.mu.Unlock()
	rec := decode[powerLogRec](a.recGet("powerlog", "n1"))
	if rec == nil || len(rec.Entries) != 2 || rec.Entries[0].Result != "woke" || rec.Entries[1].Holders[0].Path != "" || rec.Entries[1].Holders[0].PIDs != nil {
		t.Fatalf("history: %+v", rec)
	}
	if w := a.lastWokeLocked("n1"); w == nil || w.Action != "wake" {
		t.Fatalf("woke: %+v", w)
	}
	r := a.db.Recs[rkey("powerlog", "n1")]
	if err := a.validPowerLog(r, nil); err != nil {
		t.Fatal(err)
	}
	other := *r
	other.Origin = "stranger"
	if a.validPowerLog(&other, nil) == nil {
		t.Fatal("another device may not write this history")
	}
}

func TestUnexpectedWake(t *testing.T) {
	for _, c := range []struct {
		lw    *LastWake
		asked bool
		warn  bool
	}{
		{&LastWake{Kind: "timer", Detail: `Windows will execute 'NT TASK\Microsoft\Windows\UpdateOrchestrator\Reboot' scheduled task`}, false, true},
		{&LastWake{Kind: "timer", Detail: `Windows will execute 'NT TASK\ActionTunnel\Wake-ab12' scheduled task`}, false, false},
		{&LastWake{Kind: "wol", Detail: "Realtek PCIe GbE"}, false, true},
		{&LastWake{Kind: "wol", Detail: "Realtek PCIe GbE"}, true, false},
		{&LastWake{Kind: "button", Source: "Power button"}, false, false},
		{&LastWake{Kind: "device", Source: "HID-compliant mouse"}, false, false},
		{&LastWake{Kind: "device", Source: "USB xHCI Compliant Host Controller"}, false, false},
		{&LastWake{Kind: "device", Source: "Intel Management Engine Interface"}, false, true},
		{&LastWake{Kind: "unknown"}, false, false},
		{nil, false, false},
	} {
		if got := unexpectedWake(c.lw, c.asked); (got != "") != c.warn {
			t.Errorf("%+v asked=%v: %q", c.lw, c.asked, got)
		}
	}
}

func TestParseWakeEvent(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	ev := `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><EventID>1</EventID></System><EventData>` +
		`<Data Name='WakeTime'>2026-12-21T08:58:00.1234567Z</Data><Data Name='WakeTimerOwner'>\Device\x\svchost.exe</Data>` +
		`<Data Name='WakeTimerContext'>Windows will execute 'NT TASK\Backup'</Data></EventData></Event>`
	lw := parseWakeEvent(ev, now)
	if lw == nil || lw.Kind != "timer" || !strings.Contains(lw.Detail, "Backup") {
		t.Fatalf("%+v", lw)
	}
	if parseWakeEvent(ev, now.Add(time.Hour)) != nil {
		t.Fatal("an old wake-up was taken")
	}
	if parseWakeEvent("", now) != nil {
		t.Fatal("empty")
	}
}

func TestWakeSentAndPrompts(t *testing.T) {
	noteWakeSent("AA-BB-CC-00-11-22")
	if !wakeSentWithin([]string{"aa:bb:cc:00:11:22"}, time.Minute) || wakeSentWithin([]string{"aa:bb:cc:00:11:23"}, time.Minute) {
		t.Fatal("wake packets sent are not remembered by address")
	}
	hearPrompt("peer1", powerPrompt{Seq: 2, Stage: ""})
	hearPrompt("peer1", powerPrompt{Seq: 1, Action: "shutdown", Stage: "countdown", Left: 30}) // late
	prompts.Lock()
	defer prompts.Unlock()
	if prompts.m["peer1"].stage != "" {
		t.Fatal("an older message brought the prompt back")
	}
	delete(prompts.m, "peer1")
}

func TestWakeWin(t *testing.T) {
	out := "Wake History Count - 1\r\nWake History [0]\r\n  Wake Source Count - 1\r\n  Wake Source [0]\r\n    Type: Device\r\n    Instance Path: PCI\\VEN_10EC\r\n    Friendly Name: Realtek PCIe GbE\r\n    Manufacturer: \r\n"
	if got := wakeWin(out); got != "Type: Device\nFriendly Name: Realtek PCIe GbE" {
		t.Fatalf("%q", got)
	}
	if got := wakeWin("Wake History Count - 0\r\n"); !strings.Contains(got, "no wake source") {
		t.Fatalf("%q", got)
	}
}

// a late report from a phone never moves a newer send back in time
func TestWakeSentAt(t *testing.T) {
	mac := "02:00:00:00:00:77"
	noteWakeSentAt(time.Now().Add(-5*time.Minute), mac)
	if wakeSentWithin([]string{mac}, time.Minute) || !wakeSentWithin([]string{mac}, 6*time.Minute) {
		t.Fatal("old report")
	}
	noteWakeSent(mac)
	noteWakeSentAt(time.Now().Add(-5*time.Minute), mac)
	if !wakeSentWithin([]string{mac}, time.Minute) {
		t.Fatal("newer send was replaced")
	}
}

func TestLastWake(t *testing.T) {
	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	a.vault = v
	putTestRec(t, a, "node", "n1", NodeRec{Name: "node1", Port: 8443})
	a.node.NodeID = "n1"
	a.setLastWake(PowerLogEntry{T: 100, Msg: expectedWake(&LastWake{Kind: "button", Source: "Power button"}, false), Win: "Type: Fixed Feature"})
	a.mu.Lock()
	got := a.lastWakeLocked("n1")
	woke := a.lastWokeLocked("n1")
	a.mu.Unlock()
	if got == nil || got.Msg != "The power button woke it." || got.Win == "" || woke != nil {
		t.Fatalf("%+v %+v", got, woke)
	}
}
