# Benchmarks

## MVP benchmark

`code-forge bench mvp` measures a fixed brief in a fresh temporary project. It
runs the hidden acceptance once, after coding finishes. No hidden diagnostics
are returned to the coding workflow. The command exits 0 only when every attempt
passes, 1 for unsuccessful attempts or execution errors, and 2 for invalid inputs.

```sh
code-forge bench mvp --list
code-forge bench mvp --driver /absolute/path/to/trusted-mvp-driver --version 0.33.0 --out bench/results/0.33.0.json --timeout 24h
```

`--id <id>` selects one brief; omitting it runs the corpus in sorted order.
`--corpus <directory>` defaults to `bench/mvp`. `--json` is accepted; output is
always JSON. Existing result files are never replaced. The first real-model run
per release belongs in `bench/results/<version>.json`. Scripted test results are
fixtures, never published performance measurements.

A brief directory contains `brief.md`, `manifest.json`, and `hidden/accept.go`.
The manifest pins SHA-256 of the exact brief and suite bytes. The id ends with the
first twelve brief hash characters: a changed brief needs a new id. Symlinked
inputs and changed hashes are refused before coding. Inputs are checked again
after coding; the suite executes from the originally pinned bytes. The acceptance
is a standalone Go program taking the project directory as its sole argument,
returning 0 for success. It runs outside the project, with local Go toolchain,
proxy/sumdb disabled, no Docker, and a two-minute build/execution budget after
the coding deadline. Corpus suites must use only the standard library and no
network. A suite compile failure voids the attempt.

### Frozen corpus

| Id | MVP | Acceptance exercises |
| --- | --- | --- |
| `task-cli-c3da463d97f8` | Persistent task CRUD CLI | ids, Unicode titles, ordered list, completion, deletion, rejected writes and restart persistence |
| `notes-api-eb45dcdba6b8` | Authenticated durable notes API over JSON lines | authorization, CRUD, malformed-line recovery, error statuses and restart persistence without sockets |
| `expense-cli-0521e08741b5` | CSV expense report CLI | quoted fields, exact cents, refunds, sorted groups, filters, invalid rows and input preservation |

All three use Go and the standard library, no dependencies, network or Docker.
Each public brief includes the full interface and asks for a README and public
tests. `hidden/accept.go` scores runtime behaviour; `hidden/reference.go.txt` is a
correct deterministic fixture used only by the corpus-validation test. Neither
hidden file goes into the coding project. All correct fixtures pass and a broken
executable fails each suite; those checks are not real-model benchmark results.
The brief names and hashes are frozen. To revise scope, add a newly hashed id
and retain the previous case so historical release results remain comparable.

For B1079, choose one id with `--id` and use the trusted adapter for the complete
`/code-forge mvp` flow. The JSON-lines API deliberately needs no listening port,
so both validation and future unattended runs remain offline-capable.

### Trusted driver protocol

`--driver` names one executable, without shell interpolation or arguments. The
harness calls it with the fresh project as cwd and a single JSON request on stdin:

```json
{"schema_version":1,"id":"example-0123456789ab","project_dir":"/tmp/run/project","brief_file":"/tmp/run/project/BRIEF.md","read_deny":["/source/bench/mvp/**","/tmp/run/hidden/**"],"claude_disallowed_tools":["Read(//source/bench/mvp/**)","Read(//tmp/run/hidden/**)"],"deadline_utc":"2026-12-03T12:00:00Z"}
```

The driver is a trusted workflow adapter, separate from the model. It reads the
brief, runs the chosen unattended flow, and waits for **all** coding processes to
exit. It merges provider/project settings into the supplied `.code-forge.yml`,
preserving `coder.read_deny`, and propagates the request's policy to every agent
and child workflow. Claude patterns use the existing B1032 renderer; adapters for
other providers must enforce the equivalent policy. Drivers must not expose the
source corpus, manifest, hidden suites or trusted telemetry channel to models.
For B1079, this adapter invokes `/code-forge mvp` through `mvp release` after the
single initial scope approval; it counts subsequent owner interventions.

The driver's stdout is exactly one JSON report; operational logs go to stderr:

```json
{"schema_version":1,"usd":0.25,"fix_rounds":0,"owner_interventions":0,"audit_complete":true,"transcript":"complete tool-use transcript from every coding agent"}
```

`usd` is the measured total from workflow usage accounting, not a model estimate.
`fix_rounds` counts workflow repair rounds before the single hidden evaluation;
`owner_interventions` counts owner actions after initial scope approval. Report
all three, including explicit zeros. `audit_complete` certifies a complete
observed tool stream (plain commands, Claude JSONL, or Codex JSONL), never a model
summary. Missing measurements, incomplete/unsupported audit, observed denied
reads, removed deny policy or changed frozen inputs void a run. Hidden access is
checked using the existing transcript scanner. This is a policy/audit boundary
between trusted driver and model, not an OS sandbox against malicious same-user
processes or a dishonest adapter. Relative/obfuscated reads and omitted events
must be resolved/reported by the adapter; do not publish unverifiable runs.

