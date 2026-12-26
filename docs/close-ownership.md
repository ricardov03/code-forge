# Close ownership across runs

With `land.require_ci: github`, when no current green local test gate exists,
`block close` can use completed GitHub CI for the clean worktree's exact HEAD.
The newest run for each workflow and event must be completed (except in the B1418
case below), with a nonempty
job list and macOS shard jobs matching land's B1345 names. Green macOS jobs are
accepted as in land, without step inspection. A red run must satisfy land's
shared B1345 decision: explicitly annotated runnerless macOS jobs with zero
steps and any `test-times` failure verified as solely missing-shard fallout,
covered by a valid signed local proof for that exact SHA. Close additionally
requires every job outside that shared proof coverage to be completed with
literal `success`, with one exception: `ci.yml` runs its `reuse` job only on a
push to main, so in a `push` run of the exact tip on a `ci-*` branch close
accepts that one job as completed/skipped (B1407, [macOS CI](ci-macos.md)). The
run must be green, or red only by jobs that the proof covers (B1416). The proof also
covers a push run that is still going only because macOS jobs wait for a machine:
every other job must be completed and green, and the job list must name every job
that the workflow file starts without a macOS job (B1418).
Close only reads GitHub; it never pushes,
opens PRs or reruns jobs. It signs a `gate.done` receipt with `source: ci`, the
SHA and GitHub run IDs. Missing or running jobs that the proof does not cover, uncovered non-success jobs,
unreadable CI, another SHA, or missing macOS proof for runnerless red jobs retain
`no_green_gates` with a reason. Known-red allowances do not apply. CI receipts
are rechecked against GitHub on subsequent attempts, including after a rebase
or HEAD change.
Without `land.require_ci: github`, the local test-gate behavior is unchanged.

`block close`, `block ready`, `block close --dry-run` and `block settle`
share the same ownership decision. A committed change owned by a closed block
of another run in the same Git repository is accounted for without claiming
its files. The project ledger must contain a verified signed close and signed
ownership evidence, and the close commit must be reachable from the current
HEAD. New close rows record the commit SHA.

Legacy closes locate the commit through their done file and additionally require
signed approvals matching the file's current bytes. The done file alone never
grants ownership. Another repository with the same project name cannot supply
ownership evidence.

A merge also imports changes from tagged releases on its side parents. Only
files changed by the imported release and still equal to that release qualify.
Untagged side-parent additions, changed merge resolutions, dirty/index edits and
later unowned commits still refuse with `unowned_change`. These checks also apply
to orphan registry entries; accounted files are never offered to `block claim`.

The reusable `gatecheck.ClosedChanges` result is suitable for ledger consumers;
it does not change ownership records or waive review of the current block.

Release tags must name a semantic version (for example `v0.33.0`) and be
reachable from a fetched default integration branch (`origin/HEAD`), or, when
no fetched default exists, a local default branch (`init.defaultBranch`, `main`, or `master`). The active block
branch cannot serve as its own release authority. A fresh tag on a block's own
side branch and arbitrary scratch tags do not qualify. Lightweight release tags
are supported; no GPG-signing requirement is added. Fetch release history before
closing when the independent integration ref is missing or stale.
A closed commit already in the block base cannot excuse a later restoration of
that old version.
