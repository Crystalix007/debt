// Package history sweeps a repository's first-parent commit chain in
// chronological order and builds a deterministic debt history series with
// robust trends and debt-delta (accretion/retirement) events.
package history

import (
	"fmt"
	"math"
	"os"
	"sort"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/config"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/signals"
	"github.com/Crystalix007/debt/internal/vcs"
)

// SchemaVersion is the canonical wire schema identifier for history documents.
const SchemaVersion = "debt.history/v1"

// Metric names used by trends and events.
const (
	MetricDensity  = "density"
	MetricMass     = "mass"
	MetricSystemic = "systemic"
)

// Event types.
const (
	EventAccretion  = "accretion"
	EventRetirement = "retirement"
)

// Trend statuses.
const (
	TrendMeasured         = "measured"
	TrendUnknown          = "unknown"
	TrendInsufficientData = "insufficient_data"
)

const eventEpsilon = 1e-6

// Options controls one history sweep.
type Options struct {
	Path       string
	From       string // optional first commit on the first-parent chain (inclusive)
	To         string // optional tip revision (default config scan.rev / HEAD)
	Stride     int    // sample every Nth first-parent commit (1 = every commit)
	ConfigFile string
}

// RangeInfo records the exact traversal scope and sampling used.
type RangeInfo struct {
	VCS            string `json:"vcs"`
	FromCommit     string `json:"from_commit"`
	ToCommit       string `json:"to_commit"`
	Stride         int    `json:"stride"`
	FullHistory    bool   `json:"full_history"`
	TotalCommits   int    `json:"total_commits"`
	SampledCommits int    `json:"sampled_commits"`
}

// AxisPoint is the eight-axis vector at one sampled commit. Nil pointers mean
// the axis metric was not measured (unknown), never zero debt.
type AxisPoint struct {
	Axis          string   `json:"axis"`
	Status        string   `json:"status"`
	Density       *float64 `json:"density"`
	Mass          *float64 `json:"mass"`
	Systemic      *float64 `json:"systemic"`
	Coverage      float64  `json:"coverage"`
	Confidence    *float64 `json:"confidence"`
	EligibleUnits int      `json:"eligible_units"`
	MeasuredUnits int      `json:"measured_units"`
	UnknownUnits  int      `json:"unknown_units"`
}

// Point is one sampled commit. AuthorDate and Subject are commit metadata only
// and never drive rates or ordering; ordering is chronological first-parent.
type Point struct {
	Index        int         `json:"index"`
	CommitIndex  int         `json:"commit_index"`
	Commit       string      `json:"commit"`
	AuthorDate   string      `json:"author_date"`
	Subject      string      `json:"subject"`
	Parents      []string    `json:"parents"`
	FilesChanged int         `json:"files_changed"`
	Renames      int         `json:"renames"`
	Axes         []AxisPoint `json:"axes"`
}

// Trend is a robust Theil-Sen slope over the sampled series. Slope is per
// commit index, so bursty calendars do not create naive daily rates.
type Trend struct {
	Axis        string   `json:"axis"`
	Metric      string   `json:"metric"`
	Method      string   `json:"method"`
	Status      string   `json:"status"`
	Points      int      `json:"points"`
	TotalPoints int      `json:"total_points"`
	Slope       *float64 `json:"slope"`
	SlopeCILow  *float64 `json:"slope_ci_low,omitempty"`
	SlopeCIHigh *float64 `json:"slope_ci_high,omitempty"`
	MedianDelta *float64 `json:"median_delta,omitempty"`
	BurstAware  bool     `json:"burst_aware"`
	Note        string   `json:"note,omitempty"`
}

// Event is one measured debt delta between consecutive sampled points.
type Event struct {
	Index      int     `json:"index"`
	Commit     string  `json:"commit"`
	PrevCommit string  `json:"prev_commit"`
	CommitGap  int     `json:"commit_gap"`
	Axis       string  `json:"axis"`
	Metric     string  `json:"metric"`
	Type       string  `json:"type"`
	Delta      float64 `json:"delta"`
	Burst      bool    `json:"burst"`
}

// Document is the canonical deterministic history document.
type Document struct {
	SchemaVersion string    `json:"schema_version"`
	ToolVersion   string    `json:"tool_version"`
	ConfigHash    string    `json:"config_hash"`
	Range         RangeInfo `json:"range"`
	Points        []Point   `json:"points"`
	Trends        []Trend   `json:"trends"`
	Events        []Event   `json:"events"`
}

