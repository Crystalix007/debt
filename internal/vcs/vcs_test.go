package vcs_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/testutil"
	"github.com/Crystalix007/debt/internal/vcs"
)

func TestOpenAndResolveRev(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("a.go", "package a\n")
	sha1 := r.Commit("feat: first")
	r.Write("a.go", "package a\n\nfunc F() {}\n")
	sha2 := r.Commit("fix: second")

	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)
	got, err := repo.ResolveRev("HEAD")
	require.NoError(t, err)
	assert.Equal(t, sha2, got)
	got, err = repo.ResolveRev(sha1)
	require.NoError(t, err)
	assert.Equal(t, sha1, got)
	got, err = repo.ResolveRev("main")
	require.NoError(t, err)
	assert.Equal(t, sha2, got)

	_, err = repo.ResolveRev("does-not-exist")
	assert.Error(t, err)
	_, err = repo.ResolveRev("--all")
	assert.Error(t, err)
	assert.Error(t, vcs.ValidateRev("-n1"))
	assert.Error(t, vcs.ValidateRev(""))

	meta, err := repo.CommitMeta("HEAD")
	require.NoError(t, err)
	assert.Equal(t, sha2, meta.SHA)
	assert.Equal(t, "fix: second", meta.Subject)
	assert.Equal(t, "Debt Tester", meta.AuthorName)
	assert.Equal(t, []string{sha1}, meta.Parents)
}

func TestShowFileAtExplicitRevision(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("a.go", "package a\n\nconst V = 1\n")
	sha1 := r.Commit("feat: v1")
	r.Write("a.go", "package a\n\nconst V = 2\n")
	r.Commit("feat: v2")
	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)
	data, err := repo.ShowFile(sha1, "a.go")
	require.NoError(t, err)
	assert.Contains(t, string(data), "const V = 1")
	data, err = repo.ShowFile("HEAD", "a.go")
	require.NoError(t, err)
	assert.Contains(t, string(data), "const V = 2")
	_, err = repo.ShowFile("HEAD", "missing.go")
	assert.Error(t, err)
	_, err = repo.ShowFile("HEAD", "../escape.go")
	assert.Error(t, err)
	_, err = repo.ShowFile("HEAD", "/abs.go")
	assert.Error(t, err)
}

func TestOpenNonGitDir(t *testing.T) {
	dir := t.TempDir()
	_, err := vcs.Open(dir)
	assert.True(t, errors.Is(err, vcs.ErrNotGit))
}

func TestSnapshotReadsCommittedTreeNotDirtyWorktree(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("a.go", "package a\n\nconst V = 1\n")
	sha := r.Commit("feat: committed")
	// Dirty the worktree; snapshot must still read the committed blob.
	r.Write("a.go", "package a\n\nconst V = 999\n")
	r.Write("untracked.go", "package a\n")

	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)
	snap, err := repo.Snapshot("HEAD", nil, vcs.DefaultMaxRead, 1<<20)
	require.NoError(t, err)
	assert.Equal(t, "git", snap.VCS)
	assert.Equal(t, sha, snap.Commit)
	require.Len(t, snap.Files, 1)
	assert.Equal(t, "a.go", snap.Files[0].Path)
	assert.Contains(t, string(snap.Files[0].Data), "const V = 1")
	assert.NotContains(t, string(snap.Files[0].Data), "999")
}

func TestChangedFilesRenameDetection(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("old.go", "package a\n\nfunc Stable() int { return 42 }\n")
	sha1 := r.Commit("feat: add old")
	r.Git("mv", "old.go", "new.go")
	sha2 := r.Commit("refactor: rename")
	r.Write("new.go", "package a\n\nfunc Stable() int { return 43 }\n")
	sha3 := r.Commit("fix: change")

	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)
	changes, err := repo.ChangedFiles(sha1, sha2)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "R", changes[0].Status)
	assert.Equal(t, "old.go", changes[0].OldPath)
	assert.Equal(t, "new.go", changes[0].Path)
	assert.Greater(t, changes[0].Score, 0)

	changes, err = repo.ChangedFiles(sha2, sha3)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "M", changes[0].Status)
	assert.Equal(t, "new.go", changes[0].Path)
}

