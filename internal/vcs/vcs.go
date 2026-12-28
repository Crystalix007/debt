// Package vcs is a git plumbing adapter for the debt analyzer. It reads via
// explicit git plumbing commands on explicit revisions, never uses --all, and
// never mutates a worktree or repository state.
package vcs

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrNotGit is returned when a directory is not inside a git repository.
var ErrNotGit = errors.New("not a git repository")

// DefaultMaxRead is the largest blob read in full. Larger blobs are treated as
// large artifacts: only their leading bytes are inspected for binary content.
const DefaultMaxRead int64 = 2 << 20 // 2 MiB

// headLimit is how many leading bytes are captured for binary detection.
const headLimit = 8000

// Repo is a handle to a git repository.
type Repo struct {
	Root   string // absolute worktree root
	GitDir string // absolute git dir
}

// TreeEntry is one blob in a git tree.
type TreeEntry struct {
	Path string
	Mode string
	OID  string
	Size int64
}

// Blob is content read from a git object.
type Blob struct {
	Size      int64
	Data      []byte // full content when Size <= maxRead
	Head      []byte // leading bytes (always populated up to headLimit)
	Truncated bool
}

// File is one snapshot file, from git or the filesystem.
type File struct {
	Path      string
	Size      int64
	OID       string
	Mode      string
	Data      []byte // nil when truncated
	Head      []byte
	Truncated bool
	Binary    bool // NUL byte or invalid UTF-8 in leading bytes
	Large     bool // size above the configured large-artifact threshold
}

// Change is one file change with rename/copy detection applied.
type Change struct {
	Status  string // A, M, D, R, C, T
	Score   int    // rename/copy similarity score (0-100), 0 when not applicable
	Path    string // new path (or only path)
	OldPath string // previous path for renames/copies
}

// Commit is commit metadata plus its changed files.
type Commit struct {
	SHA         string
	Parents     []string
	AuthorName  string
	AuthorEmail string
	AuthorDate  string // RFC3339 author date from git
	Subject     string
	Changes     []Change
}

// BlobCache caches blobs by (maxRead, OID) across snapshots. It is not safe for
// concurrent use.
type BlobCache struct {
	blobs map[string]Blob
}

// NewBlobCache returns an empty blob cache.
func NewBlobCache() *BlobCache {
	return &BlobCache{blobs: make(map[string]Blob)}
}

func blobCacheKey(maxRead int64, oid string) string {
	return strconv.FormatInt(maxRead, 10) + ":" + oid
}

func (c *BlobCache) get(maxRead int64, oid string) (Blob, bool) {
	if c == nil {
		return Blob{}, false
	}
	b, ok := c.blobs[blobCacheKey(maxRead, oid)]
	return b, ok
}

func (c *BlobCache) put(maxRead int64, oid string, b Blob) {
	if c == nil {
		return
	}
	c.blobs[blobCacheKey(maxRead, oid)] = b
}

// Snapshot is a deterministic view of a repository revision (or directory).
type Snapshot struct {
	VCS           string // "git" or "none"
	Root          string // absolute path; never emitted into reports
	Rev           string // requested rev (git only)
	Commit        string // resolved full commit SHA (git only)
	Files         []File
	ExcludedFiles int
	MaxRead       int64
}

// Open discovers the git repository containing dir.
func Open(dir string) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	root, err := runGit(abs, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, ErrNotGit
	}
	gitDir, err := runGit(abs, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, ErrNotGit
	}
	return &Repo{
		Root:   strings.TrimSpace(root),
		GitDir: strings.TrimSpace(gitDir),
	}, nil
}

// ValidateRev rejects revisions that could be interpreted as git options.
func ValidateRev(rev string) error {
	if rev == "" {
		return fmt.Errorf("empty revision")
	}
	if strings.HasPrefix(rev, "-") {
		return fmt.Errorf("invalid revision %q: must not start with '-'", rev)
	}
	if strings.ContainsAny(rev, " \t\r\n\x00") {
		return fmt.Errorf("invalid revision %q: contains whitespace or NUL", rev)
	}
	return nil
}

