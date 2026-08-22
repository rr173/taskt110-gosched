package model

import (
	"testing"
	"time"
)

func TestValidateCron(t *testing.T) {
	tk := &Task{Name: "t", Kind: KindNoop, SpecType: SpecCron, CronExpr: "0 0 * * *"}
	if err := tk.Validate(); err != nil {
		t.Fatalf("valid cron rejected: %v", err)
	}
	bad := &Task{Name: "t", Kind: KindNoop, SpecType: SpecCron, CronExpr: "99 0 * * *"}
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid cron expr accepted")
	}
}

func TestValidateDelayed(t *testing.T) {
	bad := &Task{Name: "t", Kind: KindNoop, SpecType: SpecDelayed, DelaySeconds: 0}
	if err := bad.Validate(); err == nil {
		t.Fatal("delayed with zero delay accepted")
	}
	good := &Task{Name: "t", Kind: KindNoop, SpecType: SpecDelayed, DelaySeconds: 30}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid delayed rejected: %v", err)
	}
}

func TestValidateKindAndName(t *testing.T) {
	if err := (&Task{Kind: KindNoop, SpecType: SpecOnce}).Validate(); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := (&Task{Name: "t", Kind: "bogus", SpecType: SpecOnce}).Validate(); err == nil {
		t.Fatal("bogus kind accepted")
	}
}

func TestStatusDerived(t *testing.T) {
	disabled := &Task{Enabled: false}
	if disabled.Status() != "disabled" {
		t.Fatalf("got %s", disabled.Status())
	}
	paused := &Task{Enabled: true, Paused: true}
	if paused.Status() != "paused" {
		t.Fatalf("got %s", paused.Status())
	}
	active := &Task{Enabled: true}
	if active.Status() != "active" {
		t.Fatalf("got %s", active.Status())
	}
}

func TestIsDue(t *testing.T) {
	now := time.Now().UnixMilli()
	due := &Task{Enabled: true, NextRunAt: now - 1000}
	if !due.IsDue(now) {
		t.Fatal("expected due")
	}
	future := &Task{Enabled: true, NextRunAt: now + 1000}
	if future.IsDue(now) {
		t.Fatal("future should not be due")
	}
	paused := &Task{Enabled: true, Paused: true, NextRunAt: now - 1000}
	if paused.IsDue(now) {
		t.Fatal("paused should not be due")
	}
}

func TestComputeNextCron(t *testing.T) {
	tk := &Task{SpecType: SpecCron, CronExpr: "0 12 * * *"}
	from := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	next, err := tk.ComputeNextCron(from)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v", next)
	}
}

// TestComputeNextCronIgnoresServerLocalZone locks in the business-calendar fix:
// the same `from` instant, expressed in different zones, must yield the next
// fire instant anchored to the single engine zone — not to the server's local
// time, which the previous implementation consulted via time.Local/TZ.
func TestComputeNextCronIgnoresServerLocalZone(t *testing.T) {
	// "0 12 * * *" at midnight-UTC engine zone -> next fire is 12:00 UTC the
	// same day. Express `from` in two different zones; the result must be
	// identical and equal to the UTC-calendar fire, proving the server's TZ
	// (reflected in the `from` location here) does not change which day matches.
	tk := &Task{SpecType: SpecCron, CronExpr: "0 12 * * *"}
	utcFrom := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	est, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("America/New_York not available: %v", err)
	}
	estFrom := utcFrom.In(est)

	nextUTC, err := tk.ComputeNextCron(utcFrom)
	if err != nil {
		t.Fatal(err)
	}
	nextEST, err := tk.ComputeNextCron(estFrom)
	if err != nil {
		t.Fatal(err)
	}
	if !nextUTC.Equal(nextEST) {
		t.Fatalf("zone-dependent result: utc=%v est=%v", nextUTC, nextEST)
	}
	want := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	if !nextUTC.Equal(want) {
		t.Fatalf("got %v want %v", nextUTC, want)
	}
}

// TestComputeNextCronDayCombination reproduces the headline bug: with both the
// monthly-date and weekday conditions set, a local date that satisfies only one
// of them must still fire (OR), not be skipped. The previous code required both.
func TestComputeNextCronDayCombination(t *testing.T) {
	// "0 0 13 * 5" at the engine (UTC) calendar: midnight on the 13th OR on
	// Fridays. From 2026-03-01 (Sunday), the next match is Friday 2026-03-06.
	tk := &Task{SpecType: SpecCron, CronExpr: "0 0 13 * 5"}
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	next, err := tk.ComputeNextCron(from)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC) // Friday (dow-only match)
	if !next.Equal(want) {
		t.Fatalf("got %v want %v (combined day fields not OR'd)", next, want)
	}
}

func TestTagsCSV(t *testing.T) {
	if got := TagsCSV([]string{"  b ", "a", "", "a"}); got != "b,a" {
		t.Fatalf("got %q", got)
	}
}