// SeriesPoint is one (commit index, metric value) observation.
type SeriesPoint struct {
	X float64
	Y float64
}

// SampleIndices chooses chronological indices 0, stride, 2*stride, ... and
// always includes the final commit so the series ends at the requested tip.
func SampleIndices(n, stride int) []int {
	if n <= 0 {
		return []int{}
	}
	if stride <= 1 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, 0, n/stride+2)
	for i := 0; i < n; i += stride {
		out = append(out, i)
	}
	if out[len(out)-1] != n-1 {
		out = append(out, n-1)
	}
	return out
}

// Run sweeps the first-parent history and returns a deterministic document.
func Run(opts Options) (*Document, error) {
	p := opts.Path
	if p == "" {
		p = "."
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", p)
	}
	if opts.Stride <= 0 {
		opts.Stride = 1
	}
	cfg, _, _, err := analyze.ResolveConfig(analyze.Options{
		Path:       p,
		Rev:        opts.To,
		ConfigFile: opts.ConfigFile,
	})
	if err != nil {
		return nil, err
	}
	toRev := opts.To
	if toRev == "" {
		toRev = cfg.Scan.Rev
	}
	repo, err := vcs.Open(p)
	if err != nil {
		return nil, fmt.Errorf("history requires a git repository: %w", err)
	}
	chain, err := repo.FirstParentChain(toRev, opts.From)
	if err != nil {
		return nil, err
	}
	indices := SampleIndices(len(chain), opts.Stride)
	cache := vcs.NewBlobCache()
	points := make([]Point, 0, len(indices))
	for sampleIdx, chainIdx := range indices {
		sha := chain[chainIdx]
		meta, err := repo.CommitMeta(sha)
		if err != nil {
			return nil, err
		}
		changes, err := repo.CommitChanges(sha)
		if err != nil {
			return nil, err
		}
		snap, err := repo.SnapshotWithCache(sha, cfg.Scan.Exclude, cfg.Scan.MaxReadBytes, cfg.Scan.LargeThresholdBytes, cache)
		if err != nil {
			return nil, err
		}
		hist, historyReason := historyWindow(repo, sha, cfg)
		res, err := analyze.EvaluateSnapshot(cfg, snap, hist, historyReason, nil, analyze.Options{
			Path:       p,
			ConfigFile: opts.ConfigFile,
			NoLLM:      true,
		})
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", sha, err)
		}
		renames := 0
		for _, ch := range changes {
			if ch.Status == "R" || ch.Status == "C" {
				renames++
			}
		}
		parents := meta.Parents
		if parents == nil {
			parents = []string{}
		}
		points = append(points, Point{
			Index:        sampleIdx,
			CommitIndex:  chainIdx,
			Commit:       sha,
			AuthorDate:   meta.AuthorDate,
			Subject:      meta.Subject,
			Parents:      parents,
			FilesChanged: len(changes),
			Renames:      renames,
			Axes:         axisPoints(res.Report.Axes),
		})
	}
	doc := &Document{
		SchemaVersion: SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    cfg.Hash(),
		Range: RangeInfo{
			VCS:            "git",
			FromCommit:     chain[0],
			ToCommit:       chain[len(chain)-1],
			Stride:         opts.Stride,
			FullHistory:    cfg.Scan.FullHistory,
			TotalCommits:   len(chain),
			SampledCommits: len(indices),
		},
		Points: points,
		Trends: BuildTrends(points),
		Events: BuildEvents(points),
	}
	SortDocument(doc)
	return doc, nil
}

func historyWindow(repo *vcs.Repo, sha string, cfg config.Config) (*signals.HistoryData, string) {
	commits, err := repo.History(sha, cfg.Scan.HistoryWindow, cfg.Scan.FullHistory)
	if err != nil {
		return nil, "git history unavailable: " + err.Error()
	}
	if len(commits) == 0 {
		return nil, "empty git history window"
	}
	return &signals.HistoryData{
		Commits:     commits,
		Window:      cfg.Scan.HistoryWindow,
		FullHistory: cfg.Scan.FullHistory,
	}, ""
}

