package signals_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/golang"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/signals"
	"github.com/Crystalix007/debt/internal/vcs"
)

func inputFile(path, content string) golang.InputFile {
	return golang.InputFile{Path: path, Data: []byte(content), Head: []byte(content), Size: int64(len(content))}
}

func TestRegistryCompleteAndValid(t *testing.T) {
	require.NoError(t, signals.Validate())
	defs := signals.Definitions()
	assert.GreaterOrEqual(t, len(defs), 16)
	seen := make(map[string]bool)
	perAxis := make(map[string]int)
	for i, d := range defs {
		assert.False(t, seen[d.ID], "duplicate signal id %s", d.ID)
		seen[d.ID] = true
		assert.NotEmpty(t, d.Description)
		assert.NotEmpty(t, d.Normalization)
		assert.NotEmpty(t, d.Subdimension)
		assert.NotEmpty(t, d.Version)
		assert.Equal(t, model.DeterminismReproducible, d.Determinism)
		assert.GreaterOrEqual(t, d.BaseConfidence, 0.0)
		assert.LessOrEqual(t, d.BaseConfidence, 1.0)
		perAxis[d.Axis]++
		if i > 0 {
			prev := defs[i-1]
			assert.LessOrEqual(t, model.AxisIndex(prev.Axis), model.AxisIndex(d.Axis))
		}
		got, ok := signals.Def(d.ID)
		require.True(t, ok)
		assert.Equal(t, d, got)
	}
	for _, axis := range model.Axes {
		assert.GreaterOrEqual(t, perAxis[axis], 2, "axis %s needs at least 2 signals", axis)
		assert.NotEmpty(t, signals.ForAxis(axis))
	}
	_, ok := signals.Def("does.not.exist")
	assert.False(t, ok)
}

func TestNormalizationTransforms(t *testing.T) {
	assert.InDelta(t, 0.5, signals.Saturating(10, 1, 9), 1e-9)
	assert.Equal(t, 0.0, signals.Saturating(1, 1, 9))
	assert.Equal(t, 0.0, signals.Saturating(0, 1, 9))
	assert.Greater(t, signals.Saturating(20, 1, 9), 0.7)
	assert.LessOrEqual(t, signals.Saturating(1e9, 1, 9), 1.0)
	assert.InDelta(t, 0.5, signals.RatioSeverity(0.3, 0.3), 1e-9)
	assert.Equal(t, 0.0, signals.HigherBetter(0.5, 0.5))
	assert.Equal(t, 0.0, signals.HigherBetter(0.9, 0.5))
	assert.Equal(t, 1.0, signals.HigherBetter(0, 0.5))
	assert.InDelta(t, 0.5, signals.HigherBetter(0.25, 0.5), 1e-9)
}

const signalFixture = `package pkg

import (
	"flag"
	"time"
)

// TODO: legacy shim around old path.
type API interface {
	A()
	B()
}

func F(x int, b bool) int {
	_ = flag.Bool("x", false, "")
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if b {
				time.Sleep(time.Second)
			}
		}
	}
	go func() {}()
	_ = g()
	if x > 1 {
		panic("x")
	}
	return x
}

func g() error { return nil }
`

const signalTestFixture = `package pkg

import "testing"

func TestF(t *testing.T) {
	t.Skip("later")
}
`

