package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The service log is one file a day, logs/actiontunnel-2006-01-02.log in the data folder.
// Days older than the device's "Keep logs (days)" are deleted, oldest first; so are the oldest
// days when all of them together pass dayLogMax, whatever the setting.

const (
	logDaysDefault = 30
	logDaysMost    = 3650
	dayLogMax      = 500 << 20
	dayLogPrefix   = "actiontunnel-"
)

// oldLog is the single file used before 1.0.11; it goes once it is as old as a day would be.
const oldLog = "actiontunnel.log"

type dayLog struct {
	mu   sync.Mutex
	dir  string // the data folder
	day  string
	f    *os.File
	keep int // days; 0 until the device's settings are read, so nothing is deleted before
	now  func() time.Time
}

// serviceLog is nil in command-line runs.
var serviceLog *dayLog

func newDayLog(dir string) *dayLog { return &dayLog{dir: dir, now: time.Now} }

func logFolder(dir string) string { return filepath.Join(dir, "logs") }

// Write never fails: a log that cannot be written must not stop the other places it goes to.
func (l *dayLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if day := l.now().Format("2006-01-02"); day != l.day || l.f == nil {
		if l.f != nil {
			l.f.Close()
			l.f = nil
		}
		os.MkdirAll(logFolder(l.dir), 0o700)
		if f, err := os.OpenFile(filepath.Join(logFolder(l.dir), dayLogPrefix+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			l.f, l.day = f, day
			l.pruneLocked()
		}
	}
	if l.f != nil {
		l.f.Write(p)
	}
	return len(p), nil
}

// setKeep takes the device's setting; anything out of range means the default.
func (l *dayLog) setKeep(days int) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keep = clampLogDays(days)
	l.pruneLocked()
}

func clampLogDays(days int) int {
	if days < 1 || days > logDaysMost {
		return logDaysDefault
	}
	return days
}

// dayLogs: the day files in the data folder, newest first.
func dayLogs(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(logFolder(dir), dayLogPrefix+"????-??-??.log"))
	sort.Sort(sort.Reverse(sort.StringSlice(m)))
	return m
}

func (l *dayLog) pruneLocked() {
	if l.keep <= 0 {
		return
	}
	today := l.now()
	// today counts as one of the days kept
	first := today.AddDate(0, 0, -(l.keep - 1)).Format("2006-01-02")
	var total int64
	full := false
	for _, p := range dayLogs(l.dir) {
		day := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), dayLogPrefix), ".log")
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		total += st.Size()
		full = full || total > dayLogMax
		if day < first || full && day != today.Format("2006-01-02") {
			os.Remove(p)
		}
	}
	old := filepath.Join(l.dir, oldLog)
	if st, err := os.Stat(old); err == nil && st.ModTime().Format("2006-01-02") < first {
		os.Remove(old)
	}
}

// recentLogLines: the last n lines of the service log, across days.
func recentLogLines(dir string, n int) []string {
	var out []string
	for _, p := range append(dayLogs(dir), filepath.Join(dir, oldLog)) {
		if len(out) >= n {
			break
		}
		b := logTailBytes(p, 1<<20)
		if len(bytes.TrimSpace(b)) == 0 {
			continue
		}
		out = append(strings.Split(strings.TrimRight(string(b), "\n"), "\n"), out...)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
