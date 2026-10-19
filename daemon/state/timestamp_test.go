package state

import (
	"testing"
	"time"
)

// SQL compares timestamps as TEXT, so their string order must match time
// order even when trailing fraction digits are zero.
func TestTimestamp_FixedWidthSortsChronologically(t *testing.T) {
	base := time.Date(2026, 5, 15, 13, 8, 0, 0, time.UTC)
	a := timestamp(base.Add(500 * time.Millisecond)) // .5
	b := timestamp(base.Add(510 * time.Millisecond)) // .51
	if a >= b {
		t.Fatalf("want %q < %q", a, b)
	}
	if timestamp(base) >= a {
		t.Fatalf("whole second %q should sort before %q", timestamp(base), a)
	}
}

func TestParseTime_ReadsOldAndNewFormats(t *testing.T) {
	want := time.Date(2026, 5, 15, 13, 8, 0, 500_000_000, time.UTC)
	for _, s := range []string{
		timestamp(want),
		want.Format(time.RFC3339Nano), // legacy trimmed rows
		"2026-05-15T13:08:00.500Z",    // migration strftime rows
	} {
		got, err := parseTime(s)
		if err != nil {
			t.Fatalf("parseTime(%q): %v", s, err)
		}
		if !got.Equal(want) {
			t.Errorf("parseTime(%q) = %v, want %v", s, got, want)
		}
	}
}
