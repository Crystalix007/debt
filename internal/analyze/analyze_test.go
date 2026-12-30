package analyze_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/llm"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/testutil"
)

func writeFixtureRepo(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/app\n\ngo 1.25.0\n")
	r.Write("internal/app/app.go", `package app

import "example.com/app/internal/svc"

func Run() int {
	_ = svc.New()
	return 0
}
`)
	r.Write("internal/svc/svc.go", `package svc

import (
	"flag"
	"time"
)

// TODO: legacy shim around old path.
type API interface {
	A()
	B()
}

type Impl struct{}

func New() *Impl { return &Impl{} }

func (i *Impl) A() {}
func (i *Impl) B() {}

func Busy(x int, debug bool) int {
	_ = flag.Bool("debug", false, "")
	total := 0
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if debug {
				total += i + j
			}
		}
	}
	time.Sleep(time.Millisecond)
	go func() {}()
	_ = helper()
	if total > 10 {
		panic("too big")
	}
	return total
}

func helper() error { return nil }
`)
	r.Write("internal/svc/svc_test.go", `package svc

import "testing"

func TestBusy(t *testing.T) {
	t.Skip("not yet")
}
`)
	r.Write("cmd/tool/main.go", `package main

import "example.com/app/internal/app"

func main() { _ = app.Run() }
`)
	r.Write("internal/bad/bad.go", `package bad

import (
	"example.com/app/cmd/tool"
	"example.com/app/internal/app"
)

func X() int {
	_ = tool.Run()
	_ = app.Run()
	return 1
}
`)
	r.Write("Makefile", "build:\n\tgo build ./...\n\ntest:\n\tgo test ./...\n")
	r.WriteBytes("bin/tool", []byte{0x7f, 'E', 'L', 'F', 0, 1, 2, 3, 4, 5})
	r.Write("README.md", "# fixture\n")
	base := r.Commit("feat: initial fixture")

	// Second commit: fix without a test change.
	r.Write("internal/svc/svc.go", `package svc

import "flag"

// TODO: legacy shim around old path.
type API interface {
	A()
	B()
}

type Impl struct{}

func New() *Impl { return &Impl{} }

func (i *Impl) A() {}
func (i *Impl) B() {}

func Busy(x int, debug bool) int {
	_ = flag.Bool("debug", false, "")
	total := 0
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if debug {
				total += i + j
			}
		}
	}
	go func() {}()
	_ = helper()
	if total > 10 {
		panic("too big")
	}
	return total
}

func helper() error { return nil }
`)
	r.Commit("fix: repair busy loop without test")

	// Third commit: fix with a test change.
	r.Write("internal/svc/svc.go", `package svc

import "flag"

// TODO: legacy shim around old path.
type API interface {
	A()
	B()
}

type Impl struct{}

func New() *Impl { return &Impl{} }

func (i *Impl) A() {}
func (i *Impl) B() {}

func Busy(x int, debug bool) int {
	_ = flag.Bool("debug", false, "")
	total := 0
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if debug {
				total += i + j
			}
		}
	}
	go func() {}()
	_ = helper()
	if total > 10 {
		panic("too big")
	}
	return total
}

func helper() error { return nil }
`)
	r.Write("internal/svc/svc_test.go", `package svc

import "testing"

func TestBusy(t *testing.T) {
	if Busy(1, false) != 0 {
		t.Fatal("unexpected")
	}
}
`)
	r.Commit("fix: add regression test for busy")

	// Phantom ref commit not reachable from main.
	r.Git("checkout", "-q", "-b", "phantom")
	r.Write("phantom.go", "package phantom\n\nfunc Phantom() {}\n")
	phantom := r.Commit("feat: phantom work")
	r.Git("update-ref", "refs/jj/keep/phantom", phantom)
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-D", "phantom")
	_ = base
	return r
}

func TestRunFullScanAllAxesDeterministic(t *testing.T) {
	r := writeFixtureRepo(t)
	opts := analyze.Options{Path: r.Dir}
	res1, err := analyze.Run(opts)
	require.NoError(t, err)
	res2, err := analyze.Run(opts)
	require.NoError(t, err)

	j1, err := model.CanonicalJSON(*res1.Report)
	require.NoError(t, err)
	j2, err := model.CanonicalJSON(*res2.Report)
	require.NoError(t, err)
	assert.Equal(t, string(j1), string(j2), "two scans of the same repo/config must be byte-identical")

	rep := res1.Report
	require.NoError(t, model.ValidateReport(*rep))
	assert.Equal(t, model.SchemaVersion, rep.SchemaVersion)
	assert.Equal(t, model.ToolVersion, rep.ToolVersion)
	assert.Equal(t, "git", rep.Repo.VCS)
	assert.Equal(t, r.Head(), rep.Repo.Commit)
	assert.Equal(t, 1, rep.Repo.BinaryFiles)
	assert.Nil(t, rep.LLM, "LLM status is omitted unless requested")

	require.Len(t, rep.Axes, 8)
	for _, a := range rep.Axes {
		assert.Equal(t, model.AxisStatusMeasured, a.Status, "axis %s should be measured", a.Axis)
		assert.Greater(t, a.Coverage, 0.0, "axis %s coverage", a.Axis)
		assert.Greater(t, a.MeasuredUnits, 0, "axis %s measured units", a.Axis)
		require.NotNil(t, a.Density, "axis %s density", a.Axis)
		assert.Greater(t, *a.Density, 0.0, "axis %s density", a.Axis)
	}
	assert.Nil(t, rep.Composite, "composite must be off by default")

	// Phantom ref file never appears in units or observations.
	for _, u := range rep.Units {
		assert.NotContains(t, u.Path, "phantom.go")
		assert.NotContains(t, u.ID, "phantom")
	}

	// Boundary violations are surfaced through the coupling axis targets.
	foundBadPkg := false
	for _, obs := range rep.Observations {
		if obs.SignalID == "coupling.package.boundary_violations" && obs.UnitID == "package:internal/bad" {
			foundBadPkg = true
			require.NotNil(t, obs.RawValue)
			assert.Equal(t, 2.0, *obs.RawValue)
		}
	}
	assert.True(t, foundBadPkg)

	// Fix-without-test lineage for internal/svc/svc.go: commit 2 only.
	for _, obs := range rep.Observations {
		if obs.SignalID == "fragility.file.fix_without_test" && obs.UnitID == "file:internal/svc/svc.go" {
			require.NotNil(t, obs.RawValue)
			assert.Equal(t, 1.0, *obs.RawValue)
		}
	}
}

