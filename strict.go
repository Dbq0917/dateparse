package dateparse

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TrailingDataError is returned when a date/time value contains content after
// the complete date-time expression: a channel order number, a parenthesized
// note such as "(预估)", a free-text remark, or any other appended fragment.
// The parser never silently accepts a prefix of such a value.
type TrailingDataError struct {
	// Input is the full original date field value.
	Input string
	// Offset is the byte offset where the unaccounted trailing content starts.
	Offset int
	// Fragment is the offending trailing fragment (possibly truncated).
	Fragment string
}

func (e *TrailingDataError) Error() string {
	if e.Fragment == "" {
		return fmt.Sprintf("dateparse: unexpected trailing content after complete date/time in %q at byte offset %d", e.Input, e.Offset)
	}
	return fmt.Sprintf("dateparse: trailing garbage %q after complete date/time in %q (byte offset %d)", e.Fragment, e.Input, e.Offset)
}

// checkCompleteDate enforces that s is exactly one complete date-time
// expression in one of the formats supported by this package.  The format
// detector rewrites recognized fields into a Go layout and leaves every other
// byte as literal layout text, which lets appended junk self-match; this
// independent whole-string check closes that hole.  It is a single linear
// scan and allocates nothing on the accepted path.
func checkCompleteDate(s string) error {
	sc := strictScanner{s: s}
	if !sc.parseWhole() {
		off := sc.pos
		frag := s[off:]
		if len(frag) > 40 {
			frag = frag[:40] + "..."
		}
		return &TrailingDataError{Input: s, Offset: off, Fragment: frag}
	}
	return nil
}

type strictScanner struct {
	s   string
	pos int
}

func (sc *strictScanner) parseWhole() bool {
	if sc.pos >= len(sc.s) || !sc.parseExpression() {
		return false
	}
	for sc.pos < len(sc.s) {
		r, size := utf8.DecodeRuneInString(sc.s[sc.pos:])
		if !unicode.IsSpace(r) {
			return false
		}
		sc.pos += size
	}
	return true
}

func (sc *strictScanner) peek() byte {
	if sc.pos >= len(sc.s) {
		return 0
	}
	return sc.s[sc.pos]
}

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// parseInts consumes an ASCII digit run of length within [min,max]
// (max == 0 means unbounded).  On failure the position is restored.
func (sc *strictScanner) parseInts(min, max int) (int, bool) {
	start := sc.pos
	for sc.pos < len(sc.s) && isDigitByte(sc.s[sc.pos]) {
		sc.pos++
	}
	n := sc.pos - start
	if n < min || (max > 0 && n > max) {
		sc.pos = start
		return 0, false
	}
	return n, true
}

func (sc *strictScanner) parseLetters() (string, bool) {
	start := sc.pos
	for sc.pos < len(sc.s) && isASCIILetter(sc.s[sc.pos]) {
		sc.pos++
	}
	if sc.pos == start {
		return "", false
	}
	return sc.s[start:sc.pos], true
}

func (sc *strictScanner) skipSpaces() {
	for sc.pos < len(sc.s) && sc.s[sc.pos] == ' ' {
		sc.pos++
	}
}

func (sc *strictScanner) skipASCIIWS() {
	for sc.pos < len(sc.s) {
		switch sc.s[sc.pos] {
		case ' ', '\t', '\r', '\n', '\v', '\f':
			sc.pos++
		default:
			return
		}
	}
}

func (sc *strictScanner) consumeLiteral(want string) bool {
	if sc.pos+len(want) > len(sc.s) || sc.s[sc.pos:sc.pos+len(want)] != want {
		return false
	}
	sc.pos += len(want)
	return true
}

func (sc *strictScanner) hasLiteral(want string) bool {
	return sc.pos+len(want) <= len(sc.s) && sc.s[sc.pos:sc.pos+len(want)] == want
}

