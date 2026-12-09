package dateparse

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The weekly shift feed uses two markers that name the same calendar day:
// 2026-W50-3 (ISO week 50, Wednesday) and 2026-343 (day 343 of 2026),
// both of which must resolve to 2026-12-09. The year-boundary marker
// 2026-W53-5 is 2027-01-01 and must not be shifted by one day.
func TestShiftMarkersStoryAnchors(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"2026-W50-3", "2026-12-09"},
		{"2026-W50-03", "2026-12-09"},
		{"2026-w50-3", "2026-12-09"},
		{"2026-343", "2026-12-09"},
		{"2026-W53-5", "2027-01-01"},
		{"2026-W53-6", "2027-01-02"},
		{"2026-W53-7", "2027-01-03"},
		{"2024-366", "2024-12-31"},
		{"2020-W53-4", "2020-12-31"},
		{"2024-W01-1", "2024-01-01"},
		{"2026-W01-1", "2025-12-29"},
	}

	var wednesday, ordinal time.Time
	for _, tc := range cases {
		got, err := ParseAny(tc.in)
		if err != nil {
			t.Fatalf("ParseAny(%q) unexpected error: %v", tc.in, err)
		}
		if got.Format("2006-01-02") != tc.want {
			t.Errorf("ParseAny(%q) = %s, want %s", tc.in, got.Format("2006-01-02"), tc.want)
		}
		if _, offset := got.Zone(); offset != 0 {
			t.Errorf("ParseAny(%q) zone offset = %d, want 0 (UTC)", tc.in, offset)
		}
		switch tc.in {
		case "2026-W50-3":
			wednesday = got
		case "2026-343":
			ordinal = got
		}
	}

	if !wednesday.Equal(ordinal) {
		t.Errorf("2026-W50-3 (%v) and 2026-343 (%v) must name the same instant", wednesday, ordinal)
	}

	// Options accepted by the library must not change marker handling.
	withOption, err := ParseAny("2026-W50-3", PreferMonthFirst(false))
	if err != nil || !withOption.Equal(wednesday) {
		t.Errorf("ParseAny with option = %v, %v; want %v, nil", withOption, err, wednesday)
	}
}

// Markers that do not exist on the calendar must be reported as unparseable
// rather than clamped, wrapped or guessed into a nearby date.
func TestShiftMarkersInvalid(t *testing.T) {
	invalid := []string{
		"2026-366", // 2026 is a common year, day 366 does not exist
		"2026-367",
		"2026-000",
		"2026-W54",   // loose shorthand: week 54 does not exist in 2026
		"2026-W54-1", // 2026 has only 53 ISO weeks
		"2026-W54-3",
		"2026-W99-1",
		"2026-W53-0", // weekdays are 1..7
		"2026-W53-8",
		"2026-W50-9",
		"2021-W53-5", // 2021 has only 52 ISO weeks; resolves to 2022-W01
		"2026-W5x-3", // malformed week number
		"2026-W50-",  // missing weekday
		"2026-W50-3-extra",
	}

	for _, in := range invalid {
		got, err := ParseAny(in)
		if err == nil {
			t.Errorf("ParseAny(%q) expected error, got %v", in, got)
			continue
		}
		if !got.IsZero() {
			t.Errorf("ParseAny(%q) returned non-zero time %v alongside error", in, got)
		}

		if _, err := ParseStrict(in); err == nil {
			t.Errorf("ParseStrict(%q) expected error", in)
		}

		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("MustParse(%q) expected panic for invalid marker", in)
				}
			}()
			_ = MustParse(in)
		}()
	}

	// The exact narrative invalid spellings must keep the library's
	// "could not find format" error family.
	if _, err := ParseAny("2026-366"); err == nil || !strings.Contains(err.Error(), "Could not find format") {
		t.Errorf("2026-366 error = %v, want a 'Could not find format' error", err)
	}
	if _, err := ParseAny("2026-W54-1"); err == nil || !strings.Contains(err.Error(), "Could not find format") {
		t.Errorf("2026-W54-1 error = %v, want a 'Could not find format' error", err)
	}
}

