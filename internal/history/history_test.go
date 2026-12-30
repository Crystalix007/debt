package history_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/testutil"
)

func TestSampleIndices(t *testing.T) {
	assert.Equal(t, []int{0, 1, 2, 3}, history.SampleIndices(4, 1))
	assert.Equal(t, []int{0, 2, 4, 6, 8, 9}, history.SampleIndices(10, 2))
	assert.Equal(t, []int{0, 4, 8, 9}, history.SampleIndices(10, 4))
	assert.Equal(t, []int{0, 9}, history.SampleIndices(10, 20))
	assert.Equal(t, []int{}, history.SampleIndices(0, 3))
}

func TestTheilSenSlopeRobustToOutlier(t *testing.T) {
	pts := []history.SeriesPoint{
		{X: 0, Y: 0}, {X: 1, Y: 1}, {X: 2, Y: 2}, {X: 3, Y: 3}, {X: 4, Y: 100},
	}
	slope, lo, hi, ok := history.TheilSenSlope(pts)
	require.True(t, ok)
	assert.InDelta(t, 1.0, slope, 1e-9)
	assert.LessOrEqual(t, lo, slope)
	assert.GreaterOrEqual(t, hi, slope)

	_, _, _, ok = history.TheilSenSlope([]history.SeriesPoint{{X: 0, Y: 1}})
	assert.False(t, ok)
	_, _, _, ok = history.TheilSenSlope([]history.SeriesPoint{{X: 1, Y: 1}, {X: 1, Y: 2}})
	assert.False(t, ok)
}

func syntheticPoint(index, commitIndex int, density, mass float64) history.Point {
	axes := make([]history.AxisPoint, 0, len(model.Axes))
	for _, axis := range model.Axes {
		ap := history.AxisPoint{Axis: axis, Status: model.AxisStatusUnknown}
		if axis == model.AxisComprehension {
			ap = history.AxisPoint{
				Axis:     axis,
				Status:   model.AxisStatusMeasured,
				Density:  model.FloatPtr(density),
				Mass:     model.FloatPtr(mass),
				Coverage: 1,
			}
		}
		axes = append(axes, ap)
	}
	return history.Point{
		Index:       index,
		CommitIndex: commitIndex,
		Commit:      "commit-" + string(rune('a'+index)),
		Parents:     []string{},
		Axes:        axes,
	}
}

func TestBuildTrendsAndEventsArithmetic(t *testing.T) {
	points := []history.Point{
		syntheticPoint(0, 0, 0.10, 1.0),
		syntheticPoint(1, 1, 0.20, 2.0),
		syntheticPoint(2, 2, 0.15, 1.5),
	}
	trends := history.BuildTrends(points)
	require.Len(t, trends, len(model.Axes)*3)
	byKey := make(map[string]history.Trend, len(trends))
	for _, tr := range trends {
		byKey[tr.Axis+"|"+tr.Metric] = tr
	}
	density := byKey[model.AxisComprehension+"|density"]
	assert.Equal(t, history.TrendMeasured, density.Status)
	assert.Equal(t, 3, density.Points)
	require.NotNil(t, density.Slope)
	// Pairwise slopes: (0.2-0.1)/1=0.1, (0.15-0.1)/2=0.025, (0.15-0.2)/1=-0.05; median 0.025.
	assert.InDelta(t, 0.025, *density.Slope, 1e-9)
	require.NotNil(t, density.MedianDelta)
	// Consecutive deltas: +0.1, -0.05; median 0.025.
	assert.InDelta(t, 0.025, *density.MedianDelta, 1e-9)

	mass := byKey[model.AxisComprehension+"|mass"]
	assert.Equal(t, history.TrendMeasured, mass.Status)
	require.NotNil(t, mass.Slope)
	assert.InDelta(t, 0.25, *mass.Slope, 1e-9)

	unknown := byKey[model.AxisComprehension+"|systemic"]
	assert.Equal(t, history.TrendUnknown, unknown.Status)
	assert.Nil(t, unknown.Slope)

	single := history.BuildTrends([]history.Point{syntheticPoint(0, 0, 0.1, 1.0)})
	for _, tr := range single {
		if tr.Axis == model.AxisComprehension && tr.Metric == history.MetricDensity {
			assert.Equal(t, history.TrendInsufficientData, tr.Status)
			assert.Nil(t, tr.Slope)
		}
	}

	events := history.BuildEvents(points)
	require.Len(t, events, 4)
	// Sorted by interval index, axis, metric: density then mass per interval.
	assert.Equal(t, history.EventAccretion, events[0].Type)
	assert.Equal(t, history.MetricDensity, events[0].Metric)
	assert.InDelta(t, 0.1, events[0].Delta, 1e-9)
	assert.True(t, events[0].Burst, "interval with multiple axis/metric changes is a burst")
	assert.Equal(t, history.MetricMass, events[1].Metric)
	assert.InDelta(t, 1.0, events[1].Delta, 1e-9)
	assert.Equal(t, history.EventRetirement, events[2].Type)
	assert.InDelta(t, -0.05, events[2].Delta, 1e-9)
	assert.Equal(t, history.EventRetirement, events[3].Type)
	assert.InDelta(t, -0.5, events[3].Delta, 1e-9)
	assert.Equal(t, 1, events[0].CommitGap)
}

