// Package baseline creates and checks versioned debt baselines. A baseline
// stores the eight-axis vector (density, mass, systemic, coverage, confidence
// and unit counts) rather than a single opaque score, so checks report
// per-axis regressions, improvements, unknown axes and low-coverage backlog.
package baseline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Crystalix007/debt/internal/model"
)

// Schema identifiers and defaults.
const (
	SchemaVersion      = "debt.baseline/v1"
	CheckSchemaVersion = "debt.baseline-check/v1"
	DefaultPath        = ".debt-baseline.json"
	DefaultTolerance   = 0.01
)

// AxisBaseline is one axis of the stored vector.
type AxisBaseline struct {
	Axis          string   `json:"axis"`
	Status        string   `json:"status"`
	Density       *float64 `json:"density"`
	Mass          *float64 `json:"mass"`
	Systemic      *float64 `json:"systemic"`
	Coverage      float64  `json:"coverage"`
	Confidence    *float64 `json:"confidence"`
	EligibleUnits int      `json:"eligible_units"`
	MeasuredUnits int      `json:"measured_units"`
	UnknownUnits  int      `json:"unknown_units"`
}

// Baseline is the canonical versioned baseline document.
type Baseline struct {
	SchemaVersion string         `json:"schema_version"`
	ToolVersion   string         `json:"tool_version"`
	ConfigHash    string         `json:"config_hash"`
	RepoVCS       string         `json:"repo_vcs"`
	RepoCommit    string         `json:"repo_commit,omitempty"`
	Units         int            `json:"units"`
	Axes          []AxisBaseline `json:"axes"`
}

// Options controls a baseline check.
type Options struct {
	Tolerance     float64
	CoverageFloor float64
}

// Finding is one axis-level regression or backlog item.
type Finding struct {
	Axis     string   `json:"axis"`
	Metric   string   `json:"metric"`
	Kind     string   `json:"kind"`
	Baseline *float64 `json:"baseline,omitempty"`
	Current  *float64 `json:"current,omitempty"`
	Delta    *float64 `json:"delta,omitempty"`
	Reason   string   `json:"reason"`
}

// AxisComparison is the per-axis vector comparison.
type AxisComparison struct {
	Axis             string   `json:"axis"`
	Result           string   `json:"result"`
	BaselineStatus   string   `json:"baseline_status"`
	CurrentStatus    string   `json:"current_status"`
	BaselineDensity  *float64 `json:"baseline_density"`
	CurrentDensity   *float64 `json:"current_density"`
	DensityDelta     *float64 `json:"density_delta"`
	BaselineMass     *float64 `json:"baseline_mass"`
	CurrentMass      *float64 `json:"current_mass"`
	MassDelta        *float64 `json:"mass_delta"`
	BaselineSystemic *float64 `json:"baseline_systemic"`
	CurrentSystemic  *float64 `json:"current_systemic"`
	SystemicDelta    *float64 `json:"systemic_delta"`
	BaselineCoverage float64  `json:"baseline_coverage"`
	CurrentCoverage  float64  `json:"current_coverage"`
	CoverageDelta    float64  `json:"coverage_delta"`
	BaselineConf     *float64 `json:"baseline_confidence"`
	CurrentConf      *float64 `json:"current_confidence"`
	Reasons          []string `json:"reasons"`
}

// CheckDocument is the deterministic baseline check result.
type CheckDocument struct {
	SchemaVersion  string           `json:"schema_version"`
	ToolVersion    string           `json:"tool_version"`
	ConfigHash     string           `json:"config_hash"`
	BaselineCommit string           `json:"baseline_commit,omitempty"`
	CurrentCommit  string           `json:"current_commit,omitempty"`
	BaselineTool   string           `json:"baseline_tool_version"`
	Tolerance      float64          `json:"tolerance"`
	CoverageFloor  float64          `json:"coverage_floor"`
	Passed         bool             `json:"passed"`
	Axes           []AxisComparison `json:"axes"`
	Regressions    []Finding        `json:"regressions"`
	Backlog        []Finding        `json:"backlog"`
	Unknowns       []string         `json:"unknowns"`
}

