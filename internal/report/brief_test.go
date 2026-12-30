package report_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/score"
)

func TestBriefDocumentSchemaBoundedTargetsAndEvidence(t *testing.T) {
	longEvidence := "a " + strings.Repeat("x", 300) + "\nsecond line"
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo: model.RepoInfo{
			VCS: "git", Rev: "HEAD", Commit: "deadbeef",
			Files: 3, GoFiles: 3, TestGoFiles: 1,
		},
		Units: []model.Unit{
			{ID: "repo", Kind: model.UnitRepo, Name: "repo"},
			{ID: "file:a.go", Kind: model.UnitFile, Name: "a.go", Path: "a.go"},
			{ID: "file:b.go", Kind: model.UnitFile, Name: "b.go", Path: "b.go"},
			{ID: "file:c.go", Kind: model.UnitFile, Name: "c.go", Path: "c.go"},
		},
		Observations: []model.Observation{
			model.Measured("file:a.go", model.AxisComprehension, "size", "comprehension.file.length",
				200, "lines", 0.8, 1, 1, model.MethodDeterministic, model.DeterminismReproducible,
				[]string{longEvidence, "ev2", "ev3", "ev4"}, model.ToolVersion, "sha256:cfg", "v1"),
			model.Measured("file:b.go", model.AxisPerformance, "poll", "performance.file.polling_calls",
				5, "calls", 0.6, 1, 0.9, model.MethodDeterministic, model.DeterminismReproducible,
				[]string{"b.go:1"}, model.ToolVersion, "sha256:cfg", "v1"),
			model.Measured("file:c.go", model.AxisComprehension, "size", "comprehension.file.length",
				100, "lines", 0.4, 1, 1, model.MethodDeterministic, model.DeterminismReproducible,
				[]string{"c.go:1"}, model.ToolVersion, "sha256:cfg", "v1"),
		},
	}
	require.NoError(t, score.Aggregate(&rep, []model.UnitStats{
		{UnitID: "file:a.go", LOC: 200},
		{UnitID: "file:b.go", LOC: 10},
		{UnitID: "file:c.go", LOC: 100},
	}, score.Options{TopPerAxis: 10}))

	doc := report.BuildBriefDocument(rep, 2)
	assert.Equal(t, report.BriefSchemaVersion, doc.SchemaVersion)
	assert.Equal(t, model.ToolVersion, doc.ToolVersion)
	assert.Equal(t, "sha256:cfg", doc.ConfigHash)
	assert.Equal(t, "git", doc.Repo.VCS)
	assert.Equal(t, "HEAD", doc.Repo.Rev)
	assert.Equal(t, "deadbeef", doc.Repo.Commit)
	assert.Equal(t, 3, doc.Repo.Files)
	assert.Equal(t, 3, doc.Repo.GoFiles)
	assert.Equal(t, 1, doc.Repo.TestGoFiles)
	require.Len(t, doc.Axes, len(model.Axes))
	assert.Equal(t, model.AxisComprehension, doc.Axes[0].Axis)
	assert.Equal(t, model.AxisStatusMeasured, doc.Axes[0].Status)
	require.Len(t, doc.Targets, 2)
	assert.Equal(t, "file:a.go", doc.Targets[0].UnitID)
	assert.Equal(t, "file:c.go", doc.Targets[1].UnitID)
	assert.GreaterOrEqual(t, doc.Targets[0].Priority, doc.Targets[1].Priority)
	require.LessOrEqual(t, len(doc.Targets[0].Evidence), report.MaxBriefEvidence)
	for _, ev := range doc.Targets[0].Evidence {
		assert.LessOrEqual(t, len([]rune(ev)), report.MaxBriefEvidenceChars)
		assert.NotContains(t, ev, "\n")
	}
	require.NotEmpty(t, doc.Targets[0].Evidence)
	assert.True(t, strings.HasSuffix(doc.Targets[0].Evidence[0], "..."))
	assert.NotEmpty(t, doc.Targets[0].Signals)

	json1, err := report.JSONBrief(doc)
	require.NoError(t, err)
	json2, err := report.JSONBrief(doc)
	require.NoError(t, err)
	assert.Equal(t, string(json1), string(json2))
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(json1, &decoded))
	assert.Equal(t, report.BriefSchemaVersion, decoded["schema_version"])
	assert.NotContains(t, decoded, "units")
	assert.NotContains(t, decoded, "observations")
	assert.NotContains(t, string(json1), "timestamp")
	assert.Less(t, len(json1), 8192)

	text1 := report.TextBrief(doc)
	text2 := report.TextBrief(doc)
	assert.Equal(t, text1, text2)
	assert.Contains(t, text1, "debt brief (debt.brief/v1)")
	assert.Contains(t, text1, "interpretation:")
	assert.Contains(t, text1, "not a scalar fitness")
	assert.Contains(t, text1, "file:a.go")
	assert.Contains(t, text1, "comprehension")
}

