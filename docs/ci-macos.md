# macOS Go CI (B1320)

With `land.require_ci: github`, `block close` follows land’s B1345 macOS decision for the exact tip: green macOS shard jobs pass without step inspection; red runnerless macOS jobs and any `test-times` failure verified as solely missing-shard fallout require the same valid signed local proof. Close requires literal `success` for every job outside that shared proof coverage, completed runs and jobs, and macOS shard names matching B1345; otherwise it retains `no_green_gates` (B1370). The exception is a push run that is still going only because macOS jobs wait for a machine: the same signed proof covers it (B1418, below). Another exception: `ci.yml` runs its `reuse` job only on a push to main, so a `push` run of the exact tip on a `ci-*` branch reports it as completed/skipped. Close accepts that one job, named exactly `reuse`, at most once per run (B1407). The run must be green, or red only by jobs that the signed local macOS proof covers (B1416). `release check` shares the rule for the run a main run reused, and there the run itself must be green.

macOS Go CI is required on every workflow run, with no skip list or optional
job. Main and `ci-*` pushes use exactly five `macos-latest` jobs, matching the
account's five runners. This avoids the second wave of the old seven-job layout.

- **Pushes to main and `ci-*` branches**: `go-native-macos` shards 1 to 5
  (`MACOS_FULL=true`; `ci-*` pushes run full since B1382).
  Shards 1 and 2 run half the race set each with `-race`, then their plain
  native tests. Shards 3 to 5 run plain native tests. Shard 5 also tests every
  other Go package, even after native test failure, unless cancelled.
- **Other runs** (pull requests, manual runs): shards 1 and 2
  run the two race halves only. Shard 1 also builds every native package and
  the host binary, and includes `TestB1071Journey` with race checking.
  The build runs once on shard 1 in full runs too.

**Reuse on main (B1382).** A push to main first runs the `reuse` job
(`scripts/ci-reuse.sh github`). It looks for an earlier completed push run of
`ci.yml` on a `ci-*` branch for the exact same sha, with conclusion success,
every job success (its own `reuse` job skipped), all five macOS shards, six
shards in each Linux lane and `test-times`. When one exists it prints
`skip=true` and the run id, writes the step summary and a `ci-reuse` notice
(`reused run <id> <url>`), and every other job is skipped. Any other result,
or any API error, gives `skip=false` and the full suite runs. Every other job
has `needs: [reuse]` and `if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}`,
so a skipped `reuse` job (pull requests, `ci-*`, manual runs) still runs
everything. `workflow_dispatch` never reuses. A tag push starts no CI run
(B1401). `cf-ci-check` refuses a
workflow without this gate or with a tag trigger. `code-forge release check` counts such a main run
only through a verified reuse (see [releasing](releasing.md)).

`scripts/ci-shards.sh` uses `TEST_LANE=macos` and committed lane times.
It places race tests longest first on the less loaded race shard, then places
plain tests on the least loaded of all five shards. Ties use C name order and
shard index. The plain split starts with the race loads, 40 seconds for another
package build on each race shard, and 360 seconds for other packages on shard 5.
These estimates come from the B949 CI study: another build took about 40 seconds;
other packages had a 352-second median across 12 main runs, rounded to 360.

With the committed times, planned job loads are 827.23, 827.23, 827.23, 827.23
and 827.23 seconds. Race halves are 529.91 and 529.91 seconds. Planning clamps
zero durations to 0.01 seconds. These are planned loads, not wall time.

Measured (B1340, 2026-12-15), three main runs with this layout and no other run
of the repository active: 49296000947 (846 s), 49376393946 (577 s) and
49571681129 (1336 s), counting the green attempt only. The median is 846 s,
below the 1000-second goal. The queue goal (no macOS queue over 60 seconds) was
not met: every run needed 2 or 3 attempts because hosted macOS arm64 jobs got
no runner. Queues come in steps of about 300 seconds (305, 605 s), and a job
that never gets a runner is cancelled at exactly 15 minutes with no steps run.
GitHub's job note says the job "was not acquired by Runner of type hosted even
after multiple attempts" and names capacity limits for macOS arm64 runners.
The cause is GitHub's hosted macOS capacity, not the job count of this
repository. A job that got no runner may be started again with
`gh run rerun <id> --failed`; a job that ran tests and failed must be fixed.
Land, `block close`, `release check`, `npm run release` and `block open` accept a signed local
macOS proof for such jobs (B1345, B1416 and B1419, below), and for jobs that still wait for a
runner (B1418, below).

The known race set stays pinned. Every sixth unknown test joins it, independent
of shard count; its two halves also stay the same across counts of two or more.
`MACOS_SHARDS=5` is separate from Linux's unchanged `NATIVE_SHARDS=6`.
Each macOS job checks its matrix job count: five on full runs, two otherwise.
From `native/`, `go run ./cmd/cf-ci-check` checks the required jobs, race and
plain parts, build, journey, other packages, and failure-time record uploads. Every other job must use
`ubuntu-latest`
directly; reusable workflow jobs are refused, so a hidden macOS job cannot
exceed the five-runner layout.
`sh ../scripts/ci-shards.sh check 6 5` compiles once and proves exact coverage
and disjoint macOS parts. Per-job totals and the heaviest/mean ratio include
the fixed build and other-package estimates, shown beside the planned seconds. These local checks do not
establish Darwin success;
CI must pass on actual macOS runners. The owner manages branch protection.

