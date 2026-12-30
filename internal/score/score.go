// Package score performs coverage-weighted axis aggregation, prioritization,
// explain decomposition, diffing and the optional human-only composite rollup.
// It never produces a candidate-visible scalar fitness.
package score

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/signals"
)

// Options controls aggregation and rendering-level rollups.
type Options struct {
	Axes             []string // canonical axis subset; empty means all eight
	TopPerAxis       int      // targets kept per axis in the report; <=0 means default 5
	IncludeComposite bool     // optional human-only rollup; default false
}

// DefaultTopPerAxis is the default report target portfolio size per axis.
const DefaultTopPerAxis = 5

// CompositeWeights are the published, versioned weights of the optional
// human-only composite. They are not a candidate fitness signal.
var CompositeWeights = map[string]float64{
	model.AxisComprehension: 0.18,
	model.AxisCoupling:      0.14,
	model.AxisAccretion:     0.13,
	model.AxisFragility:     0.14,
	model.AxisCorrectness:   0.14,
	model.AxisMalleability:  0.10,
	model.AxisPerformance:   0.09,
	model.AxisOperations:    0.08,
}

// Exposure computes the transparent prioritization exposure for a unit:
//
//	0.4*min(1, (LOC + Bytes/1024)/400) + 0.35*min(1, Churn/10) + 0.25*min(1, FanIn/5)
//
// Repo units have exposure 1. Exposure ranks targets; it never declares a unit
// intrinsically bad.
func Exposure(stats map[string]model.UnitStats, unitID string, kind model.UnitKind) float64 {
	if kind == model.UnitRepo {
		return 1
	}
	st := stats[unitID]
	size := float64(st.LOC) + float64(st.Bytes)/1024
	v := 0.4*math.Min(1, size/400) +
		0.35*math.Min(1, float64(st.Churn)/10) +
		0.25*math.Min(1, float64(st.FanIn)/5)
	return model.Round6(model.Clamp01(v))
}

type unitAxisScore struct {
	unitID     string
	severity   float64
	coverage   float64
	confidence float64
	signals    []string
	evidence   []string
}

func computeUnitAxis(obs []model.Observation) (unitAxisScore, bool) {
	sumW, sumS, sumC, sumCov := 0.0, 0.0, 0.0, 0.0
	measured := 0
	sigSet := make(map[string]bool)
	evSet := make(map[string]bool)
	for _, o := range obs {
		if o.Method == model.MethodLLM {
			// LLM observations are advisory only and never enter deterministic
			// axis severity, coverage, mass or target ranking.
			continue
		}
		if o.Status != model.StatusMeasured || o.NormalizedSeverity == nil {
			continue
		}
		if o.Coverage <= 0 {
			continue
		}
		w := o.Coverage
		sumW += w
		sumS += w * *o.NormalizedSeverity
		sumC += w * o.Confidence
		sumCov += o.Coverage
		measured++
		sigSet[o.SignalID] = true
		for _, e := range o.Evidence {
			evSet[e] = true
		}
	}
	if measured == 0 || sumW == 0 {
		return unitAxisScore{}, false
	}
	sigs := make([]string, 0, len(sigSet))
	for s := range sigSet {
		sigs = append(sigs, s)
	}
	sort.Strings(sigs)
	ev := make([]string, 0, len(evSet))
	for e := range evSet {
		ev = append(ev, e)
	}
	sort.Strings(ev)
	if len(ev) > 10 {
		ev = ev[:10]
	}
	return unitAxisScore{
		severity:   model.Round6(sumS / sumW),
		coverage:   model.Round6(sumCov / float64(measured)),
		confidence: model.Round6(sumC / sumW),
		signals:    sigs,
		evidence:   ev,
	}, true
}