func TestHistoryFirstParentAndPhantomRefsExcluded(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("main.go", "package main\n\nfunc main() {}\n")
	base := r.Commit("feat: base")
	r.Write("main.go", "package main\n\nfunc main() { println(1) }\n")
	main2 := r.Commit("fix: main change")

	// Side branch merged with --no-ff.
	r.Git("checkout", "-q", "-b", "side")
	r.Write("side.go", "package main\n\nfunc side() {}\n")
	sideCommit := r.Commit("feat: side work")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	mergeCommit := r.Head()

	// Phantom jj-keep-like ref carrying a commit not reachable from main.
	r.Git("checkout", "-q", "-b", "phantom")
	r.Write("phantom.go", "package main\n\nfunc phantom() {}\n")
	phantomCommit := r.Commit("feat: phantom jj work")
	r.Git("update-ref", "refs/jj/keep/phantom", phantomCommit)
	r.Git("checkout", "-q", "main")
	r.Git("branch", "-D", "phantom")

	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)

	// Snapshot at HEAD must not contain phantom.go or side.go (side was merged,
	// so side.go is reachable at HEAD; phantom.go is not).
	snap, err := repo.Snapshot("HEAD", nil, vcs.DefaultMaxRead, 1<<20)
	require.NoError(t, err)
	paths := make([]string, 0, len(snap.Files))
	for _, f := range snap.Files {
		paths = append(paths, f.Path)
	}
	assert.Contains(t, paths, "main.go")
	assert.Contains(t, paths, "side.go")
	assert.NotContains(t, paths, "phantom.go")

	// Default history is first-parent: merge, main2, base; excludes side commit
	// and phantom commit.
	commits, err := repo.History("HEAD", 100, false)
	require.NoError(t, err)
	var shas []string
	for _, c := range commits {
		shas = append(shas, c.SHA)
	}
	assert.Equal(t, []string{mergeCommit, main2, base}, shas)
	assert.NotContains(t, shas, sideCommit)
	assert.NotContains(t, shas, phantomCommit)
	require.Len(t, commits[0].Parents, 2)
	assert.Equal(t, sideCommit, commits[0].Parents[1])

	// Full history includes all parents reachable from HEAD, still never phantom.
	commits, err = repo.History("HEAD", 100, true)
	require.NoError(t, err)
	shas = shas[:0]
	for _, c := range commits {
		shas = append(shas, c.SHA)
	}
	assert.Contains(t, shas, sideCommit)
	assert.Contains(t, shas, main2)
	assert.Contains(t, shas, base)
	assert.NotContains(t, shas, phantomCommit)

	// Explicit phantom rev is still resolvable when asked for by name.
	got, err := repo.ResolveRev("refs/jj/keep/phantom")
	require.NoError(t, err)
	assert.Equal(t, phantomCommit, got)
}

func TestSnapshotDetectsBinaryAndLargeFiles(t *testing.T) {
	r := testutil.NewGitRepo(t)
	r.Write("text.go", "package a\n")
	r.WriteBytes("blob.bin", []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01, 0x02})
	r.Write("big.txt", strings.Repeat("a", 4096))
	r.Commit("feat: add artifacts")

	repo, err := vcs.Open(r.Dir)
	require.NoError(t, err)
	snap, err := repo.Snapshot("HEAD", nil, 1024, 1024)
	require.NoError(t, err)
	byPath := make(map[string]vcs.File)
	for _, f := range snap.Files {
		byPath[f.Path] = f
	}
	assert.False(t, byPath["text.go"].Binary)
	assert.False(t, byPath["text.go"].Large)
	assert.True(t, byPath["blob.bin"].Binary)
	assert.False(t, byPath["blob.bin"].Large)
	assert.True(t, byPath["big.txt"].Large)
	assert.True(t, byPath["big.txt"].Truncated)
	assert.Nil(t, byPath["big.txt"].Data)
	assert.NotEmpty(t, byPath["big.txt"].Head)
	assert.Equal(t, int64(4096), byPath["big.txt"].Size)
}

func TestExcludedAndFSSnapshot(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "vendor", "dep"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "vendor", "dep", "dep.go"), []byte("package dep\n"), 0o644))

	snap, err := vcs.FSSnapshot(dir, []string{"vendor"}, vcs.DefaultMaxRead, 1<<20)
	require.NoError(t, err)
	assert.Equal(t, "none", snap.VCS)
	require.Len(t, snap.Files, 1)
	assert.Equal(t, "main.go", snap.Files[0].Path)
	assert.Equal(t, 1, snap.ExcludedFiles)
	assert.True(t, vcs.Excluded("vendor/x/y.go", []string{"vendor"}))
	assert.False(t, vcs.Excluded("internal/vendor.go", []string{"vendor"}))
}
