# Red-green proof

## Flake fixes

For a Go test or fixture that fails intermittently on old code, use
`code-forge proof red-green <block> --run <r> --test <file[::TestName]> --flake 3 --load 1`.
`--flake N` requires an integer N >= 3. Optional `--load K` runs 0–6
low-priority CPU busy loops (default 0) throughout both sides. The proof owns
and reaps its load processes on success, errors and interruption.

RED samples the old code N times and requires at least one assertion failure;
GREEN requires all selected tests to pass N/N times. Build failures, panics,
skips and missing tests are invalid RED: no GREEN loop runs and no proven row
is recorded. Only assertion RED with at least one counted failure can be proven.
Passing old code stays `NOT_RED` and provides no coverage. Flake proof bypasses
repair, stub and GUARD fallbacks.
For fixture fixes, revert restores modified selected tests and companion test
helpers from the block base. `--red-base <ancestor>` instead retains current
tests and fixtures while restoring historical product code. Assertion deletion
cannot be combined with flake proof. Without source or fixture changes to
revert, flake proof is refused before RED; `--red-base` must also supply differing
product code. RED and GREEN must use different trees.

Signed rows and JSON add `kind: flake`, `n`, `load`, `green_passes` and
`red_failures`. A proven row covers only the selected test file at its recorded
`test_hash`; close checks the signed counts and current hash. Ordinary proofs
retain their existing behavior. Sampling cannot prove a fix when the old code
never fails in the measured runs; choose N for the case being investigated.

For a test-only block whose product fix is already in the block base, use
`code-forge proof red-green <block> --run <r> --test <file[::case]> --red-base <git-ref>`.
The ref must resolve to a commit and be an ancestor of the block base. RED keeps
current tests, testdata and fixtures while restoring every differing product
file to that commit; GREEN restores the tip. Only an assertion failure followed
by GREEN proves the test. Missing Go tip symbols get the same zero-value stub
pass as revert (RED kind `stub`); a build stubs cannot repair is not RED. Panics
are invalid RED, and this path never tries repairs or fixture fallbacks. A passing
ancestor remains unproven. `--mechanism assertion-deletion` cannot be combined with `--red-base`.
The signed row and JSON record `mechanism: red-base` and `red_base` as the full
commit SHA, with coverage for the selected test file.

### Fixtures that are only wrong on a busy machine

CPU load often does not make such a fixture fail in 3 runs. Name the helper
command that the fixture starts and what a busy machine does to it:
`--flake 3 --child-fault pgrep=fail` or `--flake 3 --child-fault git=3s`.
- `<command>=fail`: the 1st, 3rd, 5th start and so on exit 71 with no
  output, like a start that the system refuses. One retry works.
- `<command>=<delay>`: each start takes that much longer, from 100ms to 5s.

A stand-in for the command comes first in `PATH` of each test run, the same for
the old and the new side. Only the first 40 starts of a run get the fault, so it
is limited in time and does not depend on the speed of the machine. `go` is
refused, and so is a command that is not in `PATH`.

The proof first runs the old tests once without the fault, and they must pass
(`red_kind: fault-control` says that they did not). Then the rules above apply
with the fault, and a run counts only when it started the command at least once.
The signed row and JSON add `child_fault` and the fewest starts in a counted run
of each side, `fault_starts_red` and `fault_starts_green` (at most 40); close
checks all three. The fault does not reach a command started by its full path or
with another `PATH`. A new fixture that no longer starts the command cannot be
proven this way. The proof shows that the new fixture survives this fault, not
every effect of load: name the fault that you saw or can explain.

## Test-only strengthening

For a Go block that only tightens an existing test (the product code is
unchanged), use
`code-forge proof red-green <block> --run <r> --test <file[::TestName]> --mechanism strengthen [--max-mutants N] [--target <file.go>[,<file.go>...]]`.
The test file must exist at the block base and at least one `Test` function
must differ from its base version (comments and formatting do not count); a
`::TestName` case must be one of the changed functions. Otherwise the proof is
refused with exit 2 and writes no red-green row. It cannot be combined with
`--red-base` or `--flake`.

