package report_test

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/score"
)

func TestMarkdownRenderingsAlignTables(t *testing.T) {
	rep := sampleReport(t, true)
	if len(rep.Targets) == 0 {
		rep.Targets = append(rep.Targets, model.Target{
			UnitID:     "file:a.go",
			UnitKind:   model.UnitFile,
			Axis:       model.AxisComprehension,
			Priority:   1.25,
			Severity:   0.75,
			Exposure:   120,
			Confidence: 0.9,
			Coverage:   1,
			Signals:    []string{"comprehension.file.length", "comprehension.function.length"},
		})
	}
	rep.Unknowns = append(rep.Unknowns, model.Unknown{
		UnitID:   "file:b.go",
		Axis:     model.AxisComprehension,
		SignalID: "comprehension.file.length",
		Reason:   "no `lines` data | unicode café",
	})

	exp, err := score.Explain(&rep, []model.UnitStats{{UnitID: "file:a.go", LOC: 120}}, "file:a.go")
	require.NoError(t, err)
	base := sampleReport(t, false)
	head := sampleReport(t, false)
	head.Repo.Commit = "feedface"
	diff := score.Diff(&base, &head)

	reportMD := report.Markdown(rep)
	explainMD := report.MarkdownExplain(*exp)
	diffMD := report.MarkdownDiff(*diff)

	// Output is deterministic.
	assert.Equal(t, reportMD, report.Markdown(rep))
	assert.Equal(t, explainMD, report.MarkdownExplain(*exp))
	assert.Equal(t, diffMD, report.MarkdownDiff(*diff))

	docs := map[string]string{
		"report":  reportMD,
		"explain": explainMD,
		"diff":    diffMD,
	}
	for name, md := range docs {
		tables := extractMarkdownTables(md)
		require.NotEmpty(t, tables, "%s should emit at least one table", name)
		for i, table := range tables {
			assertAlignedMarkdownTable(t, name, i, table)
		}
	}

	// The report Axes table keeps text columns left-aligned and numeric
	// columns right-aligned in its separator row.
	axesTable := extractMarkdownTables(reportMD)[0]
	sep := splitMarkdownRow(t, axesTable[1])
	require.Greater(t, len(sep), 2)
	for i := 0; i < 2; i++ {
		assert.True(t, strings.HasPrefix(sep[i], ":"), "text column %d should be left-aligned: %q", i, sep[i])
		assert.False(t, strings.HasSuffix(sep[i], ":"), "text column %d should not be right-aligned: %q", i, sep[i])
	}
	for i := 2; i < len(sep); i++ {
		assert.True(t, strings.HasSuffix(sep[i], ":"), "numeric column %d should be right-aligned: %q", i, sep[i])
		assert.False(t, strings.HasPrefix(sep[i], ":"), "numeric column %d should not be left-aligned: %q", i, sep[i])
	}
}

type markdownAlignment int

const (
	mdAlignLeft markdownAlignment = iota
	mdAlignRight
	mdAlignCenter
)

var markdownSeparatorMarker = regexp.MustCompile(`^:?-+:?$`)

func assertAlignedMarkdownTable(t *testing.T, doc string, index int, lines []string) {
	t.Helper()
	require.GreaterOrEqual(t, len(lines), 2, "%s table %d must have header and separator", doc, index)

	wantWidth := utf8.RuneCountInString(lines[0])
	wantPipes := markdownDelimiterPipePositions(lines[0])
	for i, line := range lines {
		assert.Equal(t, wantWidth, utf8.RuneCountInString(line), "%s table %d line %d display width", doc, index, i)
		assert.Equal(t, wantPipes, markdownDelimiterPipePositions(line), "%s table %d line %d pipe positions", doc, index, i)
	}

	header := splitMarkdownRow(t, lines[0])
	separator := splitMarkdownRow(t, lines[1])
	require.Len(t, separator, len(header), "%s table %d column count", doc, index)
	aligns := make([]markdownAlignment, len(separator))
	for i, cell := range separator {
		require.True(t, markdownSeparatorMarker.MatchString(cell), "%s table %d separator cell %d invalid: %q", doc, index, i, cell)
		assert.Equal(t, utf8.RuneCountInString(header[i]), utf8.RuneCountInString(cell),
			"%s table %d separator column %d width", doc, index, i)
		switch {
		case strings.HasPrefix(cell, ":") && strings.HasSuffix(cell, ":"):
			aligns[i] = mdAlignCenter
		case strings.HasSuffix(cell, ":"):
			aligns[i] = mdAlignRight
		default:
			aligns[i] = mdAlignLeft
		}
	}

	for r, line := range lines[2:] {
		cells := splitMarkdownRow(t, line)
		require.Len(t, cells, len(aligns), "%s table %d body row %d column count", doc, index, r)
		for c, cell := range cells {
			if cell == strings.TrimSpace(cell) {
				continue
			}
			switch aligns[c] {
			case mdAlignLeft:
				assert.Equal(t, cell, strings.TrimLeft(cell, " "), "%s table %d row %d col %d left-aligned", doc, index, r, c)
			case mdAlignRight:
				assert.Equal(t, cell, strings.TrimRight(cell, " "), "%s table %d row %d col %d right-aligned", doc, index, r, c)
			case mdAlignCenter:
				// Center padding is split evenly; no side assertion needed.
			}
		}
	}
}

func extractMarkdownTables(md string) [][]string {
	var tables [][]string
	var current []string
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "|") {
			current = append(current, line)
			continue
		}
		if len(current) > 0 {
			tables = append(tables, current)
			current = nil
		}
	}
	if len(current) > 0 {
		tables = append(tables, current)
	}
	return tables
}

func splitMarkdownRow(t *testing.T, line string) []string {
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
			cells = append(cells, trimMarkdownCellSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	cells = append(cells, trimMarkdownCellSpace(cur.String()))
	return cells
}

func trimMarkdownCellSpace(cell string) string {
	cell = strings.TrimPrefix(cell, " ")
	return strings.TrimSuffix(cell, " ")
}

func markdownDelimiterPipePositions(line string) []int {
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