// ResolveRev resolves rev to a full commit SHA. It never resolves to a tree or
// blob and never consults other refs implicitly.
func (r *Repo) ResolveRev(rev string) (string, error) {
	if err := ValidateRev(rev); err != nil {
		return "", err
	}
	out, err := runGit(r.Root, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("cannot resolve revision %q: %w", rev, err)
	}
	sha := strings.TrimSpace(out)
	if len(sha) != 40 && len(sha) != 64 {
		return "", fmt.Errorf("unexpected commit id %q for revision %q", sha, rev)
	}
	return sha, nil
}

// ListTree lists all blobs at commit, sorted by path. Submodules are skipped.
func (r *Repo) ListTree(commit string) ([]TreeEntry, error) {
	if err := ValidateRev(commit); err != nil {
		return nil, err
	}
	out, err := runGitBytes(r.Root, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	entries := make([]TreeEntry, 0, 128)
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			return nil, fmt.Errorf("malformed ls-tree record %q", string(rec))
		}
		meta := strings.Fields(string(rec[:tab]))
		if len(meta) < 4 {
			return nil, fmt.Errorf("malformed ls-tree metadata %q", string(rec[:tab]))
		}
		if meta[1] != "blob" {
			continue
		}
		var size int64
		if meta[3] != "-" {
			size, err = strconv.ParseInt(meta[3], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("malformed ls-tree size %q: %w", meta[3], err)
			}
		}
		entries = append(entries, TreeEntry{
			Mode: meta[0],
			OID:  meta[2],
			Size: size,
			Path: string(rec[tab+1:]),
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

// ReadBlobs reads blobs through a single `git cat-file --batch` process. Blobs
// larger than maxRead are truncated after their leading bytes.
func (r *Repo) ReadBlobs(oids []string, maxRead int64) (map[string]Blob, error) {
	res := make(map[string]Blob, len(oids))
	if len(oids) == 0 {
		return res, nil
	}
	if maxRead <= 0 {
		maxRead = DefaultMaxRead
	}
	cmd := exec.Command("git", "-C", r.Root, "cat-file", "--batch")
	cmd.Env = gitEnv()
	var stdin bytes.Buffer
	for _, oid := range oids {
		if strings.ContainsAny(oid, " \t\r\n\x00") || strings.HasPrefix(oid, "-") {
			return nil, fmt.Errorf("invalid object id %q", oid)
		}
		stdin.WriteString(oid)
		stdin.WriteByte('\n')
	}
	cmd.Stdin = &stdin
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	rd := bufio.NewReaderSize(stdout, 1<<16)
	var readErr error
	for _, oid := range oids {
		header, err := rd.ReadString('\n')
		if err != nil {
			readErr = fmt.Errorf("cat-file header for %s: %w", oid, err)
			break
		}
		fields := strings.Fields(strings.TrimSpace(header))
		if len(fields) >= 2 && fields[1] == "missing" {
			readErr = fmt.Errorf("object %s missing", oid)
			break
		}
		if len(fields) < 3 {
			readErr = fmt.Errorf("malformed cat-file header %q", header)
			break
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			readErr = fmt.Errorf("malformed cat-file size %q: %w", fields[2], err)
			break
		}
		blob := Blob{Size: size}
		headLen := size
		if headLen > headLimit {
			headLen = headLimit
		}
		if size <= maxRead {
			blob.Data = make([]byte, size)
			if _, err := io.ReadFull(rd, blob.Data); err != nil {
				readErr = fmt.Errorf("read blob %s: %w", oid, err)
				break
			}
			blob.Head = blob.Data
			if len(blob.Head) > headLimit {
				blob.Head = blob.Head[:headLimit]
			}
		} else {
			blob.Truncated = true
			blob.Head = make([]byte, headLen)
			if _, err := io.ReadFull(rd, blob.Head); err != nil {
				readErr = fmt.Errorf("read blob head %s: %w", oid, err)
				break
			}
			if _, err := io.CopyN(io.Discard, rd, size-headLen); err != nil {
				readErr = fmt.Errorf("drain blob %s: %w", oid, err)
				break
			}
		}
		if _, err := rd.ReadByte(); err != nil { // trailing newline
			readErr = fmt.Errorf("read blob delimiter %s: %w", oid, err)
			break
		}
		res[oid] = blob
	}
	// Drain/close stdout before waiting to avoid a blocked child.
	_, _ = io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil && readErr == nil {
		readErr = fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if readErr != nil {
		return nil, readErr
	}
	return res, nil
}

// IsBinary reports whether leading bytes look like binary content.
func IsBinary(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	// Allow a UTF-8 sequence split at the head boundary.
	check := head
	if len(check) > utf8.UTFMax {
		trimmed := check[:len(check)-utf8.UTFMax]
		if utf8.Valid(trimmed) {
			return false
		}
	}
	return !utf8.Valid(check)
}

// Excluded reports whether a repo-relative path matches any exclusion pattern.
// Patterns match a path, a directory prefix, or a path.Match glob.
func Excluded(p string, patterns []string) bool {
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	for _, pat := range patterns {
		pat = strings.Trim(strings.ReplaceAll(pat, "\\", "/"), "/")
		if pat == "" || pat == "." {
			continue
		}
		if p == pat || strings.HasPrefix(p, pat+"/") {
			return true
		}
		if ok, err := path.Match(pat, p); err == nil && ok {
			return true
		}
		if ok, err := path.Match(pat, path.Base(p)); err == nil && ok {
			return true
		}
	}
	return false
}

// Snapshot builds a snapshot of the git tree at rev. It never reads the dirty
// worktree. largeThreshold classifies large (non-binary) artifacts.
func (r *Repo) Snapshot(rev string, exclude []string, maxRead, largeThreshold int64) (*Snapshot, error) {
	return r.SnapshotWithCache(rev, exclude, maxRead, largeThreshold, nil)
}

// SnapshotWithCache is Snapshot with a shared content-addressed blob cache, so
// sweeping many commits reads each blob OID at most once.
func (r *Repo) SnapshotWithCache(rev string, exclude []string, maxRead, largeThreshold int64, cache *BlobCache) (*Snapshot, error) {
	if maxRead <= 0 {
		maxRead = DefaultMaxRead
	}
	commit, err := r.ResolveRev(rev)
	if err != nil {
		return nil, err
	}
	entries, err := r.ListTree(commit)
	if err != nil {
		return nil, err
	}
	kept := make([]TreeEntry, 0, len(entries))
	oids := make([]string, 0, len(entries))
	excluded := 0
	for _, e := range entries {
		if Excluded(e.Path, exclude) {
			excluded++
			continue
		}
		kept = append(kept, e)
		oids = append(oids, e.OID)
	}
	blobs := make(map[string]Blob, len(oids))
	missing := make([]string, 0, len(oids))
	seen := make(map[string]bool, len(oids))
	for _, oid := range oids {
		if seen[oid] {
			continue
		}
		seen[oid] = true
		if b, ok := cache.get(maxRead, oid); ok {
			blobs[oid] = b
			continue
		}
		missing = append(missing, oid)
	}
	if len(missing) > 0 {
		read, err := r.ReadBlobs(missing, maxRead)
		if err != nil {
			return nil, err
		}
		for oid, b := range read {
			blobs[oid] = b
			cache.put(maxRead, oid, b)
		}
	}
	files := make([]File, 0, len(kept))
	for _, e := range kept {
		b, ok := blobs[e.OID]
		if !ok {
			return nil, fmt.Errorf("blob %s for %s not read", e.OID, e.Path)
		}
		files = append(files, File{
			Path:      e.Path,
			Size:      b.Size,
			OID:       e.OID,
			Mode:      e.Mode,
			Data:      b.Data,
			Head:      b.Head,
			Truncated: b.Truncated,
			Binary:    IsBinary(b.Head),
			Large:     b.Truncated || (largeThreshold > 0 && b.Size >= largeThreshold),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return &Snapshot{
		VCS:           "git",
		Root:          r.Root,
		Rev:           rev,
		Commit:        commit,
		Files:         files,
		ExcludedFiles: excluded,
		MaxRead:       maxRead,
	}, nil
}

// FSSnapshot reads a plain directory (no VCS history). It is intended for
// non-git directories and tests; git repositories use Snapshot at a revision.
func FSSnapshot(dir string, exclude []string, maxRead, largeThreshold int64) (*Snapshot, error) {
	if maxRead <= 0 {
		maxRead = DefaultMaxRead
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	var files []File
	excluded := 0
	err = filepath.WalkDir(abs, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if Excluded(rel, exclude) {
			if d.IsDir() {
				excluded++
				return filepath.SkipDir
			}
			excluded++
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f := File{Path: rel, Size: info.Size()}
		fh, err := os.Open(p)
		if err != nil {
			return err
		}
		defer fh.Close()
		if info.Size() <= maxRead {
			data, err := io.ReadAll(fh)
			if err != nil {
				return err
			}
			f.Data = data
			f.Head = data
			if len(f.Head) > headLimit {
				f.Head = f.Head[:headLimit]
			}
		} else {
			f.Truncated = true
			head := make([]byte, headLimit)
			n, _ := io.ReadFull(fh, head)
			f.Head = head[:n]
		}
		f.Binary = IsBinary(f.Head)
		f.Large = f.Truncated || (largeThreshold > 0 && info.Size() >= largeThreshold)
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return &Snapshot{
		VCS:           "none",
		Root:          abs,
		Files:         files,
		ExcludedFiles: excluded,
		MaxRead:       maxRead,
	}, nil
}

// History returns up to window commits ending at commit. Traversal is
// first-parent unless fullHistory is requested; it never uses --all.
func (r *Repo) History(commit string, window int, fullHistory bool) ([]Commit, error) {
	if err := ValidateRev(commit); err != nil {
		return nil, err
	}
	if window <= 0 {
		window = 1
	}
	args := []string{
		"log", "-z",
		"--format=%x1e%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%s",
		"--name-status", "-M", "--no-color",
		"-n", strconv.Itoa(window),
	}
	if !fullHistory {
		args = append(args, "--first-parent")
	}
	args = append(args, commit)
	out, err := runGitBytes(r.Root, args...)
	if err != nil {
		return nil, err
	}
	return parseLog(out)
}

// ShowFile returns the contents of a file at an explicit commit using git
// plumbing (cat-file). Paths are repo-relative; absolute paths and parent
// traversal are rejected.
func (r *Repo) ShowFile(commit, filePath string) ([]byte, error) {
	if err := ValidateRev(commit); err != nil {
		return nil, err
	}
	p := path.Clean(strings.ReplaceAll(filePath, "\\", "/"))
	if p == "" || p == "." || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "../") || p == ".." || strings.ContainsRune(p, 0) {
		return nil, fmt.Errorf("invalid repo-relative path %q", filePath)
	}
	out, err := runGitBytes(r.Root, "cat-file", "blob", commit+":"+p)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CommitMeta returns metadata for a single commit without file changes.
func (r *Repo) CommitMeta(rev string) (Commit, error) {
	commit, err := r.ResolveRev(rev)
	if err != nil {
		return Commit{}, err
	}
	out, err := runGit(r.Root, "show", "-s", "--no-color",
		"--format=%H%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%s", commit)
	if err != nil {
		return Commit{}, err
	}
	parts := strings.Split(strings.TrimRight(out, "\n"), "\x1f")
	if len(parts) != 6 {
		return Commit{}, fmt.Errorf("malformed commit metadata: %q", out)
	}
	return Commit{
		SHA:         parts[0],
		Parents:     strings.Fields(parts[1]),
		AuthorName:  parts[2],
		AuthorEmail: parts[3],
		AuthorDate:  parts[4],
		Subject:     parts[5],
	}, nil
}

// FirstParentChain returns the commit SHAs on the first-parent chain of to in
// chronological order (oldest first). When from is non-empty, the chain starts
// at from inclusive and from must be on that first-parent chain. It never uses
// --all, so refs such as refs/jj/keep/* cannot leak into the result.
func (r *Repo) FirstParentChain(to, from string) ([]string, error) {
	if err := ValidateRev(to); err != nil {
		return nil, err
	}
	toSHA, err := r.ResolveRev(to)
	if err != nil {
		return nil, err
	}
	out, err := runGit(r.Root, "rev-list", "--first-parent", "--reverse", toSHA)
	if err != nil {
		return nil, err
	}
	chain := strings.Fields(out)
	if len(chain) == 0 {
		return nil, fmt.Errorf("no commits reachable from %s", to)
	}
	if from == "" {
		return chain, nil
	}
	if err := ValidateRev(from); err != nil {
		return nil, err
	}
	fromSHA, err := r.ResolveRev(from)
	if err != nil {
		return nil, err
	}
	for i, sha := range chain {
		if sha == fromSHA {
			return chain[i:], nil
		}
	}
	return nil, fmt.Errorf("revision %s is not on the first-parent chain of %s", from, to)
}

// CommitChanges returns the changes introduced by commit relative to its first
// parent (or the empty tree for a root commit), with rename detection enabled.
func (r *Repo) CommitChanges(commit string) ([]Change, error) {
	sha, err := r.ResolveRev(commit)
	if err != nil {
		return nil, err
	}
	meta, err := r.CommitMeta(sha)
	if err != nil {
		return nil, err
	}
	var out []byte
	if len(meta.Parents) == 0 {
		out, err = runGitBytes(r.Root, "diff-tree", "--root", "--no-commit-id", "--name-status", "-r", "-M", "-z", "--no-color", sha)
	} else {
		out, err = runGitBytes(r.Root, "diff-tree", "--no-commit-id", "--name-status", "-r", "-M", "-z", "--no-color", meta.Parents[0], sha)
	}
	if err != nil {
		return nil, err
	}
	return parseNameStatus(out)
}

// ChangedFiles returns the files changed between two revisions with rename
// detection enabled.
func (r *Repo) ChangedFiles(a, b string) ([]Change, error) {
	if err := ValidateRev(a); err != nil {
		return nil, err
	}
	if err := ValidateRev(b); err != nil {
		return nil, err
	}
	ca, err := r.ResolveRev(a)
	if err != nil {
		return nil, err
	}
	cb, err := r.ResolveRev(b)
	if err != nil {
		return nil, err
	}
	out, err := runGitBytes(r.Root, "diff", "--name-status", "-M", "-z", "--no-color", ca, cb)
	if err != nil {
		return nil, err
	}
	return parseNameStatus(out)
}

func parseLog(out []byte) ([]Commit, error) {
	records := bytes.Split(out, []byte{0x1e})
	commits := make([]Commit, 0, len(records))
	for _, rec := range records {
		if len(bytes.TrimSpace(rec)) == 0 {
			continue
		}
		// Header ends at first NUL; then an optional newline precedes the
		// NUL-delimited name-status tokens.
		nul := bytes.IndexByte(rec, 0)
		var header, rest []byte
		if nul < 0 {
			header = rec
		} else {
			header = rec[:nul]
			rest = rec[nul+1:]
		}
		parts := strings.Split(string(header), "\x1f")
		if len(parts) != 6 {
			return nil, fmt.Errorf("malformed log header: %q", string(header))
		}
		c := Commit{
			SHA:         parts[0],
			Parents:     strings.Fields(parts[1]),
			AuthorName:  parts[2],
			AuthorEmail: parts[3],
			AuthorDate:  parts[4],
			Subject:     parts[5],
		}
		changes, err := parseNameStatus(rest)
		if err != nil {
			return nil, err
		}
		c.Changes = changes
		commits = append(commits, c)
	}
	return commits, nil
}

func parseNameStatus(raw []byte) ([]Change, error) {
	trimmed := bytes.TrimLeft(raw, "\n\r")
	tokens := bytes.Split(trimmed, []byte{0})
	changes := make([]Change, 0, len(tokens)/2)
	for i := 0; i < len(tokens); {
		statusTok := string(tokens[i])
		if statusTok == "" {
			i++
			continue
		}
		ch := Change{Status: statusTok[:1]}
		if len(statusTok) > 1 {
			score, err := strconv.Atoi(statusTok[1:])
			if err != nil {
				return nil, fmt.Errorf("malformed change status %q", statusTok)
			}
			ch.Score = score
		}
		i++
		if i >= len(tokens) {
			return nil, fmt.Errorf("truncated change record for status %q", statusTok)
		}
		if ch.Status == "R" || ch.Status == "C" {
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("truncated rename record for status %q", statusTok)
			}
			ch.OldPath = string(tokens[i])
			ch.Path = string(tokens[i+1])
			i += 2
		} else {
			ch.Path = string(tokens[i])
			i++
		}
		changes = append(changes, ch)
	}
	return changes, nil
}

func gitEnv() []string {
	env := os.Environ()
	env = append(env,
		"LC_ALL=C",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
	)
	return env
}

func runGit(dir string, args ...string) (string, error) {
	out, err := runGitBytes(dir, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func runGitBytes(dir string, args ...string) ([]byte, error) {
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return stdout.Bytes(), nil
}
