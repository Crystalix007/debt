package report

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Crystalix007/debt/internal/history"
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
