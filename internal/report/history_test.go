package report_test

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
)

var csvDefaultHeader = []string{
	"point_index", "commit_index", "axis", "status", "density", "mass", "systemic",
	"coverage", "confidence", "eligible_units", "measured_units", "unknown_units",
	"files_changed", "renames", "commit", "author_date", "subject",
}

func floatPtr(v float64) *float64 {
	return &v
}

func csvTestAxisPoints(density, mass float64, reverse bool) []history.AxisPoint {
	order := make([]string, len(model.Axes))
	copy(order, model.Axes)
	if reverse {
		for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
			order[i], order[j] = order[j], order[i]
		}
	}
	out := make([]history.AxisPoint, 0, len(order))
	for _, axis := range order {
		if axis == model.AxisComprehension {
			out = append(out, history.AxisPoint{
				Axis:          axis,
				Status:        model.AxisStatusMeasured,
				Density:       floatPtr(density),
				Mass:          floatPtr(mass),
				Coverage:      0.75,
				Confidence:    floatPtr(0.9),
				EligibleUnits: 4,
				MeasuredUnits: 3,
				UnknownUnits:  1,
			})
			continue
		}
		out = append(out, history.AxisPoint{
			Axis:         axis,
			Status:       model.AxisStatusUnknown,
			UnknownUnits: 2,
		})
	}
	return out
}

func csvTestDocument() history.Document {
	return history.Document{
		SchemaVersion: history.SchemaVersion,
		Points: []history.Point{
			{
				Index:        0,
				CommitIndex:  0,
				Commit:       "aaaa",
				AuthorDate:   "2024-01-01T00:00:00Z",
				Subject:      "fix: handle a, b \"quoted\"\nand newline",
				FilesChanged: 2,
				Renames:      1,
				Axes:         csvTestAxisPoints(0.125, 2, true),
			},
			{
				Index:        1,
				CommitIndex:  3,
				Commit:       "bbbb",
				AuthorDate:   "2024-01-02T00:00:00Z",
				Subject:      "feat: second",
				FilesChanged: 1,
				Renames:      0,
				Axes:         csvTestAxisPoints(0.5, 4, false),
			},
		},
	}
}

func parseCSV(t *testing.T, data []byte) [][]string {
	t.Helper()
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	require.NoError(t, err)
	return records
}

func TestCSVHistoryHeaderOrderQuotingAndUnknowns(t *testing.T) {
	doc := csvTestDocument()
	data, err := report.CSVHistory(doc, report.CSVHistoryOptions{})
	require.NoError(t, err)
	assert.True(t, bytes.HasSuffix(data, []byte("\n")), "CSV output must be newline-terminated")
	assert.Contains(t, string(data), "\"fix: handle a, b \"\"quoted\"\"\nand newline\"",
		"commas, quotes and newlines in subject must be RFC 4180 quoted")

	records := parseCSV(t, data)
	require.NotEmpty(t, records)
	assert.Equal(t, csvDefaultHeader, records[0])
	require.Len(t, records, 1+2*len(model.Axes))

	// Rows are ordered by point order, then fixed model.Axes order, even when
	// the input point lists its axes in a different order.
	for pointIdx := range doc.Points {
		for axisIdx, axis := range model.Axes {
			row := records[1+pointIdx*len(model.Axes)+axisIdx]
			require.Len(t, row, len(csvDefaultHeader))
			assert.Equal(t, strconv.Itoa(pointIdx), row[0])
			assert.Equal(t, strconv.Itoa(doc.Points[pointIdx].CommitIndex), row[1])
			assert.Equal(t, axis, row[2])
		}
	}

	compRow := records[1+model.AxisIndex(model.AxisComprehension)]
	assert.Equal(t, "measured", compRow[3])
	assert.Equal(t, "0.125", compRow[4])
	assert.Equal(t, "2", compRow[5])
	assert.Equal(t, "", compRow[6], "nil systemic must be an empty cell, never 0")
	assert.Equal(t, "0.75", compRow[7])
	assert.Equal(t, "0.9", compRow[8])
	assert.Equal(t, "4", compRow[9])
	assert.Equal(t, "3", compRow[10])
	assert.Equal(t, "1", compRow[11])
	assert.Equal(t, "2", compRow[12])
	assert.Equal(t, "1", compRow[13])
	assert.Equal(t, "aaaa", compRow[14])
	assert.Equal(t, "2024-01-01T00:00:00Z", compRow[15])
	assert.Equal(t, "fix: handle a, b \"quoted\"\nand newline", compRow[16])

	couplingRow := records[1+model.AxisIndex(model.AxisCoupling)]
	assert.Equal(t, "unknown", couplingRow[3])
	for _, idx := range []int{4, 5, 6, 8} {
		assert.Equal(t, "", couplingRow[idx], "unknown nil metric cell %d must be empty", idx)
	}
	assert.Equal(t, "0", couplingRow[7], "coverage remains the measured numeric field")
	assert.Equal(t, "2", couplingRow[11])

	secondComp := records[1+len(model.Axes)+model.AxisIndex(model.AxisComprehension)]
	assert.Equal(t, "1", secondComp[0])
	assert.Equal(t, "3", secondComp[1])
	assert.Equal(t, "0.5", secondComp[4])
	assert.Equal(t, "4", secondComp[5])
	assert.Equal(t, "feat: second", secondComp[16])
}

