package report_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
)

const historyDataOpen = `<script id="debt-history-data" type="application/json">`

func extractEmbeddedHistory(t *testing.T, out []byte) (raw string, doc history.Document) {
	t.Helper()
	markup := string(out)
	start := strings.Index(markup, historyDataOpen)
	require.GreaterOrEqual(t, start, 0, "embedded history data element must exist")
	rest := markup[start+len(historyDataOpen):]
	end := strings.Index(rest, "</script>")
	require.GreaterOrEqual(t, end, 0, "embedded history data element must be closed")
	raw = rest[:end]
	require.NoError(t, json.Unmarshal([]byte(raw), &doc))
	return raw, doc
}

func htmlTestDocument() history.Document {
	doc := csvTestDocument()
	doc.SchemaVersion = history.SchemaVersion
	doc.ToolVersion = model.ToolVersion
	doc.ConfigHash = "sha256:cfg"
	doc.Range = history.RangeInfo{
		VCS:            "git",
		FromCommit:     "aaaa",
		ToCommit:       "bbbb",
		Stride:         1,
		TotalCommits:   4,
		SampledCommits: 2,
	}
	doc.Points[0].Subject = `feat: </script><script>alert("x")</script> & <tag>`
	doc.Trends = []history.Trend{
		{
			Axis:        model.AxisComprehension,
			Metric:      history.MetricDensity,
			Method:      "theil-sen",
			Status:      history.TrendMeasured,
			Points:      2,
			TotalPoints: 2,
			Slope:       floatPtr(0.125),
			SlopeCILow:  floatPtr(0.1),
			SlopeCIHigh: floatPtr(0.15),
			MedianDelta: floatPtr(0.375),
			BurstAware:  true,
		},
		{
			Axis:        model.AxisCoupling,
			Metric:      history.MetricDensity,
			Method:      "theil-sen",
			Status:      history.TrendUnknown,
			Points:      0,
			TotalPoints: 2,
			BurstAware:  true,
			Note:        "no measured values for this metric",
		},
	}
	doc.Events = []history.Event{
		{
			Index:      1,
			Commit:     "bbbb",
			PrevCommit: "aaaa",
			CommitGap:  3,
			Axis:       model.AxisComprehension,
			Metric:     history.MetricDensity,
			Type:       history.EventAccretion,
			Delta:      0.375,
			Burst:      true,
		},
	}
	return doc
}

func TestHTMLHistoryEmbeddedDataOfflineAndDeterministic(t *testing.T) {
	doc := htmlTestDocument()
	out, err := report.HTMLHistory(doc, report.HTMLHistoryOptions{})
	require.NoError(t, err)

	markup := string(out)
	assert.True(t, strings.HasPrefix(markup, "<!DOCTYPE html>"), "HTML output must start with a doctype")
	assert.Contains(t, markup, "<style>")
	assert.Contains(t, markup, historyDataOpen)
	assert.Contains(t, markup, "<title>debt history viewer</title>")
	assert.Contains(t, markup, "Reset zoom")
	assert.Contains(t, markup, "Reset view")
	assert.Contains(t, markup, "Download view CSV")
	assert.Contains(t, markup, "author_date")
	assert.Contains(t, markup, "commit_index")

	// Everything is inline: no external scripts, stylesheets, imports or CDNs.
	for _, banned := range []string{`src="http`, `href="http`, `@import`, `//cdn`, `url(http`, `<link `} {
		assert.NotContains(t, markup, banned, "HTML viewer must not reference external resources")
	}

	// Commit metadata cannot break out of the embedded JSON script element.
	assert.Equal(t, 2, strings.Count(markup, "</script>"), "only the data and viewer script elements should close")
	assert.NotContains(t, markup, `</script><script>alert("x")`)
	assert.Contains(t, markup, `\u003c/script\u003e`)

	// The embedded payload is exactly the canonical sorted history document.
	raw, embedded := extractEmbeddedHistory(t, out)
	var expected history.Document
	copied, err := json.Marshal(doc)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(copied, &expected))
	history.SortDocument(&expected)
	wantJSON, err := json.Marshal(expected)
	require.NoError(t, err)
	assert.Equal(t, string(wantJSON), raw, "embedded data must equal the canonical sorted history document")
	assert.Equal(t, expected.SchemaVersion, embedded.SchemaVersion)
	assert.Equal(t, expected.Range.SampledCommits, embedded.Range.SampledCommits)
	require.Len(t, embedded.Points, 2)
	assert.Equal(t, doc.Points[0].Subject, embedded.Points[0].Subject)

	// Unknown measurements stay null in the payload, never zero.
	assert.Contains(t, raw, `"density":null`, "unknown metric values must remain null in embedded data")
	assert.Contains(t, raw, `"confidence":null`)

	// Deterministic bytes across repeated renders, including axis ordering.
	reordered := doc
	reordered.Points = append([]history.Point(nil), doc.Points...)
	reordered.Points[0].Axes = append([]history.AxisPoint(nil), doc.Points[0].Axes...)
	for i, j := 0, len(reordered.Points[0].Axes)-1; i < j; i, j = i+1, j-1 {
		reordered.Points[0].Axes[i], reordered.Points[0].Axes[j] = reordered.Points[0].Axes[j], reordered.Points[0].Axes[i]
	}
	out2, err := report.HTMLHistory(reordered, report.HTMLHistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, out, out2, "same history document must render byte-identically")
}