func TestBriefTargetGlobalOrderingAndTieBreaks(t *testing.T) {
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo:          model.RepoInfo{VCS: "none", Files: 4, GoFiles: 4},
		Targets: []model.Target{
			{UnitID: "file:z.go", UnitKind: model.UnitFile, Axis: model.AxisPerformance, Priority: 0.5, Signals: []string{"s"}, Evidence: []string{"z"}},
			{UnitID: "file:b.go", UnitKind: model.UnitFile, Axis: model.AxisComprehension, Priority: 0.5, Signals: []string{"s"}, Evidence: []string{"b"}},
			{UnitID: "file:a.go", UnitKind: model.UnitFile, Axis: model.AxisComprehension, Priority: 0.5, Signals: []string{"s"}, Evidence: []string{"a"}},
			{UnitID: "file:c.go", UnitKind: model.UnitFile, Axis: model.AxisAccretion, Priority: 0.9, Signals: []string{"s"}, Evidence: []string{"c"}},
		},
	}
	doc := report.BuildBriefDocument(rep, 2)
	require.Len(t, doc.Targets, 2)
	assert.Equal(t, "file:c.go", doc.Targets[0].UnitID)
	assert.Equal(t, "file:a.go", doc.Targets[1].UnitID)

	full := report.BuildBriefDocument(rep, 10)
	require.Len(t, full.Targets, 4)
	got := []string{full.Targets[0].UnitID, full.Targets[1].UnitID, full.Targets[2].UnitID, full.Targets[3].UnitID}
	assert.Equal(t, []string{"file:c.go", "file:a.go", "file:b.go", "file:z.go"}, got)
}

func TestBriefUnknownAxesAndNoTargets(t *testing.T) {
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo:          model.RepoInfo{VCS: "none", Files: 1, GoFiles: 1},
		Axes: []model.AxisSummary{
			{Axis: model.AxisFragility, Status: model.AxisStatusUnknown, Coverage: 0},
		},
	}
	doc := report.BuildBriefDocument(rep, report.DefaultBriefTop)
	require.Len(t, doc.Axes, 1)
	ax := doc.Axes[0]
	assert.Equal(t, model.AxisFragility, ax.Axis)
	assert.Equal(t, model.AxisStatusUnknown, ax.Status)
	assert.Zero(t, ax.Coverage)
	assert.Nil(t, ax.Confidence)
	assert.Nil(t, ax.Density)
	assert.Nil(t, ax.Mass)
	assert.Nil(t, ax.Systemic)
	assert.Empty(t, doc.Targets)

	b, err := report.JSONBrief(doc)
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"rev"`)
	assert.NotContains(t, string(b), `"commit"`)
	assert.NotContains(t, string(b), `"units"`)
	assert.NotContains(t, string(b), `"observations"`)
	var decoded report.BriefDocument
	require.NoError(t, json.Unmarshal(b, &decoded))
	require.Len(t, decoded.Axes, 1)
	assert.Nil(t, decoded.Axes[0].Confidence)

	txt := report.TextBrief(doc)
	assert.Contains(t, txt, "vcs=none")
	assert.Contains(t, txt, "fragility")
	assert.Contains(t, txt, "unknown")
	assert.Contains(t, txt, "(none)")
	assert.Contains(t, txt, "interpretation:")
}
