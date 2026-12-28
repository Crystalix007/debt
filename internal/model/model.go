// Package model defines the versioned, deterministic report schema for the
// debt analyzer. Every observation carries its unit, axis, raw value,
// normalized severity, coverage, confidence, method, determinism, evidence and
// tool/config versions. Missing measurements are represented as unknown, never
// as a zero severity.
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	// SchemaVersion is the canonical wire schema identifier for reports.
	SchemaVersion = "debt.report/v1"
	// DiffSchemaVersion is the canonical wire schema identifier for diff reports.
	DiffSchemaVersion = "debt.report-diff/v1"
	// ToolVersion is the analyzer version recorded in every report.
	ToolVersion = "0.1.0"
	// CompositeVersion versions the optional human-only composite rollup.
	CompositeVersion = "debt.composite/v1"
)

// Axis identifiers, in canonical reporting order.
const (
	AxisComprehension = "comprehension"
	AxisCoupling      = "coupling"
	AxisAccretion     = "accretion"
	AxisFragility     = "fragility"
	AxisCorrectness   = "correctness"
	AxisMalleability  = "malleability"
	AxisPerformance   = "performance"
	AxisOperations    = "operations"
)

// Axes is the canonical, fixed ordering of the eight debt axes.
var Axes = []string{
	AxisComprehension,
	AxisCoupling,
	AxisAccretion,
	AxisFragility,
	AxisCorrectness,
	AxisMalleability,
	AxisPerformance,
	AxisOperations,
}

// IsAxis reports whether id is one of the eight canonical axis identifiers.
func IsAxis(id string) bool {
	for _, a := range Axes {
		if a == id {
			return true
		}
	}
	return false
}

// AxisIndex returns the canonical index of an axis, or len(Axes) if unknown.
func AxisIndex(id string) int {
	for i, a := range Axes {
		if a == id {
			return i
		}
	}
	return len(Axes)
}

// UnitKind identifies the smallest defensible unit a measurement attaches to.
type UnitKind string

const (
	UnitRepo     UnitKind = "repo"
	UnitPackage  UnitKind = "package"
	UnitFile     UnitKind = "file"
	UnitFunction UnitKind = "function"
)

// Unit is a stable, addressable measurement target.
type Unit struct {
	ID        string   `json:"id"`
	Kind      UnitKind `json:"kind"`
	Name      string   `json:"name"`
	Path      string   `json:"path,omitempty"`
	Package   string   `json:"package,omitempty"`
	StartLine int      `json:"start_line,omitempty"`
	EndLine   int      `json:"end_line,omitempty"`
	Language  string   `json:"language,omitempty"`
}

// Observation status values.
const (
	StatusMeasured = "measured"
	StatusUnknown  = "unknown"
)

// Measurement method values.
const (
	MethodDeterministic = "deterministic"
	MethodHistory       = "history"
	MethodDynamic       = "dynamic"
	MethodLLM           = "llm"
)

// Determinism values.
const (
	DeterminismReproducible = "reproducible"
	DeterminismSampled      = "sampled"
)

// LLMProvenance records the model, prompt and input hashes for an advisory
// LLM observation. It never contains credentials or endpoints.
type LLMProvenance struct {
	Model         string `json:"model"`
	PromptVersion string `json:"prompt_version"`
	PromptHash    string `json:"prompt_hash"`
	InputHash     string `json:"input_hash"`
	SchemaVersion string `json:"schema_version"`
}

