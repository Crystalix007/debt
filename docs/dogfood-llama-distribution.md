# Dogfood run: `debt` on `../llama-distribution`

This is **dogfood evidence** (the analyzer runs deterministically end-to-end on a
real repository), not proof of measurement validity. It is one small repository
with no ground-truth labels; see `docs/design.md` for the validity program.

- Tool/schema: `debt 0.1.0`, `debt.report/v1`, `debt.history/v1`, `debt.targets/v1`
- Target: `../llama-distribution` at `HEAD` = `a44e35f70a4aa3ab421aeb8ef808877b1c98eec4`
- Config hash: `sha256:82e9adf549fde1cb9614b819e9d392b94c4563789ca3aff95821aa662fdd04e0`

Commands used (read-only; no files were written into the target):

```sh
debt scan ../llama-distribution --format json
debt history ../llama-distribution --stride 20 --format json
debt targets ../llama-distribution --top 5 --format json
debt explain ../llama-distribution --unit repo --format json
debt explain ../llama-distribution --file internal/router/proxy.go --format json
```

Repeated runs were byte-identical for `scan`, `history --stride 20`, `targets`,
`report --format md`, `explain`, `diff`, and `baseline create/check`.

## Snapshot and eight-axis vector
Snapshot at `HEAD`: 99 files, 66 Go files (18 test), 1 committed binary, 0
excluded, 0 parse failures; history window 100 commits, first-parent only.

| Axis | Status | Coverage | Confidence | Density | Mass | Systemic | P50 | P90 | Max |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| comprehension | measured | 1.000 | 0.982 | 0.089 | 15.077 | - | 0.062 | 0.219 | 0.877 |
| coupling | measured | 1.000 | 0.994 | 0.050 | 2.369 | - | 0.000 | 0.154 | 0.538 |
| accretion | measured | 1.000 | 0.819 | 0.066 | 1.311 | 0.190 | 0.000 | 0.213 | 0.494 |
| fragility | measured | 1.000 | 0.924 | 0.192 | 6.717 | 0.517 | 0.121 | 0.517 | 0.945 |
| correctness | measured | 1.000 | 0.925 | 0.199 | 8.516 | 0.000 | 0.146 | 0.478 | 1.000 |
| malleability | measured | 1.000 | 0.875 | 0.046 | 2.645 | - | 0.000 | 0.192 | 0.569 |
| performance | measured | 1.000 | 0.917 | 0.097 | 3.104 | - | 0.000 | 0.304 | 0.470 |
| operations | measured | 1.000 | 1.000 | 0.652 | 0.740 | 0.305 | 0.305 | 1.000 | 1.000 |

## Top remediation targets (`--top 5`)
Format: `unit` (priority / severity / exposure).

- comprehension: `file:internal/router/proxy_test.go` (0.667 / 0.877 / 0.760),
  `file:internal/router/proxy.go` (0.594 / 0.660 / 0.900)
- coupling: `package:internal/app` (0.416 / 0.538 / 0.800),
  `package:internal/dashboard` (0.333 / 0.405 / 0.850)
- accretion: `file:internal/node/server.go` (0.191 / 0.251 / 0.920),
  `repo` (0.161 / 0.190 / 1.000)
- fragility: `file:internal/router/proxy.go` (0.754 / 0.906 / 0.900),
  `file:internal/node/server.go` (0.664 / 0.780 / 0.920)
- correctness: `package:internal/app` (0.800 / 1.000 / 0.800),
  `package:internal/scheduler` (0.567 / 0.667 / 0.850)
- malleability: `package:internal/router` (0.512 / 0.569 / 0.900),
  `package:internal/discovery` (0.436 / 0.545 / 0.800)
- performance: `file:internal/node/server.go` (0.289 / 0.343 / 0.920),
  `file:internal/router/proxy_test.go` (0.222 / 0.319 / 0.760)
- operations: `file:llama-distributor` (0.435 / 1.000 / 0.435),
  `repo` (0.305 / 0.305 / 1.000)

## History (first-parent, stride 20)
Range `f8c71002808e331a8ac943cc0dea8a8c1def549e` ..
`a44e35f70a4aa3ab421aeb8ef808877b1c98eec4`: 148 commits total, 9 sampled, 118
measured delta events. Theil-Sen slopes are per sampled commit index; 95% CIs
include zero unless noted:

- comprehension mass +0.051, CI [-0.011, 0.103], median delta +0.722
- fragility mass +0.042, CI [-0.087, 0.144], median delta +1.073
- correctness mass +0.028, CI [-0.038, 0.080]
- performance mass +0.008, CI [-0.001, 0.022]
- operations density +0.002, CI [0.000, 0.016]; operations becomes measured at
  sample 3 (`d1aa770fe8`) at density 0.652 when the binary enters history
- density slopes for comprehension, coupling, accretion, malleability and
  performance are ~0.000; systemic is `unknown` for comprehension, coupling,
  malleability and performance
- the root sample has only fragility measured (0.333) and operations 0.000

## Explain highlights
`explain --unit repo`:

- fragility 0.517 (fix_rate 0.290, revert_rate 0.000, single_author_share 1.000)
- operations 0.305 (one committed binary `llama-distributor`, 14,671,538 bytes;
  generated_files 0)
- accretion 0.190 (duplication ratio 0.046)
- correctness 0.000 (test/code line ratio 0.896)

`explain --file internal/router/proxy.go`:

- fragility 0.906 (churn 20 commits, fix_without_test 6)
- comprehension 0.660 (594 code lines in an 859-line span)
- correctness 0.469 (8 ignored errors plus panic findings)
- performance 0.166 (goroutine spawns, nested loops, polling calls)
- coupling 0.000 (no external imports)

## Caveats
- Determinism and git plumbing held across repeated runs; the target was not modified.
- This does not establish construct or predictive validity: one repository, one
  author, no reverts in the window, and no labeled ground truth. Use the synthetic
  suite and the design's validity plan before treating axis values as fitness.
