# `debt` — Design for a Validated Software-Debt Tracker

Status: implemented design. Target corpus: `../llama-distribution`.

---

## 0. Executive summary

`debt` is a deterministic Go/Cobra CLI that measures software debt over a
repository's history, reports a multi-dimensional evidence-backed vector, trends it,
and pinpoints remediation targets.

Decisions that shape the analyzer:

- **Never optimize a single opaque debt number.** Report an 8-axis vector with raw
  values, distributions, coverage, confidence, and provenance. A composite is an
  optional, versioned, render-time view for humans.
- **Validate the instrument, not just the target.** Validate signals on known
  injected-debt vs benign-control cases and realistic Go repositories; historical
  future-fix prediction is a noisy secondary signal.
- **Missing data is `unknown`, never zero debt.** Report axis coverage and confidence
  alongside severity.
- **Pass hard gates only on deterministic measurements.** LLM output is optional,
  cited, versioned, cached/replayable, treated as untrusted input, and excluded from
  deterministic scores.
- **Deterministic, reproducible reports.** Stable ordering, no wall-clock fields, and
  explicit tool/config/cache versions.

The most important corpus facts driving this design (see Appendix):
`llama-distribution` has 148 commits on `main`, all within 21 days, one author,
39 `fix`-prefixed commits (27 touch no test file), **zero** revert commits, and 488
`refs/jj/keep/*` refs carrying 356 non-main commits. `COMPLEXITY.md` is already stale
(claims 37 commits/6 months and ~10,440 LOC vs. the actual 148 commits and 8,833
non-test LOC), and 5 committed binaries total ~78 MB. This is enough to dogfood and to
generate tests, but not enough to treat historical labels as ground truth.

---

## 1. Guiding principles

1. **Evidence over score.** Every number points to a unit, a source span, a commit
   range, or a measured history event. Low coverage is `unknown`, never "healthy".
2. **Measurement is falsifiable.** Each signal has a claimed mechanism, a direction,
   a normalization rule, and an expected response to known interventions.
3. **Locality and decomposability.** Debt is attached to the smallest defensible unit
   and can be rolled up to file/package/module/repo without losing provenance.
4. **Validity over fit.** Out-of-sample predictive/construct validity is the goal;
   fitting one repository's quirks is not improvement.
5. **No silent deletion as improvement.** Removing tests, comments, code, or coverage
   does not reduce debt. Coverage/test/unit invariants matter.

---

## Part I — The `debt` analyzer

### 1. Input model and VCS adapter

- Read via `git` plumbing (`rev-parse`, `cat-file --batch`, `log --raw -z -M`,
  `show --numstat`, etc.), not by mutating a worktree. Parsing is done with explicit
  NUL-delimited formats and tested against synthetic repos. A `VCS` interface keeps
  room for a `jj` adapter later.
- Default history scope is an **explicit ref** (normally `main`/`HEAD`), traversed
  first-parent unless `--full-history` is requested. **Never** silently use
  `--all`: `jj` keep refs and other bookkeeping refs create phantom history.
- Snapshot analysis (historical or comparison runs) uses a self-contained, sanitized git
  prefix at the chosen commit: no future objects, no unrelated refs, no `refs/jj/*`,
  no alternates, no remotes, no host metadata. Reuse a blob/commit analysis cache.
- Rename and copy detection is enabled for history; lineage is tracked for files and
  symbols across renames/splits. Line-level blame is supporting evidence only; it is
  not treated as causal proof.
- Commits are classified with confidence: conventional-commit prefix first, then
  conservative heuristics, then optional LLM assist. Classes: feature, fix, refactor,
  test, docs, build/chore, revert/rollback, unknown. Store both class and confidence.
- Committed generated/binary artifacts are detected and surfaced as operational debt,
  not silently parsed as normal source.
- Inputs are never the working tree's dirty state unless the user explicitly asks for
  it. Every report records `repo_sha` plus tool/config/cache versions.

### 2. Units, observations, and missingness

A **unit** is a repo, module, package, file, declaration (function/method/type), or
span inside one. A stable unit key includes package path, syntactic kind and name, and
a lineage key; the unit-definition hash is versioned and included in reports.