// Observation is one signal measurement on one unit. RawValue and
// NormalizedSeverity are pointers so that unknown observations cannot be
// mistaken for zero-valued measurements.
type Observation struct {
	UnitID             string         `json:"unit_id"`
	Axis               string         `json:"axis"`
	Subdimension       string         `json:"subdimension"`
	SignalID           string         `json:"signal_id"`
	RawValue           *float64       `json:"raw_value"`
	UnitOfMeasure      string         `json:"unit_of_measure"`
	NormalizedSeverity *float64       `json:"normalized_severity"`
	Status             string         `json:"status"`
	Reason             string         `json:"reason,omitempty"`
	Coverage           float64        `json:"coverage"`
	Confidence         float64        `json:"confidence"`
	Method             string         `json:"method"`
	Determinism        string         `json:"determinism"`
	Evidence           []string       `json:"evidence"`
	ToolVersion        string         `json:"tool_version"`
	ConfigHash         string         `json:"config_hash"`
	SignalVersion      string         `json:"signal_version"`
	LLM                *LLMProvenance `json:"llm,omitempty"`
}

// Round6 rounds to six decimal places to keep JSON stable and readable.
func Round6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

// Clamp01 clamps v to the closed interval [0,1].
func Clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// FloatPtr returns a pointer to a rounded copy of v.
func FloatPtr(v float64) *float64 {
	r := Round6(v)
	return &r
}

// Measured builds a measured observation, clamping severity/coverage/confidence
// into [0,1] and rounding floating point fields.
func Measured(unitID, axis, subdimension, signalID string, raw float64, uom string, severity, coverage, confidence float64, method, determinism string, evidence []string, toolVersion, configHash, signalVersion string) Observation {
	rawR := Round6(raw)
	sev := Round6(Clamp01(severity))
	return Observation{
		UnitID:             unitID,
		Axis:               axis,
		Subdimension:       subdimension,
		SignalID:           signalID,
		RawValue:           &rawR,
		UnitOfMeasure:      uom,
		NormalizedSeverity: &sev,
		Status:             StatusMeasured,
		Coverage:           Round6(Clamp01(coverage)),
		Confidence:         Round6(Clamp01(confidence)),
		Method:             method,
		Determinism:        determinism,
		Evidence:           copyStrings(evidence),
		ToolVersion:        toolVersion,
		ConfigHash:         configHash,
		SignalVersion:      signalVersion,
	}
}

