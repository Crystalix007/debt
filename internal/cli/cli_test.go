package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"debt/internal/cli"
	"debt/internal/model"
	"debt/internal/report"
	"debt/internal/score"
	"debt/internal/signals"
	"debt/internal/testutil"
)

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := cli.Execute(args, &out, &errBuf)
	return out.String(), errBuf.String(), code
}

func cliFixture(t *testing.T) (*testutil.Repo, string, string) {
	t.Helper()
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/cli\n\ngo 1.25.0\n")
	r.Write("internal/svc/svc.go", `package svc

import "time"

// TODO: legacy shim.
func Handler(x int, debug bool) int {
	total := 0
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if debug {
				total += i + j
			}
		}
	}
	time.Sleep(time.Millisecond)
	return total
}
`)
	r.Write("internal/svc/svc_test.go", `package svc

import "testing"

func TestHandler(t *testing.T) {
	if Handler(1, false) != 0 {
		t.Fatal("bad")
	}
}
`)
	r.Write("README.md", "# cli fixture\n")
	rev1 := r.Commit("feat: initial")

	r.Write("internal/svc/svc.go", `package svc

import "time"

// TODO: legacy shim.
func Handler(x int, debug bool) int {
	total := 0
	for i := 0; i < x; i++ {
		for j := 0; j < x; j++ {
			if debug {
				total += i + j
			}
		}
	}
	time.Sleep(time.Millisecond)
	return total
}

func Extra(y int) int {
	if y > 0 {
		return y
	}
	return -y
}
`)
	r.Commit("fix: add extra helper without test")
	rev2 := r.Head()

	// Phantom ref commit not reachable from main.
	r.Git("checkout", "-q", "-b", "phantom")
	r.Write("phantom.go", "package phantom\n\nfunc Phantom() {}\n")
	phantom := r.Commit("feat: phantom")
	r.Git("update-ref", "refs/jj/keep/phantom", phantom)
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-D", "phantom")
	return r, rev1, rev2
}

func TestScanJSONDeterministicAndAllAxes(t *testing.T) {
	r, _, _ := cliFixture(t)
	// Dirty the worktree: scan must read the committed tree, not dirty files.
	r.Write("dirty.go", "package dirty\n\nfunc Dirty() {}\n")
	r.Write("internal/svc/svc.go", "package svc\n\nfunc Broken( {\n")

	out1, err1, code := run(t, "scan", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", err1)
	assert.Empty(t, err1)
	out2, err2, code := run(t, "scan", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", err2)
	assert.Empty(t, err2)
	assert.Equal(t, out1, out2, "two scans must produce byte-identical JSON")

	var rep model.Report
	require.NoError(t, json.Unmarshal([]byte(out1), &rep))
	require.NoError(t, model.ValidateReport(rep))
	assert.Equal(t, model.SchemaVersion, rep.SchemaVersion)
	assert.Equal(t, "git", rep.Repo.VCS)
	assert.Equal(t, r.Head(), rep.Repo.Commit)
	require.Len(t, rep.Axes, 8)
	for _, a := range rep.Axes {
		assert.Equal(t, model.AxisStatusMeasured, a.Status, "axis %s", a.Axis)
		assert.Greater(t, a.Coverage, 0.0, "axis %s", a.Axis)
	}
	assert.Nil(t, rep.Composite)
	for _, u := range rep.Units {
		assert.NotContains(t, u.Path, "phantom.go")
		assert.NotContains(t, u.Path, "dirty.go")
	}
	// --rev scans the older explicit revision.
	outRev, errRev, code := run(t, "scan", r.Dir, "--rev", revOf(t, r, 1), "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errRev)
	var repOld model.Report
	require.NoError(t, json.Unmarshal([]byte(outRev), &repOld))
	assert.NotEqual(t, rep.Repo.Commit, repOld.Repo.Commit)
	for _, u := range repOld.Units {
		assert.NotContains(t, u.ID, "Extra")
	}
}

func revOf(t *testing.T, r *testutil.Repo, _ int) string {
	t.Helper()
	// rev1 is the first commit on main.
	return r.Git("rev-list", "--max-parents=0", "HEAD")
}

func TestScanFormatsAxisCompositeAndLLM(t *testing.T) {
	r, _, _ := cliFixture(t)

	txt, errOut, code := run(t, "scan", r.Dir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, txt, "debt report (debt.report/v1)")
	assert.Contains(t, txt, "comprehension")

	md, errOut, code := run(t, "scan", r.Dir, "--format", "md")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, md, "# debt report")

	out, errOut, code := run(t, "scan", r.Dir, "--format", "json", "--axis", "comprehension,coupling")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var filtered model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &filtered))
	require.Len(t, filtered.Axes, 2)
	assert.Equal(t, model.AxisComprehension, filtered.Axes[0].Axis)
	assert.Equal(t, model.AxisCoupling, filtered.Axes[1].Axis)
	for _, o := range filtered.Observations {
		assert.Contains(t, []string{model.AxisComprehension, model.AxisCoupling}, o.Axis)
	}

	out, errOut, code = run(t, "scan", r.Dir, "--format", "json", "--composite")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var comp model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &comp))
	require.NotNil(t, comp.Composite)
	assert.Equal(t, model.CompositeVersion, comp.Composite.Version)

	out, errOut, code = run(t, "scan", r.Dir, "--format", "json", "--llm")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, errOut, "LLM layer is not implemented in this slice")
	var llmRep model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &llmRep))
	require.NotNil(t, llmRep.LLM)
	assert.True(t, llmRep.LLM.Enabled)
	assert.False(t, llmRep.LLM.Available)

	// Error paths: nonzero exit, error on stderr, nothing on stdout.
	stdout, stderr, code := run(t, "scan", r.Dir, "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "scan", r.Dir, "--axis", "bogus")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unknown axis")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "scan", filepath.Join(r.Dir, "missing"))
	assert.NotEqual(t, 0, code)
	assert.NotEmpty(t, stderr)
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "scan", r.Dir, "--rev", "no-such-rev")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "cannot resolve revision")
	assert.Empty(t, stdout)
}