func axisPoints(summaries []model.AxisSummary) []AxisPoint {
	byAxis := make(map[string]model.AxisSummary, len(summaries))
	for _, s := range summaries {
		byAxis[s.Axis] = s
	}
	out := make([]AxisPoint, 0, len(model.Axes))
	for _, axis := range model.Axes {
		s, ok := byAxis[axis]
		if !ok {
			out = append(out, AxisPoint{Axis: axis, Status: model.AxisStatusUnknown})
			continue
		}
		out = append(out, AxisPoint{
			Axis:          s.Axis,
			Status:        s.Status,
			Density:       copyPtr(s.Density),
			Mass:          copyPtr(s.Mass),
			Systemic:      copyPtr(s.Systemic),
			Coverage:      s.Coverage,
			Confidence:    copyPtr(s.Confidence),
			EligibleUnits: s.EligibleUnits,
			MeasuredUnits: s.MeasuredUnits,
			UnknownUnits:  s.UnknownUnits,
		})
	}
	return out
}

func copyPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func metricPtr(a AxisPoint, metric string) *float64 {
	switch metric {
	case MetricDensity:
		return a.Density
	case MetricMass:
		return a.Mass
	case MetricSystemic:
		return a.Systemic
	}
	return nil
}

func metricOrder(metric string) int {
	switch metric {
	case MetricDensity:
		return 0
	case MetricMass:
		return 1
	case MetricSystemic:
		return 2
	}
	return 3
}

var trendMetrics = []string{MetricDensity, MetricMass, MetricSystemic}

func axisPointByAxis(p Point, axis string) (AxisPoint, bool) {
	for _, a := range p.Axes {
		if a.Axis == axis {
			return a, true
		}
	}
	return AxisPoint{}, false
}

// TheilSenSlope computes the median pairwise slope over points, plus the 5th
// and 95th percentile pairwise slopes as a deterministic robust interval.
func TheilSenSlope(pts []SeriesPoint) (slope, ciLow, ciHigh float64, ok bool) {
	var slopes []float64
	for i := 0; i < len(pts); i++ {
		for j := i + 1; j < len(pts); j++ {
			dx := pts[j].X - pts[i].X
			if dx == 0 {
				continue
			}
			slopes = append(slopes, (pts[j].Y-pts[i].Y)/dx)
		}
	}
	if len(slopes) == 0 {
		return 0, 0, 0, false
	}
	sort.Float64s(slopes)
	return medianSorted(slopes), quantileSorted(slopes, 0.05), quantileSorted(slopes, 0.95), true
}

