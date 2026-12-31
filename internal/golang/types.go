// Package golang performs deterministic Go AST and token analysis for the debt
// analyzer using only the standard library (go/parser, go/ast, go/token,
// go/scanner).
package golang

import "fmt"

// InputFile is one file supplied to the analyzer. Data is nil for truncated
// (large) files; Head always carries leading bytes for binary/generated checks.
type InputFile struct {
	Path   string
	Data   []byte
	Head   []byte
	Size   int64
	Binary bool
	Large  bool
}

// Evidence points at a source location and explains a finding.
type Evidence struct {
	Path    string
	Line    int
	Message string
}

// String renders evidence as "path:line message".
func (e Evidence) String() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d %s", e.Path, e.Line, e.Message)
	}
	return fmt.Sprintf("%s %s", e.Path, e.Message)
}

// FunctionMetrics holds per-declaration measurements.
type FunctionMetrics struct {
	ID           string
	File         string
	PackagePath  string
	PackageName  string
	Name         string
	Receiver     string
	StartLine    int
	EndLine      int
	Lines        int
	Cyclomatic   int
	Nesting      int
	Params       int
	Returns      int
	BooleanFlags int

	// TransitivelyUnreferenced is true when the function is not reachable
	// from any entry point in the intra-repository call graph.
	TransitivelyUnreferenced bool
}

// Import is one file import with a deterministic classification.
type Import struct {
	Path     string
	Line     int
	Internal bool
	Stdlib   bool
	External bool
}

// FileMetrics holds per-file measurements.
type FileMetrics struct {
	Path                string
	PackagePath         string
	PackageName         string
	IsTest              bool
	Lines               int
	CodeLines           int
	Tokens              int
	Functions           []FunctionMetrics
	Imports             []Import
	ExportedDecls       int
	Interfaces          int
	InterfaceMethods    int
	IgnoredErrors       []Evidence
	Panics              []Evidence
	NestedLoops         []Evidence
	PollingCalls        []Evidence
	GoroutineSpawns     []Evidence
	LegacyMarkers       []Evidence
	SkipCalls           []Evidence
	ConfigSurface       []Evidence
	DuplicatedTokens    int
	DuplicationEvidence []string
	ParseError          string
}

// BoundaryViolation records an import that crosses a declared layer rule.
type BoundaryViolation struct {
	From       string
	To         string
	ImportPath string
	Path       string
	Line       int
	Rule       string
}

// PackageMetrics holds per-package measurements and graph edges.
type PackageMetrics struct {
	Path               string
	Name               string
	Files              []string
	TestFiles          []string
	CodeLines          int
	TestLines          int
	FanIn              int
	FanOut             int
	Instability        float64
	HasEdges           bool
	BoundaryViolations []BoundaryViolation
	ExportedDecls      int
	InterfaceCount     int
	InterfaceMethods   int
}

// DuplicateLocation is one occurrence of a duplicated token window.
type DuplicateLocation struct {
	Path       string
	Line       int
	TokenIndex int
}

// DuplicateGroup is a normalized token window found in more than one place.
type DuplicateGroup struct {
	Hash      string
	Tokens    int
	Locations []DuplicateLocation
}

// DuplicationMetrics summarizes cross-file normalized-token duplication.
type DuplicationMetrics struct {
	WindowTokens     int
	StepTokens       int
	TotalTokens      int
	DuplicatedTokens int
	Ratio            float64
	Groups           []DuplicateGroup

	fileStats  map[string]dupFileStat
	fileTokens map[string]int
}

// Artifact is a committed binary or large file.
type Artifact struct {
	Path   string
	Size   int64
	Reason string // "binary" or "large"
}

// OpsScript is a build/deploy/CI script and its line count.
type OpsScript struct {
	Path  string
	Lines int
}

// RepoMetrics is the complete deterministic Go analysis result.
type RepoMetrics struct {
	ModulePath     string
	Files          []FileMetrics
	Packages       []PackageMetrics
	Functions      []FunctionMetrics
	Duplication    DuplicationMetrics
	CallGraph      *CallGraph
	CodeLines      int
	TestLines      int
	GoFiles        int
	TestGoFiles    int
	ParseFailures  int
	Artifacts      []Artifact
	GeneratedFiles []string
	OpsScripts     []OpsScript
	BinaryFiles    int
	LargeFiles     int
}