func TestExplainCommand(t *testing.T) {
	r, _, _ := cliFixture(t)
	out, errOut, code := run(t, "scan", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var rep model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &rep))
	var fnUnit model.Unit
	for _, u := range rep.Units {
		if u.Kind == model.UnitFunction && u.Name == "Handler" {
			fnUnit = u
		}
	}
	require.NotEmpty(t, fnUnit.ID)

	// --unit JSON explain.
	out, errOut, code = run(t, "explain", r.Dir, "--unit", "repo", "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var exp score.Explanation
	require.NoError(t, json.Unmarshal([]byte(out), &exp))
	assert.Equal(t, score.ExplainSchemaVersion, exp.SchemaVersion)
	assert.Equal(t, "repo", exp.Unit.ID)
	assert.NotEmpty(t, exp.Observations)

	// --file PATH:LINE resolves to the enclosing function.
	line := fnUnit.StartLine + 1
	out, errOut, code = run(t, "explain", r.Dir, "--file", fmt.Sprintf("%s:%d", fnUnit.Path, line), "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var fnExp score.Explanation
	require.NoError(t, json.Unmarshal([]byte(out), &fnExp))
	assert.Equal(t, fnUnit.ID, fnExp.Unit.ID)
	assert.NotEmpty(t, fnExp.Axes)
	assert.NotEmpty(t, fnExp.Observations)
	for _, o := range fnExp.Observations {
		assert.NotEmpty(t, o.Normalization)
	}

	// --file without line resolves the file unit; text and md render.
	out, errOut, code = run(t, "explain", r.Dir, "--file", fnUnit.Path)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "unit: file:"+fnUnit.Path)
	out, errOut, code = run(t, "explain", r.Dir, "--unit", fnUnit.ID, "--format", "md")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "# Unit `"+fnUnit.ID+"`")

	// Argument errors.
	stdout, stderr, code := run(t, "explain", r.Dir)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "exactly one of --unit or --file")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "explain", r.Dir, "--unit", "repo", "--file", fnUnit.Path)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "exactly one of --unit or --file")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "explain", r.Dir, "--unit", "function:nope")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "not found")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "explain", r.Dir, "--file", "missing.go")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "no unit found")
	assert.Empty(t, stdout)
}

func TestDiffCommand(t *testing.T) {
	r, rev1, rev2 := cliFixture(t)
	out, errOut, code := run(t, "diff", r.Dir, rev1, rev2, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var diff model.DiffReport
	require.NoError(t, json.Unmarshal([]byte(out), &diff))
	assert.Equal(t, model.DiffSchemaVersion, diff.SchemaVersion)
	assert.Equal(t, rev1, diff.Base.Commit)
	assert.Equal(t, rev2, diff.Head.Commit)
	assert.Len(t, diff.Axes, 8)
	assert.NotEmpty(t, diff.UnitsAdded)
	added := strings.Join(diff.UnitsAdded, ",")
	assert.Contains(t, added, "Extra")

	// Two args: first is a directory, REV_B defaults to HEAD.
	out, errOut, code = run(t, "diff", r.Dir, rev1, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var diff2 model.DiffReport
	require.NoError(t, json.Unmarshal([]byte(out), &diff2))
	assert.Equal(t, r.Head(), diff2.Head.Commit)
	assert.Equal(t, rev2, diff2.Head.Commit)

	// Text and Markdown renderings.
	out, _, code = run(t, "diff", r.Dir, rev1, rev2)
	require.Equal(t, 0, code)
	assert.Contains(t, out, "debt diff")
	out, _, code = run(t, "diff", r.Dir, rev1, rev2, "--format", "md")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "# debt diff")

	// Errors.
	stdout, stderr, code := run(t, "diff", r.Dir, "missing-rev", rev2)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "cannot resolve revision")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "diff", r.Dir)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "diff requires REV_A")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "diff", r.Dir, "--format", "json")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "diff requires REV_A")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "diff")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "accepts between 1 and 3 arg")
	assert.Empty(t, stdout)
}

