# MVP strictness

Use `run start --mode mvp` after the normal full-scope planning, hardening,
architecture and design workflow. The immutable run `mvp_profile` selects L1
light blocks only for small, exact, low-risk ownership. High-tier, auth, money,
security and migrations require L2 code blocks and full review. Set data-path
floors before starting. Let `block open` choose the level or request a higher one.
Always provide tests, run gates and obtain independent review. No hand mutations.
`run reload` does not replace the profile; a different profile requires a new run.
This mode does not sign owner approvals or start a delivery clock.

For automatic levels, tiny risk-zero changes reuse the trivial lane (L0,
≤2 files, ≤40 lines, one named behavior test plus regressions). An explicit
higher level is preserved; the live trivial audit stop still applies. Low-risk
light changes reuse frozen block-diff review, the refuter and max two fix rounds
then an L3 patch. High-tier ownership stays per-file. Do not bypass these
existing risk, audit, named-test or security checks to meet the clock.

Declare the entire build feature up front: first `block open ... --part-of F1
--feature-parts B1 B2 B3`, then `--part-of F1` on each later part. Never invent
membership after parts close. Keep owner checkpoints in preceding ordinary
blocks. Per-part tests and reviews stay required. The final close queues one
full L2 review of the assembled feature diff under a `feature-…` review-only
block. Wait for its signed approval before land; the land guard enforces this.
Resolve any snapshot merge conflict before closing the last part. A packet over
the frozen full-review budget stays blocked; it is never truncated or waived.

# MVP mode

Estimates name `default` until five usable closed project blocks, then `pace`.
Default: ceil(forecast lines / 10), clamped to 8–45 min. Project pace: aggregate
forecast lines / measured first-open-to-last-close minutes; estimate ceil(lines /
pace), minimum one minute. An open/reopened block is excluded until closed.
See [MVP guide](../../docs/mvp.md).

Run `code-forge mvp cut --plan <full-plan> --hours 24 --coders 4` before scope
approval. Read both In/Out and risks; the same-stem JSON is the version 1 contract.
Capacity uses 75% utilisation and is capped at one serial land / five minutes.
Must ≤60%, total In ≤80%; dependencies are included as a group. Every activity
needs an In story (`walking_skeleton_missing` otherwise). Optional plan columns:
`story`, `activity`, `moscow`, `page`. Defaults: block id, General, Should.

Populate the full design scope with `code-forge design init --plan <full-plan>`.
Every page id, including Out pages, needs an owner-approved design via
`code-forge design approve --from <review>`. The cut synchronizes unique page ids
in plan order and refuses `mvp_design_not_approved` until the same report as
`design status --json` has `allApproved: true`; it writes no cut on refusal.
`design_sha` is that report's input hash. Missing page ids refuse
`design_scope_missing`; use a `page` column with kebab-case screen ids.

## Approval

Have the owner run `mvp approve --run <r> --scope <scope.json>` at a terminal.
The confirmation signs `mvp.approved` and starts the clock once. Before this,
record approved plan and harden outcomes using `outcome record --step <plan_sha>`
on this run; architecture must pass and the current full design must have its
signed owner outcome. Use `autopilot start --mvp --until-done` for the approved
In list. Current scope bytes must match the signed SHA. Never approve or trim
scope as the delegate; `mvp:approve` is a fixed deny scope.

## Status

Use `mvp status --run <r> [--json]` to read the signed MVP's elapsed/target
hours, done/In, burn line, at-risk proposal, ETA and estimate source. No signed
`mvp.approved` row means exit 1 (`not an MVP run`). Only the owner changes scope.

## Drop

Only the owner at a terminal outside a managed session may use
`mvp drop --run <r> --block <id,...> [--reason <text>]`. Never drop as the
delegate: `scope:drop` is fixed-denied. The owner confirms all listed transitive
dependents together. Dropped blocks leave the active planned queue and move to
Out, phase 2, in the scope JSON/Markdown. One signed `mvp.scope_drop` revision
records the prior/new scope SHA and reason without restarting the clock.
Autopilot restart and worker clock ticks read the signed revision chain, so
dropped blocks stay out of the queue, remaining estimates and drop proposals.

## Release

After all approved In blocks land, obtain a full green gate run on current
content, then run `mvp release --run <r> [--json]`. Configure the run's
`mvp.release.tag` (default `mvp-1.0.0`), `mvp.run_check.command` (required local
smoke command) and `mvp.run_check.timeout` (positive duration, default `2m`).
`config fix` leaves omitted release keys and explicit values unchanged; omitted
tag and timeout keys use the runtime defaults, and `init` writes them for new projects.
The delegate may release. A failing check creates no release commit or tag.
Success adds a dated CHANGELOG section, a local commit and tag, and signed
`mvp.released` evidence. Never push or deploy as part of MVP delivery.

## No clock

Have the owner run `mvp start --no-clock --plan <full-plan> --run <r>` at a
terminal after the same signed prerequisites as scope approval. Confirm the
whole-plan hash and module order once; the delegate cannot approve it. All
blocks enter scope, including Could/Won't. Activities form whole modules in
dependency order; cross-module cycles refuse. Preserve the approved plan and
`.code-forge/mvp/no-clock-scope.json`. Start grants until-done for the entire
scope without a target or deadline. Deliver one module before proceeding to the
next: block open and land enforce this order. The last block's land runs full
gates and releases the module with the configured local run check. Retry a failed
delivery with `mvp release` after fixing the gate or local check.
Module tags append `-module-N`; signed release evidence names the module and
blocks. Closing all blocks keeps the grant active until the final module release.
Progress reports remain every
four hours without risk or overrun alerts. No extra configuration is needed.

## After the MVP

Use `mvp next --run <r> [--json]` after the signed local release. Keep the
approved full plan unchanged until promotion. The returned `pipeline` preserves
Out ids and dependencies at normal per-risk levels; `plan` points to the phase 2
block plan under `.code-forge/mvp-next/<run>/`. The run switches to normal plan
mode; phase 2 uses a normal grant with the Out ids, not the In-bound MVP grant.

Read `debt`: delivered high-path L1 blocks and unfinished full L2 feature-group
reviews are queued under their named review-only blocks. Wait for independent
full L2 approval with `review-file --wait-block <review_block> --run <r>` and
resolve findings normally. Phase 2 single or batch land stays blocked until all
exact-snapshot debt reviews pass. A repeated `mvp next` recovers the signed
pipeline and retries publication. It does not reset the approved clock.
