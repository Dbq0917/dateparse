// Command datebatch streams channel flow files and strictly validates the
// date column of every row.  Dirty date values are printed as
// "file:line: reason" diagnostics and the command exits non-zero when any
// row is rejected, so a clearing batch can fail fast and pinpoint every
// dirty record instead of silently accepting a date prefix.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/araddon/dateparse/batch"
)

func main() {
	dateCol := flag.Int("date-col", 1, "1-based index of the date column in delimited lines")
	wholeLine := flag.Bool("whole-line", false, "treat each physical line as the date value (one date per line)")
	delim := flag.String("delim", ",", "column delimiter (use \\t for tab)")
	hasHeader := flag.Bool("header", false, "skip the first line of each file as a header")
	dateHeader := flag.String("date-header", "", "date column header name (implies -header and overrides -date-col)")
	timezone := flag.String("timezone", "", "location for timezone-less parsing (e.g. Asia/Shanghai); defaults to time.Parse rules")
	flag.Parse()

	delimiter := parseDelimiter(*delim)
	var loc *time.Location
	if *timezone != "" {
		l, err := time.LoadLocation(*timezone)
		if err != nil {
			fmt.Fprintf(os.Stderr, "datebatch: invalid -timezone %q: %v\n", *timezone, err)
			os.Exit(2)
		}
		loc = l
	}

	paths := flag.Args()
	if len(paths) == 0 {
		paths = []string{"-"}
	}

	opts := batch.Options{
		DateColumn: *dateCol - 1,
		WholeLine:  *wholeLine,
		Delimiter:  delimiter,
		HasHeader:  *hasHeader || *dateHeader != "",
		DateHeader: *dateHeader,
		Location:   loc,
		Reporter:   batch.LineReporter(os.Stderr),
		ErrWriter:  os.Stderr,
	}

	var totalAccepted, totalRejected int64
	var failed bool
	for _, path := range paths {
		var rep *batch.Report
		var err error
		if path == "-" {
			rep, err = batch.ProcessReader(os.Stdin, "stdin", opts)
		} else {
			rep, err = batch.ProcessFile(path, opts)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "datebatch: %v\n", err)
			failed = true
			continue
		}
		totalAccepted += rep.Accepted
		totalRejected += rep.Rejected
		if rep.Rejected > 0 {
			failed = true
		}
		fmt.Fprintf(os.Stderr, "%s: %d rows, %d accepted, %d rejected\n", rep.File, rep.Lines, rep.Accepted, rep.Rejected)
	}

	fmt.Fprintf(os.Stderr, "datebatch summary: %d file(s), %d accepted, %d rejected\n", len(paths), totalAccepted, totalRejected)
	if failed {
		os.Exit(1)
	}
}

func parseDelimiter(s string) byte {
	if s == `\t` {
		return '\t'
	}
	if strings.HasPrefix(s, `\x`) && len(s) == 4 {
		var b byte
		if _, err := fmt.Sscanf(s, `\x%02x`, &b); err == nil {
			return b
		}
	}
	if len(s) > 0 {
		return s[0]
	}
	return ','
}
