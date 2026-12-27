# Testing

## Review and worker golden JSON

From `native/`, verify every `native/*/testdata/*_golden.json` with:

```sh
GOMAXPROCS=2 go run ./cmd/cf-goldens verify --all
```

To regenerate a golden:

```sh
go run ./cmd/cf-goldens record native/review/testdata/packet_golden.json
```

`record` accepts one or more repository-relative paths. Inspect its diff before
committing. It runs the named Go tests that read those files, keeping their
inputs, field order and indentation while recording Go-produced outputs.
Historical Node-only outputs outside Go's supported subset remain unchanged.
These include YAML for unsupported inputs, routing results when Go returns
`errRouteUnsure`, Node error-code labels and schema/callback metadata without
a Go API counterpart, and historical steps superseded by newer fixtures.
These preserved values are inputs to the check; Go-produced outputs are regenerated.
Changes to the preserved Node-only inputs are not validated by Go regeneration.
Inspect those input changes manually; these files are also excluded from model review.
Unsupported wide-YAML outputs additionally retain their historical digest, so the
recorder refuses edits to those bytes without rewriting the golden.
Normal tests keep their existing assertions when `CODE_FORGE_GOLDEN_OUT` is unset.

These golden JSON files are excluded from model review. CI's go-lint job runs
`go run ./cmd/cf-goldens verify --changed-since "$base"` using the same event
base as the shard-times check. It selects each changed golden and each golden with
a changed input: the code and embedded files of the packages that its tests
import, the test data of those packages, any test data file that its tests name,
and the Go module files. A range that changes none of these skips. When Go cannot
list the packages, the check fails. Selected goldens must
match their Go regeneration byte-for-byte. A difference names the file, first
differing line and repair command. A failed test names the goldens that it reads.
The normal tests also fail on such a range; this check adds an early message with
the names of the goldens and the repair command. Missing readers, missing regenerated files
and failed tests refuse verification and recording.

## Test fixtures

Fixtures that replace `HOME` and run Go opt in to `b1322HostGoCache(t)`.
It preserves an explicit `GOCACHE`, otherwise uses the host cache resolved
before tests change `HOME`. Keep this opt-in: disk guard tests trim their
cache and must use private directories. Builds in `b511BuildNative` use the
host cache only in the build command's environment. Tests copy that shared
binary to a private executable; never run or link the shared file directly.

A test that compares a git repository's files before and after turns automatic
maintenance off in that repository (`maintenance.auto=false`, `gc.auto=0`),
because a commit can leave a detached process writing under `.git` (B1402).

Tests that set a release `version` use `b1324ReleaseVersion` to reject the source checkout (including linked worktrees), run in a private fixture directory, and restore cwd and version in cleanup.

