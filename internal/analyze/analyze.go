// Package analyze orchestrates config loading, VCS snapshotting, Go analysis,
// signal evaluation and scoring into a deterministic report.
package analyze

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"debt/internal/config"
	"debt/internal/golang"
	"debt/internal/model"
	"debt/internal/score"
	"debt/internal/signals"
	"debt/internal/vcs"
)

// Options controls one scan.
type Options struct {
	Path             string
	Rev              string // overrides config scan.rev when non-empty
	ConfigFile       string // explicit config path; empty means auto-discover
	Axes             []string
	IncludeComposite bool
	HistoryWindow    int  // overrides config when > 0
	FullHistory      bool // overrides config to true when set
	TopPerAxis       int
	LLM              bool
}

// Result is a completed scan plus exposure stats used by explain.
type Result struct {
	Report *model.Report
	Stats  []model.UnitStats
}

// ResolveConfig loads and validates the effective configuration for opts.
func ResolveConfig(opts Options) (config.Config, string, bool, error) {
	p := opts.Path
	if p == "" {
		p = "."
	}
	cfg, source, found, err := config.LoadForScan(p, opts.ConfigFile)
	if err != nil {
		return config.Config{}, source, found, err
	}
	if opts.Rev != "" {
		cfg.Scan.Rev = opts.Rev
	}
	if opts.HistoryWindow > 0 {
		cfg.Scan.HistoryWindow = opts.HistoryWindow
	}
	if opts.FullHistory {
		cfg.Scan.FullHistory = true
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, source, found, err
	}
	return cfg, source, found, nil
}

// NormalizeAxes validates and returns the canonical axis subset.
func NormalizeAxes(axes []string) ([]string, error) {
	if len(axes) == 0 {
		return nil, nil
	}
	want := make(map[string]bool, len(axes))
	for _, entry := range axes {
		for _, a := range strings.Split(entry, ",") {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			if !model.IsAxis(a) {
				return nil, fmt.Errorf("unknown axis %q (valid: %v)", a, model.Axes)
			}
			want[a] = true
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(want))
	for _, a := range model.Axes {
		if want[a] {
			out = append(out, a)
		}
	}
	return out, nil
}

// Run performs a deterministic scan and returns the report and unit stats.
func Run(opts Options) (*Result, error) {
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
	axes, err := NormalizeAxes(opts.Axes)
	if err != nil {
		return nil, err
	}
	cfg, _, _, err := ResolveConfig(opts)
	if err != nil {
		return nil, err
	}
	cfgHash := cfg.Hash()

	var snap *vcs.Snapshot
	var hist *signals.HistoryData
	historyReason := ""
	repo, gitErr := vcs.Open(p)
	switch {
	case gitErr == nil:
		snap, err = repo.Snapshot(cfg.Scan.Rev, cfg.Scan.Exclude, cfg.Scan.MaxReadBytes, cfg.Scan.LargeThresholdBytes)
		if err != nil {
			return nil, err
		}
		commits, herr := repo.History(snap.Commit, cfg.Scan.HistoryWindow, cfg.Scan.FullHistory)
		if herr != nil {
			historyReason = "git history unavailable: " + herr.Error()
		} else if len(commits) == 0 {
			historyReason = "empty git history window"
		} else {
			hist = &signals.HistoryData{
				Commits:     commits,
				Window:      cfg.Scan.HistoryWindow,
				FullHistory: cfg.Scan.FullHistory,
			}
		}
	case errors.Is(gitErr, vcs.ErrNotGit):
		snap, err = vcs.FSSnapshot(p, cfg.Scan.Exclude, cfg.Scan.MaxReadBytes, cfg.Scan.LargeThresholdBytes)
		if err != nil {
			return nil, err
		}
		historyReason = "not a git repository; no commit history"
	default:
		return nil, gitErr
	}

	inputs := make([]golang.InputFile, 0, len(snap.Files))
	for _, f := range snap.Files {
		inputs = append(inputs, golang.InputFile{
			Path:   f.Path,
			Data:   f.Data,
			Head:   f.Head,
			Size:   f.Size,
			Binary: f.Binary,
			Large:  f.Large,
		})
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].Path < inputs[j].Path })
	rm := golang.Analyze(inputs)

	sigRes := signals.Evaluate(signals.Input{
		Go:                       rm,
		History:                  hist,
		HistoryUnavailableReason: historyReason,
		ToolVersion:              model.ToolVersion,
		ConfigHash:               cfgHash,
		Axes:                     axes,
	})

	rep := &model.Report{
		SchemaVersion: model.SchemaVersion,
		ToolVersion:   model.ToolVersion,
		ConfigHash:    cfgHash,
		Repo: model.RepoInfo{
			VCS:            snap.VCS,
			Rev:            snap.Rev,
			Commit:         snap.Commit,
			HistoryWindow:  cfg.Scan.HistoryWindow,
			FullHistory:    cfg.Scan.FullHistory,
			Files:          len(snap.Files),
			GoFiles:        rm.GoFiles,
			TestGoFiles:    rm.TestGoFiles,
			BinaryFiles:    rm.BinaryFiles,
			ExcludedFiles:  snap.ExcludedFiles,
			ParseFailures:  rm.ParseFailures,
			DuplicationWin: rm.Duplication.WindowTokens,
		},
		Units:        sigRes.Units,
		Observations: sigRes.Observations,
	}
	if opts.LLM || cfg.LLM.Enabled {
		rep.LLM = &model.LLMStatus{
			Enabled:   true,
			Available: false,
			Note:      "LLM layer is not implemented in this slice; deterministic scan only. The LLM layer will be optional, advisory, cited and cached in a later slice.",
		}
	}
	if err := score.Aggregate(rep, sigRes.Stats, score.Options{
		Axes:             axes,
		TopPerAxis:       opts.TopPerAxis,
		IncludeComposite: opts.IncludeComposite,
	}); err != nil {
		return nil, err
	}
	if err := model.ValidateReport(*rep); err != nil {
		return nil, fmt.Errorf("internal report validation: %w", err)
	}
	return &Result{Report: rep, Stats: sigRes.Stats}, nil
}

// RunDiff scans two explicit revisions and returns their deterministic diff.
func RunDiff(opts Options, revA, revB string) (*model.DiffReport, error) {
	if revA == "" {
		return nil, fmt.Errorf("diff requires a base revision")
	}
	baseOpts := opts
	baseOpts.Rev = revA
	baseOpts.IncludeComposite = false
	base, err := Run(baseOpts)
	if err != nil {
		return nil, fmt.Errorf("base revision %s: %w", revA, err)
	}
	headRev := revB
	if headRev == "" {
		headRev = "HEAD"
	}
	headOpts := opts
	headOpts.Rev = headRev
	headOpts.IncludeComposite = false
	head, err := Run(headOpts)
	if err != nil {
		return nil, fmt.Errorf("head revision %s: %w", headRev, err)
	}
	return score.Diff(base.Report, head.Report), nil
}