const (
	ResultPass           = "pass"
	ResultImprovement    = "improvement"
	ResultNewMeasurement = "new_measurement"
	ResultBacklog        = "backlog"
	ResultRegression     = "regression"
	ResultUnknown        = "unknown"
)

// Finding kinds.
const (
	KindDensityRegression  = "density_regression"
	KindMassRegression     = "mass_regression"
	KindSystemicRegression = "systemic_regression"
	KindCoverageRegression = "coverage_regression"
	KindUnknownRegression  = "unknown_regression"
)

// FromReport builds a baseline from a deterministic report.
func FromReport(rep *model.Report) Baseline {
	axes := make([]AxisBaseline, 0, len(rep.Axes))
	for _, a := range rep.Axes {
		axes = append(axes, AxisBaseline{
			Axis:          a.Axis,
			Status:        a.Status,
			Density:       copyPtr(a.Density),
			Mass:          copyPtr(a.Mass),
			Systemic:      copyPtr(a.Systemic),
			Coverage:      a.Coverage,
			Confidence:    copyPtr(a.Confidence),
			EligibleUnits: a.EligibleUnits,
			MeasuredUnits: a.MeasuredUnits,
			UnknownUnits:  a.UnknownUnits,
		})
	}
	sort.SliceStable(axes, func(i, j int) bool {
		return model.AxisIndex(axes[i].Axis) < model.AxisIndex(axes[j].Axis)
	})
	return Baseline{
		SchemaVersion: SchemaVersion,
		ToolVersion:   rep.ToolVersion,
		ConfigHash:    rep.ConfigHash,
		RepoVCS:       rep.Repo.VCS,
		RepoCommit:    rep.Repo.Commit,
		Units:         len(rep.Units),
		Axes:          axes,
	}
}

func copyPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Validate checks baseline invariants.
func Validate(b Baseline) error {
	if b.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unexpected baseline schema version %q", b.SchemaVersion)
	}
	if b.ToolVersion == "" || b.ConfigHash == "" {
		return fmt.Errorf("baseline missing tool/config version")
	}
	seen := make(map[string]bool, len(b.Axes))
	for _, a := range b.Axes {
		if !model.IsAxis(a.Axis) {
			return fmt.Errorf("baseline has unknown axis %q", a.Axis)
		}
		if seen[a.Axis] {
			return fmt.Errorf("baseline has duplicate axis %q", a.Axis)
		}
		seen[a.Axis] = true
		if a.Coverage < 0 || a.Coverage > 1 {
			return fmt.Errorf("baseline axis %s coverage %v out of [0,1]", a.Axis, a.Coverage)
		}
	}
	return nil
}

