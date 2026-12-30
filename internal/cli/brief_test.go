package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/report"
)

func TestBriefCommandJSONSchemaBoundedAndDeterministic(t *testing.T) {
	r, rev1, _ := cliFixture(t)

	out1, errOut, code := run(t, "brief", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Empty(t, errOut)
	out2, errOut, code := run(t, "brief", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, out1, out2, "repeated brief JSON must be byte-identical")

	var doc report.BriefDocument
	require.NoError(t, json.Unmarshal([]byte(out1), &doc))
	assert.Equal(t, report.BriefSchemaVersion, doc.SchemaVersion)
	assert.Equal(t, model.ToolVersion, doc.ToolVersion)
	assert.NotEmpty(t, doc.ConfigHash)
	assert.Equal(t, "git", doc.Repo.VCS)
	assert.Equal(t, "HEAD", doc.Repo.Rev)
	assert.Equal(t, r.Head(), doc.Repo.Commit)
	assert.Greater(t, doc.Repo.Files, 0)
	assert.Greater(t, doc.Repo.GoFiles, 0)
	assert.Greater(t, doc.Repo.TestGoFiles, 0)
	require.Len(t, doc.Axes, len(model.Axes))
	for _, a := range doc.Axes {
		assert.NotEmpty(t, a.Axis)
		assert.NotEmpty(t, a.Status)
		if a.Status == model.AxisStatusMeasured {
			assert.NotNil(t, a.Density, "axis %s", a.Axis)
			assert.NotNil(t, a.Confidence, "axis %s", a.Axis)
		}
	}
	assert.LessOrEqual(t, len(doc.Targets), report.DefaultBriefTop)
	for i := 1; i < len(doc.Targets); i++ {
		assert.GreaterOrEqual(t, doc.Targets[i-1].Priority, doc.Targets[i].Priority)
	}
	for _, tg := range doc.Targets {
		assert.NotEmpty(t, tg.UnitID)
		assert.NotEmpty(t, tg.UnitKind)
		assert.NotEmpty(t, tg.Axis)
		assert.NotEmpty(t, tg.Signals)
		assert.LessOrEqual(t, len(tg.Evidence), report.MaxBriefEvidence)
		for _, ev := range tg.Evidence {
			assert.LessOrEqual(t, len([]rune(ev)), report.MaxBriefEvidenceChars)
		}
	}
	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(out1), &raw))
	assert.NotContains(t, raw, "units")
	assert.NotContains(t, raw, "observations")
	assert.NotContains(t, out1, "timestamp")
	assert.Less(t, len(out1), 8192)

	txt1, errOut, code := run(t, "brief", r.Dir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	txt2, errOut, code := run(t, "brief", r.Dir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, txt1, txt2, "repeated brief text must be byte-identical")
	assert.Contains(t, txt1, "debt brief (debt.brief/v1)")
	assert.Contains(t, txt1, "interpretation:")
	assert.Contains(t, txt1, "not a scalar fitness")
	assert.Contains(t, txt1, "comprehension")
	assert.Less(t, len(txt1), 8192)

	// --rev scans the explicit older revision.
	revOut, errOut, code := run(t, "brief", r.Dir, "--rev", rev1, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var revDoc report.BriefDocument
	require.NoError(t, json.Unmarshal([]byte(revOut), &revDoc))
	assert.Equal(t, rev1, revDoc.Repo.Commit)
	assert.NotEqual(t, doc.Repo.Commit, revDoc.Repo.Commit)
}

func TestBriefAxisFilterTopCapAndValidation(t *testing.T) {
	r, _, _ := cliFixture(t)

	out, errOut, code := run(t, "brief", r.Dir, "--format", "json", "--axis", "comprehension")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var filtered report.BriefDocument
	require.NoError(t, json.Unmarshal([]byte(out), &filtered))
	require.Len(t, filtered.Axes, 1)
	assert.Equal(t, model.AxisComprehension, filtered.Axes[0].Axis)
	require.NotEmpty(t, filtered.Targets)
	for _, tg := range filtered.Targets {
		assert.Equal(t, model.AxisComprehension, tg.Axis)
	}

	out, errOut, code = run(t, "brief", r.Dir, "--format", "json", "--top", "2")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var capped report.BriefDocument
	require.NoError(t, json.Unmarshal([]byte(out), &capped))
	assert.LessOrEqual(t, len(capped.Targets), 2)
	for i := 1; i < len(capped.Targets); i++ {
		assert.GreaterOrEqual(t, capped.Targets[i-1].Priority, capped.Targets[i].Priority)
	}

	for _, args := range [][]string{
		{"brief", r.Dir, "--top", "0"},
		{"brief", r.Dir, "--top", "-1"},
	} {
		stdout, stderr, code := run(t, args...)
		assert.NotEqual(t, 0, code)
		assert.Contains(t, stderr, "--top must be positive")
		assert.Empty(t, stdout)
	}
	stdout, stderr, code := run(t, "brief", r.Dir, "--top", "51")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "--top must be at most")
	assert.Empty(t, stdout)

	stdout, stderr, code = run(t, "brief", r.Dir, "--format", "xml")
	assert.NotEqual(t, 0, code)
	assert.Contains(t, stderr, "unsupported format")
	assert.Empty(t, stdout)
}

