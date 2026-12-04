# Testing

Worker fixtures register `t.Cleanup` through the shared `b1113FixtureWorkers`
helper (or B553's immediate reap). Scope cleanup to a fresh private HOME or
an exact test binary path. Match process identity before signalling, stop
with SIGTERM, wait for exit and assert no matching live worker or internal
serve remains; use a bounded SIGKILL fallback only for an owned child that
ignores SIGTERM. Never stop by run id alone: other fixtures can reuse it.
The fixture's announcement may already be gone, so registry files alone
are insufficient. CLI fixtures clear `CODE_FORGE_RUN_ID` before launching.

Regressions for fixture helpers run their fixture inside a subtest and assert
shutdown after its cleanup finishes. Keep fallback child cleanup in the parent
test so a failing base proof cannot leak the child. Cover missing PID/registry
files, exact binary scope, and graceful shutdown of recorded children.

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

The `cmd/code-forge-native` tests take over 30 minutes in one local process.
CI splits them with `scripts/ci-shards.sh` (round-robin over the sorted
`go test -list`, `NATIVE_SHARDS` shards). The same split in 4 local shards,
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
