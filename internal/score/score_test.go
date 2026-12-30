package score_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/score"
)

func obs(unit, axis, signal string, raw, sev, cov, conf float64, ev ...string) model.Observation {
	return model.Measured(unit, axis, "sub", signal, raw, "count", sev, cov, conf,
		model.MethodDeterministic, model.DeterminismReproducible, ev, model.ToolVersion, "sha256:cfg", "v1")
}

func unknownObs(unit, axis, signal string) model.Observation {
	return model.UnknownObservation(unit, axis, "sub", signal, "count", "missing input",
		model.MethodDeterministic, model.DeterminismReproducible, []string{unit}, model.ToolVersion, "sha256:cfg", "v1")
}

func baseReport() (*model.Report, []model.UnitStats) {
	rep := &model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo:          model.RepoInfo{VCS: "git", Rev: "HEAD", Commit: "abc"},
		Units: []model.Unit{
			{ID: "repo", Kind: model.UnitRepo, Name: "repo"},
			{ID: "file:a.go", Kind: model.UnitFile, Name: "a.go", Path: "a.go"},
			{ID: "file:b.go", Kind: model.UnitFile, Name: "b.go", Path: "b.go"},
			{ID: "file:c.go", Kind: model.UnitFile, Name: "c.go", Path: "c.go"},
		},
		Observations: []model.Observation{
			obs("file:a.go", model.AxisComprehension, "comprehension.file.length", 400, 0.8, 1, 1, "a.go:1-100"),
			obs("file:b.go", model.AxisComprehension, "comprehension.file.length", 100, 0.4, 0.5, 0.5, "b.go:1-20"),
			unknownObs("file:c.go", model.AxisComprehension, "comprehension.file.length"),
			obs("repo", model.AxisComprehension, "comprehension.repo.systemic", 1, 0.2, 1, 1, "repo"),
		},
	}
	stats := []model.UnitStats{
		{UnitID: "repo", LOC: 500},
		{UnitID: "file:a.go", LOC: 400, Churn: 10, FanIn: 5},
		{UnitID: "file:b.go"},
		{UnitID: "file:c.go"},
	}
	return rep, stats
}

func TestAggregateCoverageWeightedWithUnknowns(t *testing.T) {
	rep, stats := baseReport()
	require.NoError(t, score.Aggregate(rep, stats, score.Options{Axes: []string{model.AxisComprehension}}))
	require.Len(t, rep.Axes, 1)
	a := rep.Axes[0]
	assert.Equal(t, model.AxisComprehension, a.Axis)
	assert.Equal(t, model.AxisStatusMeasured, a.Status)
	assert.Equal(t, 4, a.EligibleUnits)
	assert.Equal(t, 3, a.MeasuredUnits)
	assert.Equal(t, 1, a.UnknownUnits)
	assert.Equal(t, 0.625, a.Coverage) // (1 + 0.5 + 1 + 1)/4
	require.NotNil(t, a.Density)
	assert.InDelta(t, (0.8+0.4+0.2)/3, *a.Density, 1e-6)
	require.NotNil(t, a.Systemic)
	assert.Equal(t, 0.2, *a.Systemic)
	require.NotNil(t, a.Confidence)
	assert.InDelta(t, (1+0.5+1)/3, *a.Confidence, 1e-6)
	require.NotNil(t, a.P50)
	assert.Equal(t, 0.4, *a.P50)
	require.NotNil(t, a.P90)
	assert.Equal(t, 0.8, *a.P90)
	require.NotNil(t, a.Max)
	assert.Equal(t, 0.8, *a.Max)
	assert.Nil(t, rep.Composite, "composite must be off by default")

	require.Len(t, rep.Unknowns, 1)
	assert.Equal(t, "file:c.go", rep.Unknowns[0].UnitID)
	assert.Equal(t, "missing input", rep.Unknowns[0].Reason)

	// Targets sorted by priority = severity * exposure * confidence.
	require.GreaterOrEqual(t, len(rep.Targets), 2)
	assert.Equal(t, "file:a.go", rep.Targets[0].UnitID)
	assert.InDelta(t, 0.8, rep.Targets[0].Priority, 1e-6)
	assert.Equal(t, "repo", rep.Targets[1].UnitID)
	assert.InDelta(t, 0.2, rep.Targets[1].Priority, 1e-6)
	for i := 1; i < len(rep.Targets); i++ {
		assert.GreaterOrEqual(t, rep.Targets[i-1].Priority, rep.Targets[i].Priority)
	}
	// Unknown unit never appears as a positive target.
	for _, tg := range rep.Targets {
		assert.NotEqual(t, "file:c.go", tg.UnitID)
	}
}

