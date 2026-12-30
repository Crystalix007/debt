package baseline_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/baseline"
	"github.com/Crystalix007/debt/internal/model"
)

func axisSummary(axis, status string, density, mass, coverage float64) model.AxisSummary {
	s := model.AxisSummary{
		Axis:          axis,
		Status:        status,
		Coverage:      coverage,
		EligibleUnits: 1,
		MeasuredUnits: 1,
		UnknownUnits:  0,
	}
	if status != model.AxisStatusUnknown {
		s.Density = model.FloatPtr(density)
		s.Mass = model.FloatPtr(mass)
		s.Confidence = model.FloatPtr(0.9)
	} else {
		s.MeasuredUnits = 0
		s.UnknownUnits = 1
	}
	return s
}

func testReport(override map[string]model.AxisSummary) *model.Report {
	axes := make([]model.AxisSummary, 0, len(model.Axes))
	for _, axis := range model.Axes {
		if a, ok := override[axis]; ok {
			axes = append(axes, a)
			continue
		}
		axes = append(axes, axisSummary(axis, model.AxisStatusMeasured, 0.1, 1.0, 1.0))
	}
	return &model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo:          model.RepoInfo{VCS: "git", Commit: "abc123"},
		Units:         []model.Unit{{ID: "repo", Kind: model.UnitRepo}},
		Axes:          axes,
	}
}

func opts() baseline.Options {
	return baseline.Options{Tolerance: baseline.DefaultTolerance, CoverageFloor: model.LowCoverageFloor}
}

func TestFromReportMarshalDeterministicAndRoundTrip(t *testing.T) {
	rep := testReport(nil)
	b := baseline.FromReport(rep)
	require.NoError(t, baseline.Validate(b))
	assert.Equal(t, baseline.SchemaVersion, b.SchemaVersion)
	assert.Equal(t, rep.ToolVersion, b.ToolVersion)
	assert.Equal(t, rep.ConfigHash, b.ConfigHash)
	assert.Equal(t, "abc123", b.RepoCommit)
	assert.Equal(t, 1, b.Units)
	require.Len(t, b.Axes, 8)

	j1, err := baseline.Marshal(b)
	require.NoError(t, err)
	j2, err := baseline.Marshal(b)
	require.NoError(t, err)
	assert.Equal(t, string(j1), string(j2), "baseline JSON must be deterministic")

	file := filepath.Join(t.TempDir(), "baseline.json")
	require.NoError(t, baseline.Save(file, b))
	loaded, err := baseline.Load(file)
	require.NoError(t, err)
	assert.Equal(t, b, *loaded)
}

func TestCheckPassRegressionAndTolerance(t *testing.T) {
	baseRep := testReport(nil)
	base := baseline.FromReport(baseRep)

	doc, err := baseline.Check(base, baseRep, opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)
	assert.Empty(t, doc.Regressions)
	assert.Empty(t, doc.Backlog)
	require.Len(t, doc.Axes, 8)
	for _, a := range doc.Axes {
		assert.Equal(t, baseline.ResultPass, a.Result)
	}

	// Regression on comprehension density and mass.
	regRep := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusMeasured, 0.25, 2.5, 1.0),
	})
	doc, err = baseline.Check(base, regRep, opts())
	require.NoError(t, err)
	assert.False(t, doc.Passed)
	require.NotEmpty(t, doc.Regressions)
	kinds := map[string]bool{}
	for _, f := range doc.Regressions {
		kinds[f.Kind] = true
	}
	assert.True(t, kinds[baseline.KindDensityRegression])
	assert.True(t, kinds[baseline.KindMassRegression])
	for _, a := range doc.Axes {
		if a.Axis == model.AxisComprehension {
			assert.Equal(t, baseline.ResultRegression, a.Result)
			require.NotNil(t, a.DensityDelta)
			assert.InDelta(t, 0.15, *a.DensityDelta, 1e-9)
		}
	}

	// Within tolerance passes.
	within := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusMeasured, 0.105, 1.0, 1.0),
	})
	doc, err = baseline.Check(base, within, opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)

	// Larger tolerance accepts the regression.
	doc, err = baseline.Check(base, regRep, baseline.Options{Tolerance: 2.0, CoverageFloor: 0.5})
	require.NoError(t, err)
	assert.True(t, doc.Passed)

	// Improvement is reported but passes.
	better := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusMeasured, 0.02, 0.2, 1.0),
	})
	doc, err = baseline.Check(base, better, opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)
	for _, a := range doc.Axes {
		if a.Axis == model.AxisComprehension {
			assert.Equal(t, baseline.ResultImprovement, a.Result)
		}
	}
}

