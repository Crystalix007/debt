package report

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderMarkdownTableAlignsColumns(t *testing.T) {
	columns := []markdownColumn{
		{header: "Name", align: alignLeft},
		{header: "Count", align: alignRight},
		{header: "Note", align: alignCenter},
	}
	rows := [][]string{
		{"`café`", "12", "ok"},
		{"alpha", "3", "naïve"},
		{"pipe|cell", "1000", "x"},
	}

	out := renderMarkdownTable(columns, rows)
	assert.Equal(t, out, renderMarkdownTable(columns, rows), "renderer must be deterministic")
	require.True(t, strings.HasSuffix(out, "\n"))
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	require.Len(t, lines, 2+len(rows))

	// Every line, header, separator and body, has identical rune width and
	// delimiter pipe positions. This catches byte-vs-rune and padding bugs.
	wantWidth := utf8.RuneCountInString(lines[0])
	wantPipes := delimiterPipePositions(lines[0])
	for i, line := range lines {
		assert.Equal(t, wantWidth, utf8.RuneCountInString(line), "line %d width", i)
		assert.Equal(t, wantPipes, delimiterPipePositions(line), "line %d pipe positions", i)
	}

	header := splitTableRow(t, lines[0])
	separator := splitTableRow(t, lines[1])
	require.Len(t, header, 3)
	require.Len(t, separator, 3)
	assert.Regexp(t, `^:-+$`, separator[0], "left separator marker")
	assert.Regexp(t, `^-+:$`, separator[1], "right separator marker")
	assert.Regexp(t, `^:-+:$`, separator[2], "center separator marker")
	for i := range columns {
		assert.Equal(t, utf8.RuneCountInString(header[i]), utf8.RuneCountInString(separator[i]), "separator column %d width", i)
	}

	// Text column is left-aligned, numeric column right-aligned, and the
	// center column has padding on both sides when narrower than its column.
	colWidths := make([]int, 3)
	for i := range colWidths {
		colWidths[i] = utf8.RuneCountInString(separator[i])
	}
	for i, line := range lines[2:] {
		cells := splitTableRow(t, line)
		require.Len(t, cells, 3, "row %d", i)
		widths := []int{utf8.RuneCountInString(cells[0]), utf8.RuneCountInString(cells[1]), utf8.RuneCountInString(cells[2])}
		first := []rune(cells[0])[0]
		assert.NotEqual(t, ' ', first, "row %d left-aligned text should not be leading-padded: %q", i, cells[0])
		if widths[1] < colWidths[1] {
			runes := []rune(cells[1])
			assert.Equal(t, ' ', runes[0], "row %d right-aligned numeric should be leading-padded: %q", i, cells[1])
			assert.NotEqual(t, ' ', runes[len(runes)-1], "row %d right-aligned numeric should not be trailing-padded: %q", i, cells[1])
		}
		if widths[2] < colWidths[2] {
			runes := []rune(cells[2])
			assert.Equal(t, ' ', runes[0], "row %d center cell should be leading-padded: %q", i, cells[2])
			assert.Equal(t, ' ', runes[len(runes)-1], "row %d center cell should be trailing-padded: %q", i, cells[2])
		}
	}

	// Pipes inside cells are escaped and do not create extra columns.
	assert.Contains(t, out, `pipe\|cell`)
	body := splitTableRow(t, lines[4])
	assert.Equal(t, `pipe\|cell`, body[0])
}

func TestRenderMarkdownTableHeaderOnlyAndEscaping(t *testing.T) {
	out := renderMarkdownTable(
		[]markdownColumn{
			{header: "A|B", align: alignLeft},
			{header: "Wide", align: alignRight},
		},
		nil,
	)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	require.Len(t, lines, 2)
	assert.Equal(t, utf8.RuneCountInString(lines[0]), utf8.RuneCountInString(lines[1]))
	header := splitTableRow(t, lines[0])
	assert.Equal(t, `A\|B`, header[0])
	sep := splitTableRow(t, lines[1])
	assert.Regexp(t, `^:-+$`, sep[0])
	assert.Regexp(t, `^-+:$`, sep[1])

	// Line breaks in a cell must not break the table row structure.
	multiline := renderMarkdownTable(
		[]markdownColumn{{header: "Col", align: alignLeft}},
		[][]string{{"a\nb\r\nc"}},
	)
	rows := strings.Split(strings.TrimSuffix(multiline, "\n"), "\n")
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.Equal(t, utf8.RuneCountInString(rows[0]), utf8.RuneCountInString(row))
	}
}

func TestRenderMarkdownTableEmptyColumns(t *testing.T) {
	assert.Empty(t, renderMarkdownTable(nil, [][]string{{"x"}}))
}

func splitTableRow(t *testing.T, line string) []string {
	t.Helper()
	require.True(t, strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|"), "row must be pipe-bounded: %q", line)
	body := line[1 : len(line)-1]
	var cells []string
	var cur strings.Builder
	escaped := false
	for _, r := range body {
		if escaped {
			cur.WriteRune('\\')
			cur.WriteRune(r)
			escaped = false
			continue
		}
		switch r {
		case '\\':
			escaped = true
		case '|':
			cells = append(cells, trimFormatSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	cells = append(cells, trimFormatSpace(cur.String()))
	return cells
}

func trimFormatSpace(cell string) string {
	cell = strings.TrimPrefix(cell, " ")
	return strings.TrimSuffix(cell, " ")
}

func delimiterPipePositions(line string) []int {
	var positions []int
	escaped := false
	for i, r := range []rune(line) {
		if escaped {
			escaped = false
			continue
		}
		switch r {
		case '\\':
			escaped = true
		case '|':
			positions = append(positions, i)
		}
	}
	return positions
}