func TestCSVHistoryMetricAndAxisFilters(t *testing.T) {
	doc := csvTestDocument()

	for _, metric := range []string{history.MetricDensity, history.MetricMass, history.MetricSystemic} {
		data, err := report.CSVHistory(doc, report.CSVHistoryOptions{
			Axis:   model.AxisComprehension,
			Metric: metric,
		})
		require.NoError(t, err)
		records := parseCSV(t, data)
		expectedHeader := []string{
			"point_index", "commit_index", "axis", "status", metric,
			"coverage", "confidence", "eligible_units", "measured_units", "unknown_units",
			"files_changed", "renames", "commit", "author_date", "subject",
		}
		assert.Equal(t, expectedHeader, records[0])
		require.Len(t, records, 1+len(doc.Points))
		for _, row := range records[1:] {
			require.Len(t, row, len(expectedHeader))
			assert.Equal(t, model.AxisComprehension, row[2])
			assert.Equal(t, "measured", row[3])
		}
		switch metric {
		case history.MetricDensity:
			assert.Equal(t, "0.125", records[1][4], "selected metric must be column 5")
			assert.Equal(t, "0.5", records[2][4])
		case history.MetricMass:
			assert.Equal(t, "2", records[1][4], "selected metric must be column 5")
			assert.Equal(t, "4", records[2][4])
		case history.MetricSystemic:
			assert.Equal(t, "", records[1][4], "nil selected metric stays an empty cell")
			assert.Equal(t, "", records[2][4])
		}
	}

	// Axis-only filter keeps the default header and emits one row per point.
	axisData, err := report.CSVHistory(doc, report.CSVHistoryOptions{Axis: model.AxisCoupling})
	require.NoError(t, err)
	axisRecords := parseCSV(t, axisData)
	assert.Equal(t, csvDefaultHeader, axisRecords[0])
	require.Len(t, axisRecords, 1+len(doc.Points))
	for _, row := range axisRecords[1:] {
		assert.Equal(t, model.AxisCoupling, row[2])
		assert.Equal(t, "unknown", row[3])
	}

	// Metric-only filter emits every axis with the single metric column.
	metricData, err := report.CSVHistory(doc, report.CSVHistoryOptions{Metric: history.MetricDensity})
	require.NoError(t, err)
	metricRecords := parseCSV(t, metricData)
	require.Len(t, metricRecords, 1+len(doc.Points)*len(model.Axes))
	assert.Equal(t, history.MetricDensity, metricRecords[0][4])
	couplingRow := metricRecords[1+model.AxisIndex(model.AxisCoupling)]
	assert.Equal(t, "", couplingRow[4], "unknown metric cell is empty in metric-filtered mode")

	// Deterministic bytes across repeated renders.
	d1, err := report.CSVHistory(doc, report.CSVHistoryOptions{Axis: model.AxisComprehension, Metric: history.MetricDensity})
	require.NoError(t, err)
	d2, err := report.CSVHistory(doc, report.CSVHistoryOptions{Axis: model.AxisComprehension, Metric: history.MetricDensity})
	require.NoError(t, err)
	assert.Equal(t, d1, d2)

	// Validation errors and empty documents.
	_, err = report.CSVHistory(doc, report.CSVHistoryOptions{Axis: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown axis")
	_, err = report.CSVHistory(doc, report.CSVHistoryOptions{Metric: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown metric")
	assert.NoError(t, report.CSVHistoryOptions{Axis: model.AxisComprehension, Metric: history.MetricMass}.Validate())

	empty, err := report.CSVHistory(history.Document{}, report.CSVHistoryOptions{})
	require.NoError(t, err)
	assert.Equal(t, strings.Join(csvDefaultHeader, ",")+"\n", string(empty))
}
