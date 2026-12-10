# Frozen speed baseline (B1031)

`native/cmd/code-forge-native/testdata/b1031/solid-base-v1.json` is the first
measurement of **solid-base-v1**. It measures the normal CLI orchestration
with a scripted provider: run start → block open → coder spawn → install the
frozen candidate → signed worker review → named Go gate → close → commit →
run end → `report --json`. Real git, workers, signatures and Go tests run;
there are no paid model calls or network dependencies. It measures flow
overhead, not model reasoning speed, reviewer recall, or MVP quality.

The fixture `tasks.json` freezes ten small risk-0 tasks, their briefs, before
and after candidates, and hidden acceptance tests. Each task has task and
test SHA-256 values; the entire set is pinned to
`de7c160d97687cf2dc5961753adfdc3cfd2e54c737e93ba618a1bbf07f354fb9`.
Changing a task or hidden test requires a new baseline id and digest. Never
edit this set to make a speed result pass.

| Task | Named acceptance test |
| --- | --- |
| T01 clamp bounds | TestFrozenClamp |
| T02 even parity | TestFrozenIsEven |
| T03 absolute value | TestFrozenAbs |
| T04 maximum | TestFrozenMax |
| T05 minimum | TestFrozenMin |
| T06 sum | TestFrozenSum |
| T07 membership | TestFrozenContains |
| T08 count positives | TestFrozenCountPositive |
| T09 first or fallback | TestFrozenFirstOr |
| T10 Unicode reverse | TestFrozenReverse |

`TestB1031FrozenBaseline` verifies the frozen identity and committed result,
then runs each named task. Each before candidate must fail its acceptance
test by assertion; its after candidate must pass the ordinary block gate.
Tests that start the CLI remove inherited `CODE_FORGE_RUN_ID`. Each flow
uses a fresh HOME, isolated git configuration, a local Go toolchain, and fake
provider/gh/keychain executables. Existing user runs and credentials are not
used. Temporary test homes live under the invocation's HOME.

From the repository root, validate or measure a later release by name:

```sh
mkdir -p .code-forge
HOME=$(mktemp -d "$PWD/.code-forge/B1031-home.XXXXXX") \
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOTOOLCHAIN=local \
GOFLAGS=-trimpath go -C native test ./cmd/code-forge-native \
  -run '^(TestB1031FrozenBaseline)$' -count=1 -p 2 -v
```

To record a new measurement, add `CODE_FORGE_BASELINE_OUT=<absolute new JSON
path>`. The output uses exclusive creation and refuses to overwrite any
existing measurement. By default the test builds the current binary;
`CODE_FORGE_BASELINE_BINARY=<absolute binary>` selects a particular build.
The committed first measurement used the lane's once-built **837eb085**
binary and records its SHA-256 and platform. Use the same toolchain and
machine conditions when comparing results; retain every original result.

Every task stores its full, unmodified `report --json` and copies `wallMs`,
`reviewTimeMs`, and `totalUsd` from `cost_per_block`, plus `fix_rounds`.
USD is the report's estimate from scripted token usage, not a provider bill.
Wall time is dispatch to close and excludes run startup and the final commit.
The original measurement has no per-task re-review count or rounds-by-risk
field, and its adaptive reviews yielded an empty `fix_rounds`. Its retained
`reReviewCount` and risk-0 rounds stay `null`; the original result is unchanged.

Wave c fills the existing interface for later measurements:
`cost_per_block[].reReviewCount` counts B1048's `review.repeat` rows for that
run and block; a completed block with no repeat rows records zero.
`fix_rounds` also consumes adaptive `review.round` events. `roundsByRisk`
groups measured round high-water marks by observed risk, then
`run/block/file`. Ordinary rounds use the current dispatch's `review.plan`
risk; frozen rounds carry their measured risk on the signed round row.
The report retains the rounds actually executed under B1045's cap, including
any patch check, without clamping or estimating them. Cache hits consume no
review round. Missing risk telemetry remains null with an explicit gap, even
when the task fixture declares risk 0.

