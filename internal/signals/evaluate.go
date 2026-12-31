package signals

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/Crystalix007/debt/internal/golang"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/vcs"
)

// HistoryData is the commit window available for history-based signals.
type HistoryData struct {
	Commits     []vcs.Commit
	Window      int
	FullHistory bool
}

// Input is everything signal evaluation needs. History may be nil when the
// snapshot has no git history; history signals then become unknown, never zero.
type Input struct {
	Go                       *golang.RepoMetrics
	History                  *HistoryData
	HistoryUnavailableReason string
	ToolVersion              string
	ConfigHash               string
	Axes                     []string // optional filter; empty means all axes
}

// Result holds units, observations and exposure statistics.
type Result struct {
	Units        []model.Unit
	Observations []model.Observation
	Stats        []model.UnitStats
}

var (
	fixRe    = regexp.MustCompile(`(?i)^(fix|bugfix|hotfix)\b`)
	revertRe = regexp.MustCompile(`(?i)^(revert|rollback)\b`)
)

const maxEvidence = 10

type emitter struct {
	toolVersion string
	configHash  string
	axes        map[string]bool
	obs         []model.Observation
}

func (e *emitter) enabled(axis string) bool {
	if len(e.axes) == 0 {
		return true
	}
	return e.axes[axis]
}

func (e *emitter) measured(def SignalDef, unitID string, raw, severity, coverage, confidence float64, evidence []string) {
	if !e.enabled(def.Axis) {
		return
	}
	e.obs = append(e.obs, model.Measured(
		unitID, def.Axis, def.Subdimension, def.ID,
		raw, unitOfMeasure(def.ID), severity, coverage, confidence,
		def.Method, def.Determinism, capStrings(evidence, maxEvidence),
		e.toolVersion, e.configHash, def.Version,
	))
}

func (e *emitter) unknown(def SignalDef, unitID, reason string, evidence []string) {
	if !e.enabled(def.Axis) {
		return
	}
	e.obs = append(e.obs, model.UnknownObservation(
		unitID, def.Axis, def.Subdimension, def.ID,
		unitOfMeasure(def.ID), reason, def.Method, def.Determinism,
		capStrings(evidence, maxEvidence), e.toolVersion, e.configHash, def.Version,
	))
}

// unitOfMeasure maps signal IDs to their documented units.
func unitOfMeasure(id string) string {
	switch id {
	case "comprehension.function.cyclomatic":
		return "decision_points"
	case "comprehension.function.nesting":
		return "levels"
	case "comprehension.function.length", "comprehension.file.length", "operations.file.ops_script_size":
		return "lines"
	case "comprehension.function.params":
		return "parameters"
	case "comprehension.function.boolean_flags":
		return "flags"
	case "coupling.package.fan_out":
		return "packages"
	case "coupling.package.instability", "accretion.file.duplication", "accretion.repo.duplication",
		"fragility.repo.fix_rate", "fragility.repo.revert_rate", "fragility.repo.single_author_share",
		"correctness.repo.test_to_code_ratio", "correctness.package.test_file_ratio":
		return "ratio"
	case "coupling.package.boundary_violations":
		return "violations"
	case "coupling.file.external_imports":
		return "imports"
	case "accretion.file.legacy_markers":
		return "markers"
	case "fragility.file.churn":
		return "commits"
	case "fragility.file.fix_without_test":
		return "fix_commits"
	case "correctness.file.ignored_errors":
		return "occurrences"
	case "correctness.file.panics", "correctness.file.skipped_tests", "performance.file.polling_calls":
		return "calls"
	case "malleability.package.exported_surface":
		return "declarations"
	case "malleability.package.interface_count":
		return "interfaces"
	case "malleability.package.interface_methods":
		return "methods"
	case "malleability.file.config_surface":
		return "entries"
	case "performance.file.nested_loops":
		return "loops"
	case "performance.file.goroutine_spawns":
		return "spawns"
	case "operations.file.binary_artifact", "operations.repo.binary_artifact_bytes":
		return "bytes"
	case "operations.repo.binary_artifact_count", "operations.repo.generated_files":
		return "files"
	}
	return "count"
}

