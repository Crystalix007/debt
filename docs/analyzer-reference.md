# Analyzer reference (`debt`)

This page is the command reference for the `debt` analyzer. For the design and
trust boundaries, see [design.md](design.md).

## Short answer

`debt` measures software debt in a Git repository as an eight-axis evidence
vector. Every observation carries a unit, axis, signal ID, raw value, normalized
severity, coverage, confidence, method, determinism, evidence, and versions.
Missing measurements are `unknown`, never zero debt. There is no single opaque
score by default; `--composite` is an optional human-only rollup with visible
weights, coverage, and confidence.

## Install and version

The analyzer module is `github.com/Crystalix007/debt`. Install the `debt` CLI
with Go:

```sh
go install github.com/Crystalix007/debt/cmd/debt@latest
debt --version  # also: debt version [--format json]
```

Pin a specific release with `@v1.2.3` instead of `@latest`. From a checkout,
`make build` builds `bin/debt`; use `bin/debt` in place of `debt` in the
examples below.

`debt version --format json` reports the tool version and schema versions
(`debt.report/v1`, `debt.report-diff/v1`, `debt.composite/v1`, and
`debt.explain/v1` in the current build).

## Commands

| Command | What it does | Main flags |
| --- | --- | --- |
| `debt scan [PATH]` | Scan one revision and report the eight-axis vector and observations. | `--rev`, `--format text\|json\|md`, `--axis`, `--composite`, `--full-history`, `--history-window`, `--llm`, `--llm-cache` |
| `debt brief [PATH]` | Emit a compact, bounded summary for agent prompts: repo metadata, axis state, and top targets. | `--rev`, `--format text\|json`, `--axis`, `--top` (1–50, default 10) |
| `debt history [PATH]` | Sweep the first-parent chain and report trends and accretion events. | `--stride` (default 1), `--from`, `--to`, `--out`, `--format text\|json\|csv\|html`, `--axis`, `--metric` |
| `debt targets [PATH]` | Rank remediation targets by severity × exposure × confidence. | `--top` (default 10 per axis), `--axis`, `--rev`, `--format text\|json` |
| `debt report [PATH]` | Render the full report. | `--format md\|json\|text` (default `md`), `--composite`, `--axis`, `--rev` |
| `debt explain [PATH]` | Explain one unit by ID or a repo-relative file reference. | `--unit`, `--file PATH[:LINE]`, `--axis`, `--format text\|json\|md`, `--rev` |
| `debt diff [PATH] REV_A [REV_B]` | Compare the debt vector of two revisions. `REV_B` defaults to `HEAD`. | `--format text\|json\|md` |
| `debt baseline create [PATH]` | Write a versioned baseline from a scan. | `--file` (default `.debt-baseline.json`), `--rev`, `--format text\|json` |
| `debt baseline check [PATH]` | Compare a fresh scan with a stored baseline and exit nonzero on regressions beyond tolerance. | `--file`, `--tolerance` (default 0.01), `--coverage-floor` (default 0.5), `--rev`, `--format text\|json` |
| `debt config init` | Write a default `.debt.toml`. | `--file`, `--force` |
| `debt config validate` | Validate a `.debt.toml` file. | `--file` |
| `debt config show` | Show the effective configuration and its hash. | `--file` |
| `debt metrics list` | List deterministic signals with axis, direction, normalization, and confidence. | `--format text\|json` |
| `debt version` | Print analyzer and schema versions. | `--format text\|json` |

`PATH` defaults to the current directory. The global `--config FILE` flag
selects a configuration file; otherwise `debt` looks for `.debt.toml` at the
scan root.

## Examples

```sh
debt scan PATH --format json
debt brief PATH --format json
debt history PATH --stride 20 --format json
debt history PATH --format csv --axis comprehension --metric density --out history.csv
debt history PATH --stride 20 --format html --out history.html
debt targets PATH --top 10 --format json
debt report PATH --format md
debt explain PATH --unit repo --format json
debt explain PATH --file internal/signals/evaluate.go:10 --format json
debt diff PATH HEAD~1 HEAD --format json
debt baseline create PATH --file /tmp/debt-baseline.json
debt baseline check PATH --file /tmp/debt-baseline.json --format json
debt config init --file .debt.toml
debt config validate --file .debt.toml
debt config show --file .debt.toml
debt metrics list --format json
```

The `--file` example uses a path in this repository. For another repository,
pass its repo-relative path or `PATH:LINE`. The `/tmp/debt-baseline.json` path
is a local example.

## Graph-friendly CSV history

`debt history PATH --format csv` emits UTF-8 RFC 4180 CSV with a stable header
and one row per sampled point and axis (point order, then the fixed axis order
`comprehension`, `coupling`, `accretion`, `fragility`, `correctness`,
`malleability`, `performance`, `operations`). Unknown or missing metric values
are empty cells, never `0`; use the `status` column (`measured`,
`low_confidence`, `unknown`) as the source of truth.

Default columns:

```text
point_index,commit_index,axis,status,density,mass,systemic,coverage,confidence,eligible_units,measured_units,unknown_units,files_changed,renames,commit,author_date,subject
```

`--axis <axis>` restricts rows to one valid axis ID. `--metric <density|mass|systemic>`
emits only that metric column, which is always column 5, with header:

```text
point_index,commit_index,axis,status,<metric>,coverage,confidence,eligible_units,measured_units,unknown_units,files_changed,renames,commit,author_date,subject
```