Both baselines must pass first: the changed tests on the current tree and the
base version of the test on the same tree. The runner then makes one mutant at a
time of the package's product files (same folder and package, no `_test.go`, no
generated files): a string literal emptied (or one with format verbs replaced by
`MUTANT <verbs>`), an integer literal plus one, a flipped comparison (`==`/`!=`,
`<`/`>=`, `>`/`<=`), `&&`/`||` swapped, or `true`/`false` swapped. String
literals that share a word (4+ letters) with string literals added in the test
diff are tried first; each such literal also gets one `word-drop` mutant per shared word, with only that word removed (format verbs kept), right after its emptied form. Each mutant is journaled and restored byte for byte (an
interruption leaves the journal for `proof restore`). `--max-mutants` (1–500,
default 40) caps the tries; a search that stops at the cap says so and names `--max-mutants`.

When the stricter assertion is about behaviour in an imported package, name the
product files with `--target <file.go>[,<file.go>...]`. Only those files are
mutated, in any package of the test's Go module, with the same ranking (shared
words first, then the files in the given order; a file named twice counts once).
The run is refused with exit 2, with no red-green row and no changed file, when
`--target` comes without `--mechanism strengthen`, or a name is empty, missing
(names are matched with their exact case), outside the worktree (`..` or an
absolute path), a symlink or behind one, under `.code-forge/` or the module's
`vendor/`, in another Go module, a `_test.go`, non-`.go` or generated file, or
does not parse as Go.

The old side runs the changed tests at their base version, or every base test when the change also adds a test. The proof needs a mutant the old test lets live (passes) and the new test kills
with an assertion failure; mutants that break the build or panic count as
invalid. GREEN then re-runs on the restored tree. The signed row records
`mechanism: strengthen`, `mutant` (`file`, `line`, `op`, `before`, `after`),
`mutants_tried`, `mutants_invalid`, `changed_tests` and `test_hash`, and covers
only the selected test file. When no mutant qualifies the result is `NOT_RED`
(exit 1, "no mutant the old test lets live fails the new test"), with no
coverage; without `--target` the message also names `--target <file.go>` for
behaviour in another package. Close accepts a strengthen row only when its `test_hash` matches the
current test file and the mutant is present. When a Go proof of an existing test
file ends in GUARD because the block changed no source, the runner prints the
`--mechanism strengthen` command to try next.


The native Go runner accepts `_test.go` files and `::TestName` filters.
Both `proof red-green` and the maintainer's `cf-redgreen --base <sha>` first run
the real base. If it cannot compile because API is missing, they share a second
attempt using zero-value stubs for declarations added by the tip. Existing base
declarations are preserved. New product packages have all function/method bodies and
variable initializers zeroed; embed directives and initialization functions are
removed. Types and constants retain their declarations. Mixed const groups blank existing names to preserve added members’ tip types, values and `iota` positions, and `stubbed_symbols` lists only added names. Only an assertion
failure on that stubbed base, followed by GREEN on the restored tip, is PROVEN.
A test that passes on stubs is `RED_INVALID` ("test passes without the code");
panics, skipped/missing tests, unrelated compile errors and unsupported stub
types also remain invalid. Package absence alone supplies no proof.

Signed rows and JSON record `red_kind: stub`, `classification: new_package|new_api`
and `stubbed_symbols`. Close accepts this evidence for high-tier coverage only
with signed Go RED/GREEN evidence and a nonempty symbol list. Ordinary assertion
rows keep `red_kind: assertion`. Stub construction errors include `stub_error`.
Go build/setup failure markers (`[build failed]`, `[setup failed]`) count as
compile failures only in package-level events with no `Test` field. A test's
own output may log those markers from a nested fixture; its terminal test
outcome still determines assertion evidence.

New packages reached only through the tested package's `_test.go` imports are
copied from tip with their implementations, init functions and resources,
including embed assets. Their new dependencies follow the same rule. Packages
reachable through product imports in either base or tip remain zero-value
stubs, and existing base packages keep their implementations. Copying helpers
alone records ordinary assertion evidence; `red_kind: stub` and
`stubbed_symbols` describe only zeroed product declarations. Temporary helper
files are removed after the proof.

Invalid Go build and panic results include `red_output` in signed proof rows
and JSON: the first 20 lines, at most 2 KiB, of compiler or panic diagnostics.
The diagnostics explain `RED_INVALID` without changing its verdict (also
resolves B1294).


A proven Go `revert` row also covers the selected `--test` file; unproven Go rows and node:test revert coverage stay unchanged.

A Go test that already passes on the block base is signed as `guard: true`,
`red: GUARD` after a passing tip run. It remains `proven: false`: a guard does
not supply red→green coverage for changed high-tier source or new/changed test assertions.
Close can accept a whole-file signed Go revert GUARD→GREEN for an existing
fixture test file when the only code differences are direct `t.Cleanup`
registrations in ordinary helpers taking `*testing.T` (comments and formatting
are ignored). Test/benchmark/fuzz/example functions and all other code must
match the base. A separate owned Go test must also have signed, proven
assertion RED→GREEN coverage in the same block; GUARD alone never suffices.
The pre-close lane proof step uses `CODE_FORGE_PROOF_RUN` as the lane run id.

