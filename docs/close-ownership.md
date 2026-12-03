# Close ownership across runs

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
