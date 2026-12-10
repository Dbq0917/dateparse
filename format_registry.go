package dateparse

import (
	"fmt"
	"time"
)

// formatRule is one complete registration for a date shape that cannot be
// expressed by the legacy state machine or by a Go time layout.
//
// This table is the single extension point: to support another shape, append
// one formatRule below. No dateState/timeState constant, scan switch, finalize
// switch or Parse* entry point has to be edited. The match function is a cheap,
// allocation-free skeleton test; parse only runs after match returns true and
// may reject skeleton-shaped values that are not real calendar dates.
type formatRule struct {
	name  string
	match func(string) bool
	parse func(string, *time.Location) (time.Time, error)
}

var formatRegistry = []formatRule{
	{
		name:  "iso-week-date",
		match: matchISOWeekDate,
		parse: parseISOWeekDate,
	},
	{
		name:  "ordinal-date",
		match: matchOrdinalDate,
		parse: parseOrdinalDate,
	},
}

// dispatchRegisteredFormat walks the table in order. handled=false means the
// input does not belong to a registered shape and the legacy scanner should
// run. handled=true always means the registry owns the input, including when
// parse rejects it, so malformed marker-shaped text cannot fall through and be
// guessed into a nearby date.
func dispatchRegisteredFormat(datestr string, loc *time.Location) (*time.Time, bool, error) {
	for i := range formatRegistry {
		rule := &formatRegistry[i]
		if rule.match(datestr) {
			t, err := rule.parse(datestr, loc)
			if err != nil {
				return nil, true, err
			}
			// Allocate only on the registered-shape path. Returning the value
			// directly would make its address escape on every legacy parse.
			resolved := new(time.Time)
			*resolved = t
			return resolved, true, nil
		}
	}
	return nil, false, nil
}

// ISO 8601 week date: YYYY-Www-D, weekday 1=Monday .. 7=Sunday.
func matchISOWeekDate(s string) bool {
	return len(s) >= 8 &&
		s[4] == '-' &&
		(s[5] == 'W' || s[5] == 'w') &&
		isASCIIDigit(s[0]) && isASCIIDigit(s[1]) &&
		isASCIIDigit(s[2]) && isASCIIDigit(s[3])
}

func parseISOWeekDate(s string, loc *time.Location) (time.Time, error) {
	year := readFourDigits(s, 0)

	week, weekEnd, ok := readFormatDigits(s, 6, 2)
	if !ok || week < 1 {
		return time.Time{}, formatError(s, "expected a week number in YYYY-Www-D form")
	}
	if weekEnd >= len(s) || s[weekEnd] != '-' {
		return time.Time{}, formatError(s, "expected YYYY-Www-D form with a weekday after the week")
	}

	weekday, dayEnd, ok := readFormatDigits(s, weekEnd+1, 2)
	if !ok || dayEnd != len(s) {
		return time.Time{}, formatError(s, "expected a weekday (1-7) after the week")
	}
	if weekday < 1 || weekday > 7 {
		return time.Time{}, formatError(s, fmt.Sprintf(
			"ISO weekday %d is out of range (1=Monday .. 7=Sunday)", weekday))
	}

	// ISO week 1 contains January 4th; its Monday anchors every other week.
	januaryFourth := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	jan4Weekday := int(januaryFourth.Weekday())
	if jan4Weekday == 0 {
		jan4Weekday = 7
	}
	weekOneMonday := januaryFourth.AddDate(0, 0, -(jan4Weekday - 1))
	resolved := weekOneMonday.AddDate(0, 0, 7*(week-1)+(weekday-1))

	// Re-derive ISO week/year as the authoritative existence check. Week 53
	// may legitimately spill into January (2026-W53-5 is 2027-01-01), while
	// week 54 resolves into the next ISO year and is therefore rejected.
	resolvedYear, resolvedWeek := resolved.ISOWeek()
	if resolvedYear != year || resolvedWeek != week {
		return time.Time{}, formatError(s, fmt.Sprintf(
			"ISO week %d of %d does not exist (it resolves to %04d-W%02d)",
			week, year, resolvedYear, resolvedWeek))
	}
	return dateAtMidnight(resolved, loc), nil
}

// Ordinal date: YYYY-DDD, day of year 1..365 (1..366 in leap years).
func matchOrdinalDate(s string) bool {
	return len(s) == 8 &&
		s[4] == '-' &&
		isASCIIDigit(s[0]) && isASCIIDigit(s[1]) &&
		isASCIIDigit(s[2]) && isASCIIDigit(s[3]) &&
		isASCIIDigit(s[5]) && isASCIIDigit(s[6]) && isASCIIDigit(s[7])
}

func parseOrdinalDate(s string, loc *time.Location) (time.Time, error) {
	year := readFourDigits(s, 0)
	dayOfYear := int(s[5]-'0')*100 + int(s[6]-'0')*10 + int(s[7]-'0')
	maxDay := daysInGregorianYear(year)
	if dayOfYear < 1 || dayOfYear > maxDay {
		return time.Time{}, formatError(s, fmt.Sprintf(
			"day of year %d does not exist for %d (valid range 1-%d)",
			dayOfYear, year, maxDay))
	}
	januaryFirst := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	return dateAtMidnight(januaryFirst.AddDate(0, 0, dayOfYear-1), loc), nil
}

func readFormatDigits(s string, start, maxDigits int) (value int, end int, ok bool) {
	end = start
	for end < len(s) && end-start < maxDigits && isASCIIDigit(s[end]) {
		value = value*10 + int(s[end]-'0')
		end++
		ok = true
	}
	return value, end, ok
}

func readFourDigits(s string, start int) int {
	return int(s[start]-'0')*1000 +
		int(s[start+1]-'0')*100 +
		int(s[start+2]-'0')*10 +
		int(s[start+3]-'0')
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func daysInGregorianYear(year int) int {
	if year%400 == 0 || (year%4 == 0 && year%100 != 0) {
		return 366
	}
	return 365
}

// dateAtMidnight keeps the resolved civil date and expresses it in the caller
// location. nil means UTC, matching ParseAny's handling of timezone-less layouts.
func dateAtMidnight(utcDate time.Time, loc *time.Location) time.Time {
	if loc == nil {
		return time.Date(utcDate.Year(), utcDate.Month(), utcDate.Day(), 0, 0, 0, 0, time.UTC)
	}
	return time.Date(utcDate.Year(), utcDate.Month(), utcDate.Day(), 0, 0, 0, 0, loc)
}

func formatError(raw, reason string) error {
	return fmt.Errorf("Could not find format for %q: %s", raw, reason)
}