func TestTargetsCommand(t *testing.T) {
	r, _, _ := cliFixture(t)
	out, errOut, code := run(t, "targets", r.Dir, "--format", "json", "--top", "2")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var doc report.TargetsDocument
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.Equal(t, report.TargetsSchemaVersion, doc.SchemaVersion)
	assert.Equal(t, 2, doc.Top)
	assert.Len(t, doc.Axes, 8)
	perAxis := make(map[string]int)
	for _, tg := range doc.Targets {
		perAxis[tg.Axis]++
	}
	for axis, n := range perAxis {
		assert.LessOrEqual(t, n, 2, "axis %s exceeded --top", axis)
	}
	for i := 1; i < len(doc.Targets); i++ {
		a, b := doc.Targets[i-1], doc.Targets[i]
		if a.Axis == b.Axis {
			assert.GreaterOrEqual(t, a.Priority, b.Priority)
		}
	}

	out, errOut, code = run(t, "targets", r.Dir, "--format", "json", "--axis", "performance")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var perf report.TargetsDocument
	require.NoError(t, json.Unmarshal([]byte(out), &perf))
	assert.Equal(t, []string{model.AxisPerformance}, perf.Axes)
	for _, tg := range perf.Targets {
		assert.Equal(t, model.AxisPerformance, tg.Axis)
	}

	out, _, code = run(t, "targets", r.Dir)
	require.Equal(t, 0, code)
	assert.Contains(t, out, "debt targets")

	stdout, stderr, code := run(t, "targets", r.Dir, "--top", "0")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "--top must be positive")
	assert.Empty(t, stdout)
}

func TestReportCommand(t *testing.T) {
	r, _, _ := cliFixture(t)
	out, errOut, code := run(t, "report", r.Dir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "# debt report")
	assert.NotContains(t, out, "## Composite")

	out, errOut, code = run(t, "report", r.Dir, "--format", "json", "--composite")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var rep model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &rep))
	require.NotNil(t, rep.Composite)
	assert.Equal(t, model.SchemaVersion, rep.SchemaVersion)

	out, _, code = run(t, "report", r.Dir, "--format", "text")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "debt report (debt.report/v1)")
}

func TestConfigCommands(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".debt.toml")

	out, errOut, code := run(t, "config", "init", "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "wrote")

	out, errOut, code = run(t, "config", "validate", "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "ok")
	assert.Contains(t, out, "config_hash: sha256:")

	out, errOut, code = run(t, "config", "show", "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var shown struct {
		Source     string `json:"source"`
		ConfigHash string `json:"config_hash"`
		Config     struct {
			Scan struct {
				Rev           string   `json:"Rev"`
				Exclude       []string `json:"Exclude"`
				HistoryWindow int      `json:"HistoryWindow"`
			} `json:"Scan"`
		} `json:"config"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &shown))
	assert.Equal(t, file, shown.Source)
	assert.True(t, strings.HasPrefix(shown.ConfigHash, "sha256:"))
	assert.Equal(t, "HEAD", shown.Config.Scan.Rev)

	// init refuses to overwrite without --force.
	stdout, stderr, code := run(t, "config", "init", "--file", file)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "already exists")
	assert.Empty(t, stdout)

	_, errOut, code = run(t, "config", "init", "--file", file, "--force")
	require.Equal(t, 0, code, "stderr: %s", errOut)

	// validate missing file fails.
	stdout, stderr, code = run(t, "config", "validate", "--file", filepath.Join(dir, "missing.toml"))
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "not found")
	assert.Empty(t, stdout)

	// show without a file shows defaults.
	out, errOut, code = run(t, "config", "show", "--file", filepath.Join(dir, "missing.toml"))
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, `"source": "defaults"`)
}

func TestMetricsAndVersionCommands(t *testing.T) {
	out, errOut, code := run(t, "metrics", "list", "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var defs []signals.SignalDef
	require.NoError(t, json.Unmarshal([]byte(out), &defs))
	assert.GreaterOrEqual(t, len(defs), 16)
	axes := make(map[string]bool)
	for _, d := range defs {
		axes[d.Axis] = true
		assert.NotEmpty(t, d.Normalization)
	}
	assert.Len(t, axes, 8)

	out, _, code = run(t, "metrics", "list")
	require.Equal(t, 0, code)
	assert.Contains(t, out, "comprehension.function.cyclomatic")

	out, errOut, code = run(t, "version")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, model.ToolVersion)
	assert.Contains(t, out, model.SchemaVersion)

	out, errOut, code = run(t, "version", "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var v map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &v))
	assert.Equal(t, model.ToolVersion, v["tool_version"])
	assert.Equal(t, model.SchemaVersion, v["schema_version"])

	stdout, stderr, code := run(t, "metrics", "list", "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")
	assert.Empty(t, stdout)
}