// Every civil day in a wide range is encoded with both marker grammars using
// Go's own calendar as the oracle; parsing either encoding must return that
// exact UTC midnight. This exercises every valid ordinal day (including
// leap-day 366) and every ISO week, including the year-boundary weeks.
func TestShiftMarkersDailyRoundTrip(t *testing.T) {
	start := time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2035, time.December, 31, 0, 0, 0, 0, time.UTC)

	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		ordinal := fmt.Sprintf("%04d-%03d", day.Year(), day.YearDay())
		isoYear, isoWeek := day.ISOWeek()
		weekday := int(day.Weekday())
		if weekday == 0 {
			weekday = 7 // Sunday is 0 in time.Weekday, 7 in ISO 8601
		}
		weekMarker := fmt.Sprintf("%04d-W%02d-%d", isoYear, isoWeek, weekday)

		fromOrdinal, err := ParseAny(ordinal)
		if err != nil {
			t.Fatalf("ParseAny(%q) failed for %s: %v", ordinal, day.Format("2006-01-02"), err)
		}
		if !fromOrdinal.Equal(day) {
			t.Errorf("ParseAny(%q) = %v, want %v", ordinal, fromOrdinal, day)
		}

		fromWeek, err := ParseAny(weekMarker)
		if err != nil {
			t.Fatalf("ParseAny(%q) failed for %s: %v", weekMarker, day.Format("2006-01-02"), err)
		}
		if !fromWeek.Equal(day) {
			t.Errorf("ParseAny(%q) = %v, want %v", weekMarker, fromWeek, day)
		}
		if !fromOrdinal.Equal(fromWeek) {
			t.Errorf("both markers for %s disagree: ordinal=%v week=%v", day.Format("2006-01-02"), fromOrdinal, fromWeek)
		}
	}
}

// Exhaustively walk well-formed week markers. A successful parse must always
// canonicalize back to the same ISO year/week/weekday; an out-of-range week
// must be rejected. This is the guard against mapping a nonexistent week onto
// some nearby day.
func TestShiftMarkersWeekCombinations(t *testing.T) {
	for year := 1990; year <= 2035; year++ {
		for week := 1; week <= 54; week++ {
			for weekday := 1; weekday <= 7; weekday++ {
				in := fmt.Sprintf("%04d-W%02d-%d", year, week, weekday)
				got, err := ParseAny(in)
				if err != nil {
					continue
				}
				gotYear, gotWeek := got.ISOWeek()
				gotWeekday := int(got.Weekday())
				if gotWeekday == 0 {
					gotWeekday = 7
				}
				if gotYear != year || gotWeek != week || gotWeekday != weekday {
					t.Errorf("ParseAny(%q) mapped to %s which canonicalizes to %04d-W%02d-%d",
						in, got.Format("2006-01-02"), gotYear, gotWeek, gotWeekday)
				}
			}
		}
	}
}

// Day 366 exists exactly in Gregorian leap years; day 365 is always Dec 31.
func TestShiftMarkersOrdinalYearBounds(t *testing.T) {
	for year := 1970; year <= 2035; year++ {
		leap := year%400 == 0 || (year%4 == 0 && year%100 != 0)

		ts, err := ParseAny(fmt.Sprintf("%04d-365", year))
		if err != nil {
			t.Fatalf("ParseAny(%d-365) unexpected error: %v", year, err)
		}
		want365DayNumber := 31
		if leap {
			want365DayNumber = 30 // leap year has 366 days, so day 365 is Dec 30
		}
		if want := time.Date(year, time.December, want365DayNumber, 0, 0, 0, 0, time.UTC); !ts.Equal(want) {
			t.Errorf("%d-365 = %v, want %v", year, ts, want)
		}

		ts, err = ParseAny(fmt.Sprintf("%04d-366", year))
		if leap {
			if err != nil {
				t.Errorf("ParseAny(%d-366) should be valid in a leap year: %v", year, err)
			}
			if want := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC); !ts.Equal(want) {
				t.Errorf("%d-366 = %v, want %v", year, ts, want)
			}
		} else if err == nil {
			t.Errorf("ParseAny(%d-366) should fail in a common year, got %v", year, ts)
		}
	}
}

// ParseIn/ParseLocal apply the supplied location to the date-only marker,
// matching the library's existing timezone semantics for plain dates.
func TestShiftMarkersLocations(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}

	ts, err := ParseIn("2026-W50-3", losAngeles)
	if err != nil {
		t.Fatalf("ParseIn error: %v", err)
	}
	if want := time.Date(2026, time.December, 9, 0, 0, 0, 0, losAngeles); !ts.Equal(want) {
		t.Errorf("ParseIn week marker = %v, want midnight in Los Angeles (%v)", ts, want)
	}
	if got := ts.In(time.UTC).Format("2006-01-02 15:04:05"); got != "2026-12-09 08:00:00" {
		t.Errorf("ParseIn UTC instant = %s, want 2026-12-09 08:00:00", got)
	}

	ordinal, err := ParseIn("2026-343", denver)
	if err != nil {
		t.Fatalf("ParseIn ordinal error: %v", err)
	}
	if want := time.Date(2026, time.December, 9, 0, 0, 0, 0, denver); !ordinal.Equal(want) {
		t.Errorf("ParseIn ordinal = %v, want midnight in Denver (%v)", ordinal, want)
	}

	oldLocal := time.Local
	time.Local = losAngeles
	defer func() { time.Local = oldLocal }()
	local, err := ParseLocal("2026-W53-5")
	if err != nil {
		t.Fatalf("ParseLocal error: %v", err)
	}
	if want := time.Date(2027, time.January, 1, 0, 0, 0, 0, losAngeles); !local.Equal(want) {
		t.Errorf("ParseLocal boundary marker = %v, want midnight Los Angeles %v", local, want)
	}
}
