// Package signals defines the deterministic debt signals, their normalization
// rules, and evaluation of observations over Go source and git history.
package signals

import (
	"fmt"
	"math"
	"sort"

	"github.com/Crystalix007/debt/internal/model"
)

// SignalDef documents one deterministic signal: its axis, unit kind, direction,
// normalization rule, method, determinism and base confidence. Definitions are
// versioned; changing a threshold or transform requires bumping Version.
type SignalDef struct {
	ID             string         `json:"id"`
	Axis           string         `json:"axis"`
	Subdimension   string         `json:"subdimension"`
	UnitKind       model.UnitKind `json:"unit_kind"`
	Description    string         `json:"description"`
	Direction      string         `json:"direction"`
	Normalization  string         `json:"normalization"`
	Version        string         `json:"version"`
	Method         string         `json:"method"`
	Determinism    string         `json:"determinism"`
	BaseConfidence float64        `json:"base_confidence"`
}

// Direction values.
const (
	HigherIsWorse = "higher_is_worse"
	HigherIsBest  = "higher_is_better"
)

const (
	signalVersion    = "v1"
	dupSignalVersion = "v2"
)

// Saturating maps raw to [0,1] with a documented saturating transform:
// 1 - exp(-ln2 * max(0, raw-baseline) / halfSaturation), so severity is 0 at or
// below baseline and 0.5 at baseline+halfSaturation.
func Saturating(raw, baseline, halfSaturation float64) float64 {
	if halfSaturation <= 0 {
		return 0
	}
	d := raw - baseline
	if d <= 0 {
		return 0
	}
	return model.Clamp01(1 - math.Exp(-math.Ln2*d/halfSaturation))
}

// RatioSeverity is Saturating with baseline 0.
func RatioSeverity(raw, halfSaturation float64) float64 {
	return Saturating(raw, 0, halfSaturation)
}

// HigherBetter maps a ratio to severity: 0 at or above target, 1 at zero,
// linearly in between.
func HigherBetter(raw, target float64) float64 {
	if target <= 0 {
		return 0
	}
	return model.Clamp01(1 - raw/target)
}

