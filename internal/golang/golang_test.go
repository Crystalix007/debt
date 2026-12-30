package golang_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/golang"
)

func file(path, content string) golang.InputFile {
	return golang.InputFile{Path: path, Data: []byte(content), Head: []byte(content), Size: int64(len(content))}
}

const complexFixture = `package pkg

import (
	"flag"
	"os"
	"time"
)

// TODO: legacy shim around the old path.
type Service interface {
	Do(x int) error
	Other() error
}

type Impl struct{}

func (i *Impl) Do(x int) error { return nil }
func (i *Impl) Other() error   { return nil }

func Complex(a, b int, enabled, debug bool) (int, error) {
	_ = os.Getenv("X")
	flag.Bool("debug", false, "")
	var local bool
	total := 0
	for i := 0; i < a; i++ {
		for j := 0; j < b; j++ {
			if enabled && debug || local {
				total += i + j
			}
		}
	}
	time.Sleep(time.Second)
	go func() {}()
	if total > 10 {
		panic("too big")
	}
	_ = helper()
	return total, nil
}

func helper() error { return nil }
`

func TestASTMetricsOnKnownFixture(t *testing.T) {
	rm := golang.Analyze([]golang.InputFile{file("pkg/fixture.go", complexFixture)})
	require.Len(t, rm.Files, 1)
	fm := rm.Files[0]
	assert.Equal(t, "pkg", fm.PackagePath)
	assert.Equal(t, "pkg", fm.PackageName)
	assert.False(t, fm.IsTest)
	assert.Empty(t, fm.ParseError)
	assert.Greater(t, fm.Lines, 30)
	assert.Greater(t, fm.CodeLines, 20)

	assert.Len(t, fm.Functions, 4)
	byName := make(map[string]golang.FunctionMetrics)
	for _, fn := range fm.Functions {
		byName[fn.Name] = fn
	}
	c, ok := byName["Complex"]
	require.True(t, ok, "Complex function present")
	assert.Equal(t, 7, c.Cyclomatic)
	assert.Equal(t, 3, c.Nesting)
	assert.Equal(t, 4, c.Params)
	assert.Equal(t, 2, c.Returns)
	assert.Equal(t, 3, c.BooleanFlags) // two bool params + local var bool
	assert.Equal(t, c.EndLine-c.StartLine+1, c.Lines)
	assert.Greater(t, c.Lines, 15)
	assert.Equal(t, "function:pkg/fixture.go:Complex", c.ID)
	assert.Contains(t, byName, "Impl.Do")
	assert.Contains(t, byName, "Impl.Other")
	assert.Contains(t, byName, "helper")
	assert.NotEqual(t, byName["Impl.Do"].ID, byName["Impl.Other"].ID)

	assert.Len(t, fm.IgnoredErrors, 2) // _ = os.Getenv(...) and _ = helper()
	assert.Len(t, fm.Panics, 1)
	assert.Len(t, fm.NestedLoops, 1)
	assert.Len(t, fm.PollingCalls, 1)
	assert.Len(t, fm.GoroutineSpawns, 1)
	assert.Len(t, fm.ConfigSurface, 2) // flag.Bool + os.Getenv
	assert.Len(t, fm.LegacyMarkers, 3) // TODO + LEGACY + SHIM
	assert.Equal(t, 1, fm.Interfaces)
	assert.Equal(t, 2, fm.InterfaceMethods)
	assert.Equal(t, 5, fm.ExportedDecls) // Service, Impl, Do, Other, Complex

	require.Len(t, rm.Packages, 1)
	pm := rm.Packages[0]
	assert.Equal(t, 5, pm.ExportedDecls)
	assert.Equal(t, 1, pm.InterfaceCount)
	assert.Equal(t, 2, pm.InterfaceMethods)
	assert.False(t, pm.HasEdges)
}

func TestTestFileDetectionAndSkippedTests(t *testing.T) {
	rm := golang.Analyze([]golang.InputFile{
		file("pkg/foo.go", "package pkg\n\nfunc F() {}\n"),
		file("pkg/foo_test.go", `package pkg

import "testing"

func TestFoo(t *testing.T) {
	t.Skip("not yet")
}
`),
	})
	require.Len(t, rm.Files, 2)
	assert.Equal(t, 2, rm.GoFiles) // total Go files including tests
	assert.Equal(t, 1, rm.TestGoFiles)
	testFile := rm.Files[1]
	assert.True(t, testFile.IsTest)
	assert.Len(t, testFile.SkipCalls, 1)
	assert.Greater(t, rm.TestLines, 0)
	assert.Greater(t, rm.CodeLines, 0)
	require.Len(t, rm.Packages, 1)
	assert.Len(t, rm.Packages[0].TestFiles, 1)
	assert.Len(t, rm.Packages[0].Files, 2)
}

