package model

import "sort"

// RevSummary identifies one revision in a diff report.
type RevSummary struct {
	Rev    string `json:"rev"`
	Commit string `json:"commit,omitempty"`
}

// AxisDelta compares one axis between two revisions. Pointers are nil when the
// corresponding revision had no measurement for that axis.
type AxisDelta struct {
	Axis         string   `json:"axis"`
	Base         *float64 `json:"base"`
	Head         *float64 `json:"head"`
	Delta        *float64 `json:"delta"`
	BaseCoverage float64  `json:"base_coverage"`
	HeadCoverage float64  `json:"head_coverage"`
	BaseMass     *float64 `json:"base_mass"`
	HeadMass     *float64 `json:"head_mass"`
	DeltaMass    *float64 `json:"delta_mass"`
}

// UnitChange records a per-unit axis severity change between revisions.
type UnitChange struct {
	UnitID string   `json:"unit_id"`
	Kind   UnitKind `json:"kind"`
	Path   string   `json:"path,omitempty"`
	Axis   string   `json:"axis"`
	Base   float64  `json:"base"`
	Head   float64  `json:"head"`
	Delta  float64  `json:"delta"`
}

// DiffReport is the deterministic comparison of two revision scans.
type DiffReport struct {
	SchemaVersion string       `json:"schema_version"`
	ToolVersion   string       `json:"tool_version"`
	ConfigHash    string       `json:"config_hash"`
	Base          RevSummary   `json:"base"`
	Head          RevSummary   `json:"head"`
	Axes          []AxisDelta  `json:"axes"`
	UnitsAdded    []string     `json:"units_added"`
	UnitsRemoved  []string     `json:"units_removed"`
	Worsened      []UnitChange `json:"worsened"`
	Improved      []UnitChange `json:"improved"`
}

// SortDiffReport puts a diff report into canonical order.
func SortDiffReport(d *DiffReport) {
	if d.Axes == nil {
		d.Axes = []AxisDelta{}
	}
	sort.SliceStable(d.Axes, func(i, j int) bool {
		return AxisIndex(d.Axes[i].Axis) < AxisIndex(d.Axes[j].Axis)
	})
	if d.UnitsAdded == nil {
		d.UnitsAdded = []string{}
	}
	sort.Strings(d.UnitsAdded)
	if d.UnitsRemoved == nil {
		d.UnitsRemoved = []string{}
	}
	sort.Strings(d.UnitsRemoved)
	sortChanges := func(s []UnitChange) {
		sort.SliceStable(s, func(i, j int) bool {
			if s[i].Axis != s[j].Axis {
				return AxisIndex(s[i].Axis) < AxisIndex(s[j].Axis)
			}
			if s[i].Delta != s[j].Delta {
				if s[i].Delta < 0 {
					return true
				}
				if s[j].Delta < 0 {
					return false
				}
				return s[i].Delta > s[j].Delta
			}
			return s[i].UnitID < s[j].UnitID
		})
	}
	if d.Worsened == nil {
		d.Worsened = []UnitChange{}
	}
	if d.Improved == nil {
		d.Improved = []UnitChange{}
	}
	sortChanges(d.Worsened)
	sortChanges(d.Improved)
}
