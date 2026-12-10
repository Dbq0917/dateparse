package dateparse

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRegisteredFormatAnchors(t *testing.T) {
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

	var week, ordinal time.Time
	for _, tc := range cases {
		got, err := ParseAny(tc.in)
		if err != nil {
			t.Fatalf("ParseAny(%q) unexpected error: %v", tc.in, err)
		}
		if got.Format("2006-01-02") != tc.want {
			t.Errorf("ParseAny(%q) = %s, want %s", tc.in, got.Format("2006-01-02"), tc.want)
		}
		if _, offset := got.Zone(); offset != 0 {
			t.Errorf("ParseAny(%q) zone offset = %d, want 0", tc.in, offset)
		}
		switch tc.in {
		case "2026-W50-3":
			week = got
		case "2026-343":
			ordinal = got
		}
	}

	if !week.Equal(ordinal) {
		t.Errorf("week marker %v and ordinal marker %v must name the same instant", week, ordinal)
	}

	got, err := ParseAny("2026-W50-3", PreferMonthFirst(false))
	if err != nil || !got.Equal(week) {
		t.Errorf("ParseAny with option = %v, %v; want %v, nil", got, err, week)
	}
}

func TestRegisteredFormatInvalid(t *testing.T) {
	invalid := []string{
		"2026-366",
		"2026-367",
		"2026-000",
		"2026-W54",
		"2026-W54-1",
		"2026-W54-3",
		"2026-W99-1",
		"2026-W53-0",
		"2026-W53-8",
		"2026-W50-9",
		"2021-W53-5",
		"2026-W5x-3",
		"2026-W50-",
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
					t.Errorf("MustParse(%q) expected panic", in)
				}
			}()
			_ = MustParse(in)
		}()
	}

	for _, in := range []string{"2026-366", "2026-W54-1"} {
		if _, err := ParseAny(in); err == nil || !strings.Contains(err.Error(), "Could not find format") {
			t.Errorf("%s error = %v, want a format error", in, err)
		}
	}
}

func TestRegisteredFormatDailyRoundTrip(t *testing.T) {
	start := time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2035, time.December, 31, 0, 0, 0, 0, time.UTC)

	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		ordinal := fmt.Sprintf("%04d-%03d", day.Year(), day.YearDay())
		isoYear, isoWeek := day.ISOWeek()
		weekday := int(day.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		week := fmt.Sprintf("%04d-W%02d-%d", isoYear, isoWeek, weekday)

		fromOrdinal, err := ParseAny(ordinal)
		if err != nil || !fromOrdinal.Equal(day) {
			t.Fatalf("ParseAny(%q) = %v, %v; want %v", ordinal, fromOrdinal, err, day)
		}
		fromWeek, err := ParseAny(week)
		if err != nil || !fromWeek.Equal(day) {
			t.Fatalf("ParseAny(%q) = %v, %v; want %v", week, fromWeek, err, day)
		}
	}
}

func TestRegisteredFormatWeekCombinations(t *testing.T) {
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
					t.Errorf("ParseAny(%q) mapped to %s (%04d-W%02d-%d)",
						in, got.Format("2006-01-02"), gotYear, gotWeek, gotWeekday)
				}
			}
		}
	}
}

func TestRegisteredFormatOrdinalYearBounds(t *testing.T) {
	for year := 1970; year <= 2035; year++ {
		leap := year%400 == 0 || (year%4 == 0 && year%100 != 0)

		got, err := ParseAny(fmt.Sprintf("%04d-365", year))
		if err != nil {
			t.Fatalf("ParseAny(%d-365) unexpected error: %v", year, err)
		}
		day := 31
		if leap {
			day = 30
		}
		if want := time.Date(year, time.December, day, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
			t.Errorf("%d-365 = %v, want %v", year, got, want)
		}

		got, err = ParseAny(fmt.Sprintf("%04d-366", year))
		if leap {
			if err != nil {
				t.Errorf("ParseAny(%d-366) should be valid in a leap year: %v", year, err)
			}
			if want := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
				t.Errorf("%d-366 = %v, want %v", year, got, want)
			}
		} else if err == nil {
			t.Errorf("ParseAny(%d-366) should fail in a common year, got %v", year, got)
		}
	}
}

func TestRegisteredFormatLocations(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skipf("timezone data unavailable: %v", err)
	}

	got, err := ParseIn("2026-W50-3", losAngeles)
	if err != nil {
		t.Fatalf("ParseIn error: %v", err)
	}
	if want := time.Date(2026, time.December, 9, 0, 0, 0, 0, losAngeles); !got.Equal(want) {
		t.Errorf("ParseIn week marker = %v, want %v", got, want)
	}

	got, err = ParseIn("2026-343", denver)
	if err != nil {
		t.Fatalf("ParseIn ordinal error: %v", err)
	}
	if want := time.Date(2026, time.December, 9, 0, 0, 0, 0, denver); !got.Equal(want) {
		t.Errorf("ParseIn ordinal = %v, want %v", got, want)
	}

	oldLocal := time.Local
	time.Local = losAngeles
	defer func() { time.Local = oldLocal }()
	got, err = ParseLocal("2026-W53-5")
	if err != nil {
		t.Fatalf("ParseLocal error: %v", err)
	}
	if want := time.Date(2027, time.January, 1, 0, 0, 0, 0, losAngeles); !got.Equal(want) {
		t.Errorf("ParseLocal boundary marker = %v, want %v", got, want)
	}
}
