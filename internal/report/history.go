package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
)

// JSONHistory renders a history document as deterministic JSON.
func JSONHistory(d history.Document) ([]byte, error) {
	history.SortDocument(&d)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// TextHistory renders a history document for humans.
func TextHistory(d history.Document) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt history (%s)\n", d.SchemaVersion)
	fmt.Fprintf(&b, "tool: %s  config: %s\n", d.ToolVersion, d.ConfigHash)
	fmt.Fprintf(&b, "range: from=%s to=%s total_commits=%d sampled=%d stride=%d full_history=%s\n",
		d.Range.FromCommit, d.Range.ToCommit, d.Range.TotalCommits, d.Range.SampledCommits, d.Range.Stride, boolStr(d.Range.FullHistory))
	b.WriteString("\npoints:\n")
	if len(d.Points) == 0 {
		b.WriteString("  (none)\n")
	} else {
		fmt.Fprintf(&b, "  %4s %10s %8s %8s  %s\n", "idx", "commit", "files", "renames", "density by axis")
		axesHeader := make([]string, 0, len(d.Points[0].Axes))
		for _, a := range d.Points[0].Axes {
			axesHeader = append(axesHeader, a.Axis)
		}
		fmt.Fprintf(&b, "  %4s %10s %8s %8s  %s\n", "", "", "", "", strings.Join(axesHeader, ","))
		for _, p := range d.Points {
			densities := make([]string, 0, len(p.Axes))
			for _, a := range p.Axes {
				densities = append(densities, ptrStr(a.Density))
			}
			fmt.Fprintf(&b, "  %4d %10s %8d %8d  %s\n",
				p.Index, shortSHA(p.Commit), p.FilesChanged, p.Renames, strings.Join(densities, ","))
		}
	}
	b.WriteString("\ntrends:\n")
	if len(d.Trends) == 0 {
		b.WriteString("  (none)\n")
	} else {
		fmt.Fprintf(&b, "  %-14s %-10s %-17s %6s %10s %10s %10s %12s\n",
			"axis", "metric", "status", "points", "slope", "ci_low", "ci_high", "median_delta")
		for _, t := range d.Trends {
			fmt.Fprintf(&b, "  %-14s %-10s %-17s %6d %10s %10s %10s %12s\n",
				t.Axis, t.Metric, t.Status, t.Points,
				ptrStr(t.Slope), ptrStr(t.SlopeCILow), ptrStr(t.SlopeCIHigh), ptrStr(t.MedianDelta))
		}
	}
	fmt.Fprintf(&b, "\nevents: %d\n", len(d.Events))
	for _, e := range d.Events {
		sign := "+"
		if e.Type == history.EventRetirement {
			sign = "-"
		}
		fmt.Fprintf(&b, "  %s index=%d commit=%s axis=%s metric=%s type=%s delta=%+.6f burst=%s\n",
			sign, e.Index, shortSHA(e.Commit), e.Axis, e.Metric, e.Type, e.Delta, boolStr(e.Burst))
	}
	return b.String()
}

func shortSHA(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

// CSVHistoryOptions selects optional row and metric filters for CSV output.
type CSVHistoryOptions struct {
	Axis   string // optional single axis ID; empty means all axes
	Metric string // optional metric column (density, mass or systemic); empty means all three
}

// Validate checks CSV options before an expensive history sweep.
func (o CSVHistoryOptions) Validate() error {
	return validateAxisMetric(o.Axis, o.Metric)
}

func validateAxisMetric(axis, metric string) error {
	if axis != "" && !model.IsAxis(axis) {
		return fmt.Errorf("unknown axis %q (valid: %v)", axis, model.Axes)
	}
	switch metric {
	case "", history.MetricDensity, history.MetricMass, history.MetricSystemic:
		return nil
	}
	return fmt.Errorf("unknown metric %q (valid: %s, %s, %s)", metric,
		history.MetricDensity, history.MetricMass, history.MetricSystemic)
}

var (
	csvHistoryPrefix         = []string{"point_index", "commit_index", "axis", "status"}
	csvHistoryDefaultMetrics = []string{"density", "mass", "systemic"}
	csvHistorySuffix         = []string{
		"coverage", "confidence", "eligible_units", "measured_units", "unknown_units",
		"files_changed", "renames", "commit", "author_date", "subject",
	}
)

// CSVHistory renders a history document as UTF-8 RFC 4180 CSV, one row per
// sampled point and axis in canonical model.Axes order. With Metric set, only
// that metric column is emitted so it always lands in column 5 (gnuplot
// `using 2:5`). Nil metric pointers render as empty cells, never 0.
func CSVHistory(d history.Document, opts CSVHistoryOptions) ([]byte, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	metrics := csvHistoryDefaultMetrics
	if opts.Metric != "" {
		metrics = []string{opts.Metric}
	}
	header := make([]string, 0, len(csvHistoryPrefix)+len(metrics)+len(csvHistorySuffix))
	header = append(header, csvHistoryPrefix...)
	header = append(header, metrics...)
	header = append(header, csvHistorySuffix...)

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, p := range d.Points {
		byAxis := make(map[string]history.AxisPoint, len(p.Axes))
		for _, a := range p.Axes {
			byAxis[a.Axis] = a
		}
		for _, axis := range model.Axes {
			if opts.Axis != "" && axis != opts.Axis {
				continue
			}
			a, ok := byAxis[axis]
			if !ok {
				continue
			}
			row := make([]string, 0, len(header))
			row = append(row,
				strconv.Itoa(p.Index),
				strconv.Itoa(p.CommitIndex),
				axis,
				a.Status,
			)
			for _, metric := range metrics {
				row = append(row, formatHistoryMetric(a, metric))
			}
			row = append(row,
				formatHistoryFloat(a.Coverage),
				formatHistoryOptFloat(a.Confidence),
				strconv.Itoa(a.EligibleUnits),
				strconv.Itoa(a.MeasuredUnits),
				strconv.Itoa(a.UnknownUnits),
				strconv.Itoa(p.FilesChanged),
				strconv.Itoa(p.Renames),
				p.Commit,
				p.AuthorDate,
				p.Subject,
			)
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func formatHistoryMetric(a history.AxisPoint, metric string) string {
	switch metric {
	case history.MetricDensity:
		return formatHistoryOptFloat(a.Density)
	case history.MetricMass:
		return formatHistoryOptFloat(a.Mass)
	case history.MetricSystemic:
		return formatHistoryOptFloat(a.Systemic)
	}
	return ""
}

func formatHistoryOptFloat(v *float64) string {
	if v == nil {
		return ""
	}
	return formatHistoryFloat(*v)
}

func formatHistoryFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}
