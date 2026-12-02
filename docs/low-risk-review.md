# Low-risk review

Light and trivial blocks whose files all have risk below 1 use
`review.max_rounds_low_risk` (default 2, minimum 1). They keep their coder
level for those rounds, then take the existing one-time L3 patch immediately.
The patch check still runs. Warnings left after it need the existing fresh
agent waiver with evidence (`block waive --yes`), or the block stays stopped
for backlog handling. Critical findings cannot receive an agent waiver.

Ordinary blocks, risk at least 1, configured high-tier paths and built-in
money/security paths keep the ordinary per-file cap (default 4). Project
owners should declare any additional sensitive paths in `proof.tiers.high.paths`.
See [the example](../examples/low-risk.yml). This cap is a protected limit
when reloading config during autopilot.

### Refuter before fixes (B1044)

Findings of severity warning (major) or critical first reach the
existing L3 agent-waiver judge with the cited code, without a coder reply.
One evidence-backed vote refutes a warning; two fresh votes must agree to
refute a critical. Refutations become advisory, consume no fix round on an
otherwise empty round, and appear separately at close. They are signed
`review.refuted` decisions, never waivers. Missing evidence, timeouts, invalid
answers, moved content and ledger failures retain the original finding.
The worker wires the refuter judge separately from the L2 recheck session;
a reviewer-only caller retains findings without sending it judge packets.

### Frozen block diff (B1046)

When every owned file in a light/trivial block has risk below 1 and the
whole diff fits `review.budgets.full_in`, one full review sees a frozen Git
commit. The worker uses a private index and leaves the live index alone.
Every approval names the frozen commit and file content hash. A live edit
during review makes the batch stale. High-tier, money/security, unavailable
risk assessments and oversized diffs keep per-file review; diffs are never
truncated to fit. With no System 1 key, the existing rules risk floor applies.
Frozen batches retain the signed `review.light_batch` reservation (round and
content signature) and its two-session cap across worker restarts. A separate
`review.frozen` event records the commit, session and files. Cached peer
outcomes reuse that session without reserving another batch.
Cross-run frozen reuse requires the full batch cache identity described in
[review-cache.md](review-cache.md); a hit still performs any sampled audit.

### File checks and audits (B1047)

The block session must return one `resolved` entry per file: `id` is its path,
`current_lines` copies its content hash, and `why` describes the check. A
missing, duplicate or mismatched entry makes the batch unavailable. Any
finding, including a nit, sends that file through per-file review.
The optional B1036 `found` array remains available alongside these checks:
each entry contains `title`, `evidence` and `label`. Frozen sessions and their
per-file audits send valid entries to the existing review-source intake.
Malformed found work is dropped with a warning under the existing B1036
rules; it does not replace or relax any required file check.

A stable SHA-256 sample of run ID and block ID selects one in ten blocks for
a full per-file audit of the same frozen commit. An unavailable audit blocks
approval; an audit finding also enters per-file review. Each signed file
approval cites `review_session` and `tree_sha`; close still remeasures every
file hash. System 1 risk scores are also retained by the ordinary review
path, so a higher score cannot acquire the low-risk round cap on fallback.

After a batch finding, further work in that block stays on the per-file
path. A new content hash cannot restart the batch or bypass fix-loop state.
