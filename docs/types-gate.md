# Types gates and changed sources

`{changed_files}` carries the block's changed sources independently of its test
selection. Related tests and pairing fallbacks affect `{test_files}`; they never
replace or truncate the source list. An explicit `--full` still drops the
changed-file placeholder. A plain `gates run --run <r> --block <id>` (no
`--changed`) whose scope is full or related and carries no changed files gives
`{changed_files}` the block delta: the owned files changed since the block merge
base (or its recorded base when no merge base is available) that exist now. This
applies both above `gates.full_suite_threshold_files` (B1387) and to small blocks
with related tests (B1390). An empty delta keeps the existing behavior: at full
scope the placeholder is dropped and the gate runs; at related scope a gate
without selected inputs is skipped as `no_tests_selected`.

For this repository, `go -C native run ./cmd/cf-gotest --vet {changed_files}`
vets only packages named by selected Go paths. A block with a changed Go source
and no test file therefore still runs vet for that package.

A scoped gate with no selected inputs passes without starting its command and
records `no tests selected for <gate>: skipped` in its result and gate summary.
This includes empty `{test_files}`, empty `{changed_files}`, files excluded by
the runner's language filter, and an empty named-test selection. If a command
uses both placeholders, either can supply its selected inputs. The check uses
the resolved selection without another Git query or filesystem walk.

An explicit `gates run --full` or full gate scope retains the configured full
command. Running `cf-gotest --vet` directly without files still refuses; the gate
runner skips an empty scoped selection before launching that helper.
