# MVP mode

## Estimates

Per-block estimates are deterministic and name their source (`default` or `pace`).
The default is `ceil(forecast lines / 10)`, clamped to 8–45 minutes, based on
code-forge's small-block history. After five usable closed blocks in the project's
ledger, pace is total forecast lines divided by total open-to-close wall minutes;
the estimate becomes `ceil(lines / pace)`, with a one-minute minimum.
Intervals follow the report's first dispatch/open to last close. Reopened blocks
without a new close and samples without positive lines or duration are excluded.
These are estimates, not promised completion times. A cut is a snapshot: later
pace measurements do not silently change approved scope.

## mvp cut

`code-forge mvp cut --plan plans/full.md [--hours 24] [--coders 4]
[--out plans/<slug>/mvp-scope.md] [--json]` proposes scope. It writes Markdown
and a same-stem JSON machine contract, version 1. JSON stdout equals the JSON
artifact. No clock starts and no approval is granted by proposing a cut.

Use the existing plan block table (`id`, `owned_files`, `acceptance`, forecast
`lines`, `depends_on`). Optional columns `story`, `activity`, `moscow`, and `page`
are accepted by plan check. Story defaults to block id, activity to `General`,
MoSCoW to `Should`. Set `activity` for every backbone activity. `page` is a
portable design screen id; multiple stories may share a page.

Before cutting, run `code-forge design init --plan plans/full.md`. It fills
`design/design.json.scope` with each unique `page` id in full-plan order,
including pages deferred to later phases. Existing screen files and approval
locks are preserved. Plans without page ids refuse with `design_scope_missing`;
invalid ids refuse with `design_scope_page`.

Create the full-scope designs and have the owner sign them with
`code-forge design approve --from <review>`. `mvp cut` synchronizes scope again
and requires the same `allApproved: true` result as `design status --json`.
Missing, stale or partial approvals refuse with `mvp_design_not_approved` and
write no cut. Even a page marked Won't must have an approved design. The cut's
`design_sha` records the approved design input hash. No approval is delegated.


Capacity minutes = min(hours × 60 × coders × 0.75 utilisation,
hours × 60 / 5 × mean estimated block minutes). The second term caps work
at the serial land queue's assumed one landing per five minutes. Both constants
are planning defaults. Must stories are selected first in plan order, then
Should stories. Each addition includes all transitive dependencies. Must effort
is at most 60% of capacity; all In effort is at most 80%, reserving the rest as
buffer. Could stories enter only as dependencies; Won't stories never enter.
Cycles, unknown dependencies, duplicate ids and missing positive lines refuse.

The output records plan and design hashes, estimate source, In/Out tables,
phase 2 deferrals and named risks. `walking_skeleton_missing: <activity>` means
no In story covers that activity; `skeleton_ok` is false. Review that risk before
approving the scope. `must_out` identifies Must work that exceeds the time box.
Results preserve plan order and contain no clock-dependent data.
