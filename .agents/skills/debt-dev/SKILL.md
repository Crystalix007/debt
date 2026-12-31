---
name: debt-dev
description: Build and test the debt analyzer module. Use when adding signals, axes, commands, or tests in this repo.
---

# Debt development recipe

Read `AGENTS.md` and the relevant sections of `docs/design.md` first.

## Adding an analyzer signal

1. Add a `SignalDef` in `internal/signals` with a stable ID, axis, subdimension,
   method, determinism, direction, cost, and versioned normalization.
2. Emit `model.Observation` values from the smallest defensible unit (file /
   function / package / repo). Include evidence (`path:line`, commit, or metric)
   and never emit zero for missing data — omit or mark `unknown`.
3. Add it to the registry; keep aggregation coverage-weighted. Prefer adding to an
   existing subdimension over creating a new axis weight.
4. Add a focused test with a tiny fixture (Go source or temp git repo) using
   `testify/require` for setup/invariants and `assert` for values.

## Analyzer commands

- Use Cobra in `cmd/debt`; command logic lives in `internal/` so it is testable.
- JSON is the canonical contract; text/markdown are renderings. Sort all slices
  deterministically. Include tool/config/repo versions.
- New optional LLM behavior must be off by default, use env credentials only, and
  record model/prompt/input hashes; never make it a hard gate.

## Testing and reporting

Run `gofmt`, `go vet ./...`, and `go test ./...` in the module you touched.
Report: files changed, commands run, pass/fail, key design choices, and any
unresolved risk. Do not commit or push; the parent session handles jj.
