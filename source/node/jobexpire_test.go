package main

import (
	"testing"
	"time"
)

func TestDropFinished(t *testing.T) {
	now := time.Now()
	q := &JobQueue{jobs: []*Job{
		{ID: "old", Finished: now.Add(-31 * 24 * time.Hour).Unix()},
		{ID: "new", Finished: now.Add(-29 * 24 * time.Hour).Unix()},
		{ID: "running"},
	}}
	old := now.Add(-jobKeepDone).Unix()
	if n := q.dropFinished(func(j *Job) bool { return j.Finished < old }); n != 1 || q.get("old") != nil || q.get("new") == nil {
		t.Fatalf("30 days: removed %d", n)
	}
	if n := q.dropFinished(func(*Job) bool { return true }); n != 1 || q.get("running") == nil {
		t.Fatalf("clear: removed %d", n)
	}
}