func capStrings(in []string, n int) []string {
	if len(in) == 0 {
		return []string{}
	}
	if len(in) > n {
		in = in[:n]
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func mustDef(id string) SignalDef {
	d, ok := Def(id)
	if !ok {
		panic("signals: undefined signal " + id)
	}
	return d
}

type histStats struct {
	available          bool
	commits            int
	window             int
	confidence         float64
	fileChurn          map[string]int
	fileFixNoTest      map[string]int
	fixRate            float64
	revertRate         float64
	singleAuthorShare  float64
	topAuthor          string
	topAuthorCommitted int
}

func computeHistory(h *HistoryData, filePaths []string) histStats {
	hs := histStats{
		fileChurn:     make(map[string]int),
		fileFixNoTest: make(map[string]int),
	}
	if h == nil || len(h.Commits) == 0 {
		return hs
	}
	hs.available = true
	hs.commits = len(h.Commits)
	hs.window = h.Window
	hs.confidence = model.Clamp01(0.5 + 0.5*float64(hs.commits)/20)

	fixCount, revertCount := 0, 0
	authorCounts := make(map[string]int)
	for _, c := range h.Commits {
		if fixRe.MatchString(strings.TrimSpace(c.Subject)) {
			fixCount++
		}
		if revertRe.MatchString(strings.TrimSpace(c.Subject)) {
			revertCount++
		}
		author := c.AuthorEmail
		if author == "" {
			author = c.AuthorName
		}
		if author == "" {
			author = "unknown"
		}
		authorCounts[author]++
	}
	hs.fixRate = float64(fixCount) / float64(hs.commits)
	hs.revertRate = float64(revertCount) / float64(hs.commits)
	for author, n := range authorCounts {
		share := float64(n) / float64(hs.commits)
		if share > hs.singleAuthorShare || (share == hs.singleAuthorShare && author < hs.topAuthor) {
			hs.singleAuthorShare = share
			hs.topAuthor = author
			hs.topAuthorCommitted = n
		}
	}

	// Lineage-aware churn: scan newest to oldest, following rename old paths.
	for _, p := range filePaths {
		tracked := p
		churn, fixNoTest := 0, 0
		for _, c := range h.Commits {
			touched := false
			nextTracked := tracked
			for _, ch := range c.Changes {
				if ch.Path == tracked {
					touched = true
					if ch.Status == "R" && ch.OldPath != "" {
						nextTracked = ch.OldPath
					}
				}
			}
			if touched {
				churn++
				if fixRe.MatchString(strings.TrimSpace(c.Subject)) && !commitTouchesTest(c) {
					fixNoTest++
				}
			}
			tracked = nextTracked
		}
		hs.fileChurn[p] = churn
		hs.fileFixNoTest[p] = fixNoTest
	}
	return hs
}

func commitTouchesTest(c vcs.Commit) bool {
	for _, ch := range c.Changes {
		if strings.HasSuffix(ch.Path, "_test.go") || strings.HasSuffix(ch.OldPath, "_test.go") {
			return true
		}
	}
	return false
}

// Evaluate produces deterministic observations, units and exposure statistics.
func Evaluate(in Input) Result {
	rm := in.Go
	if rm == nil {
		rm = &golang.RepoMetrics{}
	}
	em := &emitter{toolVersion: in.ToolVersion, configHash: in.ConfigHash, axes: make(map[string]bool)}
	for _, a := range in.Axes {
		em.axes[a] = true
	}

	units := make(map[string]model.Unit)
	fileUnits := make(map[string]model.Unit)
	addFileUnit := func(p, lang string) {
		if _, ok := fileUnits[p]; ok {
			return
		}
		u := model.Unit{
			ID:       "file:" + p,
			Kind:     model.UnitFile,
			Name:     p,
			Path:     p,
			Package:  path.Dir(p),
			Language: lang,
		}
		fileUnits[p] = u
		units[u.ID] = u
	}
	units["repo"] = model.Unit{ID: "repo", Kind: model.UnitRepo, Name: "repo"}

	for _, pm := range rm.Packages {
		id := "package:" + pm.Path
		units[id] = model.Unit{ID: id, Kind: model.UnitPackage, Name: pm.Name, Path: pm.Path, Package: pm.Path, Language: "go"}
	}
	for _, fm := range rm.Files {
		lang := "go"
		addFileUnit(fm.Path, lang)
	}
	for _, a := range rm.Artifacts {
		addFileUnit(a.Path, "")
	}
	for _, s := range rm.OpsScripts {
		addFileUnit(s.Path, "")
	}
	for _, fn := range rm.Functions {
		units[fn.ID] = model.Unit{
			ID:        fn.ID,
			Kind:      model.UnitFunction,
			Name:      fn.Name,
			Path:      fn.File,
			Package:   fn.PackagePath,
			StartLine: fn.StartLine,
			EndLine:   fn.EndLine,
			Language:  "go",
		}
	}

	filePaths := make([]string, 0, len(fileUnits))
	for p := range fileUnits {
		filePaths = append(filePaths, p)
	}
	sort.Strings(filePaths)

	hs := computeHistory(in.History, filePaths)

	pkgFanIn := make(map[string]int, len(rm.Packages))
	for _, pm := range rm.Packages {
		pkgFanIn[pm.Path] = pm.FanIn
	}
	fileBytes := make(map[string]int64, len(rm.Artifacts))
	for _, a := range rm.Artifacts {
		fileBytes[a.Path] = a.Size
	}

	// --- Comprehension ---
	defFileLen := mustDef("comprehension.file.length")
	for _, fm := range rm.Files {
		uid := "file:" + fm.Path
		if fm.ParseError != "" {
			em.unknown(defFileLen, uid, "go parse error", []string{fm.Path})
			continue
		}
		em.measured(defFileLen, uid, float64(fm.CodeLines), Saturating(float64(fm.CodeLines), 50, 350), 1, defFileLen.BaseConfidence,
			[]string{fmt.Sprintf("%s:1-%d file code lines", fm.Path, fm.Lines)})
	}
	defCyclo := mustDef("comprehension.function.cyclomatic")
	defNest := mustDef("comprehension.function.nesting")
	defFnLen := mustDef("comprehension.function.length")
	defParams := mustDef("comprehension.function.params")
	defBool := mustDef("comprehension.function.boolean_flags")
	for _, fn := range rm.Functions {
		ev := []string{fmt.Sprintf("%s:%d-%d function %s", fn.File, fn.StartLine, fn.EndLine, fn.Name)}
		em.measured(defCyclo, fn.ID, float64(fn.Cyclomatic), Saturating(float64(fn.Cyclomatic), 1, 9), 1, defCyclo.BaseConfidence, ev)
		em.measured(defNest, fn.ID, float64(fn.Nesting), Saturating(float64(fn.Nesting), 1, 3), 1, defNest.BaseConfidence, ev)
		em.measured(defFnLen, fn.ID, float64(fn.Lines), Saturating(float64(fn.Lines), 10, 50), 1, defFnLen.BaseConfidence, ev)
		em.measured(defParams, fn.ID, float64(fn.Params), Saturating(float64(fn.Params), 2, 4), 1, defParams.BaseConfidence, ev)
		em.measured(defBool, fn.ID, float64(fn.BooleanFlags), Saturating(float64(fn.BooleanFlags), 0, 2), 1, defBool.BaseConfidence, ev)
	}

	// --- Coupling ---
	defFanOut := mustDef("coupling.package.fan_out")
	defInstab := mustDef("coupling.package.instability")
	defBoundary := mustDef("coupling.package.boundary_violations")
	for _, pm := range rm.Packages {
		uid := "package:" + pm.Path
		em.measured(defFanOut, uid, float64(pm.FanOut), Saturating(float64(pm.FanOut), 0, 5), 1, defFanOut.BaseConfidence,
			[]string{fmt.Sprintf("package %s fan_out=%d fan_in=%d", pm.Path, pm.FanOut, pm.FanIn)})
		if pm.HasEdges {
			em.measured(defInstab, uid, pm.Instability, pm.Instability, 1, defInstab.BaseConfidence,
				[]string{fmt.Sprintf("package %s fan_in=%d fan_out=%d", pm.Path, pm.FanIn, pm.FanOut)})
		}
		bvEv := make([]string, 0, len(pm.BoundaryViolations))
		for _, v := range pm.BoundaryViolations {
			bvEv = append(bvEv, fmt.Sprintf("%s:%d %s imports %s (%s)", v.Path, v.Line, v.Rule, v.To, v.ImportPath))
		}
		if len(bvEv) == 0 {
			bvEv = []string{"package " + pm.Path + " no boundary violations"}
		}
		em.measured(defBoundary, uid, float64(len(pm.BoundaryViolations)), Saturating(float64(len(pm.BoundaryViolations)), 0, 2), 1, defBoundary.BaseConfidence, bvEv)
	}
	defExtImports := mustDef("coupling.file.external_imports")
	for _, fm := range rm.Files {
		if fm.ParseError != "" {
			continue
		}
		ext := 0
		var ev []string
		for _, imp := range fm.Imports {
			if imp.External {
				ext++
				ev = append(ev, fmt.Sprintf("%s:%d imports %s", fm.Path, imp.Line, imp.Path))
			}
		}
		if len(ev) == 0 {
			ev = []string{fm.Path + " no external imports"}
		}
		em.measured(defExtImports, "file:"+fm.Path, float64(ext), Saturating(float64(ext), 0, 6), 1, defExtImports.BaseConfidence, ev)
	}

	// --- Accretion ---
	defFileDup := mustDef("accretion.file.duplication")
	defRepoDup := mustDef("accretion.repo.duplication")
	defLegacy := mustDef("accretion.file.legacy_markers")
	defTransitive := mustDef("accretion.function.transitively_unreferenced")
	for _, fn := range rm.Functions {
		raw := 0.0
		if fn.TransitivelyUnreferenced {
			raw = 1.0
		}
		em.measured(defTransitive, fn.ID, raw, raw, 1, defTransitive.BaseConfidence,
			[]string{fmt.Sprintf("%s:%d-%d function %s transitively_unreferenced=%v", fn.File, fn.StartLine, fn.EndLine, fn.Name, fn.TransitivelyUnreferenced)})
	}
	for _, fm := range rm.Files {
		if fm.ParseError != "" || fm.IsTest {
			continue
		}
		ratio := 0.0
		if fm.Tokens > 0 {
			ratio = float64(fm.DuplicatedTokens) / float64(fm.Tokens)
		}
		ev := fm.DuplicationEvidence
		if len(ev) == 0 {
			ev = []string{fm.Path + " no duplicated token windows"}
		}
		em.measured(defFileDup, "file:"+fm.Path, ratio, Saturating(ratio, 0, 0.15), 1, defFileDup.BaseConfidence, ev)
	}
	if rm.Duplication.TotalTokens == 0 {
		em.unknown(defRepoDup, "repo", "no non-test Go tokens to compare", []string{"repo"})
	} else {
		ev := dupGroupEvidence(rm.Duplication.Groups)
		if len(ev) == 0 {
			ev = []string{fmt.Sprintf("duplicated_tokens=%d total_tokens=%d", rm.Duplication.DuplicatedTokens, rm.Duplication.TotalTokens)}
		}
		em.measured(defRepoDup, "repo", rm.Duplication.Ratio, Saturating(rm.Duplication.Ratio, 0, 0.15), 1, defRepoDup.BaseConfidence, ev)
	}
	for _, fm := range rm.Files {
		if fm.ParseError != "" {
			continue
		}
		ev := make([]string, 0, len(fm.LegacyMarkers))
		for _, e := range fm.LegacyMarkers {
			ev = append(ev, e.String())
		}
		if len(ev) == 0 {
			ev = []string{fm.Path + " no legacy markers"}
		}
		em.measured(defLegacy, "file:"+fm.Path, float64(len(fm.LegacyMarkers)), Saturating(float64(len(fm.LegacyMarkers)), 0, 3), 1, defLegacy.BaseConfidence, ev)
	}

	// --- Fragility (history) ---
	defChurn := mustDef("fragility.file.churn")
	defFixNoTest := mustDef("fragility.file.fix_without_test")
	defFixRate := mustDef("fragility.repo.fix_rate")
	defRevert := mustDef("fragility.repo.revert_rate")
	defAuthor := mustDef("fragility.repo.single_author_share")
	if hs.available {
		windowEv := fmt.Sprintf("history window=%d commits=%d full_history=%v", hs.window, hs.commits, in.History.FullHistory)
		for _, p := range filePaths {
			churn := hs.fileChurn[p]
			fixes := hs.fileFixNoTest[p]
			em.measured(defChurn, "file:"+p, float64(churn), Saturating(float64(churn), 0, 5), 1, defChurn.BaseConfidence*hs.confidence,
				[]string{fmt.Sprintf("%s churn=%d commits (%s)", p, churn, windowEv)})
			em.measured(defFixNoTest, "file:"+p, float64(fixes), Saturating(float64(fixes), 0, 2), 1, defFixNoTest.BaseConfidence*hs.confidence,
				[]string{fmt.Sprintf("%s fix_without_test=%d (%s)", p, fixes, windowEv)})
		}
		em.measured(defFixRate, "repo", hs.fixRate, Saturating(hs.fixRate, 0, 0.25), 1, defFixRate.BaseConfidence*hs.confidence, []string{windowEv})
		em.measured(defRevert, "repo", hs.revertRate, Saturating(hs.revertRate, 0, 0.05), 1, defRevert.BaseConfidence*hs.confidence, []string{windowEv})
		em.measured(defAuthor, "repo", hs.singleAuthorShare, model.Clamp01((hs.singleAuthorShare-0.5)/0.5), 1, defAuthor.BaseConfidence*hs.confidence,
			[]string{fmt.Sprintf("%s top_author=%s commits=%d share=%.3f", windowEv, hs.topAuthor, hs.topAuthorCommitted, hs.singleAuthorShare)})
	} else {
		reason := in.HistoryUnavailableReason
		if reason == "" {
			reason = "git history unavailable"
		}
		for _, d := range []SignalDef{defFixRate, defRevert, defAuthor} {
			em.unknown(d, "repo", reason, []string{"repo"})
		}
	}

	// --- Correctness ---
	defIgnored := mustDef("correctness.file.ignored_errors")
	defPanics := mustDef("correctness.file.panics")
	defSkipped := mustDef("correctness.file.skipped_tests")
	for _, fm := range rm.Files {
		if fm.ParseError != "" {
			continue
		}
		uid := "file:" + fm.Path
		ignEv := evStrings(fm.IgnoredErrors, fm.Path+" no blank-assigned results")
		em.measured(defIgnored, uid, float64(len(fm.IgnoredErrors)), Saturating(float64(len(fm.IgnoredErrors)), 0, 2), 1, defIgnored.BaseConfidence, ignEv)
		panicEv := evStrings(fm.Panics, fm.Path+" no panic calls")
		em.measured(defPanics, uid, float64(len(fm.Panics)), Saturating(float64(len(fm.Panics)), 0, 2), 1, defPanics.BaseConfidence, panicEv)
		if fm.IsTest {
			skipEv := evStrings(fm.SkipCalls, fm.Path+" no skipped tests")
			em.measured(defSkipped, uid, float64(len(fm.SkipCalls)), Saturating(float64(len(fm.SkipCalls)), 0, 1.5), 1, defSkipped.BaseConfidence, skipEv)
		}
	}
	defTestRatio := mustDef("correctness.repo.test_to_code_ratio")
	if rm.CodeLines == 0 {
		em.unknown(defTestRatio, "repo", "no non-test Go code lines", []string{"repo"})
	} else {
		ratio := float64(rm.TestLines) / float64(rm.CodeLines)
		em.measured(defTestRatio, "repo", ratio, HigherBetter(ratio, 0.5), 1, defTestRatio.BaseConfidence,
			[]string{fmt.Sprintf("test_lines=%d code_lines=%d ratio=%.3f", rm.TestLines, rm.CodeLines, ratio)})
	}
	defPkgTest := mustDef("correctness.package.test_file_ratio")
	for _, pm := range rm.Packages {
		total := len(pm.Files)
		if total == 0 {
			continue
		}
		ratio := float64(len(pm.TestFiles)) / float64(total)
		em.measured(defPkgTest, "package:"+pm.Path, ratio, HigherBetter(ratio, 0.5), 1, defPkgTest.BaseConfidence,
			[]string{fmt.Sprintf("package %s test_files=%d go_files=%d", pm.Path, len(pm.TestFiles), total)})
	}

	// --- Malleability ---
	defExported := mustDef("malleability.package.exported_surface")
	defIface := mustDef("malleability.package.interface_count")
	defIfaceMethods := mustDef("malleability.package.interface_methods")
	for _, pm := range rm.Packages {
		uid := "package:" + pm.Path
		ev := []string{fmt.Sprintf("package %s exported_decls=%d interfaces=%d interface_methods=%d", pm.Path, pm.ExportedDecls, pm.InterfaceCount, pm.InterfaceMethods)}
		em.measured(defExported, uid, float64(pm.ExportedDecls), Saturating(float64(pm.ExportedDecls), 0, 25), 1, defExported.BaseConfidence, ev)
		em.measured(defIface, uid, float64(pm.InterfaceCount), Saturating(float64(pm.InterfaceCount), 0, 3), 1, defIface.BaseConfidence, ev)
		em.measured(defIfaceMethods, uid, float64(pm.InterfaceMethods), Saturating(float64(pm.InterfaceMethods), 0, 6), 1, defIfaceMethods.BaseConfidence, ev)
	}
	defConfig := mustDef("malleability.file.config_surface")
	for _, fm := range rm.Files {
		if fm.ParseError != "" {
			continue
		}
		ev := evStrings(fm.ConfigSurface, fm.Path+" no flag/env config calls")
		em.measured(defConfig, "file:"+fm.Path, float64(len(fm.ConfigSurface)), Saturating(float64(len(fm.ConfigSurface)), 0, 5), 1, defConfig.BaseConfidence, ev)
	}

	// --- Performance ---
	defNested := mustDef("performance.file.nested_loops")
	defPolling := mustDef("performance.file.polling_calls")
	defGoroutine := mustDef("performance.file.goroutine_spawns")
	for _, fm := range rm.Files {
		if fm.ParseError != "" {
			continue
		}
		uid := "file:" + fm.Path
		em.measured(defNested, uid, float64(len(fm.NestedLoops)), Saturating(float64(len(fm.NestedLoops)), 0, 2), 1, defNested.BaseConfidence,
			evStrings(fm.NestedLoops, fm.Path+" no nested loops"))
		em.measured(defPolling, uid, float64(len(fm.PollingCalls)), Saturating(float64(len(fm.PollingCalls)), 0, 2), 1, defPolling.BaseConfidence,
			evStrings(fm.PollingCalls, fm.Path+" no polling/timer calls"))
		em.measured(defGoroutine, uid, float64(len(fm.GoroutineSpawns)), Saturating(float64(len(fm.GoroutineSpawns)), 0, 3), 1, defGoroutine.BaseConfidence,
			evStrings(fm.GoroutineSpawns, fm.Path+" no goroutine spawns"))
	}

	// --- Operations ---
	defBinFile := mustDef("operations.file.binary_artifact")
	for _, a := range rm.Artifacts {
		em.measured(defBinFile, "file:"+a.Path, float64(a.Size), Saturating(float64(a.Size), 0, 1048576), 1, defBinFile.BaseConfidence,
			[]string{fmt.Sprintf("%s (%d bytes, %s)", a.Path, a.Size, a.Reason)})
	}
	defBinCount := mustDef("operations.repo.binary_artifact_count")
	defBinBytes := mustDef("operations.repo.binary_artifact_bytes")
	var totalBytes int64
	artEv := make([]string, 0, len(rm.Artifacts))
	for _, a := range rm.Artifacts {
		totalBytes += a.Size
		artEv = append(artEv, fmt.Sprintf("%s (%d bytes, %s)", a.Path, a.Size, a.Reason))
	}
	if len(artEv) == 0 {
		artEv = []string{"no committed binary or large artifacts"}
	}
	em.measured(defBinCount, "repo", float64(len(rm.Artifacts)), Saturating(float64(len(rm.Artifacts)), 0, 2), 1, defBinCount.BaseConfidence, artEv)
	em.measured(defBinBytes, "repo", float64(totalBytes), Saturating(float64(totalBytes), 0, 10*1048576), 1, defBinBytes.BaseConfidence, artEv)
	defOpsScript := mustDef("operations.file.ops_script_size")
	for _, s := range rm.OpsScripts {
		em.measured(defOpsScript, "file:"+s.Path, float64(s.Lines), Saturating(float64(s.Lines), 20, 180), 1, defOpsScript.BaseConfidence,
			[]string{fmt.Sprintf("%s %d lines ops script", s.Path, s.Lines)})
	}
	defGenerated := mustDef("operations.repo.generated_files")
	genEv := append([]string{}, rm.GeneratedFiles...)
	if len(genEv) == 0 {
		genEv = []string{"no generated files with standard marker"}
	}
	em.measured(defGenerated, "repo", float64(len(rm.GeneratedFiles)), Saturating(float64(len(rm.GeneratedFiles)), 0, 2), 1, defGenerated.BaseConfidence, genEv)

	// --- Exposure stats ---
	stats := make([]model.UnitStats, 0, len(units))
	stats = append(stats, model.UnitStats{UnitID: "repo", LOC: rm.CodeLines + rm.TestLines, Churn: hs.commits})
	for _, pm := range rm.Packages {
		churn := 0
		for _, f := range pm.Files {
			churn += hs.fileChurn[f]
		}
		stats = append(stats, model.UnitStats{
			UnitID: "package:" + pm.Path,
			LOC:    pm.CodeLines + pm.TestLines,
			Churn:  churn,
			FanIn:  pm.FanIn,
		})
	}
	fileLOC := make(map[string]int)
	for _, fm := range rm.Files {
		fileLOC[fm.Path] = fm.CodeLines
	}
	for _, s := range rm.OpsScripts {
		if _, ok := fileLOC[s.Path]; !ok {
			fileLOC[s.Path] = s.Lines
		}
	}
	for _, p := range filePaths {
		stats = append(stats, model.UnitStats{
			UnitID: "file:" + p,
			LOC:    fileLOC[p],
			Bytes:  fileBytes[p],
			Churn:  hs.fileChurn[p],
			FanIn:  pkgFanIn[path.Dir(p)],
		})
	}
	for _, fn := range rm.Functions {
		stats = append(stats, model.UnitStats{
			UnitID: fn.ID,
			LOC:    fn.Lines,
			Churn:  hs.fileChurn[fn.File],
		})
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].UnitID < stats[j].UnitID })

	unitList := make([]model.Unit, 0, len(units))
	for _, u := range units {
		unitList = append(unitList, u)
	}
	sort.Slice(unitList, func(i, j int) bool { return unitList[i].ID < unitList[j].ID })

	obs := em.obs
	sort.SliceStable(obs, func(i, j int) bool {
		a, b := obs[i], obs[j]
		if model.AxisIndex(a.Axis) != model.AxisIndex(b.Axis) {
			return model.AxisIndex(a.Axis) < model.AxisIndex(b.Axis)
		}
		if a.UnitID != b.UnitID {
			return a.UnitID < b.UnitID
		}
		if a.SignalID != b.SignalID {
			return a.SignalID < b.SignalID
		}
		return a.Status < b.Status
	})

	return Result{Units: unitList, Observations: obs, Stats: stats}
}

func evStrings(ev []golang.Evidence, fallback string) []string {
	if len(ev) == 0 {
		return []string{fallback}
	}
	out := make([]string, 0, len(ev))
	for _, e := range ev {
		out = append(out, e.String())
	}
	return out
}

func dupGroupEvidence(groups []golang.DuplicateGroup) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if len(g.Locations) < 2 {
			continue
		}
		a, b := g.Locations[0], g.Locations[1]
		out = append(out, fmt.Sprintf("%s:%d <-> %s:%d duplicated token window (%d tokens)", a.Path, a.Line, b.Path, b.Line, g.Tokens))
		if len(out) >= maxEvidence {
			break
		}
	}
	return out
}
