// Package batch streams channel flow files and validates every date field
// with dateparse's strict whole-input rules.  A date value that carries any
// trailing content (an order number, a "(预估)" note, a stray character) is
// rejected as a RowError carrying the source file and physical line number,
// so the clearing pipeline can stop and locate every dirty record instead of
// silently accepting a date prefix.
package batch

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/araddon/dateparse"
)

// Options configures ProcessReader/ProcessFile.
type Options struct {
	// DateColumn is the zero-based index of the date column in each
	// delimited line.  The zero value selects the first column; when a line
	// contains no delimiter its whole content is used as the date.
	DateColumn int
	// Delimiter separates columns (default ',').
	Delimiter byte
	// WholeLine uses the entire physical line as the date value and ignores
	// column splitting (useful for one-date-per-line channel files).
	WholeLine bool
	// HasHeader skips the first physical line of each file.
	HasHeader bool
	// DateHeader selects the date column by its exact header name; it takes
	// precedence over DateColumn when HasHeader is true.
	DateHeader string
	// MaxLineSize caps the scanner buffer (default 16 MiB).
	MaxLineSize int
	// Location is passed to dateparse.ParseIn when non-nil; otherwise
	// dateparse.ParseAny is used.
	Location *time.Location
	// ParseOptions are forwarded to the date parser.
	ParseOptions []dateparse.ParserOption
	// Reporter is called for every rejected row.  When nil, RowError values
	// are formatted with Error and written to ErrWriter (default os.Stderr).
	Reporter func(RowError)
	// ErrWriter is the sink for the default reporter (default os.Stderr).
	ErrWriter io.Writer
	// CollectErrors keeps every RowError in Report.Errors.  When false only
	// counters are retained, keeping memory bounded on multi-million-row
	// files; the Reporter still observes every rejection.
	CollectErrors bool
}

func (o Options) withDefaults() Options {
	if o.Delimiter == 0 {
		o.Delimiter = ','
	}
	if o.MaxLineSize <= 0 {
		o.MaxLineSize = 16 << 20
	}
	if o.ErrWriter == nil && o.Reporter == nil {
		o.ErrWriter = os.Stderr
	}
	return o
}

// RowError identifies a single rejected date field.
type RowError struct {
	// File is the source file name (or the reader name, e.g. "stdin").
	File string
	// Line is the 1-based physical line number in the file.
	Line int
	// Column is the 1-based date column, or 0 in whole-line mode.
	Column int
	// Raw is the exact date field value that failed.
	Raw string
	// Err is the parser/validation error.
	Err error
}

// Error renders the actionable "file:line: reason" diagnosis.
func (e RowError) Error() string {
	if e.Column > 0 {
		return fmt.Sprintf("%s:%d: [column %d] %v (date=%q)", e.File, e.Line, e.Column, e.Err, e.Raw)
	}
	return fmt.Sprintf("%s:%d: %v (date=%q)", e.File, e.Line, e.Err, e.Raw)
}

// LineReporter returns a Reporter that writes one `file:line: ...` line per
// rejection to w.
func LineReporter(w io.Writer) func(RowError) {
	return func(re RowError) {
		fmt.Fprintln(w, re.Error())
	}
}

// Report summarizes one processed reader/file.
type Report struct {
	File     string
	Lines    int64
	Accepted int64
	Rejected int64
	Errors   []RowError
}

// ProcessFile streams path and validates its date column.
func ProcessFile(path string, opts Options) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ProcessReader(f, path, opts)
}

// ProcessReader streams r and reports rejections tagged with name and physical
// line numbers.  It never stops on a dirty row: every row is validated and
// every rejection is reported.  A scanner I/O error is returned after the
// report accumulated so far.
func ProcessReader(r io.Reader, name string, opts Options) (*Report, error) {
	opts = opts.withDefaults()
	rep := &Report{File: name}

	reporter := opts.Reporter
	if reporter == nil {
		reporter = LineReporter(opts.ErrWriter)
	}
	reportErr := func(re RowError) {
		rep.Rejected++
		if opts.CollectErrors {
			rep.Errors = append(rep.Errors, re)
		}
		reporter(re)
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), opts.MaxLineSize)

	dateColumn := opts.DateColumn
	lineNo := 0

	for scanner.Scan() {
		lineNo++
		line := scanner.Text()

		if lineNo == 1 && opts.HasHeader {
			header := strings.TrimPrefix(line, "\ufeff")
			if opts.DateHeader != "" {
				col := findHeaderColumn(header, opts.Delimiter, opts.DateHeader)
				if col < 0 {
					return rep, fmt.Errorf("%s:1: date header %q not found", name, opts.DateHeader)
				}
				dateColumn = col
			}
			continue
		}

		if strings.TrimSpace(line) == "" {
			continue
		}
		rep.Lines++

		raw := line
		column := 0
		if !opts.WholeLine {
			fields := splitFields(line, opts.Delimiter)
			if dateColumn < 0 || dateColumn >= len(fields) {
				reportErr(RowError{
					File:   name,
					Line:   lineNo,
					Column: dateColumn + 1,
					Raw:    line,
					Err:    fmt.Errorf("date column %d is missing (line has %d field(s))", dateColumn+1, len(fields)),
				})
				continue
			}
			raw = fields[dateColumn]
			column = dateColumn + 1
		}

		var err error
		if opts.Location != nil {
			_, err = dateparse.ParseIn(raw, opts.Location, opts.ParseOptions...)
		} else {
			_, err = dateparse.ParseAny(raw, opts.ParseOptions...)
		}
		if err != nil {
			reportErr(RowError{File: name, Line: lineNo, Column: column, Raw: raw, Err: err})
			continue
		}
		rep.Accepted++
	}
	if err := scanner.Err(); err != nil {
		return rep, fmt.Errorf("reading %s: %w", name, err)
	}
	return rep, nil
}

func findHeaderColumn(header string, delim byte, want string) int {
	fields := splitFields(header, delim)
	for i, f := range fields {
		if strings.EqualFold(strings.TrimSpace(f), strings.TrimSpace(want)) {
			return i
		}
	}
	return -1
}

// splitFields splits a delimited line while honoring double-quoted fields
// ("a,b" and "a""b").  Date values do not normally need quoting, but this
// keeps comma-containing fractional seconds inside a quoted date intact.
func splitFields(line string, delim byte) []string {
	fields := make([]string, 0, 8)
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(line); i++ {
		b := line[i]
		switch {
		case b == '"':
			if inQuotes && i+1 < len(line) && line[i+1] == '"' {
				cur.WriteByte('"')
				i++
			} else {
				inQuotes = !inQuotes
			}
		case b == delim && !inQuotes:
			fields = append(fields, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(b)
		}
	}
	fields = append(fields, cur.String())
	return fields
}
