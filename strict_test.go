package dateparse_test

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/araddon/dateparse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// strictDirtyCases are values that append order numbers, notes, bracket
// remarks or stray characters to an otherwise valid date.  Every one of them
// must be rejected by every parsing entry point.
var strictDirtyCases = []string{
	// Directly attached fragments.
	"2024-01-02X",
	"2024-01-02x",
	"2024-01-02SO12345",
	"2024-01-02DD202401020001",
	"2024-01-02ORDER-9981",
	"2024.01.02 ORDER-9981",
	"2024-01-02#123",
	"2024-01-02#",
	"2024-01-02|SO1",
	"2024-01-02~",
	"2024-01-02-",
	"2024-01-02/",
	"2024-01-02.",
	"2024-01-02,",
	"2024-01-02;",
	"2024-1-2-3",
	// Notes in parentheses, ASCII and full-width.
	"2024-01-02(预估)",
	"2024-01-02（预估）",
	"2024-01-02 (预估)",
	"2024-01-02（预计）",
	"2024-01-02(ESTIMATED)",
	"2024-01-02(note)",
	"2024-01-02(abc)",
	"2024-01-02(7)",
	"2024-01-02 （预估）备注",
	// Bracketed / free-text notes.
	"2024-01-02 预估",
	"2024-01-02\t预估",
	"2024-01-02【预估】",
	"2024-01-02[预估]",
	"2024-01-02 ｜预估",
	"2024-01-02_备注",
	"2024-01-02 订单号:20240102001",
	"2024-01-02 单号123",
	// Dirty tails on every major format family.
	"2024/01/02 预估",
	"2024/01/02(预估)",
	"2024-01-02 10:11:59 预估",
	"2024-01-02 10:11:59(预估)",
	"2024-01-02T10:11:59+08:00 预估",
	"2024-01-02T10:11:59+08:00(预估)",
	"2024-01-02 10:11:59 +0800 预估",
	"01/02/2024 abc",
	"Jan 2, 2024 xyz",
	"January 2, 2024 (预估)",
	"October 7th, 1970 foo",
	"14 May 2019 19:11:40.164 extra",
	"2020-07-20+00:00 junk",
	"2019-05-29T08:41-04 junk",
	"2013-Feb-03 extra",
	"06/Jan/2008:15:04:05 -0700 extra",
	"2024-01-02 00:00:00.000junk",
	"2024年01月02日(预估)",
	"Mon, 02 Jan 2024 10:11:59 +0800 预估",
}

// strictGateCases are values the old scanner silently accepted by treating
// the trailing fragment as literal layout; these now surface as a
// *TrailingDataError with the offending fragment and offset.
var strictGateCases = []string{
	"2024-01-02(预估)",
	"2024-01-02（预估）",
	"2024-01-02 预估",
	"2024-01-02X",
	"2024-01-02|SO1",
	"2024-01-02【预估】",
	"2024/01/02(预估)",
	"2024-01-02 10:11:59 预估",
	"01/02/2024 abc",
	"Jan 2, 2024 xyz",
}

func TestStrictRejectsTrailingGarbage(t *testing.T) {
	time.Local = time.UTC
	for _, in := range strictDirtyCases {
		t.Run(in, func(t *testing.T) {
			_, err := dateparse.ParseAny(in)
			require.Error(t, err, "ParseAny must reject %q", in)

			_, err = dateparse.ParseIn(in, time.UTC)
			assert.Error(t, err, "ParseIn must reject %q", in)

			_, err = dateparse.ParseLocal(in)
			assert.Error(t, err, "ParseLocal must reject %q", in)

			_, err = dateparse.ParseStrict(in)
			assert.Error(t, err, "ParseStrict must reject %q", in)

			_, err = dateparse.ParseFormat(in)
			assert.Error(t, err, "ParseFormat must reject %q", in)

			assert.Panics(t, func() { dateparse.MustParse(in) }, "MustParse must panic on %q", in)
		})
	}

	for _, in := range strictGateCases {
		_, err := dateparse.ParseAny(in)
		var td *dateparse.TrailingDataError
		require.True(t, errors.As(err, &td), "expected *TrailingDataError for %q, got %T: %v", in, err, err)
		assert.Equal(t, in, td.Input)
		assert.GreaterOrEqual(t, td.Offset, 0)
		assert.LessOrEqual(t, td.Offset, len(in))
		assert.NotEmpty(t, td.Fragment)
		assert.True(t, strings.Contains(err.Error(), in), "error should quote the full input: %v", err)
		assert.Contains(t, err.Error(), "trailing garbage")
	}
}

