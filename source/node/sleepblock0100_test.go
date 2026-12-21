package main

import (
	"strings"
	"testing"
)

const powercfgSample = `DISPLAY:
[PROCESS] \Device\HarddiskVolume3\Program Files\Google\Chrome\Application\chrome.exe
Playing video

SYSTEM:
[DRIVER] Realtek High Definition Audio (HDAUDIO\FUNC_01&VEN_10EC&DEV_0897)
An audio stream is currently in use.
[PROCESS] \Device\HarddiskVolume3\Program Files\Google\Chrome\Application\chrome.exe
Playing video
[SERVICE] \Device\HarddiskVolume3\Windows\System32\svchost.exe (TermService)

AWAYMODE:
None.

EXECUTION:
None.

PERFBOOST:
[PROCESS] \Device\HarddiskVolume3\Windows\explorer.exe

ACTIVELOCKSCREEN:
None.
`

func TestParsePowercfgRequests(t *testing.T) {
	hs := parsePowercfgRequests(strings.ReplaceAll(powercfgSample, "\n", "\r\n"))
	if len(hs) != 3 {
		t.Fatalf("want 3 holders, got %d: %+v", len(hs), hs)
	}
	if hs[0].Kind != "app" || hs[0].Name != "chrome.exe" || hs[0].Reason != "Playing video" || hs[0].What != "display,system" {
		t.Fatalf("chrome: %+v", hs[0])
	}
	if hs[1].Kind != "driver" || hs[1].Name != "Realtek High Definition Audio" || !strings.Contains(hs[1].Reason, "audio stream") {
		t.Fatalf("driver: %+v", hs[1])
	}
	if hs[2].Kind != "service" || hs[2].Name != "TermService" || hs[2].Reason != "" {
		t.Fatalf("service: %+v", hs[2])
	}
	if hs := parsePowercfgRequests("DISPLAY:\nNone.\nSYSTEM:\nNone.\n"); len(hs) != 0 {
		t.Fatalf("none: %+v", hs)
	}
}

func TestParseQwinsta(t *testing.T) {
	out := " SESSIONNAME       USERNAME                 ID  STATE   TYPE        DEVICE\r\n services                                    0  Disc\r\n>console           SiX                      1  Active\r\n rdp-tcp#3         anthony                  2  Active\r\n rdp-tcp                                 65536  Listen\r\n"
	hs := parseQwinsta(out)
	if len(hs) != 1 || hs[0].Kind != "remote" || hs[0].Name != "Remote Desktop (anthony)" {
		t.Fatalf("%+v", hs)
	}
}

func TestModernStandbyOnly(t *testing.T) {
	ms := "The following sleep states are available on this system:\n    Standby (S0 Low Power Idle) Network Connected\n    Hibernate\n\nThe following sleep states are not available on this system:\n    Standby (S1)\n    Standby (S3)\n"
	if !modernStandbyOnly(ms) {
		t.Fatal("S0-only PC not seen")
	}
	s3 := "The following sleep states are available on this system:\n    Standby (S3)\n    Hibernate\n\nThe following sleep states are not available on this system:\n    Standby (S0 Low Power Idle)\n"
	if modernStandbyOnly(s3) {
		t.Fatal("S3 PC taken for Modern Standby")
	}
}

func TestSleepWhy(t *testing.T) {
	w := sleepWhy([]SleepHolder{{Kind: "app", Name: "chrome.exe", Reason: "Playing video"}, {Kind: "remote", Name: "Remote Desktop (anthony)"}})
	if !strings.Contains(w, "chrome.exe (Playing video)") || !strings.Contains(w, "Remote Desktop (anthony) is connected") {
		t.Fatal(w)
	}
	if !strings.Contains(sleepWhy(nil), "Modern Standby") {
		t.Fatal(sleepWhy(nil))
	}
}

func TestWakeTypical(t *testing.T) {
	if s := wakeTypical("SiX-PC", 0, 0); !strings.Contains(s, "not been timed") {
		t.Fatal(s)
	}
	if s := wakeTypical("SiX-PC", 27, 4); s != "SiX-PC typically takes about 27 seconds to respond (last 4 wake-ups)." {
		t.Fatal(s)
	}
	if s := secsText(125); s != "2 min 5 s" {
		t.Fatal(s)
	}
}

func TestRecordWakeAverage(t *testing.T) {
	a := newTestApp(t)
	v, err := openVault(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	a.vault = v
	putTestRec(t, a, "node", "n1", NodeRec{Name: "node1", Port: 8443})
	for _, s := range []int{20, 30, 0, 9999, 40} { // out-of-range times are dropped
		a.recordWake("pc1", s)
	}
	a.mu.Lock()
	avg, n := a.wakeAvgLocked("pc1"), a.wakeTimesLocked("pc1")
	a.mu.Unlock()
	if avg != 30 || n != 3 {
		t.Fatalf("avg %d n %d", avg, n)
	}
	for i := 0; i < 15; i++ {
		a.recordWake("pc1", 10)
	}
	a.mu.Lock()
	avg, n = a.wakeAvgLocked("pc1"), a.wakeTimesLocked("pc1")
	a.mu.Unlock()
	if avg != 10 || n != wakeStatKeep {
		t.Fatalf("after many: avg %d n %d", avg, n)
	}
	bad := &Record{Kind: "wakestat", ID: "pc1", Origin: "stranger", Data: []byte(`{"secs":[5]}`)}
	if a.validWakeStat(bad, nil) == nil {
		t.Fatal("record from an unknown device accepted")
	}
	bad = &Record{Kind: "wakestat", ID: "pc1", Origin: "n1", Data: []byte(`{"secs":[-5]}`)}
	if a.validWakeStat(bad, nil) == nil {
		t.Fatal("negative time accepted")
	}
}

func TestSleepBlockersAndRecord(t *testing.T) {
	hs := []SleepHolder{
		{Kind: "system", Name: "Modern Standby", What: "sleep"},
		{Kind: "app", Name: "Plex Media Server.exe", Reason: "Streaming", Blocks: true},
		{Kind: "app", Name: "OpenRGB.exe"}, // only holds off the idle timer
	}
	bs := sleepBlockers(hs)
	if len(bs) != 1 || bs[0].Name != "Plex Media Server.exe" {
		t.Fatalf("sleepBlockers: got %+v", bs)
	}
	if got := sleepBlockers([]SleepHolder{{Kind: "system", Name: "Modern Standby"}}); len(got) != 0 {
		t.Fatalf("Modern Standby alone should not block sleep: %+v", got)
	}

	a := newTestApp(t)
	out := a.recordSleepBlocked("sleep", "alice", "c1", bs, false)
	if out.State != "ignored" || !strings.Contains(out.Msg, "Plex Media Server.exe") {
		t.Fatalf("outcome: %+v", out)
	}
	a.power.mu.Lock()
	ig, last := a.power.ignored, a.power.last
	a.power.mu.Unlock()
	if ig == nil || last != out || !strings.Contains(ig.Why, "Plex Media Server.exe") {
		t.Fatalf("power state not recorded: ig=%+v last=%+v", ig, last)
	}
}
