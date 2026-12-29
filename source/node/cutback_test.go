package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBeaconPace(t *testing.T) {
	var got []time.Duration
	for n := 0; n < 7; n++ {
		got = append(got, beaconWait(n, true, false))
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, beaconSteady, beaconSteady}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("alone on a network: %v; want %v", got, want)
		}
	}
	if beaconWait(1, true, true) != beaconSteady || beaconWait(9, false, false) != beaconAlone {
		t.Fatal("an answered device is steady; one not set up keeps looking")
	}
}

func TestSyncFromOneEnd(t *testing.T) {
	a := &App{unreach: map[string]time.Time{}}
	a.node.NodeID = "bbbb"
	now := time.Now()
	skip := func(id string) bool { return a.peerSyncsUsLocked(id, now) }
	if skip("aaaa") {
		t.Fatal("never heard from: ask it")
	}
	a.syncMarkLocked("aaaa", true, now)
	if skip("aaaa") {
		t.Fatal("never reached it: ask it")
	}
	a.syncMarkLocked("aaaa", false, now)
	if !skip("aaaa") {
		t.Fatal("it asks us: leave the round to it")
	}
	a.syncMarkLocked("cccc", true, now)
	a.syncMarkLocked("cccc", false, now)
	if skip("cccc") {
		t.Fatal("the lower id asks")
	}
	now = now.Add(syncHeardFor)
	if skip("aaaa") {
		t.Fatal("it has gone quiet: ask it")
	}
}

func TestSeenWrittenWhenItMatters(t *testing.T) {
	now := time.Now()
	n := now.Unix()
	last := seenSaved{map[string]int64{"a": n - 60}, now.Add(-time.Minute)}
	if seenDue(last, map[string]int64{"a": n}, now) {
		t.Fatal("only the clock moved")
	}
	if !seenDue(last, map[string]int64{"a": n, "b": n}, now) {
		t.Fatal("a new device")
	}
	if !seenDue(last, map[string]int64{"a": n - 120}, now.Add(time.Second)) && !seenDue(last, map[string]int64{"a": n - 120}, now) {
		t.Fatal("stopped answering")
	}
	if !seenDue(last, map[string]int64{"a": n}, now.Add(seenEvery)) {
		t.Fatal("a quarter hour went by")
	}
}

func TestAddonsAskedOnlyForAlerts(t *testing.T) {
	rules := []ConnRule{{Event: "finished"}}
	for _, c := range []struct {
		rec  ConnRec
		want time.Duration
	}{
		{ConnRec{Type: "qbittorrent"}, 0},
		{ConnRec{Type: "qbittorrent", Rules: rules}, time.Minute},
		{ConnRec{Type: "asus"}, 24 * time.Hour},
		{ConnRec{Type: "asus", Rules: rules}, time.Minute},
		{ConnRec{Type: "pihole", Settings: map[string]string{"hosted": "1"}}, 10 * time.Second},
	} {
		if got := pollEvery(c.rec); got != c.want {
			t.Errorf("%s with %d rules: every %v, want %v", c.rec.Type, len(c.rec.Rules), got, c.want)
		}
	}
}

func TestPushKeepAlive(t *testing.T) {
	for q, want := range map[string]time.Duration{"": 25 * time.Second, "x": 25 * time.Second, "200": 200 * time.Second, "99999": 10 * time.Minute} {
		if got := pushKeepAlive(q); got != want {
			t.Errorf("ka=%q: %v, want %v", q, got, want)
		}
	}
}

func TestEventsIgnoreClocks(t *testing.T) {
	a := steadyJSON([]byte(`{"nodes":[{"id":"a","online":true,"lastSeen":1}],"prompts":{"a":{"stage":"x","left":9}}}`))
	b := steadyJSON([]byte(`{"nodes":[{"id":"a","online":true,"lastSeen":2}],"prompts":{"a":{"stage":"x","left":7}}}`))
	if a != b {
		t.Fatalf("clocks count as news:\n%s\n%s", a, b)
	}
	c := steadyJSON([]byte(`{"nodes":[{"id":"a","online":false,"lastSeen":2}],"prompts":{}}`))
	if a == c {
		t.Fatal("a device going offline is news")
	}
	got := changedTopics(map[string]string{"site": "1", "usb": "1"}, map[string]string{"site": "2", "usb": "1", "notes": "0"})
	if len(got) != 2 || got[0] != "notes" || got[1] != "site" {
		t.Fatalf("changed %v", got)
	}
}

// The stream names every topic at once, then only what changed.
func TestEventsStream(t *testing.T) {
	a, c := newDropTestApp(t)
	a.power = &PowerState{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.hEvents(w, r, c) }))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := make(chan string, 16)
	go func() {
		s := bufio.NewScanner(resp.Body)
		for s.Scan() {
			if strings.HasPrefix(s.Text(), "data:") {
				lines <- s.Text()
			}
		}
	}()
	next := func() string {
		select {
		case l := <-lines:
			return l
		case <-time.After(3 * eventEvery):
			return ""
		}
	}
	if l := next(); !strings.Contains(l, "site") || !strings.Contains(l, "notes") || !strings.Contains(l, "activity") {
		t.Fatalf("first message: %q", l)
	}
	if l := next(); l != "" {
		t.Fatalf("nothing changed, yet: %q", l)
	}
	bumpTopic("activity")
	if l := next(); l != `data: {"changed":["activity"]}` {
		t.Fatalf("after a peer's transfer: %q", l)
	}
}