Worker fixtures register `t.Cleanup` through the shared `b1113FixtureWorkers`
helper (or B553's immediate reap). Scope cleanup to a fresh private HOME or
an exact test binary path. Match process identity before signalling, stop
with SIGTERM, wait for exit and assert no matching live worker or internal
serve remains; use a bounded SIGKILL fallback only for an owned child that
ignores SIGTERM. Never stop by run id alone: other fixtures can reuse it.
The fixture's announcement may already be gone, so registry files alone
are insufficient. CLI fixtures clear `CODE_FORGE_RUN_ID` before launching.
After signalling, wait on the captured native PID/start identity until exit or
the existing cleanup bound. Worker enumeration lets each `pgrep` and parent-PID
`ps` finish under the enclosing Go test timeout. It retries a failed probe once,
honors the explicit no-match result from `pgrep`, and reports persistent errors.
Successful snapshots exclude natively exited PIDs and fork descendants that
temporarily inherit a worker's argv before exec. Kill fixtures also
verify recorded worker start times before using PIDs missing from a snapshot,
and wait on their native start tokens before clearing
announcements, so an incomplete command-line snapshot cannot leave a worker alive.
A missing ownership probe during shutdown is not
proof of exit; ownership still must be checked before sending another signal.
Deferred-slot tests coordinate actual flock holders with barriers, so contention
does not depend on sleeping reviewers or five complete review pipelines (B1365).

Regressions for fixture helpers run their fixture inside a subtest and assert
shutdown after its cleanup finishes. Keep fallback child cleanup in the parent
test so a failing base proof cannot leak the child. Cover missing PID/registry
files, exact binary scope, and graceful shutdown of recorded children.
SIGTERM cleanup must remove the test binary's private TMPDIR before its parent's
Wait returns, including when a worker exits during cleanup's environment read.

## Child commands in tests (B1195)

A test helper that runs a child and waits for it (`Run`, `Output`,
`CombinedOutput`) builds the command with `native/testexec` instead of
`exec.Command`: `testexec.Command(t, "git", ...)` for quick children such as
fixture git calls (5-minute limit), `testexec.Slow(t, ...)` for `go build` or
the test binary re-run as a CLI child (15 minutes), or
`testexec.CommandTimeout(t, d, ...)` for another limit. A child past its limit
is killed and the test fails with its name and the command line, so one stuck
child no longer hangs the package until `-timeout` with no name. A 10-second
`WaitDelay` closes the output pipes when a grandchild keeps them open.
Background children that a test starts and stops itself keep their own
cleanup (see above). One-off children written inline in a test (a single
`git`, `ps`, `sh` or test-binary call that the test waits on) use
`testexec` too, not bare `exec.Command` (B1201).

## Run cmd/code-forge-native in shards

Linux race jobs use 3 processes and each macOS race or plain part uses 2.
`cf-gotest --shards P --run REGEX --json --count=1 --timeout 30m` builds one
test binary and splits selected names longest first by lane times, without the
macOS job split's race restriction or fixed loads. Every selected test must start
and finish once. A failed or crashed process makes the run red after its peers
finish; the log names its exit and unfinished tests. Whole JSON event lines
stream into `cf-testtimes record`. Go 1.22 Linux jobs keep `go test`.
Kept per lane because all five trial rounds on the same runner were green and cut test time by more than a third.
Local macOS shards default to 2 processes; `TEST_PROCESSES=1` lowers the count.
CI pins the count in each job and refuses workflow or step overrides.

The selected CI mode keeps the caller’s HOME and supplies GOROOT and PATH as
`go test` does. Existing unselected `--shards` calls still use a clean HOME.
`--shards` sets the process count in selected mode; `--p` only limits the build.
An empty selection fails. SIGINT or SIGTERM stops every test process.

The `cmd/code-forge-native` tests take over 30 minutes in one local process.
CI splits them with `scripts/ci-shards.sh` using committed lane times in
`scripts/ci-shard-times.tsv` and six Linux shards or five macOS shards. Tests go longest first
to the least loaded shard, with name and shard-index ties in C order. Unknown
tests and missing lane times use the lane’s lower median (at least 0.01 seconds).
Removed tests never enter the runtime list.

`TEST_LANE` selects `linux-race`, `linux-go1.22` or `macos`; unset or empty
always selects `linux-go1.22`, including on macOS and in `cf-gotest --shards`.
It does not depend on the OS or `RACE`. The macOS lane splits the recorded race set between shards 1 and 2. Every
sixth unknown test joins that set, independent of shard count. Plain tests
fill all shards by time, counting race work, an extra 40-second build on each
race shard, and 360 seconds for other packages on the last shard. With one shard, everything runs.
The default lane’s split in 4 local shards,
from the repository root:

```sh
go -C native run ./cmd/cf-gotest --shards 4 --p 4
```

It builds one test binary, runs the 4 shards (at most `--p` at once) and fails
when any shard fails. To run one shard by hand (shard index 0 to 3), from
`native/`:

```sh
go test ./cmd/code-forge-native -count=1 -timeout 30m -run "$(sh ../scripts/ci-shards.sh regex 0 4)"
```

Refresh times after a successful full main CI run, or after test costs have
changed enough to skew balance. From `native/`:

```sh
go run ./cmd/cf-testtimes refresh --run <run-id> --out ../scripts/ci-shard-times.tsv
go run ./cmd/cf-testtimes verify
# Directory input is for local inspection only; it records no source run:
go run ./cmd/cf-testtimes refresh --out times-local.tsv <record-directory>
```

Refresh requires six shards in each Linux lane and five macOS shards, including
race and plain records. Race markers come from the race records. It shares `check`’s
coverage proof and refuses reduced, missing, duplicated, failed or incomplete
records before atomically replacing the file. The same input produces the same
bytes. Commit both `scripts/ci-shard-times.tsv` and `scripts/ci-shard-times.run`;
never edit either by hand. `--run-out` overrides the source file (by default beside
`--out`). The table is not model-reviewed: CI's go-lint job checks it equals the
refresh of its named green run, and `ci-shards.sh check` must pass.
Use `go run ./cmd/cf-testtimes verify` locally. `CI_SHARD_TIMES` overrides the table's location;
a missing file or malformed row is an error with a line number. An empty file
uses equal weights (sorted round-robin for Linux).
`sh ../scripts/ci-shards.sh check 6 5` compiles one test binary, proves all three
lanes’ regexes and exact coverage, including both macOS parts, and prints
planned seconds per part and heaviest/mean. The macOS job totals and ratio
include the fixed build and other-package costs and show those costs explicitly.
It lists the binary from its package directory and cleans up temporary files.

For a macOS part, use `TEST_LANE=macos RACE=-race sh ../scripts/ci-shards.sh
regex 0 5 race` (indices are zero based). Use `plain` without `RACE` for plain
tests. An empty part prints nothing and succeeds; callers must skip it rather
than run Go with an empty regex. `CI_SHARDS_RACE_OUT` saves the full sorted race
set for `cf-testtimes record --race-list <file>`. Race mode is read from the
executed command. For a full local run, use `scripts/ci-local.sh shard 1` through
`shard 5`; shard 1 builds and shard 5 includes other packages. An absolute
`CI_LOCAL_RECORDS` directory enables records for `cf-testtimes check --lane
macos=5 --out times.tsv <directory>`. See [macOS CI](ci-macos.md).

## Flaky tests in a block's own change (B1211)

A gate test that fails and then passes on its rerun (B798) is red when the
test is one of the block's own: a test file changed or added since the
block's base commit. The red names the test as flaky
(`reason: flaky-own-test`, `flaky_own`); fix the test, or prove it stable,
before the block lands. A rerun is not a fix. A flaky test outside the
block's change still passes with a WARN and a `flaky-test` finding for a
later fix block. See `docs/native-engine.md` (B1211). `gates run --changed`
on its per-package test-names path shows the same WARN: the test result's
`flaky` and `flaky_tests` list every package's flaky tests once each, with a
`test.flaky` ledger row and a finding per test and package (B1217).

A test of this rule must not be flaky itself: make the fixture test fail on
its first run only, by a counter file in a temp dir
(`native/cmd/code-forge-native/b1211_flaky_own_test.go`), not by timing or
load.

## Per-test CI times (B1318)

Use `gh run download <run> -n test-times` to get `test-times.tsv`, sorted by
seconds with test, lane and result columns. CI records its existing test run;
passing test logs are suppressed and failures still fail the job. To record
and check a complete lane by hand, run from `native/` (repeat the record
command for each shard with its own output directory):

```sh
mkdir -p test-time-records/shard-1
re=$(CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex 0 6)
go run ./cmd/cf-testtimes record --lane local --shard 1 --of 6 --list test-list.txt --out test-time-records/shard-1/times.json -- go run ./cmd/cf-gotest --shards 3 --json --count=1 --timeout 30m --run "$re"
# After recording all six shards:
go run ./cmd/cf-testtimes check --lane local=6 --out test-times.tsv test-time-records
```

For an intentionally reduced lane, pass `--reduced` to `record` and
`--reduced local --lane local=1` to `check`. This checks every test in the
recorded selection rather than the full list. The full lane checks every
listed test exactly once; both modes reject failed or incomplete results.

The other-package command clears the native shard lane settings before listing
or testing packages (`TEST_LANE`, `RACE`, `MACOS_FULL`, `MACOS_SHARDS` and
`CI_LOCAL_RECORDS`). This also applies to `scripts/ci-local.sh other` alone.
In GitHub CI, `MACOS_FULL` is true for pushes to main and `ci-*` branches
(B1382), and a main push reuses a green full `ci-*` run of the same sha
([macOS CI](ci-macos.md)).