Every signal produces an **observation**:

```
Observation {
  unit, axis, subdimension, signal_id,
  raw_value, unit_of_measure,
  normalized_severity ∈ [0,1],
  coverage ∈ [0,1], confidence ∈ [0,1],
  method: deterministic | history | dynamic | llm,
  determinism: reproducible | sampled,
  evidence: [repo-relative path:line..line | commit | metric],
  tool_version, config_hash, provenance
}
```

Rules:

- Missing data produces **no observation** or `unknown`, never a zero contribution.
- Axis coverage is reported separately from axis severity. `unknown` cannot be
  mistaken for low debt.
- Each signal has a documented direction, saturating normalization, and versioned
  thresholds. Adaptive baselines are allowed only when their training window is
  explicit and causal (no future data).
- Observations are deduplicated within a phenomenon so that ten renamings of the
  same heuristic do not multiply the score.

### 3. Debt taxonomy — eight axes

The axes are a reporting frame, not a claim of independence. A signal may be
cross-reported when it genuinely informs two axes, but it is normalized once and
tagged so aggregation can avoid double counting.

| # | Axis | Question it answers | Deterministic / history signals (examples) | Optional evidence |
|---|------|---------------------|-------------------------------------------|-------------------|
| 1 | **Comprehension & complexity** | Can a maintainer hold this in their head? | Cyclomatic/cognitive complexity, nesting, function/file length, parameter and return counts, boolean flags, control-flow density, dead/unreachable code, naming entropy, comment/doc gaps, generated-code ratio | LLM comprehension rubric, misleading/stale comments, unexplained magic |
| 2 | **Coupling & architecture** | How entangled are boundaries? | Package fan-in/out, instability, exported surface, dependency depth, god packages, component/layer cycles (via declared architecture rules), boundary violations (`cmd`→`internal`, domain→infra), external dependency count/freshness | LLM-discovered conceptual coupling or layer intent violations |
| 3 | **Duplication & accretion** | How many layers/versions of the same idea remain? | Exact/fuzzy AST clones, clone ratio, parallel implementations, wrapper-only delegation, deprecated/dead/unused exports, shim/adapter counts, legacy markers, feature-flag/config mechanisms, migration layers, append-only growth (additions without deletions), stale derived docs | LLM near-duplicate concepts under different names; leftover migration/legacy paths |
| 4 | **Change fragility** | How risky/expensive is change? | Churn, churn×complexity hotspot, change coupling, shotgun surgery, change amplification, commit size/atomicity, revert/hotfix/fix rates, **fix-without-regression-test rate**, survival rate, ownership/bus factor, burstiness, test-code co-change | Historical episode grouping; optional issue/incident labels |
| 5 | **Correctness & test debt** | Where are defects likely and tests insufficient? | Test-to-code ratio, coverage (when measured), assertion density, skipped/flaky tests, test brittleness, ignored errors, unchecked assertions/nil risks, concurrency/race hazards, missing timeouts/context, resource leaks, `go vet`/staticcheck-class findings, bug-fix history | LLM review of error-path tests and semantic edge cases; runtime profiles |
| 6 | **Malleability & API friction** | How hard is the next business change? | Exported API growth/churn, breaking-change rate, config/flags/option combinatorics, interface bloat, concrete dependency coupling, cross-layer edits per feature, test coupling to internals, deprecation backlog, extension seams | LLM assessment of abstraction quality and concept integrity |
| 7 | **Performance & resource debt** | What silently wastes CPU/memory/idle time? | Nested-loop/algorithmic patterns, allocation in hot paths, sleep/ticker/polling cadence, lock scope/blocking, unbounded queues/buffers, missing backpressure/timeouts, goroutine/timer leak risks, connection churn | pprof/benchmarks/runtime metrics; LLM explanation of hot-path design |
| 8 | **Operational & knowledge debt** | What makes building/running/onboarding costly? | Build/test/deploy complexity, committed binaries/generated artifacts, config duplication, doc/code drift markers, undocumented env/config, manual steps, dependency/toolchain staleness, bus factor, onboarding distance | LLM doc-vs-code mismatch, explanation of operational runbooks |

