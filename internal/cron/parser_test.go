package cron

import (
	"testing"
	"time"
)

func mustParse(t *testing.T, expr string) *Schedule {
	t.Helper()
	s, err := Parse(expr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", expr, err)
	}
	return s
}

func TestParseFieldErrors(t *testing.T) {
	cases := []string{
		"* * * *",     // too few
		"* * * * * *", // too many
		"99 * * * *",  // minute out of range
		"* 99 * * *",  // hour out of range
		"* * 0 * *",   // dom out of range
		"* * * 13 *",  // month out of range
		"* * * * 7",   // dow out of range
		"a * * * *",   // non-numeric
	}
	for _, c := range cases {
		if _, err := Parse(c); err == nil {
			t.Errorf("Parse(%q) expected error, got nil", c)
		}
	}
}

func TestEveryMinute(t *testing.T) {
	s := mustParse(t, "* * * * *")
	base := time.Date(2026, 3, 1, 10, 0, 30, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 10, 1, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

func TestSpecificTime(t *testing.T) {
	// At 14:30 every day.
	s := mustParse(t, "30 14 * * *")
	base := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 14, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

func TestStepAndList(t *testing.T) {
	// Every 15 minutes, on hours 9 and 17.
	s := mustParse(t, "*/15 9,17 * * *")
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 9, 15, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

func TestDayOfWeekName(t *testing.T) {
	// Mondays at midnight.
	s := mustParse(t, "0 0 * * MON")
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) // Sunday
	got := s.Next(base)
	want := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC) // Monday
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

func TestAdvanceMonth(t *testing.T) {
	// First day of month at 00:00.
	s := mustParse(t, "0 0 1 * *")
	base := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

func TestRange(t *testing.T) {
	// Minutes 5 through 9.
	s := mustParse(t, "5-9 * * * *")
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 0, 5, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

// TestDomAndDowBothRestrictedIsOR locks in the Vixie cron rule that when both
// the day-of-month and day-of-week fields are restricted (neither is "*"), a
// day matches if EITHER holds. The previous implementation required both,
// silently skipping days that satisfied only one condition.
func TestDomAndDowBothRestrictedIsOR(t *testing.T) {
	// "0 0 13 * 5" = midnight on the 13th OR on Fridays. 2026-03-06 is a
	// Friday (matches dow, not dom); the next match must be that Friday, not
	// the 13th, proving the OR branch fires on a dow-only match.
	s := mustParse(t, "0 0 13 * 5")
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) // Sunday
	got := s.Next(base)
	want := time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC) // Friday
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v (OR of dom/dow broken)", got, want)
	}

	// And a dom-only match within the same expression: 2026-03-13 is a Friday,
	// so from 2026-03-07 the next hit is the 13th via the dom branch.
	base2 := time.Date(2026, 3, 7, 0, 0, 0, 0, time.UTC)
	got2 := s.Next(base2)
	want2 := time.Date(2026, 3, 13, 0, 0, 0, 0, time.UTC)
	if !got2.Equal(want2) {
		t.Fatalf("Next=%v want %v (dom branch of OR broken)", got2, want2)
	}
}

// TestOneDayFieldStarDegeneratesToRestricted locks in the rule that when at
// least one day field is "*", the unrestricted field must not filter: a "*"
// matches every day. So "0 0 15 * *" fires only on the 15th (not every day),
// and "0 0 * * 5" fires only on Fridays. The previous implementation treated
// "*" as "match nothing" and returned zero-time for both.
func TestOneDayFieldStarDegeneratesToRestricted(t *testing.T) {
	// dom=15, dow=*  -> only the 15th matches.
	s := mustParse(t, "0 0 15 * *")
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) // Sunday
	got := s.Next(base)
	want := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("dom=15 dow=*: Next=%v want %v", got, want)
	}

	// dom=*, dow=Friday -> only Fridays match.
	s2 := mustParse(t, "0 0 * * 5")
	base2 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) // Sunday
	got2 := s2.Next(base2)
	want2 := time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC) // Friday
	if !got2.Equal(want2) {
		t.Fatalf("dom=* dow=Fri: Next=%v want %v", got2, want2)
	}
}

// TestAllStarEveryMinuteMatchesEveryDay confirms the regression that "* * * *
// *" (both day fields "*") never returned zero-time because the old code
// skipped every day when either field was unrestricted.
func TestAllStarEveryMinuteMatchesEveryDay(t *testing.T) {
	s := mustParse(t, "* * * * *")
	base := time.Date(2026, 3, 1, 10, 0, 30, 0, time.UTC)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 10, 1, 0, 0, time.UTC)
	if got.IsZero() || !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
}

// TestNextPreservesLocation ensures the returned time lives in the same
// calendar zone as the input, so callers anchoring to a fixed business zone
// get results anchored to that same zone (no implicit UTC/server-local swap).
func TestNextPreservesLocation(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skipf("Asia/Shanghai not available: %v", err)
	}
	s := mustParse(t, "30 9 * * *")
	base := time.Date(2026, 3, 1, 8, 0, 0, 0, loc)
	got := s.Next(base)
	want := time.Date(2026, 3, 1, 9, 30, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("Next=%v want %v", got, want)
	}
	if got.Location() != loc {
		t.Fatalf("Next location=%v want %v", got.Location(), loc)
	}
}