// UnknownObservation builds an unknown observation. It carries no raw value or severity.
func UnknownObservation(unitID, axis, subdimension, signalID, uom, reason, method, determinism string, evidence []string, toolVersion, configHash, signalVersion string) Observation {
	return Observation{
		UnitID:        unitID,
		Axis:          axis,
		Subdimension:  subdimension,
		SignalID:      signalID,
		UnitOfMeasure: uom,
		Status:        StatusUnknown,
		Reason:        reason,
		Coverage:      0,
		Confidence:    0,
		Method:        method,
		Determinism:   determinism,
		Evidence:      copyStrings(evidence),
		ToolVersion:   toolVersion,
		ConfigHash:    configHash,
		SignalVersion: signalVersion,
	}
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// ValidateObservation checks the observation invariants.
func ValidateObservation(o Observation) error {
	if o.UnitID == "" {
		return fmt.Errorf("observation missing unit_id")
	}
	if !IsAxis(o.Axis) {
		return fmt.Errorf("observation %s: unknown axis %q", o.SignalID, o.Axis)
	}
	if o.SignalID == "" {
		return fmt.Errorf("observation for %s: missing signal_id", o.UnitID)
	}
	if o.Coverage < 0 || o.Coverage > 1 {
		return fmt.Errorf("observation %s/%s: coverage %v out of [0,1]", o.SignalID, o.UnitID, o.Coverage)
	}
	if o.Confidence < 0 || o.Confidence > 1 {
		return fmt.Errorf("observation %s/%s: confidence %v out of [0,1]", o.SignalID, o.UnitID, o.Confidence)
	}
	switch o.Status {
	case StatusMeasured:
		if o.NormalizedSeverity == nil {
			return fmt.Errorf("observation %s/%s: measured without normalized_severity", o.SignalID, o.UnitID)
		}
		if *o.NormalizedSeverity < 0 || *o.NormalizedSeverity > 1 {
			return fmt.Errorf("observation %s/%s: severity %v out of [0,1]", o.SignalID, o.UnitID, *o.NormalizedSeverity)
		}
		if o.RawValue == nil {
			return fmt.Errorf("observation %s/%s: measured without raw_value", o.SignalID, o.UnitID)
		}
	case StatusUnknown:
		if o.NormalizedSeverity != nil || o.RawValue != nil {
			return fmt.Errorf("observation %s/%s: unknown observation must not carry raw/severity", o.SignalID, o.UnitID)
		}
	default:
		return fmt.Errorf("observation %s/%s: invalid status %q", o.SignalID, o.UnitID, o.Status)
	}
	switch o.Method {
	case MethodDeterministic, MethodHistory, MethodDynamic, MethodLLM:
	default:
		return fmt.Errorf("observation %s/%s: invalid method %q", o.SignalID, o.UnitID, o.Method)
	}
	switch o.Determinism {
	case DeterminismReproducible, DeterminismSampled:
	default:
		return fmt.Errorf("observation %s/%s: invalid determinism %q", o.SignalID, o.UnitID, o.Determinism)
	}
	if o.Evidence == nil {
		return fmt.Errorf("observation %s/%s: evidence must be an array", o.SignalID, o.UnitID)
	}
	if o.ToolVersion == "" || o.ConfigHash == "" || o.SignalVersion == "" {
		return fmt.Errorf("observation %s/%s: missing versions", o.SignalID, o.UnitID)
	}
	if o.Method == MethodLLM {
		if o.Determinism != DeterminismSampled {
			return fmt.Errorf("observation %s/%s: llm observations must be sampled", o.SignalID, o.UnitID)
		}
		if o.LLM == nil {
			return fmt.Errorf("observation %s/%s: llm observation missing provenance", o.SignalID, o.UnitID)
		}
		if o.LLM.Model == "" || o.LLM.PromptVersion == "" || o.LLM.PromptHash == "" || o.LLM.InputHash == "" || o.LLM.SchemaVersion == "" {
			return fmt.Errorf("observation %s/%s: llm provenance missing model/prompt/input/schema hashes", o.SignalID, o.UnitID)
		}
	}
	return nil
}

// Axis status values.
const (
	AxisStatusMeasured      = "measured"
	AxisStatusLowConfidence = "low_confidence"
	AxisStatusUnknown       = "unknown"
)

// LowCoverageFloor is the coverage floor below which an axis is flagged
// low_confidence rather than treated as a reliable measurement.
const LowCoverageFloor = 0.5

// AxisSummary is the coverage-aware aggregate view of one axis.
type AxisSummary struct {
	Axis             string   `json:"axis"`
	Status           string   `json:"status"`
	Coverage         float64  `json:"coverage"`
	Confidence       *float64 `json:"confidence"`
	Density          *float64 `json:"density"`
	Mass             *float64 `json:"mass"`
	Systemic         *float64 `json:"systemic"`
	P50              *float64 `json:"p50"`
	P90              *float64 `json:"p90"`
	Max              *float64 `json:"max"`
	EligibleUnits    int      `json:"eligible_units"`
	MeasuredUnits    int      `json:"measured_units"`
	UnknownUnits     int      `json:"unknown_units"`
	ObservationCount int      `json:"observation_count"`
	SignalIDs        []string `json:"signal_ids"`
}

// Target is a prioritization record: severity × exposure × confidence.
type Target struct {
	UnitID     string   `json:"unit_id"`
	UnitKind   UnitKind `json:"unit_kind"`
	Path       string   `json:"path,omitempty"`
	Axis       string   `json:"axis"`
	Severity   float64  `json:"severity"`
	Exposure   float64  `json:"exposure"`
	Confidence float64  `json:"confidence"`
	Coverage   float64  `json:"coverage"`
	Priority   float64  `json:"priority"`
	Signals    []string `json:"signals"`
	Evidence   []string `json:"evidence"`
}

// Unknown records a signal/unit pair that could not be measured.
type Unknown struct {
	UnitID   string `json:"unit_id"`
	Axis     string `json:"axis"`
	SignalID string `json:"signal_id"`
	Reason   string `json:"reason"`
}

// AxisWeight is one published weight in the optional human-only composite.
type AxisWeight struct {
	Axis   string  `json:"axis"`
	Weight float64 `json:"weight"`
}

// Composite is an optional, versioned, render-time human rollup. It is never
// the source of truth and never shown by default.
type Composite struct {
	Version    string       `json:"version"`
	Value      float64      `json:"value"`
	Weights    []AxisWeight `json:"weights"`
	Coverage   float64      `json:"coverage"`
	Confidence *float64     `json:"confidence"`
	Note       string       `json:"note"`
}

// RepoInfo describes the analyzed snapshot without host-specific absolute paths
// or wall-clock timestamps, so identical repo SHA + tool/config yield identical
// JSON bytes.
type RepoInfo struct {
	VCS            string `json:"vcs"`
	Rev            string `json:"rev,omitempty"`
	Commit         string `json:"commit,omitempty"`
	HistoryWindow  int    `json:"history_window"`
	FullHistory    bool   `json:"full_history"`
	Files          int    `json:"files"`
	GoFiles        int    `json:"go_files"`
	TestGoFiles    int    `json:"test_go_files"`
	BinaryFiles    int    `json:"binary_files"`
	ExcludedFiles  int    `json:"excluded_files"`
	ParseFailures  int    `json:"parse_failures"`
	DuplicationWin int    `json:"duplication_window_tokens"`
}

// LLMStatus records the LLM layer state. The LLM layer is advisory, optional,
// cited and cached; it is disabled by default and never enters deterministic
// axis aggregation or hard gates.
type LLMStatus struct {
	Enabled              bool   `json:"enabled"`
	Available            bool   `json:"available"`
	Note                 string `json:"note"`
	Model                string `json:"model,omitempty"`
	PromptVersion        string `json:"prompt_version,omitempty"`
	PromptHash           string `json:"prompt_hash,omitempty"`
	InputHash            string `json:"input_hash,omitempty"`
	SchemaVersion        string `json:"schema_version,omitempty"`
	AdvisoryObservations int    `json:"advisory_observations"`
	Unverified           int    `json:"unverified"`
	Abstained            bool   `json:"abstained,omitempty"`
}

// Report is the canonical deterministic report document.
type Report struct {
	SchemaVersion string        `json:"schema_version"`
	ToolVersion   string        `json:"tool_version"`
	ConfigHash    string        `json:"config_hash"`
	Repo          RepoInfo      `json:"repo"`
	Axes          []AxisSummary `json:"axes"`
	Units         []Unit        `json:"units"`
	Observations  []Observation `json:"observations"`
	Targets       []Target      `json:"targets"`
	Unknowns      []Unknown     `json:"unknowns"`
	Composite     *Composite    `json:"composite,omitempty"`
	LLM           *LLMStatus    `json:"llm,omitempty"`
}

// SortReport puts every slice of the report into canonical deterministic order.
func SortReport(r *Report) {
	if r.Axes == nil {
		r.Axes = []AxisSummary{}
	}
	sort.SliceStable(r.Axes, func(i, j int) bool {
		return AxisIndex(r.Axes[i].Axis) < AxisIndex(r.Axes[j].Axis)
	})
	if r.Units == nil {
		r.Units = []Unit{}
	}
	sort.SliceStable(r.Units, func(i, j int) bool {
		if r.Units[i].ID != r.Units[j].ID {
			return r.Units[i].ID < r.Units[j].ID
		}
		return r.Units[i].Kind < r.Units[j].Kind
	})
	if r.Observations == nil {
		r.Observations = []Observation{}
	}
	sort.SliceStable(r.Observations, func(i, j int) bool {
		a, b := r.Observations[i], r.Observations[j]
		if AxisIndex(a.Axis) != AxisIndex(b.Axis) {
			return AxisIndex(a.Axis) < AxisIndex(b.Axis)
		}
		if a.UnitID != b.UnitID {
			return a.UnitID < b.UnitID
		}
		if a.SignalID != b.SignalID {
			return a.SignalID < b.SignalID
		}
		return a.Status < b.Status
	})
	if r.Targets == nil {
		r.Targets = []Target{}
	}
	sort.SliceStable(r.Targets, func(i, j int) bool {
		a, b := r.Targets[i], r.Targets[j]
		if AxisIndex(a.Axis) != AxisIndex(b.Axis) {
			return AxisIndex(a.Axis) < AxisIndex(b.Axis)
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		return a.UnitID < b.UnitID
	})
	if r.Unknowns == nil {
		r.Unknowns = []Unknown{}
	}
	sort.SliceStable(r.Unknowns, func(i, j int) bool {
		a, b := r.Unknowns[i], r.Unknowns[j]
		if AxisIndex(a.Axis) != AxisIndex(b.Axis) {
			return AxisIndex(a.Axis) < AxisIndex(b.Axis)
		}
		if a.SignalID != b.SignalID {
			return a.SignalID < b.SignalID
		}
		return a.UnitID < b.UnitID
	})
	for i := range r.Axes {
		if r.Axes[i].SignalIDs == nil {
			r.Axes[i].SignalIDs = []string{}
		}
		sort.Strings(r.Axes[i].SignalIDs)
	}
	for i := range r.Targets {
		if r.Targets[i].Signals == nil {
			r.Targets[i].Signals = []string{}
		}
		if r.Targets[i].Evidence == nil {
			r.Targets[i].Evidence = []string{}
		}
		sort.Strings(r.Targets[i].Signals)
	}
}

// ValidateReport checks structural invariants of a report.
func ValidateReport(r Report) error {
	if r.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unexpected schema version %q", r.SchemaVersion)
	}
	if r.ToolVersion == "" || r.ConfigHash == "" {
		return fmt.Errorf("report missing tool/config version")
	}
	units := make(map[string]bool, len(r.Units))
	for _, u := range r.Units {
		if u.ID == "" {
			return fmt.Errorf("unit with empty id")
		}
		if units[u.ID] {
			return fmt.Errorf("duplicate unit id %q", u.ID)
		}
		units[u.ID] = true
	}
	for _, o := range r.Observations {
		if err := ValidateObservation(o); err != nil {
			return err
		}
		if !units[o.UnitID] {
			return fmt.Errorf("observation references unknown unit %q", o.UnitID)
		}
	}
	seenAxes := make(map[string]bool)
	for _, a := range r.Axes {
		if !IsAxis(a.Axis) {
			return fmt.Errorf("unknown axis %q", a.Axis)
		}
		if seenAxes[a.Axis] {
			return fmt.Errorf("duplicate axis %q", a.Axis)
		}
		seenAxes[a.Axis] = true
	}
	return nil
}

// CanonicalJSON renders the report deterministically.
func CanonicalJSON(r Report) ([]byte, error) {
	SortReport(&r)
	ValidateReport(r)
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// HashBytes returns a stable "sha256:<hex>" digest.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// HashString returns a stable "sha256:<hex>" digest of s.
func HashString(s string) string {
	return HashBytes([]byte(s))
}

// NormalizePath converts OS paths to slash-separated repo-relative paths.
func NormalizePath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	return p
}

// UnitStats carries transparent exposure inputs for prioritization. Exposure is
// used only to rank targets; it never declares a unit intrinsically bad.
type UnitStats struct {
	UnitID string
	LOC    int
	Bytes  int64
	Churn  int
	FanIn  int
}