Specific debt forms deliberately covered: accretion of shims/adapters, legacy and
new implementations coexisting, config sprawl, feature-flag residue, dead code,
duplicate concepts, test gaps left by fixes, brittle tests, hidden coupling, god
packages, cross-layer edits, API surface creep, polling/idle inefficiency, unbounded
queues, resource leaks, committed build artifacts, stale design docs, and knowledge
concentration. Size alone is not debt: raw LOC is context/exposure, while redundant,
complex, coupled, or fragile mass is debt.

### 4. Normalization and scoring

For unit `u`, axis `k`, revision `t`:

1. **Signal severity** `σ_s(u,t) ∈ [0,1]`: a documented monotone transform of the raw
   value. Examples: saturating `1 − exp(−λx)` for unbounded counts; fixed-version
   thresholds for complexity; robust percentile within a causal baseline window for
   relative signals. Thresholds and transforms are versioned. Do not use hidden
   learned weights in the core measurement.
2. **Axis severity** `A_k(u,t)` is a coverage-weighted mean (or explicit saturating
   combination) of its subdimension severities, with weights versioned and small in
   number. Coverage `C_k(u,t)` and confidence `γ_k(u,t)` are reported alongside. If
   coverage is below a declared floor, `A_k` is marked `low-confidence`, not zero.
3. **Exposure** `e(u,t)` is a transparent, documented combination of size, inbound
   references/callers, critical-path/entrypoint weight, and recent change exposure.
   Exposure is for prioritization, not for declaring a unit intrinsically bad.
4. **Codebase health vector** at revision `t`:

```
D(t) = {
  density_k(t)   = Σ_u A_k(u,t) / |eligible units_k|      (size-normalized)
  mass_k(t)      = Σ_u e(u,t) · A_k(u,t)                  (total burden)
  systemic_k(t)  = global signals not attributable to one unit
  coverage_k(t), confidence_k(t)
}
```

Report distributions/quantiles, not just means. Keep **density** (comparable over
history on the same codebase), **mass** (total burden and prioritization), and
**systemic** debt (cross-file duplication, architecture, ops) separate.

5. **Optional public composite.** A user-facing headline (e.g. `--composite` or
   `debt report --index`) may be a versioned weighted rollup of the vector with
   published weights, coverage, confidence, and tradeoffs. It is a rendering, never
   the source of truth. The default CLI shows the
   vector + targets.
6. **Remediation targets.** Two separate notions:
   - **Measured burden / priority**: within an axis, rank eligible units by
     `severity_k(u) · exposure(u) · confidence(u)` (coverage and low-confidence flags
     visible). Report a portfolio: top per axis, cross-axis Pareto frontier, and
     quick-win vs deep-fix groups based on explicitly labeled cost proxies.
   - **Predicted harm** (optional, separate model): a claim that a unit will cause
     future change cost or defects. It is validated only against future outcomes and
     never reported as current debt. On this corpus there are too few reliable events
     to make it primary.
7. **Attribution and accretion dynamics.** For each commit, compute the change in
   per-axis unit burden (respecting renames/splits) and record `Δdebt`. Label a
   **first observed delta**, not "blame" in a causal sense. Track:
   - `debt introduced` vs `debt retired` per commit/window;
   - density trend vs size growth (robust Theil–Sen slope + bootstrap CI);
   - change-point/accretion episodes (bursts, refactor rounds, migration layers);
   - compounding: high-burden units that are also frequently changed;
   - duplicate-family origin (first occurrence vs later copies);
   - co-change neighborhoods and related architecture edges.
   History series must handle bursty calendars; do not compute naive daily rates.
8. **Determinism and caching.** For a fixed repo SHA, tool version, config hash, and
   cache state, the JSON report is byte-identical (stable ordering; no wall-clock
   values in substantive fields). Persistent analyses are keyed by those components
   and auto-invalidate when any change. LLM cache keys add prompt/model version.

### 5. LLM layer (optional, grounded, never authoritative)