// looksLikeTime reports whether a HH:MM sequence starts at the current pos
// without consuming anything.
func (sc *strictScanner) looksLikeTime() bool {
	save := sc.pos
	_, ok := sc.parseInts(1, 2)
	ok = ok && sc.peek() == ':'
	sc.pos = save
	return ok
}

func (sc *strictScanner) parseExpression() bool {
	switch {
	case isDigitByte(sc.peek()):
		return sc.parseNumericExpression()
	case isASCIILetter(sc.peek()):
		return sc.parseAlphaExpression()
	default:
		return false
	}
}

// parseNumericExpression handles compact timestamps, numeric-separated dates,
// digit-first "D Mon YYYY" dates, the Chinese yyyy年mm月dd日 form and
// dd/Mon/yyyy nginx-style dates.
func (sc *strictScanner) parseNumericExpression() bool {
	digitStart := sc.pos
	firstLen, ok := sc.parseInts(1, 20)
	if !ok {
		return false
	}

	if sc.pos == len(sc.s) {
		switch firstLen {
		case 4, 8, 10, 13, 14, 16, 19:
			return true
		}
		return false
	}

	switch b := sc.peek(); {
	case b == '-', b == '/', b == '.', b == ':':
		sep := b
		sc.pos++
		if isASCIILetter(sc.peek()) {
			if firstLen == 4 {
				return sc.parseYearMonAlphaDay(sep)
			}
			return sc.parseDMAlphaYear(firstLen, sep)
		}
		return sc.parseNumericTripleDate(firstLen, sep)
	case b == ' ', b == '\t':
		if firstLen == 6 { // "171113 14:14:20"
			sc.skipASCIIWS()
			return sc.parseTimeThenExtras()
		}
		if firstLen <= 2 { // "7 Oct 1970", "07 Feb 2004, 09:07"
			afterDay := sc.pos
			sc.skipASCIIWS()
			hasMonth := isASCIILetter(sc.peek())
			sc.pos = afterDay
			if hasMonth {
				sc.pos = digitStart
				return sc.parseDMonYBody()
			}
		}
		return false
	default:
		if sc.hasLiteral("年") {
			return sc.parseChineseDate(firstLen)
		}
		return false
	}
}

func (sc *strictScanner) parseChineseDate(yearLen int) bool {
	if yearLen != 4 || !sc.consumeLiteral("年") {
		return false
	}
	if _, ok := sc.parseInts(1, 2); !ok || !sc.consumeLiteral("月") {
		return false
	}
	if _, ok := sc.parseInts(1, 2); !ok || !sc.consumeLiteral("日") {
		return false
	}
	sc.skipASCIIWS()
	if sc.pos < len(sc.s) {
		if isDigitByte(sc.peek()) {
			return sc.parseTimeThenExtras()
		}
		return sc.parseZoneThenExtras()
	}
	return true
}

// parseNumericTripleDate parses N sep N [sep N]. A 4-digit first field is a
// year (yyyy-mm-dd / yyyy/mm/dd / yyyy.mm.dd / yyyy:mm:dd, plus yyyy-mm);
// otherwise it is a month/day-first date ending in a 2-4 digit year.
func (sc *strictScanner) parseNumericTripleDate(firstLen int, sep byte) bool {
	if _, ok := sc.parseInts(1, 2); !ok { // second field
		return false
	}

	if sc.peek() != sep {
		if firstLen == 4 { // year-month only: "2014-04", "2014.05"
			save := sc.pos
			sc.skipASCIIWS()
			if sc.pos == len(sc.s) {
				return true
			}
			sc.pos = save
		}
		return false
	}
	sc.pos++ // consume second separator

	thirdLen, ok := sc.parseInts(1, 4)
	if !ok {
		return false
	}
	if firstLen == 4 {
		if thirdLen > 2 { // day must be 1-2 digits
			return false
		}
	} else if thirdLen < 2 { // trailing year must be 2-4 digits
		return false
	}
	return sc.parseDateTail()
}