func TestAxisFilterAndCompositeAndLLM(t *testing.T) {
	r := writeFixtureRepo(t)
	res, err := analyze.Run(analyze.Options{
		Path:             r.Dir,
		Axes:             []string{"comprehension,coupling"},
		IncludeComposite: true,
	})
	require.NoError(t, err)
	rep := res.Report
	require.Len(t, rep.Axes, 2)
	assert.Equal(t, model.AxisComprehension, rep.Axes[0].Axis)
	assert.Equal(t, model.AxisCoupling, rep.Axes[1].Axis)
	for _, o := range rep.Observations {
		assert.True(t, o.Axis == model.AxisComprehension || o.Axis == model.AxisCoupling)
	}
	require.NotNil(t, rep.Composite)
	assert.Equal(t, model.CompositeVersion, rep.Composite.Version)
	assert.Nil(t, rep.LLM, "LLM must be off by default")

	// --llm without environment configuration is a clear, clean failure.
	for _, k := range []string{llm.EnvBaseURL, llm.EnvAPIKey, llm.EnvModel} {
		t.Setenv(k, "")
	}
	_, err = analyze.Run(analyze.Options{Path: r.Dir, LLM: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing required environment variables")
}

func TestNonGitDirectoryScanHasUnknownHistory(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/plain\n\ngo 1.25.0\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pkg", "a.go"), []byte("package pkg\n\nfunc F() {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pkg", "a_test.go"), []byte("package pkg\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {}\n"), 0o644))

	res, err := analyze.Run(analyze.Options{Path: dir})
	require.NoError(t, err)
	rep := res.Report
	require.NoError(t, model.ValidateReport(*rep))
	assert.Equal(t, "none", rep.Repo.VCS)
	assert.Equal(t, "", rep.Repo.Commit)

	byAxis := make(map[string]model.AxisSummary)
	for _, a := range rep.Axes {
		byAxis[a.Axis] = a
	}
	frag := byAxis[model.AxisFragility]
	assert.Equal(t, model.AxisStatusUnknown, frag.Status)
	assert.Equal(t, 0.0, frag.Coverage)
	assert.Equal(t, 0, frag.MeasuredUnits)
	assert.Nil(t, frag.Density)
	for _, u := range rep.Unknowns {
		assert.Equal(t, model.AxisFragility, u.Axis)
		assert.NotEmpty(t, u.Reason)
	}
	// Other axes still measured from source alone.
	assert.Equal(t, model.AxisStatusMeasured, byAxis[model.AxisComprehension].Status)
	assert.Equal(t, model.AxisStatusMeasured, byAxis[model.AxisCorrectness].Status)

	j1, err := model.CanonicalJSON(*rep)
	require.NoError(t, err)
	res2, err := analyze.Run(analyze.Options{Path: dir})
	require.NoError(t, err)
	j2, err := model.CanonicalJSON(*res2.Report)
	require.NoError(t, err)
	assert.Equal(t, string(j1), string(j2))
}

func TestFirstParentVersusFullHistory(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/m\n\ngo 1.25.0\n")
	r.Write("main.go", "package main\n\nfunc main() {}\n")
	r.Commit("feat: base")
	r.Git("checkout", "-q", "-b", "side")
	r.Write("side.go", "package main\n\nfunc side() {}\n")
	r.Commit("fix: side work")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")

	fixWithoutTest := func(full bool) float64 {
		res, err := analyze.Run(analyze.Options{Path: r.Dir, FullHistory: full})
		require.NoError(t, err)
		for _, o := range res.Report.Observations {
			if o.SignalID == "fragility.file.fix_without_test" && o.UnitID == "file:side.go" {
				require.NotNil(t, o.RawValue)
				return *o.RawValue
			}
		}
		t.Fatalf("no fix_without_test observation for side.go (full=%v)", full)
		return -1
	}
	assert.Equal(t, 0.0, fixWithoutTest(false), "first-parent window sees only the merge commit, which is not a fix")
	assert.Equal(t, 1.0, fixWithoutTest(true), "full history sees the side branch fix commit")
}

func TestRunErrors(t *testing.T) {
	r := writeFixtureRepo(t)
	_, err := analyze.Run(analyze.Options{Path: r.Dir, Rev: "no-such-rev"})
	assert.Error(t, err)
	_, err = analyze.Run(analyze.Options{Path: r.Dir, Axes: []string{"not_an_axis"}})
	assert.Error(t, err)
	_, err = analyze.Run(analyze.Options{Path: filepath.Join(r.Dir, "does-not-exist")})
	assert.Error(t, err)
	_, err = analyze.Run(analyze.Options{Path: filepath.Join(r.Dir, "README.md")})
	assert.Error(t, err)
}