Both flags require `--format csv`. `subject` is last because it is free text
and may contain commas, quotes, or newlines; it is properly CSV-quoted.

Gnuplot:

```sh
debt history PATH --format csv --axis comprehension --metric density --out history.csv
gnuplot -e "set datafile separator ','; plot 'history.csv' using 2:5 with lines"
```

`using 2:5` plots `commit_index` against the selected metric. Excel or
LibreOffice Calc can open `history.csv` directly (comma-separated, quoted
fields): filter on `axis`/`status`, or pivot `axis` against `commit_index` and
the metric column. Blank metric cells mean `unknown`; do not treat them as
zero.

## Interactive HTML history

`debt history PATH --format html --out history.html` writes a self-contained
interactive viewer. The canonical `debt.history/v1` document is embedded as
JSON and all CSS and JavaScript are inlined, so the file opens directly in a
browser with no server, no CDN, no network access, and no external assets.
Output is deterministic for the same history document: no wall-clock fields,
stable ordering, byte-identical bytes on repeated renders.

Controls:

- Select one or more axes and a metric (`density`, `mass`, or `systemic`).
- Switch the x-axis between `commit_index` (default; burst-aware) and
  `author_date`.
- Drag on the chart to zoom, or use **Reset zoom** / **Reset view**.
- Hover a point for a tooltip with commit SHA, subject, date, status, metric
  values, coverage, and confidence.
- Unknown values are gaps in the chart and `unknown` in tooltips, never zero.
- Accretion and retirement events are marked along the top of the chart and
  listed for the current view.
- The trend summary shows Theil-Sen slopes, the 5th-95th percentile slope
  interval, median delta, and status from the history document.
- **Download view CSV** exports the current axis/metric selection and zoom
  window, with blank cells for unknown values.

`--axis <axis>` and `--metric <density|mass|systemic>` set the initial viewer
selection (they also remain valid with `--format csv`). For example:

```sh
# All axes, density, commit_index x-axis, offline viewer
debt history PATH --stride 20 --format html --out history.html

# Open with one axis and the mass metric preselected
debt history PATH --format html --axis comprehension --metric mass --out history.html
```

The viewer reads only the embedded JSON; opening the file makes no network
requests. The embedded payload is the same deterministic document produced by
`debt history --format json`.

## Scan behavior

- Scans read the committed tree at an explicit revision (default `HEAD`, or
  `scan.rev` from config) through Git plumbing.
- Scans never use `--all` (jj keep refs are phantom history), never mutate a
  worktree, and ignore dirty files unless `PATH` is not a Git repository.
- `--full-history` traverses all parents; the default is first-parent only.
- `debt history` samples the first-parent chain in chronological order, always
  includes the tip, and uses the same snapshot, signal, and scoring code as
  `debt scan`. Use `--format csv` for graph-ready rows or `--format html` for
  the offline interactive viewer (see above).
- `debt explain` resolves `--unit` or `--file PATH[:LINE]` to one unit and shows
  each observation's raw value, normalization, coverage, confidence, and
  evidence.
- Baselines store the per-axis vector (density, mass, systemic, coverage,
  confidence, and unit counts), not one score. Unknown measurements are never
  treated as low debt; low-coverage regressions go to the backlog instead of
  failing the check.
- Output is deterministic: stable ordering, no wall-clock fields, and
  byte-identical JSON for the same repository commit plus tool, config, and
  cache version.

## Eight axes

The axis IDs are `comprehension`, `coupling`, `accretion`, `fragility`,
`correctness`, `malleability`, `performance`, and `operations`.

## Configuration

`debt config init` writes a default `.debt.toml`. Unknown keys are rejected.
Current defaults include:

- `scan.rev = "HEAD"`, `scan.history_window = 100`, `scan.full_history = false`
- `scan.exclude = [".git", "vendor", "node_modules"]`
- `scan.max_read_bytes = 2 MiB`, `scan.large_threshold_bytes = 1 MiB`
- `llm.enabled = false`

`debt config show` prints the effective configuration and its hash.

## Optional advisory LLM layer

The LLM layer is off by default. No repository text leaves the machine unless
you enable it with `--llm` or `llm.enabled = true` in `.debt.toml`.

Required environment variables when enabled:

- `DEBT_LLM_BASE_URL`
- `DEBT_LLM_API_KEY` (never logged or persisted)
- `DEBT_LLM_MODEL`

Optional environment variables:

- `DEBT_LLM_TIMEOUT` (default `30s`; a duration such as `30s` or integer seconds)
- `DEBT_LLM_CACHE_DIR` (default `.debt-llm-cache`; `--llm-cache` overrides it)

```sh
export DEBT_LLM_BASE_URL=https://example.invalid/v1
export DEBT_LLM_API_KEY=...
export DEBT_LLM_MODEL=your-model
debt scan PATH --llm --llm-cache /tmp/debt-llm-cache --format json
```

Responses are schema- and citation-validated and cached for deterministic
replay. LLM output is advisory only: it never decides hard gates and never
enters deterministic scores. Treat repository text as untrusted.

## Current analyzer limits

- `--composite` is human-only and off by default; it is never the source of truth.
- The optional LLM layer is advisory only and is excluded from deterministic
  scores.
- Analysis covers the committed tree; it does not prove runtime behavior.

For status and next steps, see [current-vs-next.md](current-vs-next.md).