// parseYearMonAlphaDay parses "2013-Feb-03" (year-first with alpha month).
func (sc *strictScanner) parseYearMonAlphaDay(sep byte) bool {
	if _, ok := sc.parseMonthWord(); !ok {
		return false
	}
	switch sc.peek() {
	case sep, ' ', '\t', '-', '/':
		sc.pos++
		sc.skipSpaces()
	default:
		return false
	}
	if _, ok := sc.parseInts(1, 2); !ok { // day
		return false
	}
	sc.consumeOrdinalSuffix()
	return sc.parseDateTail()
}

// parseDMAlphaYear parses "06/May/2008", "28-Feb-02" and the colon-attached
// nginx variant "06/May/2008:08:11:17 -0700".
func (sc *strictScanner) parseDMAlphaYear(dayLen int, sep byte) bool {
	if dayLen > 2 {
		return false
	}
	if _, ok := sc.parseMonthWord(); !ok {
		return false
	}
	switch sc.peek() {
	case sep, ' ', '\t', '-', '/':
		sc.pos++
		sc.skipSpaces()
	default:
		return false
	}
	if _, ok := sc.parseInts(2, 4); !ok { // year
		return false
	}
	if sc.peek() == ':' { // nginx attaches time with a colon
		sc.pos++
		return sc.parseTimeThenExtras()
	}
	return sc.parseDateTail()
}

// parseDMonYBody parses "D Mon YYYY [, time ...]" with sc.pos at the first
// digit of the day.
func (sc *strictScanner) parseDMonYBody() bool {
	if _, ok := sc.parseInts(1, 2); !ok { // day
		return false
	}
	sc.consumeOrdinalSuffix()
	sc.skipASCIIWS()
	if sc.peek() == '-' || sc.peek() == '/' {
		sc.pos++
		sc.skipSpaces()
	}
	if _, ok := sc.parseMonthWord(); !ok {
		return false
	}
	sc.skipASCIIWS()
	if sc.peek() == '-' || sc.peek() == '/' {
		sc.pos++
		sc.skipSpaces()
	}
	if _, ok := sc.parseInts(2, 4); !ok { // year
		return false
	}
	return sc.parseDateTail()
}

// parseAlphaExpression handles month-first dates and weekday-prefixed dates.
// A leading weekday (Mon, Monday, ...) is a redundant prefix and is peeled
// off, mirroring the scanner's own restart behavior.
func (sc *strictScanner) parseAlphaExpression() bool {
	word, ok := sc.parseLetters()
	if !ok {
		return false
	}
	lower := toLowerASCII(word)
	if isWeekdayName(lower) {
		if sc.peek() == ',' {
			sc.pos++
		}
		sc.skipASCIIWS()
		if sc.pos >= len(sc.s) {
			return false
		}
		return sc.parseWeekdayBody()
	}
	if isMonthName(lower) {
		return sc.parseMonthFirstBody()
	}
	return false
}

// parseWeekdayBody parses the body after a peeled weekday:
// "DD Mon YYYY ..." or "Mon DD [time ...] [year]".
func (sc *strictScanner) parseWeekdayBody() bool {
	if isDigitByte(sc.peek()) {
		return sc.parseDMonYBody()
	}
	if isASCIILetter(sc.peek()) {
		if _, ok := sc.parseMonthWord(); !ok {
			return false
		}
		return sc.parseDayThenTail()
	}
	return false
}

// parseMonthFirstBody parses "Month D[,] ['YY|YYYY] [at] [time] [zone...]".
// The leading month word has already been consumed.
func (sc *strictScanner) parseMonthFirstBody() bool {
	if sc.peek() == '.' { // "Oct." / "Sept."
		sc.pos++
	}
	return sc.parseDayThenTail()
}