func TestDuplicationDetection(t *testing.T) {
	body := func(name string) string {
		return `package pkg

func ` + name + `(x int) int {
	total := 0
	for i := 0; i < x; i++ {
		if i%2 == 0 {
			total += i * 3
		} else {
			total -= i * 2
		}
	}
	for j := 0; j < x; j++ {
		total += j + 1
	}
	return total
}
`
	}
	unique := `package pkg

func Unique(s string) string {
	out := ""
	for _, r := range s {
		if r == 'a' {
			out = out + "b"
		}
	}
	return out
}
`
	rm := golang.Analyze([]golang.InputFile{
		file("pkg/a.go", body("ComputeA")),
		file("pkg/b.go", body("ComputeB")),
		file("pkg/c.go", unique),
		file("pkg/a_test.go", `package pkg

func TestA(t *testing.T) {
	total := 0
	for i := 0; i < 10; i++ {
		if i%2 == 0 {
			total += i * 3
		} else {
			total -= i * 2
		}
	}
	for j := 0; j < 10; j++ {
		total += j + 1
	}
	_ = total
}
`),
	})
	require.Len(t, rm.Files, 4)
	byPath := make(map[string]golang.FileMetrics)
	for _, fm := range rm.Files {
		byPath[fm.Path] = fm
	}
	assert.Greater(t, byPath["pkg/a.go"].DuplicatedTokens, 0)
	assert.Greater(t, byPath["pkg/b.go"].DuplicatedTokens, 0)
	assert.Equal(t, 0, byPath["pkg/c.go"].DuplicatedTokens)
	// Test files are excluded from duplication by design.
	assert.Equal(t, 0, byPath["pkg/a_test.go"].DuplicatedTokens)
	assert.NotEmpty(t, byPath["pkg/a.go"].DuplicationEvidence)
	assert.Greater(t, rm.Duplication.Ratio, 0.2)
	assert.Greater(t, rm.Duplication.DuplicatedTokens, 0)
	assert.Greater(t, rm.Duplication.TotalTokens, 0)
	assert.NotEmpty(t, rm.Duplication.Groups)
	require.NotEmpty(t, rm.Duplication.Groups[0].Locations)
	assert.GreaterOrEqual(t, len(rm.Duplication.Groups[0].Locations), 2)
}

func TestPackageGraphAndBoundaryViolations(t *testing.T) {
	files := []golang.InputFile{
		file("go.mod", "module example.com/m\n\ngo 1.25.0\n"),
		file("cmd/tool/main.go", `package main

import "example.com/m/internal/app"

func main() { _ = app.Run() }
`),
		file("internal/app/app.go", `package app

import "example.com/m/internal/svc"

func Run() int { _ = svc.New(); return 0 }
`),
		file("internal/svc/svc.go", `package svc

import "example.com/m/internal/bad"

type API interface {
	A()
	B()
}

type Impl struct{}

func New() *Impl { return &Impl{} }

func (i *Impl) A() {}
func (i *Impl) B() {}
func helper() { _ = bad.X() }
`),
		file("internal/bad/bad.go", `package bad

import (
	"example.com/m/cmd/tool"
	"example.com/m/internal/app"
	"github.com/ext/lib"
)

func X() int {
	_ = tool.Run()
	_ = app.Run()
	_ = lib.Call()
	return 1
}
`),
	}
	rm := golang.Analyze(files)
	assert.Equal(t, "example.com/m", rm.ModulePath)
	byPath := make(map[string]golang.PackageMetrics)
	for _, pm := range rm.Packages {
		byPath[pm.Path] = pm
	}
	require.Contains(t, byPath, "cmd/tool")
	require.Contains(t, byPath, "internal/app")
	require.Contains(t, byPath, "internal/svc")
	require.Contains(t, byPath, "internal/bad")

	assert.Equal(t, 1, byPath["cmd/tool"].FanOut)
	assert.Equal(t, 1, byPath["cmd/tool"].FanIn)
	assert.Equal(t, 0.5, byPath["cmd/tool"].Instability)

	assert.Equal(t, 1, byPath["internal/app"].FanOut)
	assert.Equal(t, 2, byPath["internal/app"].FanIn)
	assert.Equal(t, 1.0/3.0, byPath["internal/app"].Instability)

	assert.Equal(t, 1, byPath["internal/svc"].FanOut)
	assert.Equal(t, 1, byPath["internal/svc"].FanIn)
	assert.Equal(t, 5, byPath["internal/svc"].ExportedDecls)
	assert.Equal(t, 1, byPath["internal/svc"].InterfaceCount)
	assert.Equal(t, 2, byPath["internal/svc"].InterfaceMethods)

	assert.Equal(t, 2, byPath["internal/bad"].FanOut)
	assert.Equal(t, 1, byPath["internal/bad"].FanIn)
	assert.Equal(t, 2.0/3.0, byPath["internal/bad"].Instability)
	require.Len(t, byPath["internal/bad"].BoundaryViolations, 2)
	rules := map[string]bool{}
	for _, v := range byPath["internal/bad"].BoundaryViolations {
		rules[v.Rule] = true
	}
	assert.True(t, rules["internal_must_not_import_cmd"])
	assert.True(t, rules["layer_must_not_import_composition_root"])
	assert.Empty(t, byPath["internal/svc"].BoundaryViolations)
	assert.Empty(t, byPath["internal/app"].BoundaryViolations)

	// External imports classification.
	filesByPath := make(map[string]golang.FileMetrics)
	for _, fm := range rm.Files {
		filesByPath[fm.Path] = fm
	}
	badFile := filesByPath["internal/bad/bad.go"]
	external := 0
	for _, imp := range badFile.Imports {
		if imp.External {
			external++
			assert.Equal(t, "github.com/ext/lib", imp.Path)
		}
	}
	assert.Equal(t, 1, external)
}