Run the lane proof/review step after the block commit and before `block close`:
`proof red-green` requires an open block. A combine review after close cannot
create missing signed proof; it must use proof collected before close or leave
that lane blocked. Use `lane-review.sh <worktree> <base> --proof-only --block <id>`
with `CODE_FORGE_PROOF_RUN=<run>` and `CODE_FORGE=<binary>` before close. The
default script mode performs the later combine review without rerunning proof;
close and the lane ledger check enforce the previously collected signed rows.

Shipped pack assets below a `pack.yml` remain high tier, including test-shaped PHP templates. The Go revert proof includes them as sources and checks each asset alone at base (or absent when newly added). Only an assertion RED and restored-tip GREEN add that asset to `covers`; an unread asset stays unproven. The signed row records `sources` for this check. Go `_test.go` files remain runner tests.

Go `testdata/` directories are test inputs, including new fixtures: revert proof keeps their tip contents for both RED and GREEN while reverting production sources. Shipped assets below a `pack.yml` retain the independent asset-proof rule above.

Close requires signed proven Go RED/GREEN coverage for every changed `_test.go` file in the owned proof set, independent of the block id or review risk. The row must select that test file (an exact `::TestName` label also matches); a companion file cannot inherit its proof except under the helper-only rule below. `RED_INVALID` and missing proof do not cover changed tests. Guard rows are limited to the fixture cleanup exception above; signed repair rows below cover expectation repairs. Unsigned session telemetry does not set a source file’s tier. If a block owns Go tests, a green gate that skipped its test step, or omitted the step, cannot satisfy close, including when the test gate is disabled.

A late finding is resolved by a later signed `review.approved` row for the current content when the finding records a different content hash. The approval supplies the ruling evidence, provided no later review rejects those current bytes. An approval at the unchanged finding hash, an unsigned approval, or missing re-review leaves `late_unruled`; the sweep’s own approval does not clear its late nit.

For an unproven `_test.go` file, close names its exact command: `code-forge proof red-green <block> --run <run> --test <file>`. It uses the missing file even when the block’s test metadata is absent or lists another test first.

The cleanup callback must be empty or contain exactly one call to a local function, identical to a call already present outside cleanup. This permits registering an existing fixture reaper while refusing new assertion-helper calls.

Close omits reviewed paths absent from both the block base and final working tree, including discarded fixtures that were never committed. A file present at base still needs deletion review; a surviving fixture still needs approval for its final content. If the base cannot be read, close retains the path for checking (B1154).

Go expectation repairs (B1163) use the same `proof red-green` command, with no
extra flag. When Go revert proof would be GUARD, the runner checks the selected
test file's **base version in the complete block-base tree**, with the same
anchored test names. Every selected name must fail with an assertion at base;
use `::TestName` for a repaired case in a file with passing siblings. RED there
followed by GREEN at the tip signs
`red_kind: repair`, `proven: true`. Its `covers` contains only that test file;
it never proves changed production sources or companion tests. Signed fields
`repair_base_sha`, `repair_base_test_hash`, `repair_tip_test_hash` and
`repair_test_names` bind both outcomes to their inputs. Close verifies the base
and tip hashes. A new test file or a base test that passes remains GUARD and
unproven. Missing/renamed test names, skips, build errors, panics and a failing
tip cannot prove a repair; the base run uses no API stubs or tip module overlay.

Helper-only Go test files (B1165) may inherit coverage from callers: a new or
changed `_test.go` declaring no `Test*`, `Benchmark*`, `Fuzz*` or `Example*`
function is covered only when at least one other `_test.go` in the same package
references its declarations and every such caller has signed, proven Go
assertion, stub or repair RED→GREEN evidence in the same run at its current
hash. Assertion/stub rows must bind the selected test with `test_hash`; repair
rows use `repair_tip_test_hash` and retain their base checks. Proven Go
assertion/stub rows emit `test_hash` in signed evidence and JSON as the SHA-256
of the measured selected file, including `::TestName` selections. Legacy rows
without this hash retain their verdict and cannot cover helpers. Helper coverage
does not chain through other helpers. Missing callers remain `unproven` and
are named in the refusal; an unused helper remains unproven. Files declaring
tests keep the direct-proof requirement.