// parseDayThenTail parses the day and everything after a month word.  It
// supports both "Month D, YYYY time" and the ANSIC ordering
// "Month D HH:MM:SS YYYY".
func (sc *strictScanner) parseDayThenTail() bool {
	sc.skipASCIIWS()
	if _, ok := sc.parseInts(1, 2); !ok { // day
		return false
	}
	sc.consumeOrdinalSuffix()
	if sc.peek() == ',' { // comma after day: "May 8, 2009"
		sc.pos++
	}
	sc.skipASCIIWS()

	if sc.looksLikeTime() { // "Jan  2 15:04:05 2006"
		if !sc.parseTimeThenExtras() {
			return false
		}
		return sc.parseOptionalTrailingYear()
	}

	if sc.peek() == '\'' { // '70 two-digit year
		sc.pos++
		if _, ok := sc.parseInts(2, 2); !ok {
			return false
		}
	} else if _, ok := sc.parseInts(2, 4); !ok { // year
		return false
	}

	if sc.peek() == ',' { // comma before time: "May 05, 2015, 05:05:07"
		sc.pos++
		sc.skipASCIIWS()
	} else {
		sc.skipASCIIWS()
	}

	if isASCIILetter(sc.peek()) { // optional "at"/"AT"
		save := sc.pos
		if w, ok := sc.parseLetters(); ok && toLowerASCII(w) == "at" {
			sc.skipASCIIWS()
		} else {
			sc.pos = save
		}
	}

	if sc.looksLikeTime() {
		if !sc.parseTimeThenExtras() {
			return false
		}
		return sc.parseOptionalTrailingYear()
	}
	return sc.parseDateTail()
}

// parseDateTail parses the remainder after a date whose year is consumed.
func (sc *strictScanner) parseDateTail() bool {
	switch b := sc.peek(); {
	case b == 'T': // ISO separator
		sc.pos++
		return sc.parseTimeThenExtras()
	case b == ',': // "07 Feb 2004, 09:07"
		sc.pos++
		sc.skipASCIIWS()
		if sc.pos == len(sc.s) {
			return false // a dangling comma is trailing garbage, not a separator
		}
		return sc.dispatchAfterSeparator()
	case b == '+' || b == '-': // directly attached offset: 2020-07-20+08:00
		return sc.parseOffsetThenExtras()
	case b == ' ' || b == '\t' || b == '\r' || b == '\n':
		sc.skipASCIIWS()
		return sc.dispatchAfterSeparator()
	default:
		// No recognized separator: the expression ends here and parseWhole
		// decides whether unconsumed bytes remain.
		return true
	}
}

func (sc *strictScanner) dispatchAfterSeparator() bool {
	if sc.pos == len(sc.s) {
		return true
	}
	switch b := sc.peek(); {
	case isDigitByte(b):
		return sc.parseTimeThenExtras()
	case b == '+' || b == '-':
		return sc.parseOffsetThenExtras()
	case b == 'Z' || isASCIILetter(b):
		return sc.parseZoneThenExtras()
	default:
		return false
	}
}

func (sc *strictScanner) parseOptionalTrailingYear() bool {
	sc.skipASCIIWS()
	if sc.pos < len(sc.s) && isDigitByte(sc.peek()) {
		save := sc.pos
		if _, ok := sc.parseInts(4, 4); ok {
			return true
		}
		sc.pos = save
	}
	return true
}

// parseTime parses HH:MM[:SS[.fraction|,fraction|:mmm]] plus an optional
// AM/PM marker and the following zone/offset sequence.
func (sc *strictScanner) parseTime() bool {
	if _, ok := sc.parseInts(1, 2); !ok { // hour
		return false
	}
	if sc.peek() != ':' {
		return false
	}
	sc.pos++
	if _, ok := sc.parseInts(1, 2); !ok { // minute
		return false
	}

	if sc.peek() == ':' { // optional seconds
		save := sc.pos
		sc.pos++
		if _, ok := sc.parseInts(1, 2); ok {
			if sc.peek() == '.' || sc.peek() == ',' { // fractional seconds
				sc.pos++
				if _, ok := sc.parseInts(1, 9); !ok {
					return false
				}
			}
			if sc.peek() == ':' { // weird colon millis: 18:31:59:257
				sc.pos++
				if _, ok := sc.parseInts(1, 9); !ok {
					return false
				}
			}
		} else {
			sc.pos = save
		}
	}

	// Optional AM/PM, attached ("10:09am") or separated ("04:08 PM").
	save := sc.pos
	sc.skipSpaces()
	if w, ok := sc.parseLetters(); ok && isAMPM(w) {
		// marker consumed
	} else {
		sc.pos = save
	}

	return sc.parseZoneSequence()
}