func TestArtifactsGeneratedOpsAndParseFailure(t *testing.T) {
	makefile := strings.Repeat("echo build\n", 30)
	ci := "name: ci\non: push\n"
	gen := "// Code generated by tool. DO NOT EDIT.\n\npackage pkg\n"
	rm := golang.Analyze([]golang.InputFile{
		{Path: "Makefile", Data: []byte(makefile), Head: []byte(makefile), Size: int64(len(makefile))},
		{Path: ".github/workflows/ci.yml", Data: []byte(ci), Head: []byte(ci), Size: int64(len(ci))},
		file("pkg/gen.go", gen),
		file("pkg/bad.go", "package pkg\n\nfunc Broken( {\n"),
		{Path: "blob.bin", Data: []byte{0, 1, 2}, Head: []byte{0, 1, 2}, Size: 3, Binary: true},
		{Path: "big.txt", Head: []byte("aaaa"), Size: 5000, Large: true},
	})
	assert.Equal(t, 1, rm.BinaryFiles)
	assert.Equal(t, 1, rm.LargeFiles)
	require.Len(t, rm.Artifacts, 2)
	assert.Equal(t, "big.txt", rm.Artifacts[0].Path)
	assert.Equal(t, "large", rm.Artifacts[0].Reason)
	assert.Equal(t, "blob.bin", rm.Artifacts[1].Path)
	assert.Equal(t, "binary", rm.Artifacts[1].Reason)
	assert.Contains(t, rm.GeneratedFiles, "pkg/gen.go")
	assert.Len(t, rm.OpsScripts, 2)
	assert.Equal(t, ".github/workflows/ci.yml", rm.OpsScripts[0].Path)
	assert.Equal(t, 2, rm.OpsScripts[0].Lines)
	assert.Equal(t, "Makefile", rm.OpsScripts[1].Path)
	assert.Equal(t, 30, rm.OpsScripts[1].Lines)
	assert.Equal(t, 1, rm.ParseFailures)
	require.Len(t, rm.Files, 2)
	byPath := map[string]golang.FileMetrics{}
	for _, fm := range rm.Files {
		byPath[fm.Path] = fm
	}
	assert.NotEmpty(t, byPath["pkg/bad.go"].ParseError)
	assert.Empty(t, byPath["pkg/gen.go"].ParseError)
}

func TestAnalyzeIsOrderIndependent(t *testing.T) {
	a := file("pkg/a.go", "package pkg\n\nfunc A() {}\n")
	b := file("pkg/b.go", "package pkg\n\nfunc B(x int) int { if x > 0 { return x }; return 0 }\n")
	r1 := golang.Analyze([]golang.InputFile{a, b})
	r2 := golang.Analyze([]golang.InputFile{b, a})
	require.Len(t, r1.Files, 2)
	require.Len(t, r2.Files, 2)
	for i := range r1.Files {
		assert.Equal(t, r1.Files[i].Path, r2.Files[i].Path)
		assert.Equal(t, r1.Files[i].Functions, r2.Files[i].Functions)
	}
	assert.Equal(t, r1.Packages, r2.Packages)
	assert.Equal(t, r1.Duplication.Ratio, r2.Duplication.Ratio)
	assert.Equal(t, r1.Duplication.Groups, r2.Duplication.Groups)
}

const phaseCloneBody = `func Sum(values []int) int {
	result := 0
	for _, item := range values {
		if item < 0 {
			continue
		}
		if item%2 == 0 {
			result += item
		} else {
			result += item * 2
		}
	}
	return result
}
`

const phaseCleanSource = `package pkg

func Transform(items []string) map[string]int {
	counts := make(map[string]int)
	for _, item := range items {
		switch {
		case item == "":
			continue
		default:
			counts[item] = len(item) + 1
		}
	}
	return counts
}
`

