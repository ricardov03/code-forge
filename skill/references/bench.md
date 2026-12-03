# Benchmarks

## MVP benchmark

Run `code-forge bench mvp --list`, then use a trusted workflow adapter:

```sh
code-forge bench mvp --driver /absolute/path/to/trusted-mvp-driver --version 0.33.0 --out bench/results/0.33.0.json --timeout 24h
```

Use `--id <frozen-id>` for a single case. The driver receives the project, public
brief and additive read-deny policy as JSON on stdin. It runs the unattended
workflow and returns measured USD, fix rounds, owner interventions, a complete
observed tool transcript and `audit_complete: true` as one JSON stdout object.
See [the driver protocol](../../docs/bench.md#trusted-driver-protocol).

Never show the hidden acceptance or source corpus to a coder. Preserve the
harness's `.code-forge.yml` read-deny entries through initialization and propagate
them to every agent/provider. Wait for all agents to exit before reporting.
Acceptance runs once, outside the project, after coding. A hidden read, missing
audit, edited policy or changed input voids the attempt. This relies on a trusted
adapter and complete transcript; it is not a same-user OS sandbox.

Brief ids include a twelve-character SHA prefix. A changed brief is a new id.
No network or Docker is needed by the frozen suites. Keep scripted test results
separate from real release measurements. Record the first full real run per
release in `bench/results/<version>.json`; existing results cannot be overwritten.
Publish the date, version, sample count and excluded attempts with any rate.
B1079 can use the same brief and adapter protocol for `/code-forge mvp` through
`mvp release`, counting owner actions only after the initial scope approval.

The frozen corpus has three choices: `task-cli-c3da463d97f8` (durable CRUD),
`notes-api-eb45dcdba6b8` (authenticated JSON-lines API), and
`expense-cli-0521e08741b5` (CSV reporting). Each brief is self-contained and asks
for README/public tests. Hidden reference fixtures validate the acceptance only;
never give them to the coding workflow. Keep old ids when adding revised briefs.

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