func TestBriefPlainDirectoryUnknownAndDeterministic(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))

	out1, errOut, code := run(t, "brief", dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	out2, errOut, code := run(t, "brief", dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, out1, out2)

	var doc report.BriefDocument
	require.NoError(t, json.Unmarshal([]byte(out1), &doc))
	assert.Equal(t, "none", doc.Repo.VCS)
	assert.Empty(t, doc.Repo.Rev)
	assert.Empty(t, doc.Repo.Commit)
	assert.Equal(t, 1, doc.Repo.GoFiles)
	require.Len(t, doc.Axes, len(model.Axes))
	unknown := 0
	for _, a := range doc.Axes {
		if a.Status != model.AxisStatusUnknown {
			continue
		}
		unknown++
		assert.Zero(t, a.Coverage)
		assert.Nil(t, a.Confidence)
		assert.Nil(t, a.Density)
		assert.Nil(t, a.Mass)
		assert.Nil(t, a.Systemic)
	}
	assert.Greater(t, unknown, 0, "plain directory must keep history axes unknown")

	txt, errOut, code := run(t, "brief", dir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Contains(t, txt, "vcs=none")
	assert.Contains(t, txt, "unknown")
	assert.Contains(t, txt, "interpretation:")
}

func TestBriefSyntheticSnapshotsAreBounded(t *testing.T) {
	root := filepath.Join("..", "..", "harness", "examples", "utility", "trial-001", "snapshots")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skipf("synthetic snapshots not present: %v", err)
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		src := filepath.Join(root, entry.Name())
		dst := filepath.Join(t.TempDir(), entry.Name())
		copyTestDir(t, src, dst)
		out1, errOut, code := run(t, "brief", dst, "--format", "json")
		require.Equal(t, 0, code, "%s stderr: %s", entry.Name(), errOut)
		out2, errOut, code := run(t, "brief", dst, "--format", "json")
		require.Equal(t, 0, code, "%s stderr: %s", entry.Name(), errOut)
		assert.Equal(t, out1, out2, "%s brief JSON must be deterministic", entry.Name())
		assert.Less(t, len(out1), 8192, "%s brief JSON must stay under 8KB", entry.Name())
		assert.NotContains(t, out1, `"units"`)
		assert.NotContains(t, out1, `"observations"`)
		var doc report.BriefDocument
		require.NoError(t, json.Unmarshal([]byte(out1), &doc), entry.Name())
		assert.Equal(t, "none", doc.Repo.VCS, entry.Name())
		assert.LessOrEqual(t, len(doc.Targets), report.DefaultBriefTop, entry.Name())
		for i := 1; i < len(doc.Targets); i++ {
			assert.GreaterOrEqual(t, doc.Targets[i-1].Priority, doc.Targets[i].Priority, entry.Name())
		}
		txt, errOut, code := run(t, "brief", dst)
		require.Equal(t, 0, code, "%s stderr: %s", entry.Name(), errOut)
		assert.Less(t, len(txt), 8192, "%s brief text must stay under 8KB", entry.Name())
		assert.True(t, strings.Contains(txt, "interpretation:"), entry.Name())
		checked++
	}
	assert.Greater(t, checked, 0)
}

func copyTestDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	require.NoError(t, err)
}