func medianSorted(sorted []float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func quantileSorted(sorted []float64, q float64) float64 {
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

// BuildTrends computes Theil-Sen trends for density, mass and systemic per axis.
// The x-axis is the first-parent commit index, not wall-clock time, so bursty
// commit calendars do not distort rates.
func BuildTrends(points []Point) []Trend {
	trends := make([]Trend, 0, len(model.Axes)*len(trendMetrics))
	for _, axis := range model.Axes {
		for _, metric := range trendMetrics {
			series := make([]SeriesPoint, 0, len(points))
			for _, p := range points {
				ap, ok := axisPointByAxis(p, axis)
				if !ok {
					continue
				}
				v := metricPtr(ap, metric)
				if v == nil {
					continue
				}
				series = append(series, SeriesPoint{X: float64(p.CommitIndex), Y: *v})
			}
			trend := Trend{
				Axis:        axis,
				Metric:      metric,
				Method:      "theil-sen",
				Points:      len(series),
				TotalPoints: len(points),
				BurstAware:  true,
			}
			switch {
			case len(series) == 0:
				trend.Status = TrendUnknown
				trend.Note = "no measured values for this metric"
			case len(series) == 1:
				trend.Status = TrendInsufficientData
				trend.Note = "fewer than two measured points"
			default:
				slope, lo, hi, ok := TheilSenSlope(series)
				if !ok {
					trend.Status = TrendInsufficientData
					trend.Note = "no distinct commit indices"
					break
				}
				trend.Status = TrendMeasured
				trend.Slope = model.FloatPtr(slope)
				trend.SlopeCILow = model.FloatPtr(lo)
				trend.SlopeCIHigh = model.FloatPtr(hi)
				trend.MedianDelta = model.FloatPtr(medianConsecutiveDelta(series))
			}
			trends = append(trends, trend)
		}
	}
	return trends
}

func medianConsecutiveDelta(series []SeriesPoint) float64 {
	if len(series) < 2 {
		return 0
	}
	deltas := make([]float64, 0, len(series)-1)
	for i := 1; i < len(series); i++ {
		deltas = append(deltas, series[i].Y-series[i-1].Y)
	}
	sort.Float64s(deltas)
	return medianSorted(deltas)
}

// BuildEvents computes per-axis accretion/retirement events between consecutive
// sampled points. Events sharing a sampled interval are marked as a burst, as
// are changes larger than twice the median absolute change for that axis/metric.
func BuildEvents(points []Point) []Event {
	events := make([]Event, 0)
	for i := 1; i < len(points); i++ {
		prev, curr := points[i-1], points[i]
		gap := curr.CommitIndex - prev.CommitIndex
		if gap <= 0 {
			gap = 1
		}
		for _, axis := range model.Axes {
			pa, pok := axisPointByAxis(prev, axis)
			ca, cok := axisPointByAxis(curr, axis)
			if !pok || !cok {
				continue
			}
			for _, metric := range trendMetrics {
				pv := metricPtr(pa, metric)
				cv := metricPtr(ca, metric)
				if pv == nil || cv == nil {
					continue
				}
				delta := *cv - *pv
				if math.Abs(delta) <= eventEpsilon {
					continue
				}
				evType := EventAccretion
				if delta < 0 {
					evType = EventRetirement
				}
				events = append(events, Event{
					Index:      curr.Index,
					Commit:     curr.Commit,
					PrevCommit: prev.Commit,
					CommitGap:  gap,
					Axis:       axis,
					Metric:     metric,
					Type:       evType,
					Delta:      model.Round6(delta),
				})
			}
		}
	}
	markBursts(events)
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.Index != b.Index {
			return a.Index < b.Index
		}
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		if metricOrder(a.Metric) != metricOrder(b.Metric) {
			return metricOrder(a.Metric) < metricOrder(b.Metric)
		}
		return a.Type < b.Type
	})
	return events
}

func markBursts(events []Event) {
	if len(events) == 0 {
		return
	}
	perInterval := make(map[int]int)
	absByKey := make(map[string][]float64)
	for _, e := range events {
		perInterval[e.Index]++
		key := e.Axis + "|" + e.Metric
		absByKey[key] = append(absByKey[key], math.Abs(e.Delta))
	}
	medians := make(map[string]float64, len(absByKey))
	for key, vals := range absByKey {
		sort.Float64s(vals)
		medians[key] = medianSorted(vals)
	}
	for i := range events {
		e := &events[i]
		key := e.Axis + "|" + e.Metric
		outlier := medians[key] > 0 && math.Abs(e.Delta) > 2*medians[key]
		if perInterval[e.Index] >= 2 || outlier {
			e.Burst = true
		}
	}
}

// SortDocument puts the document into canonical deterministic order and
// initializes empty arrays so JSON output is stable.
func SortDocument(d *Document) {
	if d.Points == nil {
		d.Points = []Point{}
	}
	for i := range d.Points {
		if d.Points[i].Parents == nil {
			d.Points[i].Parents = []string{}
		}
		if d.Points[i].Axes == nil {
			d.Points[i].Axes = []AxisPoint{}
		}
		sort.SliceStable(d.Points[i].Axes, func(a, b int) bool {
			return model.AxisIndex(d.Points[i].Axes[a].Axis) < model.AxisIndex(d.Points[i].Axes[b].Axis)
		})
	}
	if d.Trends == nil {
		d.Trends = []Trend{}
	}
	sort.SliceStable(d.Trends, func(i, j int) bool {
		a, b := d.Trends[i], d.Trends[j]
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		return metricOrder(a.Metric) < metricOrder(b.Metric)
	})
	if d.Events == nil {
		d.Events = []Event{}
	}
	sort.SliceStable(d.Events, func(i, j int) bool {
		a, b := d.Events[i], d.Events[j]
		if a.Index != b.Index {
			return a.Index < b.Index
		}
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		if metricOrder(a.Metric) != metricOrder(b.Metric) {
			return metricOrder(a.Metric) < metricOrder(b.Metric)
		}
		return a.Type < b.Type
	})
}
