package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/baseline"
	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/testutil"
)

func baselineFixture(t *testing.T) *testutil.Repo {
	t.Helper()
	r := testutil.NewGitRepo(t)
	r.Write("go.mod", "module example.com/base\n\ngo 1.25.0\n")
	r.Write("main.go", `package main

func main() {}
`)
	r.Write("main_test.go", `package main

import "testing"

func TestMain(t *testing.T) {}
`)
	r.Commit("feat: base")
	return r
}

func TestBaselineCreateCheckPassAndRegressionFailure(t *testing.T) {
	r := baselineFixture(t)
	file := filepath.Join(t.TempDir(), "baseline.json")

	out, errOut, code := run(t, "baseline", "create", r.Dir, "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, out, "wrote")

	var b baseline.Baseline
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &b))
	assert.Equal(t, baseline.SchemaVersion, b.SchemaVersion)
	assert.Equal(t, model.ToolVersion, b.ToolVersion)
	assert.Equal(t, r.Head(), b.RepoCommit)
	assert.Len(t, b.Axes, 8)
	assert.Greater(t, b.Units, 0)

	// Creating again produces byte-identical baseline JSON.
	file2 := filepath.Join(t.TempDir(), "baseline2.json")
	_, errOut, code = run(t, "baseline", "create", r.Dir, "--file", file2)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	data2, err := os.ReadFile(file2)
	require.NoError(t, err)
	assert.Equal(t, string(data), string(data2))

	// Check passes on the unchanged revision and is deterministic.
	checkOut, errOut, code := run(t, "baseline", "check", r.Dir, "--file", file, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	checkOut2, errOut, code := run(t, "baseline", "check", r.Dir, "--file", file, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, checkOut, checkOut2)
	var doc baseline.CheckDocument
	require.NoError(t, json.Unmarshal([]byte(checkOut), &doc))
	assert.Equal(t, baseline.CheckSchemaVersion, doc.SchemaVersion)
	assert.True(t, doc.Passed)
	assert.Empty(t, doc.Regressions)

	// Text rendering works too.
	textOut, errOut, code := run(t, "baseline", "check", r.Dir, "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, textOut, "result: PASS")

	// Introduce clearly worse debt: complex nested function, panic, ignored
	// error, legacy marker, no test file.
	r.Write("internal/bad/bad.go", `package bad

// TODO: legacy shim.
func Bad(flag bool) int {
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
	_ = doThing()
	if total < 0 {
		panic("bad")
	}
	return total
}

func doThing() int { return 1 }
`)
	r.Commit("feat: add bad code")

	regOut, errOut, code := run(t, "baseline", "check", r.Dir, "--file", file, "--format", "json")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, errOut, "baseline check failed")
	var regDoc baseline.CheckDocument
	require.NoError(t, json.Unmarshal([]byte(regOut), &regDoc))
	assert.False(t, regDoc.Passed)
	require.NotEmpty(t, regDoc.Regressions)
	regressed := map[string]bool{}
	for _, f := range regDoc.Regressions {
		regressed[f.Axis] = true
	}
	assert.True(t, regressed[model.AxisPerformance], "expected performance regression: %+v", regDoc.Regressions)

	// A generous tolerance accepts the same change.
	_, errOut, code = run(t, "baseline", "check", r.Dir, "--file", file, "--tolerance", "1.0")
	require.Equal(t, 0, code, "stderr: %s", errOut)
}

func TestBaselineUnknownCoverageCLI(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))
	file := filepath.Join(t.TempDir(), "baseline.json")

	_, errOut, code := run(t, "baseline", "create", dir, "--file", file)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	checkOut, errOut, code := run(t, "baseline", "check", dir, "--file", file, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var doc baseline.CheckDocument
	require.NoError(t, json.Unmarshal([]byte(checkOut), &doc))
	assert.True(t, doc.Passed)
	assert.NotEmpty(t, doc.Unknowns, "non-git directory must report history axes as unknown")
	for _, a := range doc.Axes {
		if a.Axis == model.AxisFragility {
			assert.Equal(t, baseline.ResultUnknown, a.Result)
		}
	}
}

func TestBaselineErrors(t *testing.T) {
	r := baselineFixture(t)
	missing := filepath.Join(t.TempDir(), "missing.json")
	stdout, stderr, code := run(t, "baseline", "check", r.Dir, "--file", missing)
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "no such file")
	assert.Empty(t, stdout)

	_, stderr, code = run(t, "baseline", "check", r.Dir, "--file", missing, "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")

	_, stderr, code = run(t, "baseline", "create", r.Dir, "--file", filepath.Join(t.TempDir(), "b.json"), "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")
}