func historyFixture(t *testing.T) (*testutil.Repo, []string) {
	t.Helper()
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/hist\n\ngo 1.25.0\n")
	r.Write("main.go", `package main

func main() {}
`)
	c1 := r.Commit("feat: base")
	r.Write("main.go", `package main

func main() { println("v2") }
`)
	c2 := r.Commit("fix: update main")
	r.Write("main.go", `package main

func main() { println("v3") }
`)
	c3 := r.Commit("feat: third main commit")

	// Side branch merged with --no-ff: its commit must not appear in
	// first-parent history.
	r.Git("checkout", "-q", "-b", "side")
	r.Write("side.go", "package main\n\nfunc side() {}\n")
	r.Commit("feat: side work")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := r.Head()

	// Phantom jj-keep ref carrying a commit unreachable from main.
	r.Git("checkout", "-q", "-b", "phantom")
	r.Write("phantom.go", "package main\n\nfunc phantom() {}\n")
	phantom := r.Commit("feat: phantom")
	r.Git("update-ref", "refs/jj/keep/phantom", phantom)
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-D", "phantom")

	return r, []string{c1, c2, c3, merge}
}

func TestHistoryOrderingStrideFirstParentAndNoJjKeep(t *testing.T) {
	r, chain := historyFixture(t)

	doc, err := history.Run(history.Options{Path: r.Dir, Stride: 1})
	require.NoError(t, err)
	assert.Equal(t, history.SchemaVersion, doc.SchemaVersion)
	assert.Equal(t, "git", doc.Range.VCS)
	assert.Equal(t, 4, doc.Range.TotalCommits)
	assert.Equal(t, 4, doc.Range.SampledCommits)

	got := make([]string, 0, len(doc.Points))
	for i, p := range doc.Points {
		got = append(got, p.Commit)
		assert.Equal(t, i, p.Index)
		assert.Equal(t, i, p.CommitIndex)
		assert.Len(t, p.Axes, 8)
	}
	assert.Equal(t, chain, got)
	for _, p := range doc.Points {
		assert.NotContains(t, p.Commit, "phantom")
	}
	assert.Equal(t, chain[0], doc.Range.FromCommit)
	assert.Equal(t, chain[3], doc.Range.ToCommit)
	// The phantom commit is not anywhere in the JSON.
	data, err := report.JSONHistory(*doc)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "phantom.go")

	// Stride 2 samples indices 0, 2 and always includes the tip (index 3).
	strided, err := history.Run(history.Options{Path: r.Dir, Stride: 2})
	require.NoError(t, err)
	assert.Equal(t, 4, strided.Range.TotalCommits)
	assert.Equal(t, 3, strided.Range.SampledCommits)
	require.Len(t, strided.Points, 3)
	assert.Equal(t, []string{chain[0], chain[2], chain[3]}, []string{
		strided.Points[0].Commit, strided.Points[1].Commit, strided.Points[2].Commit,
	})
	assert.Equal(t, []int{0, 2, 3}, []int{
		strided.Points[0].CommitIndex, strided.Points[1].CommitIndex, strided.Points[2].CommitIndex,
	})

	// --from restricts the first-parent range inclusively.
	fromDoc, err := history.Run(history.Options{Path: r.Dir, From: chain[1], Stride: 1})
	require.NoError(t, err)
	assert.Equal(t, 3, fromDoc.Range.TotalCommits)
	assert.Equal(t, []string{chain[1], chain[2], chain[3]}, []string{
		fromDoc.Points[0].Commit, fromDoc.Points[1].Commit, fromDoc.Points[2].Commit,
	})

	// --to limits the tip.
	toDoc, err := history.Run(history.Options{Path: r.Dir, To: chain[2], Stride: 1})
	require.NoError(t, err)
	assert.Equal(t, 3, toDoc.Range.TotalCommits)
	assert.Equal(t, chain[2], toDoc.Range.ToCommit)

	// A revision not on the first-parent chain is rejected.
	_, err = history.Run(history.Options{Path: r.Dir, From: "refs/jj/keep/phantom"})
	assert.Error(t, err)
}

