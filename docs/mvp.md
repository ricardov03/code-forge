# MVP mode

## Strictness profile

Start with `code-forge run start --mode mvp`. MVP is a run mode because
brief/plan already describe how planning is selected; its build policy is stored
as `mvp_profile` in the run snapshot at start. Reloading project configuration
cannot change that frozen profile. No project config key is needed.

Small low-risk blocks use the existing L1 light kind (up to five exact files and
200 forecast lines). `block open` selects the level when `--level` is omitted.
Explicit higher levels are preserved. Auth, money, security, migration and
`proof.tiers.high.paths` ownership use code blocks at L2 or higher. Broad or
uncertain ownership and larger changes use full review too. Configure data paths
in `proof.tiers.high.paths` before starting the run.

Tests are required. Independent review and security checks remain in force;
MVP never opts into hand mutations or bypasses a gate. Plan, harden, architecture
and owner design/scope approvals retain their existing full workflow. This flag
selects build strictness; it does not approve scope or start the MVP clock.

The profile reuses the 0.30 speed levers. With an automatic MVP level, at most
two exact low-risk files, at most 40 forecast lines and one named behavior test,
`block open` selects the existing L0 trivial kind; named regression tests may
accompany it. Explicit higher levels remain intact. The existing live
`trivial.enabled: false` audit stop still refuses trivial dispatch.

Other low-risk light parts use one full review of the frozen block diff, with
the existing 1-in-10 audit, refuter and at most two fix rounds before an L3
patch. Sensitive paths keep per-file review. Review and proof policy are read
from the frozen profile even after a config reload; new config cannot raise the
MVP fix-round cap or remove a high-tier floor. These are existing switches,
not a second review engine.

### Parts of a feature

For build parts, open the first with `--part-of F1 --feature-parts B1 B2 B3`.
Open subsequent parts with `--part-of F1`. Membership is frozen on that first
open, so unopened parts count as pending; changing the list or adding a part
after delivery is refused. Put human checkpoints in preceding ordinary blocks.

Each part keeps the profile's tests and review. Close captures that part's owned
diff in an immutable git snapshot without changing a ref or the live index.
After every declared part is closed, code-forge merges those snapshots (including
parts in independent worktrees), signs `mvp.feature_review_queued`, and queues
one full L2 review of the whole feature diff. Conflicting part diffs refuse the
last close until reconciled. A full feature packet above the frozen review
budget fails closed; choose the budget before starting the MVP run.

The queue uses a `feature-…` review-only block. `review-file --wait-block <id>
--run <run>` shows its outcome. Publication is idempotent and land recovers a
pending publication after an interrupted close. `block land` waits for a signed
full feature result covering every delivered file; individual part approvals or
per-file fallback do not satisfy it. Changing a delivered part makes the result
stale. This review does not replace any part's high-tier/security review.
