package report_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/score"
	"github.com/Crystalix007/debt/internal/signals"
)

func sampleReport(t *testing.T, withComposite bool) model.Report {
	t.Helper()
	obs := model.Measured("file:a.go", model.AxisComprehension, "size", "comprehension.file.length",
		120, "lines", 0.3, 1, 1, model.MethodDeterministic, model.DeterminismReproducible,
		[]string{"a.go:1-40"}, model.ToolVersion, "sha256:cfg", "v1")
	rep := model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    "sha256:cfg",
		Repo:          model.RepoInfo{VCS: "git", Rev: "HEAD", Commit: "deadbeef", Files: 1, GoFiles: 1, HistoryWindow: 10},
		Units:         []model.Unit{{ID: "repo", Kind: model.UnitRepo, Name: "repo"}, {ID: "file:a.go", Kind: model.UnitFile, Name: "a.go", Path: "a.go"}},
		Observations:  []model.Observation{obs},
	}
	require.NoError(t, score.Aggregate(&rep, []model.UnitStats{{UnitID: "file:a.go", LOC: 120}}, score.Options{
		Axes:             []string{model.AxisComprehension},
		IncludeComposite: withComposite,
	}))
	return rep
}

func TestJSONReportIsDeterministicAndSchemaVersioned(t *testing.T) {
	rep := sampleReport(t, false)
	b1, err := report.JSON(rep)
	require.NoError(t, err)
	b2, err := report.JSON(rep)
	require.NoError(t, err)
	assert.Equal(t, string(b1), string(b2))

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(b1, &decoded))
	assert.Equal(t, model.SchemaVersion, decoded["schema_version"])
	assert.Equal(t, model.ToolVersion, decoded["tool_version"])
	assert.NotContains(t, decoded, "composite")
	assert.NotContains(t, string(b1), "timestamp")
}

func TestTextAndMarkdownRenderings(t *testing.T) {
	rep := sampleReport(t, false)
	txt := report.Text(rep)
	assert.Contains(t, txt, "debt report")
	assert.Contains(t, txt, "comprehension")
	assert.Contains(t, txt, "file:a.go")
	assert.NotContains(t, txt, "composite (")
	md := report.Markdown(rep)
	assert.Contains(t, md, "# debt report")
	assert.Contains(t, md, "| comprehension |")
	assert.NotContains(t, md, "## Composite")

	repC := sampleReport(t, true)
	txtC := report.Text(repC)
	assert.Contains(t, txtC, "composite (debt.composite/v1, human-only)")
	mdC := report.Markdown(repC)
	assert.Contains(t, mdC, "## Composite (human-only)")
}

func TestTargetsDocumentRendering(t *testing.T) {
	rep := sampleReport(t, false)
	doc := report.BuildTargetsDocument(rep, 5)
	assert.Equal(t, report.TargetsSchemaVersion, doc.SchemaVersion)
	assert.Equal(t, []string{model.AxisComprehension}, doc.Axes)
	b, err := report.JSONTargets(doc)
	require.NoError(t, err)
	var decoded report.TargetsDocument
	require.NoError(t, json.Unmarshal(b, &decoded))
	assert.Equal(t, doc.Targets, decoded.Targets)
	txt := report.TextTargets(doc)
	assert.Contains(t, txt, "debt targets")
	assert.Contains(t, txt, "file:a.go")
}

func TestExplainDiffMetricsAndVersionRenderings(t *testing.T) {
	rep := sampleReport(t, false)
	exp, err := score.Explain(&rep, []model.UnitStats{{UnitID: "file:a.go", LOC: 120}}, "file:a.go")
	require.NoError(t, err)
	txt := report.TextExplain(*exp)
	assert.Contains(t, txt, "file:a.go")
	assert.Contains(t, txt, "normalization:")
	assert.Contains(t, report.MarkdownExplain(*exp), "# Unit `file:a.go`")
	jb, err := report.JSONExplain(*exp)
	require.NoError(t, err)
	assert.Contains(t, string(jb), `"debt.explain/v1"`)

	base := sampleReport(t, false)
	head := sampleReport(t, false)
	head.Repo.Commit = "feedface"
	diff := score.Diff(&base, &head)
	dt := report.TextDiff(*diff)
	assert.Contains(t, dt, "debt diff")
	assert.Contains(t, report.MarkdownDiff(*diff), "# debt diff")
	dj, err := report.JSONDiff(*diff)
	require.NoError(t, err)
	var decoded model.DiffReport
	require.NoError(t, json.Unmarshal(dj, &decoded))
	assert.Equal(t, model.DiffSchemaVersion, decoded.SchemaVersion)

	defs := signals.Definitions()
	mt := report.TextMetrics(defs)
	assert.Contains(t, mt, "comprehension.function.cyclomatic")
	mj, err := report.JSONMetrics(defs)
	require.NoError(t, err)
	var decodedDefs []signals.SignalDef
	require.NoError(t, json.Unmarshal(mj, &decodedDefs))
	assert.Len(t, decodedDefs, len(defs))

	assert.Contains(t, report.TextVersion(), model.SchemaVersion)
	vj, err := report.JSONVersion()
	require.NoError(t, err)
	assert.Contains(t, string(vj), model.ToolVersion)
}