func (sc *strictScanner) parseTimeThenExtras() bool {
	if !sc.parseTime() {
		return false
	}
	return sc.parseExtraSuffixes()
}

func (sc *strictScanner) parseOffsetThenExtras() bool {
	if !sc.parseOffset() {
		return false
	}
	if !sc.parseZoneSequence() {
		return false
	}
	return sc.parseExtraSuffixes()
}

func (sc *strictScanner) parseZoneThenExtras() bool {
	if !sc.parseZoneSequence() {
		return false
	}
	return sc.parseExtraSuffixes()
}

// parseZoneSequence consumes Z, numeric offsets, known alpha zone
// abbreviations and alpha-zone+offset combinations such as GMT+0100.
// An unknown bare alphabetic tail stops the scan without consuming it so the
// caller's end-of-input check rejects it as garbage.
func (sc *strictScanner) parseZoneSequence() bool {
	for {
		sc.skipASCIIWS()
		switch b := sc.peek(); {
		case b == 0:
			return true
		case b == 'Z':
			sc.pos++
		case b == '+' || b == '-':
			if !sc.parseOffset() {
				return false
			}
		case isASCIILetter(b):
			save := sc.pos
			w, ok := sc.parseLetters()
			if !ok {
				return false
			}
			if sc.peek() == '+' || sc.peek() == '-' {
				// "UTC-05"/"GMT+0100" are zone+offset; an arbitrary word
				// followed by "-digits" (e.g. an order id "ORDER-9981") is
				// trailing garbage and must not be absorbed as a zone offset.
				if !isKnownZone(toLowerASCII(w)) {
					sc.pos = save
					return true
				}
				if !sc.parseOffset() {
					return false
				}
				continue
			}
			if isKnownZone(toLowerASCII(w)) {
				continue
			}
			sc.pos = save
			return true
		default:
			return true
		}
	}
}

// parseOffset parses ±HH, ±HHMM or ±HH:MM at the current position.
func (sc *strictScanner) parseOffset() bool {
	if b := sc.peek(); b != '+' && b != '-' {
		return false
	}
	sc.pos++
	n, ok := sc.parseInts(2, 4)
	if !ok || n == 3 {
		return false
	}
	if sc.peek() == ':' {
		sc.pos++
		if _, ok := sc.parseInts(2, 2); !ok {
			return false
		}
	}
	return true
}

// parseExtraSuffixes consumes historically tolerated trailing constructs:
// duplicate offsets ("+0300 +03"), Go monotonic readings ("m=+0.000000001")
// and parenthesized zone comments ("(CEST)", "(GMT Daylight Time)").
func (sc *strictScanner) parseExtraSuffixes() bool {
	for {
		sc.skipASCIIWS()
		switch b := sc.peek(); {
		case b == 0:
			return true
		case b == '+' || b == '-':
			save := sc.pos
			if sc.parseOffset() {
				continue
			}
			sc.pos = save
			return true
		case b == 'm':
			save := sc.pos
			if sc.consumeMonotonic() {
				continue
			}
			sc.pos = save
			return true
		case b == '(':
			save := sc.pos
			if sc.parseParenComment() {
				continue
			}
			sc.pos = save
			return true
		default:
			return true
		}
	}
}

func (sc *strictScanner) consumeMonotonic() bool {
	if !sc.consumeLiteral("m=") {
		return false
	}
	if sc.peek() != '+' && sc.peek() != '-' {
		return false
	}
	sc.pos++
	if _, ok := sc.parseInts(1, 20); !ok {
		return false
	}
	if sc.peek() == '.' {
		sc.pos++
		if _, ok := sc.parseInts(1, 20); !ok {
			return false
		}
	}
	return true
}