// Coverage convention: deterministic AST/token observations on parsed units use
// coverage 1.0; unparsable Go files emit unknown observations with coverage 0;
// history observations use coverage 1.0 when a commit window is available and
// unknown with coverage 0 otherwise. Confidence starts from BaseConfidence and
// is scaled by history window sample size for history signals. Every measured
// observation carries source evidence ("path:line ..." or a history window).
var defs = []SignalDef{
	// 1. Comprehension & complexity
	{
		ID: "comprehension.function.cyclomatic", Axis: model.AxisComprehension, Subdimension: "control_flow_complexity",
		UnitKind: model.UnitFunction, Description: "Cyclomatic complexity of a function or method (decision points + 1, excluding nested function literals).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,cyclomatic-1)/9); 0 at <=1, 0.5 at cyclomatic 10",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "comprehension.function.nesting", Axis: model.AxisComprehension, Subdimension: "control_flow_nesting",
		UnitKind: model.UnitFunction, Description: "Maximum nesting depth of if/for/range/switch/select constructs in a function.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,depth-1)/3); 0 at <=1, 0.5 at depth 4",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "comprehension.function.length", Axis: model.AxisComprehension, Subdimension: "size",
		UnitKind: model.UnitFunction, Description: "Physical line span of a function declaration.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,lines-10)/50); 0 at <=10, 0.5 at 60 lines",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "comprehension.function.params", Axis: model.AxisComprehension, Subdimension: "interface_arity",
		UnitKind: model.UnitFunction, Description: "Number of declared parameters of a function or method.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,params-2)/4); 0 at <=2, 0.5 at 6 params",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "comprehension.function.boolean_flags", Axis: model.AxisComprehension, Subdimension: "boolean_flags",
		UnitKind: model.UnitFunction, Description: "Boolean parameters plus local bool declarations inside a function (flag-argument heuristic).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*flags/2); 0 at 0, 0.5 at 2 flags",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.9,
	},
	{
		ID: "comprehension.file.length", Axis: model.AxisComprehension, Subdimension: "size",
		UnitKind: model.UnitFile, Description: "Non-blank, non-comment-only code lines in a Go file (lexical approximation).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,lines-50)/350); 0 at <=50, 0.5 at 400 lines",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},

	// 2. Coupling & architecture
	{
		ID: "coupling.package.fan_out", Axis: model.AxisCoupling, Subdimension: "package_graph",
		UnitKind: model.UnitPackage, Description: "Distinct internal packages imported by a package.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*fan_out/5); 0 at 0, 0.5 at 5 packages",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "coupling.package.instability", Axis: model.AxisCoupling, Subdimension: "package_graph",
		UnitKind: model.UnitPackage, Description: "Martin instability Ce/(Ca+Ce) over the internal package graph; omitted when no internal edges exist.",
		Direction: HigherIsWorse, Normalization: "identity: severity = instability (0 stable, 1 unstable); emitted only when fan-in+fan-out > 0",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "coupling.package.boundary_violations", Axis: model.AxisCoupling, Subdimension: "architecture_boundaries",
		UnitKind: model.UnitPackage, Description: "Imports violating declared layer rules: internal/ must not import cmd/ or internal/app.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*violations/2); 0 at 0, 0.5 at 2 violations",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.9,
	},
	{
		ID: "coupling.file.external_imports", Axis: model.AxisCoupling, Subdimension: "external_dependencies",
		UnitKind: model.UnitFile, Description: "Third-party imports in a Go file (import paths whose first segment contains a dot and are not in the module).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*imports/6); 0 at 0, 0.5 at 6 imports",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},

	// 3. Duplication & accretion
	{
		ID: "accretion.file.duplication", Axis: model.AxisAccretion, Subdimension: "clones",
		UnitKind: model.UnitFile, Description: "Share of normalized tokens in a non-test Go file covered by 30-token windows duplicated elsewhere (dense phase-invariant sampling).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*ratio/0.15); 0 at 0, 0.5 at 15% duplicated tokens",
		Version: dupSignalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.85,
	},
	{
		ID: "accretion.repo.duplication", Axis: model.AxisAccretion, Subdimension: "clones",
		UnitKind: model.UnitRepo, Description: "Share of normalized non-test Go tokens covered by duplicated 30-token windows across the repository (dense phase-invariant sampling).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*ratio/0.15); 0 at 0, 0.5 at 15% duplicated tokens",
		Version: dupSignalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.85,
	},
	{
		ID: "accretion.function.transitively_unreferenced", Axis: model.AxisAccretion, Subdimension: "dead_code",
		UnitKind: model.UnitFunction, Description: "Function or method not reachable from any entry point (main, init, exported declarations, tests, package-level initializers, interface methods) in the intra-repository call graph.",
		Direction: HigherIsWorse, Normalization: "binary: 1 when transitively unreferenced, 0 otherwise",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.8,
	},
	{
		ID: "accretion.file.legacy_markers", Axis: model.AxisAccretion, Subdimension: "legacy_residue",
		UnitKind: model.UnitFile, Description: "Legacy/residue markers (TODO, FIXME, HACK, XXX, DEPRECATED, LEGACY, WORKAROUND, SHIM) in comments.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*markers/3); 0 at 0, 0.5 at 3 markers",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.8,
	},

	// 4. Change fragility (history-based over the configured first-parent window)
	{
		ID: "fragility.file.churn", Axis: model.AxisFragility, Subdimension: "churn",
		UnitKind: model.UnitFile, Description: "Commits touching a file (following renames) within the first-parent history window.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*commits/5); 0 at 0, 0.5 at 5 commits",
		Version: signalVersion, Method: model.MethodHistory, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "fragility.file.fix_without_test", Axis: model.AxisFragility, Subdimension: "fix_without_regression_test",
		UnitKind: model.UnitFile, Description: "Fix-classified commits touching a file where the commit touched no *_test.go file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*fixes/2); 0 at 0, 0.5 at 2 commits",
		Version: signalVersion, Method: model.MethodHistory, Determinism: model.DeterminismReproducible, BaseConfidence: 0.85,
	},
	{
		ID: "fragility.repo.fix_rate", Axis: model.AxisFragility, Subdimension: "fix_rate",
		UnitKind: model.UnitRepo, Description: "Share of commits in the history window classified as fix by conventional prefix or leading fix/bugfix/hotfix word.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*rate/0.25); 0 at 0, 0.5 at 25% fix commits",
		Version: signalVersion, Method: model.MethodHistory, Determinism: model.DeterminismReproducible, BaseConfidence: 0.9,
	},
	{
		ID: "fragility.repo.revert_rate", Axis: model.AxisFragility, Subdimension: "reverts",
		UnitKind: model.UnitRepo, Description: "Share of commits in the history window classified as revert/rollback.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*rate/0.05); 0 at 0, 0.5 at 5% revert commits",
		Version: signalVersion, Method: model.MethodHistory, Determinism: model.DeterminismReproducible, BaseConfidence: 0.9,
	},
	{
		ID: "fragility.repo.single_author_share", Axis: model.AxisFragility, Subdimension: "ownership_concentration",
		UnitKind: model.UnitRepo, Description: "Largest share of commits by a single author identity within the history window (bus-factor proxy).",
		Direction: HigherIsWorse, Normalization: "linear: clamp((share-0.5)/0.5,0,1); 0 at <=50%, 1 at 100% single-author share",
		Version: signalVersion, Method: model.MethodHistory, Determinism: model.DeterminismReproducible, BaseConfidence: 0.8,
	},

	// 5. Correctness & test debt
	{
		ID: "correctness.file.ignored_errors", Axis: model.AxisCorrectness, Subdimension: "error_handling",
		UnitKind: model.UnitFile, Description: "Assignments discarding a call result or an err-named identifier into the blank identifier (heuristic; no type checking).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*occurrences/2); 0 at 0, 0.5 at 2 occurrences",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.8,
	},
	{
		ID: "correctness.file.panics", Axis: model.AxisCorrectness, Subdimension: "failure_modes",
		UnitKind: model.UnitFile, Description: "Direct panic calls in a Go file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*calls/2); 0 at 0, 0.5 at 2 calls",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "correctness.file.skipped_tests", Axis: model.AxisCorrectness, Subdimension: "skipped_tests",
		UnitKind: model.UnitFile, Description: "t.Skip/t.SkipNow/t.Skipf calls in a test file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*calls/1.5); 0 at 0, 0.5 at 1.5 calls",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "correctness.repo.test_to_code_ratio", Axis: model.AxisCorrectness, Subdimension: "test_ratio",
		UnitKind: model.UnitRepo, Description: "Test Go code lines divided by non-test Go code lines; unknown when there is no non-test Go code.",
		Direction: HigherIsBest, Normalization: "linear: 1-clamp(ratio/0.5,0,1); 0 at >=0.5, 1 at 0",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "correctness.package.test_file_ratio", Axis: model.AxisCorrectness, Subdimension: "test_ratio",
		UnitKind: model.UnitPackage, Description: "Test Go files divided by all Go files in a package.",
		Direction: HigherIsBest, Normalization: "linear: 1-clamp(ratio/0.5,0,1); 0 at >=0.5, 1 at 0",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},

	// 6. Malleability & API friction
	{
		ID: "malleability.package.exported_surface", Axis: model.AxisMalleability, Subdimension: "api_surface",
		UnitKind: model.UnitPackage, Description: "Exported top-level declarations and methods in a package.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*decls/25); 0 at 0, 0.5 at 25 declarations",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "malleability.package.interface_count", Axis: model.AxisMalleability, Subdimension: "interface_bloat",
		UnitKind: model.UnitPackage, Description: "Interface type declarations in a package.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*interfaces/3); 0 at 0, 0.5 at 3 interfaces",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "malleability.package.interface_methods", Axis: model.AxisMalleability, Subdimension: "interface_bloat",
		UnitKind: model.UnitPackage, Description: "Total methods declared across interfaces in a package.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*methods/6); 0 at 0, 0.5 at 6 methods",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "malleability.file.config_surface", Axis: model.AxisMalleability, Subdimension: "config_combinatorics",
		UnitKind: model.UnitFile, Description: "Flag definitions (flag/pflag) and environment reads (os.Getenv/os.LookupEnv) in a Go file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*entries/5); 0 at 0, 0.5 at 5 entries",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.85,
	},

	// 7. Performance & resource debt
	{
		ID: "performance.file.nested_loops", Axis: model.AxisPerformance, Subdimension: "algorithmic_patterns",
		UnitKind: model.UnitFile, Description: "Loop statements nested inside another loop in a Go file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*loops/2); 0 at 0, 0.5 at 2 nested loops",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "performance.file.polling_calls", Axis: model.AxisPerformance, Subdimension: "polling_idle",
		UnitKind: model.UnitFile, Description: "time.Sleep/time.Tick/time.NewTicker/time.After/time.NewTimer/time.AfterFunc calls in a Go file.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*calls/2); 0 at 0, 0.5 at 2 calls",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.9,
	},
	{
		ID: "performance.file.goroutine_spawns", Axis: model.AxisPerformance, Subdimension: "concurrency",
		UnitKind: model.UnitFile, Description: "go statements spawning goroutines in a Go file (leak-risk proxy).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*spawns/3); 0 at 0, 0.5 at 3 spawns",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.85,
	},

	// 8. Operational & knowledge debt
	{
		ID: "operations.file.binary_artifact", Axis: model.AxisOperations, Subdimension: "committed_artifacts",
		UnitKind: model.UnitFile, Description: "Committed binary or large file detected by NUL/invalid-UTF-8 content or size threshold.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*bytes/1048576); 0 at 0, 0.5 at 1 MiB",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "operations.repo.binary_artifact_count", Axis: model.AxisOperations, Subdimension: "committed_artifacts",
		UnitKind: model.UnitRepo, Description: "Number of committed binary or large artifact files in the snapshot.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*files/2); 0 at 0, 0.5 at 2 files",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "operations.repo.binary_artifact_bytes", Axis: model.AxisOperations, Subdimension: "committed_artifacts",
		UnitKind: model.UnitRepo, Description: "Total bytes of committed binary or large artifact files in the snapshot.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*bytes/10485760); 0 at 0, 0.5 at 10 MiB",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
	{
		ID: "operations.file.ops_script_size", Axis: model.AxisOperations, Subdimension: "build_deploy_complexity",
		UnitKind: model.UnitFile, Description: "Line count of build/deploy/CI scripts (Makefile, Dockerfile, shell, GitHub workflows, .mk).",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*max(0,lines-20)/180); 0 at <=20, 0.5 at 200 lines",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 0.8,
	},
	{
		ID: "operations.repo.generated_files", Axis: model.AxisOperations, Subdimension: "generated_artifacts",
		UnitKind: model.UnitRepo, Description: "Committed generated files carrying the standard 'Code generated ... DO NOT EDIT' marker.",
		Direction: HigherIsWorse, Normalization: "saturating: 1-exp(-ln2*files/2); 0 at 0, 0.5 at 2 files",
		Version: signalVersion, Method: model.MethodDeterministic, Determinism: model.DeterminismReproducible, BaseConfidence: 1.0,
	},
}

