package scheduler

import (
    "testing"
    "time"

    "taskt110-gosched/internal/model"
)

func TestCronUsesLocalCalendarAcrossSchedulerModelAndParser(t *testing.T) {
    s, st, clk := newTestScheduler(t)
    defer st.Close()
    loc := time.FixedZone("UTC+14", 14*60*60)
    clk.Set(time.Date(2026, 6, 7, 17, 0, 0, 0, loc))
    task := &model.Task{Name: "calendar", Kind: model.KindNoop, SpecType: model.SpecCron, CronExpr: "0 9 15 * mon"}
    if err := s.ScheduleNew(task); err != nil { t.Fatal(err) }
    want := time.Date(2026, 6, 8, 9, 0, 0, 0, loc).UnixMilli()
    if task.NextRunAt != want { t.Fatalf("next_run_at=%d want %d", task.NextRunAt, want) }
}