// MarshalJSON renders a baseline deterministically.
func Marshal(b Baseline) ([]byte, error) {
	sort.SliceStable(b.Axes, func(i, j int) bool {
		return model.AxisIndex(b.Axes[i].Axis) < model.AxisIndex(b.Axes[j].Axis)
	})
	if b.Axes == nil {
		b.Axes = []AxisBaseline{}
	}
	if err := Validate(b); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Save writes a baseline to file atomically enough for local use (temp+rename).
func Save(file string, b Baseline) error {
	data, err := Marshal(b)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(file); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Load reads and validates a baseline file.
func Load(file string) (*Baseline, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var b Baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse baseline %s: %w", file, err)
	}
	if err := Validate(b); err != nil {
		return nil, fmt.Errorf("baseline %s: %w", file, err)
	}
	return &b, nil
}

// Check compares a fresh report against a stored baseline. It returns a
// CheckDocument; callers exit nonzero when !doc.Passed.
func Check(base Baseline, current *model.Report, opts Options) (*CheckDocument, error) {
	if err := Validate(base); err != nil {
		return nil, err
	}
	if opts.Tolerance < 0 {
		return nil, fmt.Errorf("tolerance must be non-negative")
	}
	if opts.CoverageFloor < 0 || opts.CoverageFloor > 1 {
		return nil, fmt.Errorf("coverage floor must be in [0,1]")
	}
	if base.ToolVersion != current.ToolVersion {
		return nil, fmt.Errorf("baseline tool_version %q does not match current %q; recreate the baseline", base.ToolVersion, current.ToolVersion)
	}
	if base.ConfigHash != current.ConfigHash {
		return nil, fmt.Errorf("baseline config_hash %s does not match current %s; recreate the baseline", base.ConfigHash, current.ConfigHash)
	}
	curByAxis := make(map[string]AxisBaseline, len(current.Axes))
	for _, a := range current.Axes {
		curByAxis[a.Axis] = AxisBaseline{
			Axis:          a.Axis,
			Status:        a.Status,
			Density:       copyPtr(a.Density),
			Mass:          copyPtr(a.Mass),
			Systemic:      copyPtr(a.Systemic),
			Coverage:      a.Coverage,
			Confidence:    copyPtr(a.Confidence),
			EligibleUnits: a.EligibleUnits,
			MeasuredUnits: a.MeasuredUnits,
			UnknownUnits:  a.UnknownUnits,
		}
	}
	baseByAxis := make(map[string]AxisBaseline, len(base.Axes))
	for _, a := range base.Axes {
		baseByAxis[a.Axis] = a
	}
	doc := &CheckDocument{
		SchemaVersion:  CheckSchemaVersion,
		ToolVersion:    current.ToolVersion,
		ConfigHash:     current.ConfigHash,
		BaselineCommit: base.RepoCommit,
		CurrentCommit:  current.Repo.Commit,
		BaselineTool:   base.ToolVersion,
		Tolerance:      model.Round6(opts.Tolerance),
		CoverageFloor:  model.Round6(opts.CoverageFloor),
		Passed:         true,
		Axes:           []AxisComparison{},
		Regressions:    []Finding{},
		Backlog:        []Finding{},
		Unknowns:       []string{},
	}
	for _, axis := range model.Axes {
		b, bok := baseByAxis[axis]
		c, cok := curByAxis[axis]
		if !bok && !cok {
			continue
		}
		if !bok {
			b = AxisBaseline{Axis: axis, Status: model.AxisStatusUnknown}
		}
		if !cok {
			c = AxisBaseline{Axis: axis, Status: model.AxisStatusUnknown}
		}
		comp, regs, backlog, unknownReason := compareAxis(b, c, opts)
		doc.Axes = append(doc.Axes, comp)
		doc.Regressions = append(doc.Regressions, regs...)
		doc.Backlog = append(doc.Backlog, backlog...)
		if unknownReason != "" {
			doc.Unknowns = append(doc.Unknowns, unknownReason)
		}
	}
	doc.Passed = len(doc.Regressions) == 0
	return doc, nil
}

func compareAxis(b, c AxisBaseline, opts Options) (AxisComparison, []Finding, []Finding, string) {
	comp := AxisComparison{
		Axis:             b.Axis,
		BaselineStatus:   b.Status,
		CurrentStatus:    c.Status,
		BaselineDensity:  copyPtr(b.Density),
		CurrentDensity:   copyPtr(c.Density),
		BaselineMass:     copyPtr(b.Mass),
		CurrentMass:      copyPtr(c.Mass),
		BaselineSystemic: copyPtr(b.Systemic),
		CurrentSystemic:  copyPtr(c.Systemic),
		BaselineCoverage: b.Coverage,
		CurrentCoverage:  c.Coverage,
		CoverageDelta:    model.Round6(c.Coverage - b.Coverage),
		BaselineConf:     copyPtr(b.Confidence),
		CurrentConf:      copyPtr(c.Confidence),
		Reasons:          []string{},
	}
	comp.DensityDelta = deltaPtr(b.Density, c.Density)
	comp.MassDelta = deltaPtr(b.Mass, c.Mass)
	comp.SystemicDelta = deltaPtr(b.Systemic, c.Systemic)

	bUnknown := b.Status == model.AxisStatusUnknown || b.Density == nil
	cUnknown := c.Status == model.AxisStatusUnknown || c.Density == nil
	var regs, backlog []Finding
	unknownReason := ""

	if cUnknown {
		if bUnknown {
			comp.Result = ResultUnknown
			comp.Reasons = append(comp.Reasons, "axis is unknown in baseline and current scan")
			unknownReason = b.Axis + ": unknown in baseline and current scan"
			return comp, regs, backlog, unknownReason
		}
		comp.Result = ResultRegression
		reason := "axis was measured in baseline but is unknown in current scan (missing measurement is not low debt)"
		comp.Reasons = append(comp.Reasons, reason)
		regs = append(regs, Finding{
			Axis:     b.Axis,
			Metric:   "status",
			Kind:     KindUnknownRegression,
			Baseline: b.Density,
			Current:  nil,
			Reason:   reason,
		})
		return comp, regs, backlog, unknownReason
	}
	if bUnknown {
		comp.Result = ResultNewMeasurement
		comp.Reasons = append(comp.Reasons, "axis is newly measured in current scan")
		return comp, regs, backlog, unknownReason
	}

	// Both measured. Coverage is a measurement-integrity gate: a coverage drop
	// beyond tolerance (or crossing below the floor) is a regression.
	crossingFloor := b.Coverage >= opts.CoverageFloor && c.Coverage < opts.CoverageFloor
	if b.Coverage-c.Coverage > opts.Tolerance || crossingFloor {
		reason := fmt.Sprintf("coverage dropped %.6f -> %.6f (tolerance %.6f, floor %.3f)", b.Coverage, c.Coverage, opts.Tolerance, opts.CoverageFloor)
		comp.Reasons = append(comp.Reasons, reason)
		regs = append(regs, Finding{
			Axis:     b.Axis,
			Metric:   "coverage",
			Kind:     KindCoverageRegression,
			Baseline: model.FloatPtr(b.Coverage),
			Current:  model.FloatPtr(c.Coverage),
			Delta:    model.FloatPtr(c.Coverage - b.Coverage),
			Reason:   reason,
		})
	}
	lowCoverage := c.Coverage < opts.CoverageFloor || c.Status == model.AxisStatusLowConfidence
	checkMetric := func(metric string, bv, cv *float64, kind string) {
		if bv == nil && cv == nil {
			return
		}
		if bv != nil && cv == nil {
			reason := fmt.Sprintf("%s became unknown in current scan", metric)
			comp.Reasons = append(comp.Reasons, reason)
			if lowCoverage {
				backlog = append(backlog, Finding{Axis: b.Axis, Metric: metric, Kind: kind, Baseline: copyPtr(bv), Reason: reason})
			} else {
				regs = append(regs, Finding{Axis: b.Axis, Metric: metric, Kind: kind, Baseline: copyPtr(bv), Reason: reason})
			}
			return
		}
		if bv == nil {
			comp.Reasons = append(comp.Reasons, fmt.Sprintf("%s newly measured %.6f", metric, *cv))
			if comp.Result == "" {
				comp.Result = ResultNewMeasurement
			}
			return
		}
		delta := *cv - *bv
		if delta > opts.Tolerance {
			reason := fmt.Sprintf("%s regressed %.6f -> %.6f (%+.6f > tolerance %.6f)", metric, *bv, *cv, delta, opts.Tolerance)
			if lowCoverage {
				reason += "; low coverage, recorded in backlog"
				comp.Reasons = append(comp.Reasons, reason)
				backlog = append(backlog, Finding{
					Axis: b.Axis, Metric: metric, Kind: kind,
					Baseline: copyPtr(bv), Current: copyPtr(cv), Delta: model.FloatPtr(delta), Reason: reason,
				})
			} else {
				comp.Reasons = append(comp.Reasons, reason)
				regs = append(regs, Finding{
					Axis: b.Axis, Metric: metric, Kind: kind,
					Baseline: copyPtr(bv), Current: copyPtr(cv), Delta: model.FloatPtr(delta), Reason: reason,
				})
			}
		} else if delta < -opts.Tolerance {
			comp.Reasons = append(comp.Reasons, fmt.Sprintf("%s improved %.6f -> %.6f (%+.6f)", metric, *bv, *cv, delta))
			if comp.Result == "" {
				comp.Result = ResultImprovement
			}
		}
	}
	checkMetric("density", b.Density, c.Density, KindDensityRegression)
	checkMetric("mass", b.Mass, c.Mass, KindMassRegression)
	checkMetric("systemic", b.Systemic, c.Systemic, KindSystemicRegression)

	switch {
	case len(regs) > 0:
		comp.Result = ResultRegression
	case len(backlog) > 0:
		comp.Result = ResultBacklog
	case comp.Result == "":
		comp.Result = ResultPass
	}
	if len(comp.Reasons) == 0 {
		comp.Reasons = append(comp.Reasons, "no change beyond tolerance")
	}
	return comp, regs, backlog, unknownReason
}

func deltaPtr(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}
	return model.FloatPtr(*b - *a)
}