func TestAggregateLowConfidenceAndUnknownAxes(t *testing.T) {
	rep := &model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Units: []model.Unit{
			{ID: "repo", Kind: model.UnitRepo, Name: "repo"},
			{ID: "file:a.go", Kind: model.UnitFile, Name: "a.go", Path: "a.go"},
			{ID: "file:b.go", Kind: model.UnitFile, Name: "b.go", Path: "b.go"},
			{ID: "file:c.go", Kind: model.UnitFile, Name: "c.go", Path: "c.go"},
			{ID: "file:d.go", Kind: model.UnitFile, Name: "d.go", Path: "d.go"},
		},
		Observations: []model.Observation{
			obs("file:a.go", model.AxisCoupling, "coupling.file.external_imports", 1, 0.5, 1, 1),
			unknownObs("file:b.go", model.AxisCoupling, "coupling.file.external_imports"),
			unknownObs("file:c.go", model.AxisCoupling, "coupling.file.external_imports"),
			unknownObs("file:d.go", model.AxisCoupling, "coupling.file.external_imports"),
			unknownObs("repo", model.AxisOperations, "operations.repo.binary_artifact_count"),
		},
	}
	require.NoError(t, score.Aggregate(rep, nil, score.Options{Axes: []string{model.AxisCoupling, model.AxisOperations}}))
	require.Len(t, rep.Axes, 2)
	coupling := rep.Axes[0]
	assert.Equal(t, model.AxisCoupling, coupling.Axis)
	assert.Equal(t, model.AxisStatusLowConfidence, coupling.Status)
	assert.Equal(t, 0.25, coupling.Coverage)
	require.NotNil(t, coupling.Density)
	assert.Equal(t, 0.5, *coupling.Density, "missing units must not dilute density to zero")
	assert.Nil(t, coupling.Systemic)

	ops := rep.Axes[1]
	assert.Equal(t, model.AxisOperations, ops.Axis)
	assert.Equal(t, model.AxisStatusUnknown, ops.Status)
	assert.Nil(t, ops.Density)
	assert.Nil(t, ops.Confidence)
	assert.Nil(t, ops.Mass)
	assert.Equal(t, 0.0, ops.Coverage)
	assert.Equal(t, 0, ops.MeasuredUnits)
	assert.Equal(t, 1, ops.UnknownUnits)
}

func TestCompositeIsOptionalAndWeighted(t *testing.T) {
	rep, stats := baseReport()
	require.NoError(t, score.Aggregate(rep, stats, score.Options{
		Axes:             []string{model.AxisComprehension},
		IncludeComposite: true,
	}))
	require.NotNil(t, rep.Composite)
	assert.Equal(t, model.CompositeVersion, rep.Composite.Version)
	assert.InDelta(t, (0.8+0.4+0.2)/3, rep.Composite.Value, 1e-6)
	assert.Equal(t, 0.625, rep.Composite.Coverage)
	require.NotNil(t, rep.Composite.Confidence)
	assert.InDelta(t, (1+0.5+1)/3, *rep.Composite.Confidence, 1e-6)
	assert.Contains(t, rep.Composite.Note, "Human-only")
	sum := 0.0
	for _, w := range rep.Composite.Weights {
		sum += w.Weight
	}
	assert.InDelta(t, 1.0, sum, 1e-9)
}

