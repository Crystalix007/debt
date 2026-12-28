package model

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAxisOrderAndValidation(t *testing.T) {
	require.Len(t, Axes, 8)
	assert.Equal(t, []string{
		"comprehension", "coupling", "accretion", "fragility",
		"correctness", "malleability", "performance", "operations",
	}, Axes)
	for i, a := range Axes {
		assert.True(t, IsAxis(a))
		assert.Equal(t, i, AxisIndex(a))
	}
	assert.False(t, IsAxis("history"))
	assert.Equal(t, len(Axes), AxisIndex("nope"))
}

func TestMeasuredObservationClampsAndValidates(t *testing.T) {
	o := Measured("file:a.go", AxisComprehension, "size", "comprehension.file.length",
		123.4567891, "lines", 1.7, 1.2, 0.3333333,
		MethodDeterministic, DeterminismReproducible, []string{"a.go:1-10"}, ToolVersion, "sha256:cfg", "v1")
	require.NotNil(t, o.RawValue)
	assert.Equal(t, 123.456789, *o.RawValue)
	require.NotNil(t, o.NormalizedSeverity)
	assert.Equal(t, 1.0, *o.NormalizedSeverity)
	assert.Equal(t, 1.0, o.Coverage)
	assert.Equal(t, 0.333333, o.Confidence)
	assert.Equal(t, StatusMeasured, o.Status)
	require.NoError(t, ValidateObservation(o))
}

func TestUnknownObservationIsNeverZero(t *testing.T) {
	o := UnknownObservation("repo", AxisFragility, "fix_rate", "fragility.repo.fix_rate",
		"ratio", "no git history", MethodHistory, DeterminismReproducible,
		[]string{"repo"}, ToolVersion, "sha256:cfg", "v1")
	assert.Nil(t, o.RawValue)
	assert.Nil(t, o.NormalizedSeverity)
	assert.Equal(t, StatusUnknown, o.Status)
	assert.Equal(t, 0.0, o.Coverage)
	require.NoError(t, ValidateObservation(o))

	b, err := json.Marshal(o)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(b, &decoded))
	assert.Nil(t, decoded["raw_value"])
	assert.Nil(t, decoded["normalized_severity"])
	assert.Equal(t, "unknown", decoded["status"])
}

func TestValidateObservationRejectsInvalidValues(t *testing.T) {
	bad := Measured("file:a.go", AxisCorrectness, "x", "s", 1, "count", 0.5, 1, 1,
		MethodDeterministic, DeterminismReproducible, nil, ToolVersion, "cfg", "v1")
	sev := 1.2
	bad.NormalizedSeverity = &sev
	assert.Error(t, ValidateObservation(bad))

	bad2 := Measured("file:a.go", "not-an-axis", "x", "s", 1, "count", 0.5, 1, 1,
		MethodDeterministic, DeterminismReproducible, nil, ToolVersion, "cfg", "v1")
	assert.Error(t, ValidateObservation(bad2))

	bad3 := Measured("file:a.go", AxisCorrectness, "x", "s", 1, "count", 0.5, 1, 1,
		MethodDeterministic, DeterminismReproducible, nil, ToolVersion, "cfg", "v1")
	bad3.Status = StatusUnknown
	assert.Error(t, ValidateObservation(bad3))
}

func TestSortReportAndCanonicalJSONAreDeterministic(t *testing.T) {
	obsA := Measured("file:a.go", AxisComprehension, "size", "comprehension.file.length",
		10, "lines", 0.1, 1, 1, MethodDeterministic, DeterminismReproducible, []string{"a.go"}, ToolVersion, "cfg", "v1")
	obsB := Measured("file:b.go", AxisCoupling, "deps", "coupling.file.external_imports",
		2, "imports", 0.2, 1, 1, MethodDeterministic, DeterminismReproducible, []string{"b.go"}, ToolVersion, "cfg", "v1")
	base := Report{
		SchemaVersion: SchemaVersion,
		ToolVersion:   ToolVersion,
		ConfigHash:    "cfg",
		Units: []Unit{
			{ID: "file:b.go", Kind: UnitFile, Name: "b.go", Path: "b.go"},
			{ID: "file:a.go", Kind: UnitFile, Name: "a.go", Path: "a.go"},
		},
		Observations: []Observation{obsB, obsA},
		Axes: []AxisSummary{
			{Axis: AxisCoupling, SignalIDs: []string{"z", "a"}},
			{Axis: AxisComprehension, SignalIDs: []string{}},
		},
	}
	other := base
	other.Units = []Unit{base.Units[1], base.Units[0]}
	other.Observations = []Observation{obsA, obsB}
	other.Axes = []AxisSummary{base.Axes[1], base.Axes[0]}

	j1, err := CanonicalJSON(base)
	require.NoError(t, err)
	j2, err := CanonicalJSON(other)
	require.NoError(t, err)
	assert.Equal(t, string(j1), string(j2))

	var decoded Report
	require.NoError(t, json.Unmarshal(j1, &decoded))
	assert.Equal(t, AxisComprehension, decoded.Axes[0].Axis)
	assert.Equal(t, "file:a.go", decoded.Units[0].ID)
	assert.Equal(t, "comprehension.file.length", decoded.Observations[0].SignalID)
	// Canonical JSON carries no wall-clock fields.
	assert.NotContains(t, string(j1), "timestamp")
	assert.NotContains(t, string(j1), "generated_at")
}

func TestValidateReportRejectsDanglingObservation(t *testing.T) {
	rep := Report{
		SchemaVersion: SchemaVersion,
		ToolVersion:   ToolVersion,
		ConfigHash:    "cfg",
		Units:         []Unit{{ID: "repo", Kind: UnitRepo, Name: "repo"}},
		Observations: []Observation{Measured("file:missing.go", AxisComprehension, "x", "s",
			1, "count", 0.1, 1, 1, MethodDeterministic, DeterminismReproducible, nil, ToolVersion, "cfg", "v1")},
	}
	assert.Error(t, ValidateReport(rep))
}
