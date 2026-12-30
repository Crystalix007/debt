package report

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Crystalix007/debt/internal/model"
)

// BriefSchemaVersion is the schema identifier for `debt brief` JSON.
const BriefSchemaVersion = "debt.brief/v1"

const (
	// DefaultBriefTop is the default number of global targets in a brief.
	DefaultBriefTop = 10
	// MaxBriefTop bounds the number of targets a brief may include.
	MaxBriefTop = 50
	// MaxBriefEvidence caps the evidence entries kept per brief target.
	MaxBriefEvidence = 2
	// MaxBriefEvidenceChars caps each brief evidence string, including ellipsis.
	MaxBriefEvidenceChars = 120
)

// BriefRepo is the bounded snapshot metadata included in a brief.
type BriefRepo struct {
	VCS         string `json:"vcs"`
	Rev         string `json:"rev,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Files       int    `json:"files"`
	GoFiles     int    `json:"go_files"`
	TestGoFiles int    `json:"test_go_files"`
}

// BriefAxis is the compact per-axis summary included in a brief.
type BriefAxis struct {
	Axis       string   `json:"axis"`
	Status     string   `json:"status"`
	Coverage   float64  `json:"coverage"`
	Confidence *float64 `json:"confidence"`
	Density    *float64 `json:"density"`
	Mass       *float64 `json:"mass"`
	Systemic   *float64 `json:"systemic"`
}

// BriefTarget is one bounded, globally prioritized target in a brief.
type BriefTarget struct {
	UnitID     string         `json:"unit_id"`
	UnitKind   model.UnitKind `json:"unit_kind"`
	Path       string         `json:"path,omitempty"`
	Axis       string         `json:"axis"`
	Severity   float64        `json:"severity"`
	Exposure   float64        `json:"exposure"`
	Confidence float64        `json:"confidence"`
	Coverage   float64        `json:"coverage"`
	Priority   float64        `json:"priority"`
	Signals    []string       `json:"signals"`
	Evidence   []string       `json:"evidence"`
}

// BriefDocument is the deterministic JSON document for `debt brief`.
type BriefDocument struct {
	SchemaVersion string        `json:"schema_version"`
	ToolVersion   string        `json:"tool_version"`
	ConfigHash    string        `json:"config_hash"`
	Repo          BriefRepo     `json:"repo"`
	Axes          []BriefAxis   `json:"axes"`
	Targets       []BriefTarget `json:"targets"`
}

// BuildBriefDocument builds a bounded brief from an aggregated report. Targets
// are ranked globally by priority (descending), then canonical axis order and
// unit ID. Evidence is capped by entry count and per-entry length.
func BuildBriefDocument(rep model.Report, top int) BriefDocument {
	if top <= 0 {
		top = DefaultBriefTop
	}
	doc := BriefDocument{
		SchemaVersion: BriefSchemaVersion,
		ToolVersion:   rep.ToolVersion,
		ConfigHash:    rep.ConfigHash,
		Repo: BriefRepo{
			VCS:         rep.Repo.VCS,
			Rev:         rep.Repo.Rev,
			Commit:      rep.Repo.Commit,
			Files:       rep.Repo.Files,
			GoFiles:     rep.Repo.GoFiles,
			TestGoFiles: rep.Repo.TestGoFiles,
		},
		Axes:    make([]BriefAxis, 0, len(rep.Axes)),
		Targets: make([]BriefTarget, 0, top),
	}
	for _, a := range rep.Axes {
		doc.Axes = append(doc.Axes, BriefAxis{
			Axis:       a.Axis,
			Status:     a.Status,
			Coverage:   a.Coverage,
			Confidence: a.Confidence,
			Density:    a.Density,
			Mass:       a.Mass,
			Systemic:   a.Systemic,
		})
	}

	targets := make([]model.Target, len(rep.Targets))
	copy(targets, rep.Targets)
	sort.SliceStable(targets, func(i, j int) bool {
		a, b := targets[i], targets[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		if a.UnitID != b.UnitID {
			return a.UnitID < b.UnitID
		}
		return a.Axis < b.Axis
	})
	if len(targets) > top {
		targets = targets[:top]
	}
	for _, t := range targets {
		signals := append([]string{}, t.Signals...)
		evidence := make([]string, 0, min(len(t.Evidence), MaxBriefEvidence))
		for _, e := range t.Evidence {
			if len(evidence) >= MaxBriefEvidence {
				break
			}
			e = briefEvidence(e)
			if e == "" {
				continue
			}
			evidence = append(evidence, e)
		}
		doc.Targets = append(doc.Targets, BriefTarget{
			UnitID:     t.UnitID,
			UnitKind:   t.UnitKind,
			Path:       t.Path,
			Axis:       t.Axis,
			Severity:   t.Severity,
			Exposure:   t.Exposure,
			Confidence: t.Confidence,
			Coverage:   t.Coverage,
			Priority:   t.Priority,
			Signals:    signals,
			Evidence:   evidence,
		})
	}
	return doc
}

func briefEvidence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return truncateBriefText(s, MaxBriefEvidenceChars)
}

func truncateBriefText(s string, max int) string {
	if max <= 0 || s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}

// JSONBrief renders a brief as compact, deterministic JSON with a trailing
// newline. Compact output keeps the agent-facing document bounded.
func JSONBrief(doc BriefDocument) ([]byte, error) {
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// TextBrief renders a concise, agent-oriented brief. It states that the
// numbers are measured snapshot state, not a scalar fitness or prediction.
func TextBrief(doc BriefDocument) string {
	var b strings.Builder
	fmt.Fprintf(&b, "debt brief (%s)\n", doc.SchemaVersion)
	fmt.Fprintf(&b, "tool: %s  config: %s\n", doc.ToolVersion, doc.ConfigHash)
	if doc.Repo.VCS == "git" {
		fmt.Fprintf(&b, "repo: vcs=git rev=%s commit=%s files=%d go_files=%d test_go_files=%d\n",
			doc.Repo.Rev, doc.Repo.Commit, doc.Repo.Files, doc.Repo.GoFiles, doc.Repo.TestGoFiles)
	} else {
		fmt.Fprintf(&b, "repo: vcs=none files=%d go_files=%d test_go_files=%d\n",
			doc.Repo.Files, doc.Repo.GoFiles, doc.Repo.TestGoFiles)
	}
	b.WriteString("interpretation: measured state of this snapshot (not a scalar fitness and not a prediction of future defects)\n")
	b.WriteString("\naxes:\n")
	fmt.Fprintf(&b, "  %-14s %-15s %8s %8s %8s %8s %8s\n",
		"axis", "status", "coverage", "conf", "density", "mass", "systemic")
	for _, a := range doc.Axes {
		fmt.Fprintf(&b, "  %-14s %-15s %8.3f %8s %8s %8s %8s\n",
			a.Axis, a.Status, a.Coverage, ptrStr(a.Confidence), ptrStr(a.Density), ptrStr(a.Mass), ptrStr(a.Systemic))
	}
	if len(doc.Targets) == 0 {
		b.WriteString("\ntargets:\n  (none)\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\ntargets (top %d by priority):\n", len(doc.Targets))
	for i, t := range doc.Targets {
		fmt.Fprintf(&b, "  %2d. [%s] priority=%.3f severity=%.3f exposure=%.3f confidence=%.3f coverage=%.3f\n",
			i+1, t.Axis, t.Priority, t.Severity, t.Exposure, t.Confidence, t.Coverage)
		fmt.Fprintf(&b, "      unit: %s (%s)", t.UnitID, t.UnitKind)
		if t.Path != "" {
			fmt.Fprintf(&b, " path=%s", t.Path)
		}
		b.WriteString("\n")
		if len(t.Signals) > 0 {
			fmt.Fprintf(&b, "      signals: %s\n", strings.Join(t.Signals, ", "))
		}
		if len(t.Evidence) > 0 {
			fmt.Fprintf(&b, "      evidence: %s\n", strings.Join(t.Evidence, "; "))
		}
	}
	return b.String()
}
