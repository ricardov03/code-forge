## Reviewer bench

Reviewer recall observations count judge-confirmed findings a reviewer missed.
The worker records `review.recall` rows before session summaries drop findings.
`ledger outcome --scan-git` supplies reverted outcomes; statistics associate each
with the latest preceding review of its file and block. Repeated observations
and repeated revert scans count once. A revert is an escaped-bug signal, not a
claim that every change in that file was wrong. Schema failures remain unavailable.
Recall collection alone does not change adaptive routing.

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