func TestExplainAndResolveUnitRef(t *testing.T) {
	rep := &model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Units: []model.Unit{
			{ID: "repo", Kind: model.UnitRepo, Name: "repo"},
			{ID: "file:pkg/a.go", Kind: model.UnitFile, Name: "pkg/a.go", Path: "pkg/a.go", Package: "pkg"},
			{ID: "function:pkg/a.go:Handler", Kind: model.UnitFunction, Name: "Handler", Path: "pkg/a.go", Package: "pkg", StartLine: 10, EndLine: 30},
			{ID: "function:pkg/a.go:helper", Kind: model.UnitFunction, Name: "helper", Path: "pkg/a.go", Package: "pkg", StartLine: 32, EndLine: 40},
		},
		Observations: []model.Observation{
			obs("function:pkg/a.go:Handler", model.AxisComprehension, "comprehension.function.cyclomatic", 7, 0.39, 1, 1, "pkg/a.go:10-30"),
			obs("function:pkg/a.go:Handler", model.AxisComprehension, "comprehension.function.nesting", 3, 0.5, 1, 1, "pkg/a.go:10-30"),
			unknownObs("function:pkg/a.go:helper", model.AxisComprehension, "comprehension.function.cyclomatic"),
		},
	}
	stats := []model.UnitStats{{UnitID: "function:pkg/a.go:Handler", LOC: 21, Churn: 2}}
	exp, err := score.Explain(rep, stats, "function:pkg/a.go:Handler")
	require.NoError(t, err)
	assert.Equal(t, "function:pkg/a.go:Handler", exp.Unit.ID)
	require.Len(t, exp.Axes, 1)
	assert.Equal(t, model.AxisComprehension, exp.Axes[0].Axis)
	assert.InDelta(t, (0.39+0.5)/2, exp.Axes[0].Severity, 1e-6)
	assert.Equal(t, []string{"comprehension.function.cyclomatic", "comprehension.function.nesting"}, exp.Axes[0].Signals)
	require.Len(t, exp.Observations, 2)
	assert.NotEmpty(t, exp.Observations[0].Normalization)
	assert.NotEmpty(t, exp.Observations[0].Description)
	assert.Greater(t, exp.Exposure, 0.0)

	_, err = score.Explain(rep, stats, "file:nope.go")
	assert.Error(t, err)

	id, err := score.ResolveUnitRef(rep, "pkg/a.go:15")
	require.NoError(t, err)
	assert.Equal(t, "function:pkg/a.go:Handler", id)
	id, err = score.ResolveUnitRef(rep, "pkg/a.go:35")
	require.NoError(t, err)
	assert.Equal(t, "function:pkg/a.go:helper", id)
	id, err = score.ResolveUnitRef(rep, "pkg/a.go")
	require.NoError(t, err)
	assert.Equal(t, "file:pkg/a.go", id)
	id, err = score.ResolveUnitRef(rep, "pkg/a.go:99")
	require.NoError(t, err)
	assert.Equal(t, "file:pkg/a.go", id)
	_, err = score.ResolveUnitRef(rep, "missing.go")
	assert.Error(t, err)
}

func TestDiffAxisAndUnitChanges(t *testing.T) {
	mk := func(commit string, sev float64, extraUnit bool) *model.Report {
		units := []model.Unit{
			{ID: "repo", Kind: model.UnitRepo, Name: "repo"},
			{ID: "file:a.go", Kind: model.UnitFile, Name: "a.go", Path: "a.go"},
		}
		if extraUnit {
			units = append(units, model.Unit{ID: "file:b.go", Kind: model.UnitFile, Name: "b.go", Path: "b.go"})
		}
		return &model.Report{
			SchemaVersion: model.SchemaVersion,
			ToolVersion:   model.ToolVersion,
			ConfigHash:    "sha256:cfg",
			Repo:          model.RepoInfo{VCS: "git", Rev: commit, Commit: commit},
			Units:         units,
			Observations: []model.Observation{
				obs("file:a.go", model.AxisComprehension, "comprehension.file.length", 100, sev, 1, 1),
			},
		}
	}
	base := mk("base", 0.2, false)
	head := mk("head", 0.6, true)
	require.NoError(t, score.Aggregate(base, nil, score.Options{Axes: []string{model.AxisComprehension}}))
	require.NoError(t, score.Aggregate(head, nil, score.Options{Axes: []string{model.AxisComprehension}}))

	d := score.Diff(base, head)
	require.Len(t, d.Axes, 1)
	a := d.Axes[0]
	assert.Equal(t, model.AxisComprehension, a.Axis)
	require.NotNil(t, a.Base)
	require.NotNil(t, a.Head)
	require.NotNil(t, a.Delta)
	assert.InDelta(t, 0.4, *a.Delta, 1e-6)
	assert.Equal(t, []string{"file:b.go"}, d.UnitsAdded)
	assert.Empty(t, d.UnitsRemoved)
	require.Len(t, d.Worsened, 1)
	assert.Equal(t, "file:a.go", d.Worsened[0].UnitID)
	assert.InDelta(t, 0.4, d.Worsened[0].Delta, 1e-6)
	assert.Empty(t, d.Improved)
}

func TestBurdenVectorSortedAndUnknownOmitted(t *testing.T) {
	rep, stats := baseReport()
	require.NoError(t, score.Aggregate(rep, stats, score.Options{Axes: []string{model.AxisComprehension}}))
	bv := score.BurdenVector(rep, stats)
	require.NotEmpty(t, bv)
	assert.Equal(t, "file:a.go", bv[0].UnitID)
	assert.Equal(t, model.AxisComprehension, bv[0].Axis)
	assert.InDelta(t, 0.8, bv[0].Severity, 1e-6)
	assert.InDelta(t, 0.8, bv[0].Priority, 1e-6)
	for i := 1; i < len(bv); i++ {
		assert.GreaterOrEqual(t, bv[i-1].Priority, bv[i].Priority)
	}
	for _, b := range bv {
		assert.NotEqual(t, "file:c.go", b.UnitID, "unknown unit-axis pairs must be omitted, not scored zero")
	}
}
