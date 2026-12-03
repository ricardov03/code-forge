# MVP mode

## Delivery flow

Use `/code-forge mvp` in the skill for this complete workflow. The
[skill reference](../skill/references/mvp.md#end-to-end-flow) gives the ordered
operator instructions. Delegate steps are for the orchestrator/delegate within
the owner's authorization; coders work only on their assigned blocks.

1. **Prepare and approve the full project.** Start
   `code-forge run start --mode mvp --run <r>` with the protected-path and local
   check configuration set. Plan and harden the whole scope with owner approval.
   Include [architecture decisions](architecture-step.md) and validate them
   with `code-forge architect check` and `code-forge plan check <full-plan>`
   (B836). Record approved plan/harden outcomes on this run, each with
   `code-forge outcome record <outcome.json> --step <plan_sha>`.
   See [Strictness profile](#strictness-profile) and [Approval](#approval).
2. **Prepare all designs; owner signs.** The delegate runs
   `code-forge design init --plan <full-plan>` and prepares every page, including
   deferred pages. Only the owner signs at a terminal with
   `code-forge design approve --from <review>` before any grant.
   See [mvp cut](#mvp-cut) for full-design coverage.
3. **Delegate proposes:**
   `code-forge mvp cut --plan <full-plan> --hours 24 --coders 4`.
   Read In/Out and risks with the owner; see [mvp cut](#mvp-cut).
4. **Owner approves at a terminal:**
   `code-forge mvp approve --run <r> --scope <scope.json>`.
   No `--yes`, no active grant; this starts the soft clock once.
   Signed prerequisites bind to the exact plan SHA; see [Approval](#approval).
5. **Owner grants; delegate builds, tests, reviews and lands:**
   `code-forge autopilot start --run <r> --mvp --until-done --delegate L2 --allow close:routine`.
   The grant uses the approved In list. `plan:approve`, `design:approve`,
   `mvp:approve` and `scope:drop` are fixed-denied to delegates.
   See [Soft delivery clock](#soft-delivery-clock).
6. **Delegate monitors:** `code-forge mvp status --run <r>` and signed progress
   reports every four hours by default. An overrun keeps delivery running.
   See [Status](#status) and [Soft delivery clock](#soft-delivery-clock).
7. **Owner may reduce scope when at risk:**
   `code-forge mvp drop --run <r> --block <id,...> --reason <text>`.
   Only an owner terminal outside managed sessions may confirm; proposals never
   apply themselves. Dependents move to phase 2 too. See [Drop](#drop).
8. **Delegate releases:** `code-forge mvp release --run <r>` after landed In
   scope and current full green gates. The local run check must pass before the
   CHANGELOG commit and local tag; no push or deployment. See [Release](#release).
9. **Delegate promotes:** `code-forge mvp next --run <r>` keeps the MVP, creates
   the phase 2 plan from Out work and queues full L2 hardening debt. Clear debt
   before phase 2 land, then use a normal phase 2 grant.
   See [After the MVP](#after-the-mvp).

**No-clock variant:** after steps 1–2, the owner runs
`code-forge mvp start --no-clock --plan <full-plan> --run <r>` at a terminal.
It replaces the cut, scope approval and separate grant with whole-plan approval
and its own until-done grant. The delegate delivers modules in dependency order;
land automatically gates and releases each completed module with the local run
check. Retry failed delivery with `mvp release`. Four-hour reports have no
target, risk or overrun; the final module release ends the grant.
See [No-clock whole-project delivery](#no-clock-whole-project-delivery).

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

## Approval

The owner runs `code-forge mvp approve --run <r> --scope <mvp-scope.json>`
at a terminal and confirms the displayed JSON, including In, Out and risks.
There is no `--yes`. An active autopilot grant cannot approve scope.

Before approval, record approved `plan` and `harden` outcomes with the existing
`outcome record <outcome.json> --step <plan_sha>` workflow on this run. Use the
full `plan_sha` from the cut as the step id. This binds the prerequisite evidence
to that exact plan; host plan-mode approval alone is not a signed CLI record.
`architect check` must pass, and `design approve` must have signed the current
full-scope design outcome. Missing or stale prerequisites are named and refused.

The signed `mvp.approved` row freezes the scope SHA, full scope, start and target
(start + scope hours). Approval cannot reset an existing clock. Start delivery
with `autopilot start --run <r> --mvp --until-done --delegate L2
--allow close:routine`. MVP dispatch checks current scope bytes against the signed
SHA and uses exactly the approved In blocks. Scope edits or a different block
list refuse; only the owner may authorize a scope change.

## Soft delivery clock

Approval starts an advisory clock. `autopilot start --mvp` takes the target
from the signed approval. A non-MVP grant can use `--until-done --target <ISO>`.
Targets require an until-done grant without a hard `--until` or `--deadline`.
Passing the target never expires the grant or removes approved work.

Block close updates the burn line: elapsed hours, expected blocks done,
actual blocks done, remaining estimate and ETA. Worker ticks, status and binnacle
refreshes publish one signed `mvp.report` per `mvp.report_hours` (default 4).
Signed interval ids prevent duplicate reports after restart and catch up missed
intervals. The binnacle includes the report history.

When remaining estimated hours exceed remaining hours times
`mvp.at_risk_factor` (default 1.2), `mvp.at_risk` puts the alert first in status
and the binnacle. Its proposed drop list names Could blocks before Should
blocks and excludes Must blocks. Only the owner can change approved scope;
the clock never applies its proposal. At the target with work left,
`mvp.overrun` records the remaining blocks and a new ETA once; work and periodic
reports continue. See [the config example](../examples/mvp.yml).

## Status

Run `code-forge mvp status --run <r> [--json]` for one screen: at-risk
alert and proposed drops first, elapsed / target hours, done / In blocks,
expected versus actual burn, ETA and the approved estimate source. JSON exposes
the same facts as `elapsed_hours`, `target_hours`, `done`, `total`,
`expected_done`, `at_risk`, `proposed_drop`, `eta` and `estimate_source`, plus
the target timestamp and remaining work. Facts are rebuilt from signed approval
and current block completion, rather than a cached status snapshot. Reading
status does not approve or change scope. A run without signed `mvp.approved`
evidence exits 1 with `not an MVP run`.

## Drop

Only the owner, in a terminal outside a managed coder/delegate session, can run
`code-forge mvp drop --run <r> --block <id,...> [--reason <text>]`. There is no
`--yes`. The preview lists the requested In blocks and every transitive dependent
in scope order. One confirmation moves the whole list to Out, phase 2, and
removes it from the active autopilot planned queue and queued found work.
Cancel, a disconnected terminal, unknown blocks or scope changes since the
preview refuse without applying the drop. `scope:drop` is always denied to
autopilot delegates. An owner terminal can drop scope while delivery is active.

The command updates the approved JSON file and its same-stem Markdown file,
and signs one `mvp.scope_drop` revision with the prior/new SHA, full revised
scope, dropped list and reason (default `Dropped by owner`). It preserves the
original `mvp.approved` row and clock start/target. Status, autopilot restart and
worker clock ticks recover the revised scope from signed revisions;
editing the scope by hand is not an owner drop. If the queue becomes empty the
command removes the active grant; the signed drop retains its grant id.

## Release

Configure `mvp.release.tag` (default `mvp-1.0.0`) and `mvp.run_check.command`
before starting the run. The check is a shell command in the project root that
exits zero when the application runs locally. `mvp.run_check.timeout` is a
positive Go duration (default `2m`). The empty default command refuses release;
set a real local smoke check for your project. The run's frozen configuration
supplies these settings.

`config fix` preserves omitted release settings and explicit values. Omitted
tag and timeout settings use the runtime defaults; `init` includes the keys
for new projects. Configure the local smoke command before starting the run.

Run `code-forge mvp release --run <r> [--json]` after every approved In block
has landed in this repository's history and one full gate run is green for the
current content and gate configuration. Partial, skipped, flaky and stale test
runs cannot authorize release. A reopened block must land again. Use a clean
branch with a local Git author identity and an unused tag name.

The local check runs first, with a timeout; a failing check creates no release
commit or tag and leaves the CHANGELOG untouched. A successful check must leave
the repository clean and HEAD unchanged. Release then adds a dated CHANGELOG
section listing each In block and its landed commit subject, preserves existing
sections, commits only that file and atomically creates the local tag with the
branch update. It signs one `mvp.released` row with the scope hash, commit, tag
and block ids. A signed `mvp.release_intent` binds the prepared commit before
publication; retry resumes an exact published tag if final signing was interrupted.
`--json` prints `tag`, `commit` and `blocks`.

The delegate can release during an active grant. Release never pushes or runs a
deployment command. Repeating an already signed release refuses. This command
has no knowledge of code-forge's own npm release workflow.

## No-clock whole-project delivery

The owner runs `code-forge mvp start --no-clock --plan plans/full.md --run <r>`
at a terminal after the same signed plan, hardening, architecture and full-design
approvals used by `mvp approve`. Confirm the displayed whole-plan hash and module
order once. There is no `--yes` option. Approval refuses under an active grant,
without a terminal, or when prerequisites change during confirmation.

Every plan block is included, including Could and Won't stories: no time cut is
made. The plan's `activity` column defines modules (missing activity uses
`General`). Modules and their blocks follow dependency order, preserving plan
order where dependencies permit. Missing dependencies, duplicate block ids,
block cycles and dependencies that cycle between whole modules refuse before
approval. The scope is saved in `.code-forge/mvp/no-clock-scope.json`; keep that
file and the approved plan unchanged throughout delivery.

Start creates an until-done grant for the whole scope without a target or hard
deadline. Block open and land refuse blocks from later modules until the current
module is released. After the last block of a module lands, block land runs the
full gates and releases that module automatically. Use `mvp release --run <r>`
to retry delivery after correcting a failed gate or local check. Each release runs the configured local
smoke check and publishes only that module's CHANGELOG entry, local commit and
tag. Tags append `-module-1`, `-module-2`, and so on to `mvp.release.tag`. Signed
`mvp.released` rows identify the module and its block ids; a later module waits
for its predecessor's local release. Closing every block keeps the grant active;
the final module release ends it.
Interrupted approval and final completion recover from signed evidence without
resetting the start time or duplicating releases.

Four-hour progress reports use elapsed time and delivered block counts, with no
target, scope-at-risk or overrun event. No-clock mode uses the existing report
interval and local release settings; it adds no configuration keys.

## After the MVP

Run `code-forge mvp next --run <r> [--json]` after `mvp release`. It keeps the
working MVP and promotes every approved Out id into phase 2, preserving the
full plan's `depends_on`, ownership, acceptance, test command and normal level.
Current high-path rules and built-in protected paths can raise that level to L2;
the MVP light profile no longer applies. The approved full plan must still match
its signed SHA. `--json` returns `pipeline`, `plan` and `debt`.

The generated `.code-forge/mvp-next/<run>/pipeline.md` is a block plan for the
normal planning and block workflow. It does not replace the specialist-skill
`code-forge.pipeline.yml`. Dependencies on delivered In blocks keep their ids.
Start a normal phase 2 autopilot grant with the Out ids when using autopilot;
the existing MVP grant remains bound to its approved In scope.

Promotion queues full L2 reviews for delivered L1 blocks on current high paths
and feature-part groups without a completed full L2 review. Each debt entry
names its source and review-only block. Wait with `review-file --wait-block
<review_block> --run <r>`. Resolve findings through the ordinary review workflow.
Single and batch `block land` refuse phase 2 work while any debt remains,
naming the pending sources and review blocks. A status field alone cannot clear
debt: the guard requires signed full-review outcomes and approvals of the exact
snapshot bytes. Repeating `mvp next` recovers the same signed promotion and
retries queue publication without creating new debt or resetting the clock.
