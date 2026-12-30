package cli_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/testutil"
)

func historyCLIFixture(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/histcli\n\ngo 1.25.0\n")
	r.Write("main.go", "package main\n\nfunc main() {}\n")
	r.Commit("feat: base")
	r.Write("main.go", "package main\n\nfunc main() { println(\"v2\") }\n")
	r.Commit("fix: handle \"quoted\", comma subject")
	return r
}

func TestHistoryCSVCommand(t *testing.T) {
	r := historyCLIFixture(t)
	out, errOut, code := run(t, "history", r.Dir, "--format", "csv")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Empty(t, errOut)

	records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	require.NoError(t, err)
	expectedHeader := []string{
		"point_index", "commit_index", "axis", "status", "density", "mass", "systemic",
		"coverage", "confidence", "eligible_units", "measured_units", "unknown_units",
		"files_changed", "renames", "commit", "author_date", "subject",
	}
	assert.Equal(t, expectedHeader, records[0])
	require.Len(t, records, 1+2*len(model.Axes))

	for pointIdx := 0; pointIdx < 2; pointIdx++ {
		for axisIdx, axis := range model.Axes {
			row := records[1+pointIdx*len(model.Axes)+axisIdx]
			require.Len(t, row, len(expectedHeader))
			assert.Equal(t, strconv.Itoa(pointIdx), row[0])
			assert.Equal(t, strconv.Itoa(pointIdx), row[1])
			assert.Equal(t, axis, row[2])
			assert.NotEmpty(t, row[3])
		}
	}
	last := records[len(records)-1]
	assert.Equal(t, r.Head(), last[14])
	assert.Equal(t, "fix: handle \"quoted\", comma subject", last[16],
		"subject with commas and quotes must round-trip through CSV")

	// Repeated runs are byte-identical.
	out2, errOut, code := run(t, "history", r.Dir, "--format", "csv")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, out, out2)

	// Existing text and JSON formats remain available.
	text, errOut, code := run(t, "history", r.Dir, "--format", "text")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, text, "debt history (debt.history/v1)")
	js, errOut, code := run(t, "history", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var doc history.Document
	require.NoError(t, json.Unmarshal([]byte(js), &doc))
	assert.Equal(t, history.SchemaVersion, doc.SchemaVersion)
}

func TestHistoryCSVMetricAndAxisFilters(t *testing.T) {
	r := historyCLIFixture(t)
	fullOut, errOut, code := run(t, "history", r.Dir, "--format", "csv")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	fullRecords, err := csv.NewReader(strings.NewReader(fullOut)).ReadAll()
	require.NoError(t, err)

	var fullDensity []string
	for _, row := range fullRecords[1:] {
		if row[2] == model.AxisComprehension {
			fullDensity = append(fullDensity, row[4])
		}
	}
	require.Len(t, fullDensity, 2)

	out, errOut, code := run(t, "history", r.Dir, "--format", "csv", "--axis", "comprehension", "--metric", "density")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Empty(t, errOut)
	records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	require.NoError(t, err)
	expectedHeader := []string{
		"point_index", "commit_index", "axis", "status", "density",
		"coverage", "confidence", "eligible_units", "measured_units", "unknown_units",
		"files_changed", "renames", "commit", "author_date", "subject",
	}
	assert.Equal(t, expectedHeader, records[0])
	require.Len(t, records, 1+2)
	for i, row := range records[1:] {
		require.Len(t, row, len(expectedHeader))
		assert.Equal(t, model.AxisComprehension, row[2])
		assert.Equal(t, fullDensity[i], row[4], "selected metric must be column 5")
		assert.NotEmpty(t, row[4], "comprehension density should be measured on this fixture")
	}

	// Axis-only filter keeps the default header and restricts rows.
	axisOut, errOut, code := run(t, "history", r.Dir, "--format", "csv", "--axis", "coupling")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	axisRecords, err := csv.NewReader(strings.NewReader(axisOut)).ReadAll()
	require.NoError(t, err)
	assert.Equal(t, fullRecords[0], axisRecords[0])
	require.Len(t, axisRecords, 1+2)
	for _, row := range axisRecords[1:] {
		assert.Equal(t, model.AxisCoupling, row[2])
	}

	// Metric-only filter keeps all axes and only the selected metric column.
	metricOut, errOut, code := run(t, "history", r.Dir, "--format", "csv", "--metric", "mass")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	metricRecords, err := csv.NewReader(strings.NewReader(metricOut)).ReadAll()
	require.NoError(t, err)
	assert.Equal(t, "mass", metricRecords[0][4])
	require.Len(t, metricRecords, 1+2*len(model.Axes))
	require.Len(t, metricRecords[0], 15)
}

