# Proof — two tiers, red→green, the measurement export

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

## §1 Tiers and what the gate enforces (R16)

Tier per file = `high` when `risk ≥ 2`, or a `proof.tiers.high.paths` match, or `security_sensitive`; else `light`. `forge proof tier --file <path> --risk <0-3> [--security] [--cwd <dir>]` prints it; it is decided at `review-file` time, recorded, and the block gate enforces the union.

| tier | proof required | when |
|---|---|---|
| light | red→green required for every new or changed test; **optional at the gate** | the coder or orchestrator runs the runner per test (§2) |
| high | red→green **required at the gate** for every changed high-tier file, plus the deeper **review** depth of `review.md` §2 (two lenses and a judge) | as above; `block close` refuses `unproven <file>` |

**`forge block close` enforces the high tier:** tier inputs are `proof.tiers.high.paths` (the union of the config at the block's base and the current one; each side needs only to load, pass the schema and hold no raw secret, else close refuses naming the key path and the fix: `forge keys set` for a secret, a fix on main and `forge block rebase` for the base side — B781), the recorded `risk`, and `security_sensitive`; a row naming the file whose MAC fails makes it high. Except for the B1152 fixture cleanup and B1165 helper-only exceptions below, each changed high-tier file needs a signed `proof` row of this run and block with `step: red-green`, `proven: true`, `red_kind: assertion` (or the Go stub/repair evidence below) whose `covers` list names the file (`revert` covers the sources it put back; `assertion-deletion` covers only its test), else `unproven <file>`; only the human's `forge block waive <id> proof --file <path>` clears it. The proof waiver has unknown severity and no `--yes` path. The orchestrator prints the exact command and the human runs it in their own terminal (`review.md` §5).
For Go only, a proven `revert` row also covers the selected `--test` file; unproven Go rows and node:test revert coverage stay unchanged.

Go API additions (B1103): both `cf-redgreen` and the built-in Go proof runner
run the real base first. On a build failure they share a stub builder: only
declarations absent at the base are added, with zero-value function/method
returns and variables, no init bodies or embed contents. New product packages retain
types/constants but zero every implementation. An assertion must fail on this
stubbed base and pass on the tip. A stub pass is `RED_INVALID` ("test passes
without the code"), as are panics, skipped/missing tests, unsupported stubs and
remaining compile errors. No package-absence shortcut is evidence. Mixed const groups blank existing names to preserve added members’ tip types, values and `iota` positions, and `stubbed_symbols` lists only added names.
The signed row records `red_kind: stub`, `runner: go`, `red: RED`, `green: GREEN`,
`classification: new_package|new_api` and nonempty `stubbed_symbols`; close accepts
that shape as proven coverage. Stub construction refusals include `stub_error`.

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


### Go module inputs (B1126)

Both Go entry points use the tip's `go.mod` and `go.sum` on the temporary base,
including when preparing zero-value API stubs. The signed runner excludes these
module files from reverted implementation sources and proof coverage. An absent
tip `go.sum` removes the base copy. Module files in the working tree stay unchanged.

Go builds and stub import/type discovery pin `GOFLAGS=-trimpath -mod=readonly`,
`GOPROXY=off`, `GOSUMDB=off`, `GOWORK=off`, `GOENV=off` and `GOTOOLCHAIN=local`.
Ambient `-modfile`, workspace and proxy settings cannot select other versions.
Readonly module mode bypasses an incomplete `vendor/` tree; exact dependencies
must already be in the module cache or available through local replacements.
Missing requirements, checksums or cached modules stay `RED_INVALID`; proof never
updates module requirements or downloads a newly resolved version.

**Mutation testing is not part of this product.** The question whether tool-made mutants on changed lines (Infection, Stryker) should be a user-facing proof tier was decided: **cut**. There is no `proof mutate`, no nightly mutation run, no `min_msi` floor, and no mutation-tool key in `.code-forge.yml`; a consumer that runs a mutation tool does so outside code-forge and never beside a coder's test run in the same tree. What replaces it as proof is the rule itself: one exact test per acceptance clause plus one negative or boundary where the clause has a failure mode — assertions that say **which** element and **how many**, never merely whether something exists — and the isolated per-file review with the convergence rule, which on this package's own build found the defects green suites had missed. The same holds for hand mutations by a coder: they cost about one test run each and a coder tends to pick mutants its own tests already kill, so a coder proves each new or changed test red→green (§2) instead; when a review finds a weak assertion, the fix is a stronger assertion, not a mutant.

Proof scales with risk; do not add more than the acceptance asks for.

`proof.extra` (an argv array) keeps a consumer's legacy proof commands running inside the gate.

## §2 Red→green — journaled, killable, RED must mean an assertion

Red→green: each new or changed test must FAIL on the old code first (red), then PASS on the new code (green). A red caused by an import, compile or crash error proves nothing; the red must be an assertion failure.

**One call proves one test** — a test file, or one case of it (`<file>::<case>` is the label) — with one of three mechanisms: `revert` (the block's changed source files are put back to their base version, so the test must fail against the code it was written for), `assertion-deletion` (a characterization test, proven by deleting its assertions) or, for a Go test-only strengthening, `strengthen` (a machine-made product mutant the old test lets live and the new test kills; see "Test-only strengthening" above). The runner does not distinguish a new test from a changed one: the caller runs it once per test the acceptance names, new or changed alike, and the count of `RED` rows is the count of proven tests — there is no separate "new cases" tally. In this version the runner is invoked per test from the coder's or the orchestrator's side; the block gate reads the resulting signed `proof` rows but does not launch the runner itself.

The runner works in the export (§3) or under the lock with a journal: it refuses when a journal already exists (an earlier run was interrupted) → journals every source file the test covers (bytes, sha256, mode — or `existed: false`) → writes the **base** version of each (`git show <base>:<path>`, never `stash` or `checkout --`); **a file the block added has no base version, so it is removed for the red run** → runs the filtered tests → **parses** the output: an assertion failure ⇒ `RED`; a fatal, compile or import error ⇒ `RED_INVALID`, which proves nothing (a removed module that the test imports is the usual cause — such a test needs an assertion that fails against the base, not an import that crashes) → restores every journaled file byte for byte, **verifies each sha256**, deletes the journal (in a `finally`, so an ordinary error restores too) → when the red step was `RED`, runs again ⇒ `GREEN`. A characterization test (`proof: characterization`) is proven by assertion deletion. The ledger `proof` row records `mechanism` and `red_kind`; one `RED` + `GREEN` pair per proven test. SIGTERM mid-run leaves the journal; `forge proof restore <block> --run <r>` restores the exact hashes and refuses when no journal exists.

**How a test report is read (B86).** A `node:test` file is still classified from its console text. A runner that writes a JUnit XML report (PHPUnit, Pest, pytest, `swift test --xunit-output`) is classified from that report instead, because console text changes with the environment and is cut at 10 MiB. The reader fails closed: a report that is missing, empty, over 8 MiB, not UTF-8 or malformed, that has a `<!DOCTYPE` or `<!ENTITY` (no entity is ever expanded) or a character that is not an XML character, or that has an element other than `testsuites`, `testsuite`, `testcase`, `failure`, `error`, `skipped`, `system-out`, `system-err`, `properties`, `property` is unreadable. Each test's id is `classname.name` (or `name`). A `<failure>` is an assertion only when its `type` names one, or when it has no `type` and its `message` names one. The names: `AssertionError`, `ERR_ASSERTION`, `ExpectationFailedException`, `AssertionFailedError`, `Failed asserting that`, `XCTAssert…`, `XCTFail`, `Expectation failed` (Swift Testing), and pytest's `assert …`. Any other `<failure>` and every `<error>` is an error. One exception: `swift test --xunit-output` writes every failed XCTest as `<failure message="failure"></failure>` (Swift 6.3; older and Linux builds write `message="failed"`), with no type and no cause. Such a bare failure (no `type`, message exactly `failure` or `failed`, an empty body; a body of only whitespace, as text or CDATA, counts as empty) counts as an assertion only when the console text has XCTest's assertion line for that same test (`<file>:<line>: error: -[Module.Suite test] : XCTAssert… failed` on macOS, `Suite.test : XCTAssert… failed` on Linux, or XCTFail's `: failed - <message>`) and shows no Swift crash (`Fatal error`, `Precondition failed`, `Assertion failed`, `Unexpectedly found nil`, `signal code`, `Illegal instruction`, `Segmentation fault`); a thrown error (`: failed: caught error`), a missing line or a crash leaves it an error. This table applies only to a runner that writes a report; a `node:test` file is still classified from its console text, as above. The RED step, first row that applies:

| when | verdict | `red_kind` |
|---|---|---|
| exit 0, no signal | `NOT_RED` | `none` |
| a timeout or a signal | `RED_INVALID` | `fatal` |
| the console text shows an import, compile or fatal error | `RED_INVALID` | `import` / `compile` / `fatal` |
| no report, or a report is unreadable | `RED_INVALID` | `error` (no readable test report) |
| no test ran (zero tests, or only skipped ones) | `RED_INVALID` | `error` (the filter ran no test) |
| any test errored, or failed without an assertion | `RED_INVALID` | `error` |
| at least one test failed on an assertion | `RED` | `assertion` |
| the run failed, but the report has no failure | `RED_INVALID` | `error` |

GREEN needs exit 0, a readable report, at least one test that ran, no failed or errored test, and every test that failed at RED present and passed; anything else is `NOT_GREEN`. The result keeps names only: `failed` is the count, and `failed_tests` lists at most 20 test ids of at most 200 characters each, never a failure message.

**Runners (B87).** A test file that is not a `node:test` file is proven through a `proof.runners` entry. Without one, a `_test.go` file gets the built-in Go runner (below), a `.php` test in a Laravel or Pest project gets the default PHP runner (PHP, below), and any other unsupported file is refused (exit 1): `only node:test files (.mjs, .cjs, .js) have a filtered test command in this version — add a proof.runners entry for it (see proof.md §2)`.

```yaml
proof:
  runners:
    - match: ["tests/**/*Test.php"]
      adapter: junit
      argv: [php, artisan, test, "{test_file}", --filter, "{test_filter}", --log-junit, "{report}"]
      env: {DB_CONNECTION: sqlite, DB_DATABASE: ":memory:"}
    - match: ["tests/**/test_*.py"]
      adapter: junit
      argv: [pytest, "{test_id}", --junitxml, "{report}"]
      timeout_s: 900
```

- **Keys.** `match`: a non-empty list of globs over repo-relative paths. `adapter`: `junit` (any runner that writes a JUnit XML report), `swift` (`swift test`: the `junit` rules plus the Swift rules below) or `xcodebuild` (`xcodebuild test`, read from its result bundle; it needs an `xcode` object, Xcode below). `argv`: the command as an argv array, never a shell string. `env` (optional): variables added to the runner's environment, which never inherits a `GIT_*` variable. A value is never recorded: the signed row and the JSON output both hold only the names (`env_keys`). When the runner's own output echoes a value of 8 or more characters, code-forge masks it in every line it prints, as for gate env (below). `timeout_s` (optional): 60 to 7200 seconds per step, default 600.
- **Tokens.** An argv item that is exactly one of these is replaced: `{test_file}` the repo-relative test path; `{test_id}` `<file>::<case>`, or `<file>` with no case (a pytest node id); `{test_filter}` the case, regex-escaped (for `swift`, anchored as `(?:^|[./])<case>(?![^/])`, and with no case the file's base name, regex-escaped and anchored as `\.<name>/`); `{report}` the path where the runner must write its JUnit report. The `xcodebuild` adapter has its own tokens instead (Xcode, below). A token is a whole item, never part of one (`--log-junit={report}` is refused; give `--log-junit`, `"{report}"`), and never `argv[0]`. `validate` refuses: an empty `proof.runners: []` (leave the key out for no runner); an entry key it does not know (a typo such as `timeout`); an unknown adapter; a missing or empty `match`; a missing or empty `argv`, an `argv` given as one shell string, or an argv item that is not a string; a NUL character in an argv item or an env value; a token inside a longer item, a token as `argv[0]`, and a token-shaped item the adapter does not list (with an unknown adapter, one no adapter lists); a `junit` or `swift` argv without `{report}`, or without a test token (`{test_file}`, `{test_id}` or `{test_filter}`: a proof must name its test); with an unknown adapter, an argv without a report item of any adapter (`{report}` or `{result_bundle}`) or without a test token of any adapter (`{test_file}`, `{test_id}`, `{test_filter}` or `{only_testing}`), so a misspelt adapter still shows every argv error; the `xcodebuild` checks below; a `timeout_s` out of range.
- **Selection.** The runner list is read from the run's config snapshot, never from the live `.code-forge.yml`: `run start` freezes it, `run reload` refuses to change it, and while it is set no block may own `.code-forge.yml`. A coder cannot change the command that proves its own work. The first entry whose `match` covers the `--test` file runs it. No entry matches and the file is `.mjs`, `.cjs` or `.js`: the built-in `node:test` command, as before. A run started without a snapshot uses no runner.
- **Fail closed.** A `junit` runner whose argv has `{test_filter}` needs a case: `--test <file>` with no `::case` is a usage error (exit 2, no row): give `--test <file>::<case>`. A `swift` runner accepts a missing case: it then filters by the file's suite (Swift, below). An empty case (`<file>::`), and a test path or a case that starts with `-`, are refused (exit 2, no row). A snapshot list that is not a list, is empty, or has an entry that fails the checks above refuses the proof (`runner-invalid`, exit 1, no row): the entry is never run, never skipped, and the file never falls through to another entry or to `node:test`. A matched entry that has no runner hook is a usage error instead (exit 2, no row, no precheck).
- **The run.** Each step (RED, GREEN) gets a fresh report dir under the run's temp root, outside the work dir; the runner runs in the work dir (the export, or the tree under the lock) and the dir is deleted after its report is read. RED is classified from the report (the table above), GREEN by the GREEN rule above; a GREEN step that throws is `NOT_GREEN`, and the row is still written. A changed file that a runner's `match` covers is a test, never a source: it is not reverted. The journal, restore and signal rules are the same as for `node:test`.
- **Go (B995).** `forge proof red-green B1 --run <r> --test native/pkg/value_test.go` runs only the top-level `Test` functions declared in that file; append `::TestValue` to select one exact function. It finds the nearest `go.mod` inside the worktree and runs the package with `go test -count=1 -trimpath -p 2 -json -run '^(TestValue|...)$'`. All `_test.go` files stay at tip during the source revert. Go JSON test failures count as assertions; build/compile errors, panics, missing or skipped selected tests, timeouts and signals are `RED_INVALID`. GREEN requires exit 0 and every selected test passing. An empty file selection or a case absent from the file is refused before running. Go assertion deletion is unsupported; use `revert`. Each step uses a disposable HOME under the executing worktree's `.code-forge/`, with `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GOTOOLCHAIN=local`, and no `CODE_FORGE_RUN_ID` inherited by tests. Existing Go caches are retained; the code-forge command itself keeps its normal HOME for signing and reviewer login. The signed row and JSON use `runner: go`, bounded `failed_tests` function names and `env_keys: [GIT_CONFIG_GLOBAL, GIT_CONFIG_NOSYSTEM, GOTOOLCHAIN, HOME]`, never values. An explicit matching `proof.runners` entry takes precedence.
- **Swift (B88).** The `swift` adapter runs `swift test` through SwiftPM:

  ```yaml
  proof:
    runners:
      - match: ["Tests/**/*.swift"]
        adapter: swift
        argv: [swift, test, --parallel, --filter, "{test_filter}", --xunit-output, "{report}"]
  ```

  `swift test --filter` searches its regex in each test's `Module.Suite/test` id, unanchored. `{test_filter}` is the case, regex-escaped and anchored: it starts the id or follows a `.` or `/`, and it ends the id or is followed by a `/` (`--test Tests/KitTests/ClampSwiftTests.swift::ClampSwiftTests/capsHigh()` gives `(?:^|[./])ClampSwiftTests/capsHigh\(\)(?![^/])`), so it never selects a near-name suite (`MoreClampSwiftTests/capsHigh()`) or a longer test name (`testCapsHigh` never selects `testCapsHighToo`); give the case as `Suite/test`, because a bare test name (`::capsHigh()`) selects that test in every suite. The end is not `$`: SwiftPM 6.3.3 matches a Swift Testing test against an id with more after the test name, so `$` selects no Swift Testing test. A `swift` runner accepts a missing case: `{test_filter}` is then the file's base name, regex-escaped and anchored with a `.` before it and a `/` after it (`ClampXCTests.swift` gives `\.ClampXCTests/`), so it selects that suite only and never a near-name suite such as `BarClampXCTests` or `ClampXCTestsHelpers`; name each XCTest class or Swift Testing suite after its file. A run that selects no test (a suite not named after its file) exits 0 and writes both reports with zero tests (SwiftPM warns "No matching test cases were run"): RED is `NOT_RED` (exit 1, no proof; like every verdict, it still writes its `red-green` row, with `green: null` and `proven: false`); a GREEN run that selects no test is `NOT_GREEN`. Keep `--parallel`: without it SwiftPM 6.3 writes no XCTest report at `{report}`, and a step that wrote the Swift Testing report but no XCTest report is `RED_INVALID error` (the reason names `--parallel`) and never `GREEN`. The adapter reads every `.xml` file in the step's report dir: the XCTest report at `{report}` and the Swift Testing report SwiftPM writes next to it as `<report stem>-swift-testing.xml` (`report-swift-testing.xml`); a failure in either counts. A missing or unreadable report proves nothing: at RED it is `RED_INVALID error`, with no `failed` count and no `failed_tests`; at GREEN it is `NOT_GREEN`, also when every test that failed at RED passed in the other report (GREEN needs every report file RED had). A test that crashes, such as one that hits `fatalError`, leaves the Swift Testing report cut off: `RED_INVALID error`. A failed run that wrote no report at all and whose console shows a `swiftc` error (`<file>.swift:<line>:<col>: error:`, `error: emit-module command failed`, `error: compile command failed`) is `RED_INVALID compile`; an XCTest assertion line (`<file>.swift:<line>: error: -[…]`, no column), a crash (`<file>.swift:<line>: Fatal error: …`) and SwiftPM's closing `error: fatalError` are not compile errors, and no report without a compile line stays `RED_INVALID error`. **A test of a new API needs the human waiver:** a test that calls a function, type or method the block added does not compile at base, so `revert` gives `RED_INVALID compile`, never `RED`. For a high-tier file the only way past the gate is the human's `forge block waive <id> proof --file <path>` (D3), run by the human in their own terminal; prove the behaviour with a test of an API that already exists at base where you can. For the block gate, a SwiftPM `gates.test` is `test: {argv: [swift, test, --parallel]}`.
- **Default PHP runner and the Go engine (B827).** The whole runner path (entry match, tokens, the `junit`, `swift` and `xcodebuild` adapters, the RED and GREEN classifiers, the signed row) runs in the Go engine, under export isolation and from a block worktree alike; nothing hands over and no Node is needed (0.25.1 refused these with `not supported in this case yet (proof-runner)`). When no entry matches a `.php` test, the default runner is a `junit` runner: `[php, artisan, test, "{test_file}", --log-junit, "{report}"]` with `--filter "{test_filter}"` added when the test has a case, in a project with an `artisan` file; without one, `vendor/bin/pest` in place of `php artisan test` when `vendor/bin/pest` exists or `composer.json` requires `pestphp/pest`. Any other `.php` project needs a `proof.runners` entry. A proven row (`red: RED`, `red_kind: assertion`, `proven: true`) covers the block's changed sources, and `block close` then passes the `unproven` rule for them.
- **PHP (B89).** PHPUnit and Pest are proven through the `junit` adapter with the Laravel runner above, `[php, artisan, test, "{test_file}", --filter, "{test_filter}", --log-junit, "{report}"]`: `php artisan test` passes the file, `--filter` and `--log-junit` through to PHPUnit and to Pest (verified live, §4), so a Laravel app needs no `vendor/bin/phpunit` or `vendor/bin/pest` runner. Give the case as the test's own name: the PHPUnit method (`--test tests/Unit/ClampTest.php::test_caps_high`) or the Pest description (`--test tests/Unit/ClampTest.php::caps high`). `{test_filter}` is the case, regex-escaped. PHPUnit and Pest read `--filter` as a regex and search it in the test name unanchored, so a longer name that contains the case runs too, and must then pass at GREEN. Because the case is escaped, a Pest description with `( ) [ ] . + ? /` is safe: it selects that test and not a near name (checked on Pest 4.7.8 with `clamp (high) [edge] a.b + c? x/y`). A description with `#` and digits or with `@` selects no test (PHPUnit reads those as a data-set name). **A PHP run that selects no test is `RED_INVALID error`, where a Swift one is `NOT_RED`,** because of the exit code: PHPUnit and Pest print "No tests found.", exit 1 and write an empty report (`<testsuites/>`; seen live on Pest 4.7.8 through artisan and on PHPUnit 12.5.33 run directly in the Pest app, in both console forms). The RED classifier (`classifyReport`) checks exit 0 first: exit 0 is `NOT_RED`, which is what `swift test` gives, since it exits 0 when no test matches. A non-zero exit goes on: the console holds no import, compile or fatal line, the report is readable, and no test in it ran, so the classifier stops at its "the filter ran no test" row: `RED_INVALID error`. Neither is a proof. The report's ids are `Tests.Unit.ClampTest.test_caps_high` (PHPUnit) and `Tests.Unit.ClampTest.caps high` (Pest); in a filtered run the root suite is named after the test class (in a full-config run after the `phpunit.xml` path), and the reader does not depend on that name. A failed assertion is `<failure type="PHPUnit\Framework\ExpectationFailedException">`: `RED assertion`. **A test of a class the block added is `RED_INVALID`:** at base the class is gone, the test errors (`<error type="Error">`, `Class "App\Support\Greeting" not found`, runner exit 2), and the kind is `import` in both of Laravel's console forms: its plain text, and the one-line JSON summary Laravel 13 prints under an AI agent (`CLAUDECODE` or another agent variable set), where the class name is JSON-escaped (`Class \"App\\Support\\Greeting\" not found`). It proves nothing; for a high-tier file the way past the gate is the human waiver, as for a new Swift API.
- **Xcode (B102).** An app that only builds with Xcode (an `.xcodeproj` or `.xcworkspace`, iOS targets) is proven through the `xcodebuild` adapter, which runs `xcodebuild test` and reads its result bundle:

  ```yaml
  proof:
    runners:
      - match: ["AppTests/**/*.swift"]
        adapter: xcodebuild
        xcode:
          workspace: App.xcworkspace   # or project: App.xcodeproj; neither = a Swift package in the work dir
          scheme: App
          destination: "platform=iOS Simulator,name=iPhone 17"
          test_target: AppTests
        argv: [xcodebuild, test, -workspace, "{workspace}", -scheme, "{scheme}", -destination, "{destination}", "{only_testing}", -resultBundlePath, "{result_bundle}"]
  ```

  The `xcode` object needs `scheme`, `destination` and `test_target` (one target name, no `/`), and at most one of `workspace` and `project`; each value is a non-empty string that does not start with `-`. Only an `xcodebuild` entry may have an `xcode` object, and an `xcodebuild` entry must have one. Its tokens are `{workspace}`, `{project}`, `{scheme}` and `{destination}` (the values from the snapshot's `xcode` object), `{only_testing}` (one item, `-only-testing:<test_target>/<Suite>[/<test>]`, the Suite from the case or the file's base name) and `{result_bundle}` (a fresh `<step dir>/r.xcresult` path under the run's temp root, outside the work dir, that does not exist yet). `validate` refuses an `xcodebuild` argv without `{scheme}`, `{destination}`, `{only_testing}` or `{result_bundle}`, a `{workspace}` or `{project}` token whose key is not set, a `workspace` or `project` key with no matching token, and `{report}` or a test token (those belong to `junit` and `swift`). The schema says the same where JSON Schema can: no value starting with `-`, no `/` in `test_target`, not both `workspace` and `project`, `xcode` required for `xcodebuild` and refused for any other adapter. The case is `<Suite>` or `<Suite>/<test>`: `--test Tests/KitTests/ClampXCTests.swift::ClampXCTests/testCapsHigh`, or with no case the file's suite (`-only-testing:KitTests/ClampXCTests`). What Xcode 26.6 was seen to do with `-only-testing`: a near-name suite (`ClampXCTestsExtra`, `MoreClampSwiftTests`) was not selected; **a Swift Testing case needs its `()`:** `::ClampSwiftTests/capsHigh()`; without them nothing is selected and `xcodebuild` exits 0; an XCTest case works with or without `()`. **Exit 0 with no test run is `RED_INVALID error`** (the filter ran no test). This differs from `junit` and `swift`, where any exit 0 is `NOT_RED`: `xcodebuild test` exits 0 when its filter selects nothing, so an empty run says nothing about the test and is never read as "the test passed". A clean exit with no bundle or an unreadable one is `RED_INVALID error` too. At GREEN, an empty run, a missing or unreadable bundle, or a test outside the suite is `NOT_GREEN`. With a case, the scope is still the whole `<test_target>/<Suite>/`: another test of the same suite in the result is not refused, and when it failed with an assertion too it is one more RED failure that GREEN must see pass. A nested Swift Testing suite cannot be named as a case: `Outer/Inner/test()` is refused (`usage`, nothing run); give the outer `<Suite>` to run all of it.

  **The precheck** runs before the export is built and before any file is reverted, and only reads: `xcode-select -p` must point at a full Xcode, else exit 1 `xcode-missing` (Command Line Tools only, or no developer directory). A simulator destination (`platform=iOS Simulator`, or the watchOS, tvOS or visionOS simulator) must name, by `name` or `id` (and by `OS` when given; `OS=latest` matches any), a device that `xcrun simctl list devices available -j` lists, else exit 1 `destination-unavailable`, with the names that do exist (at most 10). A simulator destination with neither `name` nor `id` is `destination-unavailable` too, before `simctl` runs: the message says it names no simulator. `platform=macOS` needs no simulator check. Either refusal writes no row and no journal and leaves the tree unchanged. code-forge never boots, creates or deletes a simulator. Both commands get the runner's env (no `GIT_*`) and a 30 s timeout.

  **The result** is read with `xcrun xcresulttool get test-results tests --path <bundle>` (argv only, 60 s timeout, output capped at 8 MiB). A test's id is `<test_target>/<nodeIdentifier>`: `KitTests/ClampXCTests/testCapsHigh()` (XCTest) or `KitTests/ClampSwiftTests/capsHigh()` (Swift Testing). A failure message is an assertion only when it is `XCTAssert… failed` (not `… failed: threw error`), XCTFail's `failed` or `failed - <message>`, or Swift Testing's `Expectation failed: …`. A thrown error (`failed: caught error: …`, `Caught error: …`), `Issue recorded: …` or a crash is an error, so the test proves nothing (`RED_INVALID error`). No bundle, a bundle that is not a directory, a failed `xcresulttool`, JSON that does not parse, two tests with the same id, and a node type, place or result the reader does not know: no readable result, `RED_INVALID error` at RED and `NOT_GREEN` at GREEN. Today that makes these unreadable: a parameterized Swift Testing test (`Arguments` nodes), repetitions (`Repetition`, `Test Case Run`), a run over several destinations or test plan configurations (`Device`, `Test Plan Configuration`), a `Runtime Warning`, and the result `Expected Failure`. Prove such a test through a plain case, one destination and no repetitions. **Only the named suite counts:** a test outside `<test_target>/<Suite>/` is `RED_INVALID error` at RED and `NOT_GREEN` at GREEN (the filter ran other tests). This holds for a run that exits 0 too: a passing run with any test outside the suite, or with only such tests, is `RED_INVALID error`, never `NOT_RED`, since the test under proof did not run cleanly in scope. **A build failure is `RED_INVALID compile`:** `** BUILD FAILED **` or `** TEST BUILD FAILED **` in the output, `xcodebuild test`'s `Testing cancelled because the build failed.` (Xcode 26.6 then ends with `** TEST FAILED **`), or no test results and a `swiftc` error. A test of a new function is such a case, and needs the human waiver, as for Swift.
- **The row.** The signed `proof` row and the JSON output add `runner: <adapter>`, `env_keys` (the entry's env variable names, `[]` without an `env`) and `failed_tests` (names only) when a runner was used; an invalid RED (a missing or unreadable report) has no `failed` count and an empty `failed_tests`. `failed_tests` is a bounded list of test names (at most 20, each cut at 200 characters, control characters removed), never a failure message. The full list of failed ids that GREEN checks (`failed_ids`) stays in memory and is never stored. A `node:test` row is unchanged.

## §3 The measurement export (R13) — `proof.isolation: export`, the default

Parallel blocks share one working tree, so nothing is measured there. `forge proof export <block> --run <r>` builds `.code-forge/export/<block>/`: (a) `git archive <base_sha>` extracted; (b) every path the base's `.gitattributes` marks `export-ignore` restored from `git show` — the hazard is real: repositories mark `/.github` and `CHANGELOG.md` that way; (c) every path in `proof.export.copy_untracked` that exists in the main tree added (`.env`, `.env.testing` by default; never anything under `.code-forge/`) — because the export holds copies of `.env`, `proof export` and `proof red-green` refuse before any write (exit 1, nothing exported) while git would see `.code-forge/`, and print the fix: add `.code-forge/` to `.gitignore` (`init` and `upgrade` add it, B828); (d) the block's owned files at their **current** content — new files included, and an owned file that existed at the base but is deleted in the tree is **removed from the export** too (listed under `removed` in the export's result), so a deletion is measured as a deletion; for a block without a worktree, the changed files of every other **open** block of the run without a worktree that shares an owned file with it (or with such a sibling) are copied the same way at their current content — new, modified or deleted — so a shared file that calls into a sibling's new file builds as in the checkout (listed under `siblings` and `sibling_files` only when one was carried; RED still reverts only the proving block's own sources, so GREEN is the checkout and RED is the block's change reverted; no git call is added, B1242); (e) the dependency dirs in `proof.export.link_dirs` symlinked read-only — except a **Composer vendor dir** (one holding `composer/autoload_real.php`), which is **copied** (listed under `copied` in the export's result): PHP resolves `__DIR__` through symlinks, so a linked `vendor` makes Composer's autoloader load `App\…` and `Tests\…` from the main tree, where another block's half-written file would leak into the measurement. Gates, red→green and the test-count delta run there; a successful `block close` deletes it unless `proof.export.keep_after_close: true` (B1223). A gate command that fails inside the export with a missing-file error is reported as `export.incomplete: <path>` with the sentence *add it to `proof.export.copy_untracked` or set `proof.isolation: lock`* — never as a red test.

**Cleaning exports (B1223).** Nothing reads an export after the proof step: a reopened block's next proof rebuilds it from the base, ledger rows keep only `base_sha`, `restored` and `untracked`, and `proof restore` reads only its journal after a crash. So a successful `block close` (closed, or closed with a deferred human check) deletes `.code-forge/export/<block>` and prints `block <id> proof export removed: <dir> (<size>; …)`, unless `proof.export.keep_after_close` is `true` (default `false`). A failed close and `block stop` never delete it. `forge proof export prune` (a dry run) lists each `export/<block>` and each leftover `repair-*` folder (a repair proof writes its pid to `repair-*/.owner`; a folder whose pid lives is kept) with its size; `--apply` deletes them and prints the total freed; `--json` gives `{dir, apply, folders:[{name, kind, bytes, action, reason}], count, bytes, freed_bytes}`. The folder is keyed by block id only, so an export stays while that block id is not closed, stopped or landed in any active run of the same workspace (a reopened block or a later attempt counts), and while its proof journal (`.code-forge/proof-journal.json`) exists — restore it with `forge proof restore <block> --run <r>` first. `forge proof export <block> --run <r> --remove` takes a closed block with the same checks (exit 1 with the reason when it must stay). Prune writes no ledger row: `report`, `ledger tail` and `run human-checks list` print the same bytes before and after.

**`proof.isolation: lock`** is the fallback for stacks whose tests cannot run from an export: `forge proof lock <block> --run <r>` takes a run-wide lock (Solo `lock_acquire` when present, else a lock file) that pauses other blocks' gate runs (`proof.busy`); the runner works in the shared tree with the journal; `forge proof unlock <block> --run <r>` releases it. The ledger flags `isolation: lock`.

**`proof.isolation: worktree` (B62a)** gives each block its own git worktree on its own branch. `forge block open` runs `git worktree add <dir>/<block> -b <branch> <base>` before anything is recorded. It stores `worktree {path, branch, base_sha}` on the block (the path is absolute), writes a signed `worktree.created {block, path, branch, base}` row before `dispatch`, and prints `worktree <path> · branch <branch>` between the open line and the pointer. The keys are under `proof.worktree`:
- `dir`: where the trees go, resolved from the repository top level (not from the workspace, even when the workspace is a subdirectory). The default is `../<repo-name>-worktrees.noindex` on macOS and `../<repo-name>-worktrees` elsewhere, where `<repo-name>` is replaced with the basename of the repository top level: outside the repository, so the main tree never shows the worktrees as untracked files. An explicit `dir` is unchanged. A `dir` through a symlink is recorded by its realpath. On first use of the macOS default, a missing `.metadata_never_index` marker is created; an existing file is preserved. Other platforms, explicit directories, and retained old directories receive no marker.
- `branch`: a template, default `forge/{run}/{block}`. Only `{run}` and `{block}` are substituted, and the name must pass `git check-ref-format --branch`.
- `base`: the commit-ish the tree starts from. The default is the block's base (`--base`, else HEAD).

Live worktrees never move: a block keeps its recorded path, and a run with worktrees in the old default directory keeps that directory for new blocks. New runs use the new platform default. On macOS, `doctor` warns if the effective directory has no path component ending in `.noindex`, with a `proof.worktree.dir: ../<repo-name>-worktrees.noindex` fix. To migrate an old folder, finish or end the runs first, then `mv ../<repo-name>-worktrees ../<repo-name>-worktrees.noindex`, or remove the old folder when its contents are no longer needed. Never move a live worktree. Temp packets stay in `$TMPDIR/code-forge/…`: macOS excludes the default `$TMPDIR` under `/private/var/folders` from Spotlight indexing already.

The open is refused (exit 1, `…; nothing was recorded`: no block, no row, no dispatch, no tree, no branch) for a block id that is not one plain path segment, an invalid branch name, a branch that already exists (checked again just before `git worktree add`, so a branch made after the plan is refused and kept, never deleted), something already at `<dir>/<block>`, a base that is not a commit, or a failing `git worktree add` (git's reason is named; a tree git registered anyway and a branch the failed add made are removed again, and anything that cannot be removed is named: `…; nothing was recorded, but left behind: <what> (<git's reason>) — remove it by hand`). If the open fails after the tree was made (a ledger row or the run record cannot be written), the tree is removed again (`git worktree remove --force`) with the branch the open made; the open's own error is shown, and anything that could not be removed is added to it: `Removing the worktree of the failed open left behind: the worktree <path> (<reason>); the branch <branch> (<reason>) — remove them by hand.`

A re-open of the same block (`--attempt`) reuses its worktree and branch as they are, printing `· reused` with no new `worktree.created` row. The block's base is then the tree's `base_sha`, not HEAD; a `--base` that names another commit is refused (exit 1, nothing recorded). `block rebase` is refused for a block with a worktree (exit 1): its base is the base of its tree. A tree still registered at the path but on another branch or a detached HEAD refuses the re-open (`worktree <path> is on <branch | a detached HEAD>, not <branch>`). A tree that is gone — removed by `--remove-worktree`, or its directory deleted by hand (git then lists it `prunable`; the open runs `git worktree prune`) — is added back at the same path on the same branch, with a new `worktree.created` row.

Overlap: two open blocks that each have their own worktree, at different paths, may own the same path (at `block open` and `block claim`). A block without a worktree is checked against every other open block exactly as under export, and `.code-forge.yml` is still never an owned file.

`forge block close <id> --run <r> --remove-worktree` (orchestrator only, forbidden to coders) runs `git worktree remove <path>` after a successful close. It never uses `--force` and always keeps the branch. A tree whose directory is gone refuses the close itself (see below); one that vanishes after that check (git lists it `prunable`) is pruned with `git worktree prune` and reported as removed (`worktree.removed`, exit 0).
- Success writes a signed `worktree.removed {block, path, branch}` row.
- A tree with modified or untracked files is kept. The command writes a signed `worktree.remove_failed {block, path, reason}` row and exits 1, and the block stays closed. It prints `block <id> closed`, then `block <id> worktree NOT removed: <git's reason> — the block stays closed; the tree stays at <path> (commit or clean it, then git worktree remove it)`.

If Git fails with `Directory not empty` but has already unregistered the tree (for example, Finder wrote `.DS_Store` during deletion), the shared removal helper reports `worktree <path> was unregistered but files are left; remove them with: rm -rf <path>`. It never deletes these leftovers itself.

Without the flag the tree stays. The flag on a block without a worktree is a usage error (exit 2).

`proof.isolation` and `proof.worktree` are fixed for the run: they are read from the run's config snapshot, and `run reload` refuses to change them. Nothing is ever pushed or merged, and no branch is deleted except one a failed open made itself.

**Where a worktree block's work is measured.** Gates, reviews and the close check of a block with a worktree run in its tree, never in the main checkout:
- `forge gates run --run <r> --block <id>` runs every gate with cwd = the workspace's place in the tree (leave `--cwd` out for a worktree block): the tree root when the workspace is the repository top, else the workspace's subdirectory inside the tree. `{test_files}` resolves the tests in the tree, and `gates.full_suite_threshold_files` counts the owned files in the tree. The gates themselves still come from the main tree's `.code-forge.yml`. The `gate.red` and `gate.done` rows and the JSON output carry `worktree: <path>`. The only `--cwd` accepted is that same place in the tree (compared by realpath), which is the same as no `--cwd`; any other `--cwd` is refused (exit 2): `gates run: block <id> of run <r> works in its worktree <path>, not in --cwd <dir> — drop --cwd (or give the worktree); no gate was run`. Any `--cwd=<dir>` (one argument with `=`, which is not read as `--cwd`) is refused too (exit 2), whatever it names: `gates run: block <id> of run <r> works in its worktree <path>, not in --cwd=<dir> — drop it (--cwd=<dir> is not read as --cwd); no gate was run`. For a block without a worktree, `--cwd` and `--cwd=<dir>` behave as before. A recorded tree that is gone, not a directory, lacks the workspace's subdirectory, or is not on the block's branch (another branch, a detached HEAD, or a plain directory), or is malformed (no absolute path, a branch that is empty or has control characters, a `base_sha` that is not 40 or 64 lowercase hex) refuses the run (exit 1): `gates run: block <id> of run <r>: <reason>; no gate was run`, e.g. `the worktree <path> is gone (removed or moved)`. `gates run` takes no count at `base_sha`: there is no test-count delta for a worktree block.
- `forge review-file`, from the main tree or from inside the tree, queues in the main tree's `.code-forge/queue`, where the worker runs. The file must lie inside the tree: a path with a `..` segment, an absolute path, or a symlink that leads out of the tree is refused (exit 1, nothing queued) with `{"status":"refused","reason":"bad-path","message":"…"}`. The content hash, the diff against the tree's `base_sha`, the peers' diffs and the fix hunks are read in the tree the run record names (never a path from the ticket). The ticket and the answer carry `tree: <path>` (the realpath), and the tree is part of the ticket id, so the same bytes in the main tree and in the tree are two tickets. A repeat request answers with the tree it was given, never with a path stored in the ticket. The worker reads the tree from the run record; a ticket whose `tree` is not that tree, or a ticket with no `tree` for a block that has one, is `review.unavailable` with `reason: worktree-mismatch` (paths compared by realpath). A block the run record gives no worktree is hashed in the main tree, wherever `review-file` is called (also from inside another block's tree), and its ticket carries no `tree`; only a run record that cannot be opened here (no such file, no permission) falls back to the tree `review-file` is called from. The packet's facts slot says `Worktree: the file is reviewed as it is in the block's worktree <path> (branch <branch>), against the block base.`. A file changed only in the main tree is never seen. A recorded tree that is gone, off its branch (`worktree-branch-mismatch`) or malformed, or a run record that exists but cannot be read (`run-record-unreadable`), refuses `review-file` (exit 1, nothing queued): `{"status":"refused","reason":"worktree-missing","message":"block <id>: the worktree <path> is gone (removed or moved); nothing was queued"}`. A tree that goes away after the ticket was queued makes it `review.unavailable` with `reason: worktree-missing` (`worktree-malformed` for a bad record, `worktree-branch-mismatch` off the branch), which is retryable.
- The `reason` for each refusal (gates run, block close, proof, `review-file`, and the worker's `review.unavailable`): `worktree-missing` the tree is gone; `worktree-not-dir` its path is a file; `worktree-malformed` the record has no absolute path, a path or branch with control characters, an empty branch, or a `base_sha` that is not 40 or 64 lowercase hex; `worktree-branch-mismatch` the tree is on another branch, detached, or a plain directory; `worktree-foreign` the path is a checkout of another repository (its git common dir differs from the workspace's), even on a branch of the same name; `worktree-workspace-missing` the tree lacks the workspace's subdirectory; `git-failed` git could not run (timed out, could not start, killed), with git's reason; `run-record-unreadable` the run record exists but cannot be parsed or names no workspace; `worktree-mismatch` (worker only) the ticket's `tree` is not the recorded one; `bad-path` (`review-file` only) the file leaves the tree.
- `forge block close` runs no gate (for any block), so no gate runs outside the tree at close: a worktree block's gates are `gates run --block <id>`, which runs in the tree. It measures the changed, unowned and reviewed files in the tree against its `base_sha`, committed on the branch and uncommitted alike. A change in the main tree or in another block's tree never counts. Paths under a `.code-forge/` folder (any depth) are never measured and never recorded in `tree_at_open`, whatever `.gitignore` says (B829). Otherwise, in the tree nothing is exempt: the main tree's dirty files at open (`tree_at_open`) excuse nothing, and a file a sibling open block owns is unowned too (`block <id> open: unowned_change <file>`, exit 1), since a sibling's work is in its own tree. When no owned file differs but owned files have review rows, the WARN says the work was likely `done outside the block's worktree (in the main checkout or another tree)`. A tree that is off its branch or malformed refuses the close too (exit 1, `block close: block <id>: <reason>, so its work cannot be measured; nothing was recorded`). A tree that is gone refuses the close (exit 1): `block <id>: its worktree <path> is gone (removed or moved), so its work cannot be measured — restore it on branch <branch> (git worktree prune, then git worktree add <path> <branch>) and close again; nothing was recorded`.
- `forge proof export <id>` and `forge proof red-green <id>` read the block's changed files, the `--test` file and the base in the tree (the workspace's place in it, against the tree's `base_sha`). The mutation proof runs in an export built FROM the tree, never in the tree itself: the export is written to the main tree's `.code-forge/export/<id>` (where `export --remove` and `proof restore` look), so the tree's files and `git status` are exactly as they were after the proof. This was chosen over measuring in the tree under the proof lock, because a crash mid-proof could leave a reverted source in the tree. The config (`proof.export.link_dirs`, `copy_untracked`) still comes from the main tree's `.code-forge.yml`; the link dirs and untracked files are taken from the tree. The `proof` rows are `isolation: export` and carry `worktree: <path>`, even if the main tree's `.code-forge.yml` was later edited to `isolation: lock` (no proof lock is asked for). A recorded tree that is gone, off its branch or malformed refuses (exit 1, no row): `proof <verb>: block <id> of run <r>: <reason>; no proof was run`. `proof lock <id>` on a worktree block is refused (exit 2, no lock, no row): `proof lock: block <id> is proven in an export built from its tree; proof lock does not apply`. A block without a worktree under `isolation: lock` still refuses `proof export` (exit 1, `proof export: proof.isolation is lock — use proof lock instead of an export`). `unlock`, `restore` and `export --remove` act only on the run's lock and the export directory, as before.

None of them pushes, merges or checks anything out: the work stays on the block's branch, and the main tree's HEAD and index never move. Blocks without a worktree (export, lock) are unchanged.

Test-count delta (blocks without a worktree) = the count on the block's filtered run in the export minus the same filter at `base_sha` (a second export, cached per base). The full suite runs only above `gates.full_suite_threshold_files`, also in the export. This delta belongs to the proof/export path; `gates run` never takes it.

**Related tests (B60).** A gate argv item that is exactly `{test_files}` (one whole item, never part of one, never the command, never the only item — `validate` refuses those — never a shell string) runs only the block's tests under `forge gates run --cwd <dir> --run <r> --block <id> [--slug <slug>]`: the paths given at `block open --tests` (the precise way), else the owned entries that are concrete files (no glob, no trailing `/`) and look like tests (a `test`/`tests`/`__tests__`/`spec` directory, or a name ending `.test.*`, `.spec.*`, `Test.php`, `_test.go`, or `test_*.py`). When the block owns more files than `gates.full_suite_threshold_files` (default 10; owned files: globs and directories count the tracked and new (not ignored) files they cover, a path not created yet counts as 1; outside a git repository each entry counts 1, and any other git failure runs the full suite with `reason: threshold`), the item is dropped with `reason: threshold`; when no test file is known, or `gates run` has no `--run/--block`, it is dropped with `reason: no_tests`. Dropped, the gate runs the full suite. The `gate.red` and `gate.done` rows say which: `scope: related` with `test_count`, or `scope: full` with `reason`; with `--run/--block` they also name `run` and `block`. A gate without the item runs exactly as before (no scope is worked out and its rows carry none). A test path that starts with `-` is refused, never passed as an option. Example: `test: [npx, vitest, run, "{test_files}"]`. For a worktree block (`proof.isolation: worktree`), leave `--cwd` out (`gates run --run <r> --block <id>`): the gate runs in the tree, `{test_files}` resolves the tests there, and the threshold counts the owned files in the tree, never the main tree's.

**Fix rounds (B99).** `code-forge gates run --run <r> --block <id> --changed` compares owned file hashes with the block's last green `gate.done` from `gates run --run <r> --block <id>`. Any green `code-forge gates run --run <r> --block <id>` records the owned file hashes on `gate.done`, including runs without `--changed`; when `--slug` is omitted, these rows go to the run's project ledger. More than 200 owned files means no record, so the next `--changed` falls back with `no_baseline`; unreadable inputs also leave no record. `{test_files}` expands to changed tests and stem-paired tests of changed sources; `{changed_files}` expands to changed lint/format paths. Deleted files still count for pairing and the threshold, but both tokens receive only files that exist now. Both tokens must be whole argv items and cannot be the command or the only item; config validation refuses a gate whose command or only item is `{changed_files}`. Without `--changed`, `{changed_files}` is dropped. Gates without tokens run as before. Rows carry `scope: changed`, including fallback rows with a `reason`: `no_baseline` uses today's scope, `unpaired` uses today's test scope when a changed source has no test pair, `threshold` runs the full suite above `gates.full_suite_threshold_files` changed files, and `no_changes` uses today's scope when nothing is left to run. The coder's fix-round TESTS line may come from `code-forge gates run --run <r> --block <id> --changed`; the orchestrator runs the full `code-forge gates run --run <r> --block <id>` before `block close` (D2).

**Gate env (B60).** A gate may be `{argv: [...], env: {NAME: value}}`; the variables are added to that gate's environment (`env: {}` is no env). code-forge never prints or records an env value. Gate env is not a secret store. Child output is masked only for values of 8 or more characters. `gates detect`, results, ledger rows, `doctor` and `init` show only the names (`env_keys`); put secrets in the environment or a secret manager (`validate` refuses secret-looking values). A short value (`CI=1`, `MODE=test`) is not masked, so `npm test` stays readable. A block that edits `.code-forge.yml` shows the values in its own diff.

## §4 Verified and unverified stacks

The export is proven on the package's own example repository (a Node library with a `node:test` suite, `/.github` and `CHANGELOG.md` restored from `export-ignore`).

**PHP (Pest and PHPUnit, Laravel) under export: VERIFIED** on 2026-10-11 with PHP 8.4.25, Composer 2.10.2 and Laravel Framework 13.35.0 — a fresh `laravel/laravel` skeleton once on PHPUnit 12.5.38 (as shipped) and once on Pest 4.7.8 (`pestphp/pest` + `pestphp/pest-plugin-laravel` added). Its live re-run test (`test/proof/laravel-live.test.mjs`) was removed with the Node suite (B690b). Each check builds the skeleton, commits it with a broken `app/Support/Clamp.php`, adds the block's owned files (the fixed `Clamp` and its unit test, a new `app/` class and its unit test, a feature test that writes to the database), breaks a file the block does not own in the main tree (the main tree goes red), builds the export with the default lists and runs the detected gate `php artisan test --compact` there: exit 0, 6 tests passed (the skeleton's 2 and the block's 4). What a Laravel export needs:
- `vendor` in `proof.export.link_dirs` (the default): it is **copied**, not linked, as a Composer vendor dir (§3 (e)). Run `composer install` in the main tree first; the export never installs anything. The copy has a cost on every export: about 5 s and 69 MB for the Laravel skeleton where the file system cannot clone; code-forge asks for a copy-on-write clone (`COPYFILE_FICLONE`), which is near-free where it is supported (APFS, Btrfs, XFS). An absolute symlink inside `vendor` that points into the main tree (a Composer path repository: `vendor/acme/pkg -> <main>/packages/pkg`) is pointed at the same path in the export; relative links and links outside the main tree are kept.
- `.env` (and `.env.testing` when the project has one) in `proof.export.copy_untracked` (the default): Laravel needs its `APP_KEY`.
- A database the export can own: SQLite in memory. The skeleton's `phpunit.xml` already sets `DB_CONNECTION=sqlite` and `DB_DATABASE=:memory:`; when yours does not, set them as gate env: `test: {argv: [php, artisan, test, --compact], env: {DB_CONNECTION: sqlite, DB_DATABASE: ":memory:"}}`. A suite that needs a running database server is not isolated by the export — use `proof.isolation: lock`.

Detection: `composer.json` + `vendor/bin/pest` is `php-pest`; `composer.json` + `vendor/bin/phpunit` without Pest is `php-phpunit`. With an `artisan` file either runs `php artisan test --compact`; without one, `vendor/bin/pest` or `vendor/bin/phpunit` (a plain PHP project; detected, not run live).

**PHP (PHPUnit and Pest, Laravel) red→green under export: VERIFIED** on 2026-10-13 with PHP 8.4.25, Composer 2.10.2 and Laravel Framework 13.35.0, on PHPUnit 12.5.39 and on Pest 4.7.8 (PHPUnit 12.5.33 under it), macOS on arm64, through the same live check (`CODE_FORGE_LIVE_PHP=1`, after its gate part). The runner is `php artisan test` (`[php, artisan, test, "{test_file}", --filter, "{test_filter}", --log-junit, "{report}"]`, §2 PHP): it passes `--log-junit` through to PHPUnit and to Pest, and both write the report. `proof red-green` on the Clamp test's failing case (`::test_caps_high`, Pest `::caps high`) gives RED `assertion`, then GREEN, exit 0 and a signed row with `runner: junit`, exactly that test in `failed_tests`, `env_keys` `DB_CONNECTION` and `DB_DATABASE`, covering `app/Support/Clamp.php` and `app/Support/Greeting.php`; a test of the class the block added gives `RED_INVALID` `import` (`proof red-green` exits 1; the runner itself exits 2), from a plain terminal and under an AI agent (both seen live). The main tree is unchanged. A full-config run (`php artisan test --log-junit <report>`, no `--filter`) writes nested suites: a root suite named after the `phpunit.xml` path, then `Unit` and `Feature`, then the classes; the reader gives the same ids whatever the root suite is named. A step takes about 0.3 s; a whole proof, export included, about 4 to 5 s. No `<warning>`, no element and no `type` the reader did not know appeared. The captured reports are the PHP fixtures in `test/fixtures/junit/`.

**Swift (`swift test`, XCTest and Swift Testing) red→green under export: VERIFIED** on 2026-10-13 with Apple Swift 6.3.3 (swiftlang-6.3.3.1.3), Xcode 26.6, macOS 26 on arm64. Its live re-run test (`test/proof/swift-live.test.mjs`) was removed with the Node suite (B690b). It runs `swift package init --type library --name Kit` in a temp dir, commits a broken `clamp`, fixes it in the block and adds an XCTest class, a Swift Testing suite and two near-name suites that always fail (`ClampXCTestsExtra`, `MoreClampSwiftTests`); `proof red-green` with the runner of §2 gives RED `assertion`, then GREEN, exit 0 and a signed row covering `Sources/Kit/Kit.swift` for the XCTest file (no case), the Swift Testing file (no case) and one case of each (`::ClampXCTests/testCapsHigh`, `::ClampSwiftTests/capsHigh()`), each with exactly that test in `failed_tests`: neither anchored filter selects a near-name suite, also not one with a test of the same name (`MoreClampXCTests/testCapsHigh`, `MoreClampSwiftTests/capsHigh()`, which always fail); SwiftPM builds in the export (`.code-forge/export/A/.build`), never in the package; without XCTest no XCTest file is written; a test that crashes at base (`fatalError`) gives `RED_INVALID error`; a file whose suite is not named after it selects no test and gives `NOT_RED`; a test of a new function gives `RED_INVALID compile` (exit 1), which needs the human waiver (§2 Swift). A step takes 11 to 16 s when the export builds from scratch and about 1.2 s once it is built (each proof's export starts without `.build`). The captured reports are the Swift fixtures in `test/fixtures/junit/`.

**Xcode (`xcodebuild test`, XCTest and Swift Testing on an iOS simulator) red→green under export: VERIFIED** on 2026-10-13 with Xcode 26.6 (17F113) and the iPhone 17 simulator (iOS 26.5), macOS 26 on arm64. Its live re-run test (`test/proof/xcodebuild-live.test.mjs`) was removed with the Node suite (B690b). It uses an already booted iPhone simulator, else the first available one, and never boots, creates, erases or deletes one itself (`xcodebuild` may boot the one it is given). It runs `swift package init --type library --name Kit` in a temp dir with `platforms: [.iOS(.v17), .macOS(.v14)]`, commits a broken `clamp`, fixes it in the block and adds an XCTest class, a Swift Testing suite and two near-name suites that always fail (`ClampXCTestsExtra`, `MoreClampSwiftTests`); the runner is `[xcodebuild, test, -scheme, "{scheme}", -destination, "{destination}", "{only_testing}", -derivedDataPath, <dir>, -resultBundlePath, "{result_bundle}"]` with `xcode: {scheme: Kit, destination: "platform=iOS Simulator,name=<simulator>,OS=<iOS version>", test_target: KitTests}`, the destination filled in from the chosen simulator's name and iOS version (on the verified run `platform=iOS Simulator,name=iPhone 17,OS=26.5`) (a Swift package needs no `workspace` or `project`; `-derivedDataPath` keeps the build out of the home folder). `proof red-green` gives RED `assertion`, then GREEN, exit 0 and a signed row with `runner: xcodebuild` covering `Sources/Kit/Kit.swift` for the XCTest file (no case), the Swift Testing file (no case) and one case of each (`::ClampXCTests/testCapsHigh`, `::ClampSwiftTests/capsHigh()`), each with exactly that test in `failed_tests` (`KitTests/ClampXCTests/testCapsHigh()`, `KitTests/ClampSwiftTests/capsHigh()`): `-only-testing` selects no near-name suite; `xcodebuild` exits 65 at RED and 0 at GREEN, and writes a result bundle at both; a test of a new function gives `RED_INVALID compile` (exit 1; `xcodebuild` exits 65 with `Testing cancelled because the build failed.` and a bundle with no test), which needs the human waiver (§2 Swift); a runner whose destination names a simulator that does not exist gives exit 1 `destination-unavailable` before the export is built: no row, no `xcodebuild` run, the package tree unchanged (same hash). Every step's `xcresulttool` JSON has the node shape of the B102 fixture of the same run and reads to the same tests (Swift Testing lists a suite's tests in a different order from run to run; the reader does not depend on it), so the B102 fixtures in `test/fixtures/xcresult/` are kept as captured. A RED step takes about 23 to 30 s (it rebuilds after the revert), a GREEN step about 4 to 7 s, the compile step about 3 s, the precheck refusal about 0.2 s; the whole check about 130 s.

A Vitest stack is **UNVERIFIED** until a real second consumer runs it; `proof.isolation: lock` is the documented fallback until then. `doctor` says which gate commands are on PATH.

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](../../examples/autopass.yml).

Evidence auto-pass proof is a whole `.json` object or the JSON in an `.html`
`<script type="application/json" id="code-forge-proof">`. Required fields are
`block`, `run`, `prover`, ISO `created_at`, `all_green: true`, and
`checks: [{clause: "C2", result: "pass", evidence: ["shots/phone.png"]}]`.
Every target clause must have passing evidence. Paths are relative descendants
of the proof directory; files must exist and be non-empty regular files. The
resolved proof must remain in the snapshot's `proof_dirs` and outside worktrees
and `.code-forge/export/`. Symlink escapes refuse. The proof and each evidence
file are hashed again under the run lock and the hashes are signed in the clear
rows. `prover` must differ from all recorded coder session ids unless the owner
set `require_separate_prover: false` before run start. No recorded coder ids means
an explicit `coder_sessions: []`. See the header example in
[the guide](../../docs/autopilot.md#auto-pass-on-green-evidence).

`run human-checks audit --run <r> [--json]` re-hashes the proof file and every evidence file recorded in a signed autopilot pass. Relative evidence paths resolve beside the proof file. Each pass reports `ok`, `changed`, or `missing`, with per-evidence statuses in JSON; historical passes remain auditable after owner revocation. Use the binnacle/full log’s **Passed by autopilot — please audit** list to inspect paths and hashes. The owner may reopen a suspect clause at a terminal after stopping the grant.

### Identical rebased binaries (B1014)

`block rebase --accept-identical <file> --source <path-or-ref:path>` compares exact binary bytes
with a source allowed by the run snapshot's `rebase.approved_binary_sources`, or a regular blob
on the recorded base branch. The list must be non-empty and an active signed grant must allow
`rebase:accept-identical`. A signed `rebase.accepted` row records both SHA-256 content hashes,
source and autopilot grant; it never substitutes for text review or design approval. Symlinks,
missing files, unapproved sources and byte mismatches refuse. Other changed files need review.

<!-- B1030 -->
Combine CI must pass both macOS stable Go race halves as well as Ubuntu.
Shard 1 builds and includes the journey. Pushes to main and `ci-*` branches run five
macOS shards; both race halves also run plain tests, and shard 5 includes
other packages (B1320). There is no Darwin skip
list. See [the matrix check](../../docs/ci-macos.md) for local workflow
validation.

<!-- B1031 -->
Speed changes use the [solid-base-v1 ten-task set](../../docs/speed-baseline.md).
Keep task and hidden-test hashes fixed, quote actual `report --json` wall,
review and USD fields, and write later measurements to new files. Missing
round/re-review telemetry is null, not zero. The scripted-provider baseline
measures orchestration overhead; real-model quality needs separate evidence.

For Go, pass `--test path/file_test.go` (optionally `::TestName`). An already
green regression produces a signed guard, distinct from proven fix coverage.

Maintainer lane proofs need an open block. Run the lane proof step before close;
combine-time review cannot create missing signed proof after a block is closed.

**Maintainer Go proof speed (B1111).** `cf-redgreen --base <sha> <new test files>`
prepares any missing base API as zero-value stubs before the first compile.
For each selected package, it runs one `go test -c -vet=off` per side in the
proof temp directory, then runs the resulting binaries by selected test names
through `go tool test2json`. A new file is never proof by absence: a real base
(or stub-base) assertion failure and a green tip are still required. There is
no preliminary failed base build, implicit vet pass, or export build of the
selected tip package. Inferred new variables may need dependency export data.
Both entry points retain the shared classifier and stub contract; signed
`proof red-green` keeps its existing runner and signed evidence lifecycle.

Shipped pack assets below a `pack.yml` remain high tier, including test-shaped PHP templates. The Go revert proof includes them as sources and checks each asset alone at base (or absent when newly added). Only an assertion RED and restored-tip GREEN add that asset to `covers`; an unread asset stays unproven. The signed row records `sources` for this check. Go `_test.go` files remain runner tests.

Go `testdata/` directories are test inputs, including new fixtures: revert proof keeps their tip contents for both RED and GREEN while reverting production sources. Shipped assets below a `pack.yml` retain the independent asset-proof rule above.

Close requires signed proven Go RED/GREEN coverage for every changed `_test.go` file in the owned proof set, independent of the block id or review risk. The row must select that test file (an exact `::TestName` label also matches); a companion file cannot inherit its proof except under the helper-only rule below. `RED_INVALID`, missing proof and guard rows do not cover changed tests except for the B1152 fixture cleanup exception below. Unsigned session telemetry does not set a source file’s tier. If a block owns Go tests, a green gate that skipped its test step, or omitted the step, cannot satisfy close, including when the test gate is disabled.

A late finding is resolved by a later signed `review.approved` row for the current content when the finding records a different content hash. The approval supplies the ruling evidence, provided no later review rejects those current bytes. An approval at the unchanged finding hash, an unsigned approval, or missing re-review leaves `late_unruled`; the sweep’s own approval does not clear its late nit.

**Lane order (B1121).** Review, commit, then run `forge proof red-green <block> --run <r> --test <each new or changed _test.go>` while the block is open. Run the changed gates and close only after the signed rows exist. For an unproven Go test, close names the exact test file in its proof command. The maintainer script supports `lane-review.sh <worktree> <base> --proof-only --block <id>` with `CODE_FORGE_PROOF_RUN=<r>` and `CODE_FORGE=<binary>` before close; default combine review never reruns proof on a closed block.

<!-- B1071 -->
The offline CLI journey (`TestB1071Journey`) runs a real compiled binary and
real git in a temporary repository: facts and authored plan, lane and plan
check, block open, scripted review, gates, close and local land. Run it by
name; see `docs/journey.md`. It needs no model credentials or network.

Close accepts a signed whole-file Go revert GUARD→GREEN for an existing test file only when base/current code differs solely in direct `t.Cleanup` registrations inside ordinary helpers taking `*testing.T` (ignoring comments and formatting). Test, benchmark, fuzz and example declarations and all other code must match. A separate owned Go test in that block must have signed proven assertion RED→GREEN coverage; GUARD alone, changed assertions, new tests and invalid signatures still refuse (B1152).

The cleanup callback must be empty or contain exactly one call to a local function, identical to a call already present outside cleanup. This permits registering an existing fixture reaper while refusing new assertion-helper calls.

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