func TestEvaluateInvariantsAllAxesCovered(t *testing.T) {
	rm := golang.Analyze([]golang.InputFile{
		inputFile("go.mod", "module example.com/fixture\n\ngo 1.25.0\n"),
		inputFile("pkg/a.go", signalFixture),
		inputFile("pkg/a_test.go", signalTestFixture),
		{Path: "bin/tool", Binary: true, Size: 2048, Head: []byte{0, 1, 2}, Data: nil},
		inputFile("Makefile", "build:\n\tgo build ./...\n"),
	})
	hist := &signals.HistoryData{
		Window: 100,
		Commits: []vcs.Commit{
			{SHA: "c4", AuthorName: "Bob", AuthorEmail: "bob@example.com", Subject: "fix: add regression test", Changes: []vcs.Change{
				{Status: "M", Path: "pkg/a.go"}, {Status: "A", Path: "pkg/a_test.go"},
			}},
			{SHA: "c3", AuthorName: "Bob", AuthorEmail: "bob@example.com", Subject: "fix: repair handler", Changes: []vcs.Change{
				{Status: "M", Path: "pkg/a.go"},
			}},
			{SHA: "c2", AuthorName: "Alice", AuthorEmail: "alice@example.com", Subject: "refactor: rename old", Changes: []vcs.Change{
				{Status: "R", Score: 100, OldPath: "pkg/old.go", Path: "pkg/a.go"},
			}},
			{SHA: "c1", AuthorName: "Alice", AuthorEmail: "alice@example.com", Subject: "feat: add old", Changes: []vcs.Change{
				{Status: "A", Path: "pkg/old.go"},
			}},
		},
	}
	res := signals.Evaluate(signals.Input{
		Go:          rm,
		History:     hist,
		ToolVersion: model.ToolVersion,
		ConfigHash:  "sha256:test",
	})
	require.NotEmpty(t, res.Observations)
	require.NotEmpty(t, res.Units)

	unitIDs := make(map[string]bool)
	for _, u := range res.Units {
		assert.False(t, unitIDs[u.ID], "duplicate unit %s", u.ID)
		unitIDs[u.ID] = true
	}
	bySignalUnit := make(map[string]model.Observation)
	for _, o := range res.Observations {
		require.NoError(t, model.ValidateObservation(o), "observation %s/%s", o.SignalID, o.UnitID)
		assert.True(t, unitIDs[o.UnitID], "observation references missing unit %s", o.UnitID)
		def, ok := signals.Def(o.SignalID)
		require.True(t, ok, "unknown signal %s", o.SignalID)
		assert.Equal(t, def.Axis, o.Axis)
		assert.Equal(t, def.Method, o.Method)
		assert.Equal(t, def.Version, o.SignalVersion)
		bySignalUnit[o.SignalID+"|"+o.UnitID] = o
	}

	// Every axis has at least one measured observation and positive coverage.
	measuredByAxis := make(map[string]int)
	for _, o := range res.Observations {
		if o.Status == model.StatusMeasured {
			measuredByAxis[o.Axis]++
			require.NotNil(t, o.NormalizedSeverity)
			assert.GreaterOrEqual(t, *o.NormalizedSeverity, 0.0)
			assert.LessOrEqual(t, *o.NormalizedSeverity, 1.0)
			assert.GreaterOrEqual(t, o.Coverage, 0.0)
			assert.LessOrEqual(t, o.Coverage, 1.0)
			assert.GreaterOrEqual(t, o.Confidence, 0.0)
			assert.LessOrEqual(t, o.Confidence, 1.0)
		}
	}
	for _, axis := range model.Axes {
		assert.Greater(t, measuredByAxis[axis], 0, "axis %s has no measured observations", axis)
	}

	// Rename lineage: pkg/a.go churn includes old.go history (4 commits).
	churn, ok := bySignalUnit["fragility.file.churn|file:pkg/a.go"]
	require.True(t, ok)
	require.NotNil(t, churn.RawValue)
	assert.Equal(t, 4.0, *churn.RawValue)
	fixNoTest, ok := bySignalUnit["fragility.file.fix_without_test|file:pkg/a.go"]
	require.True(t, ok)
	require.NotNil(t, fixNoTest.RawValue)
	assert.Equal(t, 1.0, *fixNoTest.RawValue) // c3 only; c4 touched a test file

	// Repo history metrics.
	fixRate, ok := bySignalUnit["fragility.repo.fix_rate|repo"]
	require.True(t, ok)
	require.NotNil(t, fixRate.RawValue)
	assert.Equal(t, 0.5, *fixRate.RawValue)
	author, ok := bySignalUnit["fragility.repo.single_author_share|repo"]
	require.True(t, ok)
	require.NotNil(t, author.RawValue)
	assert.Equal(t, 0.5, *author.RawValue)
	require.NotNil(t, author.NormalizedSeverity)
	assert.Equal(t, 0.0, *author.NormalizedSeverity) // 50/50 split -> 0 severity

	// Binary artifact detected on file unit.
	bin, ok := bySignalUnit["operations.file.binary_artifact|file:bin/tool"]
	require.True(t, ok)
	require.NotNil(t, bin.RawValue)
	assert.Equal(t, 2048.0, *bin.RawValue)

	// Test coverage signals.
	skip, ok := bySignalUnit["correctness.file.skipped_tests|file:pkg/a_test.go"]
	require.True(t, ok)
	require.NotNil(t, skip.RawValue)
	assert.Equal(t, 1.0, *skip.RawValue)

	// Observations are in deterministic canonical order.
	for i := 1; i < len(res.Observations); i++ {
		a, b := res.Observations[i-1], res.Observations[i]
		if a.Axis == b.Axis && a.UnitID == b.UnitID {
			assert.LessOrEqual(t, a.SignalID, b.SignalID)
		}
	}

	// Two evaluations over the same inputs are identical.
	res2 := signals.Evaluate(signals.Input{
		Go: golang.Analyze([]golang.InputFile{
			inputFile("go.mod", "module example.com/fixture\n\ngo 1.25.0\n"),
			inputFile("pkg/a.go", signalFixture),
			inputFile("pkg/a_test.go", signalTestFixture),
			{Path: "bin/tool", Binary: true, Size: 2048, Head: []byte{0, 1, 2}, Data: nil},
			inputFile("Makefile", "build:\n\tgo build ./...\n"),
		}),
		History:     hist,
		ToolVersion: model.ToolVersion,
		ConfigHash:  "sha256:test",
	})
	assert.Equal(t, res.Observations, res2.Observations)
	assert.Equal(t, res.Units, res2.Units)
}

