package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDayLog(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 1, 23, 59, 0, 0, time.Local)
	l := newDayLog(dir)
	l.now = func() time.Time { return at }
	defer func() { l.f.Close() }()
	for i := 0; i < 5; i++ {
		l.Write([]byte("day " + at.Format("02") + "\n"))
		at = at.AddDate(0, 0, 1)
	}
	if n := len(dayLogs(dir)); n != 5 {
		t.Fatalf("%d files before the setting is read, want all 5", n)
	}
	at = at.AddDate(0, 0, -1) // the 5th
	os.WriteFile(filepath.Join(dir, oldLog), []byte("before\n"), 0o600)
	os.Chtimes(filepath.Join(dir, oldLog), at.AddDate(0, 0, -10), at.AddDate(0, 0, -10))
	l.setKeep(3)
	got := dayLogs(dir)
	if len(got) != 3 || filepath.Base(got[0]) != "actiontunnel-2026-12-05.log" || filepath.Base(got[2]) != "actiontunnel-2026-12-03.log" {
		t.Fatalf("kept %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, oldLog)); !os.IsNotExist(err) {
		t.Fatal("the old single log was not removed")
	}
	if lines := recentLogLines(dir, 2); len(lines) != 2 || lines[0] != "day 04" || lines[1] != "day 05" {
		t.Fatalf("recent lines %q", lines)
	}
	if clampLogDays(0) != logDaysDefault || clampLogDays(90) != 90 {
		t.Fatal("range")
	}
}