Every native part records the merged `cf-gotest --json` events with
`cf-testtimes record`. Records include the command's race mode and the full macOS race set.
Each shard uploads `test-times-macos-shard-<n>` after failure too, containing
`test-times-race.json` and/or `test-times-plain.json`. Passing test output stays
out of logs; failed, incomplete, build and package output remain visible.
The required `test-times` job refuses missing shards or parts, mismatched race
sets, duplicate parts, lost or doubled tests, wrong race mode, and failed runs.
Full runs execute each listed test once. Reduced runs execute every race test
once plus the journey on shard 1. The journey is added only when outside the
race set, so it is never doubled.

`ci watch` and the land CI gate report a job with no steps and a `not acquired by Runner`
annotation as no runner and start it again at most twice. A single runnerless job uses `--job`
only if every other non-green job has completed and started at or after it ended. Several
runnerless jobs use `--failed` only if every other job is green. The watch excludes runnerless
log lines only within their own run, preserving same-named failures in other runs.
When a shard is missing, `test-times` still fails but reports one count of
tests not run for that lane instead of one lost-test line per test.


B1345: When GitHub's only red jobs are macOS jobs with zero steps and a
`not acquired by Runner` annotation, plus `test-times` diagnostics solely for
the macos lane and those missing shards, land and `ci watch` accept a signed
local proof for the exact commit before spending any rerun. Linux jobs must
be green; a macOS job that ran tests and failed still blocks. Create the proof
on this Mac with `code-forge ci mac-proof --sha <full-sha> --cwd <worktree>`.
The worktree must be clean with HEAD equal to that SHA. The command runs all
five local shards in two parallel lanes (1,3,5 and 2,4, in that order per
lane), then `sh scripts/ci-local.sh check <records>`, and signs a
record with the existing per-user hook signer under the main checkout's
`.code-forge/ci-proofs/<sha>.json`. It records shard exits and seconds, check
exit and summary, host and time; a failure produces no proof. Keep that
ignored directory local. Each step defaults to `GOMAXPROCS=2` unless already
set. Combined shard output goes to `shard<N>.log` and check output to
`check.log` in a fresh directory under the main checkout’s
`.code-forge/tmp/mac-proof/<short-sha>-<run>/`. Each completed shard prints
`shard N exit=<rc> seconds=<s> log=<path>`; the check prints its log location
and macOS summary. A failed shard stops the other lane’s running process group
and reports the failed shard and log path without signing a proof. Interrupting
or terminating the command stops both running steps and their child processes. Missing, changed or wrong-SHA proofs retain
the existing rerun/refusal behavior and eligible refusals name the proof command.
Acceptance prints `ci: <n> macOS job(s) got no runner; accepted local macOS proof
<path> for <short sha> (B1345)` (stderr with watch `--json`). `release check`
and the base check of `block open` take the same decision for every red run of
the sha: the `ci` check passes with that line, and the open prints it and goes on
(B1416).

B1418: The same proof covers a push run that is still going, so nobody waits for
GitHub to give up macOS jobs. Land, `ci watch`, `release check`, the base check of
`block open` and the test gate of `block close` accept it when every other job is
completed and green, each of the five macOS jobs is green, got no runner, or waits
with no machine and no steps, and the job list is complete: it names every job of
that commit's workflow file that does not need a macOS job. Only `test-times` may
be missing. They print `ci: <n> macOS job(s) still wait for a machine; accepted
local macOS proof <path> for <short sha>; test-times did not run yet (B1418)`. A
macOS job that runs now, or ran and failed, still blocks, and so does a workflow
file that cannot be read. Without a valid proof nothing changes. No command cancels
or reruns the waiting jobs. When an older run of the workflow is red and a newer one
still goes, `release check` says that CI is still running, not that it failed.

B1419: The CI gate of `npm run release` is the `ci` answer of `release check`, built from the
checkout that is released, so it takes the same proof for the same commit and refuses the same runs.

`scripts/ci-local.sh shard 1` through `shard 5` run the same full layout before
land. A failed part still permits the other part to run, then fails the shard.
Shard 1 calls `sh scripts/ci-local.sh build`, which can also run alone to
build the host binary inside `native/bin-ci/darwin-host/` and print its version.
That step removes its binary and empty build directories even if version fails.
Set `CI_LOCAL_RECORDS` to an absolute directory to write matching timing records;
check them with `go run ./cmd/cf-testtimes check --lane macos=5 --out times.tsv
<directory>` from `native/`. `other` still runs other packages alone. Legacy
`shard 6` is a no-op for runs whose frozen config still names it; their old
`other` check also still works.

Download the merged table with `gh run download <run> -n test-times`.
`test-times.tsv` lists test, lane, seconds and result, slowest first; the
workflow summary shows the ten slowest per lane. Refresh the committed times
from a successful full run with `go run ./cmd/cf-testtimes refresh --run <run-id>`
from `native/`, then commit both `scripts/ci-shard-times.tsv` and
`scripts/ci-shard-times.run`; never edit either by hand. The table is not
model-reviewed: CI's go-lint job checks it equals the refresh of the named green
run, and `ci-shards.sh check` must pass. Run `go run ./cmd/cf-testtimes verify`
locally. Refresh
requires six shards in each Linux lane and five macOS shards; race markers
come from the race records. Reduced runs cannot refresh it.
See [testing](testing.md) for directory input and timing-file rules.

The other-package command clears the native shard lane settings before listing
or testing packages (`TEST_LANE`, `RACE`, `MACOS_FULL`, `MACOS_SHARDS` and
`CI_LOCAL_RECORDS`). This also applies to `scripts/ci-local.sh other` alone.

Native parts use 2 processes on macOS and 3 on Linux race; local macOS shards
also default to 2 (`TEST_PROCESSES=1` lowers it), with or without records.
See [testing](testing.md#run-cmdcode-forge-native-in-shards) for the trial and command.