// parseParenComment parses one balanced parenthesized comment restricted to
// the character set used by real timezone comments.  Non-ASCII notes such as
// "(预估)" fail the content check and are left for the end-of-input check.
func (sc *strictScanner) parseParenComment() bool {
	if sc.peek() != '(' {
		return false
	}
	start := sc.pos
	sc.pos++
	depth := 1
	contentStart := sc.pos
	for sc.pos < len(sc.s) {
		b := sc.s[sc.pos]
		switch {
		case b == '(':
			depth++
		case b == ')':
			depth--
			if depth == 0 {
				content := sc.s[contentStart:sc.pos]
				sc.pos++
				if !isZoneCommentContent(content) {
					sc.pos = start
					return false
				}
				return true
			}
		case !isZoneCommentByte(b):
			sc.pos = start
			return false
		}
		sc.pos++
	}
	sc.pos = start
	return false
}

func isZoneCommentByte(b byte) bool {
	return isASCIILetter(b) || isDigitByte(b) || b == ' ' || b == '-' || b == '+' || b == ':' || b == '.' || b == '_'
}

func isZoneCommentContent(content string) bool {
	for i := 0; i < len(content); i++ {
		if isASCIILetter(content[i]) {
			trimmed := strings.TrimSpace(content)
			if strings.ContainsAny(trimmed, " \t") {
				return true // multi-word timezone display name
			}
			for j := 0; j+2 < len(trimmed); j++ {
				if (trimmed[j] == '+' || trimmed[j] == '-') && isDigitByte(trimmed[j+1]) && isDigitByte(trimmed[j+2]) {
					return true // comment carrying an offset, e.g. GMT+08:00
				}
			}
			return isKnownZone(toLowerASCII(trimmed))
		}
	}
	return false
}

func (sc *strictScanner) consumeOrdinalSuffix() {
	save := sc.pos
	w, ok := sc.parseLetters()
	if !ok {
		return
	}
	switch toLowerASCII(w) {
	case "st", "nd", "rd", "th":
		return
	default:
		sc.pos = save
	}
}

func (sc *strictScanner) parseMonthWord() (string, bool) {
	save := sc.pos
	w, ok := sc.parseLetters()
	if !ok {
		return "", false
	}
	if !isMonthName(toLowerASCII(w)) {
		sc.pos = save
		return "", false
	}
	if sc.peek() == '.' { // "Sept." / "oct."
		sc.pos++
	}
	return w, true
}

func toLowerASCII(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func isAMPM(w string) bool {
	switch toLowerASCII(w) {
	case "am", "pm":
		return true
	default:
		return false
	}
}

func isWeekdayName(lower string) bool {
	switch lower {
	case "mon", "tue", "wed", "thu", "fri", "sat", "sun",
		"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday":
		return true
	}
	return false
}

func isMonthName(lower string) bool {
	switch lower {
	case "jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "sept", "oct", "nov", "dec",
		"january", "february", "march", "april", "june", "july", "august", "september", "october", "november", "december":
		return true
	}
	return false
}

// isKnownZone lists timezone abbreviations accepted as a bare alpha suffix.
// Alphabetic tails outside this set are treated as appended garbage; an
// alpha designator attached to a numeric offset ("UTC-05", "GMT+0100") is
// accepted only when the designator is a recognized zone abbreviation, so
// order ids shaped like "ORDER-9981" cannot be absorbed as a zone offset.
func isKnownZone(lower string) bool {
	switch lower {
	case "utc", "gmt", "ut",
		"est", "edt", "cst", "cdt", "mst", "mdt", "pst", "pdt",
		"cet", "cest", "wet", "west", "eet", "eest",
		"bst", "ist", "jst", "kst", "sgt", "hkt",
		"aest", "aedt", "acst", "acdt", "nzst", "nzdt",
		"hst", "hdt", "akst", "akdt", "msk", "msd",
		"ict", "wit", "pht", "tht":
		return true
	}
	return false
}
