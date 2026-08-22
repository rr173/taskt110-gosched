package store

import (
	"path/filepath"
	"testing"
	"time"

	"taskt110-gosched/internal/model"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.db")
	s, err := Open(p)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func newTask(name string) *model.Task {
	now := time.Now().UnixMilli()
	return &model.Task{
		ID:        newID("task"),
		Name:      name,
		Kind:      model.KindNoop,
		SpecType:  model.SpecOnce,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func TestTaskCRUD(t *testing.T) {
	s := openTest(t)
	tx, _ := s.BeginTx()
	tk := newTask("alpha")
	if err := s.CreateTask(tx, tk); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	got, err := s.GetTask(tx, tk.ID)
	if err != nil || got == nil {
		t.Fatalf("GetTask: %v %v", got, err)
	}
	if got.Name != "alpha" {
		t.Fatalf("name mismatch: %q", got.Name)
	}
	got.Name = "beta"
	got.UpdatedAt = time.Now().UnixMilli()
	if err := s.UpdateTask(tx, got); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	got2, _ := s.GetTask(tx, tk.ID)
	if got2.Name != "beta" {
		t.Fatalf("update not persisted: %q", got2.Name)
	}
	if err := s.DeleteTask(tx, tk.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	gone, _ := s.GetTask(tx, tk.ID)
	if gone != nil {
		t.Fatal("task should be deleted")
	}
	_ = tx.Commit()
}

func TestListAndFilters(t *testing.T) {
	s := openTest(t)
	tx, _ := s.BeginTx()
	a := newTask("a")
	a.Tags = []string{"x", "y"}
	a.Paused = true
	b := newTask("b")
	b.Tags = []string{"x"}
	if err := s.CreateTask(tx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateTask(tx, b); err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit()

	tx, _ = s.BeginTx()
	defer tx.Rollback()
	byTag, err := s.ListTasks(tx, TaskFilter{Tag: "x"})
	if err != nil || len(byTag) != 2 {
		t.Fatalf("byTag: %v len=%d", err, len(byTag))
	}
	paused, err := s.ListTasks(tx, TaskFilter{Status: "paused"})
	if err != nil || len(paused) != 1 {
		t.Fatalf("paused: %v len=%d", err, len(paused))
	}
}

// TestBulkPauseByTagCommits verifies the regression at the heart of the
// bulk-pause bug: the update must actually be committed, the tag-filtered set
// must be exactly the set that gets paused, and a fresh transaction must read
// the tasks back as paused. Before the fix the handler rolled back before
// committing and the tag-match scheme disagreed with the write scheme, so the
// endpoint returned success while nothing was persisted.
func TestBulkPauseByTagCommits(t *testing.T) {
	s := openTest(t)
	tx, _ := s.BeginTx()
	a := newTask("a")
	a.Tags = []string{"ops", "batch"}
	b := newTask("b")
	b.Tags = []string{"ops"}
	c := newTask("c") // no tags — must be left untouched
	c.Enabled = true
	untouched := newTask("untouched")
	untouched.Tags = []string{"ops"}
	untouched.Paused = true // already paused — must not be double-counted
	for _, tk := range []*model.Task{a, b, c, untouched} {
		if err := s.CreateTask(tx, tk); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	// Bulk-pause by the "ops" tag inside its own transaction, then commit.
	tx, _ = s.BeginTx()
	n, err := s.BulkPauseByTag(tx, "ops", 99)
	if err != nil {
		tx.Rollback()
		t.Fatalf("BulkPauseByTag: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if n != 2 { // a and b were enabled+unpaused+tagged; untouched already paused, c untagged
		t.Fatalf("paused count=%d, want 2", n)
	}

	// Re-open a fresh transaction (simulating the subsequent read request) and
	// confirm the state is durable and the paused set == tag-filtered set.
	tx, _ = s.BeginTx()
	defer tx.Rollback()
	for _, id := range []string{a.ID, b.ID} {
		got, _ := s.GetTask(tx, id)
		if got == nil {
			t.Fatalf("task %s missing", id)
		}
		if !got.Paused {
			t.Fatalf("task %s not paused after bulk pause (updated_at=%d)", id, got.UpdatedAt)
		}
		if got.UpdatedAt != 99 {
			t.Fatalf("task %s updated_at=%d, want 99", id, got.UpdatedAt)
		}
	}
	gotC, _ := s.GetTask(tx, c.ID)
	if gotC.Paused {
		t.Fatalf("untagged task %s should not be paused", c.ID)
	}
	gotUT, _ := s.GetTask(tx, untouched.ID)
	if !gotUT.Paused {
		t.Fatalf("already-paused task %s lost its paused state", untouched.ID)
	}

	// The active-by-tag set must now be empty (all tagged tasks paused).
	active, err := s.ListTasks(tx, TaskFilter{Tag: "ops", Status: "active"})
	if err != nil || len(active) != 0 {
		t.Fatalf("active ops tasks after bulk pause: %v len=%d", err, len(active))
	}
	// And the paused-by-tag set must equal the whole tagged set.
	pausedByTag, err := s.ListTasks(tx, TaskFilter{Tag: "ops", Status: "paused"})
	if err != nil || len(pausedByTag) != 3 { // a, b, untouched
		t.Fatalf("paused ops tasks: %v len=%d", err, len(pausedByTag))
	}
	// Tags round-trip as real elements, not a single "a;b" blob.
	gotA, _ := s.GetTask(tx, a.ID)
	if len(gotA.Tags) != 2 || gotA.Tags[0] != "ops" || gotA.Tags[1] != "batch" {
		t.Fatalf("tags round-trip wrong: %#v", gotA.Tags)
	}
}

func TestRunLifecycleAndRetry(t *testing.T) {
	s := openTest(t)
	tx, _ := s.BeginTx()
	tk := newTask("r")
	if err := s.CreateTask(tx, tk); err != nil {
		t.Fatal(err)
	}
	r := &model.Run{ID: newID("run"), TaskID: tk.ID, TaskName: tk.Name, Attempt: 1, Status: model.RunRunning, ScheduledAt: 1}
	if err := s.CreateRun(tx, r); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRunStatus(tx, r.ID, model.RunFailed, 1, 2, "", "boom"); err != nil {
		t.Fatal(err)
	}
	re, err := s.RetryRun(tx, r, 3)
	if err != nil {
		t.Fatal(err)
	}
	if re.Attempt != 2 || re.TriggeredBy != model.TriggerRetry || re.Status != model.RunPending {
		t.Fatalf("retry run wrong: %+v", re)
	}
	_ = tx.Commit()
}

func TestStatsAndTags(t *testing.T) {
	s := openTest(t)
	tx, _ := s.BeginTx()
	if err := s.CreateTag(tx, "ops", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRunOutcome(tx, "2026-05-01", model.RunSucceeded); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordRunOutcome(tx, "2026-05-01", model.RunFailed); err != nil {
		t.Fatal(err)
	}
	daily, err := s.DailyStats(tx, "2026-05-01", "2026-05-01")
	if err != nil || len(daily) != 1 {
		t.Fatalf("daily: %v %d", err, len(daily))
	}
	if daily[0].Succeeded != 1 || daily[0].Failed != 1 {
		t.Fatalf("daily wrong: %+v", daily[0])
	}
	st, err := s.OverallStats(tx)
	if err != nil {
		t.Fatal(err)
	}
	_ = st
	_ = tx.Commit()
}
