# Current versus next: the `debt` analyzer

## Short answer

**Current:** the `debt` analyzer is implemented and deterministic. It reports a
coverage-aware 8-axis vector, history trends, targets, explanations, diffs,
baselines, and a compact agent-facing `brief`, with an optional cited LLM layer.
Recent analyzer improvements include phase-invariant duplicate detection, closure
control-flow attribution, and transitive dead-code reachability.

**Next:** continue normal analyzer development: strengthen tests and docs, validate
signals on more repositories, and calibrate the optional LLM layer if desired.

## At a glance

| Area | Current | Next | Done when |
| --- | --- | --- | --- |
| Analyzer | Deterministic 8-axis vector, history, targets, explain, diff, baseline, brief, optional LLM | Keep stable and extend coverage | Tests and docs match the implemented CLI surface |
| History | CSV and offline HTML output; trend sweeps and causal baselines | Add richer trend views as needed | Output remains deterministic and byte-stable |
| Signals | 8-axis registry with evidence, coverage, confidence, versions | Add or refine signals with focused fixtures | Each signal has tests, evidence, and documented normalization |
| Optional LLM | Off by default; cited, cached, replayable, advisory only | Calibrate against deterministic anchors before any stronger use | LLM remains excluded from deterministic scores |

## What is true now

- The `debt` analyzer is deterministic and reports a coverage-aware 8-axis vector,
  history trends, targets, explanations, diffs, baselines, and a compact
  agent-facing `brief`.
- Output is byte-identical for the same repository commit plus tool, config, and
  cache version.
- Missing measurements are reported as `unknown`, never zero debt.
- `--composite` is human-only, off by default, and never the source of truth.
- The optional LLM layer is off by default, citation-validated, cached, and
  excluded from deterministic scores.
- Accepted analyzer improvements are present in the current tree: phase-invariant
  duplicate-clone sampling, closure control-flow attribution for cyclomatic/nesting
  metrics, and transitive unreferenced-function reachability.

## What is not true yet

- The analyzer does not prove runtime behavior or code correctness by itself.
- There is no hidden real-repository benchmark vault.
- The optional LLM layer is not calibrated to a stable standard.
- `docs/design.md` is a design reference, not a specification of every CLI flag;
  see `docs/analyzer-reference.md` for the command surface.

## Next steps, in order

1. **Keep the CLI contract stable.** Add features behind flags/defaults that do not
   change existing JSON output.
2. **Expand signal coverage with tests.** Each new signal needs focused fixtures,
   evidence (`path:line` or metric), coverage/confidence, and versioned normalization.
3. **Validate on real Go repositories.** Use deterministic fixtures and local
   repositories to check ranking and false-positive behavior.
4. **Calibrate LLM output if enabled.** Keep it advisory, cached, cited, and out of
   deterministic scores.

## Words used here

- **Analyzer:** the `debt` CLI that measures software debt.
- **Axis:** one of the eight debt categories.
- **Observation:** one measured signal on one unit, with evidence and confidence.
- **Coverage:** how much of the relevant source was measured.
- **Confidence:** how reliable a measurement is; missing evidence is `unknown`.
- **Baseline:** a stored versioned snapshot used for regression checks.
- **Brief:** a compact bounded summary intended for agent prompts.
- **Composite:** an optional human-only rollup of the eight axes.

## Related documents

- [analyzer-reference.md](analyzer-reference.md) — commands, options, configuration.
- [design.md](design.md) — architecture and measurement principles.
- [dogfood-llama-distribution.md](dogfood-llama-distribution.md) — target corpus notes.