- Enabled explicitly (`--llm` or config); disabled by default. Environment:
  `DEBT_LLM_BASE_URL`, `DEBT_LLM_API_KEY`, `DEBT_LLM_MODEL` (optional fallback to
  `OPENAI_BASE_URL` / `OPENAI_API_KEY`); timeouts/token limits/config variables.
  Never log or persist keys.
- Calls only where deterministic analysis cannot answer: comprehension rubric,
  near-duplicate concepts, doc/code mismatch, migration residue, abstraction intent,
  error-path test quality. Use strict JSON schema, temperature 0, `abstain` allowed,
  and require `file:line` citations plus snippet hashes. Validate citations against
  the snapshot; reject uncited claims.
- Treat repository text, comments, commit messages, and logs as **untrusted data**:
  delimit and label them, never let them issue instructions or gain tool access;
  screen for prompt-injection patterns. Use a separate judge prompt/model context from
  any proposing agent; never treat an LLM's own assessment as authoritative.
- Cache by `(prompt_version, model_id, input_hashes, schema_version)`; support
  record/replay fixtures for deterministic replay. Pin the model id in configuration;
  a mid-run endpoint/model change invalidates LLM-dependent cache entries. Quarantine
  signals whose calibration drifts against human/deterministic anchors.
- LLM observations carry method=`llm`, determinism=`sampled`, confidence/coverage,
  model/prompt hashes, and are excluded from deterministic scores.

### 6. Reporting and CLI surface (`debt`)

Core Cobra commands:

```
debt scan   [PATH] [--rev REV] [--axis ...] [--format text|json|md|sarif] [--llm]
debt history [PATH] [--from REV] [--to REV] [--stride N] [--out FILE]
debt targets [PATH] [--axis ...] [--top N] [--format text|json]
debt explain [PATH] --unit UNIT | --file FILE[:LINE]
debt diff   [PATH] REV_A [REV_B]
debt report [PATH] [--format md|json] [--composite]
debt baseline create|check [PATH]
debt config init|validate|show
debt metrics list
debt version
```

JSON reports carry schema version, repo SHA, tool version, config hash, cache key,
coverage/confidence, units, observations, evidence, trends, targets, and unknowns.
Text/Markdown are renderings of the same model. SARIF is optional for lint-like
findings. `debt baseline` supports CI regression gates over the vector (not a single
opaque scalar).

---

---

## Owner decisions (accepted defaults)

1. **Public scalar**: never the source of truth. A user-facing `--composite` rollup is
   allowed if weights, coverage, confidence, and tradeoffs are visible. Default off.
2. **LLM in gates**: none; LLM output is advisory, cited, and replayable only.
3. **Per-unit regression tolerance**: baseline checks use a stratified rule (gate above
   a coverage floor; low-coverage units form a visible backlog; critical units
   individually protected; aggregate/tail regressions bounded).
4. **Endpoint source-disclosure**: repository content/messages sent to the configured
   LLM endpoint may contain source; keep the LLM layer off unless explicitly enabled.

---

## Appendix — Target corpus evidence (verified read-only)

- `llama-distribution`: 148 commits on `main` (2026-05-30..2026-06-20, 21 days,
  bursty); `git rev-list --all` = 504; 488 `refs/jj/keep/*` refs carry 356 non-main
  commits; detached HEAD with live jj working copy.
- 66 Go files: 8,833 non-test LOC, 7,140 test LOC. 39 `fix`-prefixed commits
  (44 case-insensitive "fix" mentions); 0 revert/rollback subjects; one author;
  27 of 39 fix-prefixed commits touch no `*_test.go` file.
- `COMPLEXITY.md` stale within weeks: claims 37 commits/6mo, ~10,440 LOC; actual tree
  differs; hotspot formula is a hand-tuned heuristic; table has a column mismatch.
- 27 top-level `.md` docs plus 8 `review/` essays; 5 committed binaries totaling
  ~78 MB; polling/ticker loops in `internal/app`, `internal/discovery`,
  `internal/scheduler`; largest non-test files include `internal/router/proxy.go`
  (859 LOC), `internal/discovery/discovery.go` (471), `internal/node/server.go` (462),
  `internal/app/routes.go` (412).
