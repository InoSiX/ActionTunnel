package main

import (
	"testing"
)

func TestDeleteSavedJobPrunesSchedules(t *testing.T) {
	a, h, priv := loginTestApp(t)

	signedPut(t, a, "savedjob", "sj-111111", SavedJobRec{
		JobSpec: JobSpec{Name: "Backup: PC1", Src: []string{"n/n1/Docs"}, Dst: "n/n1/Dst", Mode: "sync"},
		Owner:   "root",
	}, "root", priv)
	signedPut(t, a, "savedjob", "sj-222222", SavedJobRec{
		JobSpec: JobSpec{Name: "Other job", Src: []string{"n/n1/Docs"}, Dst: "n/n1/Dst", Mode: "copy"},
		Owner:   "root",
	}, "root", priv)

	// Schedule 1: PC backup schedule whose only work step is sj-111111.
	signedPut(t, a, "schedule", "sc-backup1", SchedRec{
		Name:    "Backup: PC1",
		Enabled: true,
		Owner:   "root",
		When:    When{Type: "daily", Time: "02:30"},
		Steps: []Step{
			{Type: "wake", Node: "n1"},
			{Type: "wait", Node: "n1", Timeout: 300},
			{Type: "job", SavedJob: "sj-111111"},
			{Type: "waitjobs"},
			{Type: "power", Node: "n1", Action: "sleep"},
		},
	}, "root", priv)

	// Schedule 2: Multi-step schedule with sj-111111 and a script step.
	signedPut(t, a, "schedule", "sc-multi1", SchedRec{
		Name:    "Multi",
		Enabled: true,
		Owner:   "root",
		When:    When{Type: "daily", Time: "03:00"},
		Steps: []Step{
			{Type: "job", SavedJob: "sj-111111"},
			{Type: "waitjobs"},
			{Type: "script", Script: "sc1"},
		},
	}, "root", priv)

	// Schedule 3: Unrelated schedule using sj-222222.
	signedPut(t, a, "schedule", "sc-other1", SchedRec{
		Name:    "Other",
		Enabled: true,
		Owner:   "root",
		When:    When{Type: "daily", Time: "04:00"},
		Steps: []Step{
			{Type: "job", SavedJob: "sj-222222"},
		},
	}, "root", priv)

	w := call(h, "DELETE", "/api/savedjobs?id=sj-111111", tokRoot, "")
	if w.Code != 200 {
		t.Fatalf("DELETE /api/savedjobs: %d %s", w.Code, w.Body)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.recGet("savedjob", "sj-111111") != nil {
		t.Fatal("savedjob sj-111111 still exists after delete")
	}
	if a.recGet("schedule", "sc-backup1") != nil {
		t.Fatal("schedule sc-backup1 should have been deleted when its only job was deleted")
	}

	multi := decode[SchedRec](a.recGet("schedule", "sc-multi1"))
	if multi == nil {
		t.Fatal("schedule sc-multi1 should still exist")
	}
	if len(multi.Steps) != 1 || multi.Steps[0].Type != "script" || multi.Steps[0].Script != "sc1" {
		t.Fatalf("schedule sc-multi1 steps = %+v, want only script sc1", multi.Steps)
	}

	other := decode[SchedRec](a.recGet("schedule", "sc-other1"))
	if other == nil || len(other.Steps) != 1 || other.Steps[0].SavedJob != "sj-222222" {
		t.Fatalf("schedule sc-other1 unexpectedly modified: %+v", other)
	}
}