func TestDuplicationPhaseInvariantAcrossFiles(t *testing.T) {
	// The clone starts at token index 2 in a.go and token index 6 in b.go:
	// a phase difference of 4, which stride-10 sampling cannot align.
	rm := golang.Analyze([]golang.InputFile{
		file("pkg/a.go", "package pkg\n\n"+phaseCloneBody),
		file("pkg/b.go", "package pkg\n\nconst offset = 1\n\n"+phaseCloneBody),
		file("pkg/clean.go", phaseCleanSource),
	})
	byPath := make(map[string]golang.FileMetrics)
	for _, fm := range rm.Files {
		byPath[fm.Path] = fm
	}
	assert.Greater(t, byPath["pkg/a.go"].DuplicatedTokens, 0)
	assert.Greater(t, byPath["pkg/b.go"].DuplicatedTokens, 0)
	assert.Equal(t, 0, byPath["pkg/clean.go"].DuplicatedTokens)
	assert.Empty(t, byPath["pkg/clean.go"].DuplicationEvidence)

	found := false
	for _, g := range rm.Duplication.Groups {
		var aLoc, bLoc *golang.DuplicateLocation
		for i := range g.Locations {
			loc := &g.Locations[i]
			if loc.Path == "pkg/a.go" && loc.TokenIndex == 2 {
				aLoc = loc
			}
			if loc.Path == "pkg/b.go" && loc.TokenIndex == 6 {
				bLoc = loc
			}
		}
		if aLoc != nil && bLoc != nil {
			found = true
			break
		}
	}
	assert.True(t, found, "expected a duplicated window at token offsets 2 and 6 (phase delta 4)")
}

func TestDuplicationPhaseInvariantSameFile(t *testing.T) {
	// Two copies in one file start 51 tokens apart (51 mod 10 = 1).
	src := "package pkg\n\n" + phaseCloneBody + "\n" + strings.Replace(phaseCloneBody, "Sum", "SumAlt", 1)
	rm := golang.Analyze([]golang.InputFile{
		file("pkg/c.go", src),
		file("pkg/clean.go", phaseCleanSource),
	})
	byPath := make(map[string]golang.FileMetrics)
	for _, fm := range rm.Files {
		byPath[fm.Path] = fm
	}
	assert.Greater(t, byPath["pkg/c.go"].DuplicatedTokens, 0)
	assert.Equal(t, 0, byPath["pkg/clean.go"].DuplicatedTokens)

	found := false
	for _, g := range rm.Duplication.Groups {
		first, second := -1, -1
		for _, loc := range g.Locations {
			if loc.Path != "pkg/c.go" {
				continue
			}
			if first == -1 {
				first = loc.TokenIndex
			} else {
				second = loc.TokenIndex
				break
			}
		}
		if first >= 0 && second-first >= 30 && (second-first)%10 != 0 {
			found = true
			break
		}
	}
	assert.True(t, found, "expected a same-file duplicate with a non-multiple-of-10 token offset")
}

func TestDuplicationBenignControlsStayClean(t *testing.T) {
	variants := map[string]golang.InputFile{
		"clean":      file("pkg/clean.go", phaseCleanSource),
		"comment":    file("pkg/clean.go", "// Package pkg helpers.\npackage pkg\n\n// Transform counts items.\n/* block comment */\n"+strings.Replace(phaseCleanSource, "package pkg\n\n", "", 1)),
		"whitespace": file("pkg/clean.go", strings.ReplaceAll(phaseCleanSource, "\n", "\n\n")+"\n   \n\t\n"),
		"rename": file("pkg/clean.go", strings.NewReplacer(
			"Transform", "RenameAll",
			"items", "entries",
			"item", "entry",
			"counts", "tally",
		).Replace(phaseCleanSource)),
	}
	for name, goFile := range variants {
		t.Run(name, func(t *testing.T) {
			rm := golang.Analyze([]golang.InputFile{goFile})
			assert.Equal(t, 0, rm.Duplication.DuplicatedTokens)
			assert.Empty(t, rm.Duplication.Groups)
			require.Len(t, rm.Files, 1)
			assert.Equal(t, 0, rm.Files[0].DuplicatedTokens)
			assert.Empty(t, rm.Files[0].DuplicationEvidence)
		})
	}
	t.Run("doc", func(t *testing.T) {
		rm := golang.Analyze([]golang.InputFile{
			file("pkg/clean.go", phaseCleanSource),
			file("README.md", "# Fixture\n\nRoutine documentation update.\n"),
		})
		assert.Equal(t, 0, rm.Duplication.DuplicatedTokens)
		assert.Empty(t, rm.Duplication.Groups)
	})
}