func TestCheckUnknownCoverageAndBacklogRules(t *testing.T) {
	// Both baseline and current unknown: reported unknown, not a regression.
	unknownRep := testReport(map[string]model.AxisSummary{
		model.AxisFragility: axisSummary(model.AxisFragility, model.AxisStatusUnknown, 0, 0, 0),
	})
	base := baseline.FromReport(unknownRep)
	doc, err := baseline.Check(base, unknownRep, opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)
	require.NotEmpty(t, doc.Unknowns)
	assert.Contains(t, doc.Unknowns[0], model.AxisFragility)
	for _, a := range doc.Axes {
		if a.Axis == model.AxisFragility {
			assert.Equal(t, baseline.ResultUnknown, a.Result)
		}
	}

	// Measured in baseline, unknown now: missing measurement is not low debt.
	measuredBase := baseline.FromReport(testReport(nil))
	doc, err = baseline.Check(measuredBase, unknownRep, opts())
	require.NoError(t, err)
	assert.False(t, doc.Passed)
	require.Len(t, doc.Regressions, 1)
	assert.Equal(t, baseline.KindUnknownRegression, doc.Regressions[0].Kind)
	assert.Equal(t, model.AxisFragility, doc.Regressions[0].Axis)

	// Unknown in baseline, measured now: new measurement, not a failure.
	doc, err = baseline.Check(base, testReport(nil), opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)
	for _, a := range doc.Axes {
		if a.Axis == model.AxisFragility {
			assert.Equal(t, baseline.ResultNewMeasurement, a.Result)
		}
	}

	// Low coverage regression goes to backlog, not failing regressions.
	lowBaseRep := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusLowConfidence, 0.1, 1.0, 0.4),
	})
	lowCurRep := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusLowConfidence, 0.5, 5.0, 0.4),
	})
	doc, err = baseline.Check(baseline.FromReport(lowBaseRep), lowCurRep, opts())
	require.NoError(t, err)
	assert.True(t, doc.Passed)
	assert.Empty(t, doc.Regressions)
	require.NotEmpty(t, doc.Backlog)
	for _, f := range doc.Backlog {
		assert.Equal(t, model.AxisComprehension, f.Axis)
	}
	for _, a := range doc.Axes {
		if a.Axis == model.AxisComprehension {
			assert.Equal(t, baseline.ResultBacklog, a.Result)
		}
	}

	// Coverage drop beyond tolerance (or below floor) is a regression.
	covCurRep := testReport(map[string]model.AxisSummary{
		model.AxisComprehension: axisSummary(model.AxisComprehension, model.AxisStatusLowConfidence, 0.1, 1.0, 0.4),
	})
	doc, err = baseline.Check(measuredBase, covCurRep, opts())
	require.NoError(t, err)
	assert.False(t, doc.Passed)
	foundCoverage := false
	for _, f := range doc.Regressions {
		if f.Kind == baseline.KindCoverageRegression {
			foundCoverage = true
		}
	}
	assert.True(t, foundCoverage)
}

func TestCheckVersionMismatchAndInvalidOptions(t *testing.T) {
	rep := testReport(nil)
	base := baseline.FromReport(rep)

	base.ToolVersion = "0.0.1"
	_, err := baseline.Check(base, rep, opts())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tool_version")

	base = baseline.FromReport(rep)
	base.ConfigHash = "sha256:other"
	_, err = baseline.Check(base, rep, opts())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config_hash")

	base = baseline.FromReport(rep)
	_, err = baseline.Check(base, rep, baseline.Options{Tolerance: -1, CoverageFloor: 0.5})
	assert.Error(t, err)
	_, err = baseline.Check(base, rep, baseline.Options{Tolerance: 0.01, CoverageFloor: 2})
	assert.Error(t, err)
}