func TestHTMLHistoryInitialViewOptionsAndValidation(t *testing.T) {
	doc := htmlTestDocument()
	out, err := report.HTMLHistory(doc, report.HTMLHistoryOptions{
		Axis:   model.AxisComprehension,
		Metric: history.MetricMass,
	})
	require.NoError(t, err)
	markup := string(out)
	assert.Contains(t, markup, `data-initial-axis="comprehension"`)
	assert.Contains(t, markup, `data-initial-metric="mass"`)
	assert.Contains(t, markup, `data-initial-x="commit_index"`)
	assert.Contains(t, markup, `<option value="mass" selected>`)
	assert.Contains(t, markup, `<input type="checkbox" name="axis" value="comprehension" checked>`)
	assert.NotContains(t, markup, `<input type="checkbox" name="axis" value="coupling" checked>`)

	_, err = report.HTMLHistory(doc, report.HTMLHistoryOptions{Axis: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown axis")
	_, err = report.HTMLHistory(doc, report.HTMLHistoryOptions{Metric: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown metric")
	assert.NoError(t, report.HTMLHistoryOptions{Axis: model.AxisComprehension, Metric: history.MetricSystemic}.Validate())
}

func TestHTMLHistoryEmptyUnknownAndMalformedDocument(t *testing.T) {
	empty, err := report.HTMLHistory(history.Document{}, report.HTMLHistoryOptions{})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(empty), "<!DOCTYPE html>"))
	raw, doc := extractEmbeddedHistory(t, empty)
	assert.Equal(t, "[]", mustRawField(t, raw, "points"))
	assert.Equal(t, "[]", mustRawField(t, raw, "trends"))
	assert.Equal(t, "[]", mustRawField(t, raw, "events"))
	assert.Empty(t, doc.Points)
	assert.Empty(t, doc.Trends)
	assert.Empty(t, doc.Events)

	// Unknown axes, nil metrics, missing subjects and HTML-looking metadata
	// render safely and deterministically.
	weird := history.Document{
		SchemaVersion: history.SchemaVersion,
		ToolVersion:   `<img src=x onerror=alert(1)>`,
		ConfigHash:    `cfg & "quotes"`,
		Points: []history.Point{
			{Index: 0, CommitIndex: 0, Commit: "aaaa"},
			{
				Index:       1,
				CommitIndex: 1,
				Commit:      "bbbb",
				Subject:     "plain",
				Axes: []history.AxisPoint{
					{Axis: model.AxisComprehension, Status: model.AxisStatusLowConfidence, Density: floatPtr(0.25)},
					{Axis: "not-an-axis", Status: model.AxisStatusUnknown},
				},
			},
		},
	}
	out1, err := report.HTMLHistory(weird, report.HTMLHistoryOptions{})
	require.NoError(t, err)
	out2, err := report.HTMLHistory(weird, report.HTMLHistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, out1, out2)
	markup := string(out1)
	assert.Contains(t, markup, "&lt;img src=x onerror=alert(1)&gt;")
	assert.NotContains(t, markup, "<img src=x")
	assert.Contains(t, markup, "cfg &amp; &#34;quotes&#34;")
	raw, got := extractEmbeddedHistory(t, out1)
	assert.Contains(t, raw, `"density":null`)
	assert.Len(t, got.Points, 2)
	assert.Empty(t, got.Points[0].Axes)
}

func mustRawField(t *testing.T, raw, field string) string {
	t.Helper()
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(raw), &obj))
	v, ok := obj[field]
	require.True(t, ok, "field %q must be present", field)
	return string(v)
}