// strictCleanCases are genuinely clean channel values, including every
// historically tolerated suffix shape.  They must keep parsing and keep
// producing the same instant as before the strict gate.
var strictCleanCases = []struct {
	in  string
	out string // UTC formatting; empty means only assert success
}{
	{"2024-01-02", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02 ", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02  ", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02\t", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02\n", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02\r\n", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02 UTC", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02 MST", "2024-01-02 00:00:00 +0000 UTC"},
	{"2024-01-02 10:11:59", "2024-01-02 10:11:59 +0000 UTC"},
	{"2024-01-02 10:11:59.123456789", "2024-01-02 10:11:59.123456789 +0000 UTC"},
	{"2024-01-02T10:11:59+08:00", "2024-01-02 02:11:59 +0000 UTC"},
	{"2024-01-02 10:11:59 +0800", "2024-01-02 02:11:59 +0000 UTC"},
	{"2024-01-02 10:11:59 UTC", "2024-01-02 10:11:59 +0000 UTC"},
	{"2024-01-02 10:11:59 PM", "2024-01-02 22:11:59 +0000 UTC"},
	{"2024-01-02 10:09am", "2024-01-02 10:09:00 +0000 UTC"},
	{"Tue, 11 Jul 2017 16:28:13 +0200 (CEST)", "2017-07-11 14:28:13 +0000 UTC"},
	{"Tue, 5 Jul 2017 16:28:13 -0700 (MST)", "2017-07-05 23:28:13 +0000 UTC"},
	{"Fri Jul 03 2015 18:04:07 GMT+0100 (GMT Daylight Time)", "2015-07-03 17:04:07 +0000 UTC"},
	{"Sun, 3 Jan 2021 00:12:23 +0800 (GMT+08:00)", "2021-01-02 16:12:23 +0000 UTC"},
	{"2015-02-08 03:02:00 +0300 MSK m=+0.000000001", "2015-02-08 00:02:00 +0000 UTC"},
	{"2018-06-29 19:09:57 +0300 +03", "2018-06-29 16:09:57 +0000 UTC"},
	{"Mon Jan  2 15:04:05 2006", "2006-01-02 15:04:05 +0000 UTC"},
	// The scanner historically rewrites "UTC+0100" in this ANSIC ordering to
	// a UTC zone token; the historical result is kept unchanged.
	{"Mon Aug 10 15:44:11 UTC+0100 2015", "2015-08-10 15:44:11 +0000 UTC"},
	{"September 17, 2012 at 10:09am PST-08", "2012-09-17 18:09:00 +0000 UTC"},
	{"14 May 2019 19:11:40.164", "2019-05-14 19:11:40.164 +0000 UTC"},
	{"2014-05-11 08:20:13,787", "2014-05-11 08:20:13.787 +0000 UTC"},
	{"2012-08-17T18:31:59:257+0100", "2012-08-17 17:31:59.257 +0000 UTC"},
	{"2019-05-29T08:41-04", "2019-05-29 12:41:00 +0000 UTC"},
	{"2020-07-20+08:00", "2020-07-19 16:00:00 +0000 UTC"},
	{"2014年04月08日", "2014-04-08 00:00:00 +0000 UTC"},
	{"2014年04月08日 19:17:22", "2014-04-08 19:17:22 +0000 UTC"},
	{"171113 14:14:20", "2017-11-13 14:14:20 +0000 UTC"},
	{"1332151919", "2012-03-19 10:11:59 +0000 UTC"},
	{"20140601", "2014-06-01 00:00:00 +0000 UTC"},
}

func TestStrictPreservesCleanFormats(t *testing.T) {
	time.Local = time.UTC
	for _, tc := range strictCleanCases {
		t.Run(tc.in, func(t *testing.T) {
			ts, err := dateparse.ParseAny(tc.in)
			require.NoError(t, err, "clean channel value must be accepted")
			if tc.out != "" {
				assert.Equal(t, tc.out, fmt.Sprintf("%v", ts.In(time.UTC)))
			}
			_, err = dateparse.ParseFormat(tc.in)
			assert.NoError(t, err)
		})
	}
}

func TestStrictParseAllocationProfile(t *testing.T) {
	allocs := testing.AllocsPerRun(10000, func() {
		_, _ = dateparse.ParseAny("2014-04-26 17:24:37.3186369 +0000 UTC")
	})
	assert.LessOrEqual(t, allocs, float64(4), "strict gate must not add allocations to ParseAny")
}

// TestStrictDirtyFuzz deterministically generates order numbers and annotated
// notes appended to padded canonical dates; none may slip through.
func TestStrictDirtyFuzz(t *testing.T) {
	rng := rand.New(rand.NewSource(28170421))
	bases := []string{
		"2024-01-02", "2024/01/02", "2024.01.02", "01/02/2024",
		"2024-01-02 10:11:59", "2024-01-02T10:11:59+08:00",
		"Jan 02, 2024", "02 Jan 2024", "Mon, 02 Jan 2024 10:11:59 +0800",
	}
	prefixes := []string{"SO", "DD", "ORD", "ORDER", "NO", "BILL", "TXN", "A", "AB", "X"}
	notes := []string{"预估", "（预估）", "(预估)", "【预估】", "[预估]", "备注", "待确认", "手工", "estimated", "note", "(note)", "【已对账】"}

	mustReject := func(c string) {
		t.Helper()
		_, err := dateparse.ParseAny(c)
		assert.Error(t, err, "dirty fuzz value must be rejected: %q", c)
	}

	for _, base := range bases {
		for i := 0; i < 60; i++ {
			p := prefixes[rng.Intn(len(prefixes))]
			n := 4 + rng.Intn(10)
			digits := make([]byte, n)
			for j := range digits {
				digits[j] = byte('0' + rng.Intn(10))
			}
			id := p + string(digits)
			switch rng.Intn(3) {
			case 1:
				id = p + "-" + string(digits)
			case 2:
				id = p + ":" + string(digits)
			}
			for _, sep := range []string{"", " ", "\t"} {
				mustReject(base + sep + id)
			}
		}
		for _, note := range notes {
			for _, sep := range []string{"", " ", "\t"} {
				mustReject(base + sep + note)
			}
		}
	}
}