// JSON renders a check document as deterministic JSON.
func JSON(d CheckDocument) ([]byte, error) {
	if d.Axes == nil {
		d.Axes = []AxisComparison{}
	}
	if d.Regressions == nil {
		d.Regressions = []Finding{}
	}
	if d.Backlog == nil {
		d.Backlog = []Finding{}
	}
	if d.Unknowns == nil {
		d.Unknowns = []string{}
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func ptrStr(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%.3f", *p)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// Text renders a check document for humans.
func Text(d CheckDocument) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt baseline check (%s)\n", d.SchemaVersion)
	fmt.Fprintf(&b, "result: %s  tolerance=%.6f  coverage_floor=%.3f\n", map[bool]string{true: "PASS", false: "FAIL"}[d.Passed], d.Tolerance, d.CoverageFloor)
	fmt.Fprintf(&b, "baseline: tool=%s commit=%s  current: tool=%s commit=%s\n",
		d.BaselineTool, d.BaselineCommit, d.ToolVersion, d.CurrentCommit)
	b.WriteString("\naxes:\n")
	fmt.Fprintf(&b, "  %-14s %-16s %8s %8s %10s %8s %10s %10s\n",
		"axis", "result", "base_den", "cur_den", "density_d", "base_cov", "cur_cov", "cov_d")
	for _, a := range d.Axes {
		fmt.Fprintf(&b, "  %-14s %-16s %8s %8s %10s %8.3f %8.3f %10.3f\n",
			a.Axis, a.Result, ptrStr(a.BaselineDensity), ptrStr(a.CurrentDensity), ptrStr(a.DensityDelta),
			a.BaselineCoverage, a.CurrentCoverage, a.CoverageDelta)
	}
	fmt.Fprintf(&b, "\nregressions: %d\n", len(d.Regressions))
	for _, f := range d.Regressions {
		fmt.Fprintf(&b, "  [%s] %s/%s: %s\n", f.Kind, f.Axis, f.Metric, f.Reason)
	}
	fmt.Fprintf(&b, "backlog (low coverage, not failing): %d\n", len(d.Backlog))
	for _, f := range d.Backlog {
		fmt.Fprintf(&b, "  [%s] %s/%s: %s\n", f.Kind, f.Axis, f.Metric, f.Reason)
	}
	fmt.Fprintf(&b, "unknowns: %d\n", len(d.Unknowns))
	for _, u := range d.Unknowns {
		fmt.Fprintf(&b, "  %s\n", u)
	}
	return b.String()
}