B1031 defines no dedicated fields for cache hits, refuted findings or the
trivial-lane flag. These remain FOUND interface gaps; the benchmark retains
the full report JSON (including B1048's existing `review_cache` section)
without adding measurement fields or changing the frozen tasks or digest.
`TestC30BaselineReviewTelemetry` covers report-to-baseline copying and the
original measurement's gaps; `TestC30FrozenRoundRiskTelemetry` covers signed
frozen round risk. B1045's behavior tests remain the cap proof.

Every 0.30.0 speed block should quote per-task before/after wall and review
time against this set, keep report JSON evidence, and name regressions. An
end-to-end real-model speed/quality benchmark and missing round telemetry
remain separate follow-up work.

## Opt-in speed checks (B1284, B1285)

CI checks behaviour and logs elapsed time. The following timing promises are
checked only on a quiet machine: every speed check skips unless
`CODE_FORGE_SPEED_CHECK=1`. They reuse their CI tests' fixtures and behaviour
assertions. Timeout/kill guards and minimum wait/grace assertions remain in CI.

| Speed check | Promise | Command below |
| --- | --- | --- |
| `TestB1233SpeedCheck50Files` | `review --staged --max 300` approves 50 files in under 10 s | CLI checks |
| `TestB1238SpeedCheckDeferredCommits` | Linked-worktree commits return in under 1.5 s (deferred review, push pass/timeout/death, and finding samples) | CLI checks |
| `TestB1239SpeedCheckRunStart` | Each of two run starts with an unavailable background audit returns in under 3 s | CLI checks |
| `TestB1266SpeedCheckStagedLedger` | One proof-ledger read for 200 files/20,000 rows takes at most 1 s (5 s under `-race`) | CLI checks |
| `TestB1109SpeedCheckIdleAcquire` | Idle compile admission takes under 20 ms | Admission check |
| `TestB1277SpeedCheckTicketStart` | Both review tickets start in under 5 s at CPU cap 1 | Ticket check |

CI's `TestB1233BatchQueue50Files` requires all 50 approvals, 50 reviewer calls,
one batch queueing process and at least two reviewers in flight at once.
The remaining CI checks retain zero idle-admission waits and both held tickets
starting.
Owner-dead and busy-worker stop guards allow 15 s and 10 s respectively,
five times their configured owner/kill grace and TERM grace. The replacement
worker has a 50 s hang guard, five times the 10 s process-start/git probe budgets.

Run these commands from the repository root on a quiet machine. Each command
uses a fresh HOME and isolated git configuration. Remove
`CODE_FORGE_SPEED_CHECK=1` to verify the speed checks skip. The four CLI checks
can also be selected individually by their exact names in `-run`.

CLI checks:

```sh
mkdir -p .code-forge/tmp/b1284
HOME=$(mktemp -d "$PWD/.code-forge/tmp/b1284/b1284-speed-home.XXXXXX") \
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOTOOLCHAIN=local \
GOMAXPROCS=2 CODE_FORGE_SPEED_CHECK=1 GOFLAGS=-trimpath \
go -C native test ./cmd/code-forge-native \
  -run '^(TestB1233SpeedCheck50Files|TestB1238SpeedCheckDeferredCommits|TestB1239SpeedCheckRunStart|TestB1266SpeedCheckStagedLedger)$' \
  -count=1 -p 2 -v
```

Admission check:

```sh
mkdir -p .code-forge/tmp/b1285
HOME=$(mktemp -d "$PWD/.code-forge/tmp/b1285/b1285-speed-home.XXXXXX") \
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOTOOLCHAIN=local \
GOMAXPROCS=2 CODE_FORGE_SPEED_CHECK=1 GOFLAGS=-trimpath \
go -C native test ./testslot -run '^TestB1109SpeedCheckIdleAcquire$' -count=1 -p 2 -v
```

Ticket check:

```sh
mkdir -p .code-forge/tmp/b1285
HOME=$(mktemp -d "$PWD/.code-forge/tmp/b1285/b1285-speed-home.XXXXXX") \
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOTOOLCHAIN=local \
GOMAXPROCS=2 CODE_FORGE_SPEED_CHECK=1 GOFLAGS=-trimpath \
go -C native test ./worker -run '^TestB1277SpeedCheckTicketStart$' -count=1 -p 2 -v
```
