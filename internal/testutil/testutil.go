// Package testutil provides synthetic git repository helpers for tests. It is
// only imported by test files; it uses the git CLI with no network access.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Repo is a temporary git repository.
type Repo struct {
	T   *testing.T
	Dir string
}

// NewGitRepo creates a temporary git repository on branch main with local
// identity and signing disabled so tests do not depend on host git config.
func NewGitRepo(t *testing.T) *Repo {
	t.Helper()
	dir := t.TempDir()
	r := &Repo{T: t, Dir: dir}
	r.Git("init", "-q", "-b", "main")
	r.Git("config", "user.name", "Debt Tester")
	r.Git("config", "user.email", "debt-tester@example.com")
	r.Git("config", "commit.gpgsign", "false")
	r.Git("config", "tag.gpgsign", "false")
	return r
}

// Git runs a git command in the repo and returns trimmed stdout.
func (r *Repo) Git(args ...string) string {
	r.T.Helper()
	full := append([]string{"-C", r.Dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	require.NoErrorf(r.T, err, "git %s failed: %s", strings.Join(args, " "), string(out))
	return strings.TrimSpace(string(out))
}

// Write writes a file relative to the repo root.
func (r *Repo) Write(path, content string) {
	r.T.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	require.NoError(r.T, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(r.T, os.WriteFile(full, []byte(content), 0o644))
}

// WriteBytes writes raw bytes relative to the repo root.
func (r *Repo) WriteBytes(path string, content []byte) {
	r.T.Helper()
	full := filepath.Join(r.Dir, filepath.FromSlash(path))
	require.NoError(r.T, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(r.T, os.WriteFile(full, content, 0o644))
}

// Commit stages all changes and commits with msg, returning the commit SHA.
func (r *Repo) Commit(msg string) string {
	r.T.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// CommitPaths stages only the given paths and commits.
func (r *Repo) CommitPaths(msg string, paths ...string) string {
	r.T.Helper()
	args := append([]string{"add", "--"}, paths...)
	r.Git(args...)
	r.Git("commit", "-q", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// Head returns the current HEAD commit SHA.
func (r *Repo) Head() string {
	r.T.Helper()
	return r.Git("rev-parse", "HEAD")
}