func TestHistoryJSONDeterministicAndNoWallClockFields(t *testing.T) {
	r, _ := historyFixture(t)
	d1, err := history.Run(history.Options{Path: r.Dir, Stride: 1})
	require.NoError(t, err)
	d2, err := history.Run(history.Options{Path: r.Dir, Stride: 1})
	require.NoError(t, err)
	j1, err := report.JSONHistory(*d1)
	require.NoError(t, err)
	j2, err := report.JSONHistory(*d2)
	require.NoError(t, err)
	assert.Equal(t, string(j1), string(j2), "history JSON must be byte-identical")

	var raw map[string]any
	require.NoError(t, json.Unmarshal(j1, &raw))
	assert.Equal(t, history.SchemaVersion, raw["schema_version"])
	for _, forbidden := range []string{"generated_at", "timestamp", "wall_clock", "now"} {
		_, ok := raw[forbidden]
		assert.False(t, ok, "history document must not carry wall-clock field %q", forbidden)
	}
	assert.Len(t, d1.Trends, len(model.Axes)*3)
}

func TestHistoryRenameAndAccretionIntegration(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/rename\n\ngo 1.25.0\n")
	r.Write("old.go", `package main

func Simple() int {
	return 1
}
`)
	c1 := r.Commit("feat: add old.go")

	r.Git("mv", "old.go", "new.go")
	c2 := r.Commit("refactor: rename old.go to new.go")

	r.Write("new.go", `package main

// TODO legacy shim.
func Simple(flag bool) int {
	total := 0
	for i := 0; i < 10; i++ {
		for j := 0; j < 10; j++ {
			if flag {
				if i > j {
					total += i + j
				}
			}
		}
	}
	if total < 0 {
		panic("bad")
	}
	_ = Simple
	return total
}
`)
	c3 := r.Commit("fix: add complex nested logic without test")

	doc, err := history.Run(history.Options{Path: r.Dir, Stride: 1})
	require.NoError(t, err)
	require.Len(t, doc.Points, 3)
	assert.Equal(t, c1, doc.Points[0].Commit)
	assert.Equal(t, c2, doc.Points[1].Commit)
	assert.Equal(t, c3, doc.Points[2].Commit)
	assert.Equal(t, 0, doc.Points[0].Renames)
	assert.Equal(t, 1, doc.Points[1].Renames, "rename commit should be detected with -M")
	assert.Equal(t, 1, doc.Points[1].FilesChanged)

	// The complexity injection should produce a positive comprehension density
	// accretion event between the rename commit and the complex commit.
	found := false
	for _, ev := range doc.Events {
		if ev.Index == 2 && ev.Axis == model.AxisComprehension && ev.Metric == history.MetricDensity && ev.Type == history.EventAccretion {
			found = true
			assert.Greater(t, ev.Delta, 0.0)
			assert.Equal(t, c2, ev.PrevCommit)
			assert.Equal(t, c3, ev.Commit)
		}
	}
	assert.True(t, found, "expected comprehension density accretion event: %+v", doc.Events)
}
