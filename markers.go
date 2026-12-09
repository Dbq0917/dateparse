package dateparse

import (
	"fmt"
	"time"
)

// The weekly shift feed carries two ISO 8601 date markers that the generic
// lexer cannot express as a Go time layout:
//
//	2026-W50-3  ISO week date: <year>-W<week>-<weekday>, where weekday is
//	            1 (Monday) through 7 (Sunday). The ISO week year can differ
//	            from the calendar year around New Year, for example
//	            2026-W53-5 is 2027-01-01.
//	2026-343    Ordinal date: <year>-<day-of-year>, 1 through 365 (or 366
//	            in a leap year).
//
// Both markers resolve to a calendar date at midnight. Marker values that do
// not exist on the calendar (2026-366, 2026-W54-1, ...) are rejected with an
// error instead of being clamped, wrapped or guessed into a nearby day.

// isShiftDateMarkerShape is an allocation-free pre-filter for the fixed
// skeletons of the two feed markers. It deliberately accepts a slightly
// wider skeleton than the final parser so that malformed-but-marker-shaped
// input reaches the strict validator and gets an explicit error.
func isShiftDateMarkerShape(s string) bool {
	if len(s) < 8 {
		return false
	}
	if s[4] != '-' || !isASCIIDigit(s[0]) || !isASCIIDigit(s[1]) || !isASCIIDigit(s[2]) || !isASCIIDigit(s[3]) {
		return false
	}
	switch {
	case len(s) == 8 && isASCIIDigit(s[5]) && isASCIIDigit(s[6]) && isASCIIDigit(s[7]):
		// YYYY-DDD ordinal marker.
		return true
	case s[5] == 'W' || s[5] == 'w':
		// YYYY-Www-D ISO week marker (weekday may be omitted in loose input).
		return true
	default:
		return false
	}
}

// parseShiftDateMarker converts a string that passed
// isShiftDateMarkerShape. When handled is false the string is not one of the
// two markers and the caller must run the generic lexer. When handled is
// true and err is non-nil the input looked like a marker but is not a real
// calendar date, and the caller must return that error.
func parseShiftDateMarker(s string, loc *time.Location) (t time.Time, handled bool, err error) {
	year := int(s[0]-'0')*1000 + int(s[1]-'0')*100 + int(s[2]-'0')*10 + int(s[3]-'0')
	if s[5] == 'W' || s[5] == 'w' {
		t, err = parseISOWeekMarker(s, year, loc)
		return t, true, err
	}
	t, err = parseOrdinalMarker(s, year, loc)
	return t, true, err
}

func parseOrdinalMarker(s string, year int, loc *time.Location) (time.Time, error) {
	dayOfYear := int(s[5]-'0')*100 + int(s[6]-'0')*10 + int(s[7]-'0')
	maxDayOfYear := daysInGregorianYear(year)
	if dayOfYear < 1 || dayOfYear > maxDayOfYear {
		return time.Time{}, invalidMarkerError(s, fmt.Sprintf("day of year %d does not exist for %d (valid range 1-%d)", dayOfYear, year, maxDayOfYear))
	}
	januaryFirst := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	date := januaryFirst.AddDate(0, 0, dayOfYear-1)
	return markerInLocation(date, loc), nil
}

func parseISOWeekMarker(s string, year int, loc *time.Location) (time.Time, error) {
	week, weekEnd, ok := readMarkerNumber(s, 6, 2)
	if !ok || week < 1 {
		return time.Time{}, invalidMarkerError(s, "expected a week number in YYYY-Www-D form")
	}
	if weekEnd >= len(s) || s[weekEnd] != '-' {
		return time.Time{}, invalidMarkerError(s, "expected YYYY-Www-D form with a weekday after the week")
	}
	weekday, dayEnd, ok := readMarkerNumber(s, weekEnd+1, 2)
	if !ok || dayEnd != len(s) {
		return time.Time{}, invalidMarkerError(s, "expected a weekday (1-7) after the week")
	}
	if weekday < 1 || weekday > 7 {
		return time.Time{}, invalidMarkerError(s, fmt.Sprintf("ISO weekday %d is out of range (1=Monday .. 7=Sunday)", weekday))
	}

	// ISO week 1 of a year is the week containing January 4th. Its Monday
	// is the anchor for every other week of that ISO year.
	januaryFourth := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	jan4Weekday := int(januaryFourth.Weekday()) // Sunday is 0 in time.Weekday.
	if jan4Weekday == 0 {
		jan4Weekday = 7
	}
	weekOneMonday := januaryFourth.AddDate(0, 0, -(jan4Weekday - 1))
	resolved := weekOneMonday.AddDate(0, 0, 7*(week-1)+(weekday-1))

	// Re-derive the ISO week of the resolved day. This is the authoritative
	// existence check: e.g. 2026-W54-1 lands in ISO year 2027 week 1 and is
	// therefore not a week of 2026, while 2026-W53-5 resolves to 2027-01-01
	// and still belongs to ISO week 2026-W53.
	resolvedISOYear, resolvedISOWeek := resolved.ISOWeek()
	if resolvedISOYear != year || resolvedISOWeek != week {
		return time.Time{}, invalidMarkerError(s, fmt.Sprintf("ISO week %d of %d does not exist (it resolves to %04d-W%02d)", week, year, resolvedISOYear, resolvedISOWeek))
	}
	return markerInLocation(resolved, loc), nil
}

// readMarkerNumber reads up to maxDigits ASCII digits starting at start and
// returns the value, the index immediately after the digits and whether at
// least one digit was consumed.
func readMarkerNumber(s string, start, maxDigits int) (value int, end int, ok bool) {
	end = start
	for end < len(s) && end-start < maxDigits && isASCIIDigit(s[end]) {
		value = value*10 + int(s[end]-'0')
		end++
		ok = true
	}
	return value, end, ok
}

func daysInGregorianYear(year int) int {
	if year%400 == 0 || (year%4 == 0 && year%100 != 0) {
		return 366
	}
	return 365
}

// markerInLocation keeps the resolved civil calendar date and expresses it in
// the caller's location. ParseAny passes nil and gets UTC, matching the
// library's handling of timezone-less date layouts; ParseIn/ParseLocal pass
// their location and match time.ParseInLocation semantics.
func markerInLocation(utcDate time.Time, loc *time.Location) time.Time {
	if loc == nil {
		return time.Date(utcDate.Year(), utcDate.Month(), utcDate.Day(), 0, 0, 0, 0, time.UTC)
	}
	return time.Date(utcDate.Year(), utcDate.Month(), utcDate.Day(), 0, 0, 0, 0, loc)
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func invalidMarkerError(s string, reason string) error {
	return fmt.Errorf("Could not find format for %q: %s", s, reason)
}