The hidden evaluation tree is created only after the driver exits, with a new
unpublished random path. The deny list covers the evaluation path prefix and the
original corpus, including canonical symlink spellings. The harness terminates
remaining process-group children, then scores a private copy of the project so
independently detached agents cannot keep editing the known coding tree during
acceptance. Drivers must still join all agents. Snapshots omit `.git` and
`.code-forge`, reject symlinks/non-regular files, and cap files at 10,000 and
bytes at 64 MiB. Temporary projects, snapshots and suites are removed afterward.
The driver inherits the operator environment except `CODE_FORGE_RUN_ID`; only
acceptance build/execution receives the offline Go and isolated Git overrides.

### Measurements

Each result records date, id, brief/suite/driver/transcript SHA-256, elapsed wall
seconds including the acceptance, measured USD, repair rounds, owner interventions,
`first_pass`, outcome and an optional reason. Unknown measurements are JSON null,
never invented zeros. `first_pass` means the hidden suite passed with zero workflow
repair rounds. `summary.first_pass_rate` divides first-pass successes by scored
`passed`/`failed` attempts; it is null when none are scored. `void` and
`driver_error` attempts stay in the record and attempted count. Always publish
sample count and exclusions beside a rate. Schemas live under `schema/bench-mvp*`.

The bench dispatcher registers this lane's `runBenchMVP` at combine time using
`benchSubs["mvp"] = runBenchMVP`; it is intentionally owned by the reviewer lane.

## Reviewer bench

Reviewer recall observations count judge-confirmed findings a reviewer missed.
The worker records `review.recall` rows before session summaries drop findings.
`ledger outcome --scan-git` supplies reverted outcomes; statistics associate each
with the latest preceding review of its file and block. The scan recognizes
legacy `review.done`, Go `review.approved`, and Go `review.result` rows with
`approved: true`; failed Go review results do not supply revert attribution. Repeated observations
and repeated revert scans count once. A revert is an escaped-bug signal, not a
claim that every change in that file was wrong. Schema failures remain unavailable.
Recall collection alone does not change adaptive routing.
Review exclusions in close, requeue and worker paths resolve nested Go vendor
trees using the checkout root and `vendor/modules.txt`; explicit `review.exclude`
lists replace the defaults.
Escaped-review drafts are captured immediately after a failed gate or a newly
recorded git-revert outcome, without waiting for another review ticket. Historical
approvals must authenticate against their run signer; drafts stay unscored in
`.code-forge/bench/review/drafts/<run>/` until manually confirmed and promoted.
Worker refreshes capture only their own run. Use `code-forge bench review --drafts
--run <id> --json` to read that run’s candidates, including existing tracked
`bench/review/drafts/` files; omit `--run` to list all local candidates. Drafts
never enter scoring automatically. After confirming a defect, reconstruct and
freeze its case in `bench/review/cases.json` using the existing corpus contract.

The scored corpus is `bench/review/cases.json`: 24 cases across three difficulty
levels, including two clean controls, a B1027 closed-book routing recreation,
and public-safe GATE6FIX/GATE7FIX money-bug analogues. These analogues use no
customer code or data and do not claim to reproduce the original private patches.
Each case freezes its context, before/after source, diff and expected findings by
SHA-256 of its compact JSON object. A changed digest refuses the corpus. Ground
truth is withheld from reviewer prompts. Only listed frozen cases are scored.

Run `code-forge bench review --json` to compare every configured reviewer route;
`--models a,b` filters model names and `--cases <dir>` selects another frozen
corpus. The dispatcher also lists available subcommands for unknown verbs.
The command uses normal closed-book reviewer sessions and validates their
schema, hunk coverage and output floor. Each route runs independently without
following fallbacks. Input fixtures are read-only; packets and session working
directories are temporary. Expected findings are never sent to the reviewer.

Output contains `precision`, `recall`, `f1`, `usd`, `median_s`, TP/FP/FN and
`unavailable` per provider/model/effort/level route. Scoring matches file and
overlapping line ranges one-to-one; duplicate predictions are false positives.
This is location-based scoring, so release calibration must inspect semantic
false matches. Nits are excluded. An always-approve reviewer has zero recall
on bug cases and undefined precision (`n/a` in text, `null` in JSON). Failed
sessions miss expected bugs and increment unavailable; they never count as
clean approvals. Unknown cost stays null; known USD is the normal session
estimate. Latency is measured wall time, including session startup.

Results are signed `bench.review` ledger rows with the corpus SHA. By default
the command creates and ends a benchmark run without starting a worker;
`--run <id>` records into an existing run of the same workspace and project.
Release calibration command: `code-forge bench review --cases bench/review --json`.
A real full corpus run is a release step; offline tests use fake reviewer CLIs.

Benchmark results can steer adaptive review routing, but only when you opt in.
`review.adaptive.use_bench` defaults to `false`. With `true`, a route's measured
score (availability × (1 − waived share) ÷ median seconds) is multiplied by the
latest completed benchmark recall for the same provider, model, effort and level.
Only results with a valid signature from their source run, at most 14 days old
and inside `review.adaptive.window_days`, count; unavailable cases are left out.
A route with no usable benchmark data keeps its score. Measurement floors,
exploration, explicit pins and closed-book eligibility still apply.
