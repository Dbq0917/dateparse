package batch

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0644))
	return path
}

func TestProcessFileReportsFileAndLine(t *testing.T) {
	content := strings.Join([]string{
		"date,amount,channel",
		"2024-01-02,100,A",
		"2024-01-03(预估),200,A",
		"2024-01-04 SO12345,300,A",
		"2024/01/05,400,A",
		"2024-01-06 10:11:59+08:00,500,A",
		"",
		"2024-01-07【预估】,600,A",
	}, "\n")
	path := writeTempFile(t, "channel_a.csv", content)

	var reported []RowError
	var stderr bytes.Buffer
	rep, err := ProcessFile(path, Options{
		HasHeader:     true,
		DateHeader:    "date",
		CollectErrors: true,
		Reporter: func(re RowError) {
			reported = append(reported, re)
		},
		ErrWriter: &stderr,
	})
	require.NoError(t, err)

	assert.Equal(t, int64(6), rep.Lines)
	assert.Equal(t, int64(3), rep.Accepted)
	assert.Equal(t, int64(3), rep.Rejected)
	require.Len(t, rep.Errors, 3)
	require.Len(t, reported, 3)

	wantLines := []int{3, 4, 8}
	for i, wantLine := range wantLines {
		re := rep.Errors[i]
		assert.Equal(t, path, re.File)
		assert.Equal(t, wantLine, re.Line, "dirty row must point at physical line %d", wantLine)
		assert.Equal(t, 1, re.Column)
		assert.Error(t, re.Err)
		assert.Contains(t, re.Error(), path+":")
		assert.Equal(t, re.Line, reported[i].Line)
	}
	// The parenthesized / bracketed notes used to be silently accepted by the
	// prefix parser; they now produce the explicit strict-gate diagnosis.
	assert.Contains(t, rep.Errors[0].Error(), "trailing garbage")
	assert.Contains(t, rep.Errors[2].Error(), "trailing garbage")
	assert.Contains(t, rep.Errors[0].Raw, "预估")
	assert.Contains(t, rep.Errors[1].Raw, "SO12345")
}

func TestProcessReaderWholeLineDefaultReporter(t *testing.T) {
	input := "2024-01-02\n2024-01-03(预估)\n2024-01-04 \n2024-01-05 10:11:59\n"
	var stderr bytes.Buffer
	rep, err := ProcessReader(strings.NewReader(input), "channels/raw.txt", Options{
		WholeLine: true,
		ErrWriter: &stderr,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(4), rep.Lines)
	assert.Equal(t, int64(3), rep.Accepted)
	assert.Equal(t, int64(1), rep.Rejected)
	out := stderr.String()
	assert.Contains(t, out, "channels/raw.txt:2:")
	assert.Contains(t, out, "(预估)")
	assert.NotContains(t, out, "channels/raw.txt:3:") // trailing space is clean
}

func TestProcessFileMissingHeader(t *testing.T) {
	path := writeTempFile(t, "bad_header.csv", "foo,bar\n1,2\n")
	_, err := ProcessFile(path, Options{HasHeader: true, DateHeader: "date"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "date header")
	assert.Contains(t, err.Error(), path+":1")
}

func TestProcessReaderMissingColumn(t *testing.T) {
	input := "tag,2024-01-02\nshort\n"
	var reported []RowError
	rep, err := ProcessReader(strings.NewReader(input), "x.csv", Options{
		DateColumn: 1,
		Reporter:   func(re RowError) { reported = append(reported, re) },
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), rep.Lines)
	assert.Equal(t, int64(1), rep.Accepted)
	require.Len(t, reported, 1)
	assert.Equal(t, 2, reported[0].Line)
	assert.Equal(t, 2, reported[0].Column)
	assert.Contains(t, reported[0].Error(), "date column 2 is missing")
}

func TestSplitFieldsQuotedComma(t *testing.T) {
	fields := splitFields(`"2014-05-11 08:20:13,787",ok`, ',')
	require.Len(t, fields, 2)
	assert.Equal(t, "2014-05-11 08:20:13,787", fields[0])
	assert.Equal(t, "ok", fields[1])

	assert.Equal(t, []string{"2024-01-02", "100"}, splitFields("2024-01-02,100", ','))
	assert.Equal(t, []string{"2024-01-02"}, splitFields("2024-01-02", ','))
	assert.Equal(t, []string{`a"b`, "c"}, splitFields(`"a""b",c`, ','))
}

func TestLineReporter(t *testing.T) {
	var buf bytes.Buffer
	r := LineReporter(&buf)
	r(RowError{File: "f.csv", Line: 7, Raw: "2024-01-02(预估)", Err: assert.AnError})
	assert.Contains(t, buf.String(), "f.csv:7:")
}