func TestHistoryCSVValidationAndOut(t *testing.T) {
	r := historyCLIFixture(t)

	stdout, stderr, code := run(t, "history", r.Dir, "--format", "csv", "--axis", "bogus")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unknown axis")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--format", "csv", "--metric", "bogus")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unknown metric")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--axis", "comprehension")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "requires --format csv")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--format", "json", "--metric", "density")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "requires --format csv")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")
	assert.Empty(t, stdout)

	// --out writes the same bytes to a nested path and prints nothing to stdout.
	outPath := filepath.Join(t.TempDir(), "nested", "history.csv")
	stdout, stderr, code = run(t, "history", r.Dir, "--format", "csv", "--axis", "comprehension", "--metric", "density", "--out", outPath)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Empty(t, stdout)
	written, err := os.ReadFile(outPath)
	require.NoError(t, err)
	expected, errOut, code := run(t, "history", r.Dir, "--format", "csv", "--axis", "comprehension", "--metric", "density")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, expected, string(written))
	records, err := csv.NewReader(bytes.NewReader(written)).ReadAll()
	require.NoError(t, err)
	assert.Equal(t, "density", records[0][4])
}

func TestHistoryHelpMentionsCSVAndGnuplot(t *testing.T) {
	out, errOut, code := run(t, "history", "--help")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	for _, want := range []string{"--format", "csv", "gnuplot", "using 2:5", "Excel", "--axis", "--metric", "empty", "html", "browser", "interactive", "embedded"} {
		assert.Contains(t, out, want)
	}
}

func extractEmbeddedCLIHistory(t *testing.T, markup string) history.Document {
	t.Helper()
	const open = `<script id="debt-history-data" type="application/json">`
	start := strings.Index(markup, open)
	require.GreaterOrEqual(t, start, 0, "embedded history data element must exist")
	rest := markup[start+len(open):]
	end := strings.Index(rest, "</script>")
	require.GreaterOrEqual(t, end, 0, "embedded history data element must be closed")
	var doc history.Document
	require.NoError(t, json.Unmarshal([]byte(rest[:end]), &doc))
	return doc
}

func TestHistoryHTMLCommand(t *testing.T) {
	r := historyCLIFixture(t)
	out, errOut, code := run(t, "history", r.Dir, "--format", "html")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Empty(t, errOut)
	assert.True(t, strings.HasPrefix(out, "<!DOCTYPE html>"))
	assert.Contains(t, out, `<script id="debt-history-data" type="application/json">`)
	for _, banned := range []string{`src="http`, `href="http`, `@import`, `//cdn`, `<link `} {
		assert.NotContains(t, out, banned, "HTML viewer must be offline and self-contained")
	}

	// Embedded data matches the authoritative JSON history document.
	js, errOut, code := run(t, "history", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var jsonDoc history.Document
	require.NoError(t, json.Unmarshal([]byte(js), &jsonDoc))
	embedded := extractEmbeddedCLIHistory(t, out)
	assert.Equal(t, jsonDoc, embedded)

	// Repeated runs are byte-identical.
	out2, errOut, code := run(t, "history", r.Dir, "--format", "html")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, out, out2)

	// --out writes the same bytes to a nested path and prints nothing.
	outPath := filepath.Join(t.TempDir(), "nested", "history.html")
	stdout, stderr, code := run(t, "history", r.Dir, "--format", "html", "--out", outPath)
	require.Equal(t, 0, code, "stderr: %s", stderr)
	assert.Empty(t, stdout)
	written, err := os.ReadFile(outPath)
	require.NoError(t, err)
	assert.Equal(t, out, string(written))
}

func TestHistoryHTMLInitialFilterFlagsAndValidation(t *testing.T) {
	r := historyCLIFixture(t)
	out, errOut, code := run(t, "history", r.Dir, "--format", "html", "--axis", "comprehension", "--metric", "mass")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, `data-initial-axis="comprehension"`)
	assert.Contains(t, out, `data-initial-metric="mass"`)
	assert.Contains(t, out, `data-initial-x="commit_index"`)
	assert.Contains(t, out, `<input type="checkbox" name="axis" value="comprehension" checked>`)
	assert.NotContains(t, out, `<input type="checkbox" name="axis" value="coupling" checked>`)
	assert.Contains(t, out, `<option value="mass" selected>`)

	stdout, stderr, code := run(t, "history", r.Dir, "--format", "html", "--axis", "bogus")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unknown axis")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--format", "html", "--metric", "bogus")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unknown metric")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "history", r.Dir, "--format", "text", "--axis", "comprehension")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "requires --format csv")
	assert.Empty(t, stdout)
}
