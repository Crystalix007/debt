// Package report renders the canonical model as deterministic JSON, text and
// Markdown. JSON is the wire contract; text and Markdown are renderings of the
// same model and carry no extra measurements.
package report

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/score"
	"github.com/Crystalix007/debt/internal/signals"
)

// JSON renders a report as canonical deterministic JSON with a trailing newline.
func JSON(r model.Report) ([]byte, error) {
	return model.CanonicalJSON(r)
}

// JSONDiff renders a diff report as deterministic JSON.
func JSONDiff(d model.DiffReport) ([]byte, error) {
	model.SortDiffReport(&d)
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// JSONExplain renders an explanation as deterministic JSON.
func JSONExplain(e score.Explanation) ([]byte, error) {
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// JSONMetrics renders signal definitions as deterministic JSON.
func JSONMetrics(defs []signals.SignalDef) ([]byte, error) {
	b, err := json.MarshalIndent(defs, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// JSONVersion renders version metadata as deterministic JSON.
func JSONVersion() ([]byte, error) {
	v := struct {
		ToolVersion       string `json:"tool_version"`
		SchemaVersion     string `json:"schema_version"`
		DiffSchemaVersion string `json:"diff_schema_version"`
		CompositeVersion  string `json:"composite_version"`
		ExplainVersion    string `json:"explain_schema_version"`
	}{
		ToolVersion:       model.ToolVersion,
		SchemaVersion:     model.SchemaVersion,
		DiffSchemaVersion: model.DiffSchemaVersion,
		CompositeVersion:  model.CompositeVersion,
		ExplainVersion:    score.ExplainSchemaVersion,
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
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

// Text renders a human-readable report.
func Text(r model.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt report (%s)\n", r.SchemaVersion)
	fmt.Fprintf(&b, "tool: %s  config: %s\n", r.ToolVersion, r.ConfigHash)
	if r.Repo.VCS == "git" {
		fmt.Fprintf(&b, "repo: vcs=git rev=%s commit=%s\n", r.Repo.Rev, r.Repo.Commit)
	} else {
		fmt.Fprintf(&b, "repo: vcs=none (no git history)\n")
	}
	fmt.Fprintf(&b, "snapshot: files=%d go_files=%d test_go_files=%d binaries=%d excluded=%d parse_failures=%d\n",
		r.Repo.Files, r.Repo.GoFiles, r.Repo.TestGoFiles, r.Repo.BinaryFiles, r.Repo.ExcludedFiles, r.Repo.ParseFailures)
	fmt.Fprintf(&b, "history: window=%d full_history=%s\n", r.Repo.HistoryWindow, boolStr(r.Repo.FullHistory))
	if r.LLM != nil {
		fmt.Fprintf(&b, "llm: enabled=%s available=%s (%s)\n", boolStr(r.LLM.Enabled), boolStr(r.LLM.Available), r.LLM.Note)
	}
	b.WriteString("\naxes:\n")
	fmt.Fprintf(&b, "  %-14s %-15s %8s %8s %8s %8s %8s %8s %8s %8s\n",
		"axis", "status", "coverage", "conf", "density", "mass", "systemic", "p50", "p90", "max")
	for _, a := range r.Axes {
		fmt.Fprintf(&b, "  %-14s %-15s %8.3f %8s %8s %8s %8s %8s %8s %8s\n",
			a.Axis, a.Status, a.Coverage, ptrStr(a.Confidence), ptrStr(a.Density), ptrStr(a.Mass),
			ptrStr(a.Systemic), ptrStr(a.P50), ptrStr(a.P90), ptrStr(a.Max))
	}
	if r.Composite != nil {
		fmt.Fprintf(&b, "\ncomposite (%s, human-only): value=%.3f coverage=%.3f confidence=%s\n",
			r.Composite.Version, r.Composite.Value, r.Composite.Coverage, ptrStr(r.Composite.Confidence))
		fmt.Fprintf(&b, "  note: %s\n", r.Composite.Note)
		b.WriteString("  weights:")
		for _, w := range r.Composite.Weights {
			fmt.Fprintf(&b, " %s=%.2f", w.Axis, w.Weight)
		}
		b.WriteString("\n")
	}
	b.WriteString("\ntargets:\n")
	if len(r.Targets) == 0 {
		b.WriteString("  (none)\n")
	} else {
		fmt.Fprintf(&b, "  %-14s %8s %8s %8s %8s %s\n", "axis", "priority", "severity", "exposure", "conf", "unit")
		for _, t := range r.Targets {
			fmt.Fprintf(&b, "  %-14s %8.3f %8.3f %8.3f %8.3f %s\n",
				t.Axis, t.Priority, t.Severity, t.Exposure, t.Confidence, t.UnitID)
		}
	}
	fmt.Fprintf(&b, "\nunknowns: %d\n", len(r.Unknowns))
	for _, u := range r.Unknowns {
		fmt.Fprintf(&b, "  [%s] %s on %s: %s\n", u.Axis, u.SignalID, u.UnitID, u.Reason)
	}
	return b.String()
}

// Markdown renders a Markdown report.
func Markdown(r model.Report) string {
	var b strings.Builder
	b.WriteString("# debt report\n\n")
	fmt.Fprintf(&b, "- Schema: `%s`\n- Tool: `%s`\n- Config: `%s`\n", r.SchemaVersion, r.ToolVersion, r.ConfigHash)
	if r.Repo.VCS == "git" {
		fmt.Fprintf(&b, "- Repository: `git` rev `%s` commit `%s`\n", r.Repo.Rev, r.Repo.Commit)
	} else {
		b.WriteString("- Repository: plain directory (no git history)\n")
	}
	fmt.Fprintf(&b, "- Snapshot: %d files, %d Go files (%d test), %d binaries, %d excluded, %d parse failures\n",
		r.Repo.Files, r.Repo.GoFiles, r.Repo.TestGoFiles, r.Repo.BinaryFiles, r.Repo.ExcludedFiles, r.Repo.ParseFailures)
	fmt.Fprintf(&b, "- History window: %d commits (full_history=%s)\n", r.Repo.HistoryWindow, boolStr(r.Repo.FullHistory))
	if r.LLM != nil {
		fmt.Fprintf(&b, "- LLM: enabled=%s available=%s — %s\n", boolStr(r.LLM.Enabled), boolStr(r.LLM.Available), r.LLM.Note)
	}
	b.WriteString("\n## Axes\n\n")
	axisColumns := []markdownColumn{
		{header: "Axis", align: alignLeft},
		{header: "Status", align: alignLeft},
		{header: "Coverage", align: alignRight},
		{header: "Confidence", align: alignRight},
		{header: "Density", align: alignRight},
		{header: "Mass", align: alignRight},
		{header: "Systemic", align: alignRight},
		{header: "P50", align: alignRight},
		{header: "P90", align: alignRight},
		{header: "Max", align: alignRight},
		{header: "Eligible", align: alignRight},
		{header: "Measured", align: alignRight},
		{header: "Unknown", align: alignRight},
	}
	axisRows := make([][]string, 0, len(r.Axes))
	for _, a := range r.Axes {
		axisRows = append(axisRows, []string{
			a.Axis, a.Status, fmt.Sprintf("%.3f", a.Coverage), ptrStr(a.Confidence), ptrStr(a.Density), ptrStr(a.Mass),
			ptrStr(a.Systemic), ptrStr(a.P50), ptrStr(a.P90), ptrStr(a.Max),
			fmt.Sprintf("%d", a.EligibleUnits), fmt.Sprintf("%d", a.MeasuredUnits), fmt.Sprintf("%d", a.UnknownUnits),
		})
	}
	b.WriteString(renderMarkdownTable(axisColumns, axisRows))
	if r.Composite != nil {
		b.WriteString("\n## Composite (human-only)\n\n")
		fmt.Fprintf(&b, "- Version: `%s`\n- Value: `%.3f`\n- Coverage: `%.3f`\n- Confidence: `%s`\n",
			r.Composite.Version, r.Composite.Value, r.Composite.Coverage, ptrStr(r.Composite.Confidence))
		b.WriteString("- Weights:")
		for _, w := range r.Composite.Weights {
			fmt.Fprintf(&b, " %s=%.2f", w.Axis, w.Weight)
		}
		b.WriteString("\n")
		fmt.Fprintf(&b, "- Note: %s\n", r.Composite.Note)
	}
	b.WriteString("\n## Targets\n\n")
	if len(r.Targets) == 0 {
		b.WriteString("_No positive-severity targets._\n")
	} else {
		columns := []markdownColumn{
			{header: "Axis", align: alignLeft},
			{header: "Priority", align: alignRight},
			{header: "Severity", align: alignRight},
			{header: "Exposure", align: alignRight},
			{header: "Confidence", align: alignRight},
			{header: "Coverage", align: alignRight},
			{header: "Unit", align: alignLeft},
			{header: "Signals", align: alignLeft},
		}
		rows := make([][]string, 0, len(r.Targets))
		for _, t := range r.Targets {
			rows = append(rows, []string{
				t.Axis, fmt.Sprintf("%.3f", t.Priority), fmt.Sprintf("%.3f", t.Severity),
				fmt.Sprintf("%.3f", t.Exposure), fmt.Sprintf("%.3f", t.Confidence), fmt.Sprintf("%.3f", t.Coverage),
				"`" + t.UnitID + "`", strings.Join(t.Signals, ", "),
			})
		}
		b.WriteString(renderMarkdownTable(columns, rows))
	}
	fmt.Fprintf(&b, "\n## Unknowns (%d)\n\n", len(r.Unknowns))
	if len(r.Unknowns) == 0 {
		b.WriteString("_None._\n")
	} else {
		columns := []markdownColumn{
			{header: "Axis", align: alignLeft},
			{header: "Signal", align: alignLeft},
			{header: "Unit", align: alignLeft},
			{header: "Reason", align: alignLeft},
		}
		rows := make([][]string, 0, len(r.Unknowns))
		for _, u := range r.Unknowns {
			rows = append(rows, []string{u.Axis, u.SignalID, "`" + u.UnitID + "`", u.Reason})
		}
		b.WriteString(renderMarkdownTable(columns, rows))
	}
	return b.String()
}

// TextExplain renders an explanation for humans.
func TextExplain(e score.Explanation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "unit: %s\n", e.Unit.ID)
	fmt.Fprintf(&b, "kind: %s  name: %s  path: %s", e.Unit.Kind, e.Unit.Name, e.Unit.Path)
	if e.Unit.StartLine > 0 {
		fmt.Fprintf(&b, "  lines: %d-%d", e.Unit.StartLine, e.Unit.EndLine)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "exposure: %.3f\n", e.Exposure)
	b.WriteString("\naxes:\n")
	if len(e.Axes) == 0 {
		b.WriteString("  (no measured axes)\n")
	} else {
		fmt.Fprintf(&b, "  %-14s %8s %8s %8s %8s %8s %s\n", "axis", "severity", "coverage", "conf", "exposure", "priority", "signals")
		for _, a := range e.Axes {
			fmt.Fprintf(&b, "  %-14s %8.3f %8.3f %8.3f %8.3f %8.3f %s\n",
				a.Axis, a.Severity, a.Coverage, a.Confidence, a.Exposure, a.Priority, strings.Join(a.Signals, ","))
		}
	}
	b.WriteString("\nobservations:\n")
	for _, o := range e.Observations {
		fmt.Fprintf(&b, "  [%s] %s\n", o.Axis, o.SignalID)
		if o.Status == model.StatusMeasured {
			fmt.Fprintf(&b, "    raw=%s %s  severity=%s  coverage=%.3f  confidence=%.3f  method=%s  determinism=%s\n",
				ptrStr(o.RawValue), o.UnitOfMeasure, ptrStr(o.NormalizedSeverity), o.Coverage, o.Confidence, o.Method, o.Determinism)
		} else {
			fmt.Fprintf(&b, "    unknown: %s\n", o.Reason)
		}
		fmt.Fprintf(&b, "    normalization: %s\n", o.Normalization)
		for _, ev := range o.Evidence {
			fmt.Fprintf(&b, "    evidence: %s\n", ev)
		}
	}
	return b.String()
}

// MarkdownExplain renders an explanation as Markdown.
func MarkdownExplain(e score.Explanation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Unit `%s`\n\n", e.Unit.ID)
	fmt.Fprintf(&b, "- Kind: `%s`\n- Name: `%s`\n- Path: `%s`\n", e.Unit.Kind, e.Unit.Name, e.Unit.Path)
	if e.Unit.StartLine > 0 {
		fmt.Fprintf(&b, "- Lines: %d-%d\n", e.Unit.StartLine, e.Unit.EndLine)
	}
	fmt.Fprintf(&b, "- Exposure: `%.3f`\n", e.Exposure)
	b.WriteString("\n## Axes\n\n")
	if len(e.Axes) == 0 {
		b.WriteString("_No measured axes._\n")
	} else {
		columns := []markdownColumn{
			{header: "Axis", align: alignLeft},
			{header: "Severity", align: alignRight},
			{header: "Coverage", align: alignRight},
			{header: "Confidence", align: alignRight},
			{header: "Exposure", align: alignRight},
			{header: "Priority", align: alignRight},
			{header: "Signals", align: alignLeft},
		}
		rows := make([][]string, 0, len(e.Axes))
		for _, a := range e.Axes {
			rows = append(rows, []string{
				a.Axis, fmt.Sprintf("%.3f", a.Severity), fmt.Sprintf("%.3f", a.Coverage),
				fmt.Sprintf("%.3f", a.Confidence), fmt.Sprintf("%.3f", a.Exposure), fmt.Sprintf("%.3f", a.Priority),
				strings.Join(a.Signals, ", "),
			})
		}
		b.WriteString(renderMarkdownTable(columns, rows))
	}
	b.WriteString("\n## Observations\n\n")
	for _, o := range e.Observations {
		fmt.Fprintf(&b, "### %s\n\n", o.SignalID)
		if o.Status == model.StatusMeasured {
			fmt.Fprintf(&b, "- Raw: `%s %s`, severity `%s`, coverage `%.3f`, confidence `%.3f`\n",
				ptrStr(o.RawValue), o.UnitOfMeasure, ptrStr(o.NormalizedSeverity), o.Coverage, o.Confidence)
		} else {
			fmt.Fprintf(&b, "- Unknown: %s\n", o.Reason)
		}
		fmt.Fprintf(&b, "- Method: `%s`, determinism: `%s`, signal version: `%s`\n", o.Method, o.Determinism, o.SignalVersion)
		fmt.Fprintf(&b, "- Normalization: %s\n", o.Normalization)
		fmt.Fprintf(&b, "- Description: %s\n", o.Description)
		for _, ev := range o.Evidence {
			fmt.Fprintf(&b, "- Evidence: `%s`\n", ev)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// TextDiff renders a diff for humans.
func TextDiff(d model.DiffReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt diff (%s)\n", d.SchemaVersion)
	fmt.Fprintf(&b, "base: rev=%s commit=%s\n", d.Base.Rev, d.Base.Commit)
	fmt.Fprintf(&b, "head: rev=%s commit=%s\n", d.Head.Rev, d.Head.Commit)
	b.WriteString("\naxes:\n")
	fmt.Fprintf(&b, "  %-14s %8s %8s %8s %8s %8s %8s\n", "axis", "base", "head", "delta", "base_cov", "head_cov", "delta_mass")
	for _, a := range d.Axes {
		fmt.Fprintf(&b, "  %-14s %8s %8s %8s %8.3f %8.3f %8s\n",
			a.Axis, ptrStr(a.Base), ptrStr(a.Head), ptrStr(a.Delta), a.BaseCoverage, a.HeadCoverage, ptrStr(a.DeltaMass))
	}
	fmt.Fprintf(&b, "\nunits added: %d\n", len(d.UnitsAdded))
	for _, u := range d.UnitsAdded {
		fmt.Fprintf(&b, "  + %s\n", u)
	}
	fmt.Fprintf(&b, "units removed: %d\n", len(d.UnitsRemoved))
	for _, u := range d.UnitsRemoved {
		fmt.Fprintf(&b, "  - %s\n", u)
	}
	fmt.Fprintf(&b, "worsened unit-axis pairs: %d\n", len(d.Worsened))
	for _, c := range d.Worsened {
		fmt.Fprintf(&b, "  %s [%s] %.3f -> %.3f (%+.3f)\n", c.UnitID, c.Axis, c.Base, c.Head, c.Delta)
	}
	fmt.Fprintf(&b, "improved unit-axis pairs: %d\n", len(d.Improved))
	for _, c := range d.Improved {
		fmt.Fprintf(&b, "  %s [%s] %.3f -> %.3f (%+.3f)\n", c.UnitID, c.Axis, c.Base, c.Head, c.Delta)
	}
	return b.String()
}

// MarkdownDiff renders a diff as Markdown.
func MarkdownDiff(d model.DiffReport) string {
	var b strings.Builder
	b.WriteString("# debt diff\n\n")
	fmt.Fprintf(&b, "- Schema: `%s`\n- Base: `%s` (`%s`)\n- Head: `%s` (`%s`)\n\n",
		d.SchemaVersion, d.Base.Rev, d.Base.Commit, d.Head.Rev, d.Head.Commit)
	b.WriteString("## Axes\n\n")
	columns := []markdownColumn{
		{header: "Axis", align: alignLeft},
		{header: "Base", align: alignRight},
		{header: "Head", align: alignRight},
		{header: "Delta", align: alignRight},
		{header: "Base coverage", align: alignRight},
		{header: "Head coverage", align: alignRight},
		{header: "Delta mass", align: alignRight},
	}
	rows := make([][]string, 0, len(d.Axes))
	for _, a := range d.Axes {
		rows = append(rows, []string{
			a.Axis, ptrStr(a.Base), ptrStr(a.Head), ptrStr(a.Delta),
			fmt.Sprintf("%.3f", a.BaseCoverage), fmt.Sprintf("%.3f", a.HeadCoverage), ptrStr(a.DeltaMass),
		})
	}
	b.WriteString(renderMarkdownTable(columns, rows))
	fmt.Fprintf(&b, "\n## Units added (%d)\n\n", len(d.UnitsAdded))
	for _, u := range d.UnitsAdded {
		fmt.Fprintf(&b, "- `%s`\n", u)
	}
	fmt.Fprintf(&b, "\n## Units removed (%d)\n\n", len(d.UnitsRemoved))
	for _, u := range d.UnitsRemoved {
		fmt.Fprintf(&b, "- `%s`\n", u)
	}
	fmt.Fprintf(&b, "\n## Worsened (%d)\n\n", len(d.Worsened))
	for _, c := range d.Worsened {
		fmt.Fprintf(&b, "- `%s` [%s]: %.3f -> %.3f (%+.3f)\n", c.UnitID, c.Axis, c.Base, c.Head, c.Delta)
	}
	fmt.Fprintf(&b, "\n## Improved (%d)\n\n", len(d.Improved))
	for _, c := range d.Improved {
		fmt.Fprintf(&b, "- `%s` [%s]: %.3f -> %.3f (%+.3f)\n", c.UnitID, c.Axis, c.Base, c.Head, c.Delta)
	}
	return b.String()
}

// TextMetrics renders the signal registry as a table.
func TextMetrics(defs []signals.SignalDef) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-46s %-14s %-26s %-10s %-14s %-7s %s\n", "signal", "axis", "subdimension", "unit", "direction", "conf", "normalization")
	for _, d := range defs {
		fmt.Fprintf(&b, "%-46s %-14s %-26s %-10s %-14s %-7.2f %s\n",
			d.ID, d.Axis, d.Subdimension, d.UnitKind, d.Direction, d.BaseConfidence, d.Normalization)
	}
	return b.String()
}

// TextVersion renders version metadata as text.
func TextVersion() string {
	return fmt.Sprintf("debt %s\nschema: %s\ndiff schema: %s\ncomposite: %s\nexplain schema: %s\n",
		model.ToolVersion, model.SchemaVersion, model.DiffSchemaVersion, model.CompositeVersion, score.ExplainSchemaVersion)
}

// TargetsSchemaVersion is the schema identifier for `debt targets` JSON.
const TargetsSchemaVersion = "debt.targets/v1"

// TargetsDocument is the deterministic JSON document for `debt targets`.
type TargetsDocument struct {
	SchemaVersion string         `json:"schema_version"`
	ToolVersion   string         `json:"tool_version"`
	ConfigHash    string         `json:"config_hash"`
	Repo          model.RepoInfo `json:"repo"`
	Axes          []string       `json:"axes"`
	Top           int            `json:"top"`
	Targets       []model.Target `json:"targets"`
}

// BuildTargetsDocument builds the targets document from an aggregated report.
func BuildTargetsDocument(rep model.Report, top int) TargetsDocument {
	axes := make([]string, 0, len(rep.Axes))
	for _, a := range rep.Axes {
		axes = append(axes, a.Axis)
	}
	targets := rep.Targets
	if targets == nil {
		targets = []model.Target{}
	}
	return TargetsDocument{
		SchemaVersion: TargetsSchemaVersion,
		ToolVersion:   rep.ToolVersion,
		ConfigHash:    rep.ConfigHash,
		Repo:          rep.Repo,
		Axes:          axes,
		Top:           top,
		Targets:       targets,
	}
}

// JSONTargets renders a targets document as deterministic JSON.
func JSONTargets(doc TargetsDocument) ([]byte, error) {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// TextTargets renders a targets document for humans.
func TextTargets(doc TargetsDocument) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt targets (%s, top=%d)\n", doc.SchemaVersion, doc.Top)
	if doc.Repo.VCS == "git" {
		fmt.Fprintf(&b, "repo: vcs=git rev=%s commit=%s\n", doc.Repo.Rev, doc.Repo.Commit)
	} else {
		b.WriteString("repo: vcs=none (no git history)\n")
	}
	if len(doc.Targets) == 0 {
		b.WriteString("\n(no positive-severity targets)\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\n%-14s %8s %8s %8s %8s %-10s %s\n", "axis", "priority", "severity", "exposure", "conf", "kind", "unit")
	for _, t := range doc.Targets {
		fmt.Fprintf(&b, "%-14s %8.3f %8.3f %8.3f %8.3f %-10s %s\n",
			t.Axis, t.Priority, t.Severity, t.Exposure, t.Confidence, t.UnitKind, t.UnitID)
	}
	return b.String()
}
