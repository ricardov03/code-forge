# Waste in reports

`code-forge report --slug <slug>` includes `waste` in text and `--json`. `--export <dir>` writes `waste.json`. It reads existing ledger rows only, excludes shadow rows and needs no run record or signature verification.

Rows carry `run`, `block`, `file` (nullable), `kind`, a stable `fingerprint`, `evidence`, `minutesLost` and `usdLost`. Session rows also identify the recorded provider, model and role when present. Order is run, block, file, kind, fingerprint. Fingerprints describe a kind and subject; run scoping keeps separate runs independent.

- `review_rounds`: a file has `review.round` or legacy `review.done` with `round >= 3`. `rounds` is its maximum recorded round. Minutes sum `review.result.duration_ms` after round 3 or later for that run/block/file; repeated result tickets count once. Round snapshots are not counted twice. Dollars stay unknown because result rows do not carry prices.
- `usd_unknown`: sessions (including background sessions) explicitly marked `usd_unknown: true`, grouped by run/block/file/role/provider/model with `count`. Minutes show measured session time exposed to unpriced work, not proven wasted execution. Dollars are unknown, never estimated from a missing price.
- `same_model_timeout_retry`: a `session` with status `timeout` followed by another session in the same run/block/file/content/packet/role/level/lens scope using the same nonempty provider and model. Different scopes may interleave. `count` counts these retries; minutes and dollars cover the timed-out attempts, using recorded duration and the normal report price helper. A distinct fallback provider/model does not trigger a row.

Measurements are observed lower bounds where only some durations/prices exist. An unavailable measurement is `null`, including both fields when the ledger has neither. Row kinds can overlap, so summing rows is not a total loss figure. No polling metric is inferred.

Fix-message counts are not present in the current ledger. The planned detector for blocks with more fix messages than review rounds remains pending a real event; coder sessions are not a substitute.

## Automatic found work at close

After a successful block close, code-forge reads the same waste observations for that run and block. An active autopilot grant records each new fingerprint through the existing found path with `source: speed`, evidence containing the waste row, and `from_block` naming the closed block. Repeated observations of the fingerprint in that run add no found row and do not increase `seen`; concurrent closes serialize this check. A later run may record the same fingerprint again.

The existing scope and severity rules still apply: waste is normal severity, so it normally becomes backlog work in `.code-forge/next-release.md` for the next release (B921), rather than joining the current run. Owner-sensitive evidence still waits for the owner. With no active grant (including stopped or expired grants), close only prints the waste; it records no finding or backlog line. Failed closes, stopped blocks and pending human checks do not run this hook. Reporting or recording errors warn and preserve the close outcome.