func TestMissingHistoryIsUnknownNotZero(t *testing.T) {
	rm := golang.Analyze([]golang.InputFile{inputFile("pkg/a.go", "package pkg\n\nfunc F() {}\n")})
	res := signals.Evaluate(signals.Input{
		Go:                       rm,
		History:                  nil,
		HistoryUnavailableReason: "not a git repository",
		ToolVersion:              model.ToolVersion,
		ConfigHash:               "sha256:test",
	})
	var fragilityUnknown, fragilityMeasured int
	for _, o := range res.Observations {
		require.NoError(t, model.ValidateObservation(o))
		if o.Axis != model.AxisFragility {
			continue
		}
		if o.Status == model.StatusUnknown {
			fragilityUnknown++
			assert.Nil(t, o.NormalizedSeverity)
			assert.Nil(t, o.RawValue)
			assert.Equal(t, "not a git repository", o.Reason)
		} else {
			fragilityMeasured++
		}
	}
	assert.Equal(t, 3, fragilityUnknown)
	assert.Equal(t, 0, fragilityMeasured)

	// No Go code: test-to-code ratio is unknown rather than zero debt.
	empty := signals.Evaluate(signals.Input{Go: &golang.RepoMetrics{}, ToolVersion: model.ToolVersion, ConfigHash: "sha256:test"})
	found := false
	for _, o := range empty.Observations {
		if o.SignalID == "correctness.repo.test_to_code_ratio" {
			found = true
			assert.Equal(t, model.StatusUnknown, o.Status)
			assert.Nil(t, o.NormalizedSeverity)
		}
	}
	assert.True(t, found)
}

func TestAxisFilterAndDeterminism(t *testing.T) {
	rm := golang.Analyze([]golang.InputFile{inputFile("pkg/a.go", signalFixture)})
	in := signals.Input{Go: rm, ToolVersion: model.ToolVersion, ConfigHash: "sha256:test", Axes: []string{"comprehension"}}
	r1 := signals.Evaluate(in)
	r2 := signals.Evaluate(in)
	assert.Equal(t, r1.Observations, r2.Observations)
	require.NotEmpty(t, r1.Observations)
	for _, o := range r1.Observations {
		assert.Equal(t, model.AxisComprehension, o.Axis)
	}
}

func TestSaturatingMonotonic(t *testing.T) {
	prev := -1.0
	for _, raw := range []float64{0, 1, 2, 5, 10, 20, 100} {
		v := signals.Saturating(raw, 1, 9)
		assert.GreaterOrEqual(t, v, prev)
		assert.LessOrEqual(t, v, 1.0)
		assert.False(t, math.IsNaN(v))
		prev = v
	}
}
