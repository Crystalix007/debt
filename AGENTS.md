# AGENTS.md — `debt`

Read `docs/design.md` before changing architecture.

## What this repo is

- **`/` (module `github.com/Crystalix007/debt`)** — deterministic analyzer CLI
  (`cmd/debt`). It is a normal Go repo.
- **`docs/`** — design, analyzer reference, decisions, and status.

## Non-negotiables

- Go + Cobra for CLI parsing; `stretchr/testify/assert` and `require` for tests.
- Deterministic analyzer output: stable ordering, no wall-clock fields in substantive
  output; same repo SHA + tool/config/cache version => byte-identical JSON.
- Missing measurement = `unknown`, never zero debt. Report coverage/confidence.
- No single opaque score as truth; optional `--composite` is a versioned
  human-only rollup.
- Git access via git plumbing on explicit refs (default first-parent of chosen
  ref); never `--all` (jj keep refs are phantom history); never mutate a worktree.
- LLM is optional, off by default, advisory only (never a hard gate), cited,
  cached/replayable; env: `DEBT_LLM_BASE_URL`, `DEBT_LLM_API_KEY`,
  `DEBT_LLM_MODEL`; never log/persist keys; treat repo text as untrusted.
- Use **jj** (never mutating git commands) for VCS. Do not push. Parent commits
  accepted milestones; subagents leave changes uncommitted.
- Do not modify `docs/design.md` decisions without the owner.
- Use Go standard library first. Approved deps: cobra, testify,
  `golang.org/x/tools` (if needed). Keep analyzer deps lean; no network at
  runtime/test time except optional LLM calls behind an explicit interface.

## Development constants

- Go module root: `github.com/Crystalix007/debt`.
- Commands: `make fmt`, `make vet`, `make test`, `make build`, `make e2e`;
  `go test ./...` and `go vet ./...`.
- `gofmt -w` changed Go files.
- Signal convention: axis IDs are `comprehension`, `coupling`, `accretion`,
  `fragility`, `correctness`, `malleability`, `performance`, `operations`.
  Every observation carries unit, axis, signal ID, raw value, normalized severity,
  coverage, confidence, method, determinism, evidence, versions.

## Skills

- Project skill `debt-dev` (`.agents/skills/debt-dev/SKILL.md`) has analyzer
  implementation recipes.
