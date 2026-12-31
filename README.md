# `debt`

`debt` is a deterministic command-line analyzer for software debt. It reads a
Git repository's committed tree and reports an eight-axis evidence vector:
raw values, coverage, confidence, and evidence for each measurement.

Missing measurements are reported as `unknown`, never zero debt. There is no
single opaque score by default; `--composite` is an optional human-only rollup
with visible weights, coverage, and confidence.

## Find what you need

| I want to... | Start here |
| --- | --- |
| Measure a repository | [Quick start](#quick-start) |
| Look up a command or flag | [Analyzer reference](docs/analyzer-reference.md) |
| Understand the measurement model | [Design](docs/design.md) |
| Check analyzer limits | [Status and limits](#status-and-limits) |

## Quick start

Install the `debt` CLI with Go:

```sh
go install github.com/Crystalix007/debt/cmd/debt@latest
```

Pin a specific release with `@v1.2.3` instead of `@latest`. `go install` writes
the binary to `$(go env GOBIN)`, or `$(go env GOPATH)/bin` when `GOBIN` is
unset; add that directory to your `PATH` if needed.

Then scan a repository:

```sh
debt scan PATH --format json     # eight-axis vector + observations
debt brief PATH --format json    # compact agent-facing summary
debt report PATH --format md     # full Markdown report
```

From a checkout, build or install the same binary locally:

```sh
go build -o bin/debt ./cmd/debt   # or: go install ./cmd/debt
```

`PATH` defaults to `.`. A scan reads the committed tree at an explicit revision
(default `HEAD`) through Git plumbing. It never uses `--all`, never mutates a
worktree, and ignores dirty files unless `PATH` is a plain directory. Output is
byte-identical for the same repository commit plus tool, config, and cache
version.

More commands:

```sh
debt history PATH --format csv --axis comprehension --metric density --out history.csv
debt history PATH --stride 20 --format html --out history.html
debt explain PATH --unit repo --format json
debt diff PATH HEAD~1 HEAD --format json
debt baseline create PATH --file /tmp/debt-baseline.json
debt baseline check PATH --file /tmp/debt-baseline.json --format json
```

Full commands, options, configuration, and the optional advisory LLM layer
(off by default): [docs/analyzer-reference.md](docs/analyzer-reference.md).

## What a scan reports

Each observation carries a unit, axis, signal ID, raw value, normalized
severity, coverage, confidence, method, determinism, evidence, and versions.
The eight axes are `comprehension`, `coupling`, `accretion`, `fragility`,
`correctness`, `malleability`, `performance`, and `operations`.

`debt brief` is a bounded text or JSON summary for agent prompts. `debt
baseline` stores a versioned per-axis baseline; checks fail only on measured
regressions beyond the configured tolerance, while low-coverage findings go to
the backlog. Missing evidence is never treated as low debt.

## Status and limits

- **Core analyzer:** deterministic scans, history trends, targets,
  explanations, diffs, baselines, and a compact `brief` are implemented and
  tested.
- **No scalar truth:** `--composite` is human-only and off by default; the
  analyzer never exposes a single opaque fitness score.
- **Optional LLM:** off by default, advisory only, cited, cached, and excluded
  from deterministic scores. Repository text leaves the machine only when the
  layer is explicitly enabled.
- **Analysis scope:** scans report evidence from the committed tree. They do
  not prove runtime behavior or code correctness by themselves.

For the project's current status, limits, and next steps, see
[docs/current-vs-next.md](docs/current-vs-next.md).

## Repository

- `cmd/debt` and `internal/` — the `debt` analyzer module
  (`github.com/Crystalix007/debt`).
- `docs/` — analyzer reference, design, dogfood notes, and status.

## Documentation

| Document | What it covers |
| --- | --- |
| [docs/analyzer-reference.md](docs/analyzer-reference.md) | Analyzer commands, configuration, LLM layer, determinism |
| [docs/design.md](docs/design.md) | Measurement model, architecture, trust boundaries |
| [AGENTS.md](AGENTS.md) | Contributor invariants and development commands |

## Words used here

- **Analyzer:** the `debt` CLI that measures software debt.
- **Axis:** one of the eight debt categories listed above.
- **Observation:** one measured signal on one unit, with evidence and
  confidence.
- **Coverage:** how much of the relevant source was measured.
- **Confidence:** how reliable a measurement is; missing evidence is
  `unknown`.
- **Baseline:** a stored versioned snapshot of the per-axis vector used for
  regression checks.
- **Brief:** a compact, bounded summary intended for agent prompts.
- **Composite:** an optional human-only rollup of the eight axes, never the
  default output.
