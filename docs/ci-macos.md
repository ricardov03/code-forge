# macOS Go CI (B1030, B1098)

macOS Go CI is required on every workflow run and has no Darwin skip
list, excluded shard, optional job, or path filter. B1098 scopes it by
ref, because seven macOS jobs per combine run exceeded the account's
macOS runner limit and shards started 5 to 9 minutes late:

- **Every run** (`ci-*` combine pushes, pull requests, manual runs): one
  `macos-latest` job on stable Go. It builds every native package and
  the host binary, then runs native shard 1 with `-race`.
- **Pushes to `main` and tags (`v*`)**: Ubuntu's full six-shard native
  matrix (race on shard 1 only) plus `go-other-macos`, which tests every
  other Go package.

The native matrix shares Ubuntu's shard list and the
`scripts/ci-shards.sh` measured-time splitter, with `TEST_LANE=macos` in CI
and `scripts/ci-local.sh`. The recorded macOS shard-1 race set stays pinned;
adding a test does not shift known tests into or out of it. Every sixth unknown
test joins the race set. The other five shards share the remaining tests by time.
Shard 1 remains the heaviest: the initial records plan about 838 seconds there
and 555 seconds on each other shard. B1320 will split the race set in two;
B1319 does not change the matrix or race policy. Each shard job checks its
job count: 1 off main and tags, 6 on them (`MACOS_FULL`).

From `native/`, run `go run ./cmd/cf-ci-check` to validate the workflow
without CI. The check refuses a missing or optional macOS job, a shard-1
job that does not run on every run or does not build, a full matrix or
other-packages job off main and tags, a changed shard list, exclusions,
skip flags, a missing tag trigger, or a changed race policy. Ubuntu's
coverage guard proves the splitter covers the complete native list in all
three timing lanes. The workflow guard also refuses a missing or incorrect
macOS `TEST_LANE`, or a native test step that overrides it.

Combine CI must confirm the macOS shard-1 job (build and race detector)
passes on the actual macOS runner. The full Darwin matrix and other
packages are confirmed on the `main` push and on release tags. A local
workflow check does not establish Darwin test success. Repository
branch-protection settings are managed by the owner, outside this
workflow.

Native shards record per-test seconds from the existing `go test -json` run
with `cf-testtimes record` (B1318). Passing test output stays out of the log;
failure, unfinished test, build and package output remain visible. Each shard
uploads `test-times-<lane>-shard-<n>` even after failure. The required
`test-times` job checks all three lanes (`linux-race`, `linux-go1.22`, `macos`)
for missing or doubled tests and failed or incomplete results. It uses the
full list saved by the splitter without listing or running tests again.

Full macOS runs execute `TestB1071Journey` once in its assigned shard.
Reduced runs add it to shard 1, which keeps the journey covered with race
checking. Only a reduced lane permits a repeated journey; other duplicates
fail the timing check. The same `MACOS_FULL` expression selects the matrix
and the timing check's six-shard or reduced one-shard coverage.

Download the merged table with `gh run download <run> -n test-times`.
`test-times.tsv` lists test, lane, seconds and result, slowest first; the
workflow summary shows the ten slowest per lane. Missing shard artifacts
fail the check, including when a native job failed. The workflow guard also
requires recording, failure-time uploads and the complete timing check.

Refresh the committed planning times from a successful full run with
`go run ./cmd/cf-testtimes refresh --run <run-id>` from `native/`, then review
and commit `scripts/ci-shard-times.tsv`. Reduced runs cannot refresh it.
See [testing](testing.md) for the directory input and timing-file rules.
