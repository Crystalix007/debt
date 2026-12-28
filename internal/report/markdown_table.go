package report

import (
	"strings"
	"unicode/utf8"
)

// columnAlign is the Markdown alignment of a table column.
type columnAlign int

const (
	alignLeft columnAlign = iota
	alignRight
	alignCenter
)

// markdownColumn describes one column of a Markdown table.
type markdownColumn struct {
	header string
	align  columnAlign
}

// renderMarkdownTable renders a deterministic GFM table. Every cell in a
// column is padded to the same rune width so pipe positions align in the raw
// source. Cells are escaped for pipes and line breaks so each row stays a
// valid single Markdown table row.
func renderMarkdownTable(columns []markdownColumn, rows [][]string) string {
	n := len(columns)
	if n == 0 {
		return ""
	}
	header := make([]string, n)
	for i, c := range columns {
		header[i] = escapeMarkdownCell(c.header)
	}
	escapedRows := make([][]string, len(rows))
	for ri, row := range rows {
		cells := make([]string, n)
		for ci := 0; ci < n && ci < len(row); ci++ {
			cells[ci] = escapeMarkdownCell(row[ci])
		}
		escapedRows[ri] = cells
	}

	widths := make([]int, n)
	for i := range columns {
		widths[i] = utf8.RuneCountInString(header[i])
		for _, row := range escapedRows {
			if w := utf8.RuneCountInString(row[i]); w > widths[i] {
				widths[i] = w
			}
		}
		if min := minSeparatorWidth(columns[i].align); widths[i] < min {
			widths[i] = min
		}
	}

	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteByte('|')
		for i, cell := range cells {
			b.WriteByte(' ')
			b.WriteString(padCell(cell, widths[i], columns[i].align))
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}
	writeRow(header)

	b.WriteByte('|')
	for i, col := range columns {
		b.WriteByte(' ')
		b.WriteString(separatorCell(widths[i], col.align))
		b.WriteString(" |")
	}
	b.WriteByte('\n')

	for _, row := range escapedRows {
		writeRow(row)
	}
	return b.String()
}

func minSeparatorWidth(align columnAlign) int {
	if align == alignCenter {
		return len(":---:")
	}
	return len(":---")
}

func separatorCell(width int, align columnAlign) string {
	switch align {
	case alignRight:
		return strings.Repeat("-", width-1) + ":"
	case alignCenter:
		return ":" + strings.Repeat("-", width-2) + ":"
	default:
		return ":" + strings.Repeat("-", width-1)
	}
}

func padCell(s string, width int, align columnAlign) string {
	pad := width - utf8.RuneCountInString(s)
	if pad <= 0 {
		return s
	}
	switch align {
	case alignRight:
		return strings.Repeat(" ", pad) + s
	case alignCenter:
		left := pad / 2
		return strings.Repeat(" ", left) + s + strings.Repeat(" ", pad-left)
	default:
		return s + strings.Repeat(" ", pad)
	}
}

// escapeMarkdownCell keeps a value inside a single Markdown table cell:
// newlines become spaces and unescaped pipes are backslash-escaped.
func escapeMarkdownCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")

	var b strings.Builder
	backslashes := 0
	for _, r := range s {
		switch r {
		case '\\':
			backslashes++
			b.WriteRune(r)
			continue
		case '|':
			if backslashes%2 == 0 {
				b.WriteByte('\\')
			}
		}
		backslashes = 0
		b.WriteRune(r)
	}
	return b.String()
}