func quantileNearestRank(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(q*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// Aggregate computes axis summaries, targets, unknowns and (optionally) the
// composite rollup, mutating the report in place. It assumes report.Units and
// report.Observations are populated.
func Aggregate(rep *model.Report, stats []model.UnitStats, opts Options) error {
	statsByUnit := make(map[string]model.UnitStats, len(stats))
	for _, s := range stats {
		statsByUnit[s.UnitID] = s
	}
	unitByID := make(map[string]model.Unit, len(rep.Units))
	for _, u := range rep.Units {
		unitByID[u.ID] = u
	}

	axes := model.Axes
	if len(opts.Axes) > 0 {
		axes = nil
		want := make(map[string]bool)
		for _, a := range opts.Axes {
			if !model.IsAxis(a) {
				return fmt.Errorf("unknown axis %q", a)
			}
			want[a] = true
		}
		for _, a := range model.Axes {
			if want[a] {
				axes = append(axes, a)
			}
		}
	}

	obsByAxis := make(map[string][]model.Observation)
	for _, o := range rep.Observations {
		if o.Method == model.MethodLLM {
			// Keep deterministic aggregation and unknowns strictly deterministic.
			continue
		}
		obsByAxis[o.Axis] = append(obsByAxis[o.Axis], o)
	}

	topN := opts.TopPerAxis
	if topN <= 0 {
		topN = DefaultTopPerAxis
	}

	summaries := make([]model.AxisSummary, 0, len(axes))
	targets := make([]model.Target, 0)
	unknowns := make([]model.Unknown, 0)

	for _, axis := range axes {
		obs := obsByAxis[axis]
		byUnit := make(map[string][]model.Observation)
		sigSet := make(map[string]bool)
		for _, o := range obs {
			byUnit[o.UnitID] = append(byUnit[o.UnitID], o)
			sigSet[o.SignalID] = true
			if o.Status == model.StatusUnknown {
				unknowns = append(unknowns, model.Unknown{
					UnitID:   o.UnitID,
					Axis:     o.Axis,
					SignalID: o.SignalID,
					Reason:   o.Reason,
				})
			}
		}
		eligible := len(byUnit)
		measured := 0
		var unitScores []unitAxisScore
		coverageSum := 0.0
		confSum := 0.0
		var sevList []float64

		unitIDs := make([]string, 0, len(byUnit))
		for uid := range byUnit {
			unitIDs = append(unitIDs, uid)
		}
		sort.Strings(unitIDs)
		for _, uid := range unitIDs {
			us, ok := computeUnitAxis(byUnit[uid])
			if !ok {
				continue
			}
			us.unitID = uid
			unitScores = append(unitScores, us)
			measured++
			coverageSum += us.coverage
			confSum += us.confidence
			sevList = append(sevList, us.severity)
		}

		summary := model.AxisSummary{
			Axis:             axis,
			EligibleUnits:    eligible,
			MeasuredUnits:    measured,
			UnknownUnits:     eligible - measured,
			ObservationCount: len(obs),
			SignalIDs:        sortedKeys(sigSet),
		}
		if eligible > 0 {
			summary.Coverage = model.Round6(coverageSum / float64(eligible))
		}
		if measured > 0 {
			density := 0.0
			mass := 0.0
			for _, us := range unitScores {
				density += us.severity
				u := unitByID[us.unitID]
				mass += Exposure(statsByUnit, us.unitID, u.Kind) * us.severity
			}
			density /= float64(measured)
			sort.Float64s(sevList)
			summary.Density = model.FloatPtr(density)
			summary.Mass = model.FloatPtr(mass)
			summary.Confidence = model.FloatPtr(confSum / float64(measured))
			summary.P50 = model.FloatPtr(quantileNearestRank(sevList, 0.50))
			summary.P90 = model.FloatPtr(quantileNearestRank(sevList, 0.90))
			summary.Max = model.FloatPtr(sevList[len(sevList)-1])
			summary.Status = model.AxisStatusMeasured
			if summary.Coverage < model.LowCoverageFloor {
				summary.Status = model.AxisStatusLowConfidence
			}
		} else {
			summary.Status = model.AxisStatusUnknown
		}

		// Systemic severity: repo-unit observations only.
		var sysW, sysS float64
		for _, o := range byUnit["repo"] {
			if o.Status == model.StatusMeasured && o.NormalizedSeverity != nil && o.Coverage > 0 {
				sysW += o.Coverage
				sysS += o.Coverage * *o.NormalizedSeverity
			}
		}
		if sysW > 0 {
			summary.Systemic = model.FloatPtr(sysS / sysW)
		}
		summaries = append(summaries, summary)

		// Targets for this axis, sorted by priority then unit id.
		var axisTargets []model.Target
		for _, us := range unitScores {
			if us.severity <= 0 {
				continue
			}
			u := unitByID[us.unitID]
			exp := Exposure(statsByUnit, us.unitID, u.Kind)
			axisTargets = append(axisTargets, model.Target{
				UnitID:     us.unitID,
				UnitKind:   u.Kind,
				Path:       u.Path,
				Axis:       axis,
				Severity:   us.severity,
				Exposure:   exp,
				Confidence: us.confidence,
				Coverage:   us.coverage,
				Priority:   model.Round6(us.severity * exp * us.confidence),
				Signals:    us.signals,
				Evidence:   us.evidence,
			})
		}
		sort.SliceStable(axisTargets, func(i, j int) bool {
			if axisTargets[i].Priority != axisTargets[j].Priority {
				return axisTargets[i].Priority > axisTargets[j].Priority
			}
			return axisTargets[i].UnitID < axisTargets[j].UnitID
		})
		if len(axisTargets) > topN {
			axisTargets = axisTargets[:topN]
		}
		targets = append(targets, axisTargets...)
	}

	rep.Axes = summaries
	rep.Targets = targets
	rep.Unknowns = unknowns
	if opts.IncludeComposite {
		rep.Composite = buildComposite(summaries)
	} else {
		rep.Composite = nil
	}
	model.SortReport(rep)
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func buildComposite(summaries []model.AxisSummary) *model.Composite {
	weights := make([]model.AxisWeight, 0, len(model.Axes))
	var weighted, weightSum, covSum, confWeighted, confWeights float64
	for _, axis := range model.Axes {
		w := CompositeWeights[axis]
		weights = append(weights, model.AxisWeight{Axis: axis, Weight: w})
	}
	for _, s := range summaries {
		if s.Density == nil {
			continue
		}
		w := CompositeWeights[s.Axis]
		weighted += w * *s.Density
		weightSum += w
		covSum += s.Coverage
		if s.Confidence != nil {
			confWeighted += w * *s.Confidence
			confWeights += w
		}
	}
	comp := &model.Composite{
		Version:  model.CompositeVersion,
		Weights:  weights,
		Note:     "Human-only render-time rollup over measured axis densities; axes without measurements are excluded and weights renormalized. Not a source of truth and never a candidate fitness signal.",
		Coverage: 0,
	}
	if len(summaries) > 0 {
		comp.Coverage = model.Round6(covSum / float64(len(summaries)))
	}
	if weightSum > 0 {
		comp.Value = model.Round6(weighted / weightSum)
	}
	if confWeights > 0 {
		comp.Confidence = model.FloatPtr(confWeighted / confWeights)
	}
	return comp
}

// ExplainSchemaVersion is the schema identifier for explain documents.
const ExplainSchemaVersion = "debt.explain/v1"

// ObservationExplanation is one observation annotated with its signal
// documentation for explain output.
type ObservationExplanation struct {
	SignalID           string               `json:"signal_id"`
	Axis               string               `json:"axis"`
	Subdimension       string               `json:"subdimension"`
	RawValue           *float64             `json:"raw_value"`
	UnitOfMeasure      string               `json:"unit_of_measure"`
	NormalizedSeverity *float64             `json:"normalized_severity"`
	Status             string               `json:"status"`
	Reason             string               `json:"reason,omitempty"`
	Coverage           float64              `json:"coverage"`
	Confidence         float64              `json:"confidence"`
	Method             string               `json:"method"`
	Determinism        string               `json:"determinism"`
	Evidence           []string             `json:"evidence"`
	Normalization      string               `json:"normalization"`
	Description        string               `json:"description"`
	SignalVersion      string               `json:"signal_version"`
	LLM                *model.LLMProvenance `json:"llm,omitempty"`
}

// UnitAxisExplanation is one axis roll-up for a single unit.
type UnitAxisExplanation struct {
	Axis       string   `json:"axis"`
	Severity   float64  `json:"severity"`
	Coverage   float64  `json:"coverage"`
	Confidence float64  `json:"confidence"`
	Exposure   float64  `json:"exposure"`
	Priority   float64  `json:"priority"`
	Signals    []string `json:"signals"`
}

// Explanation decomposes one unit's score into signals and axes.
type Explanation struct {
	SchemaVersion string                   `json:"schema_version"`
	ToolVersion   string                   `json:"tool_version"`
	ConfigHash    string                   `json:"config_hash"`
	Unit          model.Unit               `json:"unit"`
	Exposure      float64                  `json:"exposure"`
	Axes          []UnitAxisExplanation    `json:"axes"`
	Observations  []ObservationExplanation `json:"observations"`
}

// Explain decomposes a unit from a report, joining signal documentation.
func Explain(rep *model.Report, stats []model.UnitStats, unitID string) (*Explanation, error) {
	var unit *model.Unit
	for i := range rep.Units {
		if rep.Units[i].ID == unitID {
			unit = &rep.Units[i]
			break
		}
	}
	if unit == nil {
		return nil, fmt.Errorf("unit %q not found", unitID)
	}
	statsByUnit := make(map[string]model.UnitStats, len(stats))
	for _, s := range stats {
		statsByUnit[s.UnitID] = s
	}
	exp := Exposure(statsByUnit, unit.ID, unit.Kind)
	out := &Explanation{
		SchemaVersion: ExplainSchemaVersion,
		ToolVersion:   rep.ToolVersion,
		ConfigHash:    rep.ConfigHash,
		Unit:          *unit,
		Exposure:      exp,
		Axes:          []UnitAxisExplanation{},
		Observations:  []ObservationExplanation{},
	}
	byAxis := make(map[string][]model.Observation)
	for _, o := range rep.Observations {
		if o.UnitID != unitID {
			continue
		}
		byAxis[o.Axis] = append(byAxis[o.Axis], o)
		def, ok := signals.Def(o.SignalID)
		normalization := def.Normalization
		description := def.Description
		if !ok && o.Method == model.MethodLLM {
			normalization = "advisory: model-reported severity with validated snapshot citations; excluded from deterministic axis aggregation and hard gates"
			description = "Optional LLM advisory observation. It is sampled, cached, cited and never authoritative."
		}
		out.Observations = append(out.Observations, ObservationExplanation{
			SignalID:           o.SignalID,
			Axis:               o.Axis,
			Subdimension:       o.Subdimension,
			RawValue:           o.RawValue,
			UnitOfMeasure:      o.UnitOfMeasure,
			NormalizedSeverity: o.NormalizedSeverity,
			Status:             o.Status,
			Reason:             o.Reason,
			Coverage:           o.Coverage,
			Confidence:         o.Confidence,
			Method:             o.Method,
			Determinism:        o.Determinism,
			Evidence:           o.Evidence,
			Normalization:      normalization,
			Description:        description,
			SignalVersion:      o.SignalVersion,
			LLM:                o.LLM,
		})
	}
	for _, axis := range model.Axes {
		obs, ok := byAxis[axis]
		if !ok {
			continue
		}
		us, ok := computeUnitAxis(obs)
		if !ok {
			continue
		}
		out.Axes = append(out.Axes, UnitAxisExplanation{
			Axis:       axis,
			Severity:   us.severity,
			Coverage:   us.coverage,
			Confidence: us.confidence,
			Exposure:   exp,
			Priority:   model.Round6(us.severity * exp * us.confidence),
			Signals:    us.signals,
		})
	}
	sort.SliceStable(out.Observations, func(i, j int) bool {
		a, b := out.Observations[i], out.Observations[j]
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		return a.SignalID < b.SignalID
	})
	return out, nil
}

// ResolveUnitRef resolves a file reference ("PATH" or "PATH:LINE") to a unit
// ID. With a line, the smallest enclosing function unit is chosen, falling back
// to the file unit.
func ResolveUnitRef(rep *model.Report, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("empty file reference")
	}
	filePath := model.NormalizePath(ref)
	line := 0
	if idx := strings.LastIndex(ref, ":"); idx > 0 {
		if n, err := strconv.Atoi(ref[idx+1:]); err == nil {
			line = n
			filePath = model.NormalizePath(ref[:idx])
		}
	}
	var best *model.Unit
	if line > 0 {
		for i := range rep.Units {
			u := rep.Units[i]
			if u.Kind != model.UnitFunction || u.Path != filePath {
				continue
			}
			if u.StartLine <= line && line <= u.EndLine {
				if best == nil || (u.EndLine-u.StartLine) < (best.EndLine-best.StartLine) ||
					((u.EndLine-u.StartLine) == (best.EndLine-best.StartLine) && u.ID < best.ID) {
					cp := u
					best = &cp
				}
			}
		}
	}
	if best != nil {
		return best.ID, nil
	}
	fileID := "file:" + filePath
	for _, u := range rep.Units {
		if u.ID == fileID {
			return fileID, nil
		}
	}
	if line > 0 {
		return "", fmt.Errorf("no unit found at %s:%d", filePath, line)
	}
	return "", fmt.Errorf("no unit found for file %q", filePath)
}

// UnitAxisSeverities computes per-unit per-axis severity from observations.
func UnitAxisSeverities(rep *model.Report) map[string]map[string]unitAxisScore {
	out := make(map[string]map[string]unitAxisScore)
	grouped := make(map[string]map[string][]model.Observation)
	for _, o := range rep.Observations {
		if grouped[o.Axis] == nil {
			grouped[o.Axis] = make(map[string][]model.Observation)
		}
		grouped[o.Axis][o.UnitID] = append(grouped[o.Axis][o.UnitID], o)
	}
	for axis, units := range grouped {
		for uid, obs := range units {
			us, ok := computeUnitAxis(obs)
			if !ok {
				continue
			}
			if out[uid] == nil {
				out[uid] = make(map[string]unitAxisScore)
			}
			out[uid][axis] = us
		}
	}
	return out
}

// UnitBurden is one entry of the per-unit burden vector: the coverage-weighted
// severity of one axis on one unit, with exposure, priority and evidence.
type UnitBurden struct {
	UnitID     string         `json:"unit_id"`
	UnitKind   model.UnitKind `json:"unit_kind"`
	Path       string         `json:"path,omitempty"`
	Axis       string         `json:"axis"`
	Severity   float64        `json:"severity"`
	Coverage   float64        `json:"coverage"`
	Confidence float64        `json:"confidence"`
	Exposure   float64        `json:"exposure"`
	Priority   float64        `json:"priority"`
	Signals    []string       `json:"signals"`
	Evidence   []string       `json:"evidence"`
}

// BurdenVector returns the per-unit axis burden vector for a report, sorted by
// axis order, priority descending, then unit ID. Only axes present in the
// report (respecting an axis filter) are included; unknown unit-axis pairs are
// omitted rather than scored zero.
func BurdenVector(rep *model.Report, stats []model.UnitStats) []UnitBurden {
	statsByUnit := make(map[string]model.UnitStats, len(stats))
	for _, s := range stats {
		statsByUnit[s.UnitID] = s
	}
	unitByID := make(map[string]model.Unit, len(rep.Units))
	for _, u := range rep.Units {
		unitByID[u.ID] = u
	}
	allowed := make(map[string]bool)
	for _, a := range rep.Axes {
		allowed[a.Axis] = true
	}
	grouped := make(map[string]map[string][]model.Observation)
	for _, o := range rep.Observations {
		if len(allowed) > 0 && !allowed[o.Axis] {
			continue
		}
		if grouped[o.Axis] == nil {
			grouped[o.Axis] = make(map[string][]model.Observation)
		}
		grouped[o.Axis][o.UnitID] = append(grouped[o.Axis][o.UnitID], o)
	}
	out := make([]UnitBurden, 0)
	for axis, units := range grouped {
		for uid, obs := range units {
			us, ok := computeUnitAxis(obs)
			if !ok {
				continue
			}
			u := unitByID[uid]
			exp := Exposure(statsByUnit, uid, u.Kind)
			out = append(out, UnitBurden{
				UnitID:     uid,
				UnitKind:   u.Kind,
				Path:       u.Path,
				Axis:       axis,
				Severity:   us.severity,
				Coverage:   us.coverage,
				Confidence: us.confidence,
				Exposure:   exp,
				Priority:   model.Round6(us.severity * exp * us.confidence),
				Signals:    us.signals,
				Evidence:   us.evidence,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Axis != out[j].Axis {
			return model.AxisIndex(out[i].Axis) < model.AxisIndex(out[j].Axis)
		}
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].UnitID < out[j].UnitID
	})
	return out
}