var registry = buildRegistry(defs)

func buildRegistry(in []SignalDef) map[string]SignalDef {
	m := make(map[string]SignalDef, len(in))
	for _, d := range in {
		m[d.ID] = d
	}
	return m
}

// Definitions returns all signal definitions in canonical order (axis order,
// then signal ID).
func Definitions() []SignalDef {
	out := make([]SignalDef, len(defs))
	copy(out, defs)
	sort.Slice(out, func(i, j int) bool {
		if model.AxisIndex(out[i].Axis) != model.AxisIndex(out[j].Axis) {
			return model.AxisIndex(out[i].Axis) < model.AxisIndex(out[j].Axis)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Def returns the definition for id.
func Def(id string) (SignalDef, bool) {
	d, ok := registry[id]
	return d, ok
}

// ForAxis returns definitions for one axis in ID order.
func ForAxis(axis string) []SignalDef {
	var out []SignalDef
	for _, d := range Definitions() {
		if d.Axis == axis {
			out = append(out, d)
		}
	}
	return out
}

// Validate checks registry invariants: unique IDs, valid axes, documented
// normalization, valid confidence, and at least two signals per axis.
func Validate() error {
	seen := make(map[string]bool, len(defs))
	perAxis := make(map[string]int)
	for _, d := range defs {
		if d.ID == "" {
			return fmt.Errorf("signal with empty id")
		}
		if seen[d.ID] {
			return fmt.Errorf("duplicate signal id %q", d.ID)
		}
		seen[d.ID] = true
		if !model.IsAxis(d.Axis) {
			return fmt.Errorf("signal %s has unknown axis %q", d.ID, d.Axis)
		}
		if d.Subdimension == "" || d.Description == "" || d.Normalization == "" {
			return fmt.Errorf("signal %s missing documentation", d.ID)
		}
		if d.Direction != HigherIsWorse && d.Direction != HigherIsBest {
			return fmt.Errorf("signal %s has invalid direction %q", d.ID, d.Direction)
		}
		if d.Version == "" {
			return fmt.Errorf("signal %s missing version", d.ID)
		}
		if d.BaseConfidence < 0 || d.BaseConfidence > 1 {
			return fmt.Errorf("signal %s confidence out of range", d.ID)
		}
		if d.Method != model.MethodDeterministic && d.Method != model.MethodHistory {
			return fmt.Errorf("signal %s has unexpected method %q", d.ID, d.Method)
		}
		if d.Determinism != model.DeterminismReproducible {
			return fmt.Errorf("signal %s must be reproducible", d.ID)
		}
		perAxis[d.Axis]++
	}
	for _, axis := range model.Axes {
		if perAxis[axis] < 2 {
			return fmt.Errorf("axis %s has %d signals; need at least 2", axis, perAxis[axis])
		}
	}
	return nil
}
